package service

import (
	"testing"

	"github.com/florinel-chis/gophercrm/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCanViewCustomer(t *testing.T) {
	tests := []struct {
		name   string
		viewer LeadViewer
		want   bool
	}{
		{"customers.view at scope all", LeadViewer{UserID: 1, Scope: models.PermissionScopeAll}, true},
		{"customers.view at scope own", LeadViewer{UserID: 7, Scope: models.PermissionScopeOwn}, true},
		{"without customers.view", LeadViewer{UserID: 7, Scope: ""}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, CanViewCustomer(tt.viewer))
		})
	}
}

func TestRedactTaskCustomer(t *testing.T) {
	customerID, leadID, dealID := uint(3), uint(12), uint(88)
	withKey := []LeadViewer{
		{UserID: 1, Scope: models.PermissionScopeAll},
		{UserID: 7, Scope: models.PermissionScopeOwn},
	}
	withoutKey := LeadViewer{UserID: 7, Scope: ""}
	customer := func() *models.Customer {
		return &models.Customer{BaseModel: models.BaseModel{ID: customerID}, Email: "customer-canary@example.com"}
	}
	// otherLinks are the lead and deal fields, which this redaction never touches.
	otherLinks := func(task *models.Task) {
		task.LeadID, task.Lead = &leadID, &models.Lead{BaseModel: models.BaseModel{ID: leadID}}
		task.DealID, task.Deal = &dealID, &models.Deal{BaseModel: models.BaseModel{ID: dealID}}
	}
	assertOtherLinks := func(t *testing.T, task *models.Task) {
		t.Helper()
		require.NotNil(t, task.LeadID)
		assert.Equal(t, leadID, *task.LeadID)
		assert.NotNil(t, task.Lead)
		require.NotNil(t, task.DealID)
		assert.Equal(t, dealID, *task.DealID)
		assert.NotNil(t, task.Deal)
	}

	t.Run("a nil task", func(t *testing.T) {
		for _, viewer := range append(withKey, withoutKey) {
			assert.NotPanics(t, func() { RedactTaskCustomer(viewer, nil) })
		}
	})

	t.Run("a task without a customer link", func(t *testing.T) {
		for _, viewer := range append(withKey, withoutKey) {
			task := &models.Task{}
			otherLinks(task)
			RedactTaskCustomer(viewer, task)
			assert.Nil(t, task.CustomerID)
			assert.Nil(t, task.Customer)
			assertOtherLinks(t, task)
		}
	})

	t.Run("customer_id without a preloaded record", func(t *testing.T) {
		for _, viewer := range withKey {
			task := &models.Task{CustomerID: &customerID}
			otherLinks(task)
			RedactTaskCustomer(viewer, task)
			require.NotNil(t, task.CustomerID, viewer.Scope)
			assert.Equal(t, customerID, *task.CustomerID)
			assertOtherLinks(t, task)
		}
		task := &models.Task{CustomerID: &customerID}
		otherLinks(task)
		RedactTaskCustomer(withoutKey, task)
		assert.Nil(t, task.CustomerID)
		assert.Nil(t, task.Customer)
		assertOtherLinks(t, task)
	})

	t.Run("a preloaded record with customer_id", func(t *testing.T) {
		for _, viewer := range withKey {
			task := &models.Task{CustomerID: &customerID, Customer: customer()}
			otherLinks(task)
			RedactTaskCustomer(viewer, task)
			require.NotNil(t, task.CustomerID, viewer.Scope)
			require.NotNil(t, task.Customer, viewer.Scope)
			assert.Equal(t, customerID, task.Customer.ID)
			assertOtherLinks(t, task)
		}
		task := &models.Task{CustomerID: &customerID, Customer: customer()}
		otherLinks(task)
		RedactTaskCustomer(withoutKey, task)
		assert.Nil(t, task.CustomerID)
		assert.Nil(t, task.Customer)
		assertOtherLinks(t, task)
	})

	t.Run("a page of mixed tasks through RedactTaskCustomers", func(t *testing.T) {
		page := func() []models.Task {
			tasks := []models.Task{
				{CustomerID: &customerID, Customer: customer()},
				{CustomerID: &customerID},
				{},
			}
			for i := range tasks {
				otherLinks(&tasks[i])
			}
			return tasks
		}
		for _, viewer := range withKey {
			tasks := page()
			RedactTaskCustomers(viewer, tasks)
			assert.NotNil(t, tasks[0].CustomerID)
			assert.NotNil(t, tasks[0].Customer)
			assert.NotNil(t, tasks[1].CustomerID)
			assert.Nil(t, tasks[2].CustomerID)
			for i := range tasks {
				assertOtherLinks(t, &tasks[i])
			}
		}
		tasks := page()
		RedactTaskCustomers(withoutKey, tasks)
		for i := range tasks {
			assert.Nil(t, tasks[i].CustomerID, i)
			assert.Nil(t, tasks[i].Customer, i)
			assertOtherLinks(t, &tasks[i])
		}
	})
}
