/**
 * AC3 — frames encrypt, authenticate, and handle disorder (TKT-248a, 2026-10-08).
 *
 * The 32-byte AAD header order (sender || epoch || counter) is accepted
 * byte-exact; a replayed counter is rejected by the tracker; a
 * previous-epoch late frame decrypts inside the 1-epoch grace and is
 * dropped after the grace keys are zeroized.
 */
import type { CryptoBackend } from '../crk/wasm-crypto';
import { establishSession } from './establish';
import {
  GraceCache,
  openFrame,
  buildAad,
  ReplayTracker,
  sealFrame,
} from './frame';
import { SymmetricRatchet } from './ratchet';
import { concat, u64be } from './chain';
import { bytesEqual, isZeroed } from './types';
import {
  FIX_CRK_A,
  FIX_DH_PRIV_A,
  FIX_DH_PRIV_B,
  FIX_SENDER_A,
  FIX_SESSION,
  loadTestBackend,
  releaseTestBackend,
} from './dr-test-kit';

let backend: CryptoBackend;

beforeAll(async () => {
  backend = await loadTestBackend();
});

afterAll(() => {
  releaseTestBackend();
});

const FIXTURE_N = 4;
const te = new TextEncoder();

function senderRatchet(): SymmetricRatchet {
  const bPub = backend.x25519PublicFromPrivate(FIX_DH_PRIV_B);
  const { chainKey } = establishSession(
    backend,
    FIX_CRK_A,
    FIX_SESSION,
    FIX_DH_PRIV_A,
    bPub,
  );
  return new SymmetricRatchet(backend, chainKey, FIX_SESSION, FIXTURE_N);
}

describe('AC3 frames encrypt, authenticate, and handle disorder', () => {
  it('accepts the pinned AAD header order byte-exact', () => {
    const aad = buildAad(FIX_SENDER_A, 7, 42);
    const manual = concat(FIX_SENDER_A, u64be(7), u64be(42));
    expect(aad.length).toBe(32);
    expect(bytesEqual(aad, manual)).toBe(true);
  });

  it('round-trips a sealed frame under the epoch media key', () => {
    const r = senderRatchet();
    const { epoch, mediaKey } = r.beginFrame();
    const sealed = sealFrame(
      backend,
      mediaKey,
      FIX_SENDER_A,
      epoch,
      0,
      te.encode('frame-zero'),
    );
    expect(sealed.wire.length).toBe(32 + 12 + 'frame-zero'.length + 16);
    const opened = openFrame(backend, mediaKey, sealed.wire);
    expect(opened.epoch).toBe(epoch);
    expect(opened.counter).toBe(0);
    expect(bytesEqual(opened.senderId, FIX_SENDER_A)).toBe(true);
    expect(new TextDecoder().decode(opened.plaintext)).toBe('frame-zero');
    r.destroy();
  });

  it('rejects a header-rewritten frame (AAD authentication)', () => {
    const r = senderRatchet();
    const { epoch, mediaKey } = r.beginFrame();
    const sealed = sealFrame(
      backend,
      mediaKey,
      FIX_SENDER_A,
      epoch,
      3,
      te.encode('no-rewrite'),
    );
    const tampered = sealed.wire.slice();
    tampered[20] ^= 1; // flip a bit inside the epoch field
    expect(() => openFrame(backend, mediaKey, tampered)).toThrow(
      'rtc: frame rejected',
    );
    r.destroy();
  });

  it('rejects a replayed counter and accepts the next counter', () => {
    const r = senderRatchet();
    const tracker = new ReplayTracker();
    const { epoch, mediaKey } = r.beginFrame();
    const sealed = sealFrame(
      backend,
      mediaKey,
      FIX_SENDER_A,
      epoch,
      9,
      te.encode('once'),
    );
    const first = openFrame(backend, mediaKey, sealed.wire);
    expect(tracker.check(first.senderId, first.epoch, first.counter)).toBe(
      true,
    );
    expect(tracker.check(first.senderId, first.epoch, first.counter)).toBe(
      false,
    );
    expect(tracker.check(first.senderId, first.epoch, first.counter - 1)).toBe(
      false,
    );
    const next = sealFrame(
      backend,
      mediaKey,
      FIX_SENDER_A,
      epoch,
      10,
      te.encode('next'),
    );
    const openedNext = openFrame(backend, mediaKey, next.wire);
    expect(
      tracker.check(openedNext.senderId, openedNext.epoch, openedNext.counter),
    ).toBe(true);
    r.destroy();
  });

  it('decrypts a previous-epoch late frame inside grace, then drops it after', () => {
    const r = senderRatchet();
    // Epoch 0 frame, then advance into epoch 1.
    const e0 = r.beginFrame();
    const late = sealFrame(
      backend,
      e0.mediaKey,
      FIX_SENDER_A,
      e0.epoch,
      0,
      te.encode('late'),
    );
    const snap0 = r.snapshotKeys();
    for (let i = 0; i < FIXTURE_N; i++) r.beginFrame();
    expect(r.epoch).toBe(1);
    const snap1 = r.snapshotKeys();

    const grace = new GraceCache();
    grace.install(snap0);
    grace.install(snap1);
    // Late epoch-0 frame decrypts under the graced previous keys.
    const prevKey = grace.keyFor(0);
    expect(prevKey).toBeDefined();
    const opened = openFrame(backend, prevKey as Uint8Array, late.wire);
    expect(new TextDecoder().decode(opened.plaintext)).toBe('late');

    // Advance once more: installing epoch 2 evicts + zeroizes epoch 0.
    for (let i = 0; i < FIXTURE_N; i++) r.beginFrame();
    const snap2 = r.snapshotKeys();
    grace.install(snap2);
    expect(isZeroed(snap0.epochKey)).toBe(true);
    expect(isZeroed(snap0.mediaKey)).toBe(true);
    expect(grace.keyFor(0)).toBeUndefined();
    grace.destroy();
    r.destroy();
  });
});
