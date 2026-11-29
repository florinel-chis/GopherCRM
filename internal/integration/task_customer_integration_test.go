package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/florinel-chis/gophercrm/internal/config"
	"github.com/florinel-chis/gophercrm/internal/handler"
	"github.com/florinel-chis/gophercrm/internal/models"
	"github.com/florinel-chis/gophercrm/internal/permissions"
	"github.com/florinel-chis/gophercrm/internal/repository"
	"github.com/florinel-chis/gophercrm/internal/service"
	"github.com/florinel-chis/gophercrm/internal/utils"
)

// These suites drive the task-to-customer link through the real routes,
// services and repositories on SQLite and, when TEST_MYSQL_DSN is set, on a
// disposable MySQL schema. The customer's email is a canary: it may only reach
// a caller that holds customers.view.

const (
	taskCustomerEmailA  = "task-customer-a-canary@example.com"
	taskCustomerEmailB  = "task-customer-b-canary@example.com"
	taskCustomerMissing = uint(999999)
)

func TestTaskCustomerReadRoutesSQLite(t *testing.T) { runTaskCustomerReadRoutes(t, false) }
func TestTaskCustomerReadRoutesMySQL(t *testing.T)  { runTaskCustomerReadRoutes(t, true) }

func TestTaskCustomerLinkWritesSQLite(t *testing.T) { runTaskCustomerLinkWrites(t, false) }
func TestTaskCustomerLinkWritesMySQL(t *testing.T)  { runTaskCustomerLinkWrites(t, true) }

// --- environment ----------------------------------------------------------------

type taskCustomerEnv struct {
	db     *gorm.DB
	router *gin.Engine

	admin    *models.User
	sales    *models.User
	support  *models.User
	customer *models.User // the customer system role
	custom   *models.User // a custom role with the task keys, without customers.view

	customerA *models.Customer
	customerB *models.Customer
}

func newTaskCustomerEnv(t *testing.T, useMySQL bool) *taskCustomerEnv {
	t.Helper()
	utils.InitLogger(&config.LoggingConfig{Level: "error", Format: "json"})
	gin.SetMode(gin.TestMode)

	db := openDashboardDB(t, useMySQL)
	require.NoError(t, db.AutoMigrate(&models.Role{}, &models.RolePermission{}, &models.User{}, &models.Company{},
		&models.Customer{}, &models.Lead{}, &models.Deal{}, &models.DealStageChange{}, &models.Ticket{}, &models.Label{}, &models.Task{}))

	userRepo := repository.NewUserRepository(db)
	leadRepo := repository.NewLeadRepository(db)
	customerRepo := repository.NewCustomerRepository(db)
	companyRepo := repository.NewCompanyRepository(db)
	dealRepo := repository.NewDealRepository(db)
	txManager := utils.NewTransactionManager(db)
	leadService := service.NewLeadService(leadRepo, customerRepo, companyRepo, userRepo, txManager)
	customerService := service.NewCustomerService(customerRepo, userRepo, companyRepo, txManager)
	ticketService := service.NewTicketService(repository.NewTicketRepository(db), customerRepo, userRepo)
	taskService := service.NewTaskService(repository.NewTaskRepository(db), userRepo, leadRepo, customerRepo, repository.NewLabelRepository(db), dealRepo)
	dealService := service.NewDealService(dealRepo, companyRepo, customerRepo, leadRepo, userRepo, nil, txManager)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Next()
		if len(c.Errors) > 0 && c.Errors[0].Type == gin.ErrorTypeBind {
			utils.RespondValidationError(c, c.Errors[0].Error())
		}
	})
	// Stands in for the auth middleware: the caller is a stored user, and its
	// id, role and effective permissions go into the context as middleware.Auth
	// puts them, so a custom role resolves from its stored grants.
	router.Use(func(c *gin.Context) {
		id, err := strconv.ParseUint(c.GetHeader("X-Test-User"), 10, 32)
		if err != nil {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		user, err := userRepo.GetByID(uint(id))
		if err != nil {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Set("user_id", user.ID)
		c.Set("user_role", string(user.Role))
		c.Set(permissions.ContextKey, permissions.ForUser(user))
		c.Next()
	})
	group := router.Group("")
	handler.SetupTaskRoutes(group, handler.NewTaskHandler(taskService))
	handler.SetupDealRoutes(group, handler.NewDealHandler(dealService))
	handler.SetupDashboardRoutes(group, handler.NewDashboardHandler(leadService, customerService, ticketService, taskService, dealService))

	env := &taskCustomerEnv{db: db, router: router}
	newUser := func(label string, role models.UserRole, roleID *uint) *models.User {
		user := &models.User{Email: "tc-" + label + "@example.com", Password: "x", FirstName: "F", LastName: label, Role: role, RoleID: roleID, IsActive: true}
		require.NoError(t, db.Create(user).Error)
		return user
	}
	env.admin = newUser("admin", models.RoleAdmin, nil)
	env.sales = newUser("sales", models.RoleSales, nil)
	env.support = newUser("support", models.RoleSupport, nil)
	env.customer = newUser("customer", models.RoleCustomer, nil)

	const roleName = "Task desk"
	grants := []models.RolePermission{
		{PermissionKey: permissions.TasksView, Scope: models.PermissionScopeAll},
		{PermissionKey: permissions.TasksCreate, Scope: models.PermissionScopeAll},
		{PermissionKey: permissions.TasksUpdate, Scope: models.PermissionScopeAll},
		{PermissionKey: permissions.DealsView, Scope: models.PermissionScopeAll},
		{PermissionKey: permissions.DashboardView, Scope: models.PermissionScopeAll},
	}
	for _, grant := range grants {
		node, ok := permissions.Leaf(grant.PermissionKey)
		require.True(t, ok, grant.PermissionKey)
		require.True(t, node.CustomRoleMayHold(), "a custom role may hold %s", grant.PermissionKey)
	}
	role := &models.Role{Name: roleName, NameKey: models.RoleNameKey(roleName), Permissions: grants}
	require.NoError(t, db.Create(role).Error)
	env.custom = newUser("custom", models.RoleCustom, &role.ID)
	loaded, err := userRepo.GetByID(env.custom.ID)
	require.NoError(t, err)
	set := permissions.ForUser(loaded)
	for _, grant := range grants {
		require.Equal(t, models.PermissionScopeAll, set.Scope(grant.PermissionKey), "the custom role resolves %s", grant.PermissionKey)
	}
	require.Equal(t, models.PermissionScope(""), set.Scope(permissions.CustomersView), "the custom role does not hold customers.view")

	env.customerA = &models.Customer{FirstName: "Alpha", LastName: "Customer", Email: taskCustomerEmailA, Company: "Alpha Works"}
	env.customerB = &models.Customer{FirstName: "Beta", LastName: "Customer", Email: taskCustomerEmailB, Company: "Beta Works"}
	require.NoError(t, db.Create(env.customerA).Error)
	require.NoError(t, db.Create(env.customerB).Error)
	require.NotEqual(t, env.customerA.ID, env.customerB.ID)
	require.NotEqual(t, taskCustomerMissing, env.customerA.ID)
	require.NotEqual(t, taskCustomerMissing, env.customerB.ID)
	return env
}

// task inserts a task directly: no rule of the service decides a fixture.
func (e *taskCustomerEnv) task(t *testing.T, assignee *models.User, title string, leadID, customerID, dealID *uint, due *time.Time) *models.Task {
	t.Helper()
	task := &models.Task{Title: title, Status: models.TaskStatusPending, Priority: models.TaskPriorityMedium,
		AssignedToID: assignee.ID, LeadID: leadID, CustomerID: customerID, DealID: dealID, DueDate: due}
	require.NoError(t, e.db.Create(task).Error)
	return task
}

// stored is the committed row of a task, read with a direct query.
func (e *taskCustomerEnv) stored(t *testing.T, taskID uint) models.Task {
	t.Helper()
	var task models.Task
	require.NoError(t, e.db.First(&task, taskID).Error)
	return task
}

func (e *taskCustomerEnv) taskCount(t *testing.T) int64 {
	t.Helper()
	var count int64
	require.NoError(t, e.db.Model(&models.Task{}).Count(&count).Error)
	return count
}

type taskCustomerEnvelope struct {
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (e *taskCustomerEnv) call(t *testing.T, as *models.User, method, path string, body interface{}) (int, taskCustomerEnvelope, string) {
	t.Helper()
	reader := bytes.NewBuffer(nil)
	if body != nil {
		encoded, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewBuffer(encoded)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-User", strconv.FormatUint(uint64(as.ID), 10))
	w := httptest.NewRecorder()
	e.router.ServeHTTP(w, req)
	var envelope taskCustomerEnvelope
	_ = json.Unmarshal(w.Body.Bytes(), &envelope)
	return w.Code, envelope, w.Body.String()
}

// --- every read route -------------------------------------------------------------

func runTaskCustomerReadRoutes(t *testing.T, useMySQL bool) {
	e := newTaskCustomerEnv(t, useMySQL)
	// The deal is the sales user's, so sales (deals.view at scope own) reaches
	// GET /deals/{id}/tasks too.
	deal := &models.Deal{Title: "Licences", Stage: models.DealStageProposal, AmountCents: 1000, Currency: "EUR",
		Probability: models.DealStageProposal.DefaultProbability(), OwnerID: e.sales.ID}
	require.NoError(t, e.db.Create(deal).Error)

	due := time.Now().Add(48 * time.Hour)
	callers := []struct {
		name      string
		user      *models.User
		sees      bool
		deals     bool // holds deals.view on the sales user's deal
		dashboard bool // holds dashboard.view
	}{
		{"admin", e.admin, true, true, true},
		{"sales", e.sales, true, true, true},
		{"support", e.support, true, false, true},
		{"customer role", e.customer, false, false, false},
		{"custom role without customers.view", e.custom, false, true, true},
	}
	own := map[*models.User]*models.Task{}
	for _, tc := range callers {
		own[tc.user] = e.task(t, tc.user, "Customer task of "+tc.name, nil, &e.customerA.ID, &deal.ID, &due)
	}

	for _, tc := range callers {
		task := own[tc.user]
		check := func(t *testing.T, context, body string, object map[string]interface{}, withRecord bool) {
			t.Helper()
			require.NotNil(t, object, "%s: the caller's own task must be in the answer: %s", context, body)
			if tc.sees {
				assert.Equal(t, float64(e.customerA.ID), object["customer_id"], context)
				if withRecord {
					record, ok := object["customer"].(map[string]interface{})
					require.True(t, ok, "%s: the customer record is present: %s", context, body)
					assert.Equal(t, taskCustomerEmailA, record["email"], context)
				}
			} else {
				assert.NotContains(t, object, "customer_id", context)
				assert.NotContains(t, object, "customer", context)
				assert.NotContains(t, body, `"customer_id"`, context)
				assert.NotContains(t, body, `"customer":`, context)
				assert.NotContains(t, body, taskCustomerEmailA, context)
				assert.NotContains(t, body, "Alpha Works", context)
			}
		}

		lists := []string{"/tasks", "/tasks/my", "/tasks/upcoming"}
		if tc.deals {
			lists = append(lists, fmt.Sprintf("/deals/%d/tasks", deal.ID))
		}
		if tc.dashboard {
			lists = append(lists, "/dashboard/upcoming-tasks?limit=50")
		}
		for _, path := range lists {
			context := tc.name + " GET " + path
			status, envelope, body := e.call(t, tc.user, http.MethodGet, path, nil)
			require.Equal(t, http.StatusOK, status, "%s: %s", context, body)
			check(t, context, body, findTask(listedTasks(t, envelope.Data), task.ID), false)
		}

		path := fmt.Sprintf("/tasks/%d", task.ID)
		for _, request := range []struct {
			method  string
			payload interface{}
		}{
			{http.MethodGet, nil},
			{http.MethodPut, gin.H{"description": "Edited by " + tc.name}},
		} {
			context := tc.name + " " + request.method + " " + path
			status, envelope, body := e.call(t, tc.user, request.method, path, request.payload)
			require.Equal(t, http.StatusOK, status, "%s: %s", context, body)
			var object map[string]interface{}
			require.NoError(t, json.Unmarshal(envelope.Data, &object), body)
			check(t, context, body, object, request.method == http.MethodGet)
		}
	}

	// A write that never named customer_id kept every link, for whoever made it.
	for _, tc := range callers {
		stored := e.stored(t, own[tc.user].ID)
		require.NotNil(t, stored.CustomerID, tc.name)
		assert.Equal(t, e.customerA.ID, *stored.CustomerID, tc.name)
		assert.Equal(t, "Edited by "+tc.name, stored.Description, tc.name)
	}
}

// --- writes -----------------------------------------------------------------------

func runTaskCustomerLinkWrites(t *testing.T, useMySQL bool) {
	e := newTaskCustomerEnv(t, useMySQL)
	lead := &models.Lead{FirstName: "Lead", LastName: "Person", Email: "tc-lead@example.com", Status: models.LeadStatusNew, OwnerID: e.sales.ID}
	require.NoError(t, e.db.Create(lead).Error)

	assertRefused := func(t *testing.T, context string, status int, envelope taskCustomerEnvelope, body string, customerID uint) {
		t.Helper()
		assert.Equal(t, http.StatusNotFound, status, "%s: %s", context, body)
		require.NotNil(t, envelope.Error, "%s: %s", context, body)
		assert.Equal(t, "NOT_FOUND", envelope.Error.Code, context)
		assert.Equal(t, fmt.Sprintf("unknown customer_id %d: customer not found", customerID), envelope.Error.Message, context)
		assert.NotContains(t, body, taskCustomerEmailA, context)
		assert.NotContains(t, body, taskCustomerEmailB, context)
	}

	t.Run("without customers.view a POST is refused for an existing and a missing customer alike", func(t *testing.T) {
		for _, customerID := range []uint{e.customerA.ID, taskCustomerMissing} {
			before := e.taskCount(t)
			status, envelope, body := e.call(t, e.custom, http.MethodPost, "/tasks",
				gin.H{"title": "Refused", "assigned_to_id": e.custom.ID, "customer_id": customerID})
			assertRefused(t, fmt.Sprintf("POST customer %d", customerID), status, envelope, body, customerID)
			assert.Equal(t, before, e.taskCount(t), "a refused POST writes nothing")
		}
	})

	t.Run("without customers.view a customer-only PUT is refused and changes nothing", func(t *testing.T) {
		task := e.task(t, e.custom, "Stored title", &lead.ID, &e.customerA.ID, nil, nil)
		path := fmt.Sprintf("/tasks/%d", task.ID)
		for _, customerID := range []uint{e.customerB.ID, taskCustomerMissing, e.customerA.ID} {
			status, envelope, body := e.call(t, e.custom, http.MethodPut, path, gin.H{"customer_id": customerID})
			assertRefused(t, fmt.Sprintf("PUT customer %d", customerID), status, envelope, body, customerID)
			stored := e.stored(t, task.ID)
			require.NotNil(t, stored.LeadID, "the lead link stays")
			assert.Equal(t, lead.ID, *stored.LeadID)
			require.NotNil(t, stored.CustomerID, "the customer link stays")
			assert.Equal(t, e.customerA.ID, *stored.CustomerID)
			assert.Equal(t, "Stored title", stored.Title)
		}
	})

	t.Run("with customers.view the link is stored", func(t *testing.T) {
		status, envelope, body := e.call(t, e.sales, http.MethodPost, "/tasks",
			gin.H{"title": "Linked", "assigned_to_id": e.sales.ID, "customer_id": e.customerA.ID})
		require.Equal(t, http.StatusCreated, status, body)
		var created struct {
			ID uint `json:"id"`
		}
		require.NoError(t, json.Unmarshal(envelope.Data, &created), body)
		stored := e.stored(t, created.ID)
		require.NotNil(t, stored.CustomerID)
		assert.Equal(t, e.customerA.ID, *stored.CustomerID)

		status, _, body = e.call(t, e.sales, http.MethodPut, fmt.Sprintf("/tasks/%d", created.ID), gin.H{"customer_id": e.customerB.ID})
		require.Equal(t, http.StatusOK, status, body)
		stored = e.stored(t, created.ID)
		require.NotNil(t, stored.CustomerID)
		assert.Equal(t, e.customerB.ID, *stored.CustomerID)
	})
}
