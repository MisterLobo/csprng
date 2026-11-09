import { render, screen, waitFor, fireEvent } from '@testing-library/react';

import AuthProviderInviteAcceptPage from './page';

const mockPush = jest.fn();

jest.mock('next/navigation', () => ({
  useRouter: () => ({
    push: mockPush,
    replace: jest.fn(),
    back: jest.fn(),
    forward: jest.fn(),
    refresh: jest.fn(),
    prefetch: jest.fn(),
  }),
  useSearchParams: () => new URLSearchParams('token=invite-token-1'),
}));

describe('provider invite accept', () => {
  beforeEach(() => {
    (global as any).fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ tenant_name: 'Acme Corp', role: 'Provider' }),
    });
  });
  afterEach(() => {
    jest.resetAllMocks();
  });

  it('renders org context from API client', async () => {
    render(<AuthProviderInviteAcceptPage />);
    await waitFor(() => expect(screen.getByText('Acme Corp')).toBeTruthy());
    expect(screen.getByText('Provider')).toBeTruthy();
  });

  it('accept is a pure caller into the wizard — pushes ?token= and never calls acceptInvite', async () => {
    const fetchMock = (global as any).fetch as jest.Mock;
    render(<AuthProviderInviteAcceptPage />);
    await waitFor(() => expect(screen.getByText('Acme Corp')).toBeTruthy());
    fireEvent.click(
      screen.getByRole('button', { name: /accept provider invite/i }),
    );
    await waitFor(() =>
      expect(mockPush).toHaveBeenCalledWith(
        '/provider/join?token=invite-token-1',
      ),
    );
    // No redemption attempt without a ceremony record.
    const acceptCalls = fetchMock.mock.calls.filter(([url]) =>
      String(url).includes('/accept'),
    );
    expect(acceptCalls).toHaveLength(0);
  });

  it('decline issues decline call with invite token', async () => {
    const fetchMock = (global as any).fetch as jest.Mock;
    render(<AuthProviderInviteAcceptPage />);
    await waitFor(() => expect(screen.getByText('Acme Corp')).toBeTruthy());
    fetchMock.mockResolvedValueOnce({
      ok: true,
      json: async () => ({ declined: true }),
    });
    fireEvent.click(
      screen.getByRole('button', { name: /decline provider invite/i }),
    );
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining('/invitations/invite-token-1/decline'),
        expect.objectContaining({ method: 'POST' }),
      ),
    );
  });
});
