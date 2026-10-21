/**
 * Conference call-screen slice specs (TKT-207h Slice C, 2026-10-16).
 *
 * Venue-free: the signaling socket, the Device factory, and the crypto
 * backend are injected stubs through the page's `deps` seams (the 207e
 * `DeviceFactory` / `SignalingConnector` injectables) — no server, no venue,
 * no browser RTC stack. The join/leave markers are printed AND asserted
 * (fail-closed): a silently-skipped flow leaves the tiles/labels empty and
 * the literal absent from the output, so the AC11 bar cannot pass vacuously.
 *
 * Shared `@/components/call/*` chrome (Slice A) renders for real — the
 * suite integrates against it, including the I6 chat-unavailable shell.
 *
 * TKT-207o: this suite IS the mock-conformance surface, and the mock world
 * is now INJECTED through that same `deps` seam — `mockParticipants` +
 * `mockRoom` + `mockMessages` — instead of being baked into the page. The
 * page's LIVE path renders the REAL participant set only; this suite
 * supplies the seeded world itself. The test COUNT is unchanged.
 */

import { render, screen, waitFor, fireEvent } from '@testing-library/react';
import type { types } from 'mediasoup-client';
import ConferenceRoomPage, {
  type ConferenceRoomDeps,
  type MockMessage,
} from './[roomId]/page';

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

const STUB_ROUTER_ID = 'router-stub-conf-1';
const STUB_URL = 'wss://signal.stub/rtc';
const STUB_TICKET = 'ticket-stub-conf-1';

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

/**
 * The fabricated stream for the INJECTED mock world (TKT-207o). jsdom has
 * no `MediaStream` constructor, so a mock participant carries a plain
 * object. The local mock entry MUST carry a NON-NULL stream: a null
 * stream renders the VideoTile avatar fallback, so the tile accessor
 * would return a div instead of a video element.
 */
function makeFakeStream(): MediaStream {
  return {
    getTracks: () => [{ stop: () => undefined }],
  } as unknown as MediaStream;
}

/**
 * The INJECTED mock world (TKT-207o) — the seeded participant list, the
 * seeded room and the seeded conversation. These live HERE, in the
 * mock-conformance surface, and not in the page: the page's live path
 * renders the REAL participant set only.
 *
 * The local entry (`id: 'local'`) is the LOCALITY RULE's id — the grid
 * decides the variant by the id alone.
 */
const MOCK_PARTICIPANTS = [
  { id: 'sarah', name: 'Sarah Chen' },
  { id: 'local', name: 'You' },
  { id: 'john', name: 'John Davis' },
  { id: 'maria', name: 'Maria Kim' },
  { id: 'alex', name: 'Alex Lee' },
  { id: 'priya', name: 'Priya Patel' },
  { id: 'tom', name: 'Tom Wilson' },
];

const MOCK_MESSAGES: MockMessage[] = [
  {
    id: 'm1',
    kind: 'system',
    author: '',
    time: '',
    text: 'Sarah Chen started the conference',
  },
  {
    id: 'm2',
    kind: 'user',
    author: 'Maria Kim',
    time: '10:42 AM',
    text: "Great turnout today everyone! Let's dive into the agenda.",
  },
  {
    id: 'm3',
    kind: 'user',
    author: 'Priya Patel',
    time: '10:43 AM',
    text: 'Should we start with the Q4 roadmap or budget discussion?',
  },
  {
    id: 'm4',
    kind: 'user',
    author: 'John Davis',
    time: '10:43 AM',
    text: 'Roadmap first - need to align on priorities before we discuss budget',
  },
  {
    id: 'm5',
    kind: 'system',
    author: '',
    time: '',
    text: 'Alex Lee joined the conference',
  },
  {
    id: 'm6',
    kind: 'user',
    author: 'Alex Lee',
    time: '10:44 AM',
    text: 'Agreed with John. Roadmap alignment is critical this quarter.',
  },
  {
    id: 'm7',
    kind: 'user',
    author: 'Tom Wilson',
    time: '10:45 AM',
    text: "I've shared the Q4 roadmap doc in the shared drive. Let's reference that.",
  },
];

interface StubWorld {
  deps: ConferenceRoomDeps;
  sockets: StubSocket[];
  seenConnects: { url: string; options?: Record<string, unknown> }[];
  device: StubDevice;
}

function makeWorld(): StubWorld {
  const sockets: StubSocket[] = [];
  const seenConnects: StubWorld['seenConnects'] = [];
  const device = new StubDevice();
  const connector: SignalingConnector = (url, options) => {
    seenConnects.push({ url, options });
    const socket = new StubSocket();
    sockets.push(socket);
    return socket;
  };
  const deps: ConferenceRoomDeps = {
    signalingConnector: connector,
    deviceFactory: () => device,
    backendLoader: async () => makeStubBackend(),
    sessionId: 'callscreen-spec-1',
    // The INJECTED mock world (TKT-207o): the page's live path renders
    // the real participant set only, so this mock-conformance surface
    // supplies the seeded participants, the seeded room and the seeded
    // conversation itself.
    mockParticipants: MOCK_PARTICIPANTS.map((participant) => ({
      id: participant.id,
      name: participant.name,
      stream: makeFakeStream(),
    })),
    mockRoom: {
      title: 'Q4 Planning Session',
      remoteName: 'Sarah Chen',
    },
    mockMessages: MOCK_MESSAGES,
  };
  return { deps, sockets, seenConnects, device };
}

/**
 * Capture console.log AND pass it through, so the AC11 literals reach the
 * suite output (the pass bar greps it) while the spec still asserts them.
 */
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

function remoteTile(name: string): HTMLVideoElement & { srcObject: unknown } {
  return screen.getByLabelText(`${name} video`) as HTMLVideoElement & {
    srcObject: unknown;
  };
}

/** Click Join (no paste step — TKT-207j) and wait for the join to land. */
async function driveJoin(): Promise<void> {
  expect(screen.getByRole('button', { name: 'Join' })).toHaveProperty(
    'disabled',
    false,
  );
  fireEvent.click(screen.getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(screen.getByText('You are in the conference')).toBeTruthy();
  });
}

describe('conference call screen (TKT-207h Slice C)', () => {
  it('lobby previews devices with pickers, meter, and a gated Join', () => {
    const { deps } = makeWorld();
    render(<ConferenceRoomPage deps={deps} />);

    expect(screen.getByText('Check your devices')).toBeTruthy();
    expect(screen.getByLabelText('Camera preview')).toBeTruthy();
    expect(screen.getByLabelText('Microphone')).toBeTruthy();
    expect(screen.getByLabelText('Camera')).toBeTruthy();
    expect(screen.getByText(/Mic level:/)).toBeTruthy();
    // Credentialless join (TKT-207j): no ticket input, no paste prompt.
    expect(screen.queryByLabelText('Join ticket')).toBeNull();
    // The Join gate is the signaling URL alone.
    expect(screen.getByRole('button', { name: 'Join' })).toHaveProperty(
      'disabled',
      false,
    );
    expect(screen.getByText('Back')).toBeTruthy();
  });

  it('join wires Device/Transport/E2EE, renders tiles + status, prints CALLSCREEN_JOIN_WIRED', async () => {
    const { deps, sockets, seenConnects, device } = makeWorld();
    render(<ConferenceRoomPage deps={deps} />);

    await driveJoin();

    // Status labels populated from the live join.
    expect(screen.getByText(`router_id: ${STUB_ROUTER_ID}`)).toBeTruthy();
    expect(screen.getByText('connection_state: connected')).toBeTruthy();
    expect(screen.getByText('rtp_counters: in=6 out=1')).toBeTruthy();

    // Local tile muted + attached; remote tiles attached.
    expect(localTile().srcObject).not.toBeNull();
    expect(localTile().muted).toBe(true);
    expect(remoteTile('Sarah Chen').srcObject).not.toBeNull();
    expect(remoteTile('John Davis').srcObject).not.toBeNull();

    // Mock-conformant chrome around the media.
    expect(screen.getByText('Live')).toBeTruthy();
    expect(screen.getByLabelText('Leave')).toBeTruthy();
    expect(screen.getByLabelText('Send message')).toBeTruthy();
    const chatLog = screen.getByRole('log');
    expect(chatLog.textContent).toContain('Sarah Chen started the conference');
    expect(chatLog.textContent).toContain('Alex Lee joined the conference');
    expect(
      screen.getByText('Chat history is unavailable in this build.'),
    ).toBeTruthy();

    // Signaling socket opened with the signaling URL and an auth CALLBACK
    // (TKT-207j): it mints a fresh ticket on every connection attempt.
    expect(seenConnects).toHaveLength(1);
    expect(seenConnects[0]?.url).toBe(STUB_URL);
    const auth = (seenConnects[0]?.options as { auth?: unknown } | undefined)
      ?.auth;
    expect(typeof auth).toBe('function');
    const minted = await new Promise<{ ticket?: string }>((resolve) => {
      (auth as (cb: (data: { ticket?: string }) => void) => void)(resolve);
    });
    expect(minted.ticket).toBe(STUB_TICKET);

    // Device loaded against the server-supplied router capabilities.
    expect(device.loaded).toBe(true);
    expect(device.seenCaps).toBe(EMPTY_CAPS);

    // Both transports ran the DTLS-connect lifecycle (send + recv).
    const socket = sockets[0];
    expect(socket).toBeDefined();
    const connects = (socket?.emitted ?? []).filter(
      (e) => e.event === 'transport-connect',
    );
    expect(connects).toHaveLength(2);

    // Marker printed AND asserted — never vacuous.
    expect(seenLogs).toContainEqual(['CALLSCREEN_JOIN_WIRED']);
    emitMarker('CALLSCREEN_JOIN_WIRED');
  });

  it('leave zeroizes, clears tiles, lands on ended, prints CALLSCREEN_LEAVE_CLEARS_TILES', async () => {
    const { deps, sockets } = makeWorld();
    render(<ConferenceRoomPage deps={deps} />);

    await driveJoin();
    expect(localTile().srcObject).not.toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'Leave' }));

    await waitFor(() => {
      expect(screen.getByText('Q4 Planning Session — Call ended')).toBeTruthy();
    });
    // Tile streams cleared with the session (ended view holds no media).
    expect(screen.queryByLabelText('Local video')).toBeNull();
    expect(screen.queryByLabelText('Sarah Chen video')).toBeNull();
    expect(sockets[0]?.closeCalls).toBe(1);

    // Rejoin discipline: a consumed ticket is not terminal (TKT-207j) —
    // the next attempt mints a fresh one.
    const rejoin = screen.getByRole('button', { name: 'Rejoin' });
    expect(rejoin).toHaveProperty('disabled', false);
    expect(screen.getByText('Ask the host for a new link')).toBeTruthy();
    expect(screen.getByText('Back to list')).toBeTruthy();

    // Marker printed AND asserted — never vacuous.
    expect(seenLogs).toContainEqual(['CALLSCREEN_LEAVE_CLEARS_TILES']);
    emitMarker('CALLSCREEN_LEAVE_CLEARS_TILES');
  });
});
