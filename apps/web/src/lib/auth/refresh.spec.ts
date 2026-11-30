/**
 * TKT-416d — expiry-only, no-replay refresh behavior (ADR-017b D9).
 *
 * Hermetic: `fetch` is a fake that records every call; no Gateway, Core
 * or browser storage is touched. The labels are the ticket's pinned case
 * names and are matched verbatim by the acceptance bars.
 */
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

import { fetchProtectedSession } from './api';
import {
  isExpiryUnauthorized,
  onProtectedResponse,
  type RefreshOutcome,
  type SessionView,
} from './refresh-single-flight';

const EXPIRY_BODY = { code: 'access_token_expired' };

interface FetchCall {
  url: string;
  method: string;
  body?: string;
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
let sessionOk: boolean;
let sessionBody: unknown;
let deleteOk: boolean;

beforeEach(() => {
  originalFetch = holder.fetch;
  calls = [];
  refreshOk = true;
  sessionOk = true;
  deleteOk = true;
  sessionBody = {
    authenticated: true,
    subject: 'sub-1',
    roles: ['member'],
    token: 'must-not-be-echoed',
  };
  holder.fetch = jest.fn(
    async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
      const url = String(input);
      const method = (init?.method ?? 'GET').toUpperCase();
      calls.push({
        url,
        method,
        body: init?.body === undefined ? undefined : String(init.body),
      });
      if (url === '/api/auth/refresh' && method === 'POST') {
        return jsonResponse(
          refreshOk ? { rotated: true } : { code: 'unauthenticated' },
          refreshOk ? 200 : 401,
        );
      }
      if (url === '/api/auth/session' && method === 'GET') {
        return jsonResponse(sessionBody, sessionOk ? 200 : 401);
      }
      if (url === '/api/auth/session' && method === 'DELETE') {
        return jsonResponse({ cleared: true }, deleteOk ? 200 : 500);
      }
      if (url === '/api/consent/payment' && method === 'POST') {
        // The non-idempotent protected request that produced the 401.
        return jsonResponse(EXPIRY_BODY, 401);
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
  return calls.filter((call) => call.url === '/api/auth/refresh');
}

function sessionGets(): FetchCall[] {
  return calls.filter(
    (call) => call.url === '/api/auth/session' && call.method === 'GET',
  );
}

function sessionDeletes(): FetchCall[] {
  return calls.filter(
    (call) => call.url === '/api/auth/session' && call.method === 'DELETE',
  );
}

describe('expiry-only protected-request handling (TKT-416d)', () => {
  it('expiry_401_triggers_once', async () => {
    expect(isExpiryUnauthorized(401, EXPIRY_BODY)).toBe(true);

    const outcome = await onProtectedResponse(401, EXPIRY_BODY);

    expect(refreshCalls()).toHaveLength(1);
    expect(sessionGets()).toHaveLength(1);
    expect(outcome?.rotated).toBe(true);
    expect(outcome?.genericFailure).toBe(false);
  });

  it('no_refresh_on_403', async () => {
    const outcome = await onProtectedResponse(403, EXPIRY_BODY);

    expect(outcome).toBeNull();
    expect(refreshCalls()).toHaveLength(0);
    expect(sessionGets()).toHaveLength(0);
  });

  it('no_refresh_on_validation_failure', async () => {
    const outcome = await onProtectedResponse(401, {
      code: 'validation_failed',
    });

    expect(outcome).toBeNull();
    expect(refreshCalls()).toHaveLength(0);
    expect(sessionGets()).toHaveLength(0);
  });

  it('no_timer_refresh', () => {
    const source = readFileSync(
      resolve(__dirname, 'refresh-single-flight.ts'),
      'utf8',
    );
    expect(source).not.toMatch(/setInterval|setTimeout/);
    // Merely loading the seam schedules nothing: no fetch without an
    // expiry event.
    expect(calls).toHaveLength(0);
  });

  it('no_replay_non_idempotent', async () => {
    // The protected POST produced the 401. It is made once by the caller.
    await holder.fetch?.('/api/consent/payment', {
      method: 'POST',
      body: JSON.stringify({ amount: 1 }),
    });
    const before = calls.length;

    const outcome = await onProtectedResponse(401, EXPIRY_BODY);

    expect(outcome?.rotated).toBe(true);
    // No second presentation of the protected POST: rotation is the only
    // follow-up, and rehydration is a GET to the session route.
    expect(
      calls.filter(
        (call) => call.url === '/api/consent/payment' && call.method === 'POST',
      ),
    ).toHaveLength(1);
    expect(calls.length).toBe(before + 2); // 1 refresh POST + 1 session GET
  });

  it('rehydrate_no_token_echo', async () => {
    const outcome = await onProtectedResponse(401, EXPIRY_BODY);

    expect(sessionGets()).toHaveLength(1);
    const session = outcome?.session as SessionView;
    expect(Object.keys(session).sort()).toEqual([
      'authenticated',
      'roles',
      'subject',
    ]);
    expect(session.authenticated).toBe(true);
    expect(session.subject).toBe('sub-1');
    expect(JSON.stringify(session)).not.toContain('must-not-be-echoed');
  });

  it('no_cookie_no_refresh', async () => {
    const outcome = await onProtectedResponse(401, EXPIRY_BODY, {
      hasRefreshCredential: () => false,
    });

    expect(outcome).toBeNull();
    expect(refreshCalls()).toHaveLength(0);
    expect(sessionDeletes()).toHaveLength(0);
  });

  it('rotation_failure_clears_both', async () => {
    refreshOk = false;

    const outcome = await onProtectedResponse(401, EXPIRY_BODY);

    const failure = outcome as RefreshOutcome;
    expect(failure.rotated).toBe(false);
    expect(failure.session).toBeNull();
    expect(failure.genericFailure).toBe(true);
    // One BFF DELETE clears the access and refresh cookies together.
    expect(sessionDeletes()).toHaveLength(1);
    expect(sessionGets()).toHaveLength(0);
  });

  it('remember_no_stepup_bypass', async () => {
    const outcomes: (RefreshOutcome | null)[] = [];
    for (const remember of [false, true]) {
      const outcome = await onProtectedResponse(401, EXPIRY_BODY, { remember });
      outcomes.push(outcome);
    }

    expect(outcomes[0]?.rotated).toBe(true);
    expect(outcomes[1]?.rotated).toBe(true);
    // The remember hint changes neither the decision nor the wire shape:
    // no step-up or limiter bypass field is emitted by the client.
    expect(refreshCalls()).toHaveLength(2);
    expect(refreshCalls().every((call) => call.body === undefined)).toBe(true);
    expect(JSON.stringify(refreshCalls())).not.toMatch(
      /step.?up|bypass|remember|fingerprint/i,
    );
  });
});

/**
 * AC12 — the PRODUCTION trigger, not just the seam. These cases drive the
 * real `fetchProtectedSession` client over a fetch fake: the first
 * `GET /api/auth/session` answers with the status/body under test, and the
 * rotation's rehydration GET answers with a token-free session. No Gateway,
 * Core, timer or browser storage is touched.
 */
describe('production expiry-401 trigger (TKT-416d AC12)', () => {
  let seen: FetchCall[];
  let firstSessionStatus: number;
  let firstSessionBody: unknown;

  beforeEach(() => {
    seen = [];
    firstSessionStatus = 401;
    firstSessionBody = { code: 'access_token_expired' };
    holder.fetch = jest.fn(
      async (
        input: RequestInfo | URL,
        init?: RequestInit,
      ): Promise<Response> => {
        const url = String(input);
        const method = (init?.method ?? 'GET').toUpperCase();
        seen.push({ url, method });
        if (url === '/api/auth/session' && method === 'GET') {
          const reads = seen.filter(
            (call) => call.url === '/api/auth/session' && call.method === 'GET',
          ).length;
          if (reads === 1) {
            return jsonResponse(firstSessionBody, firstSessionStatus);
          }
          return jsonResponse(
            { authenticated: true, subject: 'sub-1', roles: ['member'] },
            200,
          );
        }
        if (url === '/api/auth/refresh' && method === 'POST') {
          return jsonResponse({ rotated: true }, 200);
        }
        if (url === '/api/auth/session' && method === 'DELETE') {
          return jsonResponse({ cleared: true }, 200);
        }
        throw new Error(`unexpected fetch: ${method} ${url}`);
      },
    ) as unknown as typeof fetch;
  });

  function productionRefreshCalls(): FetchCall[] {
    return seen.filter(
      (call) => call.url === '/api/auth/refresh' && call.method === 'POST',
    );
  }

  it('expiry_401_triggers_single_flight', async () => {
    const session = await fetchProtectedSession();

    // Exactly one BFF rotation for the expiry-caused 401; the retried
    // session read is the rotation's rehydration GET, not a replay.
    expect(productionRefreshCalls()).toHaveLength(1);
    expect(session?.authenticated).toBe(true);
    expect(session?.subject).toBe('sub-1');
    expect(session?.roles).toEqual(['member']);
    expect(JSON.stringify(session)).not.toContain('token');
    expect(seen.filter((call) => call.url.includes('/api/v1/'))).toHaveLength(
      0,
    );
  });

  it('production_403_no_refresh', async () => {
    firstSessionStatus = 403;

    expect(await fetchProtectedSession()).toBeNull();
    expect(productionRefreshCalls()).toHaveLength(0);
  });

  it('production_non_expiry_401_no_refresh', async () => {
    firstSessionStatus = 401;
    firstSessionBody = { code: 'validation_failed' };

    expect(await fetchProtectedSession()).toBeNull();
    expect(productionRefreshCalls()).toHaveLength(0);
  });

  it('no_direct_gateway_refresh_from_trigger', async () => {
    await fetchProtectedSession();

    // The rotation stayed on the same-origin BFF path: no Gateway origin,
    // no `/api/v1/auth/refresh`, no direct credential call from the client.
    expect(
      seen.filter(
        (call) => call.url.includes('/api/v1/') || call.url.includes('gateway'),
      ),
    ).toHaveLength(0);
    expect(productionRefreshCalls()).toHaveLength(1);
  });
});
