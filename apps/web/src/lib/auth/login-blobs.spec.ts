/**
 * TKT-125r — the login page's fetch→ceremony boundary (Plan steps 5-7).
 *
 * SCOPE: the web client half of the KEK_identity leg. The gateway hop
 * (HTTP route → gRPC → Core → column) is proven by the backend lane's
 * AC3/AC6b specs; this suite drives the REAL `loginUnwrap` over the REAL
 * WASM backend with blobs produced by the REAL ceremony builders, mapped
 * through the REAL page mapping (`lib/auth/login-blobs.ts`).
 *
 * Cases (ticket Plan step 7):
 *   AC5a — mapping: a fixture response with a real kekIdentity blob
 *          produces a blob whose ct/nonce equal the wire values and whose
 *          kid equals `buildWrapKid(tenantId, 'identity')`.
 *   AC5b — kid discipline: a wrong-kid identity blob fails LOUD with
 *          `crk: invalid blob` (equality enforced inside
 *          `unwrapKekIdentity` per the 2026-10-12 mechanism ruling).
 *   AC5c — absent leg: an absent (empty) kekIdentity maps to the
 *          Gateway's empty encoding — never a fabricated blob — and
 *          `loginUnwrap` dies AT the identity leg (the page's deferred
 *          path).
 *   AC6a — ceremony advances: through the mapped fixture, `loginUnwrap`
 *          completes PAST `unwrapKekIdentity`; the residual failure (a
 *          legacy sealed row, the placeholder-zeros/zeros-generation
 *          residual the ticket names) is at `unwrapCrkUnderKekIdentity`,
 *          NOT the identity leg.
 *
 * Every key/nonce/salt constant below is DISTINCT from the constants in
 * `login-unwrap-wiring.spec.ts` / `unwrap.spec.ts` / `post-join-ceremony.spec.ts`
 * — a shared value would let a wiring swap pass vacuously.
 */

import { TextDecoder as NodeTextDecoder } from 'util';

import {
  __resetCryptoBackendForTests,
  __setCryptoWasmImporterForTests,
  loadCryptoBackend,
  type CryptoBackend,
} from '../crk/wasm-crypto';
import {
  buildCrkWrapAad,
  buildIdentityWrapAad,
  buildIdentityWrapKid,
  buildProviderWrapAad,
  buildRootKekWrapAad,
  buildWrapKid,
  CRK_WRAP_PURPOSE,
  deriveRootKekWrapKek,
  loginUnwrap,
  wrapCrkUnderKekIdentity,
  wrapRootKek,
  type CrkCeremonyContext,
  type LoginUnwrapResult,
} from '../crk/ceremony';
import {
  CRK_HANDOFF_ALG,
  CRK_HANDOFF_VERSION,
  type WrappedBlobHandoff,
} from '../crk/handoff';
import { mapWrappedKeysToLoginUnwrapBlobs } from './login-blobs';
import type { WrappedKeysResponse } from './api';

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

// ---------------------------------------------------------------------------
// Fixtures — distinct constants throughout
// ---------------------------------------------------------------------------

/** The login ceremony ctx: the tenant + subject the page passes to loginUnwrap. */
const CTX: CrkCeremonyContext = {
  tenantId: 't_125r_map',
  sub: 'sub-125r-map-01',
};

/** A 64 B OPAQUE export key (the R5a HKDF IKM's exact length authority). */
const EXPORT_KEY = seqBytes(0x31, 64);
/** 32 B CSPRNG per-tenant salt (stored in `rootkek_wrap_salt`). */
const ROOT_KEK_WRAP_SALT = seqBytes(0x42, 32);
const ROOT_KEK = seqBytes(0x53, 32);
const KEK_IDENTITY = seqBytes(0x64, 32);
const CRK = seqBytes(0x75, 32);
/**
 * A KEK_identity the login unwrap does NOT derive — stands in for the
 * placeholder-zeros / legacy-generation residual: the birth path today
 * seals the hierarchy under a zeros rootKEK (`PLACEHOLDER_ROOT_KEK`), so a
 * row sealed by an older generation has a CRK leg that does not match the
 * KEK_identity the login derives. That residual is TKT-070's scope.
 */
const FOREIGN_KEK_IDENTITY = seqBytes(0xa1, 32);

/**
 * Seal the KEK_identity wrap exactly as `runCrkCeremony` does (row 5):
 * `AES-256-GCM(rootKEK, KEK_identity, nonce, buildIdentityWrapAad AAD)`.
 */
function sealIdentityWrap(
  rootKEK: Uint8Array,
  kekIdentity: Uint8Array,
  ctx: CrkCeremonyContext,
): WrappedBlobHandoff {
  const { wrapKid, aad } = buildIdentityWrapAad(ctx.tenantId, ctx.sub);
  const nonce = seqBytes(0x91, 12);
  const ct = backend.aeadSeal(rootKEK, nonce, kekIdentity, aad);
  return {
    alg: CRK_HANDOFF_ALG,
    version: CRK_HANDOFF_VERSION,
    wrapKid,
    nonceB64: bytesToBase64(nonce),
    ctB64: bytesToBase64(ct),
  };
}

/**
 * Build a served `WrappedKeysResponse` carrying a sealed hierarchy:
 * rootKEK wrapped under the export-key-derived wrapping key, the identity
 * wrap (row 5) under rootKEK, and the CRK under whichever KEK_identity the
 * caller chooses — the real one for a consistent row, or a foreign one to
 * model the legacy residual.
 */
function sealResponse(options: {
  /** Serve the identity wrap? `false` = a row sealed before this ticket. */
  identity: boolean;
  /** The KEK_identity the CRK blob is sealed under. */
  crkSealedUnder: Uint8Array;
}): WrappedKeysResponse {
  const wrappingKey = deriveRootKekWrapKek(
    backend,
    EXPORT_KEY,
    ROOT_KEK_WRAP_SALT,
    CTX.tenantId,
    CTX.sub,
  );
  const wrappedRootKek = wrapRootKek(backend, wrappingKey, ROOT_KEK, CTX);
  const identity = options.identity
    ? sealIdentityWrap(ROOT_KEK, KEK_IDENTITY, CTX)
    : null;
  const wrappedCrk = wrapCrkUnderKekIdentity(
    backend,
    options.crkSealedUnder,
    CRK,
    CTX,
  );
  return {
    wrapped_crk: wrappedCrk.ctB64,
    wrapped_crk_nonce: wrappedCrk.nonceB64,
    wrapped_rootkek: wrappedRootKek.ctB64,
    wrapped_rootkek_nonce: wrappedRootKek.nonceB64,
    rootkek_wrap_salt: bytesToBase64(ROOT_KEK_WRAP_SALT),
    // A pre-ticket row is NULL on both new columns; the Gateway encodes
    // that as `''` — the absent encoding, never a fabricated blob.
    wrapped_kek_identity: identity?.ctB64 ?? '',
    wrapped_kek_identity_nonce: identity?.nonceB64 ?? '',
  };
}

/** Drive the REAL loginUnwrap over the REAL page mapping of `response`. */
function runLoginUnwrap(
  response: WrappedKeysResponse,
  ctx: CrkCeremonyContext = CTX,
): Promise<LoginUnwrapResult> {
  return loginUnwrap(backend, ctx, {
    exportKey: EXPORT_KEY,
    rootKekWrapSalt: ROOT_KEK_WRAP_SALT,
    fetchWrappedBlobs: async (c) =>
      mapWrappedKeysToLoginUnwrapBlobs(response, c),
  });
}

// ---------------------------------------------------------------------------
// AC5a — mapping
// ---------------------------------------------------------------------------

describe('page mapping of the served identity wrap (AC5a)', () => {
  it('maps the real kekIdentity blob verbatim: ct/nonce equal the wire values, kid equals buildWrapKid(tenantId, "identity")', () => {
    const response = sealResponse({
      identity: true,
      crkSealedUnder: KEK_IDENTITY,
    });
    const blobs = mapWrappedKeysToLoginUnwrapBlobs(response, CTX);

    // ct/nonce are VERBATIM wire values — the whole point of the ticket.
    expect(blobs.wrappedKekIdentity.ctB64).toBe(response.wrapped_kek_identity);
    expect(blobs.wrappedKekIdentity.nonceB64).toBe(
      response.wrapped_kek_identity_nonce,
    );
    // The kid is ctx-derived through the shared helper — one source of
    // truth, the same builder the unwrap rebuilds its AAD from.
    expect(blobs.wrappedKekIdentity.wrapKid).toBe(
      buildWrapKid(CTX.tenantId, 'identity'),
    );
    expect(blobs.wrappedKekIdentity.wrapKid).toBe(
      buildIdentityWrapKid(CTX.tenantId),
    );
  });

  it('stamps ctx-derived kids on every leg — no fabricated placeholder kid anywhere', () => {
    const response: WrappedKeysResponse = {
      ...sealResponse({ identity: true, crkSealedUnder: KEK_IDENTITY }),
      // A served provider row (positions 6-8) for the provider-leg case:
      // ct ≥ the 16 B GCM tag, nonce exactly the 12 B GCM nonce.
      wrapped_privkey: 'cHJvdmlkZXItY3QtbWFwcA==',
      wrapped_privkey_nonce: 'cHJvdmlkZXItbm9u',
    };
    const blobs = mapWrappedKeysToLoginUnwrapBlobs(response, CTX);

    expect(blobs.wrappedRootKek.wrapKid).toBe(
      buildRootKekWrapAad(CTX.tenantId, CTX.sub).wrapKid,
    );
    expect(blobs.wrappedCrk.wrapKid).toBe(
      buildCrkWrapAad(CTX.tenantId, CTX.sub, CRK_WRAP_PURPOSE).wrapKid,
    );
    expect(blobs.wrappedProviderPrivkey?.wrapKid).toBe(
      buildProviderWrapAad(CTX.tenantId, CTX.sub).wrapKid,
    );
    for (const blob of [
      blobs.wrappedRootKek,
      blobs.wrappedKekIdentity,
      blobs.wrappedCrk,
      blobs.wrappedProviderPrivkey,
    ]) {
      if (blob) expect(blob.wrapKid).not.toBe('placeholder');
    }
  });

  it('consumer leg (positions 6-8 absent) → no wrappedProviderPrivkey, never a fabricated empty blob', () => {
    const response: WrappedKeysResponse = {
      ...sealResponse({ identity: true, crkSealedUnder: KEK_IDENTITY }),
      wrapped_privkey: '',
      wrapped_privkey_nonce: '',
    };
    const blobs = mapWrappedKeysToLoginUnwrapBlobs(response, CTX);
    expect(blobs.wrappedProviderPrivkey).toBeUndefined();
  });

  it('half-served provider row (real ct with an empty nonce) → crk: invalid blob (fails closed)', () => {
    const response: WrappedKeysResponse = {
      ...sealResponse({ identity: true, crkSealedUnder: KEK_IDENTITY }),
      wrapped_privkey: 'cHJvdmlkZXItY3QtbWFwcA==',
      wrapped_privkey_nonce: '',
    };
    expect(() => mapWrappedKeysToLoginUnwrapBlobs(response, CTX)).toThrow(
      'crk: invalid blob',
    );
  });
});

// ---------------------------------------------------------------------------
// AC5b — kid discipline
// ---------------------------------------------------------------------------

describe('kid discipline on the identity leg (AC5b)', () => {
  it('a wrong-kid identity blob fails loud with crk: invalid blob', async () => {
    // A full consistent hierarchy, but the served identity blob's kid is
    // stamped from a DIFFERENT tenant (a wrong-tenant served row). The AAD
    // is rebuilt from ctx, so the tag check alone would still open this
    // blob — the kid comparison inside unwrapKekIdentity is the
    // load-bearing check, and it fires BEFORE fromBlob/aeadOpen.
    const response = sealResponse({
      identity: true,
      crkSealedUnder: KEK_IDENTITY,
    });
    const wrongKidBlobs = async () => {
      const blobs = mapWrappedKeysToLoginUnwrapBlobs(response, CTX);
      return {
        ...blobs,
        wrappedKekIdentity: {
          ...blobs.wrappedKekIdentity,
          wrapKid: buildWrapKid('t_125r_wrong_tenant', 'identity'),
        },
      };
    };

    await expect(
      loginUnwrap(backend, CTX, {
        exportKey: EXPORT_KEY,
        rootKekWrapSalt: ROOT_KEK_WRAP_SALT,
        fetchWrappedBlobs: wrongKidBlobs,
      }),
    ).rejects.toThrow('crk: invalid blob');
  });

  it('the same fixture with the ctx-built kid resolves — proving the check, not the fixture, is what failed above', async () => {
    const response = sealResponse({
      identity: true,
      crkSealedUnder: KEK_IDENTITY,
    });
    const result = await runLoginUnwrap(response);
    expect(result.kekIdentity).toEqual(KEK_IDENTITY);
    expect(result.crk).toEqual(CRK);
  });
});

// ---------------------------------------------------------------------------
// AC5c — absent leg reads as deferred
// ---------------------------------------------------------------------------

describe('absent identity leg reads as deferred (AC5c)', () => {
  it('an absent position maps to the Gateway empty encoding — never a fabricated blob', () => {
    const response = sealResponse({
      identity: false,
      crkSealedUnder: KEK_IDENTITY,
    });
    // The pre-ticket row shape: `''`, the Gateway's absent encoding.
    expect(response.wrapped_kek_identity).toBe('');

    const blobs = mapWrappedKeysToLoginUnwrapBlobs(response, CTX);
    expect(blobs.wrappedKekIdentity.ctB64).toBe('');
    expect(blobs.wrappedKekIdentity.nonceB64).toBe('');
    // The kid is still ctx-derived — only the bytes are absent.
    expect(blobs.wrappedKekIdentity.wrapKid).toBe(
      buildIdentityWrapKid(CTX.tenantId),
    );
  });

  it('loginUnwrap dies AT the identity leg on the mapped absent blob (the page deferred path)', async () => {
    const response = sealResponse({
      identity: false,
      crkSealedUnder: KEK_IDENTITY,
    });
    await expect(runLoginUnwrap(response)).rejects.toThrow(
      'crk: unwrap failed',
    );
  });

  it('the control — the same row WITH the identity leg resolves past the identity leg', async () => {
    // The only difference from the rejecting case above is the identity
    // positions, so the rootKEK leg passed in both and the rejection is
    // AT the identity leg: the empty blob dies in aeadOpen, the page's
    // catch sets `deferred`, and the flow continues.
    const response = sealResponse({
      identity: true,
      crkSealedUnder: KEK_IDENTITY,
    });
    const result = await runLoginUnwrap(response);
    expect(result.rootKEK).toEqual(ROOT_KEK);
    expect(result.kekIdentity).toEqual(KEK_IDENTITY);
    expect(result.crk).toEqual(CRK);
  });
});

// ---------------------------------------------------------------------------
// AC6a — the ceremony advances past the identity leg
// ---------------------------------------------------------------------------

describe('loginUnwrap advances past unwrapKekIdentity (AC6a)', () => {
  it('through the mapped fixture the identity leg completes; the residual failure is the CRK leg', async () => {
    // The identity leg is REAL and sealed (rootKEK unwraps, KEK_identity
    // unwraps), so the chain dies at unwrapCrkUnderKekIdentity — the
    // placeholder-zeros / legacy-generation residual the ticket names —
    // NOT at the identity leg. TKT-070 owns that key derivation.
    const response = sealResponse({
      identity: true,
      crkSealedUnder: FOREIGN_KEK_IDENTITY,
    });

    await expect(runLoginUnwrap(response)).rejects.toThrow(
      'crk: unwrap failed',
    );
  });

  it('the control — the only difference from the resolving case is the CRK position, so the identity leg passed in both', async () => {
    const response = sealResponse({
      identity: true,
      crkSealedUnder: KEK_IDENTITY,
    });
    const result = await runLoginUnwrap(response);
    expect(result.rootKEK).toEqual(ROOT_KEK);
    expect(result.kekIdentity).toEqual(KEK_IDENTITY);
    expect(result.crk).toEqual(CRK);
  });
});
