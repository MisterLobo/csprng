/**
 * TKT-207aj — first-joiner publish trigger, hermetic (three outcomes, no venue).
 *
 * The fake socket and native transport are the seams established by
 * `late-joiner-tile.spec.tsx` / `room.callscreen.spec.tsx`: every tagged
 * `clientmessage` is emitted by the REAL media plane, never by the fixture.
 * A first joiner publishes the lobby's real tracks straight after the Join
 * ack, so a second joiner has something to consume even when Signal emits
 * no carrier for an empty producer set. Each case asserts first and prints
 * exactly one four-space-indented marker on stdout.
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

const ROOM_ID = 'first-joiner-publish-room';
const ROUTER_ID = 'router-first-joiner';
const TICKET = 'ticket-first-joiner';
const ALICE_ALIAS = '00000000-0000-4000-8000-000000000001';
const BOB_ALIAS = '00000000-0000-4000-8000-000000000002';
const PRODUCER_ALICE_VIDEO = 'producer-alice-video';
const PRODUCER_BOB_VIDEO = 'producer-bob-video';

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

interface Track {
  readonly id: string;
  readonly kind: 'audio' | 'video';
  stop(): void;
}

function makeTrack(id: string, kind: 'audio' | 'video'): Track {
  return { id, kind, stop: () => undefined };
}

/** Distinct objects: identity at `srcObject` and in `rtp_parameters` is asserted. */
const ALICE_LOCAL_AUDIO = makeTrack('alice-local-audio', 'audio');
const ALICE_LOCAL_VIDEO = makeTrack('alice-local-video', 'video');
const BOB_LOCAL_AUDIO = makeTrack('bob-local-audio', 'audio');
const BOB_LOCAL_VIDEO = makeTrack('bob-local-video', 'video');
const ALICE_REMOTE_TRACK = makeTrack('alice-remote-video', 'video');
const BOB_REMOTE_TRACK = makeTrack('bob-remote-video', 'video');

function fakeStream(tracks: Track[]): MediaStream {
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

type Owner = 'alice' | 'bob';

function producerId(owner: Owner, kind: 'audio' | 'video'): string {
  return `producer-${owner}-${kind}`;
}

/** Native transport with the produce/consume seam mediasoup requires. */
class FakeNativeTransport implements MediaTransportLike {
  closed = false;
  private readonly handlers = new Map<string, NativeMediaHandler>();

  constructor(
    readonly id: string,
    private readonly owner: Owner,
  ) {}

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
    const id = producerId(this.owner, kind === 'audio' ? 'audio' : 'video');
    await new Promise<void>((resolve, reject) => {
      handler({ kind, rtpParameters: { track } }, () => resolve(), reject);
    });
    return { id, kind, track: track as unknown as MediaStreamTrack };
  }

  async consume(params: NativeConsumeParams): Promise<NativeTrackHandle> {
    const handler = this.handlers.get('consume');
    if (handler === undefined) throw new Error('no native consume listener');
    const producer = String(params.producerId ?? '');
    const track =
      producer === PRODUCER_ALICE_VIDEO ? ALICE_REMOTE_TRACK : BOB_REMOTE_TRACK;
    await new Promise<void>((resolve, reject) => {
      handler(
        {
          producerId: producer,
          kind: params.kind,
          rtpParameters: params.rtpParameters,
        },
        () => resolve(),
        reject,
      );
    });
    return {
      id: `consumer-${this.owner}-${producer}`,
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

  constructor(private readonly owner: Owner) {}

  async load(): Promise<void> {
    this.loaded = true;
  }

  get rtpCapabilities(): types.RtpCapabilities {
    return CAPS;
  }

  createSendTransport(): MediaTransportLike {
    return new FakeNativeTransport(`send-${this.owner}`, this.owner);
  }

  createRecvTransport(): MediaTransportLike {
    return new FakeNativeTransport(`recv-${this.owner}`, this.owner);
  }
}

class FakeSocket implements SignalingSocket {
  connected = true;
  readonly emitted: { event: string; payload: Record<string, unknown> }[] = [];
  private readonly listeners = new Map<
    string,
    ((...args: unknown[]) => void)[]
  >();

  constructor(private readonly owner: Owner) {}

  emit(
    event: string,
    payload: Record<string, unknown>,
    ack?: (response: SignalingAck) => void,
  ): void {
    this.emitted.push({ event, payload });
    if (event === 'join') {
      ack?.({
        type: 'join',
        router_id: ROUTER_ID,
        rtp_capabilities: CAPS,
        producer_transport: transportParams(`send-${this.owner}`),
        consumer_transport: transportParams(`recv-${this.owner}`),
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
          producer_id: producerId(this.owner, kind),
          kind,
        } as unknown as SignalingAck;
      case 'consume':
        return {
          type: 'consume',
          consumer_id: `consumer-${this.owner}`,
          producer_id: payload.producer_id,
          kind: 'video',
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
    const existing = this.listeners.get(event) ?? [];
    existing.push(listener);
    this.listeners.set(event, existing);
  }

  receive(event: string, payload: unknown): void {
    for (const listener of this.listeners.get(event) ?? []) listener(payload);
  }

  actions(action: string): Record<string, unknown>[] {
    return this.emitted
      .filter(
        (entry) =>
          entry.event === 'clientmessage' && entry.payload.action === action,
      )
      .map((entry) => entry.payload);
  }

  close(): void {
    this.connected = false;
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

const originalFetch = globalThis.fetch;
let uuidCounter = 0;
let previewTracks: Track[][] = [];
let seenLogs: unknown[][] = [];
let logSpy: jest.SpyInstance | null = null;

function makeWorld(owner: Owner, socket: FakeSocket): CallScreenDeps {
  const connector: SignalingConnector = () => socket;
  return {
    signalingConnector: connector,
    deviceFactory: () => new FakeDevice(owner),
    backendLoader: async () => makeBackend(),
    sessionId: `first-joiner-${owner}`,
    mediaStreamFactory: (track: MediaStreamTrack) =>
      fakeStream([track as unknown as Track]),
    bookingRead: async () => ({ provider_id: `provider-${owner}` }),
    consumerBookingRead: async () => ({ consumer_id: `consumer-${owner}` }),
    sessionRole: owner === 'alice' ? 'provider' : 'consumer',
  } as unknown as CallScreenDeps;
}

type View = ReturnType<typeof render>;

/** Join through the real page; wait for the real preview and the Join ack. */
async function joinAndPublish(
  owner: Owner,
  socket: FakeSocket,
  expectedWired: number,
): Promise<View> {
  const view = render(
    <CallScreen roomId={ROOM_ID} preview deps={makeWorld(owner, socket)} />,
  );
  // The publish-once helper reads previewStreamRef at the Join ack, so the
  // lobby's real device stream must be acquired BEFORE the Join click.
  await waitFor(() => {
    expect(
      view.container.querySelector('video[aria-label="Local video"]'),
    ).not.toBeNull();
  });
  fireEvent.click(within(view.container).getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(
      seenLogs.filter((args) => args[0] === 'CALLSCREEN_JOIN_WIRED'),
    ).toHaveLength(expectedWired);
    expect(socket.actions('produce')).toHaveLength(2);
  });
  return view;
}

function tileStream(
  container: HTMLElement,
  participantId: string,
): { video: HTMLVideoElement | null; srcObject: unknown } {
  const tile = container.querySelector(
    `[data-participant-id="${participantId}"]`,
  );
  const video = tile?.querySelector('video') ?? null;
  return {
    video,
    srcObject:
      video === null
        ? undefined
        : (video as HTMLVideoElement & { srcObject: unknown }).srcObject,
  };
}

function remoteTrack(srcObject: unknown): unknown {
  return (srcObject as { getTracks(): unknown[] } | undefined)?.getTracks()[0];
}

function produceTracks(socket: FakeSocket): unknown[] {
  return socket
    .actions('produce')
    .map(
      (action) =>
        (action.rtp_parameters as { track?: unknown } | undefined)?.track,
    );
}

/** Synchronous server push to a fake socket (no timer, no venue). */
function receive(socket: FakeSocket, event: string, payload: unknown): void {
  act(() => {
    socket.receive(event, payload);
  });
}

beforeEach(() => {
  seenLogs = [];
  uuidCounter = 0;
  previewTracks = [];
  const originalLog = console.log.bind(console);
  logSpy = jest
    .spyOn(console, 'log')
    .mockImplementation((...args: unknown[]) => {
      seenLogs.push(args);
      originalLog(...args);
    });
  Object.defineProperty(globalThis.crypto, 'randomUUID', {
    configurable: true,
    writable: true,
    value: () => {
      uuidCounter += 1;
      return `00000000-0000-4000-8000-${String(uuidCounter).padStart(12, '0')}`;
    },
  });
  Object.defineProperty(navigator, 'mediaDevices', {
    configurable: true,
    writable: true,
    value: {
      enumerateDevices: async () => [
        { kind: 'videoinput', deviceId: 'cam-1', label: 'Cam', groupId: 'g' },
      ],
      getUserMedia: async () => fakeStream(previewTracks.shift() ?? []),
    },
  });
  globalThis.fetch = jest.fn(async () => {
    return {
      status: 200,
      ok: true,
      json: async () => ({ ticket: TICKET }),
    } as unknown as Response;
  }) as unknown as typeof fetch;
});

afterEach(() => {
  logSpy?.mockRestore();
  logSpy = null;
  globalThis.fetch = originalFetch;
});

it('single first joiner publishes real tracks with an empty carrier and never consumes itself (FIRST_JOINER_PUBLISH)', async () => {
  previewTracks = [[ALICE_LOCAL_AUDIO, ALICE_LOCAL_VIDEO]];
  const socket = new FakeSocket('alice');
  const view = await joinAndPublish('alice', socket, 1);

  // The publish is already on the wire BEFORE any carrier is injected.
  const produce = socket.actions('produce');
  expect(produce.map((action) => action.kind)).toEqual(['audio', 'video']);
  expect(produceTracks(socket)).toEqual([ALICE_LOCAL_AUDIO, ALICE_LOCAL_VIDEO]);
  expect(produce[0]?.transport_id).toBe('send-alice');

  // Empty carrier: self-only peer set and an explicitly empty producer set.
  // Neither may turn into a consume or a second produce.
  await act(async () => {
    socket.receive('room:peers', {
      room_id: ROOM_ID,
      peers: [{ alias: ALICE_ALIAS }],
    });
    socket.receive('room:producers', { room_id: ROOM_ID, producers: [] });
    await Promise.resolve();
  });
  expect(socket.actions('consume')).toHaveLength(0);
  expect(socket.actions('produce')).toHaveLength(2);
  expect(tileStream(view.container, BOB_ALIAS).video).toBeNull();

  process.stdout.write('    FIRST_JOINER_PUBLISH=1\n');
});

it('Alice publishes with no carrier, Bob consumes the injected carrier, and both render exact remote tracks (TWO_PEER_BOTH_DIRECTIONS)', async () => {
  previewTracks = [
    [ALICE_LOCAL_AUDIO, ALICE_LOCAL_VIDEO],
    [BOB_LOCAL_AUDIO, BOB_LOCAL_VIDEO],
  ];
  const aliceSocket = new FakeSocket('alice');
  const bobSocket = new FakeSocket('bob');

  // Publish happens on each Join ack with NO carrier of any kind present.
  const alice = await joinAndPublish('alice', aliceSocket, 1);
  const bob = await joinAndPublish('bob', bobSocket, 2);
  expect(produceTracks(aliceSocket)).toEqual([
    ALICE_LOCAL_AUDIO,
    ALICE_LOCAL_VIDEO,
  ]);
  expect(produceTracks(bobSocket)).toEqual([BOB_LOCAL_AUDIO, BOB_LOCAL_VIDEO]);
  expect(aliceSocket.actions('consume')).toHaveLength(0);
  expect(bobSocket.actions('consume')).toHaveLength(0);

  // Now inject the closed carriers through the fake socket seam.
  receive(aliceSocket, 'room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: BOB_ALIAS }],
  });
  receive(aliceSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [
      { alias: BOB_ALIAS, producer_id: PRODUCER_BOB_VIDEO, kind: 'video' },
    ],
  });
  receive(bobSocket, 'room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: ALICE_ALIAS }],
  });
  receive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [
      { alias: ALICE_ALIAS, producer_id: PRODUCER_ALICE_VIDEO, kind: 'video' },
    ],
  });

  // Exact remote track identity at srcObject on BOTH sides.
  await waitFor(() => {
    expect(remoteTrack(tileStream(alice.container, BOB_ALIAS).srcObject)).toBe(
      BOB_REMOTE_TRACK,
    );
    expect(remoteTrack(tileStream(bob.container, ALICE_ALIAS).srcObject)).toBe(
      ALICE_REMOTE_TRACK,
    );
  });
  expect(aliceSocket.actions('consume')[0]?.producer_id).toBe(
    PRODUCER_BOB_VIDEO,
  );
  expect(bobSocket.actions('consume')[0]?.producer_id).toBe(
    PRODUCER_ALICE_VIDEO,
  );
  expect(aliceSocket.actions('consume')).toHaveLength(1);
  expect(bobSocket.actions('consume')).toHaveLength(1);
  expect(aliceSocket.actions('produce')).toHaveLength(2);
  expect(bobSocket.actions('produce')).toHaveLength(2);

  process.stdout.write('    TWO_PEER_BOTH_DIRECTIONS=1\n');
});

it('overlapping carrier events produce exactly one produce per local track (NO_DOUBLE_PUBLISH)', async () => {
  previewTracks = [[ALICE_LOCAL_AUDIO, ALICE_LOCAL_VIDEO]];
  const socket = new FakeSocket('alice');
  const view = await joinAndPublish('alice', socket, 1);
  expect(produceTracks(socket)).toEqual([ALICE_LOCAL_AUDIO, ALICE_LOCAL_VIDEO]);

  // Fire all four events in one synchronous batch: the in-flight guard must
  // hold while the carrier drain awaits the remote attach.
  act(() => {
    socket.receive('room:peers', {
      room_id: ROOM_ID,
      peers: [{ alias: BOB_ALIAS }],
    });
    socket.receive('room:producers', {
      room_id: ROOM_ID,
      producers: [
        { alias: BOB_ALIAS, producer_id: PRODUCER_BOB_VIDEO, kind: 'video' },
      ],
    });
    socket.receive('room:producers', {
      room_id: ROOM_ID,
      producers: [
        { alias: BOB_ALIAS, producer_id: PRODUCER_BOB_VIDEO, kind: 'video' },
      ],
    });
    socket.receive('room:peers', {
      room_id: ROOM_ID,
      peers: [{ alias: BOB_ALIAS }],
    });
  });

  await waitFor(() => {
    expect(remoteTrack(tileStream(view.container, BOB_ALIAS).srcObject)).toBe(
      BOB_REMOTE_TRACK,
    );
  });
  const produce = socket.actions('produce');
  expect(produce).toHaveLength(2);
  expect(produce.filter((action) => action.kind === 'audio')).toHaveLength(1);
  expect(produce.filter((action) => action.kind === 'video')).toHaveLength(1);
  expect(produceTracks(socket)).toEqual([ALICE_LOCAL_AUDIO, ALICE_LOCAL_VIDEO]);

  process.stdout.write('    NO_DOUBLE_PUBLISH=1\n');
});

it('a Consumer consumes the Provider carrier into a real remote tile, not an alias-only tile (CONSUMER_CARRIER_TILE)', async () => {
  previewTracks = [[BOB_LOCAL_AUDIO, BOB_LOCAL_VIDEO]];
  const socket = new FakeSocket('bob');
  // This is the only client in this fixture, so seed the alias counter to
  // model a Provider that already joined: the Consumer's own alias is then
  // BOB_ALIAS and ALICE_ALIAS really is the remote Provider's alias.
  uuidCounter = 1;
  // The Consumer role and its peer id come from the verified booking read —
  // never from a caller-supplied label (TKT-410 R4/AC24, TKT-410e).
  const deps = makeWorld('bob', socket);
  const consumerRead = jest.fn(async () => ({ consumer_id: 'consumer-bob' }));
  const view = render(
    <CallScreen
      roomId={ROOM_ID}
      preview
      deps={{ ...deps, consumerBookingRead: consumerRead }}
    />,
  );
  await waitFor(() => {
    expect(
      view.container.querySelector('video[aria-label="Local video"]'),
    ).not.toBeNull();
  });
  fireEvent.click(within(view.container).getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(
      seenLogs.filter((args) => args[0] === 'CALLSCREEN_JOIN_WIRED'),
    ).toHaveLength(1);
    expect(socket.actions('produce')).toHaveLength(2);
  });
  expect(consumerRead).toHaveBeenCalledTimes(1);

  // room:peers alone feeds only the carrier cross-check. Alias-only tiles
  // stay Provider-only, so the Consumer renders nothing and consumes nothing.
  receive(socket, 'room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: ALICE_ALIAS }],
  });
  expect(tileStream(view.container, ALICE_ALIAS).video).toBeNull();
  expect(socket.actions('consume')).toHaveLength(0);

  // The closed carrier supplies the authoritative producer id and kind.
  receive(socket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [
      { alias: ALICE_ALIAS, producer_id: PRODUCER_ALICE_VIDEO, kind: 'video' },
    ],
  });
  await waitFor(() => {
    expect(remoteTrack(tileStream(view.container, ALICE_ALIAS).srcObject)).toBe(
      ALICE_REMOTE_TRACK,
    );
  });
  expect(socket.actions('consume')).toHaveLength(1);
  expect(socket.actions('consume')[0]?.producer_id).toBe(PRODUCER_ALICE_VIDEO);
  expect(socket.actions('produce')).toHaveLength(2);

  process.stdout.write('    CONSUMER_CARRIER_TILE=1\n');
});
