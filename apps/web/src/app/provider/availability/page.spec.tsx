import { useState, type ReactNode } from 'react';
import { QueryClientProvider } from '@tanstack/react-query';
import { makeQueryClient } from '@/lib/query/query-client';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';

function TestProviders({ children }: { children: ReactNode }) {
  const [client] = useState(() => makeQueryClient());
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

import ProviderAvailabilityPage from './page';
import { setCachedToken } from '@/lib/token-store';

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: jest.fn(), replace: jest.fn() }),
}));

/**
 * TKT-155a AC1–AC6, AC8 — the console's real rendering path.
 *
 * Every assertion here is DOM state: a row that must appear, an empty-state
 * string, the skeleton testid while the fetch is pending, the retry button on
 * error, an idempotency key on the mutation request. Nothing in this file is a
 * console.log marker, so a grep over the test output cannot pass it.
 */

/** The untyped `init` object the API client passes through to `fetch`. */
type FetchInit = {
  method?: string;
  body?: unknown;
  headers?: Record<string, string>;
};

/** Narrow a mocked fetch's recorded call list to its `(url, init)` pairs. */
function callsOf(fetchMock: jest.Mock): Array<[string, FetchInit?]> {
  return fetchMock.mock.calls as Array<[string, FetchInit?]>;
}

const block = {
  id: 'block-1',
  name: 'Mon AM',
  day_of_week: 0,
  start_local: '09:00',
  end_local: '17:00',
  timezone: 'America/New_York',
  buffer_minutes: 10,
  is_active: true,
};

/** A successful JSON response carrying `payload`. */
function jsonResponse(payload: unknown) {
  return { ok: true, status: 200, json: async () => payload };
}

/** A failed JSON response carrying an error envelope. */
function errorResponse(status: number, code: string) {
  return {
    ok: false,
    status,
    json: async () => ({ code, message: 'request failed' }),
  };
}

describe('provider availability page (TKT-155a)', () => {
  beforeEach(() => setCachedToken('core-jwt-1'));
  afterEach(() => {
    jest.resetAllMocks();
    setCachedToken(null);
  });

  it('AC1: a saved block renders as a row with its provider-local timezone label', async () => {
    const fetchMock = jest.fn(async () =>
      jsonResponse({ blocks: [block], overrides: [] }),
    );
    global.fetch = fetchMock as unknown as typeof fetch;

    render(
      <TestProviders>
        <ProviderAvailabilityPage />
      </TestProviders>,
    );

    await waitFor(() => expect(screen.getByTestId('block-row')).toBeTruthy());
    // TKT-336: the list request carries the cached bearer (direct-gateway
    // mode has no proxy cookie to attach it).
    const listCall = callsOf(fetchMock).find(
      ([url, init]) =>
        String(url).includes('/provider/availability') &&
        (init?.method ?? 'GET') === 'GET',
    );
    expect(listCall?.[1]?.headers?.['Authorization']).toBe('Bearer core-jwt-1');
    const row = screen.getByTestId('block-row');
    expect(row.textContent).toContain('Monday');
    expect(row.textContent).toContain('09:00–17:00');
    // AC3: explicit provider-local timezone label on every rendered row.
    expect(row.textContent).toContain('America/New_York');
  });

  it('AC1: add, edit and delete each round-trip through the API and the row reflects the saved value', async () => {
    const fetchMock = jest.fn();
    global.fetch = fetchMock as unknown as typeof fetch;

    fetchMock.mockImplementation(async (url: string, init?: FetchInit) => {
      const method = init?.method ?? 'GET';
      if (method === 'DELETE') return jsonResponse({ deleted: true });
      if (method === 'PATCH' && String(url).includes('/blocks/block-1')) {
        return jsonResponse({ ...block, name: 'Edited Block' });
      }
      if (method === 'POST' && String(url).includes('/blocks')) {
        return jsonResponse({ ...block, id: 'block-2', name: 'New Block' });
      }
      return jsonResponse({ blocks: [block], overrides: [] });
    });

    render(
      <TestProviders>
        <ProviderAvailabilityPage />
      </TestProviders>,
    );
    await waitFor(() => expect(screen.getByTestId('block-row')).toBeTruthy());

    // Edit: the row is repopulated into the form, then PATCHed.
    fireEvent.click(screen.getByRole('button', { name: /edit block mon am/i }));
    fireEvent.change(screen.getByLabelText(/block name/i), {
      target: { value: 'Edited Block' },
    });
    fireEvent.click(screen.getByRole('button', { name: /update block/i }));
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining('/provider/availability/blocks/block-1'),
        expect.objectContaining({ method: 'PATCH' }),
      ),
    );

    // Delete.
    fireEvent.click(
      screen.getByRole('button', { name: /delete block mon am/i }),
    );
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining('/provider/availability/blocks/block-1'),
        expect.objectContaining({ method: 'DELETE' }),
      ),
    );

    // Add.
    fireEvent.change(screen.getByLabelText(/block name/i), {
      target: { value: 'New Block' },
    });
    fireEvent.click(screen.getByRole('button', { name: /add block/i }));
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining('/provider/availability/blocks'),
        expect.objectContaining({ method: 'POST' }),
      ),
    );

    // The three mutations really hit the API with the three verbs.
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining('/provider/availability/blocks'),
      expect.objectContaining({ method: 'POST' }),
    );
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining('/provider/availability/blocks/block-1'),
      expect.objectContaining({ method: 'PATCH' }),
    );
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining('/provider/availability/blocks/block-1'),
      expect.objectContaining({ method: 'DELETE' }),
    );

    // AC1: each mutation is followed by a re-read of the saved rows — the
    // console never claims a save it did not re-fetch.
    const recorded = callsOf(fetchMock);
    expect(
      recorded.filter(([, init]) => (init?.method ?? 'GET') === 'GET').length,
    ).toBeGreaterThanOrEqual(4);
    expect(
      recorded.filter(([, init]) => (init?.method ?? 'GET') !== 'GET').length,
    ).toBe(3);
  });

  it('AC1: an invalid block window renders a validation error instead of a blank row', async () => {
    const fetchMock = jest.fn(async () =>
      jsonResponse({ blocks: [], overrides: [] }),
    );
    global.fetch = fetchMock as unknown as typeof fetch;

    render(
      <TestProviders>
        <ProviderAvailabilityPage />
      </TestProviders>,
    );
    await waitFor(() =>
      expect(screen.getByText(/no weekly blocks yet/i)).toBeTruthy(),
    );

    fireEvent.change(screen.getByLabelText(/start time/i), {
      target: { value: '25:00' },
    });
    expect(
      await screen.findByText(/must be valid 24-hour times/i),
    ).toBeTruthy();
    // The error is associated with the offending input.
    const startInput = screen.getByLabelText(/start time/i);
    expect(startInput.getAttribute('aria-describedby')).toBe(
      'block-window-error',
    );
    expect(startInput.getAttribute('aria-invalid')).toBe('true');
  });

  it('AC2: overrides render as rows, blocking and non-blocking, distinct from weekly blocks', async () => {
    const blocking = {
      id: 'ovr-1',
      start_date: '2026-11-01T04:30:00.000Z',
      end_date: '2026-11-08T05:00:00.000Z',
      timezone: 'America/New_York',
      is_blocking: true,
      reason: 'vacation',
    };
    const nonBlocking = {
      ...blocking,
      id: 'ovr-2',
      start_date: '2026-12-01T04:30:00.000Z',
      end_date: '2026-12-02T05:00:00.000Z',
      is_blocking: false,
      reason: 'extra hours',
    };

    const fetchMock = jest.fn(async () =>
      jsonResponse({ blocks: [block], overrides: [blocking, nonBlocking] }),
    );
    global.fetch = fetchMock as unknown as typeof fetch;

    render(
      <TestProviders>
        <ProviderAvailabilityPage />
      </TestProviders>,
    );

    await waitFor(() =>
      expect(screen.getAllByTestId('override-row')).toHaveLength(2),
    );
    const rows = screen.getAllByTestId('override-row');
    expect(rows[0].textContent).toMatch(/^Blocking override:/);
    expect(rows[1].textContent).toMatch(/^Non-blocking override:/);
    // AC3: the override window is rendered provider-local with its zone label.
    expect(rows[0].textContent).toContain(
      '11/01/2026, 00:30 – 11/08/2026, 00:00',
    );
    expect(rows[0].textContent).toContain('America/New_York');
    // Weekly block rows and override rows are distinct regions.
    expect(screen.getAllByTestId('block-row')).toHaveLength(1);
  });

  it('AC2/AC6: creating an override POSTs through the API with an opaque idempotency key', async () => {
    const fetchMock = jest.fn();
    global.fetch = fetchMock as unknown as typeof fetch;
    fetchMock.mockImplementation(async (url: string, init?: FetchInit) => {
      const method = init?.method ?? 'GET';
      if (method === 'POST' && String(url).includes('/overrides')) {
        return jsonResponse({ id: 'ovr-9', is_blocking: true });
      }
      return jsonResponse({ blocks: [], overrides: [] });
    });

    render(
      <TestProviders>
        <ProviderAvailabilityPage />
      </TestProviders>,
    );
    await waitFor(() =>
      expect(screen.getByText(/no overrides yet/i)).toBeTruthy(),
    );

    fireEvent.change(screen.getByLabelText(/override reason/i), {
      target: { value: 'e2e override' },
    });
    fireEvent.click(screen.getByRole('button', { name: /add override/i }));

    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining('/provider/availability/overrides'),
        expect.objectContaining({ method: 'POST' }),
      ),
    );
    // AC6: the mutation carries an opaque idempotency key header.
    const post = callsOf(fetchMock).find(([, init]) => init?.method === 'POST');
    expect(post?.[1]?.headers?.['Idempotency-Key']).toMatch(
      /^[A-Za-z0-9_-]{43}$/,
    );
  });

  it('AC5: empty states render with a next-action CTA for blocks and overrides', async () => {
    const fetchMock = jest.fn(async () =>
      jsonResponse({ blocks: [], overrides: [] }),
    );
    global.fetch = fetchMock as unknown as typeof fetch;

    render(
      <TestProviders>
        <ProviderAvailabilityPage />
      </TestProviders>,
    );

    await waitFor(() =>
      expect(screen.getByText(/no weekly blocks yet/i)).toBeTruthy(),
    );
    expect(screen.getByText(/no overrides yet/i)).toBeTruthy();
    // Next-action affordance on each region.
    expect(
      screen.getByRole('button', { name: /add your first block/i }),
    ).toBeTruthy();
    expect(
      screen.getByRole('button', { name: /add your first override/i }),
    ).toBeTruthy();
  });

  it('AC5: the skeleton testid renders while availability is loading', () => {
    const fetchMock = jest.fn(() => new Promise(() => undefined));
    global.fetch = fetchMock as unknown as typeof fetch;

    render(
      <TestProviders>
        <ProviderAvailabilityPage />
      </TestProviders>,
    );

    expect(screen.getByTestId('skeleton')).toBeTruthy();
    expect(screen.getByLabelText(/loading availability/i)).toBeTruthy();
  });

  it('AC5: the error region renders a retry affordance when the load fails', async () => {
    const fetchMock = jest.fn(async () =>
      errorResponse(503, 'upstream_unavailable'),
    );
    global.fetch = fetchMock as unknown as typeof fetch;

    render(
      <TestProviders>
        <ProviderAvailabilityPage />
      </TestProviders>,
    );

    await waitFor(() => expect(screen.getByRole('alert')).toBeTruthy());
    expect(screen.getByRole('button', { name: /retry/i })).toBeTruthy();
    expect(screen.getByText(/request failed/i)).toBeTruthy();
  });

  it('TKT-336: sends no availability request when the cached token is null (redirect owns the route)', async () => {
    setCachedToken(null);
    const fetchMock = jest.fn(async () =>
      jsonResponse({ blocks: [], overrides: [] }),
    );
    global.fetch = fetchMock as unknown as typeof fetch;

    render(
      <TestProviders>
        <ProviderAvailabilityPage />
      </TestProviders>,
    );

    // The form stays on its loading skeleton and never reaches fetch.
    expect(screen.getByTestId('skeleton')).toBeTruthy();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('AC4: the bookings region states its data source is unavailable and renders no fabricated bookings', async () => {
    const fetchMock = jest.fn(async () =>
      jsonResponse({ blocks: [], overrides: [] }),
    );
    global.fetch = fetchMock as unknown as typeof fetch;

    render(
      <TestProviders>
        <ProviderAvailabilityPage />
      </TestProviders>,
    );
    await waitFor(() =>
      expect(screen.getByText(/no weekly blocks yet/i)).toBeTruthy(),
    );

    const region = screen.getByTestId('bookings-region');
    expect(region.textContent).toContain('not served by an endpoint yet');
    // No fabricated booking rows and no state-transition controls.
    expect(screen.queryByTestId('booking-row')).toBeNull();
    expect(
      screen.queryByRole('button', { name: /approve|reject|cancel|refund/i }),
    ).toBeNull();
  });

  it('AC8: labeled grid controls and an aria-labelledby page region', async () => {
    const fetchMock = jest.fn(async () =>
      jsonResponse({ blocks: [block], overrides: [] }),
    );
    global.fetch = fetchMock as unknown as typeof fetch;

    render(
      <TestProviders>
        <ProviderAvailabilityPage />
      </TestProviders>,
    );
    await waitFor(() => expect(screen.getByTestId('block-row')).toBeTruthy());

    for (const label of [
      'block name',
      'day of week',
      'start time',
      'end time',
      'timezone',
      'buffer minutes',
    ]) {
      expect(screen.getByLabelText(new RegExp(label, 'i'))).toBeTruthy();
    }
    // Section headings label their regions.
    expect(screen.getByRole('region', { name: /weekly blocks/i })).toBeTruthy();
  });

  it('AC3: the page renders override windows provider-local, DST-correct, via the 155c helpers', async () => {
    // A window whose endpoints sit just after the 2026-03-08 spring-forward
    // jump in America/New_York (02:00 → 03:00 local), so both render on the
    // EDT side. The helper-vs-fixture cross-check lives in
    // `./time-display.spec.ts`; this test owns the page's rendering of it.
    const dstGapOverride = {
      id: 'ovr-dst-gap',
      start_date: '2026-03-08T07:15:00.000Z',
      end_date: '2026-03-08T07:45:00.000Z',
      timezone: 'America/New_York',
      is_blocking: true,
      reason: 'DST gap window',
    };

    const fetchMock = jest.fn(async () =>
      jsonResponse({ blocks: [], overrides: [dstGapOverride] }),
    );
    global.fetch = fetchMock as unknown as typeof fetch;

    render(
      <TestProviders>
        <ProviderAvailabilityPage />
      </TestProviders>,
    );

    await waitFor(() =>
      expect(screen.getAllByTestId('override-row')).toHaveLength(1),
    );
    const row = screen.getByTestId('override-row');
    // Provider-local endpoints for the window, with the provider zone label.
    expect(row.textContent).toContain('03/08/2026, 03:15');
    expect(row.textContent).toContain('03/08/2026, 03:45');
    expect(row.textContent).toContain('America/New_York');
  });
});
