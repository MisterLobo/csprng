import { useState, type ReactNode } from 'react';
import { QueryClientProvider } from '@tanstack/react-query';
import { makeQueryClient } from '@/lib/query/query-client';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';

function TestProviders({ children }: { children: ReactNode }) {
  const [client] = useState(() => makeQueryClient());
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

import ProviderProfilePage from './page';
import { setCachedToken } from '@/lib/token-store';

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: jest.fn(), replace: jest.fn() }),
}));

describe('provider profile', () => {
  beforeEach(() => {
    setCachedToken('core-jwt-1');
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
    (global as any).URL.createObjectURL = jest.fn(
      () => 'blob:mock-avatar-preview',
    );
    (global as any).URL.revokeObjectURL = jest.fn();
  });
  afterEach(() => {
    jest.resetAllMocks();
    setCachedToken(null);
  });

  // Pin the detected zone to Asia/Tokyo — deliberately outside the
  // curated TIMEZONES list — to prove the detected zone is used and
  // still shown by the select.
  const DETECTED_ZONE = 'Asia/Tokyo';
  let resolvedOptionsSpy: jest.SpyInstance | undefined;
  beforeEach(() => {
    resolvedOptionsSpy = jest
      .spyOn(Intl.DateTimeFormat.prototype, 'resolvedOptions')
      .mockReturnValue({ timeZone: DETECTED_ZONE } as any);
  });
  afterEach(() => resolvedOptionsSpy?.mockRestore());

  it('renders saved values on remount', async () => {
    const { unmount } = render(
      <TestProviders>
        <ProviderProfilePage />
      </TestProviders>,
    );
    await waitFor(() =>
      expect((screen.getByDisplayValue('Maya') as HTMLInputElement).value).toBe(
        'Maya',
      ),
    );
    unmount();
    render(
      <TestProviders>
        <ProviderProfilePage />
      </TestProviders>,
    );
    await waitFor(() =>
      expect((screen.getByDisplayValue('Maya') as HTMLInputElement).value).toBe(
        'Maya',
      ),
    );
  });

  it('avatar is a file upload input with local preview and deferred-save note', async () => {
    render(
      <TestProviders>
        <ProviderProfilePage />
      </TestProviders>,
    );
    await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());

    const avatarInput = screen.getByLabelText(/avatar/i) as HTMLInputElement;
    expect(avatarInput.type).toBe('file');
    expect(avatarInput.getAttribute('accept')).toBe('image/*');
    // Saved avatar_url is shown as the initial preview.
    expect(
      (screen.getByAltText('Avatar preview') as HTMLImageElement).src,
    ).toBe('https://example.com/a.png');
    expect(screen.getByText(/avatar upload is deferred/i)).toBeTruthy();

    const file = new File(['png-bytes'], 'new-avatar.png', {
      type: 'image/png',
    });
    fireEvent.change(avatarInput, { target: { files: [file] } });

    await waitFor(() =>
      expect(
        (screen.getByAltText('Avatar preview') as HTMLImageElement).src,
      ).toBe('blob:mock-avatar-preview'),
    );
    expect(screen.getByText('new-avatar.png')).toBeTruthy();
    expect((global as any).URL.createObjectURL).toHaveBeenCalledWith(file);
  });

  it('defaults the timezone select to the detected zone when the saved profile has none', async () => {
    (global as any).fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({
        display_name: 'Maya',
        bio: 'Hello bio',
        avatar_url: '',
        service_types: [],
        timezone: '',
      }),
    });
    render(
      <TestProviders>
        <ProviderProfilePage />
      </TestProviders>,
    );
    await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());

    const select = screen.getByLabelText(/timezone/i) as HTMLSelectElement;
    expect(select.value).toBe(DETECTED_ZONE);
    // The detected zone is outside the curated list, so it must still
    // be present as an option for the select to show it.
    expect(
      Array.from(select.options).some((o) => o.value === DETECTED_ZONE),
    ).toBe(true);
  });

  it('preserves the saved timezone over the detected zone', async () => {
    render(
      <TestProviders>
        <ProviderProfilePage />
      </TestProviders>,
    );
    await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());

    const select = screen.getByLabelText(/timezone/i) as HTMLSelectElement;
    expect(select.value).toBe('America/Los_Angeles');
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
    render(
      <TestProviders>
        <ProviderProfilePage />
      </TestProviders>,
    );
    await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());

    fireEvent.change(screen.getByDisplayValue('Maya'), {
      target: { value: 'Maya Updated' },
    });
    fireEvent.change(screen.getByDisplayValue('Hello bio'), {
      target: { value: 'New bio' },
    });
    fireEvent.change(screen.getByDisplayValue('SAT Prep, Math'), {
      target: { value: 'Math, Science' },
    });

    fireEvent.click(screen.getByRole('button', { name: /save profile/i }));

    await waitFor(() => {
      const calls = ((global as any).fetch as jest.Mock).mock.calls;
      const read = calls.find(
        (c: any[]) =>
          String(c[0]).includes('/provider/profile') &&
          (c[1]?.method ?? 'GET') === 'GET',
      );
      expect(read).toBeTruthy();
      expect(read[1].headers['Authorization']).toBe('Bearer core-jwt-1');
      const write = calls.find(
        (c: any[]) =>
          String(c[0]).includes('/provider/profile') && c[1]?.method === 'PUT',
      );
      expect(write).toBeTruthy();
      expect(write[1].headers['Authorization']).toBe('Bearer core-jwt-1');
      const body = JSON.parse(write[1].body);
      expect(body.display_name).toBe('Maya Updated');
      expect(body.bio).toBe('New bio');
      // Avatar upload is deferred: no file is sent, so the loaded
      // avatar_url is saved unchanged (never a blob: URL).
      expect(body.avatar_url).toBe('https://example.com/a.png');
      expect(body.service_types).toEqual(['Math', 'Science']);
      expect(body.timezone).toBe('America/Los_Angeles');
    });
  });

  // ---- TKT-293k: session price major<->minor (AC10) ----

  function mockGetPrice(price: number | null | undefined) {
    (global as any).fetch = jest
      .fn()
      .mockImplementation((_url: string, init?: RequestInit) => {
        if ((init?.method ?? 'GET') === 'PUT') {
          return Promise.resolve({ ok: true, json: async () => ({}) });
        }
        return Promise.resolve({
          ok: true,
          json: async () => ({
            display_name: 'Maya',
            bio: 'Hello bio',
            avatar_url: '',
            service_types: [],
            timezone: 'America/Los_Angeles',
            session_price_minor: price,
          }),
        });
      });
  }

  function putBody(): Record<string, unknown> {
    const calls = ((global as any).fetch as jest.Mock).mock.calls;
    const write = calls.find(
      (c: any[]) =>
        String(c[0]).includes('/provider/profile') && c[1]?.method === 'PUT',
    );
    expect(write).toBeTruthy();
    return JSON.parse(write[1].body);
  }

  it('submits major-unit price 123.45 as 12345 minor units', async () => {
    mockGetPrice(undefined);
    render(
      <TestProviders>
        <ProviderProfilePage />
      </TestProviders>,
    );
    await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());
    fireEvent.change(screen.getByLabelText(/session price/i), {
      target: { value: '123.45' },
    });
    fireEvent.click(screen.getByRole('button', { name: /save profile/i }));
    await waitFor(() => expect(putBody().session_price_minor).toBe(12345));
  });

  it('submits 0 as a free session and empty input as null (unset)', async () => {
    mockGetPrice(undefined);
    const { unmount } = render(
      <TestProviders>
        <ProviderProfilePage />
      </TestProviders>,
    );
    await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());
    fireEvent.change(screen.getByLabelText(/session price/i), {
      target: { value: '0' },
    });
    fireEvent.click(screen.getByRole('button', { name: /save profile/i }));
    await waitFor(() => expect(putBody().session_price_minor).toBe(0));
    unmount();

    mockGetPrice(undefined);
    render(
      <TestProviders>
        <ProviderProfilePage />
      </TestProviders>,
    );
    await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());
    // Leave the price input empty.
    fireEvent.click(screen.getByRole('button', { name: /save profile/i }));
    await waitFor(() => expect(putBody().session_price_minor).toBeNull());
  });

  it('renders a saved 12345 as 123.45, a saved 0 as 0.00, and a saved null as empty', async () => {
    mockGetPrice(12345);
    const paid = render(
      <TestProviders>
        <ProviderProfilePage />
      </TestProviders>,
    );
    await waitFor(() =>
      expect(
        (screen.getByLabelText(/session price/i) as HTMLInputElement).value,
      ).toBe('123.45'),
    );
    paid.unmount();

    mockGetPrice(0);
    const free = render(
      <TestProviders>
        <ProviderProfilePage />
      </TestProviders>,
    );
    await waitFor(() =>
      expect(
        (screen.getByLabelText(/session price/i) as HTMLInputElement).value,
      ).toBe('0.00'),
    );
    free.unmount();

    mockGetPrice(null);
    render(
      <TestProviders>
        <ProviderProfilePage />
      </TestProviders>,
    );
    await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());
    expect(
      (screen.getByLabelText(/session price/i) as HTMLInputElement).value,
    ).toBe('');
  });

  it.each([
    ['negative', '-1'],
    ['three fraction digits', '1.234'],
    ['above int32 max minor', '21474836.48'],
  ])(
    'refuses a %s price with a validation error and NO save call',
    async (_label, bad) => {
      mockGetPrice(undefined);
      render(
        <TestProviders>
          <ProviderProfilePage />
        </TestProviders>,
      );
      await waitFor(() =>
        expect(screen.getByDisplayValue('Maya')).toBeTruthy(),
      );
      fireEvent.change(screen.getByLabelText(/session price/i), {
        target: { value: bad },
      });
      fireEvent.click(screen.getByRole('button', { name: /save profile/i }));
      const alert = await screen.findByRole('alert');
      expect(alert.textContent).toBeTruthy();
      const calls = ((global as any).fetch as jest.Mock).mock.calls;
      expect(
        calls.some(
          (c: any[]) =>
            String(c[0]).includes('/provider/profile') &&
            c[1]?.method === 'PUT',
        ),
      ).toBe(false);
    },
  );

  it('sends no profile request when the cached token is null (redirect owns the route)', async () => {
    setCachedToken(null);
    render(
      <TestProviders>
        <ProviderProfilePage />
      </TestProviders>,
    );
    // The form stays on its loading state and never reaches fetch: the
    // route-level redirect to /provider/join handles the null token.
    expect(screen.getByText(/loading profile/i)).toBeTruthy();
    expect((global as any).fetch).not.toHaveBeenCalled();
  });
});
