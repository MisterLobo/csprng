/**
 * AC2 — frames encrypted before SRTP on send, decrypted after SRTP on
 * receive (TKT-207e, 2026-10-16).
 *
 * The outbound transform seals the encoded frame (`OUTBOUND_APPLIED`); the
 * inbound transform opens it back (`INBOUND_INVERTED`). Both markers are
 * asserted below and printed so the AC2 pass bar finds the exact literals
 * in the suite output. Tampered bodies are rejected generically (no
 * oracle). Crypto runs the shipped WASM primitive via `dr-test-kit` —
 * never a stub.
 */

import type { CryptoBackend } from '../crk/wasm-crypto';
import {
  createEphemeralSession,
  disposeSession,
  protectFrame,
  unprotectFrame,
} from './e2ee';
import { bytesEqual } from './types';
import { loadTestBackend, releaseTestBackend, repeatByte } from './dr-test-kit';

let backend: CryptoBackend;

beforeAll(async () => {
  backend = await loadTestBackend();
});

afterAll(() => {
  releaseTestBackend();
});

const te = new TextEncoder();

describe('AC2 insertable-streams e2ee', () => {
  it('applies the outbound transform before SRTP on send', () => {
    const session = createEphemeralSession(
      backend,
      'ac2-outbound',
      repeatByte(0x21, 16),
    );
    const plaintext = te.encode('encoded-frame-zero');
    const out = protectFrame(backend, session, plaintext);
    expect(out.applied).toBe('OUTBOUND_APPLIED');
    expect(typeof out.kid).toBe('string');
    expect(out.kid.length).toBeGreaterThan(0);
    // Sealed body carries header(32) + iv(12) + tag(16) overhead.
    expect(out.body.length).toBe(32 + 12 + plaintext.length + 16);
    expect(bytesEqual(out.body, plaintext)).toBe(false);
    disposeSession(session);
    console.log('OUTBOUND_APPLIED');
  });

  it('inverts the inbound transform after SRTP on receive', () => {
    const session = createEphemeralSession(
      backend,
      'ac2-inbound',
      repeatByte(0x22, 16),
    );
    const plaintext = te.encode('encoded-frame-one');
    const sealed = protectFrame(backend, session, plaintext);
    const opened = unprotectFrame(backend, session, {
      kid: sealed.kid,
      body: sealed.body,
    });
    expect(opened.inverted).toBe('INBOUND_INVERTED');
    expect(bytesEqual(opened.plaintext, plaintext)).toBe(true);
    disposeSession(session);
    console.log('INBOUND_INVERTED');
  });

  it('rejects a tampered body generically (no oracle)', () => {
    const session = createEphemeralSession(
      backend,
      'ac2-tamper',
      repeatByte(0x23, 16),
    );
    const sealed = protectFrame(backend, session, te.encode('tamper-me'));
    const bad = sealed.body.slice();
    bad[bad.length - 1] ^= 0xff;
    expect(() =>
      unprotectFrame(backend, session, { kid: sealed.kid, body: bad }),
    ).toThrow();
    disposeSession(session);
  });
});
