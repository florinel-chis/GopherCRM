package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	apperrors "github.com/florinel-chis/gophercrm/internal/errors"
	"github.com/florinel-chis/gophercrm/internal/models"
)

// linkedCustomerEmail is the customer data that must not reach a caller
// without customers.view.
const linkedCustomerEmail = "linked-customer-canary@example.com"

// taskLinkedToCustomer is a task assigned to assigneeID and linked to customer
// 3, with the customer preloaded as the repository does.
func taskLinkedToCustomer(assigneeID uint) *models.Task {
	customerID := uint(3)
	return &models.Task{
		BaseModel:    models.BaseModel{ID: 5},
		Title:        "Send the offer",
		Status:       models.TaskStatusPending,
		AssignedToID: assigneeID,
		CustomerID:   &customerID,
		Customer:     &models.Customer{BaseModel: models.BaseModel{ID: 3}, Email: linkedCustomerEmail},
	}
}

func TestTaskCustomerLink_GetAndUpdateResponses(t *testing.T) {
	for _, tc := range []struct {
		role models.UserRole
		sees bool
	}{
		{models.RoleCustomer, false},
		{models.RoleSales, true},
	} {
		t.Run(string(tc.role), func(t *testing.T) {
			svc := new(MockTaskService)
			svc.On("GetByID", uint(5)).Return(taskLinkedToCustomer(2), nil).Once()
			get := serveJSON(newTaskLeadRouter(svc, tc.role, 2), http.MethodGet, "/tasks/5", nil)
			require.Equal(t, http.StatusOK, get.Code, get.Body.String())

			svc.On("GetByID", uint(5)).Return(taskLinkedToCustomer(2), nil).Once()
			svc.On("UpdateWithLabels", mock.MatchedBy(func(task *models.Task) bool {
				// The stored link travels to the service untouched; only the
				// response is redacted.
				return task.CustomerID != nil && *task.CustomerID == 3 && task.Description == "Updated"
			}), (*[]uint)(nil), false, false, false, uint(2)).Return(nil)
			put := serveJSON(newTaskLeadRouter(svc, tc.role, 2), http.MethodPut, "/tasks/5", gin.H{"description": "Updated"})
			require.Equal(t, http.StatusOK, put.Code, put.Body.String())

			for name, body := range map[string]string{"GET": get.Body.String(), "PUT": put.Body.String()} {
				assert.Contains(t, body, "Send the offer", name)
				if tc.sees {
					assert.Contains(t, body, `"customer_id":3`, name)
					assert.Contains(t, body, `"customer":`, name)
					assert.Contains(t, body, linkedCustomerEmail, name)
				} else {
					assert.NotContains(t, body, `"customer_id"`, name)
					assert.NotContains(t, body, `"customer"`, name)
					assert.NotContains(t, body, linkedCustomerEmail, name)
				}
			}
			svc.AssertExpectations(t)
		})
	}
}

// customerIDSent is true exactly when the body carries customer_id.
func TestTaskCustomerLink_UpdateFlagsASentCustomerID(t *testing.T) {
	for _, tc := range []struct {
		name string
		body gin.H
		sent bool
	}{
		{"absent", gin.H{"title": "Renamed"}, false},
		{"the stored id", gin.H{"customer_id": 3}, true},
		{"another id", gin.H{"customer_id": 4}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := new(MockTaskService)
			svc.On("GetByID", uint(5)).Return(taskLinkedToCustomer(2), nil)
			svc.On("UpdateWithLabels", mock.AnythingOfType("*models.Task"), (*[]uint)(nil), false, false, tc.sent, uint(2)).Return(nil)
			w := serveJSON(newTaskLeadRouter(svc, models.RoleSales, 2), http.MethodPut, "/tasks/5", tc.body)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			svc.AssertExpectations(t)
		})
	}
}

// ErrCustomerNotFound from the service is a 404 NOT_FOUND carrying the
// service message, on create and on update.
func TestTaskCustomerLink_RefusedCustomerIsANotFound(t *testing.T) {
	refusal := fmt.Errorf("unknown customer_id 3: %w", apperrors.ErrCustomerNotFound)
	assertNotFound := func(t *testing.T, code int, body []byte) {
		t.Helper()
		require.Equal(t, http.StatusNotFound, code, string(body))
		var envelope struct {
			Success bool `json:"success"`
			Error   struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		require.NoError(t, json.Unmarshal(body, &envelope))
		assert.False(t, envelope.Success)
		assert.Equal(t, "NOT_FOUND", envelope.Error.Code)
		assert.Equal(t, "unknown customer_id 3: customer not found", envelope.Error.Message)
	}

	t.Run("POST", func(t *testing.T) {
		svc := new(MockTaskService)
		svc.On("CreateWithLabels", mock.MatchedBy(func(task *models.Task) bool {
			return task.CustomerID != nil && *task.CustomerID == 3
		}), []uint(nil), uint(2)).Return(refusal)
		w := serveJSON(newTaskLeadRouter(svc, models.RoleSales, 2), http.MethodPost, "/tasks",
			gin.H{"title": "Probe", "assigned_to_id": 2, "customer_id": 3})
		assertNotFound(t, w.Code, w.Body.Bytes())
		svc.AssertExpectations(t)
	})

	t.Run("PUT", func(t *testing.T) {
		svc := new(MockTaskService)
		svc.On("GetByID", uint(5)).Return(taskLinkedToCustomer(2), nil)
		svc.On("UpdateWithLabels", mock.AnythingOfType("*models.Task"), (*[]uint)(nil), false, false, true, uint(2)).Return(refusal)
		w := serveJSON(newTaskLeadRouter(svc, models.RoleSales, 2), http.MethodPut, "/tasks/5", gin.H{"customer_id": 3})
		assertNotFound(t, w.Code, w.Body.Bytes())
		svc.AssertExpectations(t)
	})
}
