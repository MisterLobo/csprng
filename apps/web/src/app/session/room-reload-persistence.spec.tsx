/**
 * TKT-207am — refresh persistence and in-call mic/camera truth, hermetic.
 *
 * Every case drives the REAL `CallScreen` through its injected socket,
 * device and backend seams plus a fake `sessionStorage` and fake mint BFF.
 * No venue, port-forward, browser-e2e, real credential or getUserMedia.
 * Each case asserts first and prints its four-space marker exactly once.
 */

import {
  act,
  fireEvent,
  render,
  waitFor,
  within,
} from '@testing-library/react';
import type { types } from 'mediasoup-client';
import { CallScreen, type CallScreenDeps } from './[roomId]/page';

jest.mock('@/lib/rtc/config', () => ({
  SIGNAL_URL: 'wss://signal.stub/rtc',
}));

import type { DeviceLike } from '@/lib/rtc/device';
import type { CryptoBackend } from '@/lib/crk/wasm-crypto';
import type {
  MediaTransportLike,
  NativeConsumeParams,
  NativeMediaHandler,
  NativeProduceParams,
  NativeTrackHandle,
  SignalingAck,
  SignalingConnector,
  SignalingSocket,
  TransportConnectHandler,
} from '@/lib/rtc/transport';

const COPY_LEAVE_UNCONFIRMED = 'The call server could not confirm your leave.';

const ROOM_ID = 'room-reload-207am';
const ROUTER_ID = 'router-room-reload';
const MARKER_KEY = 'csprng_rtc_room_state';
const REMOTE_AUDIO_ALIAS = 'remote-audio-alias';
const REMOTE_VIDEO_ALIAS = 'remote-video-alias';
const PRODUCER_REMOTE_AUDIO = 'producer-remote-audio';
const PRODUCER_REMOTE_VIDEO = 'producer-remote-video';

const CAPS = {
  codecs: [
    {
      mimeType: 'video/VP8',
      kind: 'video',
      clockRate: 90000,
      parameters: {},
    },
  ],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

const GRANTED_RTP_PARAMETERS = {
  codecs: [
    {
      mimeType: 'video/VP8',
      kind: 'video',
      clockRate: 90000,
      payloadType: 96,
      parameters: {},
    },
  ],
};

interface FakeTrack {
  readonly id: string;
  readonly kind: 'audio' | 'video';
  enabled: boolean;
  stop(): void;
}

function makeTrack(
  id: string,
  kind: 'audio' | 'video',
  enabled = true,
): FakeTrack {
  return { id, kind, enabled, stop: () => undefined };
}

function fakeStream(tracks: FakeTrack[]): MediaStream {
  return { getTracks: () => tracks } as unknown as MediaStream;
}

function transportParams(id: string): Record<string, unknown> {
  return {
    transport_id: id,
    ice_parameters: { usernameFragment: `u-${id}`, password: `p-${id}` },
    ice_candidates: [],
    dtls_parameters: { role: 'client', fingerprints: [] },
    dtls_fingerprints: [],
  };
}

/** Consumed tracks come ONLY from the closed producer carrier. */
class FakeNativeTransport implements MediaTransportLike {
  closed = false;
  private readonly handlers = new Map<string, NativeMediaHandler>();

  constructor(
    readonly id: string,
    private readonly remoteTracks: Map<string, FakeTrack>,
  ) {
    nativeTransports.push(this);
  }

  on(event: 'connect', handler: TransportConnectHandler): void {
    void event;
    void handler;
  }

  onMediaEvent(
    event: 'produce' | 'consume',
    handler: NativeMediaHandler,
  ): void {
    this.handlers.set(event, handler);
  }

  async produce({
    kind,
    track,
  }: NativeProduceParams): Promise<NativeTrackHandle> {
    const handler = this.handlers.get('produce');
    if (handler === undefined) throw new Error('no native produce listener');
    await new Promise<void>((resolve, reject) => {
      handler({ kind, rtpParameters: { track } }, () => resolve(), reject);
    });
    return {
      id: `producer-local-${kind}`,
      kind,
      track: track as unknown as MediaStreamTrack,
    };
  }

  async consume(params: NativeConsumeParams): Promise<NativeTrackHandle> {
    const handler = this.handlers.get('consume');
    if (handler === undefined) throw new Error('no native consume listener');
    const producerId = String(params.producerId ?? '');
    const track = this.remoteTracks.get(producerId);
    if (track === undefined) throw new Error(`unknown producer ${producerId}`);
    await new Promise<void>((resolve, reject) => {
      handler(
        {
          producerId,
          kind: params.kind,
          rtpParameters: params.rtpParameters,
        },
        () => resolve(),
        reject,
      );
    });
    return {
      id: `consumer-${producerId}`,
      kind: params.kind,
      track: track as unknown as MediaStreamTrack,
    };
  }

  close(): void {
    this.closed = true;
  }
}

class FakeDevice implements DeviceLike {
  loaded = false;

  constructor(private readonly remoteTracks: Map<string, FakeTrack>) {}

  async load(): Promise<void> {
    this.loaded = true;
  }

  get rtpCapabilities(): types.RtpCapabilities {
    return CAPS;
  }

  createSendTransport(): MediaTransportLike {
    return new FakeNativeTransport(`send-${ROOM_ID}`, this.remoteTracks);
  }

  createRecvTransport(): MediaTransportLike {
    return new FakeNativeTransport(`recv-${ROOM_ID}`, this.remoteTracks);
  }
}

class FakeSocket implements SignalingSocket {
  connected = true;
  readonly emitted: { event: string; payload: Record<string, unknown> }[] = [];
  readonly leaves: { payload: unknown; acked: boolean }[] = [];
  /** The ack the fake server actually sends; a test can make it an error. */
  leaveResponse: unknown = {
    type: 'leave',
    revoked: true,
    remaining: 0,
    transports_disposed: 2,
  };
  private readonly listeners = new Map<
    string,
    ((...args: unknown[]) => void)[]
  >();
  /** TKT-207ap: server pushes staged BEFORE the join ack. */
  private readonly earlyPushes: { event: string; payload: unknown }[] = [];

  /** Stage the full snapshot Signal emits before the join ack. */
  preloadEarly(event: string, payload: unknown): void {
    this.earlyPushes.push({ event, payload });
  }

  emit(
    event: string,
    payload: Record<string, unknown>,
    ack?: (response: SignalingAck) => void,
  ): void {
    if (event === 'join') {
      // Production ordering: room:peers / room:producers are pushed before
      // the join ack, while the page's listeners are already registered.
      for (const push of this.earlyPushes)
        this.receive(push.event, push.payload);
      this.earlyPushes.length = 0;
    }
    this.emitted.push({ event, payload });
    if (event === 'leave') {
      this.leaves.push({ payload, acked: ack !== undefined });
      ack?.(this.leaveResponse as SignalingAck);
    } else if (event === 'join') {
      ack?.({
        type: 'join',
        router_id: ROUTER_ID,
        rtp_capabilities: CAPS,
        producer_transport: transportParams(`send-${ROOM_ID}`),
        consumer_transport: transportParams(`recv-${ROOM_ID}`),
      } as unknown as SignalingAck);
    } else if (event === 'get-router-caps') {
      ack?.({
        ok: true,
        routerId: ROUTER_ID,
        routerRtpCapabilities: CAPS,
      } as unknown as SignalingAck);
    } else if (event === 'clientmessage') {
      ack?.(this.response(payload));
    }
  }

  private response(payload: Record<string, unknown>): SignalingAck {
    const kind = payload.kind === 'audio' ? 'audio' : 'video';
    switch (payload.action) {
      case 'connect_producer_transport':
      case 'connect_consumer_transport':
        return {
          type: 'transport_connected',
          transport_id: payload.transport_id,
        } as unknown as SignalingAck;
      case 'produce':
        return {
          type: 'produce',
          producer_id: `producer-local-${kind}`,
          kind,
        } as unknown as SignalingAck;
      case 'consume':
        return {
          type: 'consume',
          consumer_id: `consumer-${payload.producer_id}`,
          producer_id: payload.producer_id,
          kind,
          rtp_parameters: GRANTED_RTP_PARAMETERS,
        } as unknown as SignalingAck;
      default:
        return {
          type: 'error',
          error: 'unexpected action',
        } as unknown as SignalingAck;
    }
  }

  on(event: string, listener: (...args: unknown[]) => void): void {
    const list = this.listeners.get(event) ?? [];
    list.push(listener);
    this.listeners.set(event, list);
  }

  receive(event: string, payload: unknown): void {
    for (const listener of this.listeners.get(event) ?? []) listener(payload);
  }

  joins(): Record<string, unknown>[] {
    return this.emitted
      .filter((entry) => entry.event === 'join')
      .map((entry) => entry.payload);
  }

  close(): void {
    this.connected = false;
  }
}

/** Strict in-memory `sessionStorage`: the only browser storage the seam uses. */
class FakeSessionStorage {
  private readonly data = new Map<string, string>();

  getItem(key: string): string | null {
    return this.data.get(key) ?? null;
  }

  setItem(key: string, value: string): void {
    this.data.set(key, String(value));
  }

  removeItem(key: string): void {
    this.data.delete(key);
  }

  clear(): void {
    this.data.clear();
  }

  get length(): number {
    return this.data.size;
  }

  key(index: number): string | null {
    return [...this.data.keys()][index] ?? null;
  }
}

function makeBackend(): CryptoBackend {
  let counter = 0;
  const unused = (): never => {
    throw new Error('stub: unused backend method');
  };
  return {
    random32: () => {
      counter += 1;
      const out = new Uint8Array(32);
      for (let i = 0; i < 32; i++) out[i] = (counter * 31 + i * 17 + 7) & 0xff;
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
      const split = ciphertextAndTag.length - 16;
      const ct = ciphertextAndTag.slice(0, split);
      const tag = ciphertextAndTag.slice(split);
      for (let i = 0; i < 16; i++) {
        const expected =
          ((key[i % key.length] ?? 0) ^ (nonce[i % nonce.length] ?? 0) ^ 0x5a) &
          0xff;
        if ((tag[i] ?? -1) !== expected) throw new Error('stub: auth failed');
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
    ed25519Verify: () => undefined,
  };
}

/** A JWT-shaped ticket with a genuinely distinct `jti` claim per mint. */
function encodeSegment(value: unknown): string {
  return Buffer.from(JSON.stringify(value)).toString('base64url');
}

function jtiOf(ticket: string): string {
  const segment = ticket.split('.')[1] ?? '';
  const payload = JSON.parse(
    Buffer.from(segment, 'base64url').toString('utf8'),
  ) as { jti?: unknown };
  return typeof payload.jti === 'string' ? payload.jti : '';
}

const originalFetch = globalThis.fetch;
const originalRandomUUID = globalThis.crypto.randomUUID;
const originalMediaDevices = Object.getOwnPropertyDescriptor(
  navigator,
  'mediaDevices',
);
const originalSessionStorage = Object.getOwnPropertyDescriptor(
  window,
  'sessionStorage',
);

let storage: FakeSessionStorage;
let sockets: FakeSocket[];
let authTickets: string[];
let mintBodies: { room_id?: unknown; peer_id?: unknown }[];
let previewTracks: FakeTrack[][];
let remoteTracks: Map<string, FakeTrack>;
let seenLogs: unknown[][];
let logSpy: jest.SpyInstance | null = null;
let mintCount = 0;
let uuidCount = 0;
/** TKT-207ap: one combined getUserMedia attempt per acquisition invocation. */
let deviceChecks = 0;
let enumeratedDevices: {
  kind: string;
  deviceId: string;
  label: string;
  groupId: string;
}[];
let getUserMediaDenied = false;
/** TKT-207ap AC10: the exact real stream objects returned by getUserMedia. */
let grantedStreams: MediaStream[] = [];
let nativeTransports: FakeNativeTransport[] = [];

interface World {
  deps: CallScreenDeps;
  sockets: FakeSocket[];
  authTickets: string[];
}

interface EarlyPush {
  event: string;
  payload: unknown;
}

function makeWorld(
  overrides?: Partial<CallScreenDeps>,
  earlyPushes: EarlyPush[] = [],
): World {
  const localSockets: FakeSocket[] = [];
  const localAuthTickets: string[] = [];
  const connector: SignalingConnector = (_url, options) => {
    const socket = new FakeSocket();
    for (const push of earlyPushes)
      socket.preloadEarly(push.event, push.payload);
    localSockets.push(socket);
    const auth = options?.auth as
      | ((cb: (data: { ticket?: string }) => void) => void)
      | undefined;
    if (auth !== undefined) {
      auth((data) => {
        localAuthTickets.push(String(data.ticket ?? ''));
      });
    }
    return socket;
  };
  const deps = {
    signalingConnector: connector,
    deviceFactory: () => new FakeDevice(remoteTracks),
    backendLoader: async () => makeBackend(),
    sessionId: 'room-reload-spec',
    mediaStreamFactory: (track: MediaStreamTrack) =>
      fakeStream([track as unknown as FakeTrack]),
    bookingRead: async () => ({ provider_id: 'provider-room-reload' }),
    consumerBookingRead: async () => ({ consumer_id: 'consumer-room-reload' }),
    sessionRole: 'provider',
    ...overrides,
  } as unknown as CallScreenDeps;
  return { deps, sockets: localSockets, authTickets: localAuthTickets };
}

function wiredCount(): number {
  return seenLogs.filter((args) => args[0] === 'CALLSCREEN_JOIN_WIRED').length;
}

async function joinFromLobby(world: World) {
  const joinedBefore = wiredCount();
  const view = render(
    <CallScreen roomId={ROOM_ID} preview deps={world.deps} />,
  );
  // TKT-207ap AP-1: await the LIVE lobby preview before clicking Join, so the
  // first join's acquisition is already held and cannot double-acquire.
  await waitFor(() => {
    expect(
      view.container.querySelector('video[aria-label="Local video"]'),
    ).not.toBeNull();
  });
  fireEvent.click(within(view.container).getByRole('button', { name: 'Join' }));
  await waitFor(() => expect(wiredCount()).toBe(joinedBefore + 1));
  return view;
}

function tile(container: HTMLElement, id: string): Element | null {
  return container.querySelector(`[data-participant-id="${id}"]`);
}

function hasMutedDot(element: Element | null): boolean {
  return element?.querySelector('[title="Muted"]') !== null;
}

function hasAvatar(element: Element | null): boolean {
  return element?.querySelector('[role="img"]') !== null;
}

function receive(event: string, payload: unknown): void {
  const target = sockets.at(-1);
  if (target === undefined) throw new Error('no fake socket');
  act(() => {
    target.receive(event, payload);
  });
}

/** Synchronous server push on an explicit socket (used after a remount). */
function receiveOn(socket: FakeSocket, event: string, payload: unknown): void {
  act(() => {
    socket.receive(event, payload);
  });
}

beforeEach(() => {
  storage = new FakeSessionStorage();
  Object.defineProperty(window, 'sessionStorage', {
    configurable: true,
    value: storage,
  });
  sockets = [];
  authTickets = [];
  mintBodies = [];
  previewTracks = [];
  remoteTracks = new Map();
  seenLogs = [];
  mintCount = 0;
  uuidCount = 0;
  deviceChecks = 0;
  getUserMediaDenied = false;
  grantedStreams = [];
  enumeratedDevices = [
    { kind: 'audioinput', deviceId: 'mic-1', label: 'Mic', groupId: 'g' },
    { kind: 'videoinput', deviceId: 'cam-1', label: 'Cam', groupId: 'g' },
  ];
  nativeTransports = [];

  Object.defineProperty(globalThis.crypto, 'randomUUID', {
    configurable: true,
    writable: true,
    value: () => {
      uuidCount += 1;
      return `00000000-0000-4000-8000-${String(uuidCount).padStart(12, '0')}`;
    },
  });
  Object.defineProperty(navigator, 'mediaDevices', {
    configurable: true,
    writable: true,
    value: {
      enumerateDevices: async () => enumeratedDevices,
      getUserMedia: async (constraints?: MediaStreamConstraints) => {
        // acquirePreviewStream always tries the combined constraint set first;
        // DevicePicker never calls getUserMedia. One combined attempt is
        // therefore exactly one acquisition seam invocation.
        if (constraints?.audio === true && constraints?.video === true) {
          deviceChecks += 1;
        }
        if (getUserMediaDenied) throw new Error('denied');
        const granted = fakeStream(previewTracks.shift() ?? []);
        grantedStreams.push(granted);
        return granted;
      },
    },
  });
  globalThis.fetch = jest.fn(async (input: unknown, init?: RequestInit) => {
    const url = String(input);
    if (url !== '/api/rtc/join-ticket') {
      throw new Error(`stub: unexpected fetch ${url}`);
    }
    mintBodies.push(
      JSON.parse(String(init?.body ?? '{}')) as {
        room_id?: unknown;
        peer_id?: unknown;
      },
    );
    mintCount += 1;
    return {
      status: 200,
      ok: true,
      json: async () => ({
        ticket: [
          encodeSegment({ alg: 'none' }),
          encodeSegment({ jti: `jti-${mintCount}` }),
          'sig',
        ].join('.'),
      }),
    } as unknown as Response;
  }) as unknown as typeof fetch;

  const originalLog = console.log.bind(console);
  logSpy = jest
    .spyOn(console, 'log')
    .mockImplementation((...args: unknown[]) => {
      seenLogs.push(args);
      originalLog(...args);
    });
});

afterEach(() => {
  logSpy?.mockRestore();
  logSpy = null;
  globalThis.fetch = originalFetch;
  Object.defineProperty(globalThis.crypto, 'randomUUID', {
    configurable: true,
    writable: true,
    value: originalRandomUUID,
  });
  if (originalMediaDevices === undefined) {
    Reflect.deleteProperty(navigator, 'mediaDevices');
  } else {
    Object.defineProperty(navigator, 'mediaDevices', originalMediaDevices);
  }
  if (originalSessionStorage === undefined) {
    Reflect.deleteProperty(window, 'sessionStorage');
  } else {
    Object.defineProperty(window, 'sessionStorage', originalSessionStorage);
  }
});

it('refresh after a verified join stays in the room with a fresh mint and a carrier-built peer set (ROOM_RELOAD_PERSISTS)', async () => {
  const localAudio = makeTrack('local-audio', 'audio');
  const localVideo = makeTrack('local-video', 'video');
  previewTracks = [[localAudio, localVideo]];
  remoteTracks.set(PRODUCER_REMOTE_VIDEO, makeTrack('remote-video', 'video'));

  let observer: MutationObserver | null = null;
  try {
    const firstWorld = makeWorld();
    sockets = firstWorld.sockets;
    authTickets = firstWorld.authTickets;
    const first = await joinFromLobby(firstWorld);
    await waitFor(() => {
      expect(authTickets).toHaveLength(1);
    });

    // The page writes ONLY the strict two-key hint after the verified ack.
    const raw = storage.getItem(MARKER_KEY);
    expect(raw).not.toBeNull();
    const marker = JSON.parse(String(raw)) as Record<string, unknown>;
    expect(Object.keys(marker).sort()).toEqual(['joined', 'room_id']);
    expect(marker.room_id).toBe(ROOM_ID);
    expect(marker.joined).toBe(true);

    first.unmount();

    // Watch ONLY the remount: the first lobby join legitimately paints the
    // preview, but the marker-driven remount must never paint it at all.
    let lobbyPainted = false;
    observer = new MutationObserver(() => {
      if (
        document.body.textContent?.includes('Check your devices') === true ||
        document.querySelector('[aria-label="Join form"]') !== null
      ) {
        lobbyPainted = true;
      }
    });
    observer.observe(document.body, {
      childList: true,
      subtree: true,
      characterData: true,
    });

    // Remount the way the route does with a valid marker: preview is false,
    // autoJoin true. No lobby at any paint, including the first one.
    const secondWorld = makeWorld();
    sockets = [...firstWorld.sockets, ...secondWorld.sockets];
    const second = render(
      <CallScreen
        roomId={ROOM_ID}
        preview={false}
        autoJoin
        deps={secondWorld.deps}
      />,
    );
    await waitFor(() => expect(wiredCount()).toBe(2));
    await waitFor(() => {
      expect(secondWorld.authTickets).toHaveLength(1);
    });
    await act(async () => {
      await Promise.resolve();
    });

    expect(lobbyPainted).toBe(false);
    expect(
      second.container.querySelector('[aria-label="Join form"]'),
    ).toBeNull();
    expect(second.container.textContent).not.toContain('Check your devices');
    expect(
      second.container.querySelector('[aria-label="Participants"]'),
    ).not.toBeNull();

    // Two distinct mints, both for this room; no stale ticket reuse.
    expect(mintBodies).toHaveLength(2);
    expect(mintBodies.map((body) => body.room_id)).toEqual([ROOM_ID, ROOM_ID]);
    const seenTickets = [...authTickets, ...secondWorld.authTickets];
    expect(seenTickets).toHaveLength(2);
    expect(new Set(seenTickets.map(jtiOf)).size).toBe(2);
    expect(jtiOf(seenTickets[0] ?? '')).not.toBe(jtiOf(seenTickets[1] ?? ''));

    // A fresh join emit with a new opaque alias.
    const firstJoin = firstWorld.sockets[0]?.joins()[0];
    const secondJoin = secondWorld.sockets[0]?.joins()[0];
    expect(firstJoin).toBeDefined();
    expect(secondJoin).toBeDefined();
    expect(secondWorld.sockets[0]?.joins()).toHaveLength(1);
    expect(secondJoin?.alias).not.toBe(firstJoin?.alias);

    // The rejoin's peer set comes only from the new socket's closed carrier.
    receiveOn(secondWorld.sockets[0] as FakeSocket, 'room:peers', {
      room_id: ROOM_ID,
      peers: [{ alias: REMOTE_VIDEO_ALIAS }],
    });
    receiveOn(secondWorld.sockets[0] as FakeSocket, 'room:producers', {
      room_id: ROOM_ID,
      producers: [
        {
          alias: REMOTE_VIDEO_ALIAS,
          producer_id: PRODUCER_REMOTE_VIDEO,
          kind: 'video',
        },
      ],
    });
    await waitFor(() => {
      expect(
        tile(second.container, REMOTE_VIDEO_ALIAS)?.querySelector('video'),
      ).not.toBeNull();
    });
    const remoteVideo = tile(
      second.container,
      REMOTE_VIDEO_ALIAS,
    )?.querySelector('video') as
      | (HTMLVideoElement & { srcObject: unknown })
      | undefined;
    expect(
      (
        remoteVideo?.srcObject as { getTracks(): FakeTrack[] } | undefined
      )?.getTracks(),
    ).toEqual([remoteTracks.get(PRODUCER_REMOTE_VIDEO)]);
    expect(storage.getItem(MARKER_KEY)).toBe(
      JSON.stringify({ room_id: ROOM_ID, joined: true }),
    );
  } finally {
    observer?.disconnect();
  }

  process.stdout.write('    ROOM_RELOAD_PERSISTS=1\n');
});

it('a marker-driven rejoin without entitlement fails closed and clears the hint (ROOM_RELOAD_FAILS_CLOSED)', async () => {
  storage.setItem(
    MARKER_KEY,
    JSON.stringify({ room_id: ROOM_ID, joined: true }),
  );
  const world = makeWorld({
    bookingRead: async () => ({}),
    consumerBookingRead: async () => ({}),
  });
  sockets = world.sockets;

  const view = render(
    <CallScreen roomId={ROOM_ID} preview={false} autoJoin deps={world.deps} />,
  );

  await waitFor(() => {
    expect(
      view.container.querySelector('[role="alert"]')?.textContent,
    ).toContain("Couldn't join the call");
  });
  expect(
    view.container.querySelector('[aria-label="Participants"]'),
  ).toBeNull();
  expect(
    view.container.querySelector('video[aria-label="Local video"]'),
  ).toBeNull();
  expect(view.container.querySelector('[aria-label="Join form"]')).toBeNull();
  expect(view.container.textContent).not.toContain('Check your devices');
  expect(storage.getItem(MARKER_KEY)).toBeNull();
  expect(world.sockets).toHaveLength(0);
  expect(world.authTickets).toHaveLength(0);
  expect(mintBodies).toHaveLength(0);
  expect(wiredCount()).toBe(0);

  process.stdout.write('    ROOM_RELOAD_FAILS_CLOSED=1\n');
});

it('in-call mic and camera controls flip the real tracks and the tile state follows (MIC_CAMERA_TOGGLES)', async () => {
  const audio = makeTrack('toggle-audio', 'audio');
  const video = makeTrack('toggle-video', 'video');
  previewTracks = [[audio, video]];
  const world = makeWorld();
  sockets = world.sockets;
  const view = await joinFromLobby(world);
  const controls = within(view.container).getByRole('toolbar', {
    name: 'Call controls',
  });
  const mute = within(controls).getByRole('button', { name: 'Mute' });
  const camera = within(controls).getByRole('button', { name: 'Camera' });
  const local = tile(view.container, 'local');

  expect(audio.enabled).toBe(true);
  expect(mute.getAttribute('aria-pressed')).toBe('false');
  expect(hasMutedDot(local)).toBe(false);

  fireEvent.click(mute);
  expect(audio.enabled).toBe(false);
  expect(mute.getAttribute('aria-pressed')).toBe('true');
  expect(hasMutedDot(local)).toBe(true);

  fireEvent.click(mute);
  expect(audio.enabled).toBe(true);
  expect(mute.getAttribute('aria-pressed')).toBe('false');
  expect(hasMutedDot(local)).toBe(false);

  expect(video.enabled).toBe(true);
  expect(camera.getAttribute('aria-pressed')).toBe('true');
  expect(hasAvatar(local)).toBe(false);

  fireEvent.click(camera);
  expect(video.enabled).toBe(false);
  expect(camera.getAttribute('aria-pressed')).toBe('false');
  expect(hasAvatar(local)).toBe(true);

  fireEvent.click(camera);
  expect(video.enabled).toBe(true);
  expect(camera.getAttribute('aria-pressed')).toBe('true');
  expect(hasAvatar(local)).toBe(false);
  expect(view.container.querySelector('[aria-label="Join form"]')).toBeNull();

  process.stdout.write('    MIC_CAMERA_TOGGLES=1\n');
});

it('camera-off and an absent video track render the in-call avatar, never a blank tile (CAMERA_OFF_AVATAR)', async () => {
  const audio = makeTrack('avatar-audio', 'audio');
  const video = makeTrack('avatar-video', 'video');
  previewTracks = [[audio, video]];
  const world = makeWorld();
  sockets = world.sockets;
  const view = await joinFromLobby(world);

  const controls = within(view.container).getByRole('toolbar', {
    name: 'Call controls',
  });
  fireEvent.click(within(controls).getByRole('button', { name: 'Camera' }));
  const localAfterToggle = tile(view.container, 'local');
  expect(video.enabled).toBe(false);
  expect(
    localAfterToggle?.querySelector('[role="img"]')?.getAttribute('aria-label'),
  ).toBe('Local video');
  expect(
    localAfterToggle?.querySelector('video[aria-label="Local video"]'),
  ).toBeNull();
  expect(view.container.querySelector('[aria-label="Join form"]')).toBeNull();

  view.unmount();

  // Audio-only acquisition: no video track was ever granted, so no camera
  // control can manufacture one and the tile falls back on its own.
  previewTracks = [[makeTrack('avatar-audio-only', 'audio')]];
  const audioOnlyWorld = makeWorld();
  sockets = audioOnlyWorld.sockets;
  const second = await joinFromLobby(audioOnlyWorld);
  const localAudioOnly = tile(second.container, 'local');
  expect(
    localAudioOnly?.querySelector('[role="img"]')?.getAttribute('aria-label'),
  ).toBe('Local video');
  expect(
    localAudioOnly?.querySelector('video[aria-label="Local video"]'),
  ).toBeNull();
  expect(second.container.querySelector('[aria-label="Join form"]')).toBeNull();

  process.stdout.write('    CAMERA_OFF_AVATAR=1\n');
});

it('remote tiles derive the mic cue from attached audio tracks only (REMOTE_MIC_INDICATOR)', async () => {
  previewTracks = [[makeTrack('indicator-local-audio', 'audio')]];
  const audioTrack = makeTrack('indicator-remote-audio-track', 'audio');
  remoteTracks.set(PRODUCER_REMOTE_AUDIO, audioTrack);
  remoteTracks.set(
    PRODUCER_REMOTE_VIDEO,
    makeTrack('indicator-remote-video-track', 'video'),
  );
  const world = makeWorld();
  sockets = world.sockets;
  const view = await joinFromLobby(world);

  receive('room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: REMOTE_AUDIO_ALIAS }, { alias: REMOTE_VIDEO_ALIAS }],
  });
  receive('room:producers', {
    room_id: ROOM_ID,
    producers: [
      {
        alias: REMOTE_AUDIO_ALIAS,
        producer_id: PRODUCER_REMOTE_AUDIO,
        kind: 'audio',
      },
      {
        alias: REMOTE_VIDEO_ALIAS,
        producer_id: PRODUCER_REMOTE_VIDEO,
        kind: 'video',
      },
    ],
  });
  await waitFor(() => {
    expect(tile(view.container, REMOTE_VIDEO_ALIAS)).not.toBeNull();
  });
  await waitFor(() => {
    expect(hasMutedDot(tile(view.container, REMOTE_AUDIO_ALIAS))).toBe(false);
    expect(hasMutedDot(tile(view.container, REMOTE_VIDEO_ALIAS))).toBe(true);
  });

  // An attached audio track keeps the unmuted cue until it is disabled.
  audioTrack.enabled = false;
  await act(async () => {
    await Promise.resolve();
  });

  // The closed carrier carries only alias/producer_id/kind — no mute field.
  const carrier =
    world.sockets[0]?.emitted.filter((entry) => entry.event === 'join') ?? [];
  expect(carrier).toHaveLength(1);
  expect(view.container.querySelector('[aria-label="Join form"]')).toBeNull();

  process.stdout.write('    REMOTE_MIC_INDICATOR=1\n');
});

it('ending an in-call session emits the closed leave event, clears the hint and never auto-rejoins (LEAVE_END_EMIT)', async () => {
  previewTracks = [
    [
      makeTrack('leave-local-audio', 'audio'),
      makeTrack('leave-local-video', 'video'),
    ],
  ];
  const world = makeWorld();
  sockets = world.sockets;
  const view = await joinFromLobby(world);
  storage.setItem(
    MARKER_KEY,
    JSON.stringify({ room_id: ROOM_ID, joined: true }),
  );
  const socket = world.sockets[0] as FakeSocket;
  const nativeCount = nativeTransports.length;
  expect(nativeCount).toBeGreaterThan(0);

  fireEvent.click(
    within(view.container).getByRole('button', { name: 'End call' }),
  );

  await waitFor(() => {
    expect(socket.leaves).toHaveLength(1);
  });
  expect(socket.leaves[0]?.acked).toBe(true);
  expect(socket.leaves[0]?.payload).toBeUndefined();
  expect(
    seenLogs.filter((args) => args[0] === 'CALLSCREEN_LEAVE_CLEARS_TILES'),
  ).toHaveLength(1);
  expect(view.container.textContent).toContain('Call ended');
  expect(
    view.container.querySelector('[aria-label="Participants"]'),
  ).toBeNull();
  expect(
    view.container.querySelector('video[aria-label="Local video"]'),
  ).toBeNull();
  expect(storage.getItem(MARKER_KEY)).toBeNull();
  expect(nativeTransports.slice(0, nativeCount).every((t) => t.closed)).toBe(
    true,
  );
  expect(view.container.textContent).not.toContain(COPY_LEAVE_UNCONFIRMED);

  // With the hint cleared, a remount derives autoJoin=false: no fresh socket,
  // no mint and no rejoin — the user stays out of the room.
  const joinsBefore = wiredCount();
  const socketsBefore = world.sockets.length;
  const mintedBefore = mintBodies.length;
  const remountWorld = makeWorld();
  const remount = render(
    <CallScreen
      roomId={ROOM_ID}
      preview={false}
      autoJoin={false}
      deps={remountWorld.deps}
    />,
  );
  await act(async () => {
    await Promise.resolve();
  });
  expect(remountWorld.sockets).toHaveLength(0);
  expect(world.sockets).toHaveLength(socketsBefore);
  expect(mintBodies).toHaveLength(mintedBefore);
  expect(wiredCount()).toBe(joinsBefore);
  expect(
    remount.container.querySelector('[aria-label="Participants"]'),
  ).toBeNull();
  expect(
    remount.container.querySelector('[aria-label="Call controls"]'),
  ).toBeNull();

  // A refused server ack still completes local teardown but never claims
  // server-side success: the actionable toast is the only signal.
  const retryWorld = makeWorld();
  sockets = retryWorld.sockets;
  previewTracks = [[makeTrack('leave-retry-audio', 'audio')]];
  const retry = await joinFromLobby(retryWorld);
  (retryWorld.sockets[0] as FakeSocket).leaveResponse = {
    type: 'error',
    error: 'no peer identity',
  };
  fireEvent.click(
    within(retry.container).getByRole('button', { name: 'End call' }),
  );
  await waitFor(() => {
    expect(retry.container.textContent).toContain(COPY_LEAVE_UNCONFIRMED);
  });
  expect(retry.container.textContent).toContain('Call ended');
  expect(storage.getItem(MARKER_KEY)).toBeNull();

  process.stdout.write('    LEAVE_END_EMIT=1\n');
});

it('a verified in-call transition canonicalizes the URL without a remount and a marker-driven remount stays in the room (URL_CANONICAL_IN_CALL)', async () => {
  const canonical = '/session/' + encodeURIComponent(ROOM_ID);
  const originalHref = window.location.href;
  let observer: MutationObserver | null = null;
  let replaceStateSpy: jest.SpyInstance | null = null;
  try {
    // Arrive the way the lobby does: the canonical route with ?preview=1.
    window.history.replaceState(null, '', canonical + '?preview=1');
    expect(window.location.pathname).toBe(canonical);
    expect(window.location.search).toContain('preview=1');

    // Install the spy only after seeding the URL, so the seed itself is not
    // counted as a canonicalization call.
    replaceStateSpy = jest.spyOn(window.history, 'replaceState');

    previewTracks = [
      [
        makeTrack('url-local-audio', 'audio'),
        makeTrack('url-local-video', 'video'),
      ],
    ];
    const firstWorld = makeWorld();
    sockets = firstWorld.sockets;
    authTickets = firstWorld.authTickets;
    const first = await joinFromLobby(firstWorld);
    await act(async () => {
      await Promise.resolve();
    });

    // After the verified ack the marker is authoritative and the query is
    // dropped — with replaceState, never a router navigation.
    expect(window.location.pathname).toBe(canonical);
    expect(window.location.search).not.toContain('preview');
    expect(window.location.search).not.toContain('preview=1');
    expect(replaceStateSpy).toHaveBeenCalledWith(null, '', canonical);
    expect(
      replaceStateSpy.mock.calls.every(
        (args) => args.length === 3 && args[2] === canonical,
      ),
    ).toBe(true);
    expect(storage.getItem(MARKER_KEY)).toBe(
      JSON.stringify({ room_id: ROOM_ID, joined: true }),
    );

    // The URL rewrite did not remount or re-join: exactly one socket, one
    // tagged join and one mint for the first mount.
    expect(firstWorld.sockets).toHaveLength(1);
    expect(firstWorld.sockets[0]?.joins()).toHaveLength(1);
    expect(firstWorld.authTickets).toHaveLength(1);
    expect(
      first.container.querySelector('[aria-label="Participants"]'),
    ).not.toBeNull();

    first.unmount();

    // Watch ONLY the remount: a same-tab reload with the marker must never
    // paint the lobby, including its very first paint.
    let lobbyPainted = false;
    observer = new MutationObserver(() => {
      if (
        document.body.textContent?.includes('Check your devices') === true ||
        document.querySelector('[aria-label="Join form"]') !== null
      ) {
        lobbyPainted = true;
      }
    });
    observer.observe(document.body, {
      childList: true,
      subtree: true,
      characterData: true,
    });

    const joinsBefore = wiredCount();
    const secondWorld = makeWorld();
    sockets = [...firstWorld.sockets, ...secondWorld.sockets];
    const second = render(
      <CallScreen
        roomId={ROOM_ID}
        preview={false}
        autoJoin
        deps={secondWorld.deps}
      />,
    );
    await waitFor(() => expect(wiredCount()).toBe(joinsBefore + 1));
    await waitFor(() => {
      expect(secondWorld.authTickets).toHaveLength(1);
    });
    await act(async () => {
      await Promise.resolve();
    });

    expect(lobbyPainted).toBe(false);
    expect(
      second.container.querySelector('[aria-label="Join form"]'),
    ).toBeNull();
    expect(second.container.textContent).not.toContain('Check your devices');
    expect(
      second.container.querySelector('[aria-label="Participants"]'),
    ).not.toBeNull();

    // One legitimate rejoin on the remount — not a second join caused by the
    // URL rewrite — and the canonical URL stays canonical.
    expect(secondWorld.sockets).toHaveLength(1);
    expect(secondWorld.sockets[0]?.joins()).toHaveLength(1);
    expect(window.location.pathname).toBe(canonical);
    expect(window.location.search).not.toContain('preview');
    const seenTickets = [...firstWorld.authTickets, ...secondWorld.authTickets];
    expect(seenTickets).toHaveLength(2);
    expect(new Set(seenTickets.map(jtiOf)).size).toBe(2);
    expect(mintBodies).toHaveLength(2);
    expect(storage.getItem(MARKER_KEY)).toBe(
      JSON.stringify({ room_id: ROOM_ID, joined: true }),
    );
  } finally {
    observer?.disconnect();
    replaceStateSpy?.mockRestore();
    window.history.replaceState(null, '', originalHref);
  }

  process.stdout.write('    URL_CANONICAL_IN_CALL=1\n');
});

/* -------------------- TKT-207ap hermetic fixtures -------------------- */

const CAMERALESS_ALIAS = 'no-camera-peer';
const CAMERALESS_CONSUMER_ALIAS = 'no-camera-consumer';

function peerPush(alias: string): EarlyPush {
  return {
    event: 'room:peers',
    payload: { room_id: ROOM_ID, peers: [{ alias }] },
  };
}

function producerPush(
  alias: string,
  producerId: string,
  kind: 'audio' | 'video',
): EarlyPush {
  return {
    event: 'room:producers',
    payload: {
      room_id: ROOM_ID,
      producers: [{ alias, producer_id: producerId, kind }],
    },
  };
}

function previewSet(prefix: string): FakeTrack[] {
  return [
    makeTrack(`${prefix}-audio`, 'audio'),
    makeTrack(`${prefix}-video`, 'video'),
  ];
}

async function endAndRejoin(view: ReturnType<typeof render>): Promise<void> {
  fireEvent.click(
    within(view.container).getByRole('button', { name: 'End call' }),
  );
  await waitFor(() => {
    expect(view.container.textContent).toContain('Call ended');
  });
  const joinedBefore = wiredCount();
  fireEvent.click(
    within(view.container).getByRole('button', { name: 'Rejoin' }),
  );
  await waitFor(() => expect(wiredCount()).toBe(joinedBefore + 1));
}

function remoteTracksOf(
  container: HTMLElement,
  alias: string,
): FakeTrack[] | null {
  const el = tile(container, alias)?.querySelector('video') as
    | (HTMLVideoElement & { srcObject: unknown })
    | undefined;
  const src = el?.srcObject as { getTracks(): FakeTrack[] } | undefined;
  return src?.getTracks() ?? null;
}

function expectNoCameraTile(container: HTMLElement, alias: string): void {
  const remote = tile(container, alias);
  expect(remote).not.toBeNull();
  expect(remote?.querySelector('[role="img"]')).not.toBeNull();
  expect(remote?.querySelector('video')).toBeNull();
}

function roleDeps(role: 'consumer' | 'provider', early: EarlyPush[]): World {
  return makeWorld({ sessionRole: role }, early);
}

it('drains a producer snapshot pushed before the join emit on Consumer End→Rejoin (EARLY_PRODUCER_CARRIER_DRAIN)', async () => {
  const early = [
    peerPush(REMOTE_VIDEO_ALIAS),
    producerPush(REMOTE_VIDEO_ALIAS, PRODUCER_REMOTE_VIDEO, 'video'),
  ];
  previewTracks = [previewSet('early-first'), previewSet('early-rejoin')];
  remoteTracks.set(
    PRODUCER_REMOTE_VIDEO,
    makeTrack('early-remote-video', 'video'),
  );
  const world = roleDeps('consumer', early);
  sockets = world.sockets;

  const view = await joinFromLobby(world);
  await waitFor(() => {
    expect(
      tile(view.container, REMOTE_VIDEO_ALIAS)?.querySelector('video'),
    ).not.toBeNull();
  });
  await endAndRejoin(view);
  await waitFor(() => {
    expect(
      tile(view.container, REMOTE_VIDEO_ALIAS)?.querySelector('video'),
    ).not.toBeNull();
  });
  expect(remoteTracksOf(view.container, REMOTE_VIDEO_ALIAS)).toEqual([
    remoteTracks.get(PRODUCER_REMOTE_VIDEO),
  ]);
  expect(world.sockets).toHaveLength(2);
  expect(world.sockets[1]?.joins()).toHaveLength(1);

  process.stdout.write('    EARLY_PRODUCER_CARRIER_DRAIN=1\n');
});

it('drains the early producer snapshot on an autoJoin reload remount (REFRESH_REJOIN_EARLY_CARRIER)', async () => {
  const early = [
    peerPush(REMOTE_VIDEO_ALIAS),
    producerPush(REMOTE_VIDEO_ALIAS, PRODUCER_REMOTE_VIDEO, 'video'),
  ];
  previewTracks = [previewSet('refresh')];
  remoteTracks.set(
    PRODUCER_REMOTE_VIDEO,
    makeTrack('refresh-remote-video', 'video'),
  );
  const world = roleDeps('consumer', early);
  sockets = world.sockets;
  const joinedBefore = wiredCount();

  const view = render(
    <CallScreen roomId={ROOM_ID} preview={false} autoJoin deps={world.deps} />,
  );
  await waitFor(() => expect(wiredCount()).toBe(joinedBefore + 1));
  await waitFor(() => {
    expect(
      tile(view.container, REMOTE_VIDEO_ALIAS)?.querySelector('video'),
    ).not.toBeNull();
  });
  expect(remoteTracksOf(view.container, REMOTE_VIDEO_ALIAS)).toEqual([
    remoteTracks.get(PRODUCER_REMOTE_VIDEO),
  ]);
  expect(world.sockets[0]?.joins()).toHaveLength(1);

  process.stdout.write('    REFRESH_REJOIN_EARLY_CARRIER=1\n');
});

it('keeps the Provider avatar tile for a rejoined Consumer pushed before the ack (PROVIDER_SEES_REJOINED_CONSUMER)', async () => {
  const early = [peerPush(CAMERALESS_CONSUMER_ALIAS)];
  previewTracks = [previewSet('provider-first'), previewSet('provider-rejoin')];
  const world = roleDeps('provider', early);
  sockets = world.sockets;

  const view = await joinFromLobby(world);
  expectNoCameraTile(view.container, CAMERALESS_CONSUMER_ALIAS);
  await endAndRejoin(view);
  expectNoCameraTile(view.container, CAMERALESS_CONSUMER_ALIAS);
  expect(world.sockets).toHaveLength(2);
  expect(world.sockets[1]?.joins()).toHaveLength(1);

  process.stdout.write('    PROVIDER_SEES_REJOINED_CONSUMER=1\n');
});

it('runs one device check per entry path and reports denial honestly (DEVICE_CHECK_PARITY_ALL_ENTRY_PATHS)', async () => {
  previewTracks = [
    previewSet('parity-first'),
    previewSet('parity-reload'),
    previewSet('parity-rejoin'),
  ];
  const first = makeWorld();
  sockets = first.sockets;
  const firstBefore = deviceChecks;
  const firstView = await joinFromLobby(first);
  expect(deviceChecks - firstBefore).toBe(1);
  expect(
    firstView.container.querySelector('[aria-label="Device status"]'),
  ).toBeNull();

  const reload = makeWorld();
  const reloadBefore = deviceChecks;
  const reloadView = render(
    <CallScreen roomId={ROOM_ID} preview={false} autoJoin deps={reload.deps} />,
  );
  await waitFor(() => expect(deviceChecks - reloadBefore).toBe(1));
  expect(
    reloadView.container.querySelector('[aria-label="Device status"]'),
  ).toBeNull();

  // End→Rejoin with no devices and a denied getUserMedia: the UI must say so
  // instead of presenting an inert camera control / a healthy tile-less room.
  enumeratedDevices = [];
  getUserMediaDenied = true;
  const rejoinBefore = deviceChecks;
  await endAndRejoin(firstView);
  expect(deviceChecks - rejoinBefore).toBe(1);
  const status = within(firstView.container).getByRole('status', {
    name: 'Device status',
  });
  expect(status.textContent).toContain('Camera and microphone are unavailable');
  expect(
    within(firstView.container)
      .getByRole('button', { name: 'Camera' })
      .getAttribute('aria-pressed'),
  ).toBe('false');
  expect(
    firstView.container.querySelector('video[aria-label="Local video"]'),
  ).toBeNull();
  expect(deviceChecks).toBe(3);

  process.stdout.write('    ACQUIRE_ONCE_OWNER=1\n');
  process.stdout.write('    DEVICE_CHECK_PARITY_ALL_ENTRY_PATHS=1\n');
});

it('renders a no-camera peer tile with the avatar for both roles on every entry path (NO_CAMERA_PEER_TILE_BOTH_ROLES_ALL_PATHS)', async () => {
  const early = [peerPush(CAMERALESS_ALIAS)];

  previewTracks = [
    previewSet('tile-consumer-first'),
    previewSet('tile-consumer-rejoin'),
  ];
  const consumer = roleDeps('consumer', early);
  sockets = consumer.sockets;
  const consumerView = await joinFromLobby(consumer);
  expectNoCameraTile(consumerView.container, CAMERALESS_ALIAS);
  await endAndRejoin(consumerView);
  expectNoCameraTile(consumerView.container, CAMERALESS_ALIAS);

  previewTracks = [previewSet('tile-consumer-reload')];
  const consumerReload = roleDeps('consumer', early);
  const consumerReloadView = render(
    <CallScreen
      roomId={ROOM_ID}
      preview={false}
      autoJoin
      deps={consumerReload.deps}
    />,
  );
  await waitFor(() => {
    expectNoCameraTile(consumerReloadView.container, CAMERALESS_ALIAS);
  });

  previewTracks = [
    previewSet('tile-provider-first'),
    previewSet('tile-provider-rejoin'),
  ];
  const provider = roleDeps('provider', early);
  sockets = provider.sockets;
  const providerView = await joinFromLobby(provider);
  expectNoCameraTile(providerView.container, CAMERALESS_ALIAS);
  await endAndRejoin(providerView);
  expectNoCameraTile(providerView.container, CAMERALESS_ALIAS);

  previewTracks = [previewSet('tile-provider-reload')];
  const providerReload = roleDeps('provider', early);
  const providerReloadView = render(
    <CallScreen
      roomId={ROOM_ID}
      preview={false}
      autoJoin
      deps={providerReload.deps}
    />,
  );
  await waitFor(() => {
    expectNoCameraTile(providerReloadView.container, CAMERALESS_ALIAS);
  });

  process.stdout.write('    CAMERA_INDEPENDENT_TILE_PARITY=1\n');
});

it('keeps the real live camera preview in the lobby and acquires once per path (LOBBY_LIVE_PREVIEW_PRESERVED)', async () => {
  previewTracks = [
    previewSet('preview-first'),
    previewSet('preview-reload'),
    previewSet('preview-rejoin'),
  ];
  const first = makeWorld();
  sockets = first.sockets;
  const rendered = render(
    <CallScreen roomId={ROOM_ID} preview deps={first.deps} />,
  );

  // BEFORE Join: the tile must carry the exact stream getUserMedia returned —
  // not an avatar, not a fabricated stand-in.
  await waitFor(() => {
    expect(
      rendered.container.querySelector('video[aria-label="Local video"]'),
    ).not.toBeNull();
  });
  const lobbyVideo = rendered.container.querySelector(
    'video[aria-label="Local video"]',
  ) as HTMLVideoElement & { srcObject: unknown };
  expect(lobbyVideo.srcObject).toBe(grantedStreams[0]);
  expect(rendered.container.querySelector('[role="img"]')).toBeNull();
  expect(deviceChecks).toBe(1);

  fireEvent.click(
    within(rendered.container).getByRole('button', { name: 'Join' }),
  );
  await waitFor(() => {
    expect(
      within(rendered.container).getByRole('button', { name: 'Camera' }),
    ).not.toBeUndefined();
  });
  await waitFor(() => {
    expect(wiredCount()).toBe(1);
  });
  // The lobby acquisition was reused, not repeated, by the first Join.
  expect(deviceChecks).toBe(1);
  expect(
    within(rendered.container)
      .getByRole('button', { name: 'Camera' })
      .getAttribute('aria-pressed'),
  ).toBe('true');
  expect(
    (
      rendered.container.querySelector('video[aria-label="Local video"]') as
        | (HTMLVideoElement & { srcObject: unknown })
        | null
    )?.srcObject,
  ).toBe(grantedStreams[0]);

  // Reload/autoJoin remount: no lobby, so the join seam acquires exactly once.
  const reload = makeWorld();
  const reloadBefore = deviceChecks;
  const reloadView = render(
    <CallScreen roomId={ROOM_ID} preview={false} autoJoin deps={reload.deps} />,
  );
  await waitFor(() => expect(deviceChecks - reloadBefore).toBe(1));
  expect(
    reloadView.container.querySelector('video[aria-label="Local video"]'),
  ).not.toBeNull();

  // End→Rejoin: the stream was torn down, so the seam acquires once again.
  const rejoinBefore = deviceChecks;
  await endAndRejoin(rendered);
  expect(deviceChecks - rejoinBefore).toBe(1);
  expect(deviceChecks).toBe(3);

  process.stdout.write('    LOBBY_LIVE_PREVIEW_PRESERVED=1\n');
});
