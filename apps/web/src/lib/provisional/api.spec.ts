/**
 * TKT-051e — provisional-guest API client (apps/web/src/lib/provisional/api.ts).
 *
 * Specs the REAL behaviour of the landed client: gateway REST OTP issue/verify
 * (POST /api/v1/provisional/otp/issue, POST /api/v1/provisional/otp/verify,
 * shapes from the ticket's Implementation details) and the ephemeral
 * sessionStorage session under 'csprng_provisional_session' (AC2).
 * Every case drives the real functions with a mocked fetch — no mock data
 * beyond the transport seam.
 */
import {
  issueOtp,
  verifyOtp,
  readProvisionalSession,
  writeProvisionalSession,
  clearProvisionalSession,
} from './api';

const STORAGE_KEY = 'csprng_provisional_session';

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

const realFetch = global.fetch;

afterEach(() => {
  global.fetch = realFetch;
  window.sessionStorage.clear();
  jest.restoreAllMocks();
});

describe('TKT-051e — provisional api: OTP issue/verify (AC2)', () => {
  it('issueOtp POSTs {email} to /api/v1/provisional/otp/issue and returns the challenge', async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    global.fetch = jest.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url: String(url), init });
      return jsonResponse(200, { challenge_id: 'ch-1', expires_in: 600 });
    }) as unknown as typeof fetch;

    const res = await issueOtp('guest@example.com');

    expect(res).toEqual({ challenge_id: 'ch-1', expires_in: 600 });
    expect(calls).toHaveLength(1);
    expect(calls[0]!.url).toBe('/api/v1/provisional/otp/issue');
    expect(calls[0]!.init?.method).toBe('POST');
    expect(JSON.parse(String(calls[0]!.init?.body))).toEqual({
      email: 'guest@example.com',
    });
  });

  it('verifyOtp POSTs {challenge_id, code} to /api/v1/provisional/otp/verify and returns the session token', async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    global.fetch = jest.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url: String(url), init });
      return jsonResponse(200, {
        session_token: 'tok-1',
        expires_at: '2030-01-01T00:00:00.000Z',
      });
    }) as unknown as typeof fetch;

    const res = await verifyOtp('ch-1', '123456');

    expect(res).toEqual({
      session_token: 'tok-1',
      expires_at: '2030-01-01T00:00:00.000Z',
    });
    expect(calls).toHaveLength(1);
    expect(calls[0]!.url).toBe('/api/v1/provisional/otp/verify');
    expect(calls[0]!.init?.method).toBe('POST');
    expect(JSON.parse(String(calls[0]!.init?.body))).toEqual({
      challenge_id: 'ch-1',
      code: '123456',
    });
  });

  it('surfaces gateway failures as JourneyApiError carrying the server code/message', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(429, {
        code: 'rate_limited',
        message: 'Too many requests.',
      }),
    ) as unknown as typeof fetch;

    await expect(issueOtp('guest@example.com')).rejects.toMatchObject({
      name: 'JourneyApiError',
      code: 'rate_limited',
      message: 'Too many requests.',
      status: 429,
    });
  });
});

describe('TKT-051e — provisional api: ephemeral sessionStorage session (AC2/AC5)', () => {
  it('writeProvisionalSession stores the session under the storage key; read returns it', () => {
    expect(window.sessionStorage.getItem(STORAGE_KEY)).toBeNull();

    writeProvisionalSession({ token: 'tok-1', expiresAt: Date.now() + 60_000 });

    // AC2 bar: after a successful verify the key is non-null.
    expect(window.sessionStorage.getItem(STORAGE_KEY)).not.toBeNull();
    expect(readProvisionalSession()).toEqual({
      token: 'tok-1',
      expiresAt: expect.any(Number),
    });
  });

  it('readProvisionalSession nulls the key once the session has expired (zero residue)', () => {
    writeProvisionalSession({ token: 'tok-1', expiresAt: Date.now() - 1000 });

    expect(readProvisionalSession()).toBeNull();
    // AC5 bar: the expired entry is removed, not left behind.
    expect(window.sessionStorage.getItem(STORAGE_KEY)).toBeNull();
  });

  it('readProvisionalSession returns null for missing or malformed entries', () => {
    expect(readProvisionalSession()).toBeNull();

    window.sessionStorage.setItem(STORAGE_KEY, 'not-json');
    expect(readProvisionalSession()).toBeNull();

    window.sessionStorage.setItem(STORAGE_KEY, JSON.stringify({ token: '' }));
    expect(readProvisionalSession()).toBeNull();
  });

  it('clearProvisionalSession removes the key (zero residue)', () => {
    writeProvisionalSession({ token: 'tok-1', expiresAt: Date.now() + 60_000 });
    expect(window.sessionStorage.getItem(STORAGE_KEY)).not.toBeNull();

    clearProvisionalSession();

    expect(window.sessionStorage.getItem(STORAGE_KEY)).toBeNull();
  });
});
