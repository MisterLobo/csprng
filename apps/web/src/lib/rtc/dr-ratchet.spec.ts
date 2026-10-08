/**
 * AC2 — symmetric ratchet advances with forward secrecy (TKT-248a, 2026-10-08).
 *
 * Fixture N = 8 frames per epoch (production pin is `DR_EPOCH_FRAMES` =
 * 300 through the identical code path): the epoch advances every 8th
 * frame, each epoch carries distinct epoch + media keys, and the retired
 * chain/epoch/media buffers read all-zero afterwards (asserted on the
 * retired references, not inferred).
 */
import type { CryptoBackend } from '../crk/wasm-crypto';
import { establishSession } from './establish';
import { SymmetricRatchet } from './ratchet';
import { bytesEqual, isZeroed, toHex } from './types';
import {
  FIX_CRK_A,
  FIX_DH_PRIV_A,
  FIX_DH_PRIV_B,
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

const FIXTURE_N = 8;

function freshRatchet(): SymmetricRatchet {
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

describe('AC2 symmetric ratchet advances with forward secrecy', () => {
  it('advances the epoch every N(fixture) frames', () => {
    const r = freshRatchet();
    const seen: number[] = [];
    for (let i = 0; i < 2 * FIXTURE_N + 1; i++) seen.push(r.beginFrame().epoch);
    expect(seen.slice(0, FIXTURE_N)).toEqual(new Array(FIXTURE_N).fill(0));
    expect(seen.slice(FIXTURE_N, 2 * FIXTURE_N)).toEqual(
      new Array(FIXTURE_N).fill(1),
    );
    expect(seen[2 * FIXTURE_N]).toBe(2);
    r.destroy();
  });

  it('derives distinct epoch and media keys per epoch', () => {
    const r = freshRatchet();
    const epoch0 = r.snapshotKeys();
    // N frames fill epoch 0; the next frame opens epoch 1.
    for (let i = 0; i < FIXTURE_N + 1; i++) r.beginFrame();
    const epoch1 = r.snapshotKeys();
    expect(epoch1.epoch).toBe(1);
    expect(bytesEqual(epoch0.epochKey, epoch1.epochKey)).toBe(false);
    expect(bytesEqual(epoch0.mediaKey, epoch1.mediaKey)).toBe(false);

    console.info(
      `ratchet epochs (fixture, test-only): e0=${toHex(epoch0.mediaKey).slice(0, 16)}… e1=${toHex(epoch1.mediaKey).slice(0, 16)}…`,
    );
    r.destroy();
  });

  it('zeroizes the old chain, epoch, and media keys on advance (asserted, not inferred)', () => {
    const r = freshRatchet();
    const oldChain = r.chainKey;
    const oldEpoch = r.currentEpochKey;
    const oldMedia = r.currentMediaKey;
    expect(isZeroed(oldChain)).toBe(false);
    for (let i = 0; i < FIXTURE_N + 1; i++) r.beginFrame();
    expect(r.epoch).toBe(1);
    expect(isZeroed(oldChain)).toBe(true);
    expect(isZeroed(oldEpoch)).toBe(true);
    expect(isZeroed(oldMedia)).toBe(true);
    r.destroy();
  });

  it('zeroizes everything on destroy and fails closed afterwards', () => {
    const r = freshRatchet();
    const chain = r.chainKey;
    const media = r.currentMediaKey;
    r.destroy();
    expect(isZeroed(chain)).toBe(true);
    expect(isZeroed(media)).toBe(true);
    expect(() => r.beginFrame()).toThrow('rtc: ratchet destroyed');
  });
});
