import { test, expect, type Page, type Response } from '@playwright/test';
import { APIClient } from '../helpers/sso';
import { AdminAuthHelper } from '../helpers/admin-auth';
import { LoginPage } from '../pages/login.page';
import { UI_BASE_URL } from '../helpers/env';

/**
 * The customer link of a task, in the browser. The SPA has no customer field
 * on a task: a user without customers.view gets task responses without
 * customer_id and customer, and saving an edit leaves the stored link alone;
 * the admin still reads the link and sets it through the API.
 *
 * Every attempt uses its own emails and titles, and starts by removing what an
 * earlier attempt left behind.
 */
test.describe.configure({ mode: 'serial' });

const EMAIL_PREFIX = 'e2e-task-customer-';
const TITLE_PREFIX = 'E2E task customer link';
// Meets the password policy: 10+ characters, upper, lower, digit, special.
const USER_PASSWORD = 'Task!Customer2026x';
const WAIT = { timeout: 30_000 };

const unique = () => `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;

interface Fixture {
  admin: APIClient;
  userId: number;
  userEmail: string;
  customerA: { id: number; email: string };
  customerB: { id: number; email: string };
  taskId: number;
  title: string;
}

const removeLeftovers = async (admin: APIClient) => {
  const tasks = await admin.get('/tasks', { search: TITLE_PREFIX, limit: 100 });
  expect(tasks.ok()).toBeTruthy();
  const taskRows: Array<{ id: number; title: string }> = (await tasks.json()).data?.tasks ?? [];
  for (const row of taskRows.filter((candidate) => candidate.title.startsWith(TITLE_PREFIX))) {
    const removed = await admin.delete(`/tasks/${row.id}`);
    expect(removed.ok(), `delete leftover task ${row.id}`).toBeTruthy();
  }

  const customers = await admin.get('/customers', { search: EMAIL_PREFIX, limit: 100 });
  expect(customers.ok()).toBeTruthy();
  const customerRows: Array<{ id: number; email: string }> =
    (await customers.json()).data?.customers ?? [];
  for (const row of customerRows.filter((candidate) => candidate.email.startsWith(EMAIL_PREFIX))) {
    const removed = await admin.delete(`/customers/${row.id}`);
    expect(removed.ok(), `delete leftover customer ${row.id}`).toBeTruthy();
  }

  const users = await admin.get('/users', { search: EMAIL_PREFIX, limit: 100 });
  expect(users.ok()).toBeTruthy();
  const userRows: Array<{ id: number; email: string }> = (await users.json()).data ?? [];
  for (const row of userRows.filter((candidate) => candidate.email.startsWith(EMAIL_PREFIX))) {
    await admin.deleteUser(row.id);
  }
};

const createCustomer = async (admin: APIClient, label: string) => {
  const email = `${EMAIL_PREFIX}${label}-${unique()}@example.com`;
  const response = await admin.post('/customers', {
    first_name: 'Linked',
    last_name: label,
    email,
  });
  expect(response.status(), `POST /customers: ${await response.text()}`).toBe(201);
  const { data } = await response.json();
  return { id: data.id as number, email };
};

const setUp = async (): Promise<Fixture> => {
  const admin = await APIClient.admin();
  await removeLeftovers(admin);

  const userEmail = `${EMAIL_PREFIX}user-${unique()}@example.com`;
  const user = await admin.createUser(userEmail, USER_PASSWORD, 'customer');
  const customerA = await createCustomer(admin, 'a');
  const customerB = await createCustomer(admin, 'b');

  const title = `${TITLE_PREFIX} ${unique()}`;
  const due = new Date(Date.now() + 3 * 24 * 60 * 60 * 1000).toISOString();
  const created = await admin.post('/tasks', {
    title,
    description: 'Prepared by the admin',
    assigned_to_id: user.id,
    customer_id: customerA.id,
    due_date: due,
  });
  expect(created.status(), `POST /tasks: ${await created.text()}`).toBe(201);
  const taskId = (await created.json()).data.id as number;

  return { admin, userId: user.id, userEmail, customerA, customerB, taskId, title };
};

const current = (f: Fixture | undefined): Fixture => {
  if (!f) throw new Error('the fixture was not set up');
  return f;
};

const tearDown = async (f: Fixture | undefined) => {
  if (!f) return;
  await f.admin.delete(`/tasks/${f.taskId}`);
  await f.admin.delete(`/customers/${f.customerA.id}`);
  await f.admin.delete(`/customers/${f.customerB.id}`);
  await f.admin.deleteUser(f.userId);
  await f.admin.dispose();
};

const storedCustomerId = async (f: Fixture) => {
  const response = await f.admin.get(`/tasks/${f.taskId}`);
  expect(response.status()).toBe(200);
  return (await response.json()).data.customer_id as number | undefined;
};

const isTaskResponse = (taskId: number | null, method: string) => (response: Response) => {
  const path = new URL(response.url()).pathname;
  const target = taskId === null ? /\/tasks$/ : new RegExp(`/tasks/${taskId}$`);
  const request = response.request();
  return (
    ['xhr', 'fetch'].includes(request.resourceType()) &&
    target.test(path) &&
    request.method() === method
  );
};

/** Edits the description in the task form and returns the PUT request body and status. */
const saveDescription = async (page: Page, f: Fixture, description: string) => {
  await page.goto(`/tasks/${f.taskId}/edit`);
  await expect(page.getByLabel(/^Title/)).toHaveValue(f.title, WAIT);
  await page.getByLabel('Description').fill(description);
  const put = page.waitForResponse(isTaskResponse(f.taskId, 'PUT'), WAIT);
  await page.getByRole('button', { name: 'Update Task' }).click();
  const response = await put;
  return {
    body: response.request().postDataJSON() as Record<string, unknown>,
    status: response.status(),
  };
};

test.describe('Task customer link', () => {
  let fixture: Fixture | undefined;

  test.beforeEach(async () => {
    test.setTimeout(120 * 1000);
    fixture = await setUp();
  });

  test.afterEach(async () => {
    await tearDown(fixture);
    fixture = undefined;
  });

  test('a user without customers.view works on the task without the customer link', async ({
    browser,
  }) => {
    const f = current(fixture);
    const context = await browser.newContext();
    try {
      const page = await context.newPage();
      await page.goto(`${UI_BASE_URL}/login`);
      const login = new LoginPage(page);
      await login.emailInput.fill(f.userEmail);
      await login.passwordInput.fill(USER_PASSWORD);
      await login.submit();
      await page.waitForURL((url) => !url.pathname.startsWith('/login'), WAIT);

      // The list.
      const listed = page.waitForResponse(isTaskResponse(null, 'GET'), WAIT);
      await page.goto('/tasks');
      const listBody = await (await listed).json();
      const row = (listBody.data?.tasks ?? []).find((task: { id: number }) => task.id === f.taskId);
      expect(row, 'the task is listed').toBeTruthy();
      expect(row).not.toHaveProperty('customer_id');
      expect(row).not.toHaveProperty('customer');
      await expect(page.getByText(f.title)).toBeVisible(WAIT);

      // The detail page.
      const read = page.waitForResponse(isTaskResponse(f.taskId, 'GET'), WAIT);
      await page.goto(`/tasks/${f.taskId}`);
      const detail = (await (await read).json()).data;
      expect(detail).not.toHaveProperty('customer_id');
      expect(detail).not.toHaveProperty('customer');
      await expect(page.getByText(f.title).first()).toBeVisible(WAIT);
      expect(await page.locator('body').innerText()).not.toContain(f.customerA.email);

      // The edit form saves without sending a customer link.
      const saved = await saveDescription(page, f, 'Edited by the assignee');
      expect(saved.status).toBe(200);
      expect(saved.body).not.toHaveProperty('customer_id');
    } finally {
      await context.close();
    }

    expect(await storedCustomerId(f)).toBe(f.customerA.id);
  });

  test('the admin reads the customer link and sets another one', async ({ page }) => {
    const f = current(fixture);
    await new AdminAuthHelper(page).ensureAdminLoggedIn();

    const read = page.waitForResponse(isTaskResponse(f.taskId, 'GET'), WAIT);
    await page.goto(`/tasks/${f.taskId}`);
    const detail = (await (await read).json()).data;
    expect(detail.customer_id).toBe(f.customerA.id);
    expect(detail.customer?.id).toBe(f.customerA.id);
    await expect(page.getByText(f.title).first()).toBeVisible(WAIT);

    // The SPA has no customer field, so the link is set through the API.
    const relinked = await f.admin.put(`/tasks/${f.taskId}`, { customer_id: f.customerB.id });
    expect(relinked.status(), await relinked.text()).toBe(200);
    expect(await storedCustomerId(f)).toBe(f.customerB.id);

    const saved = await saveDescription(page, f, 'Edited by the admin');
    expect(saved.status).toBe(200);
    expect(saved.body).not.toHaveProperty('customer_id');
    expect(await storedCustomerId(f)).toBe(f.customerB.id);
  });
});
