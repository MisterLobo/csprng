/**
 * The LIVE conference room WITHOUT a device stream (TKT-207o).
 *
 * The no-device case is a SEPARATE, INJECTED case: the camera is blocked,
 * so the lobby never acquires a stream and the local participant carries
 * NO media at all. The page must then render the VideoTile avatar
 * fallback — NEVER a fabricated frame, and never a `<video>` element
 * carrying an invented stream.
 *
 * This is the CONFERENCE twin of the session room's no-device spec
 * (`apps/web/src/app/session/room-no-device-stream.spec.tsx`), and it
 * exists because the conference page's own claim — "a `null` stream
 * renders the `VideoTile` avatar fallback — never a mock frame" — had
 * NO behavioural witness on this side: the mutant
 * `stream: pendingLocalStreamRef.current ?? (<fabricated>)` left the whole
 * conference suite green.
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
 *    REJECTS — the camera is blocked — because jsdom 26.1.0 has NO
 *    `MediaStream` constructor, NO `navigator.mediaDevices` and NO
 *    `srcObject` IDL property.
 *
 * The spec NEVER assigns `srcObject`: the attach is the production
 * `VideoTile`'s own effect, so a spec-made assignment could not tell a
 * page that carries nothing forward from one that fabricates a frame.
 */

import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { types } from 'mediasoup-client';
import ConferenceRoomPage, { type ConferenceRoomDeps } from './[roomId]/page';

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

const STUB_ROUTER_ID = 'router-stub-conf-nodev-1';
const STUB_TICKET = 'ticket-stub-conf-nodev-1';
const ROOM_ID = 'room-xyz';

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

/**
 * The stub world (TKT-207o): the socket, the device and the crypto
 * backend. NO `mockParticipants`, NO `mockRoom` and NO `mockMessages` —
 * those three absences ARE the live path under test.
 */
function makeWorld(): ConferenceRoomDeps {
  const connector: SignalingConnector = () => new StubSocket();
  const device = new StubDevice();
  return {
    signalingConnector: connector,
    deviceFactory: () => device,
    backendLoader: async () => makeStubBackend(),
    sessionId: 'conference-no-device-spec-1',
  };
}

/* -------------------------- the device seam ------------------------ */

/**
 * Install the `navigator.mediaDevices` seam jsdom lacks. The page probes
 * `navigator.mediaDevices` for the lobby preview AND acquires the device
 * stream at join, so without the seam the device-stream case could not be
 * exercised at all.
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

describe('the live conference room without a device stream (TKT-207o)', () => {
  it('renders one tile with no video element and no fabricated stream', async () => {
    // The camera is blocked: the lobby's own probe rejects, so the page
    // falls to the denied prompt and nothing is ever acquired.
    installMediaDevices(async () => {
      throw new Error('stub: camera blocked');
    });
    const deps = makeWorld();
    render(<ConferenceRoomPage params={{ roomId: ROOM_ID }} deps={deps} />);

    // The lobby reached the denied state — the probe never acquired.
    await waitFor(() => {
      expect(screen.getByText('Camera and mic are blocked')).toBeTruthy();
    });

    // The watch-and-listen control. The page's handler sets
    // `skipMediaRef`, so the join SKIPS its own acquisition (a rejecting
    // JOIN-time acquisition would take the page's `media-failed` branch and
    // render NO tile at all) and `pendingLocalStreamRef.current` stays null.
    fireEvent.click(
      screen.getByRole('button', { name: 'Continue without camera' }),
    );

    fireEvent.click(screen.getByRole('button', { name: 'Join' }));
    await waitFor(() => {
      expect(screen.getByText('You are in the conference')).toBeTruthy();
    });

    // ① THE LOAD-BEARING PIN: NO `<video>` element is rendered at all. A
    // fabricated non-null stream makes `VideoTile` render the `<video>`
    // element (`VideoTile.tsx:53` and `:65-73`), so this absence is what
    // kills the `?? (<fabricated>)` mutant.
    expect(document.querySelector('video')).toBeNull();

    // ② ONE real participant ⇒ EXACTLY ONE tile, and it is the local one.
    // The count is measured by the per-tile hook, not by the count hook.
    const tiles = document.querySelectorAll('[data-participant-id]');
    expect(tiles).toHaveLength(1);
    const tile = tiles[0];
    expect(tile?.getAttribute('data-participant-id')).toBe('local');

    // ③ VACUOUS — RECORDED, NOT THE DETECTOR: the tile is the grid's `<li>`
    // wrapper, and `VideoTile` assigns `srcObject` to its own `<video>`
    // element only (`VideoTile.tsx:50`), so this read can never fail. It is
    // kept because the sibling's F-1 finding showed how a vacuous read can
    // be mistaken for a witness; it must NOT be cited as the detector.
    expect(
      ((tile as unknown as { srcObject: unknown } | undefined)?.srcObject ??
        null) as unknown,
    ).toBeNull();

    // ④ The marker is printed AFTER the assertions, and its literal is kept
    // OUT of the test name — the marker censuses count the PRINTED lines.
    console.log('CONF_NO_VIDEO_NO_STREAM');
  });
});
