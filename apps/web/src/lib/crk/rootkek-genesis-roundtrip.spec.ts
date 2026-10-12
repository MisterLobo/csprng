/**
 * TKT-125s AC2 — round-trip of a REAL random rootKEK through the REAL WASM
 * backend.
 *
 * Birth (`runPostEnrollmentCeremony`) wraps the backend-drawn random
 * genesis under the export-derived wrapping key; login (`loginUnwrap`,
 * `ceremony.ts:1167`) derives the same wrapping key from the login export
 * key + salt and unwraps it. The unwrapped rootKEK must be byte-equal to
 * the drawn genesis, and the genesis must NOT be all-zeros (so the proof
 * cannot pass on a reproducible-zeros accident).
 *
 * Load-bearing pins (ticket AC2):
 * - REAL WASM backend via `__setCryptoWasmImporterForTests` (the
 *   `unwrap.spec.ts:76-83` pattern) — a mocked backend would prove nothing
 *   about the export-key derivation both sides share.
 * - FIXED 64-byte export key on BOTH sides (the R5a length gate at
 *   `deriveRootKekWrapKek`, `ceremony.ts:689`).
 * - ONE FIXED ctx (identical `tenantId` AND `sub` on both sides): both the
 *   HKDF info (`buildRootKekWrapKekInfo`) and the AEAD AAD
 *   (`buildRootKekWrapAad`) carry `sub`, so a mismatched `sub` fails with a
 *   generic `crk:` error unrelated to genesis. The `sub` is the login-time
 *   Core JWT subject UUID, staged at `auth/login/page.tsx:135-138` and
 *   passed at `:166-167` (TKT-261 re-stage).
 * - The FULL blob bundle (rootKEK + KEK_identity + CRK, `ceremony.ts:828`
 *   / `handoff.ts:77-98`): `loginUnwrap` chains three unwraps (`:1205-1220`)
 *   — a rootKEK-only bundle dies at the second `aeadOpen` for the wrong
 *   reason.
 */

import {
  __resetCryptoBackendForTests,
  __setCryptoWasmImporterForTests,
  loadCryptoBackend,
  type CryptoBackend,
} from './wasm-crypto';
import {
  loginUnwrap,
  runPostEnrollmentCeremony,
  type CrkCeremonyContext,
} from './ceremony';
import {
  __resetStagedCrkHandoffForTests,
  isWrappedBlobHandoff,
  takeStagedCrkHandoff,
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

beforeEach(() => {
  __resetStagedCrkHandoffForTests();
});

/**
 * ONE FIXED ctx for both sides: the tenant plus the login-time Core JWT
 * subject UUID the login page passes at `auth/login/page.tsx:166-167`
 * (`tenantId: tokenResult.tenant_id`, `sub: tokenResult.subject`).
 */
const CTX: CrkCeremonyContext = {
  tenantId: 't-125s-genesis',
  sub: '9b2c4d6e-1a3f-4b5c-8d7e-0f1a2b3c4d5e',
};

/** FIXED 64 B OPAQUE export key on BOTH sides (R5a HKDF IKM length). */
const EXPORT_KEY = seqBytes(0x31, 64);

/** Fixed 32 B CSPRNG per-tenant salt on BOTH sides. */
const SALT = seqBytes(0x42, 32);

describe('rootKEK random genesis round-trip (TKT-125s AC2)', () => {
  it('birth wrap of a backend-drawn random rootKEK unwraps via loginUnwrap to the byte-equal rootKEK', async () => {
    // The backend-drawn random genesis — exactly what the birth path in
    // `post-join-ceremony.ts` now draws via `backend.random32()`.
    const drawnRootKek = backend.random32();
    expect(drawnRootKek).toHaveLength(32);
    // NOT all-zeros: the proof cannot pass on a reproducible-zeros
    // accident (the pre-TKT-125s placeholder shape).
    expect(drawnRootKek.some((b) => b !== 0)).toBe(true);

    // (a) Birth: wrap the drawn genesis under the export-derived KEK.
    // `runPostEnrollmentCeremony` stages the FULL handoff (rootKEK +
    // KEK_identity + CRK blobs, `handoff.ts:77-98`).
    await runPostEnrollmentCeremony(
      backend,
      EXPORT_KEY,
      drawnRootKek,
      CTX,
      SALT,
    );

    const handoff = takeStagedCrkHandoff();
    expect(handoff).not.toBeNull();
    if (handoff === null) throw new Error('test setup: no staged handoff');
    // The full bundle must be sealed blobs: `loginUnwrap` chains three
    // unwraps (`ceremony.ts:1205-1220`), so a rootKEK-only bundle would die
    // at the second `aeadOpen` for the wrong reason.
    expect(isWrappedBlobHandoff(handoff.wrappedCrk)).toBe(true);
    if (!isWrappedBlobHandoff(handoff.wrappedCrk)) {
      throw new Error('test setup: expected a sealed crk blob');
    }
    const sealedCrk = handoff.wrappedCrk;

    // (b) Login: derive the same wrapping key from the login export key +
    // the same salt, under the SAME ctx, and unwrap the birth bundle.
    const result = await loginUnwrap(backend, CTX, {
      exportKey: EXPORT_KEY,
      rootKekWrapSalt: SALT,
      fetchWrappedBlobs: async () => ({
        wrappedRootKek: handoff.wrappedRootKek,
        wrappedKekIdentity: handoff.wrappedKekIdentity,
        wrappedCrk: sealedCrk,
      }),
    });

    // (c) The unwrapped rootKEK is byte-equal to the random birth genesis.
    expect(result.rootKEK).toEqual(drawnRootKek);
  });
});
