/**
 * TKT-352c — bootstrap-leg (bearer-carrying) ops client request shapes.
 *
 * Thin suite: one call per wizard-consumes verb through a stubbed fetch;
 * asserts the `Authorization: Bearer` attach from the stored bootstrap
 * credential and an `x-request-id` on every call. No cross-assertions
 * against `tenant-journey/api.ts` — that module's spec owns the shared
 * wire behavior. No network, no wall clock.
 */
import { CSRF_COOKIE_NAME } from '../tenant-journey/api';
import { tenantJourneyApi } from './api';

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

describe('bootstrapTenantJourneyApi (bootstrap leg)', () => {
  const realFetch = global.fetch;

  function installFetch(body: unknown = {}) {
    const fetchMock = jest.fn(async () => jsonResponse(200, body));
    global.fetch = fetchMock as unknown as typeof fetch;
    return fetchMock;
  }

  beforeEach(() => {
    window.sessionStorage.clear();
    window.sessionStorage.setItem(
      'csprng.bootstrap_credential',
      'bootstrap-token-test',
    );
    document.cookie = `${CSRF_COOKIE_NAME}=csrf-test; Path=/`;
  });

  afterEach(() => {
    global.fetch = realFetch;
    jest.restoreAllMocks();
    window.sessionStorage.clear();
    document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0; Path=/`;
  });

  const calls: Array<[string, () => Promise<unknown>]> = [
    ['slugAvailable', () => tenantJourneyApi.slugAvailable('acme')],
    [
      'createTenant',
      () =>
        tenantJourneyApi.createTenant({
          name: 'Acme',
          slug: 'acme',
          admin_email: 'a@b.co',
        }),
    ],
    ['getTenant', () => tenantJourneyApi.getTenant('acme')],
    [
      'patchTenant',
      () => tenantJourneyApi.patchTenant('acme', { name: 'Acme 2' }),
    ],
    ['getStatus', () => tenantJourneyApi.getStatus('acme')],
    ['completeTenant', () => tenantJourneyApi.completeTenant('acme')],
    ['retryTenant', () => tenantJourneyApi.retryTenant('acme')],
    [
      'createInvitation',
      () =>
        tenantJourneyApi.createInvitation('acme', {
          email: 'a@b.co',
          role: 'b2.org_member',
        }),
    ],
    ['listInvitations', () => tenantJourneyApi.listInvitations('acme')],
  ];

  for (const [name, run] of calls) {
    it(`bootstrap-${name} carries the bearer and an x-request-id`, async () => {
      const fetchMock = installFetch({});
      await run();
      expect(fetchMock).toHaveBeenCalledTimes(1);
      const [, init] = fetchMock.mock.calls[0] as [string, RequestInit];
      const headers = init.headers as Record<string, string>;
      expect(headers['Authorization']).toBe('Bearer bootstrap-token-test');
      expect(typeof headers['x-request-id']).toBe('string');
      expect(headers['x-request-id'].length).toBeGreaterThan(0);
    });
  }
});
