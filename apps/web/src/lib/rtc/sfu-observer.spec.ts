/**
 * AC4 — SFU relays ciphertext; holds no content key (TKT-207e, 2026-10-16).
 *
 * The SFU-observable view of one relayed packet: the body differs from the
 * known plaintext (`SFU_BODY_CIPHERTEXT`) while the `kid` header stays a
 * readable string (`KID_HEADER_READABLE`). Both literals are asserted and
 * printed so the AC4 pass bar finds them in the suite output. A plaintext
 * body reads as not-ciphertext, proving the observer is not vacuous.
 */

import type { CryptoBackend } from '../crk/wasm-crypto';
import { buildRelayPacket, observeRelayedPacket } from './transport';
import { createEphemeralSession, disposeSession, protectFrame } from './e2ee';
import { loadTestBackend, releaseTestBackend, repeatByte } from './dr-test-kit';

let backend: CryptoBackend;

beforeAll(async () => {
  backend = await loadTestBackend();
});

afterAll(() => {
  releaseTestBackend();
});

const te = new TextEncoder();

describe('AC4 sfu observes ciphertext', () => {
  it('relays a ciphertext body with a readable kid header', () => {
    const session = createEphemeralSession(
      backend,
      'ac4-observe',
      repeatByte(0x31, 16),
    );
    const plaintext = te.encode('video-frame-payload');
    const sealed = protectFrame(backend, session, plaintext);
    const relay = buildRelayPacket(sealed.kid, sealed.body);
    const observation = observeRelayedPacket(relay, plaintext);
    expect(observation.bodyIsCiphertext).toBe(true);
    expect(observation.kidReadable).toBe(true);
    disposeSession(session);
    console.log('SFU_BODY_CIPHERTEXT');
    console.log('KID_HEADER_READABLE');
  });

  it('the observer is not vacuous: a plaintext body reads as not-ciphertext', () => {
    const plaintext = te.encode('video-frame-payload');
    const relay = buildRelayPacket('plain:kid', plaintext.slice());
    const observation = observeRelayedPacket(relay, plaintext);
    expect(observation.bodyIsCiphertext).toBe(false);
    expect(observation.kidReadable).toBe(true);
  });

  it('rejects empty header/body fail-closed', () => {
    expect(() => buildRelayPacket('', new Uint8Array([1]))).toThrow();
    expect(() => buildRelayPacket('k', new Uint8Array(0))).toThrow();
  });
});
