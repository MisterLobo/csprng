/**
 * TKT-396 — the browser's capability echo on the enroll legs.
 *
 * These cases drive the REAL `authApi` over a stubbed `fetch`, so the
 * assertions describe the actual JSON body the browser would POST. The
 * optional third argument carries the server-signed provider capability;
 * legacy callers (`/auth/register`) pass only two arguments and must keep
 * producing the byte-identical two-field body.
 */
import { authApi } from './api';

interface CapturedEnrollRequest {
  url: string;
  method: string;
  body: Record<string, unknown>;
}

describe('authApi enroll invite_token (TKT-396)', () => {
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

  it('enroll start sends invite_token when the capability is provided', async () => {
    await authApi.authEnrollStart('user@example.com', 'reg-req', 'cap-jwt');

    const request = onlyRequest();
    expect(request.url).toMatch(/\/api\/v1\/auth\/enroll$/);
    expect(request.method).toBe('POST');
    expect(
      Object.prototype.hasOwnProperty.call(request.body, 'invite_token'),
    ).toBe(true);
    expect(request.body).toEqual({
      sub: 'user@example.com',
      registration_request: 'reg-req',
      invite_token: 'cap-jwt',
    });
  });

  it('enroll start omits invite_token for a legacy two-argument caller', async () => {
    await authApi.authEnrollStart('user@example.com', 'reg-req');

    const request = onlyRequest();
    expect(request.url).toMatch(/\/api\/v1\/auth\/enroll$/);
    expect(request.method).toBe('POST');
    expect(
      Object.prototype.hasOwnProperty.call(request.body, 'invite_token'),
    ).toBe(false);
    expect(request.body).toEqual({
      sub: 'user@example.com',
      registration_request: 'reg-req',
    });
  });

  it('enroll finish sends invite_token when the capability is provided', async () => {
    await authApi.authEnrollFinish('user@example.com', 'reg-upload', 'cap-jwt');

    const request = onlyRequest();
    expect(request.url).toMatch(/\/api\/v1\/auth\/enroll$/);
    expect(request.method).toBe('POST');
    expect(
      Object.prototype.hasOwnProperty.call(request.body, 'invite_token'),
    ).toBe(true);
    expect(request.body).toEqual({
      sub: 'user@example.com',
      registration_upload: 'reg-upload',
      invite_token: 'cap-jwt',
    });
  });

  it('enroll finish omits invite_token for a legacy two-argument caller', async () => {
    await authApi.authEnrollFinish('user@example.com', 'reg-upload');

    const request = onlyRequest();
    expect(request.url).toMatch(/\/api\/v1\/auth\/enroll$/);
    expect(request.method).toBe('POST');
    expect(
      Object.prototype.hasOwnProperty.call(request.body, 'invite_token'),
    ).toBe(false);
    expect(request.body).toEqual({
      sub: 'user@example.com',
      registration_upload: 'reg-upload',
    });
  });
});
