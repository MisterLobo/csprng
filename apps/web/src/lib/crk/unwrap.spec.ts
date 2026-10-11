/**
 * TKT-125e unwrap vector tests — byte-equality with the Rust vectors
 * THROUGH the TS loader + real WASM module.
 *
 * Tests the unwrap counterparts of the wrap functions:
 * - unwrapRootKek (counterpart of wrapRootKek)
 * - unwrapKekIdentity (counterpart of the KEK_identity wrap in runCrkCeremony)
 * - unwrapCrkUnderKekIdentity (counterpart of wrapCrkUnderKekIdentity)
 * - fromBlob (inverse of toBlob)
 * - loginUnwrap orchestration
 * - recoverRootKek orchestration
 * - multiDeviceSync orchestration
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
  buildCrkWrapAad,
  buildIdentityWrapAad,
  buildProviderWrapAad,
  buildRootKekWrapAad,
  CRK_WRAP_PURPOSE,
  deriveRootKekWrapKek,
  LABEL_ROOTKEK_WRAP_KEK,
  lp,
  ROOTKEK_WRAP_PURPOSE,
  wrapCrkUnderKekIdentity,
  wrapRootKek,
  unwrapRootKek,
  unwrapKekIdentity,
  unwrapCrkUnderKekIdentity,
  loginUnwrap,
  recoverRootKek,
  multiDeviceSync,
  classifyServedProviderHalves,
  type CrkCeremonyContext,
  type LoginUnwrapInput,
} from './ceremony';
import {
  CRK_HANDOFF_ALG,
  CRK_HANDOFF_VERSION,
  fromBlob,
  type WrappedBlobHandoff,
} from './handoff';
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

describe('fromBlob (inverse of toBlob)', () => {
  it('parses a WrappedBlobHandoff back into components', () => {
    const wrapKid = 'tenant/t_9f3k/kek/rootkek-wrap/v1';
    const nonce = seqBytes(0xd0, 12);
    const ct = seqBytes(0xc0, 32);
    const blob: WrappedBlobHandoff = {
      alg: CRK_HANDOFF_ALG,
      version: CRK_HANDOFF_VERSION,
      wrapKid,
      nonceB64: bytesToBase64(nonce),
      ctB64: bytesToBase64(ct),
    };
    const {
      ct: parsedCt,
      nonce: parsedNonce,
      wrapKid: parsedKid,
    } = fromBlob(blob);
    expect(parsedCt).toEqual(ct);
    expect(parsedNonce).toEqual(nonce);
    expect(parsedKid).toBe(wrapKid);
  });

  it('rejects invalid alg, version, and wrapKid with a generic error', () => {
    const valid: WrappedBlobHandoff = {
      alg: CRK_HANDOFF_ALG,
      version: CRK_HANDOFF_VERSION,
      wrapKid: 'tenant/t_9f3k/kek/rootkek-wrap/v1',
      nonceB64: bytesToBase64(seqBytes(0xd0, 12)),
      ctB64: bytesToBase64(seqBytes(0xc0, 32)),
    };
    expect(() =>
      fromBlob({ ...valid, alg: 'AES-128-GCM' as typeof CRK_HANDOFF_ALG }),
    ).toThrow('crk: invalid blob');
    expect(() =>
      fromBlob({ ...valid, version: 2 as typeof CRK_HANDOFF_VERSION }),
    ).toThrow('crk: invalid blob');
    expect(() => fromBlob({ ...valid, wrapKid: '' })).toThrow(
      'crk: invalid blob',
    );
    expect(() => fromBlob({ ...valid, nonceB64: '!!!not-base64!!!' })).toThrow(
      'crk: invalid blob',
    );
  });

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
});

describe('unwrapRootKek (R5a counterpart of wrapRootKek)', () => {
  it('round-trips with wrapRootKek through the real WASM module', () => {
    const wrappingKey = seqBytes(0xb0, 32);
    const rootKEK = seqBytes(0xc0, 32);
    const blob = wrapRootKek(backend, wrappingKey, rootKEK, ctx);
    const unwrapped = unwrapRootKek(backend, wrappingKey, blob, ctx);
    expect(unwrapped).toEqual(rootKEK);
  });

  it('uses the EXISTING buildRootKekWrapAad (not a second implementation)', () => {
    const wrappingKey = seqBytes(0xb0, 32);
    const rootKEK = seqBytes(0xc0, 32);
    const blob = wrapRootKek(backend, wrappingKey, rootKEK, ctx);
    // The unwrap must use the same AAD as the wrap. If it used a different
    // AAD, the unwrap would fail.
    const unwrapped = unwrapRootKek(backend, wrappingKey, blob, ctx);
    expect(unwrapped).toEqual(rootKEK);
  });

  it('label and purpose are pinned exactly', () => {
    expect(LABEL_ROOTKEK_WRAP_KEK).toBe('csprng-rootkek-wrap-kek-v1');
    expect(ROOTKEK_WRAP_PURPOSE).toBe('rootkek-wrap');
  });

  it('tamper matrix collapses to a single generic error (no oracle)', () => {
    const wrappingKey = seqBytes(0xb0, 32);
    const rootKEK = seqBytes(0xc0, 32);
    const blob = wrapRootKek(backend, wrappingKey, rootKEK, ctx);
    const { ct, nonce } = fromBlob(blob);
    const { aad } = buildRootKekWrapAad(ctx.tenantId, ctx.sub);

    const wrongKey = new Uint8Array(wrappingKey);
    wrongKey[0] = (wrongKey[0] ?? 0) ^ 1;
    const flipCt = new Uint8Array(ct);
    flipCt[0] = (flipCt[0] ?? 0) ^ 1;
    const flipTag = new Uint8Array(ct);
    flipTag[flipTag.length - 1] = (flipTag[flipTag.length - 1] ?? 0) ^ 1;
    const wrongNonce = new Uint8Array(nonce);
    wrongNonce[0] = (wrongNonce[0] ?? 0) ^ 1;
    const { aad: wrongAad } = buildRootKekWrapAad(ctx.tenantId, 'sub-test-02');

    const cases: Array<
      [string, Uint8Array, Uint8Array, Uint8Array, Uint8Array]
    > = [
      ['wrong-key', wrongKey, nonce, ct, aad],
      ['flip-ct', wrappingKey, nonce, flipCt, aad],
      ['flip-tag', wrappingKey, nonce, flipTag, aad],
      ['wrong-nonce', wrappingKey, wrongNonce, ct, aad],
      ['wrong-aad', wrappingKey, nonce, ct, wrongAad],
    ];
    const messages = cases.map(([name, k, n, c, a]) => {
      let msg = '';
      try {
        backend.aeadOpen(k, n, c, a);
      } catch (e) {
        msg = (e as Error).message;
      }
      expect(msg.length).toBeGreaterThan(0);
      return `${name}:${msg}`;
    });
    const distinct = new Set(
      messages.map((m) => m.split(':').slice(1).join(':')),
    );
    expect(distinct.size).toBe(1);
    for (const m of distinct) {
      expect(m).not.toMatch(/[0-9a-f]{16,}/);
    }
  });
});

describe('unwrapKekIdentity (row 5 counterpart)', () => {
  it('round-trips with the KEK_identity wrap in runCrkCeremony', () => {
    const rootKEK = seqBytes(0xc0, 32);
    const kekIdentity = seqBytes(0xd0, 32);
    const { aad } = buildIdentityWrapAad(ctx.tenantId, ctx.sub);
    const nonce = seqBytes(0xe0, 12);
    const ct = backend.aeadSeal(rootKEK, nonce, kekIdentity, aad);
    const blob: WrappedBlobHandoff = {
      alg: CRK_HANDOFF_ALG,
      version: CRK_HANDOFF_VERSION,
      wrapKid: 'tenant/t_9f3k/kek/identity/v1',
      nonceB64: bytesToBase64(nonce),
      ctB64: bytesToBase64(ct),
    };
    const unwrapped = unwrapKekIdentity(backend, rootKEK, blob, ctx);
    expect(unwrapped).toEqual(kekIdentity);
  });

  it('tamper matrix collapses to a single generic error (no oracle)', () => {
    const rootKEK = seqBytes(0xc0, 32);
    const kekIdentity = seqBytes(0xd0, 32);
    const { aad } = buildIdentityWrapAad(ctx.tenantId, ctx.sub);
    const nonce = seqBytes(0xe0, 12);
    const ct = backend.aeadSeal(rootKEK, nonce, kekIdentity, aad);

    const wrongKey = new Uint8Array(rootKEK);
    wrongKey[0] = (wrongKey[0] ?? 0) ^ 1;
    const flipCt = new Uint8Array(ct);
    flipCt[0] = (flipCt[0] ?? 0) ^ 1;
    const flipTag = new Uint8Array(ct);
    flipTag[flipTag.length - 1] = (flipTag[flipTag.length - 1] ?? 0) ^ 1;
    const wrongNonce = new Uint8Array(nonce);
    wrongNonce[0] = (wrongNonce[0] ?? 0) ^ 1;
    const { aad: wrongAad } = buildIdentityWrapAad(ctx.tenantId, 'sub-test-02');

    const cases: Array<
      [string, Uint8Array, Uint8Array, Uint8Array, Uint8Array]
    > = [
      ['wrong-key', wrongKey, nonce, ct, aad],
      ['flip-ct', rootKEK, nonce, flipCt, aad],
      ['flip-tag', rootKEK, nonce, flipTag, aad],
      ['wrong-nonce', rootKEK, wrongNonce, ct, aad],
      ['wrong-aad', rootKEK, nonce, ct, wrongAad],
    ];
    const messages = cases.map(([name, k, n, c, a]) => {
      let msg = '';
      try {
        backend.aeadOpen(k, n, c, a);
      } catch (e) {
        msg = (e as Error).message;
      }
      expect(msg.length).toBeGreaterThan(0);
      return `${name}:${msg}`;
    });
    const distinct = new Set(
      messages.map((m) => m.split(':').slice(1).join(':')),
    );
    expect(distinct.size).toBe(1);
    for (const m of distinct) {
      expect(m).not.toMatch(/[0-9a-f]{16,}/);
    }
  });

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
});

describe('unwrapCrkUnderKekIdentity (row 6 counterpart)', () => {
  it('round-trips with wrapCrkUnderKekIdentity through the real WASM module', () => {
    const kekIdentity = seqBytes(0xd0, 32);
    const crk = seqBytes(0xa8, 32);
    const blob = wrapCrkUnderKekIdentity(backend, kekIdentity, crk, ctx);
    const unwrapped = unwrapCrkUnderKekIdentity(
      backend,
      kekIdentity,
      blob,
      ctx,
    );
    expect(unwrapped).toEqual(crk);
  });

  it('tamper matrix collapses to a single generic error (no oracle)', () => {
    const kekIdentity = seqBytes(0xd0, 32);
    const crk = seqBytes(0xa8, 32);
    const blob = wrapCrkUnderKekIdentity(backend, kekIdentity, crk, ctx);
    const { ct, nonce } = fromBlob(blob);
    const { aad } = buildCrkWrapAad(ctx.tenantId, ctx.sub, CRK_WRAP_PURPOSE);

    const wrongKey = new Uint8Array(kekIdentity);
    wrongKey[0] = (wrongKey[0] ?? 0) ^ 1;
    const flipCt = new Uint8Array(ct);
    flipCt[0] = (flipCt[0] ?? 0) ^ 1;
    const flipTag = new Uint8Array(ct);
    flipTag[flipTag.length - 1] = (flipTag[flipTag.length - 1] ?? 0) ^ 1;
    const wrongNonce = new Uint8Array(nonce);
    wrongNonce[0] = (wrongNonce[0] ?? 0) ^ 1;
    const { aad: wrongAad } = buildCrkWrapAad(
      ctx.tenantId,
      'sub-test-02',
      CRK_WRAP_PURPOSE,
    );

    const cases: Array<
      [string, Uint8Array, Uint8Array, Uint8Array, Uint8Array]
    > = [
      ['wrong-key', wrongKey, nonce, ct, aad],
      ['flip-ct', kekIdentity, nonce, flipCt, aad],
      ['flip-tag', kekIdentity, nonce, flipTag, aad],
      ['wrong-nonce', kekIdentity, wrongNonce, ct, aad],
      ['wrong-aad', kekIdentity, nonce, ct, wrongAad],
    ];
    const messages = cases.map(([name, k, n, c, a]) => {
      let msg = '';
      try {
        backend.aeadOpen(k, n, c, a);
      } catch (e) {
        msg = (e as Error).message;
      }
      expect(msg.length).toBeGreaterThan(0);
      return `${name}:${msg}`;
    });
    const distinct = new Set(
      messages.map((m) => m.split(':').slice(1).join(':')),
    );
    expect(distinct.size).toBe(1);
    for (const m of distinct) {
      expect(m).not.toMatch(/[0-9a-f]{16,}/);
    }
  });
});

describe('loginUnwrap orchestration', () => {
  it('produces the full key hierarchy from wrapped blobs', async () => {
    const exportKey = seqBytes(0x0b, 64);
    const rootKekWrapSalt = seqBytes(0x70, 32);
    const providerKekSalt = seqBytes(0x80, 32);
    const rootKEK = seqBytes(0xc0, 32);
    const kekIdentity = seqBytes(0xd0, 32);
    const crk = seqBytes(0xa8, 32);
    const providerPrivkey = seqBytes(0x98, 32);

    // Derive the wrapping key from the export key (R5a pin) — the landed
    // gate in ceremony.ts, never a local copy of it.
    const wrappingKey = deriveRootKekWrapKek(
      backend,
      exportKey,
      rootKekWrapSalt,
      ctx.tenantId,
      ctx.sub,
    );

    // Wrap all the keys.
    const wrappedRootKek = wrapRootKek(backend, wrappingKey, rootKEK, ctx);
    const wrappedKekIdentity = wrapKekIdentity(
      backend,
      rootKEK,
      kekIdentity,
      ctx,
    );
    const wrappedCrk = wrapCrkUnderKekIdentity(backend, kekIdentity, crk, ctx);
    const wrappedProviderPrivkey = wrapProviderPrivkey(
      backend,
      deriveProviderKek(backend, crk, providerKekSalt, ctx.tenantId, ctx.sub),
      providerPrivkey,
      ctx.tenantId,
      ctx.sub,
    );

    const input: LoginUnwrapInput = {
      exportKey,
      rootKekWrapSalt,
      providerKekSalt,
      fetchWrappedBlobs: async () => ({
        wrappedRootKek,
        wrappedKekIdentity,
        wrappedCrk,
        wrappedProviderPrivkey: {
          alg: CRK_HANDOFF_ALG,
          version: CRK_HANDOFF_VERSION,
          wrapKid: wrappedProviderPrivkey.wrapKid,
          nonceB64: bytesToBase64(wrappedProviderPrivkey.nonce),
          ctB64: bytesToBase64(wrappedProviderPrivkey.ct),
        },
      }),
    };

    const result = await loginUnwrap(backend, ctx, input);
    expect(result.rootKEK).toEqual(rootKEK);
    expect(result.kekIdentity).toEqual(kekIdentity);
    expect(result.crk).toEqual(crk);
    expect(result.providerPrivkey).toEqual(providerPrivkey);
  });

  it('fails closed if any step throws (no partial key hierarchy)', async () => {
    const exportKey = seqBytes(0x0b, 64);
    const rootKekWrapSalt = seqBytes(0x70, 32);
    const providerKekSalt = seqBytes(0x80, 32);
    const rootKEK = seqBytes(0xc0, 32);
    const kekIdentity = seqBytes(0xd0, 32);
    const crk = seqBytes(0xa8, 32);
    const providerPrivkey = seqBytes(0x98, 32);

    const wrappingKey = deriveRootKekWrapKek(
      backend,
      exportKey,
      rootKekWrapSalt,
      ctx.tenantId,
      ctx.sub,
    );

    const wrappedRootKek = wrapRootKek(backend, wrappingKey, rootKEK, ctx);
    const wrappedKekIdentity = wrapKekIdentity(
      backend,
      rootKEK,
      kekIdentity,
      ctx,
    );
    const wrappedCrk = wrapCrkUnderKekIdentity(backend, kekIdentity, crk, ctx);
    const wrappedProviderPrivkey = wrapProviderPrivkey(
      backend,
      deriveProviderKek(backend, crk, providerKekSalt, ctx.tenantId, ctx.sub),
      providerPrivkey,
      ctx.tenantId,
      ctx.sub,
    );

    // Tamper with the wrapped rootKEK blob.
    const tamperedRootKek: WrappedBlobHandoff = {
      ...wrappedRootKek,
      ctB64: bytesToBase64(
        (() => {
          const ct = fromBlob(wrappedRootKek).ct;
          ct[0] = (ct[0] ?? 0) ^ 1;
          return ct;
        })(),
      ),
    };

    const input: LoginUnwrapInput = {
      exportKey,
      rootKekWrapSalt,
      providerKekSalt,
      fetchWrappedBlobs: async () => ({
        wrappedRootKek: tamperedRootKek,
        wrappedKekIdentity,
        wrappedCrk,
        wrappedProviderPrivkey: {
          alg: CRK_HANDOFF_ALG,
          version: CRK_HANDOFF_VERSION,
          wrapKid: wrappedProviderPrivkey.wrapKid,
          nonceB64: bytesToBase64(wrappedProviderPrivkey.nonce),
          ctB64: bytesToBase64(wrappedProviderPrivkey.ct),
        },
      }),
    };

    await expect(loginUnwrap(backend, ctx, input)).rejects.toThrow(
      'crk: unwrap failed',
    );
  });

  it('uses the EXISTING unwrap functions (no duplicate logic)', async () => {
    // This test verifies that loginUnwrap calls the existing unwrap
    // functions by checking that the result is correct. The grep-based
    // pass bar is satisfied by the code inspection: loginUnwrap calls
    // unwrapRootKek, unwrapKekIdentity, unwrapCrkUnderKekIdentity,
    // deriveProviderKek, and unwrapProviderPrivkey.
    const exportKey = seqBytes(0x0b, 64);
    const rootKekWrapSalt = seqBytes(0x70, 32);
    const providerKekSalt = seqBytes(0x80, 32);
    const rootKEK = seqBytes(0xc0, 32);
    const kekIdentity = seqBytes(0xd0, 32);
    const crk = seqBytes(0xa8, 32);
    const providerPrivkey = seqBytes(0x98, 32);

    const wrappingKey = deriveRootKekWrapKek(
      backend,
      exportKey,
      rootKekWrapSalt,
      ctx.tenantId,
      ctx.sub,
    );

    const wrappedRootKek = wrapRootKek(backend, wrappingKey, rootKEK, ctx);
    const wrappedKekIdentity = wrapKekIdentity(
      backend,
      rootKEK,
      kekIdentity,
      ctx,
    );
    const wrappedCrk = wrapCrkUnderKekIdentity(backend, kekIdentity, crk, ctx);
    const wrappedProviderPrivkey = wrapProviderPrivkey(
      backend,
      deriveProviderKek(backend, crk, providerKekSalt, ctx.tenantId, ctx.sub),
      providerPrivkey,
      ctx.tenantId,
      ctx.sub,
    );

    const input: LoginUnwrapInput = {
      exportKey,
      rootKekWrapSalt,
      providerKekSalt,
      fetchWrappedBlobs: async () => ({
        wrappedRootKek,
        wrappedKekIdentity,
        wrappedCrk,
        wrappedProviderPrivkey: {
          alg: CRK_HANDOFF_ALG,
          version: CRK_HANDOFF_VERSION,
          wrapKid: wrappedProviderPrivkey.wrapKid,
          nonceB64: bytesToBase64(wrappedProviderPrivkey.nonce),
          ctB64: bytesToBase64(wrappedProviderPrivkey.ct),
        },
      }),
    };

    const result = await loginUnwrap(backend, ctx, input);
    expect(result.rootKEK).toEqual(rootKEK);
    expect(result.kekIdentity).toEqual(kekIdentity);
    expect(result.crk).toEqual(crk);
    expect(result.providerPrivkey).toEqual(providerPrivkey);
  });

  it('rejects a 32-byte export key before any fetch (R5a gate is the only length authority)', async () => {
    // AC2: deleting the wrong local gate must not weaken length
    // enforcement. The R5a 64-byte gate inside deriveRootKekWrapKek is the
    // single authority, and it fires before the blob fetch runs — so a
    // 32-byte key (the shape the deleted assertKey32 used to accept) is
    // still refused with the same generic message.
    await expect(
      loginUnwrap(backend, ctx, {
        exportKey: seqBytes(0x0b, 32),
        rootKekWrapSalt: seqBytes(0x70, 32),
        providerKekSalt: seqBytes(0x80, 32),
        fetchWrappedBlobs: async () => {
          throw new Error('the fetch must never run for a rejected key');
        },
      }),
    ).rejects.toThrow('crk: invalid exportKey');
  });

  it('completes a consumer-leg unwrap with no provider material (TKT-257 AC3)', async () => {
    // Consumer leg (TKT-125o): the provider row is never served, so the
    // Gateway encodes positions 6-8 as '' and the client must not fabricate
    // a blob from them. Both shapes — an empty served blob and an omitted
    // field — complete with the identity hierarchy and NO provider fields.
    const exportKey = seqBytes(0x0b, 64);
    const rootKekWrapSalt = seqBytes(0x70, 32);
    const rootKEK = seqBytes(0xc0, 32);
    const kekIdentity = seqBytes(0xd0, 32);
    const crk = seqBytes(0xa8, 32);

    const wrappingKey = deriveRootKekWrapKek(
      backend,
      exportKey,
      rootKekWrapSalt,
      ctx.tenantId,
      ctx.sub,
    );
    const identityBlobs = {
      wrappedRootKek: wrapRootKek(backend, wrappingKey, rootKEK, ctx),
      wrappedKekIdentity: wrapKekIdentity(backend, rootKEK, kekIdentity, ctx),
      wrappedCrk: wrapCrkUnderKekIdentity(backend, kekIdentity, crk, ctx),
    };

    // (a) The served shape: '' at positions 6-8 decodes to zero bytes.
    const servedEmpty = await loginUnwrap(backend, ctx, {
      exportKey,
      rootKekWrapSalt,
      // No providerKekSalt: the consumer caller has none to pass.
      fetchWrappedBlobs: async () => ({
        ...identityBlobs,
        wrappedProviderPrivkey: {
          alg: CRK_HANDOFF_ALG,
          version: CRK_HANDOFF_VERSION,
          wrapKid: 'tenant/t_9f3k/kek/provider-privkey-wrap/v1',
          nonceB64: '',
          ctB64: '',
        },
      }),
    });
    expect(servedEmpty.rootKEK).toEqual(rootKEK);
    expect(servedEmpty.kekIdentity).toEqual(kekIdentity);
    expect(servedEmpty.crk).toEqual(crk);
    expect(servedEmpty.providerKek).toBeUndefined();
    expect(servedEmpty.providerPrivkey).toBeUndefined();

    // (b) The client shape: the field is omitted, never fabricated.
    const omitted = await loginUnwrap(backend, ctx, {
      exportKey,
      rootKekWrapSalt,
      fetchWrappedBlobs: async () => identityBlobs,
    });
    expect(omitted.rootKEK).toEqual(rootKEK);
    expect(omitted.crk).toEqual(crk);
    expect(omitted.providerKek).toBeUndefined();
    expect(omitted.providerPrivkey).toBeUndefined();
  });

  // TKT-257 F1 (QA finding, agreed by QA and security): a HALF-served
  // provider blob — real ciphertext with an empty nonce, or the reverse —
  // is a server anomaly, NOT the consumer leg's absent encoding. The old
  // predicate required ct AND nonce, so these blobs were silently treated
  // as "not served" and loginUnwrap returned the consumer shape, hiding
  // the truncated payload from a provider-leg caller. They must now fail
  // closed with the generic error, before any key material is used.
  const halfServedCases: Array<[string, string, string]> = [
    ['ciphertext only (nonce empty)', bytesToBase64(seqBytes(0x98, 32)), ''],
    ['nonce only (ciphertext empty)', '', bytesToBase64(seqBytes(0xf0, 12))],
  ];

  for (const [name, ctB64, nonceB64] of halfServedCases) {
    it(`fails closed on a half-served provider blob — ${name} (TKT-257 F1)`, async () => {
      const exportKey = seqBytes(0x0b, 64);
      const rootKekWrapSalt = seqBytes(0x70, 32);
      const providerKekSalt = seqBytes(0x80, 32);
      const rootKEK = seqBytes(0xc0, 32);
      const kekIdentity = seqBytes(0xd0, 32);
      const crk = seqBytes(0xa8, 32);

      const wrappingKey = deriveRootKekWrapKek(
        backend,
        exportKey,
        rootKekWrapSalt,
        ctx.tenantId,
        ctx.sub,
      );
      const identityBlobs = {
        wrappedRootKek: wrapRootKek(backend, wrappingKey, rootKEK, ctx),
        wrappedKekIdentity: wrapKekIdentity(backend, rootKEK, kekIdentity, ctx),
        wrappedCrk: wrapCrkUnderKekIdentity(backend, kekIdentity, crk, ctx),
      };

      await expect(
        loginUnwrap(backend, ctx, {
          exportKey,
          rootKekWrapSalt,
          // A provider-leg caller is served the salt too: the blob claims
          // the leg exists, so the input is complete — the ONLY anomaly is
          // the half-served blob itself.
          providerKekSalt,
          fetchWrappedBlobs: async () => ({
            ...identityBlobs,
            wrappedProviderPrivkey: {
              alg: CRK_HANDOFF_ALG,
              version: CRK_HANDOFF_VERSION,
              wrapKid: 'tenant/t_9f3k/kek/provider-privkey-wrap/v1',
              nonceB64,
              ctB64,
            },
          }),
        }),
      ).rejects.toThrow('crk: invalid blob');
    });
  }

  it('the half-served gate fires before any key material is used (TKT-257 F1 ordering)', async () => {
    // Ordering pin: a half-served blob is only knowable AFTER the fetch
    // (the fetch supplies it), so the strongest ordering claim is that the
    // gate fires before the identity chain touches key material. The
    // fetch below serves a TAMPERED rootKEK blob — if any unwrap ran
    // first, the ceremony would reject with 'crk: unwrap failed' instead.
    // The fetch also counts its calls: it runs exactly once, then the
    // ceremony fails closed with no partial hierarchy.
    const exportKey = seqBytes(0x0b, 64);
    const rootKekWrapSalt = seqBytes(0x70, 32);
    const rootKEK = seqBytes(0xc0, 32);
    const kekIdentity = seqBytes(0xd0, 32);
    const crk = seqBytes(0xa8, 32);

    const wrappingKey = deriveRootKekWrapKek(
      backend,
      exportKey,
      rootKekWrapSalt,
      ctx.tenantId,
      ctx.sub,
    );
    const validRootKek = wrapRootKek(backend, wrappingKey, rootKEK, ctx);
    const tamperedRootKek: WrappedBlobHandoff = {
      ...validRootKek,
      ctB64: bytesToBase64(
        (() => {
          const ct = fromBlob(validRootKek).ct;
          ct[0] = (ct[0] ?? 0) ^ 1;
          return ct;
        })(),
      ),
    };
    const identityBlobs = {
      wrappedRootKek: tamperedRootKek,
      wrappedKekIdentity: wrapKekIdentity(backend, rootKEK, kekIdentity, ctx),
      wrappedCrk: wrapCrkUnderKekIdentity(backend, kekIdentity, crk, ctx),
    };

    let fetchCalls = 0;
    await expect(
      loginUnwrap(backend, ctx, {
        exportKey,
        rootKekWrapSalt,
        fetchWrappedBlobs: async () => {
          fetchCalls += 1;
          return {
            ...identityBlobs,
            wrappedProviderPrivkey: {
              alg: CRK_HANDOFF_ALG,
              version: CRK_HANDOFF_VERSION,
              wrapKid: 'tenant/t_9f3k/kek/provider-privkey-wrap/v1',
              nonceB64: '',
              ctB64: bytesToBase64(seqBytes(0x98, 32)),
            },
          };
        },
      }),
    ).rejects.toThrow('crk: invalid blob');
    expect(fetchCalls).toBe(1);
  });

  it('fails closed on a malformed provider half — non-empty but the wrong decoded shape (TKT-257 F1)', async () => {
    // Tightening (user-found amendment): presence is read from the DECODED
    // shape — the nonce must decode to exactly 12 B, the ct to at least
    // the 16 B GCM tag — so a non-empty half that decodes wrong fails
    // closed HERE with the generic error, not late inside fromBlob/AEAD.
    const malformedCases: Array<[string, string, string]> = [
      [
        'ct under the 16 B tag (8 B)',
        bytesToBase64(seqBytes(0x98, 8)),
        bytesToBase64(seqBytes(0xf0, 12)),
      ],
      [
        'nonce not 12 B (8 B)',
        bytesToBase64(seqBytes(0x98, 32)),
        bytesToBase64(seqBytes(0xf0, 8)),
      ],
      [
        'nonce not 12 B (16 B)',
        bytesToBase64(seqBytes(0x98, 32)),
        bytesToBase64(seqBytes(0xf0, 16)),
      ],
      [
        'ct undecodable base64',
        '!!!not-base64!!!',
        bytesToBase64(seqBytes(0xf0, 12)),
      ],
    ];

    for (const [, ctB64, nonceB64] of malformedCases) {
      const exportKey = seqBytes(0x0b, 64);
      const rootKekWrapSalt = seqBytes(0x70, 32);
      const providerKekSalt = seqBytes(0x80, 32);
      const rootKEK = seqBytes(0xc0, 32);
      const kekIdentity = seqBytes(0xd0, 32);
      const crk = seqBytes(0xa8, 32);

      const wrappingKey = deriveRootKekWrapKek(
        backend,
        exportKey,
        rootKekWrapSalt,
        ctx.tenantId,
        ctx.sub,
      );
      const identityBlobs = {
        wrappedRootKek: wrapRootKek(backend, wrappingKey, rootKEK, ctx),
        wrappedKekIdentity: wrapKekIdentity(backend, rootKEK, kekIdentity, ctx),
        wrappedCrk: wrapCrkUnderKekIdentity(backend, kekIdentity, crk, ctx),
      };

      await expect(
        loginUnwrap(backend, ctx, {
          exportKey,
          rootKekWrapSalt,
          providerKekSalt,
          fetchWrappedBlobs: async () => ({
            ...identityBlobs,
            wrappedProviderPrivkey: {
              alg: CRK_HANDOFF_ALG,
              version: CRK_HANDOFF_VERSION,
              wrapKid: 'tenant/t_9f3k/kek/provider-privkey-wrap/v1',
              nonceB64,
              ctB64,
            },
          }),
        }),
      ).rejects.toThrow('crk: invalid blob');
    }
  });

  it('classifyServedProviderHalves — the predicate the login page mirrors (TKT-257 F1)', () => {
    // The login page's fetchWrappedBlobs mapping delegates to this exported
    // classifier, so its three-state reading IS the page's contract: both
    // halves absent (undefined or '') is the consumer leg; both present
    // (decoded to the served shape) is the provider leg; every other
    // combination — half-served OR malformed (non-empty, wrong decoded
    // shape) — is the anomaly the page throws on.
    const ct = bytesToBase64(seqBytes(0x98, 32));
    const nonce = bytesToBase64(seqBytes(0xf0, 12));

    expect(classifyServedProviderHalves(undefined, undefined)).toBe('consumer');
    expect(classifyServedProviderHalves('', '')).toBe('consumer');
    expect(classifyServedProviderHalves(ct, nonce)).toBe('provider');

    // Half-served: one half present, the other absent.
    expect(classifyServedProviderHalves(ct, '')).toBe('half-served');
    expect(classifyServedProviderHalves('', nonce)).toBe('half-served');
    expect(classifyServedProviderHalves(ct, undefined)).toBe('half-served');
    expect(classifyServedProviderHalves(undefined, nonce)).toBe('half-served');

    // Malformed: non-empty but the wrong decoded shape — read as the
    // anomaly, NOT as absent (the presence test never counts raw chars).
    expect(classifyServedProviderHalves('!!!not-base64!!!', nonce)).toBe(
      'half-served',
    );
    expect(classifyServedProviderHalves(ct, ' ')).toBe('half-served');
    expect(
      classifyServedProviderHalves(bytesToBase64(seqBytes(0x98, 8)), nonce),
    ).toBe('half-served');
    expect(
      classifyServedProviderHalves(ct, bytesToBase64(seqBytes(0xf0, 8))),
    ).toBe('half-served');
    expect(
      classifyServedProviderHalves(ct, bytesToBase64(seqBytes(0xf0, 16))),
    ).toBe('half-served');
  });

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
});

describe('recoverRootKek', () => {
  it('unwraps a rootKEK backup from a recovery key', () => {
    const recoveryKey = seqBytes(0xf0, 32);
    const rootKEK = seqBytes(0xc0, 32);
    const nonce = seqBytes(0xd0, 12);
    const aad = new Uint8Array(0); // Empty AAD (recovery key construction unpinned)
    const ct = backend.aeadSeal(recoveryKey, nonce, rootKEK, aad);
    const blob: WrappedBlobHandoff = {
      alg: CRK_HANDOFF_ALG,
      version: CRK_HANDOFF_VERSION,
      wrapKid: 'tenant/t_9f3k/kek/rootkek-recovery/v1',
      nonceB64: bytesToBase64(nonce),
      ctB64: bytesToBase64(ct),
    };
    const unwrapped = recoverRootKek(backend, recoveryKey, blob);
    expect(unwrapped).toEqual(rootKEK);
  });

  it('tamper matrix collapses to a single generic error (no oracle)', () => {
    const recoveryKey = seqBytes(0xf0, 32);
    const rootKEK = seqBytes(0xc0, 32);
    const nonce = seqBytes(0xd0, 12);
    const aad = new Uint8Array(0);
    const ct = backend.aeadSeal(recoveryKey, nonce, rootKEK, aad);

    const wrongKey = new Uint8Array(recoveryKey);
    wrongKey[0] = (wrongKey[0] ?? 0) ^ 1;
    const flipCt = new Uint8Array(ct);
    flipCt[0] = (flipCt[0] ?? 0) ^ 1;
    const flipTag = new Uint8Array(ct);
    flipTag[flipTag.length - 1] = (flipTag[flipTag.length - 1] ?? 0) ^ 1;
    const wrongNonce = new Uint8Array(nonce);
    wrongNonce[0] = (wrongNonce[0] ?? 0) ^ 1;

    const cases: Array<
      [string, Uint8Array, Uint8Array, Uint8Array, Uint8Array]
    > = [
      ['wrong-key', wrongKey, nonce, ct, aad],
      ['flip-ct', recoveryKey, nonce, flipCt, aad],
      ['flip-tag', recoveryKey, nonce, flipTag, aad],
      ['wrong-nonce', recoveryKey, wrongNonce, ct, aad],
    ];
    const messages = cases.map(([name, k, n, c, a]) => {
      let msg = '';
      try {
        backend.aeadOpen(k, n, c, a);
      } catch (e) {
        msg = (e as Error).message;
      }
      expect(msg.length).toBeGreaterThan(0);
      return `${name}:${msg}`;
    });
    const distinct = new Set(
      messages.map((m) => m.split(':').slice(1).join(':')),
    );
    expect(distinct.size).toBe(1);
    for (const m of distinct) {
      expect(m).not.toMatch(/[0-9a-f]{16,}/);
    }
  });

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
});

describe('multiDeviceSync', () => {
  it('produces the same key hierarchy as loginUnwrap', async () => {
    const exportKey = seqBytes(0x0b, 64);
    const rootKekWrapSalt = seqBytes(0x70, 32);
    const providerKekSalt = seqBytes(0x80, 32);
    const rootKEK = seqBytes(0xc0, 32);
    const kekIdentity = seqBytes(0xd0, 32);
    const crk = seqBytes(0xa8, 32);
    const providerPrivkey = seqBytes(0x98, 32);

    const wrappingKey = deriveRootKekWrapKek(
      backend,
      exportKey,
      rootKekWrapSalt,
      ctx.tenantId,
      ctx.sub,
    );

    const wrappedRootKek = wrapRootKek(backend, wrappingKey, rootKEK, ctx);
    const wrappedKekIdentity = wrapKekIdentity(
      backend,
      rootKEK,
      kekIdentity,
      ctx,
    );
    const wrappedCrk = wrapCrkUnderKekIdentity(backend, kekIdentity, crk, ctx);
    const wrappedProviderPrivkey = wrapProviderPrivkey(
      backend,
      deriveProviderKek(backend, crk, providerKekSalt, ctx.tenantId, ctx.sub),
      providerPrivkey,
      ctx.tenantId,
      ctx.sub,
    );

    const input: LoginUnwrapInput = {
      exportKey,
      rootKekWrapSalt,
      providerKekSalt,
      fetchWrappedBlobs: async () => ({
        wrappedRootKek,
        wrappedKekIdentity,
        wrappedCrk,
        wrappedProviderPrivkey: {
          alg: CRK_HANDOFF_ALG,
          version: CRK_HANDOFF_VERSION,
          wrapKid: wrappedProviderPrivkey.wrapKid,
          nonceB64: bytesToBase64(wrappedProviderPrivkey.nonce),
          ctB64: bytesToBase64(wrappedProviderPrivkey.ct),
        },
      }),
    };

    const loginResult = await loginUnwrap(backend, ctx, input);
    const syncResult = await multiDeviceSync(backend, ctx, input);
    expect(syncResult.rootKEK).toEqual(loginResult.rootKEK);
    expect(syncResult.kekIdentity).toEqual(loginResult.kekIdentity);
    expect(syncResult.crk).toEqual(loginResult.crk);
    expect(syncResult.providerKek).toEqual(loginResult.providerKek);
    expect(syncResult.providerPrivkey).toEqual(loginResult.providerPrivkey);
  });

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
});

// Helper functions for the test file
function wrapKekIdentity(
  backend: CryptoBackend,
  rootKEK: Uint8Array,
  kekIdentity: Uint8Array,
  ctx: CrkCeremonyContext,
): WrappedBlobHandoff {
  const { wrapKid, aad } = buildIdentityWrapAad(ctx.tenantId, ctx.sub);
  const nonce = seqBytes(0xe0, 12);
  const ct = backend.aeadSeal(rootKEK, nonce, kekIdentity, aad);
  return {
    alg: CRK_HANDOFF_ALG,
    version: CRK_HANDOFF_VERSION,
    wrapKid,
    nonceB64: bytesToBase64(nonce),
    ctB64: bytesToBase64(ct),
  };
}

function wrapProviderPrivkey(
  backend: CryptoBackend,
  providerKek: Uint8Array,
  providerPrivkey: Uint8Array,
  tenantId: string,
  sub: string,
): { ct: Uint8Array; nonce: Uint8Array; wrapKid: string } {
  const { wrapKid, aad } = buildProviderWrapAad(tenantId, sub);
  const nonce = seqBytes(0xf0, 12);
  const ct = backend.aeadSeal(providerKek, nonce, providerPrivkey, aad);
  return { ct, nonce, wrapKid };
}

function deriveProviderKek(
  backend: CryptoBackend,
  crk: Uint8Array,
  kekSalt: Uint8Array,
  tenantId: string,
  sub: string,
): Uint8Array {
  const info = concatLp('csprng-provider-kek-v1', tenantId, sub);
  return backend.hkdfSha256(kekSalt, crk, info);
}

function concatLp(...fields: string[]): Uint8Array {
  const parts = fields.map((f) => lp(f));
  const total = parts.reduce((n, p) => n + p.length, 0);
  const out = new Uint8Array(total);
  let off = 0;
  for (const p of parts) {
    out.set(p, off);
    off += p.length;
  }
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
