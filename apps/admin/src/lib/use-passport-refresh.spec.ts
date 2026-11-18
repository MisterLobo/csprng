/**
 * TKT-316o — usePassportRefresh unit spec (2026-11-18 M-Refresh-Discipline
 * AMEND, backend-lead close-stage ratification d4eb1c5e/2e5d3419): the
 * refresh POST carries the page's closed-set walk token so the ops seam
 * can advance the `walk_positions` furthest-step marker.
 *
 * Pinned contract:
 *  - step provided ⇒ ONE POST to /v1/passport/refresh, body
 *    `{"step":"<token>"}`, `Content-Type: application/json`,
 *    `credentials: 'same-origin'`, `X-CSRF-Token` echo when the tenant
 *    CSRF cookie is present.
 *  - step omitted ⇒ ONE POST with NO body and NO Content-Type (the
 *    sliding TTL still refreshes; the furthest-step marker is simply not
 *    fed).
 *  - no CSRF cookie ⇒ NO request issued (the POST would be refused
 *    fail-closed anyway).
 *  - any failure — non-2xx (incl. 422 out-of-vocabulary) or a network
 *    rejection — is fail-silent: never a throw, never a redirect, never
 *    a retry; nothing blocks render.
 */
import { renderHook, waitFor } from '@testing-library/react';

import { usePassportRefresh } from './use-passport-refresh';

const CSRF_COOKIE_NAME = 'csprng.tenant.csrf';
const realFetch = global.fetch;

type FetchCall = [string, RequestInit | undefined];

function setCsrfCookie(value: string | null): void {
  if (value === null) {
    document.cookie = `${CSRF_COOKIE_NAME}=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/`;
    return;
  }
  document.cookie = `${CSRF_COOKIE_NAME}=${value}; path=/`;
}

function headersOf(init: RequestInit | undefined): Record<string, string> {
  return (init?.headers ?? {}) as Record<string, string>;
}

describe('usePassportRefresh (TKT-316o)', () => {
  let calls: FetchCall[];

  function stubFetch(
    impl: (url: string, init?: RequestInit) => Promise<unknown>,
  ) {
    global.fetch = jest.fn(async (url: string, init?: RequestInit) => {
      calls.push([url, init]);
      return impl(url, init);
    }) as unknown as typeof fetch;
  }

  beforeEach(() => {
    calls = [];
    stubFetch(async () => ({
      ok: true,
      status: 200,
      json: async () => ({ status: 'ok' }),
    }));
  });

  afterEach(() => {
    global.fetch = realFetch;
    setCsrfCookie(null);
  });

  it('sends {"step":"<token>"} with Content-Type application/json when a step is provided', async () => {
    setCsrfCookie('csrf-test');
    renderHook(() => usePassportRefresh('welcome'));
    await waitFor(() => expect(calls).toHaveLength(1));
    const [url, init] = calls[0];
    expect(url).toBe('/v1/passport/refresh');
    expect(init?.method).toBe('POST');
    expect(init?.credentials).toBe('same-origin');
    expect(init?.body).toBe(JSON.stringify({ step: 'welcome' }));
    expect(headersOf(init)['Content-Type']).toBe('application/json');
    expect(headersOf(init)['X-CSRF-Token']).toBe('csrf-test');
  });

  it('sends an empty body and no Content-Type when no step is provided (sliding TTL still fires)', async () => {
    setCsrfCookie('csrf-test');
    renderHook(() => usePassportRefresh());
    await waitFor(() => expect(calls).toHaveLength(1));
    const [, init] = calls[0];
    expect(init?.body).toBeUndefined();
    expect(headersOf(init)['Content-Type']).toBeUndefined();
    expect(headersOf(init)['X-CSRF-Token']).toBe('csrf-test');
  });

  it('issues no request when the CSRF cookie is absent', () => {
    setCsrfCookie(null);
    renderHook(() => usePassportRefresh('complete'));
    expect(calls).toHaveLength(0);
  });

  it('fails silently on a non-2xx response (e.g. 422 out-of-vocabulary)', async () => {
    setCsrfCookie('csrf-test');
    stubFetch(async () => ({
      ok: false,
      status: 422,
      json: async () => ({ code: 'validation_failed' }),
    }));
    expect(() => renderHook(() => usePassportRefresh('welcome'))).not.toThrow();
    await waitFor(() => expect(calls).toHaveLength(1));
  });

  it('fails silently on a network rejection (no retry, no throw)', async () => {
    setCsrfCookie('csrf-test');
    stubFetch(async () => {
      throw new Error('network down');
    });
    expect(() => renderHook(() => usePassportRefresh('welcome'))).not.toThrow();
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls).toHaveLength(1);
  });
});
