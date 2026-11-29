package service

// The write half of the task-to-customer link, through the real service and
// task repository on a file-backed SQLite database. Every assertion on a link
// reads the committed row.

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	apperrors "github.com/florinel-chis/gophercrm/internal/errors"
	"github.com/florinel-chis/gophercrm/internal/models"
	"github.com/florinel-chis/gophercrm/internal/permissions"
	"github.com/florinel-chis/gophercrm/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// taskCustomerFixture is the deal-link fixture plus a user on a custom role
// that holds the task keys but not customers.view.
type taskCustomerFixture struct {
	*taskDealFixture
	custom *models.User
}

func newTaskCustomerFixture(t *testing.T) *taskCustomerFixture {
	t.Helper()
	f := newTaskDealFixture(t)
	require.NoError(t, f.db.AutoMigrate(&models.Role{}, &models.RolePermission{}))
	const name = "Task editors"
	role := &models.Role{Name: name, NameKey: models.RoleNameKey(name), Permissions: []models.RolePermission{
		{PermissionKey: permissions.TasksView, Scope: models.PermissionScopeAll},
		{PermissionKey: permissions.TasksCreate, Scope: models.PermissionScopeAll},
		{PermissionKey: permissions.TasksUpdate, Scope: models.PermissionScopeAll},
	}}
	require.NoError(t, f.db.Create(role).Error)
	custom := &models.User{Email: "custom-role@automation.test", Password: "x", FirstName: "Custom", LastName: "Role",
		Role: models.RoleCustom, RoleID: &role.ID, IsActive: true}
	require.NoError(t, f.db.Create(custom).Error)
	loaded, err := f.users.GetByID(custom.ID)
	require.NoError(t, err)
	require.Equal(t, models.PermissionScope(""), permissions.ForUser(loaded).Scope(permissions.CustomersView), "the custom role does not hold customers.view")
	require.Equal(t, models.PermissionScopeAll, permissions.ForUser(loaded).Scope(permissions.TasksUpdate))
	return &taskCustomerFixture{taskDealFixture: f, custom: custom}
}

// storedTask inserts a task directly, so no rule of the service decides the
// fixture.
func (f *taskCustomerFixture) storedTask(assignee *models.User, leadID, customerID *uint) *models.Task {
	f.t.Helper()
	task := &models.Task{Title: "Task", Status: models.TaskStatusPending, Priority: models.TaskPriorityMedium,
		AssignedToID: assignee.ID, LeadID: leadID, CustomerID: customerID}
	require.NoError(f.t, f.db.Create(task).Error)
	return task
}

// committed is the stored row, read outside anything the service holds.
func (f *taskCustomerFixture) committed(taskID uint) models.Task {
	f.t.Helper()
	var stored models.Task
	require.NoError(f.t, f.db.First(&stored, taskID).Error)
	return stored
}

// outageCustomerRepo is a customer repository whose lookup fails for a reason
// other than a missing row.
type outageCustomerRepo struct {
	repository.CustomerRepository
	err error
}

func (r outageCustomerRepo) GetByID(uint) (*models.Customer, error) { return nil, r.err }

// TestTaskCustomerLinkWriteRules is the rule of a customer_id on create and
// update.
func TestTaskCustomerLinkWriteRules(t *testing.T) {
	f := newTaskCustomerFixture(t)
	customerA := f.createCustomer()
	customerB := f.createCustomer()
	const missing = uint(999999)
	unknown := func(id uint) string { return fmt.Sprintf("unknown customer_id %d: customer not found", id) }

	withoutKey := []*models.User{f.customer, f.custom}
	withKey := []*models.User{f.sales, f.support, f.admin}

	t.Run("create without customers.view refuses an existing and a missing id alike and writes nothing", func(t *testing.T) {
		for _, actor := range withoutKey {
			for _, id := range []uint{customerA.ID, missing} {
				before := f.count(&models.Task{})
				task := &models.Task{Title: "Refused", AssignedToID: actor.ID, CustomerID: uintRef(id)}
				err := f.service.CreateWithLabels(task, nil, actor.ID)
				require.ErrorIs(t, err, apperrors.ErrCustomerNotFound, "%s, customer %d", actor.Role, id)
				assert.Equal(t, unknown(id), err.Error())
				assert.Equal(t, before, f.count(&models.Task{}), "no task row is added")
			}
		}
	})

	t.Run("create with customers.view stores an existing customer and refuses a missing one", func(t *testing.T) {
		for _, actor := range withKey {
			task := &models.Task{Title: "Linked", AssignedToID: actor.ID, CustomerID: uintRef(customerA.ID)}
			require.NoError(t, f.service.CreateWithLabels(task, nil, actor.ID), actor.Role)
			stored := f.committed(task.ID).CustomerID
			require.NotNil(t, stored)
			assert.Equal(t, customerA.ID, *stored)

			before := f.count(&models.Task{})
			err := f.service.CreateWithLabels(&models.Task{Title: "Missing", AssignedToID: actor.ID, CustomerID: uintRef(missing)}, nil, actor.ID)
			require.ErrorIs(t, err, apperrors.ErrCustomerNotFound)
			assert.Equal(t, unknown(missing), err.Error())
			assert.Equal(t, before, f.count(&models.Task{}))
		}
	})

	t.Run("update without customers.view refuses an existing, a missing and the stored id alike", func(t *testing.T) {
		for _, actor := range withoutKey {
			for _, id := range []uint{customerB.ID, missing, customerA.ID} {
				stored := f.storedTask(actor, nil, uintRef(customerA.ID))
				task := f.loaded(stored.ID)
				task.Title = "Must not persist"
				task.CustomerID = uintRef(id)
				err := f.service.UpdateWithLabels(task, nil, false, false, true, actor.ID)
				require.ErrorIs(t, err, apperrors.ErrCustomerNotFound, "%s, customer %d", actor.Role, id)
				assert.Equal(t, unknown(id), err.Error())
				reread := f.committed(stored.ID)
				assert.Equal(t, "Task", reread.Title)
				require.NotNil(t, reread.CustomerID)
				assert.Equal(t, customerA.ID, *reread.CustomerID)
			}
		}
	})

	t.Run("update without customer_id keeps the stored link unchecked", func(t *testing.T) {
		for _, actor := range withoutKey {
			stored := f.storedTask(actor, nil, uintRef(customerA.ID))
			task := f.loaded(stored.ID)
			task.Title = "Renamed"
			require.NoError(t, f.service.UpdateWithLabels(task, nil, false, false, false, actor.ID), actor.Role)
			reread := f.committed(stored.ID)
			assert.Equal(t, "Renamed", reread.Title)
			require.NotNil(t, reread.CustomerID)
			assert.Equal(t, customerA.ID, *reread.CustomerID)
		}
	})

	t.Run("a customer-only update on a lead-linked task is refused and keeps the lead", func(t *testing.T) {
		lead := f.createLead(f.sales, models.LeadStatusNew)
		for _, actor := range withoutKey {
			stored := f.storedTask(actor, &lead.ID, nil)
			task := f.loaded(stored.ID)
			// What the handler builds for a customer-only request.
			task.LeadID = nil
			task.CustomerID = uintRef(customerA.ID)
			err := f.service.UpdateWithLabels(task, nil, false, false, true, actor.ID)
			require.ErrorIs(t, err, apperrors.ErrCustomerNotFound, actor.Role)
			reread := f.committed(stored.ID)
			require.NotNil(t, reread.LeadID, "the lead link stays")
			assert.Equal(t, lead.ID, *reread.LeadID)
			assert.Nil(t, reread.CustomerID)
		}
	})

	t.Run("update with customers.view stores a new customer and refuses a missing one", func(t *testing.T) {
		for _, actor := range withKey {
			stored := f.storedTask(actor, nil, uintRef(customerA.ID))
			task := f.loaded(stored.ID)
			task.CustomerID = uintRef(customerB.ID)
			require.NoError(t, f.service.UpdateWithLabels(task, nil, false, false, true, actor.ID), actor.Role)
			reread := f.committed(stored.ID)
			require.NotNil(t, reread.CustomerID)
			assert.Equal(t, customerB.ID, *reread.CustomerID)

			task = f.loaded(stored.ID)
			task.CustomerID = uintRef(missing)
			err := f.service.UpdateWithLabels(task, nil, false, false, true, actor.ID)
			require.ErrorIs(t, err, apperrors.ErrCustomerNotFound)
			assert.Equal(t, unknown(missing), err.Error())
		}
	})

	t.Run("create and update without an actor cannot set a customer link", func(t *testing.T) {
		before := f.count(&models.Task{})
		err := f.service.Create(&models.Task{Title: "No actor", AssignedToID: f.admin.ID, CustomerID: uintRef(customerA.ID)})
		require.ErrorIs(t, err, apperrors.ErrCustomerNotFound)
		assert.Equal(t, unknown(customerA.ID), err.Error())
		assert.Equal(t, before, f.count(&models.Task{}))

		stored := f.storedTask(f.admin, nil, nil)
		task := f.loaded(stored.ID)
		task.CustomerID = uintRef(customerA.ID)
		require.ErrorIs(t, f.service.Update(task), apperrors.ErrCustomerNotFound)
		assert.Nil(t, f.committed(stored.ID).CustomerID)
	})

	t.Run("a lookup that fails for another reason returns that error", func(t *testing.T) {
		outage := errors.New("connection refused")
		broken := NewTaskService(f.tasks, f.users, f.leads, outageCustomerRepo{err: outage}, repository.NewLabelRepository(f.db), f.deals)
		before := f.count(&models.Task{})

		err := broken.CreateWithLabels(&models.Task{Title: "Outage", AssignedToID: f.admin.ID, CustomerID: uintRef(customerA.ID)}, nil, f.admin.ID)
		require.ErrorIs(t, err, outage)
		assert.NotErrorIs(t, err, apperrors.ErrCustomerNotFound)
		assert.Equal(t, before, f.count(&models.Task{}))

		stored := f.storedTask(f.admin, nil, nil)
		task := f.loaded(stored.ID)
		task.CustomerID = uintRef(customerA.ID)
		err = broken.UpdateWithLabels(task, nil, false, false, true, f.admin.ID)
		require.ErrorIs(t, err, outage)
		assert.NotErrorIs(t, err, apperrors.ErrCustomerNotFound)
		assert.Nil(t, f.committed(stored.ID).CustomerID, "nothing written")
	})
}

// TestTaskCustomerLogsOmitCustomerData holds the log lines of the customer
// link to ids: neither the email, the name nor the company of the customer
// appears.
func TestTaskCustomerLogsOmitCustomerData(t *testing.T) {
	const (
		email     = "customer-canary@example.com"
		firstName = "Customerfirstcanary"
		lastName  = "Customerlastcanary"
		company   = "Customer Company Canary"
	)
	output, hook := capturePrivacyLogs(t)
	f := newTaskCustomerFixture(t)
	customer := &models.Customer{FirstName: firstName, LastName: lastName, Email: email, Company: company}
	require.NoError(t, f.db.Create(customer).Error)

	findEntry := func(message string, customerID uint) bool {
		for _, entry := range hook.AllEntries() {
			if entry.Message == message && entry.Data["customer_id"] == customerID {
				return true
			}
		}
		return false
	}

	accepted := &models.Task{Title: "Accepted", AssignedToID: f.sales.ID, CustomerID: uintRef(customer.ID)}
	require.NoError(t, f.service.CreateWithLabels(accepted, nil, f.sales.ID))
	assert.True(t, findEntry("Customer link accepted", customer.ID), "an accepted link logs its id")

	refused := &models.Task{Title: "Refused", AssignedToID: f.custom.ID, CustomerID: uintRef(customer.ID)}
	require.ErrorIs(t, f.service.CreateWithLabels(refused, nil, f.custom.ID), apperrors.ErrCustomerNotFound)
	assert.True(t, findEntry("Customer link rejected", customer.ID), "a refused link logs its id")

	stored := f.storedTask(f.customer, nil, nil)
	task := f.loaded(stored.ID)
	task.CustomerID = uintRef(customer.ID)
	require.ErrorIs(t, f.service.UpdateWithLabels(task, nil, false, false, true, f.customer.ID), apperrors.ErrCustomerNotFound)

	broken := NewTaskService(f.tasks, f.users, f.leads, outageCustomerRepo{err: errors.New("connection refused")}, repository.NewLabelRepository(f.db), f.deals)
	require.Error(t, broken.CreateWithLabels(&models.Task{Title: "Outage", AssignedToID: f.sales.ID, CustomerID: uintRef(customer.ID)}, nil, f.sales.ID))
	assert.True(t, findEntry("Failed to check customer link", customer.ID))

	logged := output.String()
	require.NotEmpty(t, logged)
	for _, canary := range []string{email, firstName, lastName, company} {
		assert.False(t, strings.Contains(logged, canary), "the log output carries %q", canary)
	}
}
