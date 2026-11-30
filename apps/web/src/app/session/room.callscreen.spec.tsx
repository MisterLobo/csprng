/**
 * Callscreen slice specs (TKT-207h Slice B, 2026-10-16).
 *
 * Venue-free: socket/device/backend are injected stubs through the
 * `CallScreen` deps seam (the 207e `DeviceFactory` / `SignalingConnector`
 * injectables) — no server, no venue, no browser RTC stack. The shared
 * `@/components/call/*` chrome is the REAL Slice A lane output (landed in
 * the parallel lane), rendered unmocked so this suite proves the
 * integration: VideoTile attach + tile aria-labels, the ControlsBar
 * `End call` control, CallBanner copy, DevicePicker rows. Markers are
 * printed AND asserted (fail-closed): a skipped flow leaves tiles/labels
 * empty and the literal absent from the output.
 *
 * TKT-207n: the mock world (the seeded peer and the mock room) is now
 * INJECTED through that same deps seam — `mockParticipants` + `mockRoom` —
 * instead of being baked into the page. The page's LIVE path renders the
 * REAL participant set only; this suite is the mock-conformance surface,
 * so it supplies the mock world itself. The test COUNT is unchanged.
 */

import {
  act,
  render,
  screen,
  waitFor,
  fireEvent,
} from '@testing-library/react';
import type { types } from 'mediasoup-client';
import { CallScreen, type CallScreenDeps } from './[roomId]/page';

jest.mock('@/lib/rtc/config', () => ({
  SIGNAL_URL: 'wss://signal.stub/rtc',
}));
import { isZeroed } from '@/lib/rtc/types';
import type { DeviceLike } from '@/lib/rtc/device';
import type { CryptoBackend } from '@/lib/crk/wasm-crypto';
import type { EphemeralSession } from '@/lib/rtc/e2ee';
import type {
  SignalingAck,
  SignalingConnector,
  SignalingSocket,
} from '@/lib/rtc/transport';

const STUB_ROUTER_ID = 'router-stub-1';
const STUB_URL = 'wss://signal.stub/rtc';
const STUB_TICKET = 'ticket-stub-1';
const STUB_ROOM_ID = 'alice-chen-1-1';

const EMPTY_CAPS = {
  codecs: [],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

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

  drop(): void {
    this.connected = false;
    for (const listener of this.listeners.get('disconnect') ?? []) {
      listener();
    }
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
 * The fabricated stream for the INJECTED mock world (TKT-207n). jsdom has
 * no `MediaStream` constructor, so the mock participant carries a plain
 * object. The local mock entry MUST carry a NON-NULL stream: a null
 * stream renders the VideoTile avatar fallback, so the tile accessor
 * would return a div instead of a video element.
 */
function makeFakeStream(): MediaStream {
  return {
    getTracks: () => [{ stop: () => undefined }],
  } as unknown as MediaStream;
}

interface StubWorld {
  deps: CallScreenDeps;
  sockets: StubSocket[];
  seenConnects: { url: string; options?: Record<string, unknown> }[];
  device: StubDevice;
  sessions: EphemeralSession[];
}

function makeWorld(overrides?: Partial<CallScreenDeps>): StubWorld {
  const sockets: StubSocket[] = [];
  const seenConnects: StubWorld['seenConnects'] = [];
  const sessions: EphemeralSession[] = [];
  const device = new StubDevice();
  const connector: SignalingConnector = (url, options) => {
    seenConnects.push({ url, options });
    const socket = new StubSocket();
    sockets.push(socket);
    return socket;
  };
  const deps: CallScreenDeps = {
    signalingConnector: connector,
    deviceFactory: () => device,
    backendLoader: async () => makeStubBackend(),
    sessionId: 'callscreen-spec-1',
    onSessionCreated: (session) => {
      sessions.push(session);
    },
    // The INJECTED mock world (TKT-207n): the page's live path renders
    // the real participant set only, so this mock-conformance surface
    // supplies the seeded peer and the mock room itself.
    mockParticipants: [
      { id: 'local', name: 'You', stream: makeFakeStream() },
      { id: 'remote-alice', name: 'Alice Chen', stream: makeFakeStream() },
    ],
    mockRoom: {
      title: 'Alice Chen — 1:1 Session',
      remoteName: 'Alice Chen',
    },
    ...overrides,
  };
  return { deps, sockets, seenConnects, device, sessions };
}

let seenLogs: unknown[][] = [];
let logSpy: jest.SpyInstance | null = null;

/**
 * The `/mint` stub (TKT-207j): the page no longer takes a pasted ticket —
 * it mints a fresh one per connection attempt, so the fetch is stubbed
 * here instead of the paste fill.
 */
const originalFetch = globalThis.fetch;
let fetchMock: jest.Mock;

beforeEach(() => {
  seenLogs = [];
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
  const original = console.log;
  logSpy = jest
    .spyOn(console, 'log')
    .mockImplementation((...args: unknown[]) => {
      seenLogs.push(args);
      (original as (...a: unknown[]) => void)(...args);
    });
});

afterEach(() => {
  logSpy?.mockRestore();
  logSpy = null;
  globalThis.fetch = originalFetch;
});

/**
 * Mirror the marker to the real process stdout. Jest buffers/swallows
 * console output on multi-suite runs, so the AC11 bar (which greps stdout)
 * needs a channel that bypasses jest's console sandbox. The in-test
 * `seenLogs` assertion above stays the fail-closed proof; this emit runs
 * only AFTER it passes (assert-then-print).
 */
function emitMarker(marker: string): void {
  process.stdout.write(`${marker}\n`);
}

function localTile(): HTMLVideoElement & { srcObject: unknown } {
  return screen.getByLabelText('Local video') as HTMLVideoElement & {
    srcObject: unknown;
  };
}

function remoteTile(): HTMLVideoElement & { srcObject: unknown } {
  return screen.getByLabelText('Alice Chen video') as HTMLVideoElement & {
    srcObject: unknown;
  };
}

async function driveJoin(): Promise<void> {
  // No paste step: the page mints its own ticket on the attempt.
  fireEvent.click(screen.getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(screen.getByText(`router_id: ${STUB_ROUTER_ID}`)).toBeTruthy();
  });
}

describe('callscreen session room (TKT-207h Slice B)', () => {
  it('lobby shows device check, pickers, and a gated Join', () => {
    const { deps } = makeWorld();
    render(<CallScreen roomId={STUB_ROOM_ID} preview deps={deps} />);

    expect(screen.getByText('Check your devices')).toBeTruthy();
    // Slice A kind-driven pickers render their own labeled rows.
    expect(screen.getByLabelText('Microphone')).toBeTruthy();
    expect(screen.getByLabelText('Camera')).toBeTruthy();
    // Speaker row is omitted (not disabled) where setSinkId is absent.
    expect(screen.queryByLabelText('Speaker')).toBeNull();
    // Credentialless join (TKT-207j): no ticket input, no paste prompt.
    expect(screen.queryByLabelText('Join ticket')).toBeNull();
    expect(screen.queryByText(/Paste the invite ticket/)).toBeNull();
    expect(screen.getByLabelText('Display name')).toBeTruthy();
    // The gate is the signaling URL alone.
    const join = screen.getByRole('button', { name: 'Join' });
    expect(join.hasAttribute('disabled')).toBe(false);
    expect(screen.getByText('Back')).toBeTruthy();
  });

  it('join wires Device/Transport/E2EE, renders tiles + status, prints CALLSCREEN_JOIN_WIRED', async () => {
    const { deps, sockets, seenConnects, device } = makeWorld();
    render(<CallScreen roomId={STUB_ROOM_ID} preview deps={deps} />);

    await driveJoin();

    expect(screen.getByText('connection_state: connected')).toBeTruthy();
    expect(screen.getByText('rtp_counters: in=1 out=1')).toBeTruthy();
    // Slice A VideoTile attaches the streams to labeled video elements.
    expect(localTile().srcObject).not.toBeNull();
    expect(remoteTile().srcObject).not.toBeNull();
    expect(localTile().muted).toBe(true);
    // Slice A ControlsBar owns the mock-verbatim end control.
    expect(screen.getByLabelText('End call')).toBeTruthy();

    expect(seenConnects).toHaveLength(1);
    expect(seenConnects[0]?.url).toBe(STUB_URL);
    // The socket opens with an auth CALLBACK (TKT-207j): it mints a fresh
    // ticket on every connection attempt, so a consumed `jti` is never
    // replayed.
    const auth = (seenConnects[0]?.options as { auth?: unknown } | undefined)
      ?.auth;
    expect(typeof auth).toBe('function');
    const minted = await new Promise<{ ticket?: string }>((resolve) => {
      (auth as (cb: (data: { ticket?: string }) => void) => void)(resolve);
    });
    expect(minted.ticket).toBe(STUB_TICKET);

    expect(device.loaded).toBe(true);
    expect(device.seenCaps).toBe(EMPTY_CAPS);

    const socket = sockets[0];
    expect(socket).toBeDefined();
    const connects = (socket?.emitted ?? []).filter(
      (e) => e.event === 'transport-connect',
    );
    expect(connects).toHaveLength(2);

    expect(seenLogs).toContainEqual(['CALLSCREEN_JOIN_WIRED']);
    emitMarker('CALLSCREEN_JOIN_WIRED');
  });

  it('leave closes transports, zeroizes the key, clears tiles, prints CALLSCREEN_LEAVE_CLEARS_TILES', async () => {
    const { deps, sockets, sessions } = makeWorld();
    render(<CallScreen roomId={STUB_ROOM_ID} preview deps={deps} />);

    await driveJoin();
    expect(localTile().srcObject).not.toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'End call' }));

    await waitFor(() => {
      expect(
        screen.getByText('Alice Chen — 1:1 Session — Call ended'),
      ).toBeTruthy();
    });
    expect(sessions).toHaveLength(1);
    const session = sessions[0];
    expect(session).toBeDefined();
    expect(session?.disposed).toBe(true);
    expect(isZeroed(session?.mediaKey ?? new Uint8Array())).toBe(true);
    expect(sockets[0]?.closeCalls).toBe(1);

    // Tiles unmount with cleared streams; ended state owns the summary.
    expect(screen.queryByLabelText('Local video')).toBeNull();
    expect(screen.queryByLabelText('Alice Chen video')).toBeNull();
    expect(screen.getByText('Duration 00:00:00')).toBeTruthy();
    const rejoin = screen.getByRole('button', { name: 'Rejoin' });
    // A consumed ticket is not terminal (TKT-207j): Rejoin mints a fresh one.
    expect(rejoin.hasAttribute('disabled')).toBe(false);
    expect(screen.getByText('Ask the host for a new link')).toBeTruthy();

    expect(seenLogs).toContainEqual(['CALLSCREEN_LEAVE_CLEARS_TILES']);
    emitMarker('CALLSCREEN_LEAVE_CLEARS_TILES');
  });

  it('transport drop shows Reconnecting and degrades to Rejoin', async () => {
    const { deps, sockets } = makeWorld({
      reconnectDelays: [150],
      reconnectDegradeMs: 800,
    });
    render(<CallScreen roomId={STUB_ROOM_ID} preview deps={deps} />);

    await driveJoin();
    act(() => {
      sockets[0]?.drop();
    });

    await waitFor(() => {
      expect(
        screen.getByText("Reconnecting… you'll rejoin automatically"),
      ).toBeTruthy();
    });
    // Leave stays live while reconnecting.
    expect(screen.getByRole('button', { name: 'Leave' })).toBeTruthy();

    await waitFor(() => {
      expect(
        screen.getByText('Connection lost. Rejoin to continue.'),
      ).toBeTruthy();
    });
    expect(screen.getByRole('button', { name: 'Rejoin' })).toBeTruthy();
  });
});
