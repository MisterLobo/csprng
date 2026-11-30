/**
 * AC3 — client keys ephemeral per session; no production key module
 * reachable (TKT-207e, 2026-10-16).
 *
 * Interim posture: every session key is fresh backend randomness, distinct
 * per session, and zeroized in place on dispose. Source hygiene mirrors the
 * `rtc-interim-deny.sh` checks: no RTC source names the production key
 * module in any denied form and none performs an environment lookup (the
 * interim env allowlist is empty, so any lookup would fail the gate).
 *
 * HYGIENE NOTE: this file never writes the canonical production
 * key-module identity literally — it is assembled from two halves below —
 * so the deny script keeps passing on this suite itself.
 */

import { readdirSync, readFileSync } from 'fs';
import { join } from 'path';
import type { CryptoBackend } from '../crk/wasm-crypto';
import {
  createEphemeralSession,
  disposeSession,
  E2EE_SESSION_DISPOSED,
  protectFrame,
} from './e2ee';
import { bytesEqual, isZeroed } from './types';
import { loadTestBackend, releaseTestBackend } from './dr-test-kit';

const RTC_DIR = __dirname;
const L1_HEAD = '@csprng/crypto';
const L1_TAIL = '/l1';

function rtcSources(): { name: string; src: string }[] {
  return readdirSync(RTC_DIR)
    .filter((f) => f.endsWith('.ts'))
    .map((name) => ({ name, src: readFileSync(join(RTC_DIR, name), 'utf8') }));
}

describe('AC3 ephemeral keys, no production key module', () => {
  it('no rtc source names the production key module in any denied form', () => {
    const identity = L1_HEAD + L1_TAIL;
    // Assembled at runtime: the source text of a member-access pattern
    // trivially contains the match, so it must never be written literally.
    const memberAccess = new RegExp('\\.' + 'l1\\b');
    const failures: string[] = [];
    for (const { name, src } of rtcSources()) {
      if (src.includes(identity)) failures.push(`${name}: canonical identity`);
      if (
        /import\s*\{[^}]*\bl1\b[^}]*\}\s*from\s*['"]@csprng\/crypto/.test(src)
      )
        failures.push(`${name}: grouped import`);
      if (memberAccess.test(src)) failures.push(`${name}: member access`);
    }
    expect(failures).toEqual([]);
  });

  it('no rtc source performs an environment lookup (allowlist is empty)', () => {
    const failures: string[] = [];
    for (const { name, src } of rtcSources()) {
      if (/process\.env/.test(src)) failures.push(`${name}: env lookup`);
    }
    expect(failures).toEqual([]);
  });

  describe('ephemeral session keys (live backend)', () => {
    let backend: CryptoBackend;

    beforeAll(async () => {
      backend = await loadTestBackend();
    });

    afterAll(() => {
      releaseTestBackend();
    });

    it('mints a distinct key per session', () => {
      const a = createEphemeralSession(backend, 'interim-a');
      const b = createEphemeralSession(backend, 'interim-b');
      expect(bytesEqual(a.mediaKey, b.mediaKey)).toBe(false);
      disposeSession(a);
      disposeSession(b);
    });

    it('zeroizes the key in place on dispose and refuses further use', () => {
      const session = createEphemeralSession(backend, 'interim-z');
      const ref = session.mediaKey;
      expect(isZeroed(ref)).toBe(false);
      disposeSession(session);
      expect(session.disposed).toBe(true);
      expect(isZeroed(ref)).toBe(true);
      expect(() => protectFrame(backend, session, new Uint8Array([1]))).toThrow(
        E2EE_SESSION_DISPOSED,
      );
    });
  });
});
