/**
 * Shared test kit for the TKT-248a `rtc.*dr-*` suites (TEST-ONLY).
 *
 * - Loads the REAL crypto WASM backend (`--target nodejs` build) through
 *   the production loader + test importer (same pattern as
 *   `wasm-crypto.vectors.spec.ts`): every HKDF/X25519/AEAD/Ed25519 assert
 *   below runs the shipped primitive, never a stub.
 * - Fixed fixture key material (test-only seeds — never production keys).
 *
 * This file is NOT a suite (no `.spec.` suffix, so no `testPathPatterns`
 * run picks it up).
 */

import {
  __resetCryptoBackendForTests,
  __setCryptoWasmImporterForTests,
  loadCryptoBackend,
  type CryptoBackend,
} from '../crk/wasm-crypto';
import {
  TextDecoder as NodeTextDecoder,
  TextEncoder as NodeTextEncoder,
} from 'util';

// The wasm-bindgen `--target nodejs` glue uses `TextDecoder` at require
// time; this jsdom version has no such global (same polyfill as the
// vectors suite — never ships to the browser).
const testGlobals = globalThis as unknown as Record<string, unknown>;
if (!testGlobals.TextDecoder) {
  testGlobals.TextDecoder = NodeTextDecoder;
}
if (!testGlobals.TextEncoder) {
  testGlobals.TextEncoder = NodeTextEncoder;
}

// Test-only load of the gitignored `--target nodejs` build output.
// Relative require is intentional — the boundary rule cannot see
// build-output paths.
// eslint-disable-next-line @nx/enforce-module-boundaries
const nodePkg = require('../../../../parser/pkg-crypto-node/parser.js');

/** Load the real backend (call in `beforeAll`, reset in `afterAll`). */
export async function loadTestBackend(): Promise<CryptoBackend> {
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(async () => ({
    ...nodePkg,
    default: async () => undefined,
  }));
  return loadCryptoBackend();
}

/** Release the loader between suites. */
export function releaseTestBackend(): void {
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(null);
}

export function hex(s: string): Uint8Array {
  const clean = s.replace(/\s+/g, '');
  const out = new Uint8Array(clean.length / 2);
  for (let i = 0; i < out.length; i++) {
    out[i] = parseInt(clean.slice(2 * i, 2 * i + 2), 16);
  }
  return out;
}

export function repeatByte(b: number, n: number): Uint8Array {
  return new Uint8Array(n).fill(b);
}

export function hexStr(b: Uint8Array): string {
  return Array.from(b)
    .map((x) => (x as number).toString(16).padStart(2, '0'))
    .join('');
}

/** Fixed fixture DH private keys (test-only — deterministic convergence). */
export const FIX_DH_PRIV_A = repeatByte(0xe1, 32);
export const FIX_DH_PRIV_B = repeatByte(0xe2, 32);
/** Fixed fixture CRKs (test-only — stand-ins for ceremony-unwrapped CRKs). */
export const FIX_CRK_A = repeatByte(0xa1, 32);
export const FIX_CRK_B = repeatByte(0xb1, 32);
/** Fixed fixture 16-byte sender ids (UUIDv4-shaped test bytes). */
export const FIX_SENDER_A = repeatByte(0x0a, 16);
export const FIX_SENDER_B = repeatByte(0x0b, 16);
/** Fixed fixture session id. */
export const FIX_SESSION = 'dr-fixture-session-01';
/** Fixed fixture unix-ms timestamp (inside any ±5-min window the suite sets). */
export const FIX_NOW_MS = 1_790_000_000_000;

export function fixNonce(first: number): Uint8Array {
  const out = new Uint8Array(16);
  for (let i = 0; i < 16; i++) out[i] = (first + i) & 0xff;
  return out;
}
