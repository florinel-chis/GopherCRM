import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@/test/test-utils';
import userEvent from '@testing-library/user-event';
import { useNavigate, useParams } from 'react-router-dom';
import { Component as TaskForm } from './TaskForm';
import { labelsApi, tasksApi, usersApi } from '@/api/endpoints';
import { createMockLabel, createMockTask, createMockUser } from '@/test/factories';
import type { Task, User } from '@/types';
import { AxiosError, AxiosHeaders } from 'axios';
import { permissionsOf } from '@/test/permissions';

vi.mock('react-router-dom', async () => {
  const actual = await vi.importActual('react-router-dom');
  return {
    ...actual,
    useNavigate: vi.fn(),
    useParams: vi.fn(() => ({})),
  };
});

const mockUseAuth = vi.fn();

vi.mock('@/hooks/useAuth', () => ({
  useAuth: () => mockUseAuth(),
}));

vi.mock('@/api/endpoints', () => ({
  tasksApi: {
    getTask: vi.fn(),
    createTask: vi.fn(),
    updateTask: vi.fn(),
  },
  usersApi: {
    getUsers: vi.fn(),
  },
  labelsApi: {
    getLabels: vi.fn(),
    createLabel: vi.fn(),
  },
  // Reached by the deal picker admin and sales get; it stays closed here.
  dealsApi: {
    getDeals: vi.fn(),
    getDeal: vi.fn(),
  },
}));

const authState = (user: User) => ({
  user,
  permissions: permissionsOf(user),
  isLoading: false,
  isAuthenticated: true,
  login: vi.fn(),
  register: vi.fn(),
  logout: vi.fn(),
  refreshUser: vi.fn(),
});

describe('TaskForm inline label creation', () => {
  const existing = createMockLabel({ id: 4, name: 'Onboarding', color: '#1F77B4' });

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(useNavigate).mockReturnValue(vi.fn());
    mockUseAuth.mockReturnValue(authState(createMockUser({ id: 1, role: 'admin' })));
    vi.mocked(usersApi.getUsers).mockResolvedValue({
      data: [],
      total: 0,
      page: 1,
      limit: 100,
      total_pages: 0,
    });
    vi.mocked(labelsApi.getLabels).mockResolvedValue([existing]);
    vi.mocked(tasksApi.getTask).mockResolvedValue(createMockTask());
  });

  const typeIntoLabels = async (value: string) => {
    const user = userEvent.setup();
    const input = screen.getByLabelText('Labels');
    await user.click(input);
    await user.type(input, value);
  };

  it.each(['admin', 'sales', 'support'] as const)(
    'offers the inline create option to the %s role',
    async (role) => {
      mockUseAuth.mockReturnValue(authState(createMockUser({ id: 1, role })));
      vi.mocked(labelsApi.createLabel).mockResolvedValue(
        createMockLabel({ id: 9, name: 'Renewals', color: '#2CA02C' }),
      );

      render(<TaskForm />);

      await waitFor(() => {
        expect(screen.getByLabelText('Labels')).toBeInTheDocument();
      });

      await typeIntoLabels('Renewals');

      const option = await screen.findByText('Add "Renewals"');
      fireEvent.click(option);

      await waitFor(() => {
        expect(labelsApi.createLabel).toHaveBeenCalledWith(
          expect.objectContaining({ name: 'Renewals' }),
        );
      });
    },
  );

  // POST /labels is admin/sales/support only, so offering a customer an option
  // that can only ever 403 is a dead affordance.
  it('hides the inline create option from the customer role', async () => {
    mockUseAuth.mockReturnValue(authState(createMockUser({ id: 5, role: 'customer' })));

    render(<TaskForm />);

    await waitFor(() => {
      expect(screen.getByLabelText('Labels')).toBeInTheDocument();
    });

    await typeIntoLabels('Renewals');

    await waitFor(() => {
      expect(screen.getByText('Pick from the existing labels')).toBeInTheDocument();
    });
    expect(screen.queryByText('Add "Renewals"')).not.toBeInTheDocument();
    expect(labelsApi.createLabel).not.toHaveBeenCalled();
  });

  // A 409 means someone else created the label since our list was cached; the
  // form should select the real label rather than dead-end on an error.
  it('recovers from a duplicate-name 409 by selecting the existing label', async () => {
    const serverLabel = createMockLabel({ id: 12, name: 'renewals', color: '#D62728' });
    vi.mocked(labelsApi.getLabels)
      .mockResolvedValueOnce([existing])
      .mockResolvedValue([existing, serverLabel]);
    vi.mocked(labelsApi.createLabel).mockRejectedValue(
      new AxiosError('Conflict', 'ERR_BAD_REQUEST', undefined, undefined, {
        status: 409,
        statusText: 'Conflict',
        data: { code: 'CONFLICT', message: 'A label with this name already exists' },
        headers: {},
        config: { headers: new AxiosHeaders() },
      }),
    );

    render(<TaskForm />);

    await waitFor(() => {
      expect(screen.getByLabelText('Labels')).toBeInTheDocument();
    });

    await typeIntoLabels('Renewals');

    const option = await screen.findByText('Add "Renewals"');
    fireEvent.click(option);

    expect(await screen.findByText('renewals')).toBeInTheDocument();
    expect(labelsApi.createLabel).toHaveBeenCalledTimes(1);
  });

  it('still offers existing labels to the customer role', async () => {
    mockUseAuth.mockReturnValue(authState(createMockUser({ id: 5, role: 'customer' })));

    render(<TaskForm />);

    await waitFor(() => {
      expect(screen.getByLabelText('Labels')).toBeInTheDocument();
    });

    await typeIntoLabels('Onboard');

    expect(await screen.findByText('Onboarding')).toBeInTheDocument();
  });
});

// The form has no customer or lead field: an edit sends neither customer_id nor
// lead_id, so saving leaves the stored links as they are, whether or not the
// API returned the customer link to this caller.
describe('TaskForm edit keeps the stored links', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(useNavigate).mockReturnValue(vi.fn());
    vi.mocked(useParams).mockReturnValue({ id: '5' });
    mockUseAuth.mockReturnValue(authState(createMockUser({ id: 1, role: 'customer' })));
    vi.mocked(usersApi.getUsers).mockResolvedValue({
      data: [],
      total: 0,
      page: 1,
      limit: 100,
      total_pages: 0,
    });
    vi.mocked(labelsApi.getLabels).mockResolvedValue([]);
  });

  const withCustomer = {
    ...createMockTask({ id: 5, title: 'Send the offer', labels: [] }),
    customer_id: 3,
    customer: { id: 3, email: 'linked-customer@example.com' },
  } as unknown as Task;
  const withoutCustomer = createMockTask({ id: 5, title: 'Send the offer', labels: [] });

  it.each([
    ['returned with customer_id and customer', withCustomer],
    ['returned without them', withoutCustomer],
  ])('sends no customer_id and no lead_id for a task %s', async (_name, task) => {
    vi.mocked(tasksApi.getTask).mockResolvedValue(task);
    vi.mocked(tasksApi.updateTask).mockResolvedValue(task);

    render(<TaskForm />);

    await waitFor(() => expect(screen.getByLabelText(/^Title/)).toHaveValue('Send the offer'), {
      timeout: 3000,
    });
    fireEvent.click(screen.getByRole('button', { name: 'Update Task' }));

    await waitFor(() => expect(tasksApi.updateTask).toHaveBeenCalledTimes(1), { timeout: 3000 });
    const [id, data] = vi.mocked(tasksApi.updateTask).mock.calls[0];
    expect(id).toBe(5);
    expect(data).not.toHaveProperty('customer_id');
    expect(data).not.toHaveProperty('lead_id');
  });
});
