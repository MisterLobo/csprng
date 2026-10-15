import { render, screen, waitFor, fireEvent } from '@testing-library/react';

import ProviderProfilePage from './page';

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: jest.fn(), replace: jest.fn() }),
}));

describe('provider profile', () => {
  beforeEach(() => {
    (global as any).fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({
        display_name: 'Maya',
        bio: 'Hello bio',
        avatar_url: 'https://example.com/a.png',
        service_types: ['SAT Prep', 'Math'],
        timezone: 'America/Los_Angeles',
      }),
    });
  });
  afterEach(() => jest.resetAllMocks());

  it('renders saved values on remount', async () => {
    const { unmount } = render(<ProviderProfilePage />);
    await waitFor(() =>
      expect((screen.getByDisplayValue('Maya') as HTMLInputElement).value).toBe(
        'Maya',
      ),
    );
    unmount();
    render(<ProviderProfilePage />);
    await waitFor(() =>
      expect((screen.getByDisplayValue('Maya') as HTMLInputElement).value).toBe(
        'Maya',
      ),
    );
  });

  it('writes all fields through API client on submit', async () => {
    (global as any).fetch = jest
      .fn()
      .mockResolvedValueOnce({
        ok: true,
        json: async () => ({
          display_name: 'Maya',
          bio: 'Hello bio',
          avatar_url: 'https://example.com/a.png',
          service_types: ['SAT Prep', 'Math'],
          timezone: 'America/Los_Angeles',
        }),
      })
      .mockResolvedValueOnce({
        ok: true,
        json: async () => ({
          display_name: 'Maya Updated',
          bio: 'New bio',
          avatar_url: 'https://example.com/b.png',
          service_types: ['Math', 'Science'],
          timezone: 'America/New_York',
        }),
      });
    render(<ProviderProfilePage />);
    await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());

    fireEvent.change(screen.getByDisplayValue('Maya'), {
      target: { value: 'Maya Updated' },
    });
    fireEvent.change(screen.getByDisplayValue('Hello bio'), {
      target: { value: 'New bio' },
    });
    fireEvent.change(screen.getByDisplayValue('https://example.com/a.png'), {
      target: { value: 'https://example.com/b.png' },
    });
    fireEvent.change(screen.getByDisplayValue('SAT Prep, Math'), {
      target: { value: 'Math, Science' },
    });

    fireEvent.click(screen.getByRole('button', { name: /save profile/i }));

    await waitFor(() => {
      const calls = ((global as any).fetch as jest.Mock).mock.calls;
      const write = calls.find(
        (c: any[]) =>
          String(c[0]).includes('/provider/profile') && c[1]?.method === 'PUT',
      );
      expect(write).toBeTruthy();
      const body = JSON.parse(write[1].body);
      expect(body.display_name).toBe('Maya Updated');
      expect(body.bio).toBe('New bio');
      expect(body.avatar_url).toBe('https://example.com/b.png');
      expect(body.service_types).toEqual(['Math', 'Science']);
      expect(body.timezone).toBe('America/Los_Angeles');
    });
  });
});
