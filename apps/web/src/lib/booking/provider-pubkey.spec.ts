import { JourneyApiError } from './api';
import { fetchProviderPubkey } from './api';
import { bytesToBase64 } from '../crk/ceremony';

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
});

describe('fetchProviderPubkey', () => {
  it('fetchProviderPubkey decodes a 32-byte pubkey', async () => {
    const bytes = new Uint8Array(32);
    for (let i = 0; i < 32; i++) bytes[i] = i + 1;
    const b64 = bytesToBase64(bytes);
    const spy = jest.fn(async () => jsonResponse(200, { pubkey: b64 }));
    global.fetch = spy as unknown as typeof fetch;

    const token = 'test-token-123';
    const providerId = 'prov-1';
    const result = await fetchProviderPubkey(providerId, token);

    expect(result).toBeInstanceOf(Uint8Array);
    expect(result).toHaveLength(32);
    expect(Array.from(result)).toEqual(Array.from(bytes));

    const call = spy.mock.calls[0] as unknown as [string, RequestInit];
    expect(call[0]).toBe(
      `/api/v1/providers/${encodeURIComponent(providerId)}/pubkey`,
    );
    expect(call[1].method).toBe('GET');
    const headers = call[1].headers as Record<string, string>;
    expect(headers['Authorization']).toBe(`Bearer ${token}`);
  });

  it('fetchProviderPubkey throws typed error on miss', async () => {
    const spy = jest.fn(async () =>
      jsonResponse(404, { code: 'provider_not_found', message: 'miss' }),
    );
    global.fetch = spy as unknown as typeof fetch;

    await expect(fetchProviderPubkey('prov-missing', 'tok')).rejects.toBeInstanceOf(
      JourneyApiError,
    );
    try {
      await fetchProviderPubkey('prov-missing', 'tok');
    } catch (err) {
      expect((err as JourneyApiError).status).toBe(404);
    }
  });

  it('fetchProviderPubkey throws typed error on auth failure', async () => {
    const spy = jest.fn(async () =>
      jsonResponse(401, { code: 'unauthorized', message: 'no bearer' }),
    );
    global.fetch = spy as unknown as typeof fetch;

    await expect(fetchProviderPubkey('prov-1', 'bad')).rejects.toBeInstanceOf(
      JourneyApiError,
    );
    try {
      await fetchProviderPubkey('prov-1', 'bad');
    } catch (err) {
      expect((err as JourneyApiError).status).toBe(401);
    }
  });
});