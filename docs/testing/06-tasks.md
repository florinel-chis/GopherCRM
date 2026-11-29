# Task Management — Test Cases

Playwright end-to-end cases for the Tasks area: the list and calendar views, the create/edit form,
the detail page, deletion, the page-local filter controls, search, sorting, due-date handling, the
"my tasks" endpoint and the bulk status endpoint. Every **Expected** below states what the build
does **today**, including behaviour that is wrong; where the behaviour is defective a **Known
issue** line names it. Several cases therefore assert an unhelpful outcome on purpose — they are
regression anchors, not endorsements.

**Sources**

- `docs/reference/features.md` section 6 (rows 6.1–6.9) and the Gap Summary (G18, G33, G34)
- `docs/reference/roadmap.md`
- `gocrm-ui/src/pages/tasks/TaskList.tsx`, `TaskForm.tsx`, `TaskDetail.tsx`
- `gocrm-ui/src/api/endpoints/tasks.ts`, `gocrm-ui/src/api/client.ts`, `gocrm-ui/src/types/index.ts`
- `gocrm-ui/src/routes/index.tsx`, `gocrm-ui/src/layouts/MainLayout.tsx`,
  `gocrm-ui/src/components/DataTable.tsx`, `gocrm-ui/src/components/form/FormDatePicker.tsx`
- `internal/handler/task_handler.go`, `internal/handler/bulk_handler.go`,
  `internal/handler/routes.go`, `cmd/main.go`
- `internal/service/task_service.go`, `internal/models/task.go`
- `gocrm-ui/e2e/tests/admin-tasks.spec.ts`, `gocrm-ui/e2e/screenshots/06-tasks.spec.ts`,
  `gocrm-ui/e2e/pages/tasks.page.ts`, `gocrm-ui/e2e/fixtures/admin-user.ts`

**Constraints**

- `SetupTaskRoutes` (`internal/handler/routes.go`) installs **no** `RequireRole` guard on the
  `/tasks` group, and the `Tasks` sidebar entry (the `title: 'Tasks'` item in `gocrm-ui/src/layouts/MainLayout.tsx`) and the `tasks/*` routes ask for
  `tasks.view`, which all four system roles hold. Every authenticated system role, customer
  included, can open `/tasks`; a custom role without the key is redirected to `/unauthorized`. Role differences on that group are
  enforced inside the handlers only. The one guarded route it registers is the deal sub-list
  `GET /deals/:id/tasks`, limited to admin and sales.
- The non-admin cases need sales, support and customer accounts. They must be created through the
  admin-guarded `POST /users` with `generateUserData()` from `e2e/fixtures/admin-user.ts` (never a
  hardcoded address): `APIClient.createUser` in `gocrm-ui/e2e/helpers/sso.ts` does that through the
  admin's session and `APIClient.login` signs the account in, so those cases are planned against
  `admin-tasks.spec.ts`.
- Tasks are **not** subject to GDPR erasure: `TaskHandler.Delete` performs a plain GORM soft delete
  (`internal/service/task_service.go` `taskService.Delete`). Even so, a case must only delete tasks it created
  itself: the list is shared. `TasksPage.deleteTask(title)` takes the task's title, searches for it
  and acts on the matching row.
- `generateTaskData()` produces `title`, `description`, `priority`, `status` and a **future**
  `dueDate` (`YYYY-MM-DD`). It does not produce an assignee; see TC-TASK-008.

---

## 6.1 View Tasks List

### TC-TASK-001 — Load the task list as admin
- **Priority:** P1
- **Type:** functional
- **Preconditions:** Admin logged in; at least one task exists (create it with `generateTaskData()` plus an assignee, per TC-TASK-007).
- **Steps:**
  1. Navigate to `/tasks`.
  2. Wait for the network to settle.
- **Expected:** `GET /api/v1/tasks?page=1&limit=10` returns 200 with `{ tasks: [...], total: n }`. The `h4` heading "Tasks", the "Create Task" button, the list/calendar toggle and a table with the columns Title, Labels, Status, Priority, Assigned To, Due Date, Created, Actions are visible. The footer reads "1–10 of {total}".
- **Automation:** automated — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` "admin can view tasks list page"

### TC-TASK-002 — Assigned To column renders "Unassigned" for every task
- **Priority:** P1
- **Type:** regression
- **Preconditions:** Admin logged in; a task created with an explicit assignee (TC-TASK-007).
- **Steps:**
  1. Navigate to `/tasks`.
  2. Read the "Assigned To" cell of the row for the task just created.
- **Expected:** The cell reads `Unassigned`, even though the API response for that row carries a populated `assigned_to` user object and a non-zero `assigned_to_id`.
- **Known issue:** The backend serialises the assignee as `assigned_to`, from `Task.AssignedTo` (`internal/models/task.go`), while `transformTaskFromBackend` (`gocrm-ui/src/api/endpoints/tasks.ts`) overwrites `assigned_to` with the numeric id and never populates the `assignee` key the column reads (the `id: 'assignee'` column in `gocrm-ui/src/pages/tasks/TaskList.tsx`). Verified against the live API and against the committed capture `docs/assets/tasks/01-list.png`, where every row shows "Unassigned". Not recorded in reference/features.md row 6.1.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

### TC-TASK-003 — Page through the task list and change the page size
- **Priority:** P2
- **Type:** functional
- **Preconditions:** Admin logged in; more than 10 tasks exist.
- **Steps:**
  1. Navigate to `/tasks`.
  2. Click the next-page arrow.
  3. Set "Rows per page" to 25.
- **Expected:** Step 2 issues `GET /api/v1/tasks?page=2&limit=10`; step 3 issues `page=1&limit=25` (the handler converts `page` to an offset in `TaskHandler.List` (`internal/handler/task_handler.go`)). The footer count updates and no request is sent with `limit=0`.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

### TC-TASK-004 — Switch to the calendar view
- **Priority:** P2
- **Type:** functional
- **Preconditions:** Admin logged in; a task whose due date falls in the current month.
- **Steps:**
  1. Navigate to `/tasks`.
  2. Click the calendar toggle button (second button of the `ToggleButtonGroup`).
  3. Click the task chip inside the day cell matching its due date.
- **Expected:** A month grid headed `MMMM yyyy` with Previous / Today / Next buttons replaces the table. Only the tasks already fetched for the current page are placed on the grid — the calendar issues no separate request, so a task due this month but sitting on page 2 does not appear. Clicking the chip navigates to `/tasks/{id}`.
- **Known issue:** The calendar renders the current page of results rather than the month's tasks (`renderCalendarView` in `gocrm-ui/src/pages/tasks/TaskList.tsx`), which makes it silently incomplete. Not listed in reference/features.md.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

### TC-TASK-005 — Support user sees only tasks assigned to them
- **Priority:** P0
- **Type:** rbac
- **Preconditions:** Admin creates a support user with `generateUserData()` (role forced to `support`) and two tasks — one assigned to that user, one assigned to the admin. Support user logged in.
- **Steps:**
  1. Log in as the support user.
  2. Navigate to `/tasks`.
- **Expected:** `GET /api/v1/tasks` returns 200 but is narrowed to `GetByAssignee(currentUserID, …)` in `TaskHandler.List` (`internal/handler/task_handler.go`). Only the support user's own task is listed; `total` counts only their tasks. The "Create Task" button and the per-row edit and delete icons are still rendered — the frontend applies no role gating on this page.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended); the account comes from `APIClient.createUser` and `APIClient.login` (`gocrm-ui/e2e/helpers/sso.ts`)

### TC-TASK-006 — Customer role can open the Tasks page
- **Priority:** P0
- **Type:** rbac
- **Preconditions:** A customer account (self-registered via `/register`, which always yields `customer`). Customer logged in.
- **Steps:**
  1. Log in as the customer.
  2. Observe the sidebar.
  3. Click "Tasks".
- **Expected:** "Tasks" is present in the sidebar (the `title: 'Tasks'` item in `gocrm-ui/src/layouts/MainLayout.tsx` asks for `tasks.view`, which the customer role holds), `/tasks` renders, and `GET /api/v1/tasks` returns 200 with an empty task array for a customer who has never been assigned one. The "Create Task" button is visible even though `POST /tasks` will refuse the role (see TC-TASK-015).
- **Known issue:** Contrast with Tickets, whose sidebar entry and routes are role-gated. Tasks are visible to a role that cannot meaningfully use them.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended); the account comes from `APIClient.createUser` and `APIClient.login` (`gocrm-ui/e2e/helpers/sso.ts`)

---

## 6.2 Create Task

### TC-TASK-007 — Create a task with every form field populated
- **Priority:** P0
- **Type:** functional
- **Preconditions:** Admin logged in; task data from `generateTaskData()`.
- **Steps:**
  1. Navigate to `/tasks` and click "Create Task".
  2. Fill Title and Description.
  3. Select a Priority and a Status.
  4. Fill the Due Date input (`input[name="due_date"]`, `yyyy-MM-dd`).
  5. Open "Assign To (Optional)" and pick the first option.
  6. Click "Create Task".
- **Expected:** `POST /api/v1/tasks` returns **201**. The success snackbar reads "Task created successfully" and the app navigates to `/tasks`. The response body's `data.id` is the new task id.
- **Automation:** automated — `gocrm-ui/e2e/screenshots/06-tasks.spec.ts` "01 - tasks list" (via its `createTask` / `selectFirstAssignee` helpers)

### TC-TASK-008 — Submitting without an assignee is rejected despite the "(Optional)" label
- **Priority:** P0
- **Type:** negative
- **Preconditions:** Admin logged in.
- **Steps:**
  1. Navigate to `/tasks/new`.
  2. Fill Title, Description and Due Date; leave "Assign To (Optional)" untouched.
  3. Click "Create Task".
- **Expected:** `assigned_to_id` is omitted from the request body, `POST /api/v1/tasks` returns **400**, the error snackbar reads "Failed to create task" and the browser stays on `/tasks/new`. No task is created.
- **Known issue:** `CreateTaskRequest.AssignedToID` (`internal/handler/task_handler.go`) is `binding:"required"` while the field is labelled "Assign To (Optional)" (`gocrm-ui/src/pages/tasks/TaskForm.tsx`) and typed `assigned_to?: number` (`CreateTaskData` in `gocrm-ui/src/api/endpoints/tasks.ts`). `e2e/screenshots/06-tasks.spec.ts` documents the same contradiction in a code comment. Consequently `admin-tasks.spec.ts` "admin can create a new task successfully" and "admin can create task with minimal required data" assert `201` while never selecting an assignee — those two tests cannot pass against the current backend.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended; the two existing create tests need the assignee step added, and this case pins the 400)

### TC-TASK-009 — Title is required
- **Priority:** P1
- **Type:** validation
- **Preconditions:** Admin logged in.
- **Steps:**
  1. Navigate to `/tasks/new`.
  2. Click "Create Task" with an empty Title.
- **Expected:** The zod resolver blocks submission (`taskSchema.title.min(1, 'Title is required')` in `gocrm-ui/src/pages/tasks/TaskForm.tsx`). "Title is required" appears as helper text, no `POST /tasks` request is made and the URL stays `/tasks/new`.
- **Automation:** automated — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` "admin sees validation errors for invalid task data"

### TC-TASK-010 — Create tasks at each priority
- **Priority:** P1
- **Type:** functional
- **Preconditions:** Admin logged in.
- **Steps:**
  1. For each of low, medium, high: open `/tasks/new`, fill the form (including an assignee), select the priority and save.
  2. Return to `/tasks`.
- **Expected:** Each `POST /api/v1/tasks` returns 201 and the stored `priority` matches the selection. The list shows a Low (grey), Medium (blue) and High (red) chip respectively. Omitting priority entirely defaults to `medium` (`taskService.CreateWithLabels` (`internal/service/task_service.go`)).
- **Automation:** automated — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` "admin can create tasks with different priorities" (currently missing the assignee step, see TC-TASK-008)

### TC-TASK-011 — Status chosen on the create form is discarded
- **Priority:** P1
- **Type:** negative
- **Preconditions:** Admin logged in.
- **Steps:**
  1. Navigate to `/tasks/new`.
  2. Fill the form and set Status to "In Progress".
  3. Save, then open the new task's detail page.
- **Expected:** `POST /api/v1/tasks` returns 201 and the created task's status is **`pending`**, not `in_progress`. The detail page shows a "Pending" chip and a "Start Task" button.
- **Known issue:** `TaskHandler.Create` hard-codes `Status: models.TaskStatusPending` (`internal/handler/task_handler.go` `TaskHandler.Create`) and ignores the request field, but the create form offers all four statuses (`statusOptions` in `gocrm-ui/src/pages/tasks/TaskForm.tsx`) and `generateTaskData()` even randomises one. The field is decorative on create.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

### TC-TASK-012 — A due date in the past is accepted
- **Priority:** P2
- **Type:** validation
- **Preconditions:** Admin logged in.
- **Steps:**
  1. Navigate to `/tasks/new`.
  2. Fill Title and an assignee; set Due Date to yesterday.
  3. Save and open the task detail page.
- **Expected:** No client-side rejection — `FormDatePicker` only emits a `min` attribute when a `minDate` prop is supplied and `TaskForm` supplies none (the `<FormDatePicker` element in `gocrm-ui/src/pages/tasks/TaskForm.tsx`, the `minDate` prop in `gocrm-ui/src/components/form/FormDatePicker.tsx`) — and the backend performs no due-date validation. `POST /tasks` returns 201. The detail page shows a red "Overdue" chip and renders the due date in the error colour (`isOverdue` in `gocrm-ui/src/pages/tasks/TaskDetail.tsx`).
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

### TC-TASK-013 — Clearing the due date blocks submission
- **Priority:** P2
- **Type:** validation
- **Preconditions:** Admin logged in.
- **Steps:**
  1. Navigate to `/tasks/new`.
  2. Fill Title, then clear the Due Date input.
  3. Click "Create Task".
- **Expected:** `FormDatePicker` sets the field to `null`, `z.date()` rejects it, an inline error is shown under "Due Date" and no request is sent. The URL stays `/tasks/new`.
- **Known issue:** The model's `DueDate` is a nullable pointer and the API accepts a task with no due date, so the UI is stricter than the API here. A task created without a due date is not renderable in the list — see TC-TASK-034.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

### TC-TASK-014 — A non-admin cannot pick an assignee, so the create form is unusable for them
- **Priority:** P0
- **Type:** rbac
- **Preconditions:** A sales or support user created via admin `POST /users` with `generateUserData()`; that user logged in.
- **Steps:**
  1. Navigate to `/tasks/new`.
  2. Open the "Assign To (Optional)" autocomplete.
  3. Fill Title and Due Date and click "Create Task".
- **Expected:** `TaskForm` unconditionally issues `GET /api/v1/users?is_active=true` (`usersApi.getUsers({ is_active: true })` in `gocrm-ui/src/pages/tasks/TaskForm.tsx`), which is admin-only (`SetupUserRoutes` (`internal/handler/routes.go`)), so the request returns **403** and the autocomplete shows "No options". The submitted body has no `assigned_to_id`, so `POST /tasks` returns **400** with "Failed to create task". A sales or support user therefore cannot create a task through the UI at all, even though `TaskHandler.Create` (`internal/handler/task_handler.go`) explicitly permits both roles.
- **Known issue:** Not recorded in reference/features.md row 6.2. The backend intends non-admins to self-assign; the form has no "assign to me" affordance.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended); the account comes from `APIClient.createUser` and `APIClient.login` (`gocrm-ui/e2e/helpers/sso.ts`)

### TC-TASK-015 — Customer role is refused task creation by the API
- **Priority:** P0
- **Type:** rbac
- **Preconditions:** Customer account logged in.
- **Steps:**
  1. Navigate to `/tasks` and click "Create Task" (the button is rendered for every role).
  2. Fill Title and Due Date and submit.
- **Expected:** `POST /api/v1/tasks` returns **403** with the message "Only admin, support, and sales users can create tasks" (`internal/handler/task_handler.go` `TaskHandler.Create`). The UI shows the generic "Failed to create task" snackbar — the server's message is not surfaced — and stays on `/tasks/new`.
- **Known issue:** The route is reachable and the button visible for a role the handler always refuses; the frontend guards the `tasks/*` routes with `tasks.view` only (`requiredPermission="tasks.view"` in `gocrm-ui/src/routes/index.tsx`), which the customer role holds.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended); the account comes from `APIClient.createUser` and `APIClient.login` (`gocrm-ui/e2e/helpers/sso.ts`)

### TC-TASK-016 — Lead and customer links are not reachable from the UI
- **Priority:** P2
- **Type:** functional
- **Preconditions:** Admin logged in.
- **Steps:**
  1. Navigate to `/tasks/new` and inspect every field.
  2. Open an existing task's edit form and inspect every field.
- **Expected:** The form exposes Title, Description, Status, Priority, Due Date and Assign To only. There is no lead or customer picker, even though `CreateTaskRequest`/`UpdateTaskRequest` accept `lead_id` and `customer_id` and the service validates them and rejects setting both (`taskService.CreateWithLabels` (`internal/service/task_service.go`), `apperrors.ErrTaskLeadCustomerConflict` → 400). reference/features.md row 6.2 describes the form as having a "related lead/customer" field; it does not.
- **Known issue:** reference/features.md row 6.2 overstates the form. The lead/customer conflict rule can only be exercised through the API.
- **Automation:** blocked — UI does not expose the relation; API-level coverage lives in `internal/integration/task_integration_test.go`

---

## 6.3 Edit Task

### TC-TASK-017 — Admin edits a task's title
- **Priority:** P1
- **Type:** functional
- **Preconditions:** Admin logged in; a task created by the test (TC-TASK-007).
- **Steps:**
  1. Navigate to `/tasks` and click the edit (pencil) icon on that task's row.
  2. Clear the Title and type a new one.
  3. Click "Update Task".
- **Expected:** `PUT /api/v1/tasks/{id}` returns 200, the snackbar reads "Task updated successfully" and the app navigates back to `/tasks` with the new title in the row.
- **Automation:** automated — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` "admin can edit an existing
  task" (since 2026-09-23 it edits only its own task, found by a unique title, and asserts the new
  title persisted; it used to edit row 0)

### TC-TASK-018 — Drive a task through pending → in_progress → completed from the detail page
- **Priority:** P1
- **Type:** functional
- **Preconditions:** Admin logged in; a freshly created task (status `pending`).
- **Steps:**
  1. Open `/tasks/{id}`.
  2. Click "Start Task".
  3. Click "Complete".
- **Expected:** Each click issues `PUT /api/v1/tasks/{id}` with only `{status}` and returns 200 with the snackbar "Task status updated successfully". After step 2 the header chip reads "In Progress" (amber) and a "Task started" entry appears in Status History; after step 3 it reads "Completed" (green), the "Complete" and "Cancel Task" buttons disappear and a "Task completed" entry appears. `completed_at` is synthesised client-side from `updated_at` (`transformTaskFromBackend` in `gocrm-ui/src/api/endpoints/tasks.ts`) — the API has no such column.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended; the existing "admin can track task progress through status changes" only performs the pending → in_progress step through the edit form)

### TC-TASK-019 — Non-admin editing their own task while echoing the current assignee succeeds
- **Priority:** P0
- **Type:** regression
- **Preconditions:** Admin creates a support user and a task assigned to that user; support user logged in.
- **Steps:**
  1. Open `/tasks/{id}/edit` for the task assigned to the support user.
  2. Change the Description only.
  3. Click "Update Task".
- **Expected:** `PUT /api/v1/tasks/{id}` returns **200**, not 403, even when the body repeats the current `assigned_to_id`. `TaskHandler.Update` (`internal/handler/task_handler.go`) only treats an assignee change as a reassignment.
- **Known issue:** This was G30 in the reference/features.md Gap Summary — non-admins used to be 403'd for editing their own task. The Go regression test is `TestUpdateTask_NonAdminSameAssignee_Success`; there is no E2E equivalent.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended; a non-admin account from `APIClient.createUser`)

### TC-TASK-020 — Non-admin reassigning a task to another user is forbidden
- **Priority:** P0
- **Type:** rbac
- **Preconditions:** Admin creates a support user plus a second user, and a task assigned to the support user; support user logged in.
- **Steps:**
  1. Issue `PUT /api/v1/tasks/{id}` with `{"assigned_to_id": <other user id>}` using the authenticated request context.
- **Expected:** **403** with "Only admins can reassign tasks" (`internal/handler/task_handler.go` `TaskHandler.Update`). The stored assignee is unchanged.
- **Known issue:** Not reproducible through the UI: the edit form's assignee autocomplete is empty for non-admins (TC-TASK-014), so this must be driven at the API level.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended, API-level via `request` fixture)

### TC-TASK-021 — Admin reassigns a task to another user
- **Priority:** P1
- **Type:** functional
- **Preconditions:** Admin logged in; a task created by the test; a second active user created via `POST /users` with `generateUserData()`.
- **Steps:**
  1. Open `/tasks/{id}/edit`.
  2. Open "Assign To (Optional)" and select the second user.
  3. Click "Update Task".
- **Expected:** `PUT /api/v1/tasks/{id}` returns 200 and the stored `assigned_to_id` is the second user's id. The list still shows "Unassigned" in the Assigned To column (TC-TASK-002), so the change must be asserted on the response body, not on the table.
- **Known issue:** The edit form does not pre-select the current assignee, because the edit form in `gocrm-ui/src/pages/tasks/TaskForm.tsx` reads `task.assignee` (`setSelectedAssignee(task.assignee)`), a key the transform never populates. The autocomplete is blank when editing an assigned task, and leaving it blank sends no `assigned_to_id`, which the handler treats as "no reassignment" (`internal/handler/task_handler.go` `TaskHandler.Update`) — so the assignee survives, by luck rather than design.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

### TC-TASK-022 — A completed task cannot be moved to another status
- **Priority:** P1
- **Type:** negative
- **Preconditions:** Admin logged in; a task created by the test and driven to `completed` (TC-TASK-018).
- **Steps:**
  1. Open `/tasks/{id}/edit`.
  2. Change Status to "Pending".
  3. Click "Update Task".
- **Expected:** `PUT /api/v1/tasks/{id}` returns **400** ("cannot change status of completed task", `internal/service/task_service.go` `taskService.UpdateWithLabels` → `RespondBadRequest`). The snackbar reads "Failed to update task" and the browser stays on the edit form. Re-saving the same task without touching Status returns 200, because the rule only fires when the target status differs from `completed`.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

### TC-TASK-023 — Clearing the description does not clear it
- **Priority:** P2
- **Type:** negative
- **Preconditions:** Admin logged in; a task created with a non-empty description.
- **Steps:**
  1. Open `/tasks/{id}/edit`.
  2. Clear the Description textarea.
  3. Click "Update Task", then open `/tasks/{id}`.
- **Expected:** `PUT /api/v1/tasks/{id}` returns **200** with the success snackbar, but the description is unchanged — the detail page still shows the original text.
- **Known issue:** `TaskHandler.Update` applies a field only when it is non-empty (`if req.Description != ""` in `internal/handler/task_handler.go` `TaskHandler.Update`); the same applies to Title. There is no way to blank either field through the API. The UI reports success regardless.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

### TC-TASK-024 — Mark a task complete from the list row menu
- **Priority:** P2
- **Type:** functional
- **Preconditions:** Admin logged in; a pending and a completed task created by the test.
- **Steps:**
  1. Navigate to `/tasks` and sort by Title.
  2. Open "More actions for <pending task title>" (by mouse, or focus it and press Enter) and choose "Mark as Complete".
  3. Look for a menu button on the completed task's row.
- **Expected:** `PUT /api/v1/tasks/{thatId}` with `{status:"completed"}` returns 200, the snackbar reads "Task marked as completed", the tasks query is invalidated and the row's Status chip becomes "Completed". The click does not open the task's detail page. The completed task's row has no menu button. The menu holds only "Mark as Complete": view, edit and delete are the row's own icons.
- **Known issue:** Fixed in #114 — the menu button used to sit in the table toolbar, guarded by a selection nothing could set, so it never opened.
- **Automation:** automated (Vitest) — `src/pages/tasks/TaskList.rowActions.test.tsx`; browser case planned in `gocrm-ui/e2e/tests/admin-tasks.spec.ts`

---

## 6.4 Delete Task

### TC-TASK-025 — Admin deletes a task
- **Priority:** P1
- **Type:** functional
- **Preconditions:** Admin logged in; a task created by this test (never a pre-existing row).
- **Steps:**
  1. Navigate to `/tasks` and locate the created task's row.
  2. Click the delete (bin) icon.
  3. Confirm in the "Delete Task" dialog.
- **Expected:** `DELETE /api/v1/tasks/{id}` returns **204**. The snackbar reads "Task deleted successfully", the dialog closes, the tasks query is invalidated and the row is gone from the list; `total` drops by one.
- **Automation:** automated — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` "admin can delete a task"

### TC-TASK-026 — Delete confirmation can be dismissed without deleting
- **Priority:** P2
- **Type:** functional
- **Preconditions:** Admin logged in; at least one task exists.
- **Steps:**
  1. Navigate to `/tasks`.
  2. Click the delete icon on the first row.
  3. Click "Cancel" in the dialog.
- **Expected:** The dialog is titled "Delete Task" and its body reads `Are you sure you want to delete the task "<title>"? This action cannot be undone.` Cancelling hides the dialog, sends no `DELETE` request and leaves the row in place.
- **Automation:** automated — `gocrm-ui/e2e/screenshots/06-tasks.spec.ts` "05 - delete confirmation"

### TC-TASK-027 — Non-admin sees the delete control but is refused by the API
- **Priority:** P0
- **Type:** rbac
- **Preconditions:** Support user logged in; a task assigned to them.
- **Steps:**
  1. Navigate to `/tasks`.
  2. Click the delete icon on their own task and confirm.
- **Expected:** The delete icon is rendered (the list passes `onDelete` unconditionally, `onDelete={(task) => setDeleteDialog` in `gocrm-ui/src/pages/tasks/TaskList.tsx`). `DELETE /api/v1/tasks/{id}` returns **403** with "Only administrators can delete tasks" (`internal/handler/task_handler.go` `TaskHandler.Delete`) — the role check runs before the id is even parsed. The snackbar reads "Failed to delete task", the dialog stays open and the task survives.
- **Known issue:** Frontend and backend disagree: the backend is admin-only, the UI offers the control to every role.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended); the account comes from `APIClient.createUser` and `APIClient.login` (`gocrm-ui/e2e/helpers/sso.ts`)

### TC-TASK-028 — Deletion is a plain soft delete, and the detail page of a deleted task spins forever
- **Priority:** P2
- **Type:** negative
- **Preconditions:** Admin logged in; a task created and then deleted by this test (TC-TASK-025), with its id captured from the create response.
- **Steps:**
  1. Navigate directly to `/tasks/{deleted id}`.
- **Expected:** `GET /api/v1/tasks/{id}` returns **404** ("Task not found"). The page renders the `Loading` spinner indefinitely, because `TaskDetail` returns `<Loading/>` whenever `task` is falsy and never handles the error branch (`if (isLoading || !task)` in `gocrm-ui/src/pages/tasks/TaskDetail.tsx`). No error message and no redirect. Unlike users, customers and leads, no personal data is overwritten — the row keeps its title and description behind `deleted_at` (reference/features.md row 6.4; `test/integration/erasure_test.go` `TestTaskAndTicketDeletesRemainPlainSoftDeletes`).
- **Known issue:** A 404 on the detail route is indistinguishable from a slow load.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

---

## 6.5 Filter by Status / Priority

### TC-TASK-029 — The Status dropdown narrows the rows and the total server-side
- **Priority:** P1
- **Type:** regression
- **Preconditions:** Admin logged in; tasks in at least two different statuses exist (a fresh `pending` task plus one completed via TC-TASK-018).
- **Steps:**
  1. Navigate to `/tasks` and record the footer total and the visible Status chips.
  2. Select Status = "Completed".
  3. Wait for the refetch and re-read the table.
- **Expected:** A request goes out as `GET /api/v1/tasks?page=1&limit=10&status=completed`, returns 200 and lists only completed tasks; `total` and the pagination footer count only them (#427). The handler validates the value with `TaskStatus.IsValid` (`internal/models/task.go`) in `TaskHandler.List` (`internal/handler/task_handler.go`) and passes it to `taskService.ListFiltered` (`internal/service/task_service.go`), whose single repository predicate applies before offset and limit. Selecting "All" sends `status=`, which is ignored. Any value outside `pending`, `in_progress`, `completed`, `cancelled` (matched case-sensitively, so `Completed` too) is 400 `VALIDATION_ERROR` with `error.details.status`, the value not echoed. A non-admin is narrowed to the caller's own tasks first.
- **Automation:** automated — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` "admin can filter tasks by status (#427)": it seeds a pending and a completed task sharing a search token, filters by "Completed" and asserts the pending row is gone. Backend: `TestTaskListFilterHandler`, `TestTaskListFilterRepository{SQLite,MySQL}`.

### TC-TASK-030 — The Priority dropdown narrows the rows and the total server-side
- **Priority:** P1
- **Type:** regression
- **Preconditions:** Admin logged in; tasks of at least two priorities exist (TC-TASK-010).
- **Steps:**
  1. Navigate to `/tasks` and record the visible Priority chips.
  2. Select Priority = "High".
- **Expected:** `GET /api/v1/tasks?…&priority=high` returns 200 and only High rows remain; the total counts only them (#427). It combines with the Status dropdown (both ANDed). Any value outside `low`, `medium`, `high` (so `urgent`, a ticket priority, and `HIGH` too) is 400 `VALIDATION_ERROR` with `error.details.priority`, the value not echoed.
- **Automation:** automated — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` "admin can filter tasks by priority (#427)": it seeds a low and a high task sharing a search token, filters by "High" and asserts the low row is gone. Backend: `TestTaskListFilterHandler`, `TestTaskEnumIsValid`, `TestTaskListFilterRepository{SQLite,MySQL}`.

### TC-TASK-031 — For an admin, search and a status filter both narrow
- **Priority:** P2
- **Type:** functional
- **Preconditions:** Admin logged in; a task titled `SearchTask_<timestamp>` in status `pending`.
- **Steps:**
  1. Navigate to `/tasks`.
  2. Type the unique title fragment into "Search tasks...".
  3. Select Status = "Completed".
- **Expected:** The request carries both `search` and `status`; since #427 both narrow the result (ANDed, before pagination), so the `pending` task disappears and the table is empty. With `label_id` as well, all three combine (#618). For a non-admin, `search` stays ignored and only the status narrows the caller's own tasks.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

---

## 6.6 Search Tasks

### TC-TASK-032 — Admin searches tasks by title
- **Priority:** P1
- **Type:** functional
- **Preconditions:** Admin logged in; a task created by the test with a unique title such as `SearchTask_<timestamp>`.
- **Steps:**
  1. Navigate to `/tasks`.
  2. Type the unique fragment into the "Search tasks..." field.
- **Expected:** Each keystroke resets `page` to 1 and issues `GET /api/v1/tasks?…&search=<fragment>` (there is no debounce). The response contains the matching task and the table narrows to it. Search combines with `sort_by` in `TaskHandler.List` (`internal/handler/task_handler.go`), and the term is matched literally (`%`, `_`, `!` and `\` match only themselves, #618).
- **Automation:** automated — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` "admin can search tasks" (since 2026-09-23 it asserts that the search returns exactly the task it created)

### TC-TASK-033 — Search with no matches empties the table
- **Priority:** P2
- **Type:** negative
- **Preconditions:** Admin logged in.
- **Steps:**
  1. Navigate to `/tasks`.
  2. Type a string that cannot match, e.g. `zzz_no_such_task_<timestamp>`.
- **Expected:** 200 with `total: 0`, the table body is empty and the footer reads "0–0 of 0". Clearing the field restores the full list.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

### TC-TASK-034 — Search is silently ignored for non-admin users
- **Priority:** P1
- **Type:** negative
- **Preconditions:** A support user with at least two assigned tasks with distinct titles; support user logged in.
- **Steps:**
  1. Navigate to `/tasks`.
  2. Search for a fragment matching exactly one of the two tasks.
- **Expected:** The request carries `search`, returns 200, but **both** tasks remain listed: the non-admin branch calls `GetByAssignee` before the search branch is ever reached (`internal/handler/task_handler.go` `TaskHandler.List`), so `search`, `sort_by` and `sort_order` are all discarded for non-admins. The search box gives no indication that it did nothing.
- **Known issue:** Documented in the swagger description for `GET /tasks` but not in reference/features.md row 6.6.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended); the account comes from `APIClient.createUser` and `APIClient.login` (`gocrm-ui/e2e/helpers/sso.ts`)

---

## 6.7 Sort Tasks

### TC-TASK-035 — Sort the list by an allowlisted column
- **Priority:** P2
- **Type:** functional
- **Preconditions:** Admin logged in; at least three tasks with different titles and due dates.
- **Steps:**
  1. Navigate to `/tasks`.
  2. Click the "Title" column header, then click it again.
  3. Click the "Due Date" header.
- **Expected:** Each click issues `GET /api/v1/tasks?…&sort_by=title&sort_order=asc|desc` (then `sort_by=due_date`) and resets `page` to 1. The rows reorder accordingly. Allowed columns are `created_at`, `updated_at`, `title`, `status`, `priority`, `due_date` (the `allowedSortColumns` map of `TaskHandler.List` (`internal/handler/task_handler.go`)).
- **Known issue:** reference/features.md row 6.7 is *partial* — there is no E2E sort coverage for tasks (compare gap **G21** for leads).
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

### TC-TASK-036 — Sorting by "Assigned To" is accepted by the UI and ignored by the API
- **Priority:** P2
- **Type:** negative
- **Preconditions:** Admin logged in; several tasks with different assignees.
- **Steps:**
  1. Navigate to `/tasks`.
  2. Click the "Assigned To" column header.
- **Expected:** `DataTable` marks the column sorted and issues `sort_by=assignee`. `assignee` is not in the allowlist, so the handler blanks `sortBy` in `TaskHandler.List` (`internal/handler/task_handler.go`) and falls back to the unsorted `List`. The header shows a sort arrow while the row order is unchanged. No 400 is returned.
- **Known issue:** Every column is sortable by default in `DataTable` (`sortable !== false`), including ones the API cannot sort on.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

---

## 6.8 Due Date Management

### TC-TASK-037 — Due date round-trips through create, list and detail
- **Priority:** P1
- **Type:** functional
- **Preconditions:** Admin logged in; `generateTaskData()` (future `dueDate`).
- **Steps:**
  1. Create the task with that due date.
  2. Read the "Due Date" cell on `/tasks`.
  3. Open `/tasks/{id}`.
  4. Open `/tasks/{id}/edit`.
- **Expected:** The form posts `due_date` as a full ISO-8601 timestamp (`data.due_date.toISOString()` in `gocrm-ui/src/pages/tasks/TaskForm.tsx`, midnight local time). The list renders `MMM dd, yyyy`; the detail page renders `MMM dd, yyyy (in N months)`; the edit form's date input is repopulated as `yyyy-MM-dd` with the same calendar day.
- **Known issue:** reference/features.md row 6.8 notes there is no dedicated E2E due-date test; the previously claimed "manage due dates" / "date validation" spec titles do not exist.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended)

### TC-TASK-038 — A task with no due date breaks list rendering
- **Priority:** P1
- **Type:** negative
- **Preconditions:** Admin logged in. Create a task via the API (`POST /api/v1/tasks` with `title` and `assigned_to_id` only, no `due_date`) using the authenticated `request` fixture, so it lands on the first page of the list.
- **Steps:**
  1. Navigate to `/tasks`.
- **Expected:** `due_date` is `omitempty` on the model (`Task.DueDate` (`internal/models/task.go`)) so the field is absent from the response. The Due Date column formatter calls `format(new Date(undefined), …)` (the `id: 'due_date'` column in `gocrm-ui/src/pages/tasks/TaskList.tsx`), which throws `RangeError: Invalid time value`; the ErrorBoundary catches it and the table does not render. The calendar view fails the same way through `parseISO` (`renderCalendarView` in `gocrm-ui/src/pages/tasks/TaskList.tsx`).
- **Known issue:** The frontend `Task` type declares `due_date: string` as non-optional while the API treats it as nullable. Not recorded in reference/features.md.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended; the fixture task must be deleted in an `afterAll` so the page is left usable)

---

## 6.9 My Tasks

### TC-TASK-039 — No UI view calls GET /tasks/my
- **Priority:** P2
- **Type:** functional
- **Preconditions:** Admin logged in.
- **Steps:**
  1. Navigate through the sidebar and the Tasks page looking for a "My Tasks" view.
  2. Record every task-related request the SPA makes.
- **Expected:** No "My Tasks" navigation entry, route or filter exists, and `GET /api/v1/tasks/my` is never requested — the endpoint has no caller anywhere in `gocrm-ui/src`. For non-admins, `/tasks` is already implicitly "my tasks" (TC-TASK-005), which is why the dedicated view was never built.
- **Known issue:** Gap **G18** ("No E2E test for 'My Tasks' / 'My Tickets' views") cannot be closed at the UI level, because there is no view to test. reference/features.md row 6.9 describes it as a feature; only the endpoint exists.
- **Automation:** blocked — no UI surface; the endpoint is covered by `internal/handler/task_handler_test.go` `TaskHandlerTestSuite.TestGetMyTasks_NonAdminCanAccess` and `internal/integration/task_integration_test.go` `TaskIntegrationTestSuite.TestMyTasks`

### TC-TASK-040 — GET /tasks/my returns only the caller's tasks, admins included
- **Priority:** P2
- **Type:** rbac
- **Preconditions:** Admin logged in; at least one task assigned to the admin and one assigned to another user.
- **Steps:**
  1. Issue `GET /api/v1/tasks/my` with the admin's bearer token via the `request` fixture.
  2. Issue `GET /api/v1/tasks` with the same token.
- **Expected:** Step 1 returns 200 with only the admin's own tasks — `TaskHandler.ListMyTasks` (`internal/handler/task_handler.go`) calls `GetByAssignee` unconditionally and does not special-case admins. Step 2 returns every task. The two totals differ. This closes **G18** at the API level.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended, API-level via `request` fixture)

### TC-TASK-041 — GET /tasks/upcoming excludes overdue and completed tasks and clamps the window
- **Priority:** P2
- **Type:** functional
- **Preconditions:** Admin logged in; three tasks created by the test — one due in 3 days, one due yesterday, one due in 3 days and then completed.
- **Steps:**
  1. `GET /api/v1/tasks/upcoming` (no parameters).
  2. `GET /api/v1/tasks/upcoming?days=500`.
  3. `GET /api/v1/tasks/upcoming?days=abc`.
- **Expected:** A bare array in `data`, ordered by due date ascending. Step 1 uses a 7-day window from *now*, so it contains the first task and excludes both the overdue one and the completed one (`internal/handler/task_handler.go` `TaskHandler.GetUpcoming`). Step 2 clamps to 90 days rather than returning 400; step 3 falls back to 7. At most 100 tasks are returned.
- **Known issue:** `tasksApi.getUpcomingTasks` exists in `gocrm-ui/src/api/endpoints/tasks.ts` but has no caller — the dashboard's "Upcoming Tasks" panel uses `GET /dashboard/upcoming-tasks` instead (`gocrm-ui/src/api/endpoints/dashboard.ts` `getUpcomingTasks`). The two endpoints are unrelated code paths.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended, API-level via `request` fixture)

### TC-TASK-042 — The user detail page's task list is not filtered by that user
- **Priority:** P1
- **Type:** negative
- **Preconditions:** Admin logged in; at least two users, each with at least one task assigned.
- **Steps:**
  1. Navigate to `/users/{id}` for one of them.
  2. Open the tasks tab.
- **Expected:** `GET /api/v1/tasks?assigned_to={id}` returns 200 with **every** task in the system, because `assigned_to` is not a parameter the handler reads. The tab therefore lists other users' tasks as if they belonged to this user.
- **Known issue:** `gocrm-ui/src/pages/users/UserDetail.tsx` (`tasksApi.getTasks({ assigned_to: Number(id) })`) sends a filter the API ignores: `GET /tasks` reads `status` and `priority` since #427 (TC-TASK-029), but not `assigned_to`. Not recorded in reference/features.md.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-users.spec.ts` (extended)

---

## POST /tasks/bulk/status

### TC-TASK-043 — Admin bulk-updates several tasks in one call
- **Priority:** P1
- **Type:** functional
- **Preconditions:** Admin logged in; three pending tasks created by the test, ids captured.
- **Steps:**
  1. `POST /api/v1/tasks/bulk/status` with `{"task_ids":[a,b,c],"status":"in_progress"}` via the `request` fixture.
  2. Reload `/tasks`.
- **Expected:** 200 with a `BulkStatusUpdateResult` payload; all three rows show the "In Progress" chip. The write is a single all-or-nothing transaction.
- **Known issue:** No UI calls this route — `tasksApi.bulkUpdateStatus` (`gocrm-ui/src/api/endpoints/tasks.ts`) has no caller and the task list has no multi-select. Per the repository's standing directive the endpoint function is intended contract, not dead code; the missing piece is the UI.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended, API-level via `request` fixture)

### TC-TASK-044 — Bulk status rejects malformed batches
- **Priority:** P1
- **Type:** validation
- **Preconditions:** Admin logged in.
- **Steps:**
  1. POST with `{"task_ids":[],"status":"pending"}`.
  2. POST with 101 ids.
  3. POST with `{"task_ids":[<valid id>],"status":"archived"}`.
- **Expected:** All three return **400** from the binding tags `required,min=1,max=100,dive,gt=0` and `oneof=pending in_progress completed cancelled` (`bulk_handler.go:None-None`). Nothing is written.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended, API-level via `request` fixture)

### TC-TASK-045 — A batch naming a missing or already-completed task fails whole and names the ids
- **Priority:** P0
- **Type:** negative
- **Preconditions:** Admin logged in; one pending task and one completed task created by the test; one id known not to exist.
- **Steps:**
  1. POST `{"task_ids":[<pending id>, 999999999],"status":"in_progress"}`.
  2. POST `{"task_ids":[<pending id>, <completed id>],"status":"pending"}`.
  3. Re-read the pending task.
- **Expected:** Step 1 returns **404** and step 2 returns **400**; in both cases `error.details` names the offending ids (`respondBulkStatusError`, `bulk_handler.go:None-None`). Step 3 shows the pending task still `pending` — the transaction rolled back, so a partially valid batch writes nothing.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended, API-level via `request` fixture)

### TC-TASK-046 — Bulk status is not role-gated at the route, only per item
- **Priority:** P0
- **Type:** rbac
- **Preconditions:** A support user with one assigned task; a second task assigned to someone else; support user's token available.
- **Steps:**
  1. POST `{"task_ids":[<own task id>],"status":"in_progress"}` as the support user.
  2. POST `{"task_ids":[<own task id>, <other user's task id>],"status":"in_progress"}` as the support user.
- **Expected:** Step 1 returns **200** — unlike the ticket variant, `BulkUpdateTaskStatus` performs no role pre-check and binds the body first (`bulk_handler.go:None-None`), so every authenticated role including `customer` reaches the service. Step 2 returns **403** with the other user's task id listed in `error.details`, and the caller's own task is left untouched.
- **Known issue:** The asymmetry with `BulkUpdateTicketStatus`, which rejects `customer` and `sales` before reading the body, is deliberate but undocumented in reference/features.md.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended); the account comes from `APIClient.createUser` and `APIClient.login` (`gocrm-ui/e2e/helpers/sso.ts`); the support token comes from `APIClient.login`

---

## Lead visibility through tasks

### TC-TASK-047 — A task cannot be used to link or read a lead the caller may not see
- **Priority:** P0
- **Type:** rbac
- **Preconditions:** Sales users A and B, a support user, and a lead owned by A.
- **Steps:**
  1. As support, `POST /api/v1/tasks` assigned to itself with A's `lead_id`. As B, the same.
  2. As B, `PUT` one of its own tasks with A's `lead_id` and a new title.
  3. As admin, create a task assigned to B linked to A's lead.
  4. As B, `GET` that task, `GET /tasks`, `GET /tasks/my`, then `PUT` its title.
  5. As admin, reassign it to the support user; as support, `GET` it.
  6. As A, create a task linked to A's own lead; move the lead to B (admin); `GET` the task as A.
  7. On a task from step 3 (and one the admin assigned to support), `PUT` as the assignee with
     `lead_id` set to A's lead (the stored, hidden link), then to another lead A owns, then to an id
     that matches no lead. As A, `PUT` a task linked to A's own lead with that same `lead_id`.
- **Expected:** Steps 1–2: **404**, the answer an unknown `lead_id` gets; no task is written and
  the `PUT` changes nothing, title included. Step 3: **201**, and the admin sees the lead. Steps 4–6:
  **200** with neither `lead_id` nor `lead` in any body, while the stored link is kept and B's
  title change is saved; the admin still sees the lead on its reads and lists. Step 7: all three
  probes get the same **404**, so the stored link cannot be found by sending lead ids, and none of
  them changes the task; A's echo of her own lead is **200**. A `lead_id` that is sent is always
  checked, even when it equals the stored one; only an absent `lead_id` keeps a hidden link
  unchecked. The policy is `service.CanViewLead` (admin every lead, sales its own, every other role
  none), checked on writes and re-applied to every task returned, on `/dashboard/upcoming-tasks` and
  `/tasks/upcoming` as well.
- **Automation:** planned — `gocrm-ui/e2e/tests/admin-tasks.spec.ts` (extended); the account comes from `APIClient.createUser` and `APIClient.login` (`gocrm-ui/e2e/helpers/sso.ts`). Go:
  `internal/integration/lead_visibility_integration_test.go` (`TestTaskCreate_SupportCannotLinkALead`,
  `TestTaskCreate_SalesOnlyWithItsOwnLead`, `TestTaskUpdate_CannotRelinkToAHiddenLead`,
  `TestTaskUpdate_SendingTheHiddenStoredLeadIsNoOracle`, `TestTaskReads_HideHistoricalLinks`,
  `TestTaskReads_FollowLeadOwnershipChanges`); `task_service_test.go`
  (`TestCreate_LeadHiddenFromTheActorIsRejected`, `TestUpdate_*Lead*`);
  `task_lead_visibility_handler_test.go`; `dashboard_handler_test.go`
  (`TestGetUpcomingTasks_HidesALeadTheAssigneeMayNotSee`,
  `TestGetUpcomingTasks_ShowsTheLeadToItsOwnerAndToAdmins`).


### TC-TASK-048 — Customer replacement cannot disclose a hidden lead link
- **Priority:** P0
- **Type:** regression
- **Preconditions:** Admin, sales A (owns a lead), sales B and support. For each role, assign one task with no link, one with A's lead, and one with an existing customer. Create another customer as the replacement.
- **Steps:** As each assignee, PUT only `customer_id` naming the replacement. Repeat on a hidden-lead task with a nonexistent customer. As A, separately send both A's `lead_id` and a valid `customer_id`.
- **Expected:** For callers holding `customers.view` (admin, sales and support all do), a valid customer-only request returns **200** for every starting association, clears any lead link, persists the replacement customer, and emits no old lead/customer data. The result does not disclose whether a hidden lead used to be linked. An invalid customer returns **404** without changing either the stored lead or any other task field. Explicitly sending both a visible lead and a customer remains **400** without a write.
- **Automation:** automated (backend) — `internal/integration/lead_visibility_integration_test.go`
  `TestLeadVisibilityIntegrationTestSuite/TestTaskUpdate_CustomerReplacementDoesNotRevealALead`,
  `TestTaskUpdate_InvalidCustomerPreservesHiddenLead` and
  `TestTaskUpdate_ExplicitLeadAndCustomerStillConflict` exercise the real HTTP/service/repository
  path; the browser case is planned against `gocrm-ui/e2e/tests/admin-tasks.spec.ts`
  (extended), with the accounts from `APIClient.createUser`.

### TC-TASK-049 — A deal link is checked on write and redacted on every read
- **Priority:** P0
- **Type:** regression
- **Preconditions:** Admin, sales A (owns a deal), sales B, support and a customer-role user. Each has a task assigned to it, linked by the test to A's deal, due within a week, carrying a label.
- **Steps:**
  1. As each user, read the task through `GET /tasks` (with and without `label_id`; as admin also with `search` and `sort_by`), `/tasks/my`, `/tasks/upcoming`, `/tasks/{id}`, `/dashboard/upcoming-tasks`, and `PUT` its description.
  2. `POST /tasks` with A's `deal_id` as admin, A, B, support and the customer; again with an id that matches no deal; again with `deal_id` 0.
  3. As A, `PUT` a task with `deal_id` of A's deal, then of a won deal of A's. Move the deal to B and `GET`; `PUT` `deal_id` equal to the stored link; move it back.
  4. With the deal on B, as A `PUT` `deal_id` 0, and compare with the same request on an unlinked task. Repeat with the deal on A.
  5. As admin, delete the deal; `GET` the task as admin and as A.
- **Expected:** Step 1: admin and A receive `deal_id` and `deal` with exactly `id`, `title` and `stage`; B, support and the customer receive neither key, and the customer gets **403** on the dashboard. A's edit keeps the stored link. Step 2: **201** with the summary for admin and A, **403** for the customer, **404** with one message shape for a hidden or missing deal, nothing written; `deal_id` 0 is an unlinked task. Step 3: a closed deal is accepted; the link stops showing after the deal changes owner and shows again when it returns; the stored id is unchanged throughout, and sending it while hidden is **404**. Step 4: **200** with neither key and the same body keys as the unlinked task, with the stored link unchanged; with the deal on A, a NULL is committed. Step 5: the task and its `deal_id` remain; the admin receives `deal_id` and no `deal`; A receives neither.
- **Automation:** automated (backend) — `internal/integration/task_deal_integration_test.go`
  (`TestTaskDealReadRoutes{SQLite,MySQL}`, `TestTaskDealLinkIntegration{SQLite,MySQL}`);
  `internal/service/task_deal_link_test.go` (`TestTaskDealLinkWriteRules`, `TestTaskDealLinkClear`,
  `TestTaskDealLogsOmitDealTitle`); `internal/handler/task_deal_handler_test.go`. No browser case;
  the web client's picker, task detail block and deal tasks section are pinned in Vitest
  (`src/pages/tasks/TaskForm.deal.test.tsx`, `src/pages/tasks/TaskDetail.test.tsx`).

### TC-TASK-050 — A customer link is checked on write and left out on every read for a caller without customers.view
- **Priority:** P0
- **Type:** regression
- **Preconditions:** Admin, sales, support, a customer-role user and a user on a custom role holding `tasks.view` (all), `tasks.create`, `tasks.update` (all), `deals.view` (all) and `dashboard.view`, but not `customers.view`. Customers A and B. Each user has a task assigned to it, linked by the test to customer A and to a deal of the sales user, due within a week. A further task carries a lead link, a link to customer A and a title.
- **Steps:**
  1. As each user, read its task through `GET /tasks/{id}`, `GET /tasks`, `/tasks/my`, `/tasks/upcoming`, `GET /deals/{id}/tasks` and `/dashboard/upcoming-tasks` where its role reaches them, and `PUT` only its description.
  2. As the custom-role user, `POST /tasks` assigned to itself with `customer_id` A, then with an id that matches no customer.
  3. As the custom-role user, `PUT` only `customer_id` on the task with the lead link: B, a missing id, then A (the stored link).
  4. As sales, `POST /tasks` with `customer_id` A, then `PUT` that task with `customer_id` B.
  5. In the browser, sign in as the customer-role user, open the task list, the task and its edit form, and save a new description; then sign in as the admin, open the task, set customer B through the API and save a new description in the browser.
- **Expected:** Step 1: admin, sales and support receive `customer_id` (and on `GET /tasks/{id}` the `customer` record); the customer-role and custom-role users receive neither key and none of the customer's data; every edit keeps the stored `customer_id`. Steps 2 and 3: **404** `NOT_FOUND` with `unknown customer_id N: customer not found` for an existing, a missing and the stored id alike; no task is added, and the stored `lead_id`, `customer_id` and title are unchanged. Step 4: **201** and **200**, with the link stored each time. Step 5: the customer-role user's responses carry neither `customer_id` nor `customer`, the page shows none of the customer's data, the save sends no `customer_id`, answers **200** and keeps customer A; the admin's response carries customer A, the API write stores B, and the admin's save keeps B.
- **Automation:** automated — `internal/integration/task_customer_integration_test.go`
  (`TestTaskCustomerReadRoutes{SQLite,MySQL}`, `TestTaskCustomerLinkWrites{SQLite,MySQL}`);
  `internal/service/task_customer_link_test.go` (`TestTaskCustomerLinkWriteRules`,
  `TestTaskCustomerLogsOmitCustomerData`); `internal/service/customer_visibility_test.go`;
  `internal/handler/task_customer_visibility_handler_test.go`; the browser case
  `gocrm-ui/e2e/tests/task-customer-link.spec.ts`; the web client's edit payload in
  `src/pages/tasks/TaskForm.test.tsx`.
