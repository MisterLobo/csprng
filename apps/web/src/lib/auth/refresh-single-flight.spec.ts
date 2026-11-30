/**
 * TKT-416d — single-flight lock seam (ADR-017b D9 / D8 "concurrent 401s").
 *
 * Hermetic: `fetch` is a fake; the module-level `refreshInFlight` promise
 * is observed through its public seam. No Gateway, Core, timer or venue.
 */
import {
  runSingleFlightRefresh,
  type RefreshOutcome,
} from './refresh-single-flight';

interface FetchCall {
  url: string;
  method: string;
}

function jsonResponse(body: unknown, status: number): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

const holder = globalThis as { fetch?: typeof fetch };
let originalFetch: typeof fetch | undefined;
let calls: FetchCall[];
let refreshOk: boolean;
let holdRefresh: ((release: () => void) => void) | null;

beforeEach(() => {
  originalFetch = holder.fetch;
  calls = [];
  refreshOk = true;
  holdRefresh = null;
  holder.fetch = jest.fn(
    async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
      const url = String(input);
      const method = (init?.method ?? 'GET').toUpperCase();
      calls.push({ url, method });
      if (url === '/api/auth/refresh' && method === 'POST') {
        if (holdRefresh !== null) {
          await new Promise<void>((release) => holdRefresh?.(release));
        }
        return jsonResponse(
          refreshOk ? { rotated: true } : { code: 'unauthenticated' },
          refreshOk ? 200 : 401,
        );
      }
      if (url === '/api/auth/session' && method === 'GET') {
        return jsonResponse(
          { authenticated: true, subject: 'sub-1', roles: [] },
          200,
        );
      }
      if (url === '/api/auth/session' && method === 'DELETE') {
        return jsonResponse({ cleared: true }, 200);
      }
      throw new Error(`unexpected fetch: ${method} ${url}`);
    },
  ) as unknown as typeof fetch;
});

afterEach(() => {
  if (originalFetch === undefined) {
    delete holder.fetch;
  } else {
    holder.fetch = originalFetch;
  }
});

function refreshCalls(): FetchCall[] {
  return calls.filter(
    (call) => call.url === '/api/auth/refresh' && call.method === 'POST',
  );
}

describe('single-flight refreshInFlight seam (TKT-416d)', () => {
  it('concurrent_401s_one_refresh', async () => {
    // Hold the rotation open so all three callers observe the same
    // in-flight promise before it settles.
    let releaseRefresh: (() => void) | null = null;
    holdRefresh = (release: () => void) => {
      releaseRefresh = release;
    };

    const first = runSingleFlightRefresh();
    const second = runSingleFlightRefresh();
    const third = runSingleFlightRefresh();

    // The named seam coalesces identical concurrent callers.
    expect(second).toBe(first);
    expect(third).toBe(first);
    expect(refreshCalls()).toHaveLength(1);

    expect(releaseRefresh).not.toBeNull();
    (releaseRefresh as () => void)();
    const outcomes = await Promise.all([first, second, third]);

    expect(outcomes).toHaveLength(3);
    expect(outcomes.every((outcome: RefreshOutcome) => outcome.rotated)).toBe(
      true,
    );
    expect(refreshCalls()).toHaveLength(1);
    expect(
      calls.filter(
        (call) => call.url === '/api/auth/session' && call.method === 'GET',
      ),
    ).toHaveLength(1);
  });

  it('failure_clears_in_flight', async () => {
    refreshOk = false;

    const firstPromise = runSingleFlightRefresh();
    const failed = await firstPromise;
    expect(failed.genericFailure).toBe(true);
    expect(refreshCalls()).toHaveLength(1);

    // `finally` released the flag: a later expiry starts a new rotation.
    const laterPromise = runSingleFlightRefresh();
    expect(laterPromise).not.toBe(firstPromise);
    await laterPromise;
    expect(refreshCalls()).toHaveLength(2);
  });
});
