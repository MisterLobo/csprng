/**
 * The LIVE session room WITH a real device stream (TKT-207n).
 *
 * The live path renders the REAL participant set: the local participant
 * and nothing else — no fabricated remote peer, no fabricated frame. The
 * local tile carries the lobby's REAL device stream, and the identity of
 * that stream is the assertion (never "not null").
 *
 * Hermetic by construction:
 *  - the signaling config module is MOCKED, so the Join control does not
 *    depend on `NEXT_PUBLIC_SIGNAL_URL` or on the untracked `apps/web/.env`
 *    (without the mock, the Join button is disabled on a fresh clone and
 *    the click is a no-op);
 *  - the socket, the device and the crypto backend are injected stubs
 *    through the page's `deps` seam, so no server and no browser RTC
 *    stack are involved;
 *  - `navigator.mediaDevices` is stubbed with a `getUserMedia` that
 *    resolves a FABRICATED plain-object stream — jsdom 26.1.0 has NO
 *    `MediaStream` constructor, NO `navigator.mediaDevices` and NO
 *    `srcObject` IDL property.
 *
 * The spec NEVER assigns `srcObject`: the attach is the production
 * `VideoTile`'s own effect, so a spec-made assignment could not tell a
 * page that carries the device stream forward from one that drops it.
 */

import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { types } from 'mediasoup-client';
import { CallScreen, type CallScreenDeps } from './[roomId]/page';

jest.mock('@/lib/rtc/config', () => ({
  SIGNAL_URL: 'wss://signal.stub/rtc',
}));
import type { DeviceLike } from '@/lib/rtc/device';
import type { CryptoBackend } from '@/lib/crk/wasm-crypto';
import type {
  SignalingAck,
  SignalingConnector,
  SignalingSocket,
} from '@/lib/rtc/transport';

const STUB_ROUTER_ID = 'router-stub-live-1';
const STUB_TICKET = 'ticket-stub-live-1';
const ROOM_ID = 'live-room-1';

const EMPTY_CAPS = {
  codecs: [],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

/* ------------------------- the stub world -------------------------- */
/* Socket / device / crypto backend: injected through the page's deps. */

class StubSocket implements SignalingSocket {
  connected = true;
  emitted: { event: string; payload: Record<string, unknown> }[] = [];
  closeCalls = 0;
  private listeners = new Map<string, ((...args: unknown[]) => void)[]>();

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
    const existing = this.listeners.get(event) ?? [];
    existing.push(listener);
    this.listeners.set(event, existing);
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

function makeWorld(): CallScreenDeps {
  const connector: SignalingConnector = () => new StubSocket();
  const device = new StubDevice();
  return {
    signalingConnector: connector,
    deviceFactory: () => device,
    backendLoader: async () => makeStubBackend(),
    sessionId: 'live-room-spec-1',
  };
}

/* -------------------------- the device seam ------------------------ */

/** The fabricated device stream: jsdom has no `MediaStream` constructor. */
function makeFakeStream(): MediaStream {
  return {
    getTracks: () => [
      { kind: 'audio', stop: () => undefined },
      { kind: 'video', stop: () => undefined },
    ],
  } as unknown as MediaStream;
}

/** A video element whose `srcObject` the production VideoTile assigns. */
type VideoWithStream = HTMLVideoElement & { srcObject: unknown };

/**
 * Install the `navigator.mediaDevices` seam jsdom lacks. The page probes
 * `navigator.mediaDevices` and bails out of the lobby entirely when the
 * seam is absent, so the device-stream case could not be exercised at all
 * without it.
 */
function installMediaDevices(getUserMedia: () => Promise<MediaStream>): void {
  Object.defineProperty(navigator, 'mediaDevices', {
    configurable: true,
    writable: true,
    value: {
      enumerateDevices: async () => [
        {
          kind: 'audioinput',
          deviceId: 'mic-1',
          label: 'Mic 1',
          groupId: 'group-1',
          toJSON: () => ({}),
        },
        {
          kind: 'videoinput',
          deviceId: 'cam-1',
          label: 'Cam 1',
          groupId: 'group-1',
          toJSON: () => ({}),
        },
      ],
      getUserMedia,
    },
  });
}

/**
 * Mirror the marker to the real process stdout. Jest buffers/swallows
 * console output on multi-suite runs, so the census bar (which greps
 * stdout) needs a channel that bypasses jest's console sandbox. The
 * marker is emitted only AFTER the assertions pass.
 */
function emitMarker(marker: string): void {
  process.stdout.write(`${marker}\n`);
}

const originalFetch = globalThis.fetch;
let fetchMock: jest.Mock;

beforeEach(() => {
  fetchMock = jest.fn(async (input: unknown) => {
    const url = String(input);
    if (!url.includes('/mint')) {
      throw new Error(`stub: unexpected fetch ${url}`);
    }
    return {
      status: 200,
      ok: true,
      json: async () => ({ ticket: STUB_TICKET }),
    } as unknown as Response;
  });
  globalThis.fetch = fetchMock as unknown as typeof fetch;
});

afterEach(() => {
  globalThis.fetch = originalFetch;
  Reflect.deleteProperty(navigator, 'mediaDevices');
});

describe('the live session room with a device stream (TKT-207n)', () => {
  it('renders one tile for the local participant, carrying the device stream', async () => {
    const stream = makeFakeStream();
    installMediaDevices(async () => stream);
    const deps = makeWorld();
    render(<CallScreen roomId={ROOM_ID} preview deps={deps} />);

    // The lobby's preview MUST resolve BEFORE the join: the in-call tile
    // carries the lobby's acquired stream, so clicking Join first would
    // leave the local tile with nothing to carry.
    await waitFor(() => {
      const lobbyTile = screen.getByLabelText('Local video') as VideoWithStream;
      expect(lobbyTile.tagName).toBe('VIDEO');
      expect(lobbyTile.srcObject).toBe(stream);
    });

    fireEvent.click(screen.getByRole('button', { name: 'Join' }));
    await waitFor(() => {
      expect(screen.getByText(`router_id: ${STUB_ROUTER_ID}`)).toBeTruthy();
    });

    // ONE real participant ⇒ EXACTLY ONE tile. The count is measured by
    // the per-tile hook, not by the count hook.
    const tiles = document.querySelectorAll('[data-participant-id]');
    expect(tiles).toHaveLength(1);
    const tile = tiles[0];
    expect(tile?.getAttribute('data-participant-id')).toBe('local');
    emitMarker('LIVE_LOCAL_ID_LOCAL');

    // The tile carries the display name of the local participant.
    expect(tile?.textContent).toContain('You');
    emitMarker('LIVE_LOCAL_NAME_YOU');

    // The local tile's stream IS the device stream object — an IDENTITY
    // assertion, never "not null" and never "the device stream or null".
    const localTile = screen.getByLabelText('Local video') as VideoWithStream;
    expect(localTile.tagName).toBe('VIDEO');
    expect(localTile.srcObject).toBe(stream);

    // The LIVE title is the ROOM ID: the mock title has no path into the
    // live page any more.
    const titleParagraphs = screen
      .getAllByText(ROOM_ID)
      .filter((element) => element.tagName === 'P');
    expect(titleParagraphs.length).toBeGreaterThan(0);
    expect(titleParagraphs[0]?.textContent).toBe(ROOM_ID);
    emitMarker('LIVE_TITLE_ROOM_ID');

    // No phantom peer, no sharing badge, no shared-screen surface: the
    // sharing branch renders only with a REAL remote stream, and there is
    // none.
    expect(screen.queryByLabelText('Alice Chen video')).toBeNull();
    expect(screen.queryByText('Sharing')).toBeNull();
    expect(screen.queryByLabelText('Shared participants')).toBeNull();
    expect(screen.queryByText(/shared screen content/)).toBeNull();
    emitMarker('LIVE_SHARING_ABSENT');
  });
});
