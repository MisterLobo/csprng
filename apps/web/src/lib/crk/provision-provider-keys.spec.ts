/**
 * TKT-051o (AC5b + AC5c) — the client provisioning helper posts the four
 * base64 blobs to the gateway store route, and the private key never
 * appears in the request.
 *
 * SCOPE: this spec drives the REAL `provisionProviderKeys` helper and the
 * REAL `authApi.storeProviderWrappedKeys` client over a stubbed `fetch`
 * (the same mock-at-fetch-boundary interpretation `post-join-ceremony.spec.ts`
 * records: a web jest spec cannot reach live Core, so AC1's gateway path
 * is covered at the HTTP/fetch boundary). The crypto leaf functions
 * (`generateProviderLongTermKeypair`, `freshKekSalt`,
 * `wrapProviderLongTermPrivkey`, `bytesToBase64`) are stubbed at the
 * module boundary with known fixed bytes — the same bare-factory pattern
 * that suite's TKT-255 note records as required by the
 * `ceremony ⇄ provider-kek` import cycle under jest.
 *
 * All key bytes below are fixed test fixtures — never production keys.
 */

import {
  isProviderKeyProvisioned,
  provisionProviderKeys,
} from './provision-provider-keys';
import { generateProviderLongTermKeypair } from './booking-leg';
import { freshKekSalt } from './provider-kek';
import { wrapProviderLongTermPrivkey } from './booking-leg';
import { setCachedToken } from '../token-store';
import { bytesToBase64 } from './ceremony';
import type { CryptoBackend } from './wasm-crypto';

/**
 * Bare factories: the module under test needs exactly the three leaf
 * functions plus `bytesToBase64`. The real `ceremony` is NOT spread in —
 * the `ceremony ⇄ provider-kek` cycle only resolves in normal evaluation
 * order under jest (TKT-255). `bytesToBase64` is re-implemented over the
 * platform canonical encoder (equivalent standard-alphabet base64).
 */
jest.mock('./booking-leg', () => ({
  generateProviderLongTermKeypair: jest.fn(),
  wrapProviderLongTermPrivkey: jest.fn(),
}));
jest.mock('./provider-kek', () => ({
  freshKekSalt: jest.fn(),
}));
jest.mock('./ceremony', () => ({
  bytesToBase64: (bytes: Uint8Array): string =>
    Buffer.from(bytes).toString('base64'),
}));

const TENANT_ID = 'tenant-1';
const SUB = 'sub-1';
const TOKEN = 'test-token-1';

// Fixed fixtures: distinct fills so each blob is identifiable by its base64.
function filled(byte: number, len: number): Uint8Array {
  return new Uint8Array(len).fill(byte);
}

const PRIVKEY = filled(0x11, 32);
const PUBKEY = filled(0x22, 32);
const KEK_SALT = filled(0x33, 32);
const CRK = filled(0x44, 32);
const CT = filled(0x55, 48); // 32 B plaintext + 16 B tag
const NONCE = filled(0x66, 12);
const WRAP_KID = 'tenant/tenant-1/kek/provider-privkey-wrap/v1';

const backend = {} as CryptoBackend;

function b64(bytes: Uint8Array): string {
  return Buffer.from(bytes).toString('base64');
}

describe('provisionProviderKeys', () => {
  const mockGenerate = generateProviderLongTermKeypair as jest.MockedFunction<
    typeof generateProviderLongTermKeypair
  >;
  const mockFreshSalt = freshKekSalt as jest.MockedFunction<
    typeof freshKekSalt
  >;
  const mockWrap = wrapProviderLongTermPrivkey as jest.MockedFunction<
    typeof wrapProviderLongTermPrivkey
  >;

  let fetchMock: jest.Mock;
  const originalFetch = global.fetch;

  beforeEach(() => {
    jest.clearAllMocks();
    mockGenerate.mockReturnValue({ privkey: PRIVKEY, pubkey: PUBKEY });
    mockFreshSalt.mockReturnValue(KEK_SALT);
    mockWrap.mockReturnValue({ ct: CT, nonce: NONCE, wrapKid: WRAP_KID });
    fetchMock = jest.fn(async () => ({
      ok: true,
      status: 200,
      json: async () => ({
        pubkey_len: 32,
        wrapped_privkey_len: 48,
        wrapped_privkey_nonce_len: 12,
        kek_salt_len: 32,
      }),
    }));
    const holder = globalThis as unknown as Record<string, unknown>;
    holder.fetch = fetchMock as unknown as typeof fetch;
    setCachedToken(TOKEN);
  });

  afterEach(() => {
    setCachedToken(null);
    (globalThis as unknown as Record<string, unknown>).fetch = originalFetch;
  });

  function lastFetchCall(): {
    url: string;
    init: { method?: string; headers?: Record<string, string>; body?: string };
  } {
    const [url, init] = fetchMock.mock.calls[0] as [
      string,
      { method?: string; headers?: Record<string, string>; body?: string },
    ];
    return { url, init };
  }

  it('posts the four blobs', async () => {
    const res = await provisionProviderKeys(backend, CRK, TENANT_ID, SUB);

    // Pinned signature + call order: backend first, crk second; generate →
    // freshKekSalt → wrap, in that order.
    expect(mockGenerate).toHaveBeenCalledWith(backend);
    expect(mockFreshSalt).toHaveBeenCalledWith(backend);
    expect(mockWrap).toHaveBeenCalledWith(
      backend,
      CRK,
      KEK_SALT,
      PRIVKEY,
      TENANT_ID,
      SUB,
    );
    expect(mockGenerate.mock.invocationCallOrder[0]).toBeLessThan(
      mockFreshSalt.mock.invocationCallOrder[0] as number,
    );
    expect(mockFreshSalt.mock.invocationCallOrder[0]).toBeLessThan(
      mockWrap.mock.invocationCallOrder[0] as number,
    );

    // Exactly one store request, to the gateway route, with the bearer.
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const { url, init } = lastFetchCall();
    expect(url).toBe('/api/v1/auth/provider-wrapped-keys');
    expect(init.method).toBe('POST');
    expect(init.headers?.['Authorization']).toBe(`Bearer ${TOKEN}`);

    // The four base64 blobs — and only those four keys (no `kind`, no
    // provider id): pubkey from the keypair, ct/nonce from the wrap with
    // the pinned mapping, salt from freshKekSalt.
    const body = JSON.parse(init.body as string) as Record<string, unknown>;
    expect(Object.keys(body).sort()).toEqual(
      ['kek_salt', 'pubkey', 'wrapped_privkey', 'wrapped_privkey_nonce'].sort(),
    );
    expect(body['pubkey']).toBe(b64(PUBKEY));
    expect(body['wrapped_privkey']).toBe(b64(CT));
    expect(body['wrapped_privkey_nonce']).toBe(b64(NONCE));
    expect(body['kek_salt']).toBe(b64(KEK_SALT));

    expect(res).toEqual({
      pubkey_len: 32,
      wrapped_privkey_len: 48,
      wrapped_privkey_nonce_len: 12,
      kek_salt_len: 32,
    });
  });

  it('never posts the private key', async () => {
    await provisionProviderKeys(backend, CRK, TENANT_ID, SUB);

    const { init } = lastFetchCall();
    const serialized = init.body as string;
    // The private key's base64 appears NOWHERE in the request payload,
    // under no field name.
    expect(serialized).not.toContain(b64(PRIVKEY));
    const body = JSON.parse(serialized) as Record<string, unknown>;
    expect(body['privkey']).toBeUndefined();
    expect(body['private_key']).toBeUndefined();
    expect(Object.values(body)).not.toContain(b64(PRIVKEY));
    // bytesToBase64 itself agrees with the fixture encoding (guards the
    // mock encoder against drifting from the pinned helper).
    expect(b64(PRIVKEY)).toBe(bytesToBase64(PRIVKEY));
  });
});

describe('isProviderKeyProvisioned (one-time check)', () => {
  it('skips only on a valid 32 B pubkey', () => {
    expect(isProviderKeyProvisioned(filled(0x22, 32))).toBe(true);
  });

  it("'[]' (the two-byte default) is NOT provisioned", () => {
    expect(isProviderKeyProvisioned(new Uint8Array([0x5b, 0x5d]))).toBe(false);
  });

  it('31 B and 33 B values are not provisioned', () => {
    expect(isProviderKeyProvisioned(filled(0x22, 31))).toBe(false);
    expect(isProviderKeyProvisioned(filled(0x22, 33))).toBe(false);
  });

  it('null and undefined are not provisioned', () => {
    expect(isProviderKeyProvisioned(null)).toBe(false);
    expect(isProviderKeyProvisioned(undefined)).toBe(false);
  });
});
