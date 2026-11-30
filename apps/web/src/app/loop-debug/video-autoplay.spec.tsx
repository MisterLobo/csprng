/**
 * Loop-debug tile playback contract (TKT-207m, 2026-10-21).
 *
 * Venue-free: the signaling socket, the Device factory, and the crypto
 * backend are injected stubs through the page's existing `deps` seams — no
 * server, no venue, no browser RTC stack. This file carries its own stubs
 * (the two existing spec files are not edited).
 *
 * The browser media surface is stubbed too, because jsdom 26.1.0 has NO
 * `MediaStream`, NO `navigator.mediaDevices`, and NO `srcObject` IDL
 * property, and its `HTMLMediaElement.play` is NOT implemented (it logs
 * "Not implemented" and returns `undefined`). The production code chains
 * `.catch()` on the promise `play()` returns, so EVERY stubbed `play` MUST
 * return a RESOLVED PROMISE — a spy that merely records the call leaves the
 * `.catch()` on `undefined` and throws.
 *
 * The bar proves the ATTACHMENT CONTRACT — both elements are configured to
 * autoplay, the shared attach helper starts playback, and it does so on
 * ATTACH ONLY (the teardown's `setVideoSrcObject(el, null)` never starts
 * playback). It does NOT prove pixels: jsdom paints nothing.
 */

import { render, screen, waitFor, fireEvent } from '@testing-library/react';
import type { types } from 'mediasoup-client';
import LoopDebugPage, { type LoopDebugDeps } from './page';

jest.mock('@/lib/rtc/config', () => ({
  get SIGNAL_URL() {
    return (process.env.NEXT_PUBLIC_SIGNAL_URL ?? '').trim();
  },
}));
import type { DeviceLike } from '@/lib/rtc/device';
import type { CryptoBackend } from '@/lib/crk/wasm-crypto';
import type {
  SignalingAck,
  SignalingConnector,
  SignalingSocket,
} from '@/lib/rtc/transport';

const STUB_ROUTER_ID = 'router-stub-autoplay-1';
const STUB_URL = 'wss://signal.stub/rtc';
const STUB_TICKET = 'ticket-stub-autoplay-1';

const EMPTY_CAPS = {
  codecs: [],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

class StubSocket implements SignalingSocket {
  connected = true;
  emitted: { event: string; payload: Record<string, unknown> }[] = [];
  closeCalls = 0;
  private listeners = new Map<string, (...args: unknown[]) => void>();

  emit(
    event: string,
    payload: Record<string, unknown>,
    ack?: (response: SignalingAck) => void,
  ): void {
    this.emitted.push({ event, payload });
    if (event === 'get-router-caps') {
      ack?.({
        ok: true,
        routerId: STUB_ROUTER_ID,
        routerRtpCapabilities: EMPTY_CAPS,
      } as unknown as SignalingAck);
    } else if (event === 'transport-connect') {
      ack?.({ ok: true });
    }
  }

  on(event: string, listener: (...args: unknown[]) => void): void {
    this.listeners.set(event, listener);
  }

  close(): void {
    this.connected = false;
    this.closeCalls += 1;
  }
}

class StubDevice implements DeviceLike {
  loaded = false;
  seenCaps: types.RtpCapabilities | null = null;

  async load(options: {
    routerRtpCapabilities: types.RtpCapabilities;
  }): Promise<void> {
    this.seenCaps = options.routerRtpCapabilities;
    this.loaded = true;
  }

  get rtpCapabilities(): types.RtpCapabilities {
    return EMPTY_CAPS;
  }
}

/** Deterministic stub backend: fresh bytes per random32, XOR AEAD round-trip. */
function makeStubBackend(): CryptoBackend {
  let counter = 0;
  const unused = (): never => {
    throw new Error('stub: unused backend method');
  };
  return {
    random32: () => {
      counter += 1;
      const out = new Uint8Array(32);
      for (let i = 0; i < 32; i++) {
        out[i] = (counter * 31 + i * 17 + 7) & 0xff;
      }
      return out;
    },
    x25519PublicFromPrivate: unused,
    x25519Agree: unused,
    hkdfSha256: unused,
    aeadSeal: (key, nonce, plaintext, aad) => {
      const safeAad = aad.length === 0 ? new Uint8Array([0]) : aad;
      const out = new Uint8Array(plaintext.length + 16);
      for (let i = 0; i < plaintext.length; i++) {
        out[i] =
          ((plaintext[i] ?? 0) ^
            (key[i % key.length] ?? 0) ^
            (nonce[i % nonce.length] ?? 0) ^
            (safeAad[i % safeAad.length] ?? 0)) &
          0xff;
      }
      for (let i = 0; i < 16; i++) {
        out[plaintext.length + i] =
          ((key[i % key.length] ?? 0) ^ (nonce[i % nonce.length] ?? 0) ^ 0x5a) &
          0xff;
      }
      return out;
    },
    aeadOpen: (key, nonce, ciphertextAndTag, aad) => {
      if (ciphertextAndTag.length < 16) {
        throw new Error('stub: ciphertext too short');
      }
      const split = ciphertextAndTag.length - 16;
      const ct = ciphertextAndTag.slice(0, split);
      const tag = ciphertextAndTag.slice(split);
      for (let i = 0; i < 16; i++) {
        const expected =
          ((key[i % key.length] ?? 0) ^ (nonce[i % nonce.length] ?? 0) ^ 0x5a) &
          0xff;
        if ((tag[i] ?? -1) !== expected) {
          throw new Error('stub: authentication failed');
        }
      }
      const safeAad = aad.length === 0 ? new Uint8Array([0]) : aad;
      const pt = new Uint8Array(ct.length);
      for (let i = 0; i < ct.length; i++) {
        pt[i] =
          ((ct[i] ?? 0) ^
            (key[i % key.length] ?? 0) ^
            (nonce[i % nonce.length] ?? 0) ^
            (safeAad[i % safeAad.length] ?? 0)) &
          0xff;
      }
      return pt;
    },
    ed25519PublicFromSeed: unused,
    ed25519Sign: unused,
    ed25519Verify: () => {
      // Strict-verify success is a silent return; the stub never fails.
    },
  };
}

function makeWorld(): { deps: LoopDebugDeps } {
  const connector: SignalingConnector = () => new StubSocket();
  const device = new StubDevice();
  const deps: LoopDebugDeps = {
    signalingConnector: connector,
    deviceFactory: () => device,
    backendLoader: async () => makeStubBackend(),
    sessionId: 'loop-debug-autoplay-spec-1',
  };
  return { deps };
}

/** A video element whose `srcObject` the page assigns by property. */
type TileElement = HTMLVideoElement & { srcObject: unknown };

function localTile(): TileElement {
  return screen.getByLabelText('Local video') as TileElement;
}

function remoteTile(): TileElement {
  return screen.getByLabelText('Remote video') as TileElement;
}

/** Fill the pasted ticket and click Join, waiting for the join to land. */
async function driveJoin(): Promise<void> {
  fireEvent.change(screen.getByLabelText('Join ticket'), {
    target: { value: STUB_TICKET },
  });
  fireEvent.click(screen.getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(screen.getByText(`router_id: ${STUB_ROUTER_ID}`)).toBeTruthy();
  });
}

beforeEach(() => {
  process.env.NEXT_PUBLIC_SIGNAL_URL = STUB_URL;
});

afterEach(() => {
  jest.restoreAllMocks();
  delete process.env.NEXT_PUBLIC_SIGNAL_URL;
});

describe('loop-debug tile playback (TKT-207m)', () => {
  it('starts playback when the local stream attaches (LOOPDEBUG_AUTOPLAY_ATTACHED)', async () => {
    const { deps } = makeWorld();
    render(<LoopDebugPage deps={deps} />);

    const local = localTile();
    const remote = remoteTile();

    // Per-tile stubs, installed BEFORE the prototype stub: `jest.spyOn`
    // returns an ALREADY-MOCKED function unchanged, so a tile spy created
    // after the prototype stub would BE the prototype mock and would count
    // both tiles instead of the one under test.
    const playSpy = jest.spyOn(local, 'play').mockResolvedValue(undefined);
    const remotePlaySpy = jest
      .spyOn(remote, 'play')
      .mockResolvedValue(undefined);
    // The prototype stub: any other media element's `play()` also returns a
    // promise, so the production `.catch()` never sees `undefined`.
    jest
      .spyOn(HTMLMediaElement.prototype, 'play')
      .mockImplementation(() => Promise.resolve());

    await driveJoin();

    // Both elements are configured to autoplay (jsdom DOES reflect
    // `autoplay` as a boolean IDL property).
    expect(local.autoplay).toBe(true);
    expect(remote.autoplay).toBe(true);
    // Both tiles carry a stream ...
    expect(local.srcObject ?? null).not.toBeNull();
    expect(remote.srcObject ?? null).not.toBeNull();
    // ... and playback was started EXACTLY ONCE per tile — the CALL COUNT,
    // never a bare "was called": a count of 1 is what kills a double-play
    // mutant.
    expect(playSpy).toHaveBeenCalledTimes(1);
    expect(remotePlaySpy).toHaveBeenCalledTimes(1);

    console.log('LOOPDEBUG_AUTOPLAY_ATTACHED');
  });

  it('never starts playback when the stream is detached (LOOPDEBUG_DETACH_NO_PLAY)', async () => {
    const { deps } = makeWorld();
    render(<LoopDebugPage deps={deps} />);

    const local = localTile();
    const remote = remoteTile();

    const playSpy = jest.spyOn(local, 'play').mockResolvedValue(undefined);
    const remotePlaySpy = jest
      .spyOn(remote, 'play')
      .mockResolvedValue(undefined);
    jest
      .spyOn(HTMLMediaElement.prototype, 'play')
      .mockImplementation(() => Promise.resolve());

    await driveJoin();
    expect(playSpy).toHaveBeenCalledTimes(1);

    // Leave runs the teardown, whose `setVideoSrcObject(el, null)` is the
    // DETACH call.
    fireEvent.click(screen.getByRole('button', { name: 'Leave' }));
    await waitFor(() => {
      expect(local.srcObject ?? null).toBeNull();
    });
    expect(remote.srcObject ?? null).toBeNull();

    // The count is STILL exactly 1 — a detach that started playback would
    // make it 2, and this assertion is what kills that mutant.
    expect(playSpy).toHaveBeenCalledTimes(1);
    expect(remotePlaySpy).toHaveBeenCalledTimes(1);

    console.log('LOOPDEBUG_DETACH_NO_PLAY');
  });
});
