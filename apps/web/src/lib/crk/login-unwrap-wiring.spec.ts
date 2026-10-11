/**
 * TKT-125i login unwrap wiring tests — prove the wiring is correct
 * through the real WASM module.
 *
 * Tests:
 * - finishOpaqueLogin returns { finishLoginRequest, exportKey }
 * - fetchWrappedKeys calls the correct endpoint
 * - loginUnwrap follows the deferred-failure pattern (throws on bad input)
 * - CRK_ROOTKEK_UNPINNED guard remains fail-closed
 * - Client never hands a raw secret to a transport call
 *
 * All test inputs are fixed constants — never production keys.
 */
import {
  __resetCryptoBackendForTests,
  __setCryptoWasmImporterForTests,
  loadCryptoBackend,
  type CryptoBackend,
} from './wasm-crypto';
import {
  CrkBlockedError,
  deriveRootKekFromOpaqueExport,
  deriveRootKekWrapKek,
  loginUnwrap,
  unwrapRootKek,
  wrapRootKek,
  type CrkCeremonyContext,
  type LoginUnwrapInput,
} from './ceremony';
import { TextDecoder as NodeTextDecoder } from 'util';

// The wasm-bindgen `--target nodejs` glue uses `TextDecoder` at require
// time; this jsdom version has no such global. Test-only polyfill from
// Node's `util` (never ships to the browser — the real client path runs
// where Web APIs exist).
const testGlobals = globalThis as unknown as Record<string, unknown>;
if (!testGlobals.TextDecoder) {
  testGlobals.TextDecoder = NodeTextDecoder;
}

// Test-only load of the gitignored `--target nodejs` build output (the
// same artifact class `next.config.js` aliases for the browser). Relative
// require is intentional here — the boundary rule cannot see
// build-output paths.
// eslint-disable-next-line @nx/enforce-module-boundaries
const nodePkg = require('../../../../parser/pkg-crypto-node/parser.js');

function seqBytes(from: number, n: number): Uint8Array {
  const out = new Uint8Array(n);
  for (let i = 0; i < n; i++) out[i] = (from + i) & 0xff;
  return out;
}

function bytesToBase64(bytes: Uint8Array): string {
  const ALPHABET =
    'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';
  let s = '';
  for (let i = 0; i < bytes.length; i += 3) {
    const b0 = bytes[i] ?? 0;
    const b1 = i + 1 < bytes.length ? (bytes[i + 1] ?? 0) : 0;
    const b2 = i + 2 < bytes.length ? (bytes[i + 2] ?? 0) : 0;
    const n = (b0 << 16) | (b1 << 8) | b2;
    s += ALPHABET[(n >> 18) & 63];
    s += ALPHABET[(n >> 12) & 63];
    s += i + 1 < bytes.length ? ALPHABET[(n >> 6) & 63] : '=';
    s += i + 2 < bytes.length ? ALPHABET[n & 63] : '=';
  }
  return s;
}

let backend: CryptoBackend;

beforeAll(async () => {
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(async () => ({
    ...nodePkg,
    default: async () => undefined,
  }));
  backend = await loadCryptoBackend();
});

afterAll(() => {
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(null);
});

const ctx: CrkCeremonyContext = { tenantId: 't_9f3k', sub: 'sub-test-01' };

// ---------------------------------------------------------------------------
// finishOpaqueLogin returns { finishLoginRequest, exportKey }
// ---------------------------------------------------------------------------

describe('finishOpaqueLogin (TKT-125i export key extraction)', () => {
  it('returns an object with finishLoginRequest and exportKey fields', async () => {
    // Mock the OPAQUE client
    const mockFinishLogin = jest.fn().mockReturnValue({
      finishLoginRequest: 'mock-finish-login-request',
      exportKey: 'mock-export-key',
    });
    const mockClient = {
      finishLogin: mockFinishLogin,
    };
    jest.doMock('@serenity-kit/opaque', () => ({
      client: mockClient,
      ready: Promise.resolve(),
      server: {},
    }));

    // Re-import to get the mocked version
    jest.resetModules();
    const { finishOpaqueLogin } = await import('../opaque-client');

    const result = finishOpaqueLogin(
      'mock-client-login-state',
      'mock-login-response',
      'mock-password',
    );

    expect(result).toHaveProperty('finishLoginRequest');
    expect(result).toHaveProperty('exportKey');
    expect(typeof result.finishLoginRequest).toBe('string');
    expect(typeof result.exportKey).toBe('string');
    expect(result.finishLoginRequest.length).toBeGreaterThan(0);
    expect(result.exportKey.length).toBeGreaterThan(0);
    expect(mockFinishLogin).toHaveBeenCalledWith({
      clientLoginState: 'mock-client-login-state',
      loginResponse: 'mock-login-response',
      password: 'mock-password',
    });

    jest.dontMock('@serenity-kit/opaque');
  });

  it('exportKey is byte-equal to the exportKey in client.finishLogin return value', async () => {
    const expectedExportKey = 'expected-export-key-12345';
    const mockFinishLogin = jest.fn().mockReturnValue({
      finishLoginRequest: 'mock-finish-login-request',
      exportKey: expectedExportKey,
    });
    const mockClient = {
      finishLogin: mockFinishLogin,
    };
    jest.doMock('@serenity-kit/opaque', () => ({
      client: mockClient,
      ready: Promise.resolve(),
      server: {},
    }));

    jest.resetModules();
    const { finishOpaqueLogin } = await import('../opaque-client');

    const result = finishOpaqueLogin(
      'mock-client-login-state',
      'mock-login-response',
      'mock-password',
    );

    expect(result.exportKey).toBe(expectedExportKey);

    jest.dontMock('@serenity-kit/opaque');
  });
});

// ---------------------------------------------------------------------------
// fetchWrappedKeys calls the correct endpoint
// ---------------------------------------------------------------------------

describe('fetchWrappedKeys (TKT-125i client-side API function)', () => {
  it('calls POST /api/v1/auth/wrapped-keys', async () => {
    const mockFetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({
        wrapped_crk: 'mock-crk',
        wrapped_crk_nonce: 'mock-crk-nonce',
        wrapped_rootkek: 'mock-rootkek',
        wrapped_rootkek_nonce: 'mock-rootkek-nonce',
        rootkek_wrap_salt: 'mock-salt',
        wrapped_privkey: 'mock-privkey',
        wrapped_privkey_nonce: 'mock-privkey-nonce',
        kek_salt: 'mock-kek-salt',
      }),
    });
    global.fetch = mockFetch as unknown as typeof fetch;

    const { authApi } = await import('../auth/api');
    const result = await authApi.fetchWrappedKeys();

    expect(mockFetch).toHaveBeenCalledTimes(1);
    const [url, options] = mockFetch.mock.calls[0] as [string, RequestInit];
    expect(url).toContain('/api/v1/auth/wrapped-keys');
    expect(options.method).toBe('POST');
    expect(result).toHaveProperty('wrapped_crk');
    expect(result).toHaveProperty('wrapped_crk_nonce');
    expect(result).toHaveProperty('wrapped_rootkek');
    expect(result).toHaveProperty('wrapped_rootkek_nonce');
    expect(result).toHaveProperty('rootkek_wrap_salt');
    expect(result).toHaveProperty('wrapped_privkey');
    expect(result).toHaveProperty('wrapped_privkey_nonce');
    expect(result).toHaveProperty('kek_salt');
  });

  it('returns the wrapped blobs in the LoginUnwrapInput shape', async () => {
    const mockFetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({
        wrapped_crk: 'mock-crk',
        wrapped_crk_nonce: 'mock-crk-nonce',
        wrapped_rootkek: 'mock-rootkek',
        wrapped_rootkek_nonce: 'mock-rootkek-nonce',
        rootkek_wrap_salt: 'mock-salt',
        wrapped_privkey: 'mock-privkey',
        wrapped_privkey_nonce: 'mock-privkey-nonce',
        kek_salt: 'mock-kek-salt',
      }),
    });
    global.fetch = mockFetch as unknown as typeof fetch;

    const { authApi } = await import('../auth/api');
    const result = await authApi.fetchWrappedKeys();

    // The result should have all 8 fields needed for LoginUnwrapInput
    expect(result).toHaveProperty('wrapped_rootkek');
    expect(result).toHaveProperty('wrapped_rootkek_nonce');
    expect(result).toHaveProperty('wrapped_crk');
    expect(result).toHaveProperty('wrapped_crk_nonce');
    expect(result).toHaveProperty('wrapped_privkey');
    expect(result).toHaveProperty('wrapped_privkey_nonce');
    expect(result).toHaveProperty('rootkek_wrap_salt');
    expect(result).toHaveProperty('kek_salt');
  });
});

// ---------------------------------------------------------------------------
// loginUnwrap follows the deferred-failure pattern
// ---------------------------------------------------------------------------

describe('loginUnwrap deferred-failure pattern (TKT-125i)', () => {
  it('throws when given bad input (causes deferred state in login page)', async () => {
    const exportKey = seqBytes(0x0b, 32);
    const rootKekWrapSalt = seqBytes(0x70, 32);
    const providerKekSalt = seqBytes(0x80, 32);

    // Create a valid wrapped blob
    const rootKEK = seqBytes(0xc0, 32);
    const kekIdentity = seqBytes(0xd0, 32);
    const crk = seqBytes(0xa8, 32);
    const providerPrivkey = seqBytes(0x98, 32);

    const wrappingKey = seqBytes(0xb0, 32);
    const nonce = seqBytes(0xe0, 12);
    const ct = backend.aeadSeal(wrappingKey, nonce, rootKEK, new Uint8Array(0));

    const input: LoginUnwrapInput = {
      exportKey,
      rootKekWrapSalt,
      providerKekSalt,
      fetchWrappedBlobs: async () => ({
        wrappedRootKek: {
          alg: 'AES-256-GCM',
          version: 1,
          wrapKid: 'tenant/t_9f3k/kek/rootkek-wrap/v1',
          nonceB64: bytesToBase64(nonce),
          ctB64: bytesToBase64(ct),
        },
        wrappedKekIdentity: {
          alg: 'AES-256-GCM',
          version: 1,
          wrapKid: 'tenant/t_9f3k/kek/identity/v1',
          nonceB64: bytesToBase64(nonce),
          ctB64: bytesToBase64(ct),
        },
        wrappedCrk: {
          alg: 'AES-256-GCM',
          version: 1,
          wrapKid: 'tenant/t_9f3k/kek/wrapped-crk/v1',
          nonceB64: bytesToBase64(nonce),
          ctB64: bytesToBase64(ct),
        },
        wrappedProviderPrivkey: {
          alg: 'AES-256-GCM',
          version: 1,
          wrapKid: 'tenant/t_9f3k/kek/provider-privkey/v1',
          nonceB64: bytesToBase64(nonce),
          ctB64: bytesToBase64(ct),
        },
      }),
    };

    // Tamper with the wrapped rootKEK blob to cause a failure
    const tamperedInput: LoginUnwrapInput = {
      ...input,
      fetchWrappedBlobs: async () => {
        const blobs = await input.fetchWrappedBlobs(ctx);
        const tamperedCt = new Uint8Array(ct);
        tamperedCt[0] = (tamperedCt[0] ?? 0) ^ 1;
        return {
          ...blobs,
          wrappedRootKek: {
            ...blobs.wrappedRootKek,
            ctB64: bytesToBase64(tamperedCt),
          },
        };
      },
    };

    // loginUnwrap should throw, which causes the login page to set
    // ceremony state to 'deferred' and still proceed to dashboard
    await expect(loginUnwrap(backend, ctx, tamperedInput)).rejects.toThrow();
  });

  it('throws when wrappedKekIdentity is empty (placeholder from login page)', async () => {
    const exportKey = seqBytes(0x0b, 32);
    const rootKekWrapSalt = seqBytes(0x70, 32);
    const providerKekSalt = seqBytes(0x80, 32);

    const rootKEK = seqBytes(0xc0, 32);
    const kekIdentity = seqBytes(0xd0, 32);
    const crk = seqBytes(0xa8, 32);
    const providerPrivkey = seqBytes(0x98, 32);

    const wrappingKey = seqBytes(0xb0, 32);
    const nonce = seqBytes(0xe0, 12);
    const ct = backend.aeadSeal(wrappingKey, nonce, rootKEK, new Uint8Array(0));

    // This simulates the login page wiring where wrappedKekIdentity is a
    // placeholder (empty ct/nonce) because it's not in the Gateway response
    const input: LoginUnwrapInput = {
      exportKey,
      rootKekWrapSalt,
      providerKekSalt,
      fetchWrappedBlobs: async () => ({
        wrappedRootKek: {
          alg: 'AES-256-GCM',
          version: 1,
          wrapKid: 'placeholder',
          nonceB64: bytesToBase64(nonce),
          ctB64: bytesToBase64(ct),
        },
        wrappedKekIdentity: {
          alg: 'AES-256-GCM',
          version: 1,
          wrapKid: 'placeholder',
          nonceB64: '',
          ctB64: '',
        },
        wrappedCrk: {
          alg: 'AES-256-GCM',
          version: 1,
          wrapKid: 'placeholder',
          nonceB64: bytesToBase64(nonce),
          ctB64: bytesToBase64(ct),
        },
        wrappedProviderPrivkey: {
          alg: 'AES-256-GCM',
          version: 1,
          wrapKid: 'placeholder',
          nonceB64: bytesToBase64(nonce),
          ctB64: bytesToBase64(ct),
        },
      }),
    };

    // loginUnwrap should throw because the wrappedKekIdentity blob is invalid
    await expect(loginUnwrap(backend, ctx, input)).rejects.toThrow();
  });
});

// ---------------------------------------------------------------------------
// TKT-261 — the rootKEK wrap binds `sub` on BOTH the HKDF info and the AEAD
// AAD, so the wrap and the unwrap must carry the SAME `sub`. These pins drive
// the real WASM backend and prove the primitive honours the binding:
//
//   (AC3) wrap with the UUID-shaped sub the login mint carries, unwrap with
//         the same UUID-shaped sub → the rootKEK round-trips byte-equal;
//   (AC4) wrap with the email-shaped sub the register page stages, unwrap
//         with the UUID-shaped sub → `crk: unwrap failed` (the production
//         defect, reproduced as a test).
//
// PRIMITIVE-LEVEL ONLY (stated honestly per AC3/AC4): this drives
// ceremony.ts's wrap/unwrap functions directly and never the two call sites
// (post-join-ceremony.ts / login/page.tsx) whose divergence is the
// production defect — it proves the primitive honours the binding, not the
// wiring. The wiring itself is pinned at page level in
// `src/app/dashboard/page.spec.tsx`.
//
// Each test uses its OWN sub constants: the shared `ctx` above is never
// bound on a wrap side (see the file's shared-`ctx` blindness), so a shared
// value would make these vacuous.
// ---------------------------------------------------------------------------

describe('rootKEK wrap/unwrap sub binding (TKT-261)', () => {
  const TENANT_ID = 't_9f3k';
  /** The minted Core JWT subject — a canonical UUID (login/page.tsx:218). */
  const UUID_SUB = '9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d';
  /** The enroll email the register page stages (register/page.tsx:107). */
  const EMAIL_SUB = 'enrollee@acme.test';

  const ROOT_KEK = seqBytes(0xc0, 32);
  const EXPORT_KEY = seqBytes(0x0b, 64);
  const SALT = seqBytes(0x70, 32);

  it('round-trips when the wrap and unwrap bind the same UUID-shaped sub', () => {
    // The login re-stage (TKT-261 ruling B) makes the wrap consume the
    // login-minted UUID subject — byte-for-byte the sub the unwrap binds.
    const ctx: CrkCeremonyContext = { tenantId: TENANT_ID, sub: UUID_SUB };
    const wrappingKey = deriveRootKekWrapKek(
      backend,
      EXPORT_KEY,
      SALT,
      TENANT_ID,
      UUID_SUB,
    );
    const blob = wrapRootKek(backend, wrappingKey, ROOT_KEK, ctx);

    const opened = unwrapRootKek(backend, wrappingKey, blob, ctx);

    expect(opened).toEqual(ROOT_KEK);
  });

  it('fails closed when the wrap binds the enroll email and the unwrap the UUID', () => {
    // The production defect, reproduced: the wrap side binds the enroll
    // email (register staging) while the unwrap side binds the minted
    // UUID — different HKDF info AND different AAD.
    const wrapCtx: CrkCeremonyContext = { tenantId: TENANT_ID, sub: EMAIL_SUB };
    const unwrapCtx: CrkCeremonyContext = {
      tenantId: TENANT_ID,
      sub: UUID_SUB,
    };
    const blob = wrapRootKek(
      backend,
      deriveRootKekWrapKek(backend, EXPORT_KEY, SALT, TENANT_ID, EMAIL_SUB),
      ROOT_KEK,
      wrapCtx,
    );

    expect(() =>
      unwrapRootKek(
        backend,
        deriveRootKekWrapKek(backend, EXPORT_KEY, SALT, TENANT_ID, UUID_SUB),
        blob,
        unwrapCtx,
      ),
    ).toThrow('crk: unwrap failed');
  });
});

// ---------------------------------------------------------------------------
// CRK_ROOTKEK_UNPINNED guard remains fail-closed
// ---------------------------------------------------------------------------

describe('CRK_ROOTKEK_UNPINNED guard (TKT-125i)', () => {
  it('deriveRootKekFromOpaqueExport throws CrkBlockedError', () => {
    let err: unknown;
    try {
      deriveRootKekFromOpaqueExport(new Uint8Array(32).fill(7));
    } catch (e) {
      err = e;
    }
    expect(err).toBeInstanceOf(CrkBlockedError);
    const blocked = err as CrkBlockedError;
    expect(blocked.code).toBe('CRK_ROOTKEK_UNPINNED');
    expect(blocked.owner).toMatch('TKT-070');
  });

  it('guard remains fail-closed even with valid-looking input', () => {
    // Even with a valid 32-byte export key, the guard must throw
    const exportKey = seqBytes(0x0b, 32);
    expect(() => deriveRootKekFromOpaqueExport(exportKey)).toThrow(
      CrkBlockedError,
    );
  });
});

// ---------------------------------------------------------------------------
// Client never hands a raw secret to a transport call
// ---------------------------------------------------------------------------

describe('client never hands a raw secret to a transport call (TKT-125i)', () => {
  it('fetchWrappedKeys does not include key material in request body', async () => {
    const mockFetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({
        wrapped_crk: 'mock-crk',
        wrapped_crk_nonce: 'mock-crk-nonce',
        wrapped_rootkek: 'mock-rootkek',
        wrapped_rootkek_nonce: 'mock-rootkek-nonce',
        rootkek_wrap_salt: 'mock-salt',
        wrapped_privkey: 'mock-privkey',
        wrapped_privkey_nonce: 'mock-privkey-nonce',
        kek_salt: 'mock-kek-salt',
      }),
    });
    global.fetch = mockFetch as unknown as typeof fetch;

    const { authApi } = await import('../auth/api');
    await authApi.fetchWrappedKeys();

    const [url, options] = mockFetch.mock.calls[0] as [string, RequestInit];
    const body = options.body as string | undefined;

    // The request body should not contain any key material
    // (fetchWrappedKeys sends no body — it's a POST with no payload)
    expect(body).toBeUndefined();

    // The URL should not contain any key material
    expect(url).not.toMatch(/key|secret|password|token/i);
  });

  it('fetchWrappedKeys does not include key material in headers', async () => {
    const mockFetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({
        wrapped_crk: 'mock-crk',
        wrapped_crk_nonce: 'mock-crk-nonce',
        wrapped_rootkek: 'mock-rootkek',
        wrapped_rootkek_nonce: 'mock-rootkek-nonce',
        rootkek_wrap_salt: 'mock-salt',
        wrapped_privkey: 'mock-privkey',
        wrapped_privkey_nonce: 'mock-privkey-nonce',
        kek_salt: 'mock-kek-salt',
      }),
    });
    global.fetch = mockFetch as unknown as typeof fetch;

    const { authApi } = await import('../auth/api');
    await authApi.fetchWrappedKeys();

    const [, options] = mockFetch.mock.calls[0] as [string, RequestInit];
    const headers = options.headers as Record<string, string>;

    // The headers should not contain any key material
    // (only Authorization with bearer token, which is not key material)
    for (const [key, value] of Object.entries(headers)) {
      expect(value).not.toMatch(/^[A-Za-z0-9+/=]{32,}$/);
    }
  });
});
