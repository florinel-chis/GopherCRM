package handler

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	apperrors "github.com/florinel-chis/gophercrm/internal/errors"
	"github.com/florinel-chis/gophercrm/internal/models"
	"github.com/florinel-chis/gophercrm/internal/permissions"
	"github.com/florinel-chis/gophercrm/internal/repository"
	"github.com/florinel-chis/gophercrm/internal/service"
	"github.com/florinel-chis/gophercrm/internal/utils"
	"github.com/gin-gonic/gin"
)

type TaskHandler struct {
	taskService service.TaskService
}

func NewTaskHandler(taskService service.TaskService) *TaskHandler {
	return &TaskHandler{taskService: taskService}
}

// @Description Body of POST /tasks.
type CreateTaskRequest struct {
	// Short summary of the task. Required (non-empty). Not length-checked by the API; the column is 255 characters wide.
	Title string `json:"title" binding:"required" example:"Call back about the renewal"`
	// Free-text details.
	Description string `json:"description,omitempty" example:"Customer asked for a quote on the 50-seat plan."`
	// Priority; medium when omitted or empty.
	Priority models.TaskPriority `json:"priority,omitempty" binding:"omitempty,oneof=low medium high" example:"high"`
	// Due date and time (RFC 3339). Optional.
	DueDate *time.Time `json:"due_date,omitempty" example:"2026-11-05T09:00:00Z"`
	// ID of the user to assign the task to. Required (non-zero). A caller without tasks.assign_others must send its own user id; a caller holding it may name any active user.
	AssignedToID uint `json:"assigned_to_id" binding:"required" example:"7"`
	// ID of a lead to link. The lead must exist and be visible to the caller (leads.view at scope all: every lead; at scope own: the leads the caller owns; without it: none), otherwise 404. Cannot be combined with customer_id.
	LeadID *uint `json:"lead_id,omitempty" example:"12"`
	// ID of a customer to link. The customer must exist and be visible to the caller (customers.view at any scope), otherwise 404 (unknown customer_id N: customer not found). Cannot be combined with lead_id.
	CustomerID *uint `json:"customer_id,omitempty" example:"3"`
	// ID of a deal to link; 0 or absent means no link. The deal must be live, closed deals included, and visible to the caller (deals.view at scope all: any deal; at scope own: the deals the caller owns; without it: none), otherwise 404. May be combined with lead_id or customer_id, and is not cross-checked against them.
	DealID *uint `json:"deal_id,omitempty" example:"88"`
	// IDs of existing labels to attach, at most 100, each positive (the cap
	// bounds the IN clause a single request can produce). Absent or empty means
	// no labels; a repeated id is attached once; an id that matches no label
	// rejects the whole request with 400 INVALID_REFERENCE.
	LabelIDs []uint `json:"label_ids,omitempty" binding:"omitempty,max=100,dive,gt=0" example:"1,4"`
}

// @Description Body of PUT /tasks/{id}. Every field is optional; absent or empty fields are left unchanged.
type UpdateTaskRequest struct {
	// New title; an absent or empty value leaves the title unchanged.
	Title string `json:"title,omitempty" example:"Call back about the renewal"`
	// New description; an absent or empty value leaves it unchanged (it cannot be cleared).
	Description string `json:"description,omitempty" example:"Quote sent, waiting for the signature."`
	// New status; absent or empty leaves it unchanged. A completed task cannot be moved to any other status (400).
	Status models.TaskStatus `json:"status,omitempty" binding:"omitempty,oneof=pending in_progress completed cancelled" example:"in_progress"`
	// New priority; absent or empty leaves it unchanged.
	Priority models.TaskPriority `json:"priority,omitempty" binding:"omitempty,oneof=low medium high" example:"medium"`
	// New due date (RFC 3339); absent or null leaves it unchanged (it cannot be cleared).
	DueDate *time.Time `json:"due_date,omitempty" example:"2026-11-06T09:00:00Z"`
	// New assignee; absent, 0 or the current assignee leaves it unchanged. Any other value needs tasks.assign_others (403 otherwise) and must name an existing, active user.
	AssignedToID uint `json:"assigned_to_id,omitempty" example:"7"`
	// Lead to link. When present it must name a lead the caller may see (404 otherwise), even when it equals the stored link. Absent keeps the stored link; null is the same as absent. Cannot be combined with customer_id.
	LeadID *uint `json:"lead_id,omitempty" example:"12"`
	// Customer to link. When present without lead_id it replaces the association: the lead link is cleared and this customer (which must exist and be visible to the caller: customers.view at any scope, otherwise 404 and nothing changes, the lead link included) is linked. A sent customer_id is checked even when it equals the stored link. Absent (or null) keeps the stored link.
	CustomerID *uint `json:"customer_id,omitempty" example:"3"`
	// Deal to link. Absent (or null) keeps the stored link unchecked. An id must name a live deal the caller may see, closed deals included (404 otherwise), even when it equals the stored link; it replaces a link hidden from the caller too. 0 clears the link when the caller may see the stored deal; a clear of a link hidden from the caller answers 200 and leaves the link in place.
	DealID *uint `json:"deal_id,omitempty" example:"88"`
	// Replacement label set, at most 100 ids, each positive. The field is a
	// pointer so the cases stay distinguishable: absent (or null) leaves the
	// labels untouched, while a present array, even an empty one, replaces the
	// whole set. An id that matches no label rejects the whole request with 400
	// INVALID_REFERENCE.
	LabelIDs *[]uint `json:"label_ids,omitempty" binding:"omitempty,max=100,dive,gt=0" example:"1,4"`
}

// TaskListData is the data payload of GET /tasks and GET /tasks/my. It is a
// documentation-only type: the handlers build the same shape inline.
//
// @Description Data payload of GET /tasks and GET /tasks/my: one page of tasks and the total before pagination.
type TaskListData struct {
	// The page of tasks. Unsorted pages come in ascending id order; a sorted page is ordered by the sort column, then id in the same direction.
	Tasks []models.Task `json:"tasks"`
	// Number of tasks matching the caller's scope and filters before pagination; the same value as meta.total.
	Total int64 `json:"total" example:"42"`
}

// Create godoc
// @Summary Create a new task
// @Description Create a task. Needs tasks.create, checked by the handler before the body is read (the admin, sales and support system roles hold it; the customer system role does not). A caller without tasks.assign_others may only assign the task to itself; a caller holding it (the admin system role) may assign it to any active user. The task always starts in status pending, whatever the body says, and priority defaults to medium. A task may link a lead or a customer, but not both. lead_id must name a lead the caller may see (leads.view at scope all: every lead; at scope own: the leads the caller owns; without it: none); a hidden lead is answered with 404 exactly like a missing one. customer_id must name a customer the caller may view (customers.view at any scope); a hidden customer is answered with 404 exactly like a missing one (unknown customer_id N: customer not found). label_ids attaches existing labels (a repeated id is attached once); any id that matches no label rejects the whole request. deal_id links a deal the caller may see under deals.view (scope all: any deal; scope own: the deals it owns; without it: none; 0 means no link), beside a lead or a customer. The checks run in this order: tasks.create, body binding, self-assignment, assignee (exists, active), lead, customer, lead-and-customer conflict, deal, labels. No automation event and no notification is produced. A task.created webhook event (one delivery per active endpoint subscribed to it) is written in the same transaction as the task and its labels. lead_id and lead are omitted whenever the caller may not see the linked lead (leads.view at scope all: every lead; at scope own: the leads the caller owns; without it: none), decided again on every read. customer_id and customer are omitted whenever the caller does not hold customers.view (at any scope), decided again on every read.
// @Tags tasks
// @Accept json
// @Produce json
// @Security BearerAuth
// @Security ApiKeyAuth
// @Param request body CreateTaskRequest true "Task to create"
// @Success 201 {object} utils.APIResponse{data=models.Task} "Task created; assigned_to is a zero-valued object in this response"
// @Failure 400 {object} utils.APIResponse{error=utils.APIError} "VALIDATION_ERROR when a binding rule fails (error.details maps each failing field, by its Go struct field name such as Title or LabelIDs[0], to a message); BAD_REQUEST (message Invalid request format) when the body is not valid JSON or a value has the wrong JSON type; BAD_REQUEST when the assignee is deactivated or both lead_id and customer_id are given; INVALID_REFERENCE when a label id matches no label"
// @Failure 401 {object} utils.APIResponse{error=utils.APIError} "UNAUTHORIZED - missing or malformed Authorization header, or invalid, expired or revoked credentials"
// @Failure 403 {object} utils.APIResponse{error=utils.APIError} "FORBIDDEN: the caller does not hold tasks.create ('Only admin, support, and sales users can create tasks'); or a caller without tasks.assign_others named another user as assignee ('You can only assign tasks to yourself')"
// @Failure 404 {object} utils.APIResponse{error=utils.APIError} "NOT_FOUND - the assignee, or the lead, the customer or the deal (missing or hidden from the caller)"
// @Failure 429 {object} utils.APIResponse{error=utils.APIError} "TOO_MANY_REQUESTS - per-IP rate limit for authenticated traffic exceeded; error.details.retry_after is 60s"
// @Failure 500 {object} utils.APIResponse{error=utils.APIError} "INTERNAL_ERROR - unexpected failure; details are logged, never returned"
// @Router /tasks [post]
func (h *TaskHandler) Create(c *gin.Context) {
	logger := utils.LogHandlerStart(c, "TaskHandler.Create")

	currentUserID := c.GetUint("user_id")

	// Role-based access control
	if !hasPermission(c, permissions.TasksCreate) {
		utils.RespondForbidden(c, "Only admin, support, and sales users can create tasks")
		return
	}

	var req CreateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(err).SetType(gin.ErrorTypeBind)
		return
	}

	// Non-admin users can only assign tasks to themselves or other users in same hierarchy
	if !hasPermission(c, permissions.TasksAssignOthers) {
		if req.AssignedToID != currentUserID {
			utils.RespondForbidden(c, "You can only assign tasks to yourself")
			return
		}
	}

	task := &models.Task{
		Title:        req.Title,
		Description:  req.Description,
		Priority:     req.Priority,
		DueDate:      req.DueDate,
		AssignedToID: req.AssignedToID,
		LeadID:       req.LeadID,
		CustomerID:   req.CustomerID,
		DealID:       optionalID(req.DealID),
		Status:       models.TaskStatusPending,
	}

	if err := h.taskService.CreateWithLabels(task, req.LabelIDs, currentUserID); err != nil {
		logger.WithError(utils.LogError(err)).Error("Failed to create task")
		if errors.Is(err, apperrors.ErrAssigneeNotFound) ||
			errors.Is(err, apperrors.ErrLeadNotFound) ||
			errors.Is(err, apperrors.ErrDealNotFound) ||
			errors.Is(err, apperrors.ErrCustomerNotFound) {
			utils.RespondNotFound(c, err.Error())
		} else if errors.Is(err, apperrors.ErrLabelNotFound) {
			// A bad label id is a bad reference in the body, not a missing
			// resource at the requested path, so it is a 400 like the other
			// payload-level rejections here.
			utils.RespondError(c, http.StatusBadRequest, apperrors.CodeInvalidReference, err.Error(), nil)
		} else if errors.Is(err, apperrors.ErrInactiveUser) ||
			errors.Is(err, apperrors.ErrTaskLeadCustomerConflict) {
			utils.RespondBadRequest(c, err.Error())
		} else {
			utils.RespondInternalError(c)
		}
		return
	}

	redactTaskLinks(c, task)
	utils.LogHandlerResponse(logger, http.StatusCreated, task)
	utils.RespondSuccess(c, http.StatusCreated, task)
}

// Get godoc
// @Summary Get a task by ID
// @Description Retrieve one task with its assignee, lead, customer and labels. Needs tasks.view, checked by the handler first (every system role holds it: the admin one at scope all, the others at scope own). At scope all any task; at scope own only the tasks assigned to the caller (403 otherwise, checked after the task is found, so a missing id is 404 for every caller holding the key). lead_id and lead are omitted whenever the caller may not see the linked lead (leads.view at scope all: every lead; at scope own: the leads the caller owns; without it: none), decided again on every read. customer_id and customer are omitted whenever the caller does not hold customers.view (at any scope), decided again on every read. The same redaction applies to every task this API returns.
// @Tags tasks
// @Produce json
// @Security BearerAuth
// @Security ApiKeyAuth
// @Param id path int true "Task ID"
// @Success 200 {object} utils.APIResponse{data=models.Task} "The task"
// @Failure 400 {object} utils.APIResponse{error=utils.APIError} "BAD_REQUEST - the id is not an unsigned integer (0 is not rejected here)"
// @Failure 401 {object} utils.APIResponse{error=utils.APIError} "UNAUTHORIZED - missing or malformed Authorization header, or invalid, expired or revoked credentials"
// @Failure 403 {object} utils.APIResponse{error=utils.APIError} "FORBIDDEN: the caller does not hold tasks.view (Insufficient permissions); or a caller holding tasks.view at scope own asked for a task not assigned to it ('You can only view tasks assigned to you')"
// @Failure 404 {object} utils.APIResponse{error=utils.APIError} "NOT_FOUND - no live task with this id"
// @Failure 429 {object} utils.APIResponse{error=utils.APIError} "TOO_MANY_REQUESTS - per-IP rate limit for authenticated traffic exceeded; error.details.retry_after is 60s"
// @Failure 500 {object} utils.APIResponse{error=utils.APIError} "INTERNAL_ERROR - unexpected failure; details are logged, never returned"
// @Router /tasks/{id} [get]
func (h *TaskHandler) Get(c *gin.Context) {
	logger := utils.LogHandlerStart(c, "TaskHandler.Get")

	// The route carries no guard: tasks.view is decided here, before the id
	// is read, so a caller without it never learns whether a task exists.
	if denyWithoutPermission(c, permissions.TasksView) {
		return
	}

	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		utils.RespondBadRequest(c, "Invalid task ID")
		return
	}

	task, err := h.taskService.GetByID(uint(id))
	if err != nil {
		if apperrors.IsNotFound(err) {
			logger.WithError(utils.LogError(err)).Warn("Task not found")
			utils.RespondNotFound(c, "Task not found")
			return
		}
		logger.WithError(utils.LogError(err)).Error("Failed to retrieve task")
		utils.RespondInternalError(c)
		return
	}

	// Check permissions
	currentUserID := c.GetUint("user_id")

	// Admin can view all tasks
	// Non-admin users can only view tasks assigned to them
	if !hasPermissionOnAll(c, permissions.TasksView) && task.AssignedToID != currentUserID {
		utils.RespondForbidden(c, "You can only view tasks assigned to you")
		return
	}

	redactTaskLinks(c, task)
	utils.LogHandlerResponse(logger, http.StatusOK, task)
	utils.RespondSuccess(c, http.StatusOK, task)
}

// List godoc
// @Summary List tasks
// @Description One page of tasks. Needs tasks.view (every system role holds it: the admin one at scope all, the others at scope own). At scope all the caller sees every task and may use search and sorting. At scope own the caller is silently narrowed to the tasks assigned to it, and search, sort_by and sort_order are ignored, except with label_id, which is the one scope-own path that honours sort_by and sort_order. label_id filters to the tasks carrying that label; an unparseable or non-positive label_id is ignored, and an unknown one yields an empty page rather than 404. At scope all label_id, search, status, priority and sort_by/sort_order all combine (ANDed) in one query applied before offset and limit. search is a literal substring matched against title or description (the characters %, _, ! and backslash match only themselves), case-insensitive per the column collation (MySQL/MariaDB defaults; ASCII letters only on SQLite). An unknown sort_by is ignored (unsorted, ascending id) and any sort_order other than asc or desc falls back to asc. Pagination: page (1-based) overrides offset when greater than 0; offset defaults to 0; limit defaults to 20, non-positive or unparseable values fall back to the default and anything above 100 is clamped to 100. assigned_to is filled on every GET /tasks path. lead_id and lead are omitted whenever the caller may not see the linked lead (leads.view at scope all: every lead; at scope own: the leads the caller owns; without it: none), decided again on every read. customer_id and customer are omitted whenever the caller does not hold customers.view (at any scope), decided again on every read.
// @Description status (#427) takes exactly one of pending, in_progress, completed or cancelled, and priority exactly one of low, medium or high, both matched case-sensitively. An empty value is ignored, a repeated parameter uses its first value, and any other value (done, Completed, urgent, HIGH, ...) is 400 VALIDATION_ERROR before anything is read, with error.details keyed by the offending parameter name(s) and the value not echoed. The filters are applied in the query before offset and limit, so tasks, total and meta count only the filtered set. At tasks.view scope all they combine with each other, with label_id, with search and with sort_by/sort_order, all ANDed. At scope own they narrow only the caller's own tasks, combine with label_id, ignore search, and honour sort_by/sort_order only together with label_id (ascending id order otherwise).
// @Tags tasks
// @Produce json
// @Security BearerAuth
// @Security ApiKeyAuth
// @Param page query int false "Page number (1-based); overrides offset when greater than 0"
// @Param offset query int false "Number of tasks to skip" default(0)
// @Param limit query int false "Page size; clamped to 100" default(20)
// @Param status query string false "Only tasks in this status (exact, case-sensitive match); empty is ignored, any other value is 400. Combines with priority, label_id and, at tasks.view scope all, search and the sort; at scope own the caller is still narrowed to its own tasks" Enums(pending, in_progress, completed, cancelled)
// @Param priority query string false "Only tasks with this priority (exact, case-sensitive match); empty is ignored, any other value is 400. Combines with status, label_id and, at tasks.view scope all, search and the sort; at scope own the caller is still narrowed to its own tasks" Enums(low, medium, high)
// @Param sort_by query string false "Sort column (tasks.view at scope all, or any scope with label_id); unknown values are ignored" Enums(created_at, updated_at, title, status, priority, due_date)
// @Param sort_order query string false "Sort direction; anything else falls back to asc" Enums(asc, desc) default(asc)
// @Param search query string false "Literal substring matched against title and description (tasks.view at scope all only; combined with label_id, status, priority and the sort)"
// @Param label_id query int false "Only tasks carrying this label; a caller at tasks.view scope own still sees only its own tasks"
// @Success 200 {object} utils.APIResponse{data=TaskListData,meta=utils.APIMeta} "One page of tasks; meta carries page, per_page, total and total_pages"
// @Failure 400 {object} utils.APIResponse{error=utils.APIError} "VALIDATION_ERROR - status or priority is not one of the listed values (error.details is keyed by the offending parameter name; the value is not echoed)"
// @Failure 401 {object} utils.APIResponse{error=utils.APIError} "UNAUTHORIZED - missing or malformed Authorization header, or invalid, expired or revoked credentials"
// @Failure 403 {object} utils.APIResponse{error=utils.APIError} "FORBIDDEN - the caller does not hold tasks.view (every system role does; a custom role needs it)"
// @Failure 429 {object} utils.APIResponse{error=utils.APIError} "TOO_MANY_REQUESTS - per-IP rate limit for authenticated traffic exceeded; error.details.retry_after is 60s"
// @Failure 500 {object} utils.APIResponse{error=utils.APIError} "INTERNAL_ERROR - unexpected failure; details are logged, never returned"
// @Router /tasks [get]
func (h *TaskHandler) List(c *gin.Context) {
	logger := utils.LogHandlerStart(c, "TaskHandler.List")

	currentUserID := c.GetUint("user_id")
	seesEveryTask := hasPermissionOnAll(c, permissions.TasksView)

	// Support both page-based and offset-based pagination
	page, _ := strconv.Atoi(c.DefaultQuery("page", "0"))
	offset, limit := utils.ParseOffsetLimit(c)

	// Convert page to offset if page is provided
	if page > 0 {
		offset = (page - 1) * limit
	}

	// Parse and validate sort parameters
	sortBy := c.Query("sort_by")
	sortOrder := c.DefaultQuery("sort_order", "asc")

	allowedSortColumns := map[string]bool{
		"created_at": true,
		"updated_at": true,
		"title":      true,
		"status":     true,
		"priority":   true,
		"due_date":   true,
	}

	if !allowedSortColumns[sortBy] {
		sortBy = ""
	}
	if sortOrder != "asc" && sortOrder != "desc" {
		sortOrder = "asc"
	}

	search := c.Query("search")

	// Optional status and priority filters (#427). c.Query takes the first
	// value of a repeated parameter, and an empty value counts as absent (the
	// list page sends status= for "All"). The match is exact and
	// case-sensitive, checked here before any query because MySQL's default
	// collation would compare case-insensitively. The values are never echoed
	// or logged.
	status := c.Query("status")
	priority := c.Query("priority")
	invalid := gin.H{}
	if status != "" && !models.TaskStatus(status).IsValid() {
		invalid["status"] = "must be one of pending, in_progress, completed, cancelled"
	}
	if priority != "" && !models.TaskPriority(priority).IsValid() {
		invalid["priority"] = "must be one of low, medium, high"
	}
	if len(invalid) > 0 {
		logger.WithField("invalid_parameters", len(invalid)).Warn("Invalid task list filter")
		utils.RespondValidationError(c, invalid)
		return
	}

	// A label filter is applied before anything else, and for every role: it is
	// a narrowing of the same list, so it composes with the assignee scoping
	// instead of replacing it. A malformed or non-positive value is treated as
	// "no filter" rather than as an error, matching how sort_by is handled.
	var labelID uint
	if raw := c.Query("label_id"); raw != "" {
		if parsed, parseErr := strconv.ParseUint(raw, 10, 32); parseErr == nil && parsed > 0 {
			labelID = uint(parsed)
		}
	}

	var tasks []models.Task
	var total int64
	var err error

	// One list path: every parameter the caller may use is ANDed. An admin
	// gets label_id, search, status, priority and the sort combined; every
	// other caller is narrowed to its own tasks, without search, and with the
	// sort only together with label_id (ascending id order otherwise).
	filter := repository.TaskListFilter{
		LabelID:  labelID,
		Status:   status,
		Priority: priority,
	}
	filterSortBy, filterSortOrder := sortBy, sortOrder
	if seesEveryTask {
		filter.Search = search
	} else {
		assigneeID := currentUserID
		filter.AssigneeID = &assigneeID
		if labelID == 0 {
			filterSortBy, filterSortOrder = "", ""
		}
	}
	tasks, total, err = h.taskService.ListFiltered(filter, offset, limit, filterSortBy, filterSortOrder)

	if err != nil {
		logger.WithError(utils.LogError(err)).Error("Failed to list tasks")
		utils.RespondInternalError(c)
		return
	}
	redactTaskLinksOfPage(c, tasks)

	meta := &utils.APIMeta{
		RequestID:  c.GetString("request_id"),
		Page:       (offset / limit) + 1,
		PerPage:    limit,
		Total:      total,
		TotalPages: (total + int64(limit) - 1) / int64(limit),
	}

	responseData := gin.H{"tasks": tasks, "total": total}
	utils.LogHandlerResponse(logger, http.StatusOK, responseData)
	utils.RespondSuccessWithMeta(c, http.StatusOK, responseData, meta)
}

// ListMyTasks godoc
// @Summary List tasks assigned to the current user
// @Description One page of the tasks assigned to the caller, in ascending id order. Needs tasks.view at any scope (every system role holds it); a caller at scope all also sees only its own tasks here. No sorting, search or label filter. Pagination as on GET /tasks (page overrides offset; limit default 20, clamped to 100). assigned_to is a zero-valued object on this endpoint (the assignee is not loaded). lead_id and lead are omitted whenever the caller may not see the linked lead (leads.view at scope all: every lead; at scope own: the leads the caller owns; without it: none), decided again on every read. customer_id and customer are omitted whenever the caller does not hold customers.view (at any scope), decided again on every read.
// @Tags tasks
// @Produce json
// @Security BearerAuth
// @Security ApiKeyAuth
// @Param page query int false "Page number (1-based); overrides offset when greater than 0"
// @Param offset query int false "Number of tasks to skip" default(0)
// @Param limit query int false "Page size; clamped to 100" default(20)
// @Success 200 {object} utils.APIResponse{data=TaskListData,meta=utils.APIMeta} "One page of the caller's tasks"
// @Failure 401 {object} utils.APIResponse{error=utils.APIError} "UNAUTHORIZED - missing or malformed Authorization header, or invalid, expired or revoked credentials"
// @Failure 403 {object} utils.APIResponse{error=utils.APIError} "FORBIDDEN - the caller does not hold tasks.view (every system role does; a custom role needs it)"
// @Failure 429 {object} utils.APIResponse{error=utils.APIError} "TOO_MANY_REQUESTS - per-IP rate limit for authenticated traffic exceeded; error.details.retry_after is 60s"
// @Failure 500 {object} utils.APIResponse{error=utils.APIError} "INTERNAL_ERROR - unexpected failure; details are logged, never returned"
// @Router /tasks/my [get]
func (h *TaskHandler) ListMyTasks(c *gin.Context) {
	logger := utils.LogHandlerStart(c, "TaskHandler.ListMyTasks")

	currentUserID := c.GetUint("user_id")

	// Support both page-based and offset-based pagination
	page, _ := strconv.Atoi(c.DefaultQuery("page", "0"))
	offset, limit := utils.ParseOffsetLimit(c)

	// Convert page to offset if page is provided
	if page > 0 {
		offset = (page - 1) * limit
	}

	tasks, total, err := h.taskService.GetByAssignee(currentUserID, offset, limit)
	if err != nil {
		logger.WithError(utils.LogError(err)).Error("Failed to list my tasks")
		utils.RespondInternalError(c)
		return
	}
	redactTaskLinksOfPage(c, tasks)

	meta := &utils.APIMeta{
		RequestID:  c.GetString("request_id"),
		Page:       (offset / limit) + 1,
		PerPage:    limit,
		Total:      total,
		TotalPages: (total + int64(limit) - 1) / int64(limit),
	}

	responseData := gin.H{"tasks": tasks, "total": total}
	utils.LogHandlerResponse(logger, http.StatusOK, responseData)
	utils.RespondSuccessWithMeta(c, http.StatusOK, responseData, meta)
}

// upcomingTasksDefaultDays, upcomingTasksMaxDays and upcomingTasksMaxResults
// bound GET /tasks/upcoming. The day count is clamped rather than rejected, in
// keeping with the other list parameters here, and the result count is capped
// so the endpoint can never be turned into an unbounded table scan by widening
// the window.
const (
	upcomingTasksDefaultDays = 7
	upcomingTasksMaxDays     = 90
	upcomingTasksMaxResults  = 100
)

// GetUpcoming godoc
// @Summary List tasks due in the next N days
// @Description The open tasks whose due date falls between now and N days from now, as a bare array ordered by due date ascending (then id). Needs tasks.view (every system role holds it): at scope all every assignee's tasks, at scope own only the tasks assigned to the caller. Completed and cancelled tasks and tasks without a due date are excluded; the window starts at the current instant, so overdue tasks are NOT included. An absent, unparseable or non-positive days value falls back to 7, and anything above 90 is clamped to 90 rather than rejected. At most 100 tasks are returned and there is no pagination. Labels are not loaded here (labels is omitted). lead_id and lead are omitted whenever the caller may not see the linked lead (leads.view at scope all: every lead; at scope own: the leads the caller owns; without it: none), decided again on every read. customer_id and customer are omitted whenever the caller does not hold customers.view (at any scope), decided again on every read.
// @Tags tasks
// @Produce json
// @Security BearerAuth
// @Security ApiKeyAuth
// @Param days query int false "Size of the look-ahead window in days; clamped to 1-90" minimum(1) maximum(90) default(7)
// @Success 200 {object} utils.APIResponse{data=[]models.Task} "Up to 100 upcoming tasks; an empty array when none"
// @Failure 401 {object} utils.APIResponse{error=utils.APIError} "UNAUTHORIZED - missing or malformed Authorization header, or invalid, expired or revoked credentials"
// @Failure 403 {object} utils.APIResponse{error=utils.APIError} "FORBIDDEN - the caller does not hold tasks.view (every system role does; a custom role needs it)"
// @Failure 429 {object} utils.APIResponse{error=utils.APIError} "TOO_MANY_REQUESTS - per-IP rate limit for authenticated traffic exceeded; error.details.retry_after is 60s"
// @Failure 500 {object} utils.APIResponse{error=utils.APIError} "INTERNAL_ERROR - unexpected failure; details are logged, never returned"
// @Router /tasks/upcoming [get]
func (h *TaskHandler) GetUpcoming(c *gin.Context) {
	logger := utils.LogHandlerStart(c, "TaskHandler.GetUpcoming")

	days := upcomingTasksDefaultDays
	if raw := c.Query("days"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			days = parsed
		}
	}
	if days > upcomingTasksMaxDays {
		days = upcomingTasksMaxDays
	}

	from := time.Now()
	to := from.AddDate(0, 0, days)

	var tasks []models.Task
	var err error
	if hasPermissionOnAll(c, permissions.TasksView) {
		tasks, err = h.taskService.GetDueWithin(from, to, upcomingTasksMaxResults)
	} else {
		tasks, err = h.taskService.GetDueWithinByAssignee(c.GetUint("user_id"), from, to, upcomingTasksMaxResults)
	}
	if err != nil {
		logger.WithError(utils.LogError(err)).Error("Failed to list upcoming tasks")
		utils.RespondInternalError(c)
		return
	}
	if tasks == nil {
		tasks = []models.Task{}
	}
	redactTaskLinksOfPage(c, tasks)

	utils.LogHandlerResponse(logger, http.StatusOK, tasks)
	utils.RespondSuccess(c, http.StatusOK, tasks)
}

// ListByDeal godoc
// @Summary List a deal's tasks
// @Description One page of the live tasks linked to the deal, with their assignee, labels, lead and deal loaded. Needs deals.view (route guard) and tasks.view (checked by the handler). deals.view at scope all opens any deal, at scope own only the deals the caller owns (another owner's deal is 403); tasks.view at scope all returns every task of the deal, at scope own only the tasks assigned to the caller, filtered in the query, so total and meta.total count only those. The admin system role holds both at scope all, the sales system role both at scope own; the support and customer system roles do not hold deals.view and are refused. The unsorted order is ascending id; with sort_by the order is that column, then id in the same direction, and a sort_order other than asc or desc becomes desc. lead_id and lead are omitted whenever the caller may not see the linked lead (leads.view at scope all: every lead; at scope own: the leads the caller owns; without it: none), decided again on every read. customer_id and customer are omitted whenever the caller does not hold customers.view (at any scope), decided again on every read.
// @Tags tasks
// @Produce json
// @Security BearerAuth
// @Security ApiKeyAuth
// @Param id path int true "Deal ID"
// @Param page query int false "1-based page number; when greater than 0 it overrides offset (offset = (page-1) x limit). Non-numeric values are ignored"
// @Param offset query int false "Number of rows to skip; negative or non-numeric values fall back to 0" default(0)
// @Param limit query int false "Page size; 0, negative or non-numeric values fall back to 20, values above 100 are clamped to 100" default(20)
// @Param sort_by query string false "Sort column" Enums(id, title, status, priority, due_date, assigned_to_id, created_at, updated_at)
// @Param sort_order query string false "Sort direction, applied only with sort_by; any other value becomes desc" Enums(asc, desc) default(desc)
// @Success 200 {object} utils.APIResponse{data=TaskListData,meta=utils.APIMeta} "One page of the deal's tasks"
// @Failure 400 {object} utils.APIResponse{error=utils.APIError} "BAD_REQUEST: id is not an unsigned integer ('Invalid deal ID') or sort_by is not an allowed column ('Invalid sort column')"
// @Failure 401 {object} utils.APIResponse{error=utils.APIError} "UNAUTHORIZED - missing or malformed Authorization header, or invalid, expired or revoked credentials"
// @Failure 403 {object} utils.APIResponse{error=utils.APIError} "FORBIDDEN: the caller does not hold deals.view, or does not hold tasks.view (Insufficient permissions); or a caller holding deals.view at scope own asked about a deal it does not own ('You can only view your own deals')"
// @Failure 404 {object} utils.APIResponse{error=utils.APIError} "NOT_FOUND: no live deal has this id ('Deal not found')"
// @Failure 429 {object} utils.APIResponse{error=utils.APIError} "TOO_MANY_REQUESTS - per-IP rate limit for authenticated traffic exceeded; error.details.retry_after is 60s"
// @Failure 500 {object} utils.APIResponse{error=utils.APIError} "INTERNAL_ERROR - unexpected failure; details are logged, never returned"
// @Router /deals/{id}/tasks [get]
func (h *TaskHandler) ListByDeal(c *gin.Context) {
	logger := utils.LogHandlerStart(c, "TaskHandler.ListByDeal")

	// The route guard is deals.view; what comes back are tasks, so tasks.view
	// is needed as well and decides which of the deal's tasks are returned.
	if denyWithoutPermission(c, permissions.TasksView) {
		return
	}

	id, ok := pathID(c, "Invalid deal ID")
	if !ok {
		return
	}
	offset, limit, sortBy, sortOrder, ok := listParams(c, "tasks")
	if !ok {
		return
	}

	tasks, total, err := h.taskService.ListByDeal(dealTaskViewer(c), id, offset, limit, sortBy, sortOrder)
	if err != nil {
		switch {
		case errors.Is(err, apperrors.ErrDealNotFound):
			logger.WithError(utils.LogError(err)).Warn("Deal not found")
			utils.RespondNotFound(c, "Deal not found")
		case errors.Is(err, apperrors.ErrForbidden):
			logger.WithError(utils.LogError(err)).Warn("Deal access refused")
			utils.RespondForbidden(c, "You can only view your own deals")
		default:
			logger.WithError(utils.LogError(err)).Error("Failed to list the tasks of a deal")
			utils.RespondInternalError(c)
		}
		return
	}
	if tasks == nil {
		tasks = []models.Task{}
	}
	redactTaskLinksOfPage(c, tasks)

	responseData := gin.H{"tasks": tasks, "total": total}
	utils.LogHandlerResponse(logger, http.StatusOK, responseData)
	utils.RespondSuccessWithMeta(c, http.StatusOK, responseData, pageMeta(c, offset, limit, total))
}

// redactTaskLinks removes the lead, the deal and the customer the caller may
// not see from a task about to be returned. Every handler answering with a
// task goes through this or redactTaskLinksOfPage.
func redactTaskLinks(c *gin.Context, task *models.Task) {
	service.RedactTaskLead(leadViewer(c), task)
	service.RedactTaskDeal(dealViewer(c), task)
	service.RedactTaskCustomer(customerViewer(c), task)
}

// redactTaskLinksOfPage is redactTaskLinks for a page of tasks.
func redactTaskLinksOfPage(c *gin.Context, tasks []models.Task) {
	service.RedactTaskLeads(leadViewer(c), tasks)
	service.RedactTaskDeals(dealViewer(c), tasks)
	service.RedactTaskCustomers(customerViewer(c), tasks)
}

// Update godoc
// @Summary Update a task
// @Description Partially update a task: absent or empty fields are left unchanged (title, description, due_date, lead_id and customer_id cannot be cleared this way). Needs tasks.update (every system role holds it: the admin one at scope all, the others at scope own): at scope all any task, at scope own only the tasks assigned to the caller. Changing assigned_to_id needs tasks.assign_others (the admin system role holds it); sending the current assignee back is not a reassignment. A completed task cannot be moved to another status. A task cannot link both a lead and a customer. A lead_id that is sent must name a lead the caller may see (a hidden lead is 404 like a missing one), even when it equals the stored link, so sending lead ids cannot reveal a hidden link; a stored link is kept unchecked when both link fields are absent. A customer_id that is sent must name a customer the caller may view (customers.view at any scope); a hidden customer is 404 exactly like a missing one (unknown customer_id N: customer not found), even when it equals the stored link. Sending customer_id without lead_id replaces the association: the lead link is cleared and the customer link set after validation, whether or not the caller could see the old lead; a customer-only request refused this way changes nothing, so the stored lead link stays in place. deal_id is independent of those links: absent keeps the stored link unchecked; an id must name a live deal the caller may see, closed deals included (a hidden deal is 404 like a missing one), even when it equals the stored link; 0 clears the link when the caller may see the stored deal (a caller holding deals.view at scope all also when that deal was deleted), and answers 200 and keeps the link when it is hidden from the caller, so a clear can neither reveal nor sever it. label_ids, when present, replaces the whole label set (an empty array clears it); absent leaves the labels untouched; any id that matches no label rejects the whole request. The order of checks: id, body binding, task lookup, ownership, reassignment permission, then assignee, lead, customer, conflict, completed status, deal, labels; any failure leaves the task unchanged. No automation event is produced. When the update changed at least one stored value of the task, or label_ids named another set of labels than the stored one (order and repeats do not matter), a task.updated webhook event (one delivery per active endpoint subscribed to it) is written in the same transaction; an update that sends only the stored values writes none. lead_id and lead are omitted whenever the caller may not see the linked lead (leads.view at scope all: every lead; at scope own: the leads the caller owns; without it: none), decided again on every read. customer_id and customer are omitted whenever the caller does not hold customers.view (at any scope), decided again on every read.
// @Tags tasks
// @Accept json
// @Produce json
// @Security BearerAuth
// @Security ApiKeyAuth
// @Param id path int true "Task ID"
// @Param request body UpdateTaskRequest true "Fields to change"
// @Success 200 {object} utils.APIResponse{data=models.Task} "The updated task"
// @Failure 400 {object} utils.APIResponse{error=utils.APIError} "BAD_REQUEST when the id is not an unsigned integer (0 is not rejected here), the new assignee is deactivated, the task would link both a lead and a customer, or a completed task would change status; VALIDATION_ERROR when a binding rule fails (error.details maps each failing field, by its Go struct field name such as Title or LabelIDs[0], to a message); BAD_REQUEST (message Invalid request format) when the body is not valid JSON or a value has the wrong JSON type; INVALID_REFERENCE when a label id matches no label"
// @Failure 401 {object} utils.APIResponse{error=utils.APIError} "UNAUTHORIZED - missing or malformed Authorization header, or invalid, expired or revoked credentials"
// @Failure 403 {object} utils.APIResponse{error=utils.APIError} "FORBIDDEN: the caller does not hold tasks.update (Insufficient permissions); a caller holding tasks.update at scope own tried to update a task not assigned to it ('You can only update tasks assigned to you'); or a caller without tasks.assign_others tried to change the assignee ('Only admins can reassign tasks')"
// @Failure 404 {object} utils.APIResponse{error=utils.APIError} "NOT_FOUND - the task, the new assignee, or the lead, the customer or the deal (missing or hidden from the caller)"
// @Failure 429 {object} utils.APIResponse{error=utils.APIError} "TOO_MANY_REQUESTS - per-IP rate limit for authenticated traffic exceeded; error.details.retry_after is 60s"
// @Failure 500 {object} utils.APIResponse{error=utils.APIError} "INTERNAL_ERROR - unexpected failure; details are logged, never returned"
// @Router /tasks/{id} [put]
func (h *TaskHandler) Update(c *gin.Context) {
	logger := utils.LogHandlerStart(c, "TaskHandler.Update")

	currentUserID := c.GetUint("user_id")

	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		utils.RespondBadRequest(c, "Invalid task ID")
		return
	}

	var req UpdateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(err).SetType(gin.ErrorTypeBind)
		return
	}

	// Get existing task
	task, err := h.taskService.GetByID(uint(id))
	if err != nil {
		if apperrors.IsNotFound(err) {
			logger.WithError(utils.LogError(err)).Warn("Task not found")
			utils.RespondNotFound(c, "Task not found")
			return
		}
		logger.WithError(utils.LogError(err)).Error("Failed to load task")
		utils.RespondInternalError(c)
		return
	}

	// Check permissions
	// Admin can update any task
	// Non-admin users can only update tasks assigned to them
	if !hasPermissionOnAll(c, permissions.TasksUpdate) && task.AssignedToID != currentUserID {
		utils.RespondForbidden(c, "You can only update tasks assigned to you")
		return
	}

	// Apply updates
	if req.Title != "" {
		task.Title = req.Title
	}
	if req.Description != "" {
		task.Description = req.Description
	}
	if req.Status != "" {
		task.Status = req.Status
	}
	if req.Priority != "" {
		task.Priority = req.Priority
	}
	if req.DueDate != nil {
		task.DueDate = req.DueDate
	}
	// Only an actual change of assignee counts as a reassignment; clients routinely
	// echo back the current assigned_to_id when editing other fields.
	if req.AssignedToID != 0 && req.AssignedToID != task.AssignedToID {
		if !hasPermission(c, permissions.TasksAssignOthers) {
			utils.RespondForbidden(c, "Only admins can reassign tasks")
			return
		}
		task.AssignedToID = req.AssignedToID
	}
	if req.LeadID != nil {
		task.LeadID = req.LeadID
	}
	if req.CustomerID != nil {
		task.CustomerID = req.CustomerID
		if req.LeadID == nil {
			// A customer-only request replaces the association, regardless of
			// whether the caller could see the previous lead. A conflict here
			// would disclose the presence of a redacted lead link. The service
			// checks the customer before any write, so a customer the caller
			// may not view is refused with nothing stored and the stored lead
			// link is kept.
			task.LeadID = nil
		}
	}
	// Absent keeps the stored link; 0 is a clear, which the service applies only
	// when the caller may see the stored deal.
	if req.DealID != nil {
		task.DealID = optionalID(req.DealID)
	}

	if err := h.taskService.UpdateWithLabels(task, req.LabelIDs, req.LeadID != nil, req.DealID != nil, req.CustomerID != nil, currentUserID); err != nil {
		logger.WithError(utils.LogError(err)).Error("Failed to update task")
		if errors.Is(err, apperrors.ErrAssigneeNotFound) ||
			errors.Is(err, apperrors.ErrLeadNotFound) ||
			errors.Is(err, apperrors.ErrDealNotFound) ||
			errors.Is(err, apperrors.ErrCustomerNotFound) {
			utils.RespondNotFound(c, err.Error())
		} else if errors.Is(err, apperrors.ErrLabelNotFound) {
			utils.RespondError(c, http.StatusBadRequest, apperrors.CodeInvalidReference, err.Error(), nil)
		} else if errors.Is(err, apperrors.ErrInactiveUser) ||
			errors.Is(err, apperrors.ErrTaskLeadCustomerConflict) ||
			errors.Is(err, apperrors.ErrCompletedTaskModify) {
			utils.RespondBadRequest(c, err.Error())
		} else {
			utils.RespondInternalError(c)
		}
		return
	}

	redactTaskLinks(c, task)
	utils.LogHandlerResponse(logger, http.StatusOK, task)
	utils.RespondSuccess(c, http.StatusOK, task)
}

// Delete godoc
// @Summary Delete a task
// @Description Soft-delete a task. Needs tasks.delete (the admin system role holds it), checked by the handler before the id is parsed, so a caller without it always receives 403. The task's label links stay in the join table but the task no longer appears anywhere (and no longer counts towards a label's task_count). A task.deleted webhook event (one delivery per active endpoint subscribed to it, including endpoints that never received an event for the task) is written in the same transaction as the soft delete, after the task row is re-read under lock; a delete that loses a race with another delete of the same task answers 404 and writes no event.
// @Tags tasks
// @Produce json
// @Security BearerAuth
// @Security ApiKeyAuth
// @Param id path int true "Task ID"
// @Success 204 "Task deleted; no body"
// @Failure 400 {object} utils.APIResponse{error=utils.APIError} "BAD_REQUEST - the id is not an unsigned integer (0 is not rejected here)"
// @Failure 401 {object} utils.APIResponse{error=utils.APIError} "UNAUTHORIZED - missing or malformed Authorization header, or invalid, expired or revoked credentials"
// @Failure 403 {object} utils.APIResponse{error=utils.APIError} "FORBIDDEN: the caller does not hold tasks.delete ('Only administrators can delete tasks')"
// @Failure 404 {object} utils.APIResponse{error=utils.APIError} "NOT_FOUND - no live task with this id"
// @Failure 429 {object} utils.APIResponse{error=utils.APIError} "TOO_MANY_REQUESTS - per-IP rate limit for authenticated traffic exceeded; error.details.retry_after is 60s"
// @Failure 500 {object} utils.APIResponse{error=utils.APIError} "INTERNAL_ERROR - unexpected failure; details are logged, never returned"
// @Router /tasks/{id} [delete]
func (h *TaskHandler) Delete(c *gin.Context) {
	logger := utils.LogHandlerStart(c, "TaskHandler.Delete")

	// Only admin users can delete tasks
	if !hasPermission(c, permissions.TasksDelete) {
		utils.RespondForbidden(c, "Only administrators can delete tasks")
		return
	}

	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		utils.RespondBadRequest(c, "Invalid task ID")
		return
	}

	if err := h.taskService.Delete(uint(id)); err != nil {
		if apperrors.IsNotFound(err) {
			logger.WithError(utils.LogError(err)).Warn("Task not found")
			utils.RespondNotFound(c, "Task not found")
			return
		}
		logger.WithError(utils.LogError(err)).Error("Failed to delete task")
		utils.RespondInternalError(c)
		return
	}

	utils.LogHandlerResponse(logger, http.StatusNoContent, nil)
	c.Status(http.StatusNoContent)
}
