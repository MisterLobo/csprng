/**
 * TKT-396 — the browser's capability echo on the enroll legs.
 *
 * These cases drive the REAL `authApi` over a stubbed `fetch`, so the
 * assertions describe the actual request the browser would POST: the
 * server-signed provider capability travels as the `x-invite-token` HEADER,
 * never in the JSON body. The optional third argument carries that token;
 * legacy callers (`/auth/register`) pass only two arguments and must keep
 * producing the byte-identical two-field body with NO capability header.
 */
import { authApi } from './api';

interface CapturedEnrollRequest {
  url: string;
  method: string;
  headers: Record<string, string>;
  body: Record<string, unknown>;
}

describe('authApi enroll x-invite-token header (TKT-396)', () => {
  const holder = globalThis as { fetch?: typeof fetch };
  let originalFetch: typeof fetch | undefined;
  let requests: CapturedEnrollRequest[];

  beforeEach(() => {
    originalFetch = holder.fetch;
    requests = [];
    holder.fetch = jest.fn(
      async (input: RequestInfo | URL, init?: RequestInit) => {
        requests.push({
          url: String(input),
          method: init?.method ?? 'GET',
          headers: (init?.headers ?? {}) as Record<string, string>,
          body: JSON.parse(String(init?.body)) as Record<string, unknown>,
        });
        return {
          ok: true,
          status: 200,
          json: async () => ({
            registration_response: 'resp',
            enrolled: true,
            sub: 'sub-1',
          }),
        } as Response;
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

  function onlyRequest(): CapturedEnrollRequest {
    expect(requests).toHaveLength(1);
    const request = requests[0];
    expect(request).toBeDefined();
    return request as CapturedEnrollRequest;
  }

  it('enroll start sends x-invite-token header when the capability is provided', async () => {
    await authApi.authEnrollStart('user@example.com', 'reg-req', 'cap-jwt');

    const request = onlyRequest();
    expect(request.url).toMatch(/\/api\/v1\/auth\/enroll$/);
    expect(request.method).toBe('POST');
    // The credential is a header, opaque to the browser.
    expect(request.headers['x-invite-token']).toBe('cap-jwt');
    // It must NOT leak into the JSON body.
    expect(
      Object.prototype.hasOwnProperty.call(request.body, 'invite_token'),
    ).toBe(false);
    expect(request.body).toEqual({
      sub: 'user@example.com',
      registration_request: 'reg-req',
    });
  });

  it('enroll start omits x-invite-token header for a legacy two-argument caller', async () => {
    await authApi.authEnrollStart('user@example.com', 'reg-req');

    const request = onlyRequest();
    expect(request.url).toMatch(/\/api\/v1\/auth\/enroll$/);
    expect(request.method).toBe('POST');
    expect(
      Object.prototype.hasOwnProperty.call(request.headers, 'x-invite-token'),
    ).toBe(false);
    expect(request.body).toEqual({
      sub: 'user@example.com',
      registration_request: 'reg-req',
    });
  });

  it('enroll finish sends x-invite-token header when the capability is provided', async () => {
    await authApi.authEnrollFinish('user@example.com', 'reg-upload', 'cap-jwt');

    const request = onlyRequest();
    expect(request.url).toMatch(/\/api\/v1\/auth\/enroll$/);
    expect(request.method).toBe('POST');
    expect(request.headers['x-invite-token']).toBe('cap-jwt');
    expect(
      Object.prototype.hasOwnProperty.call(request.body, 'invite_token'),
    ).toBe(false);
    expect(request.body).toEqual({
      sub: 'user@example.com',
      registration_upload: 'reg-upload',
    });
  });

  it('enroll finish omits x-invite-token header for a legacy two-argument caller', async () => {
    await authApi.authEnrollFinish('user@example.com', 'reg-upload');

    const request = onlyRequest();
    expect(request.url).toMatch(/\/api\/v1\/auth\/enroll$/);
    expect(request.method).toBe('POST');
    expect(
      Object.prototype.hasOwnProperty.call(request.headers, 'x-invite-token'),
    ).toBe(false);
    expect(request.body).toEqual({
      sub: 'user@example.com',
      registration_upload: 'reg-upload',
    });
  });
});
