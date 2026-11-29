package service

import (
	"fmt"

	apperrors "github.com/florinel-chis/gophercrm/internal/errors"
	"github.com/florinel-chis/gophercrm/internal/models"
	"github.com/florinel-chis/gophercrm/internal/permissions"
	"github.com/florinel-chis/gophercrm/internal/repository"
)

// CanViewCustomer is the customer-visibility policy behind a task's customer
// link: it decides both whether a write may set the link (checkCustomerLink)
// and whether the link is read back (RedactTaskCustomer). A customer record is not owner-scoped in
// this system: GET /customers/{id} admits any caller that holds customers.view,
// whatever the scope, so the task link follows the same rule. A viewer that
// holds the key sees the customer; one without it (viewer.Scope "") never does.
func CanViewCustomer(viewer LeadViewer) bool {
	return viewer.Scope == models.PermissionScopeAll || viewer.Scope == models.PermissionScopeOwn
}

// RedactTaskCustomer removes a customer the viewer may not see from a task
// about to be returned. Both the preloaded customer and customer_id go, so
// neither the customer's data nor the fact that the task points at it leaks.
// The decision is re-made on every read, like the lead and deal links. A
// customer_id without its customer (not preloaded, or a preloaded customer
// that is not the linked one) is hidden from a viewer without the key too.
func RedactTaskCustomer(viewer LeadViewer, task *models.Task) {
	if task == nil || (task.CustomerID == nil && task.Customer == nil) {
		return
	}
	if CanViewCustomer(viewer) {
		return
	}
	task.CustomerID, task.Customer = nil, nil
}

// RedactTaskCustomers applies RedactTaskCustomer to every task of a page.
func RedactTaskCustomers(viewer LeadViewer, tasks []models.Task) {
	for i := range tasks {
		RedactTaskCustomer(viewer, &tasks[i])
	}
}

// checkCustomerLink is the write side of CanViewCustomer: customerID must name
// a live customer that the acting user may view. The actor's permissions are
// read from the user repository rather than trusted from the caller. A customer
// that does not exist and one the actor may not view both get
// ErrCustomerNotFound with the same message. Only a not-found lookup is mapped:
// any other failure is returned as it is, so an outage answers 500 and not 404.
func checkCustomerLink(customerRepo repository.CustomerRepository, userRepo repository.UserRepository, actorID, customerID uint) error {
	if _, err := customerRepo.GetByID(customerID); err != nil {
		if isNotFound(err) {
			return unknownCustomerError(customerID)
		}
		return err
	}

	viewer, err := customerViewerOf(userRepo, actorID)
	if err != nil {
		return err
	}
	if !CanViewCustomer(viewer) {
		return unknownCustomerError(customerID)
	}
	return nil
}

func unknownCustomerError(customerID uint) error {
	return fmt.Errorf("unknown customer_id %d: %w", customerID, apperrors.ErrCustomerNotFound)
}

// customerViewerOf loads the acting user as the customer-visibility policy
// sees it: customers.view decides.
func customerViewerOf(userRepo repository.UserRepository, actorID uint) (LeadViewer, error) {
	return viewerOf(userRepo, actorID, permissions.CustomersView)
}
