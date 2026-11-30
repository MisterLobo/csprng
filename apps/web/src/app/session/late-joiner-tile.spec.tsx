/**
 * TKT-207ai — hermetic late-joiner remote tile (single outcome, no venue).
 *
 * Two real `CallScreen` trees share an in-memory fake socket bus. The first
 * joiner publishes its real preview track; the second joiner joins, consumes
 * that producer through the native consume seam and must render a tile whose
 * `srcObject` carries the EXACT track object the seam returned. Every
 * `clientmessage` action is emitted by the real media plane, never faked by
 * the fixture. The marker prints only after every assertion passes.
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

const ROOM_ID = 'late-joiner-room';
const ROUTER_ID = 'router-late-joiner';
const TICKET = 'ticket-late-joiner';
const ALICE_ALIAS = '00000000-0000-4000-8000-000000000001';
const BOB_ALIAS = '00000000-0000-4000-8000-000000000002';
const PRODUCER_ALICE = 'producer-alice-video';
const PRODUCER_ALICE_AUDIO = 'producer-alice-audio';
const PRODUCER_BOB = 'producer-bob-video';
const PRODUCER_BOB_AUDIO = 'producer-bob-audio';

/**
 * The exact object the signalling `consume` ack grants. Identity is asserted:
 * the native consume call must carry THIS object, never device capabilities.
 */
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

interface Track {
  readonly id: string;
  readonly kind: 'audio' | 'video';
  enabled: boolean;
  readyState: 'live' | 'ended';
  stop(): void;
}

function makeTrack(
  id: string,
  kind: 'audio' | 'video',
  // Only the LOCAL tracks model the shared track a producer close can end.
  // Remote tracks are stopped by the tile's drop path (AC4/AC9 restore them).
  endsOnStop = false,
): Track {
  const track: Track = {
    id,
    kind,
    enabled: true,
    readyState: 'live',
    stop: () => {
      if (endsOnStop) track.readyState = 'ended';
    },
  };
  return track;
}

/** The exact objects the consume seam hands back — identity is asserted. */
const ALICE_REMOTE_TRACK = makeTrack('alice-remote-video', 'video');
const ALICE_REMOTE_AUDIO_TRACK = makeTrack('alice-remote-audio', 'audio');
const BOB_REMOTE_TRACK = makeTrack('bob-remote-video', 'video');
const ALICE_LOCAL_TRACK = makeTrack('alice-local-video', 'video', true);
const ALICE_LOCAL_AUDIO_TRACK = makeTrack('alice-local-audio', 'audio', true);
const BOB_LOCAL_TRACK = makeTrack('bob-local-video', 'video', true);

function fakeStream(track: Track): MediaStream {
  return { getTracks: () => [track] } as unknown as MediaStream;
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

/** Native transport with the produce/consume seam mediasoup requires. */
class FakeNativeTransport implements MediaTransportLike {
  closed = false;
  private readonly handlers = new Map<string, NativeMediaHandler>();
  private readonly producedCounts = new Map<string, number>();

  constructor(
    readonly id: string,
    private readonly owner: Owner,
  ) {
    nativeTransports.push(this);
  }

  on(event: 'connect', handler: TransportConnectHandler): void {
    // RtcTransport wires DTLS connect here; the fake acks it on the socket.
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
    stopTracks,
  }: NativeProduceParams): Promise<NativeTrackHandle> {
    const handler = this.handlers.get('produce');
    if (handler === undefined) throw new Error('no native produce listener');
    const real = track as unknown as Track;
    // Faithful mediasoup-client 3.x: a Producer cannot be created from an
    // ended track — the real library rejects with InvalidStateError.
    if (real.readyState === 'ended')
      throw new Error('InvalidStateError: track ended');
    // Distinct opaque ids per kind: the retained-handle map is keyed by id,
    // so audio and video must not collide in the mic toggle case. A republish
    // gets a NEW id, as a fresh server grant would.
    const base =
      this.owner === 'alice'
        ? kind === 'audio'
          ? PRODUCER_ALICE_AUDIO
          : PRODUCER_ALICE
        : kind === 'audio'
          ? PRODUCER_BOB_AUDIO
          : PRODUCER_BOB;
    const count = (this.producedCounts.get(kind) ?? 0) + 1;
    this.producedCounts.set(kind, count);
    const id = count === 1 ? base : `${base}-r${count}`;
    await new Promise<void>((resolve, reject) => {
      handler({ kind, rtpParameters: { track } }, () => resolve(), reject);
    });
    nativeProduced.push({ owner: this.owner, kind, id, stopTracks });
    return {
      id,
      kind,
      track: track as unknown as MediaStreamTrack,
      close: () => {
        producerCloses.push({ owner: this.owner, id });
        // Faithful mediasoup-client: Producer.close() stops the shared track
        // unless it was published with stopTracks:false.
        if (stopTracks !== false) real.stop();
      },
    };
  }

  async consume(params: NativeConsumeParams): Promise<NativeTrackHandle> {
    operationLog.push(
      `${this.owner}:native-consume:${params.producerId ?? ''}`,
    );
    nativeConsumeCalls.push({ owner: this.owner, params });
    const handler = this.handlers.get('consume');
    if (handler === undefined) throw new Error('no native consume listener');
    const producerId = params.producerId ?? '';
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
    const track =
      remoteTrackByProducer.get(producerId) ??
      (producerId === PRODUCER_ALICE ? ALICE_REMOTE_TRACK : BOB_REMOTE_TRACK);
    return {
      id: `consumer-${this.owner}-${producerId}`,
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
    if (event === 'clientmessage' && payload.action === 'consume')
      operationLog.push(
        `${this.owner}:signaling-consume:${String(payload.producer_id ?? '')}`,
      );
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
          producer_id:
            this.owner === 'alice'
              ? payload.kind === 'audio'
                ? PRODUCER_ALICE_AUDIO
                : PRODUCER_ALICE
              : payload.kind === 'audio'
                ? PRODUCER_BOB_AUDIO
                : PRODUCER_BOB,
          kind: payload.kind,
        } as unknown as SignalingAck;
      case 'consume':
        return {
          type: 'consume',
          consumer_id: `consumer-${this.owner}`,
          producer_id: payload.producer_id,
          kind: 'video',
          rtp_parameters: malformedConsumeAck ? {} : GRANTED_RTP_PARAMETERS,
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
/** The world most recently mounted; getUserMedia grants ITS real track. */
let acquirerOwner: Owner = 'alice';
const LOCAL_TRACK_BY_OWNER: Record<Owner, Track> = {
  alice: ALICE_LOCAL_TRACK,
  bob: BOB_LOCAL_TRACK,
};
let seenLogs: unknown[][] = [];
let logSpy: jest.SpyInstance | null = null;
/** Ordered seam log: proves signaling consume precedes native consume. */
let operationLog: string[] = [];
let nativeConsumeCalls: { owner: Owner; params: NativeConsumeParams }[] = [];
/** TKT-207an: transport-wide close must never occur on a mid-call toggle. */
let nativeTransports: FakeNativeTransport[] = [];
/** TKT-207an: per-producer close calls recorded by the retained handle. */
let producerCloses: { owner: Owner; id: string }[] = [];
/** TKT-207an AC11: native produce calls, ids and stopTracks flags, in order. */
let nativeProduced: {
  owner: Owner;
  kind: string;
  id: string;
  stopTracks?: boolean;
}[] = [];
let malformedConsumeAck = false;
/** Per-producer remote tracks injected by the reopen fixtures. */
let remoteTrackByProducer = new Map<string, Track>();
/** One-shot preview override: Alice's real audio+video preview (AC14 reopen). */
let previewStreamFactory: (() => MediaStream) | null = null;

function makeWorld(owner: Owner, socket: FakeSocket): CallScreenDeps {
  // A page may acquire more than once (lobby preview + join guard); every
  // acquisition for that world must grant the SAME real track, never a
  // shifted queue that races the two paths against each other.
  acquirerOwner = owner;
  const connector: SignalingConnector = () => socket;
  return {
    signalingConnector: connector,
    deviceFactory: () => new FakeDevice(owner),
    backendLoader: async () => makeBackend(),
    sessionId: `late-joiner-${owner}`,
    mediaStreamFactory: (track: MediaStreamTrack) =>
      fakeStream(track as unknown as Track),
    bookingRead:
      owner === 'alice'
        ? async () => ({ provider_id: 'provider-alice' })
        : async () => ({ consumer_id: 'consumer-bob' }),
    consumerBookingRead:
      owner === 'alice'
        ? async () => ({ provider_id: 'provider-alice' })
        : async () => ({ consumer_id: 'consumer-bob' }),
    sessionRole: owner === 'alice' ? 'provider' : 'consumer',
  } as unknown as CallScreenDeps;
}

/** The existing VideoTile mute cue — no new component on the wire path. */
function hasMutedDot(element: Element | null): boolean {
  return element?.querySelector('[title="Muted"]') !== null;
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

beforeEach(() => {
  seenLogs = [];
  operationLog = [];
  nativeConsumeCalls = [];
  nativeTransports = [];
  producerCloses = [];
  nativeProduced = [];
  malformedConsumeAck = false;
  remoteTrackByProducer = new Map();
  previewStreamFactory = null;
  const originalLog = console.log.bind(console);
  logSpy = jest
    .spyOn(console, 'log')
    .mockImplementation((...args: unknown[]) => {
      seenLogs.push(args);
      originalLog(...args);
    });
  uuidCounter = 0;
  Object.defineProperty(globalThis.crypto, 'randomUUID', {
    configurable: true,
    writable: true,
    value: () => {
      uuidCounter += 1;
      return `00000000-0000-4000-8000-${String(uuidCounter).padStart(12, '0')}`;
    },
  });
  ALICE_LOCAL_TRACK.enabled = true;
  ALICE_LOCAL_AUDIO_TRACK.enabled = true;
  BOB_LOCAL_TRACK.enabled = true;
  // Teardown stops the shared tracks; every case starts with live ones.
  ALICE_LOCAL_TRACK.readyState = 'live';
  ALICE_LOCAL_AUDIO_TRACK.readyState = 'live';
  BOB_LOCAL_TRACK.readyState = 'live';
  acquirerOwner = 'alice';
  Object.defineProperty(navigator, 'mediaDevices', {
    configurable: true,
    writable: true,
    value: {
      enumerateDevices: async () => [
        { kind: 'videoinput', deviceId: 'cam-1', label: 'Cam', groupId: 'g' },
      ],
      getUserMedia: async () => {
        // The override is sticky: the lobby preview and the join guard may
        // both acquire, and both must see the SAME real audio+video tracks.
        const override = previewStreamFactory;
        return override?.() ?? fakeStream(LOCAL_TRACK_BY_OWNER[acquirerOwner]);
      },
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

it('first joiner produces, late joiner renders a real remote tile (LATE_JOINER_TILE)', async () => {
  const aliceSocket = new FakeSocket('alice');
  const bobSocket = new FakeSocket('bob');
  const alice = render(
    <CallScreen
      roomId={ROOM_ID}
      preview
      deps={makeWorld('alice', aliceSocket)}
    />,
  );
  fireEvent.click(
    within(alice.container).getByRole('button', { name: 'Join' }),
  );
  await waitFor(() => {
    expect(
      within(alice.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });

  const bob = render(
    <CallScreen roomId={ROOM_ID} preview deps={makeWorld('bob', bobSocket)} />,
  );
  fireEvent.click(within(bob.container).getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(
      within(bob.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });

  // Both joins must have reached the wired marker before the server pushes
  // arrive: the real media listeners are registered on that same path.
  await waitFor(() => {
    expect(
      seenLogs.filter((args) => args[0] === 'CALLSCREEN_JOIN_WIRED').length,
    ).toBe(2);
  });

  // The authoritative peer carrier and the closed producer-id carrier are
  // injected through the fake socket seam, never through Signal or Core.
  actReceive(aliceSocket, 'room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: BOB_ALIAS }],
  });
  actReceive(bobSocket, 'room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: ALICE_ALIAS }],
  });
  actReceive(aliceSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [{ alias: BOB_ALIAS, producer_id: PRODUCER_BOB, kind: 'video' }],
  });
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [
      { alias: ALICE_ALIAS, producer_id: PRODUCER_ALICE, kind: 'video' },
    ],
  });

  // The late joiner's tile carries the EXACT object returned by consume.
  await waitFor(() => {
    const bobTile = tileStream(bob.container, ALICE_ALIAS);
    expect(bobTile.video).not.toBeNull();
    expect(
      (
        bobTile.srcObject as { getTracks(): unknown[] } | undefined
      )?.getTracks()[0],
    ).toBe(ALICE_REMOTE_TRACK);
  });
  await waitFor(() => {
    const aliceTile = tileStream(alice.container, BOB_ALIAS);
    expect(
      (
        aliceTile.srcObject as { getTracks(): unknown[] } | undefined
      )?.getTracks()[0],
    ).toBe(BOB_REMOTE_TRACK);
  });

  // Honest streaming: real tagged clientmessage actions with the real local
  // tracks and the carrier's remote producer id.
  const bobProduce = bobSocket.actions('produce');
  expect(bobProduce.length).toBeGreaterThan(0);
  expect(bobProduce[0]?.kind).toBe('video');
  expect(
    (bobProduce[0]?.rtp_parameters as { track?: unknown } | undefined)?.track,
  ).toBe(BOB_LOCAL_TRACK);
  const bobConsume = bobSocket.actions('consume');
  expect(bobConsume.length).toBeGreaterThan(0);
  expect(bobConsume[0]?.producer_id).toBe(PRODUCER_ALICE);
  expect(bobConsume[0]?.transport_id).toBe(`recv-bob`);
  const aliceProduce = aliceSocket.actions('produce');
  expect(
    (aliceProduce[0]?.rtp_parameters as { track?: unknown } | undefined)?.track,
  ).toBe(ALICE_LOCAL_TRACK);
  expect(aliceSocket.actions('consume')[0]?.producer_id).toBe(PRODUCER_BOB);

  // Production-path proof: signaling `consume` is issued FIRST, the native
  // consume call follows, and it carries the server-granted rtp_parameters
  // object BY IDENTITY — never router/device capabilities. The fake does not
  // synthesize the tagged action, so this is the real media-negotiation path.
  const bobSignaling = `bob:signaling-consume:${PRODUCER_ALICE}`;
  const bobNative = `bob:native-consume:${PRODUCER_ALICE}`;
  expect(operationLog.filter((entry) => entry === bobSignaling)).toHaveLength(
    1,
  );
  expect(operationLog.indexOf(bobNative)).toBeGreaterThan(
    operationLog.indexOf(bobSignaling),
  );
  const bobConsumeCall = nativeConsumeCalls.find(
    (call) => call.owner === 'bob' && call.params.producerId === PRODUCER_ALICE,
  );
  expect(bobConsumeCall).toBeDefined();
  expect(bobConsumeCall?.params.id).toBe('consumer-bob');
  expect(bobConsumeCall?.params.kind).toBe('video');
  expect(bobConsumeCall?.params.rtpParameters).toBe(GRANTED_RTP_PARAMETERS);
  expect(bobConsumeCall?.params.rtpParameters).not.toBe(CAPS);

  // Assert-then-print: one exact, four-space-indented marker on stdout.
  process.stdout.write('    LATE_JOINER_TILE=1\n');
});

it('malformed consume ack fails closed without a native consume (CONSUME_ACK_REFUSED)', async () => {
  malformedConsumeAck = true;
  // Bob joins alone here; advance the alias counter so his own alias is not
  // the remote ALICE_ALIAS (which the carrier cross-check must reject).
  uuidCounter = 1;
  const errorSpy = jest
    .spyOn(console, 'error')
    .mockImplementation(() => undefined);
  const bobSocket = new FakeSocket('bob');
  const bob = render(
    <CallScreen roomId={ROOM_ID} preview deps={makeWorld('bob', bobSocket)} />,
  );
  fireEvent.click(within(bob.container).getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(
      within(bob.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });
  await waitFor(() => {
    expect(
      seenLogs.filter((args) => args[0] === 'CALLSCREEN_JOIN_WIRED').length,
    ).toBe(1);
  });

  actReceive(bobSocket, 'room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: ALICE_ALIAS }],
  });
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [
      { alias: ALICE_ALIAS, producer_id: PRODUCER_ALICE, kind: 'video' },
    ],
  });

  // Signaling consume was sent, but the empty rtp_parameters grant is refused
  // before any native consume — no fabricated tile, no device-cap fallback.
  await waitFor(() => {
    expect(
      errorSpy.mock.calls.some((args) =>
        String(args[1] ?? '').includes('rtc: clientmessage refused'),
      ),
    ).toBe(true);
  });
  expect(operationLog).toContain(`bob:signaling-consume:${PRODUCER_ALICE}`);
  expect(
    nativeConsumeCalls.filter(
      (call) => call.params.producerId === PRODUCER_ALICE,
    ),
  ).toHaveLength(0);
  const bobTile = tileStream(bob.container, ALICE_ALIAS);
  expect(
    (
      bobTile.srcObject as { getTracks(): unknown[] } | undefined
    )?.getTracks()[0],
  ).toBeUndefined();
  errorSpy.mockRestore();
});

it('Alice publishes audio and video under one alias; Bob consumes both and renders a video track (ALICE_AUDIO_VIDEO_BOB_GETS_VIDEO_TRACK)', async () => {
  // Alice's REAL preview stream carries both media kinds: the one-shot
  // publish path must emit one tagged produce action per track.
  previewStreamFactory = () =>
    ({
      getTracks: () => [ALICE_LOCAL_AUDIO_TRACK, ALICE_LOCAL_TRACK],
    }) as unknown as MediaStream;
  remoteTrackByProducer.set(PRODUCER_ALICE_AUDIO, ALICE_REMOTE_AUDIO_TRACK);
  remoteTrackByProducer.set(PRODUCER_ALICE, ALICE_REMOTE_TRACK);

  const aliceSocket = new FakeSocket('alice');
  const bobSocket = new FakeSocket('bob');
  const alice = render(
    <CallScreen
      roomId={ROOM_ID}
      preview
      deps={makeWorld('alice', aliceSocket)}
    />,
  );
  fireEvent.click(
    within(alice.container).getByRole('button', { name: 'Join' }),
  );
  await waitFor(() => {
    expect(
      within(alice.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });
  const bob = render(
    <CallScreen roomId={ROOM_ID} preview deps={makeWorld('bob', bobSocket)} />,
  );
  fireEvent.click(within(bob.container).getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(
      within(bob.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });
  await waitFor(() => {
    expect(
      seenLogs.filter((args) => args[0] === 'CALLSCREEN_JOIN_WIRED').length,
    ).toBe(2);
  });

  actReceive(bobSocket, 'room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: ALICE_ALIAS }],
  });
  // One alias, TWO producers — Signal sorts by (alias, producer_id), not by
  // kind, so an implementation that skips the second producer goes blank.
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [
      { alias: ALICE_ALIAS, producer_id: PRODUCER_ALICE_AUDIO, kind: 'audio' },
      { alias: ALICE_ALIAS, producer_id: PRODUCER_ALICE, kind: 'video' },
    ],
  });

  // Alice really published both tracks from her preview.
  await waitFor(() => {
    const kinds = aliceSocket.actions('produce').map((entry) => entry.kind);
    expect(kinds).toContain('audio');
    expect(kinds).toContain('video');
  });
  const publishedTracks = aliceSocket
    .actions('produce')
    .map(
      (entry) =>
        (entry.rtp_parameters as { track?: unknown } | undefined)?.track,
    );
  expect(publishedTracks).toContain(ALICE_LOCAL_AUDIO_TRACK);
  expect(publishedTracks).toContain(ALICE_LOCAL_TRACK);

  // Bob's ONE tile for Alice carries BOTH native tracks, including video.
  await waitFor(() => {
    const bobTile = tileStream(bob.container, ALICE_ALIAS);
    const tracks =
      (
        bobTile.srcObject as { getTracks(): Track[] } | undefined
      )?.getTracks() ?? [];
    expect(tracks).toContain(ALICE_REMOTE_AUDIO_TRACK);
    expect(tracks).toContain(ALICE_REMOTE_TRACK);
  });
  expect(tileStream(bob.container, ALICE_ALIAS).video).not.toBeNull();
  expect(
    bob.container.querySelectorAll(`[data-participant-id="${ALICE_ALIAS}"]`),
  ).toHaveLength(1);

  process.stdout.write('    ALICE_VIDEO_TRACK_PRESENT=1\n');
});

it('an audio-only remote peer renders the avatar/off state, not a blank video (AUDIO_ONLY_REMOTE_RENDERS_AVATAR)', async () => {
  // Bob's own alias must not collide with Alice's carrier alias.
  uuidCounter = 1;
  remoteTrackByProducer.set(PRODUCER_ALICE_AUDIO, ALICE_REMOTE_AUDIO_TRACK);

  const bobSocket = new FakeSocket('bob');
  const bob = render(
    <CallScreen roomId={ROOM_ID} preview deps={makeWorld('bob', bobSocket)} />,
  );
  fireEvent.click(within(bob.container).getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(
      within(bob.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });
  await waitFor(() => {
    expect(
      seenLogs.filter((args) => args[0] === 'CALLSCREEN_JOIN_WIRED').length,
    ).toBe(1);
  });

  actReceive(bobSocket, 'room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: ALICE_ALIAS }],
  });
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [
      { alias: ALICE_ALIAS, producer_id: PRODUCER_ALICE_AUDIO, kind: 'audio' },
    ],
  });

  // The audio track IS really consumed, but with no video track the tile
  // must show the avatar/off state and mount no <video> at all.
  await waitFor(() => {
    const tile = bob.container.querySelector(
      `[data-participant-id="${ALICE_ALIAS}"]`,
    );
    expect(tile).not.toBeNull();
    expect(tile?.querySelector('video')).toBeNull();
    expect(tile?.querySelector('[role="img"]')).not.toBeNull();
  });
  expect(
    nativeConsumeCalls.some(
      (call) => call.params.producerId === PRODUCER_ALICE_AUDIO,
    ),
  ).toBe(true);

  process.stdout.write('    AUDIO_ONLY_REMOTE_AVATAR=1\n');
});

it('a later full snapshot adding the missing video producer upgrades the tile in place (SNAPSHOT_UPGRADE_ADDS_MISSING_VIDEO_TRACK)', async () => {
  uuidCounter = 1;
  remoteTrackByProducer.set(PRODUCER_ALICE_AUDIO, ALICE_REMOTE_AUDIO_TRACK);
  remoteTrackByProducer.set(PRODUCER_ALICE, ALICE_REMOTE_TRACK);

  const bobSocket = new FakeSocket('bob');
  const bob = render(
    <CallScreen roomId={ROOM_ID} preview deps={makeWorld('bob', bobSocket)} />,
  );
  fireEvent.click(within(bob.container).getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(
      within(bob.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });
  await waitFor(() => {
    expect(
      seenLogs.filter((args) => args[0] === 'CALLSCREEN_JOIN_WIRED').length,
    ).toBe(1);
  });

  actReceive(bobSocket, 'room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: ALICE_ALIAS }],
  });
  // First snapshot: audio only — the tile starts on the avatar/off state.
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [
      { alias: ALICE_ALIAS, producer_id: PRODUCER_ALICE_AUDIO, kind: 'audio' },
    ],
  });
  await waitFor(() => {
    const tile = bob.container.querySelector(
      `[data-participant-id="${ALICE_ALIAS}"]`,
    );
    expect(tile).not.toBeNull();
    expect(tile?.querySelector('video')).toBeNull();
  });
  const originalTile = bob.container.querySelector(
    `[data-participant-id="${ALICE_ALIAS}"]`,
  );

  // A LATER FULL snapshot adds that alias's video producer. The old code
  // skipped it because the alias was already in remoteStreams.
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [
      { alias: ALICE_ALIAS, producer_id: PRODUCER_ALICE_AUDIO, kind: 'audio' },
      { alias: ALICE_ALIAS, producer_id: PRODUCER_ALICE, kind: 'video' },
    ],
  });
  await waitFor(() => {
    const tile = bob.container.querySelector(
      `[data-participant-id="${ALICE_ALIAS}"]`,
    );
    expect(tile?.querySelector('video')).not.toBeNull();
    const tracks =
      (
        tile?.querySelector('video') as
          | (HTMLVideoElement & {
              srcObject: { getTracks(): Track[] };
            })
          | null
      )?.srcObject?.getTracks() ?? [];
    expect(tracks).toContain(ALICE_REMOTE_AUDIO_TRACK);
    expect(tracks).toContain(ALICE_REMOTE_TRACK);
  });

  // No stuck alias: the SAME tile node carried the upgrade, and no duplicate
  // tile was created for the peer.
  expect(
    bob.container.querySelector(`[data-participant-id="${ALICE_ALIAS}"]`),
  ).toBe(originalTile);
  expect(
    bob.container.querySelectorAll(`[data-participant-id="${ALICE_ALIAS}"]`),
  ).toHaveLength(1);

  process.stdout.write('    SNAPSHOT_UPGRADE=1\n');
});

/** Synchronous server push to a fake socket (no timer, no venue). */
function actReceive(socket: FakeSocket, event: string, payload: unknown): void {
  act(() => {
    socket.receive(event, payload);
  });
}

it('the in-call camera toggle closes and republishes the real video producer while keeping the local track bit (CAMERA_TOGGLE_CLOSES_AND_REPUBLISHES_PRODUCER)', async () => {
  const aliceSocket = new FakeSocket('alice');
  const alice = render(
    <CallScreen
      roomId={ROOM_ID}
      preview
      deps={makeWorld('alice', aliceSocket)}
    />,
  );
  fireEvent.click(
    within(alice.container).getByRole('button', { name: 'Join' }),
  );
  await waitFor(() => {
    expect(
      within(alice.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });
  await waitFor(() => {
    expect(aliceSocket.actions('produce').length).toBeGreaterThan(0);
  });
  const controls = within(alice.container).getByRole('toolbar', {
    name: 'Call controls',
  });
  const camera = within(controls).getByRole('button', { name: 'Camera' });
  expect(ALICE_LOCAL_TRACK.enabled).toBe(true);
  expect(camera.getAttribute('aria-pressed')).toBe('true');

  fireEvent.click(camera);
  await waitFor(() => {
    expect(aliceSocket.actions('close_producer')).toHaveLength(1);
  });
  const closing = aliceSocket.actions('close_producer')[0];
  // The closed action carries an opaque id and NOTHING else — no kind, alias,
  // mute boolean, peer or tenant field.
  expect(Object.keys(closing).sort()).toEqual(['action', 'producer_id']);
  expect(closing.action).toBe('close_producer');
  expect(closing.producer_id).toBe(PRODUCER_ALICE);
  expect(producerCloses).toEqual([{ owner: 'alice', id: PRODUCER_ALICE }]);
  // TKT-207am R8 local half stays green: real bit flipped, local avatar shown.
  expect(ALICE_LOCAL_TRACK.enabled).toBe(false);
  expect(camera.getAttribute('aria-pressed')).toBe('false');
  const localTile = alice.container.querySelector(
    '[data-participant-id="local"]',
  );
  expect(localTile?.querySelector('[role="img"]')).not.toBeNull();
  // A per-producer close is never a transport-wide close.
  expect(nativeTransports.some((transport) => transport.closed)).toBe(false);

  const before = aliceSocket.actions('produce').length;
  fireEvent.click(camera);
  await waitFor(() => {
    expect(aliceSocket.actions('produce').length).toBe(before + 1);
  });
  const republished = aliceSocket.actions('produce').at(-1);
  expect(republished?.kind).toBe('video');
  expect(
    (republished?.rtp_parameters as { track?: unknown } | undefined)?.track,
  ).toBe(ALICE_LOCAL_TRACK);
  // Camera-on does not emit a second removal.
  expect(aliceSocket.actions('close_producer')).toHaveLength(1);
  expect(ALICE_LOCAL_TRACK.enabled).toBe(true);
  expect(camera.getAttribute('aria-pressed')).toBe('true');
  expect(nativeTransports.some((transport) => transport.closed)).toBe(false);

  process.stdout.write('    CAMERA_TOGGLE_CARRIER=1\n');
});

it('the same remote tile switches to the avatar on video-descriptor removal and regains a real video track on re-add (CAMERA_TOGGLE_REMOVES_AND_RESTORES_REMOTE_VIDEO)', async () => {
  uuidCounter = 1;
  remoteTrackByProducer.set(PRODUCER_ALICE_AUDIO, ALICE_REMOTE_AUDIO_TRACK);
  remoteTrackByProducer.set(PRODUCER_ALICE, ALICE_REMOTE_TRACK);
  const bobSocket = new FakeSocket('bob');
  const bob = render(
    <CallScreen roomId={ROOM_ID} preview deps={makeWorld('bob', bobSocket)} />,
  );
  fireEvent.click(within(bob.container).getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(
      within(bob.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });
  await waitFor(() => {
    expect(
      seenLogs.filter((args) => args[0] === 'CALLSCREEN_JOIN_WIRED'),
    ).toHaveLength(1);
  });

  actReceive(bobSocket, 'room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: ALICE_ALIAS }],
  });
  const audioDescriptor = {
    alias: ALICE_ALIAS,
    producer_id: PRODUCER_ALICE_AUDIO,
    kind: 'audio',
  };
  const videoDescriptor = {
    alias: ALICE_ALIAS,
    producer_id: PRODUCER_ALICE,
    kind: 'video',
  };
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [audioDescriptor, videoDescriptor],
  });
  await waitFor(() => {
    const tile = tileStream(bob.container, ALICE_ALIAS);
    expect(tile.video).not.toBeNull();
    expect(
      (tile.srcObject as { getTracks(): Track[] } | undefined)?.getTracks(),
    ).toContain(ALICE_REMOTE_TRACK);
  });
  const originalTile = bob.container.querySelector(
    `[data-participant-id="${ALICE_ALIAS}"]`,
  );
  expect(originalTile).not.toBeNull();

  // Authoritative FULL snapshot with only that alias's video descriptor gone.
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [audioDescriptor],
  });
  await waitFor(() => {
    const tile = bob.container.querySelector(
      `[data-participant-id="${ALICE_ALIAS}"]`,
    );
    expect(tile?.querySelector('video')).toBeNull();
    expect(tile?.querySelector('[role="img"]')).not.toBeNull();
  });
  expect(
    bob.container.querySelector(`[data-participant-id="${ALICE_ALIAS}"]`),
  ).toBe(originalTile);
  expect(
    bob.container.querySelectorAll(`[data-participant-id="${ALICE_ALIAS}"]`),
  ).toHaveLength(1);

  // A later FULL snapshot re-adds the real video descriptor to the SAME tile.
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [audioDescriptor, videoDescriptor],
  });
  await waitFor(() => {
    const tile = tileStream(bob.container, ALICE_ALIAS);
    expect(tile.video).not.toBeNull();
    expect(
      (tile.srcObject as { getTracks(): Track[] } | undefined)?.getTracks(),
    ).toContain(ALICE_REMOTE_TRACK);
  });
  expect(
    bob.container.querySelector(`[data-participant-id="${ALICE_ALIAS}"]`),
  ).toBe(originalTile);
  expect(
    bob.container.querySelectorAll(`[data-participant-id="${ALICE_ALIAS}"]`),
  ).toHaveLength(1);

  process.stdout.write('    CAMERA_TOGGLE_ECHO=1\n');
});

it('the in-call mic toggle closes and republishes the real audio producer while keeping the local track bit (MIC_TOGGLE_CLOSES_AND_REPUBLISHES_AUDIO_PRODUCER)', async () => {
  previewStreamFactory = () =>
    ({
      getTracks: () => [ALICE_LOCAL_AUDIO_TRACK, ALICE_LOCAL_TRACK],
    }) as unknown as MediaStream;
  const aliceSocket = new FakeSocket('alice');
  const alice = render(
    <CallScreen
      roomId={ROOM_ID}
      preview
      deps={makeWorld('alice', aliceSocket)}
    />,
  );
  fireEvent.click(
    within(alice.container).getByRole('button', { name: 'Join' }),
  );
  await waitFor(() => {
    expect(
      within(alice.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });
  await waitFor(() => {
    expect(aliceSocket.actions('produce').map((entry) => entry.kind)).toEqual(
      expect.arrayContaining(['audio', 'video']),
    );
  });
  const controls = within(alice.container).getByRole('toolbar', {
    name: 'Call controls',
  });
  const mute = within(controls).getByRole('button', { name: 'Mute' });
  expect(ALICE_LOCAL_AUDIO_TRACK.enabled).toBe(true);

  fireEvent.click(mute);
  await waitFor(() => {
    expect(aliceSocket.actions('close_producer')).toHaveLength(1);
  });
  const closing = aliceSocket.actions('close_producer')[0];
  expect(Object.keys(closing).sort()).toEqual(['action', 'producer_id']);
  expect(closing.action).toBe('close_producer');
  expect(closing.producer_id).toBe(PRODUCER_ALICE_AUDIO);
  expect(producerCloses).toEqual([
    { owner: 'alice', id: PRODUCER_ALICE_AUDIO },
  ]);
  expect(ALICE_LOCAL_AUDIO_TRACK.enabled).toBe(false);
  expect(mute.getAttribute('aria-pressed')).toBe('true');
  const localTile = alice.container.querySelector(
    '[data-participant-id="local"]',
  );
  expect(localTile?.querySelector('[title="Muted"]')).not.toBeNull();
  expect(nativeTransports.some((transport) => transport.closed)).toBe(false);

  const before = aliceSocket.actions('produce').length;
  fireEvent.click(mute);
  await waitFor(() => {
    expect(aliceSocket.actions('produce').length).toBe(before + 1);
  });
  const republished = aliceSocket.actions('produce').at(-1);
  expect(republished?.kind).toBe('audio');
  expect(
    (republished?.rtp_parameters as { track?: unknown } | undefined)?.track,
  ).toBe(ALICE_LOCAL_AUDIO_TRACK);
  expect(aliceSocket.actions('close_producer')).toHaveLength(1);
  expect(ALICE_LOCAL_AUDIO_TRACK.enabled).toBe(true);
  expect(mute.getAttribute('aria-pressed')).toBe('false');
  expect(nativeTransports.some((transport) => transport.closed)).toBe(false);

  process.stdout.write('    MIC_TOGGLE_CARRIER=1\n');
});

it('the same remote tile shows the mute dot on audio-descriptor absence and regains a real audio track on re-add (MIC_TOGGLE_SHOWS_REMOTE_MUTE_INDICATOR)', async () => {
  uuidCounter = 1;
  remoteTrackByProducer.set(PRODUCER_ALICE_AUDIO, ALICE_REMOTE_AUDIO_TRACK);
  remoteTrackByProducer.set(PRODUCER_ALICE, ALICE_REMOTE_TRACK);
  const bobSocket = new FakeSocket('bob');
  const bob = render(
    <CallScreen roomId={ROOM_ID} preview deps={makeWorld('bob', bobSocket)} />,
  );
  fireEvent.click(within(bob.container).getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(
      within(bob.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });
  await waitFor(() => {
    expect(
      seenLogs.filter((args) => args[0] === 'CALLSCREEN_JOIN_WIRED'),
    ).toHaveLength(1);
  });

  actReceive(bobSocket, 'room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: ALICE_ALIAS }],
  });
  const audioDescriptor = {
    alias: ALICE_ALIAS,
    producer_id: PRODUCER_ALICE_AUDIO,
    kind: 'audio',
  };
  const videoDescriptor = {
    alias: ALICE_ALIAS,
    producer_id: PRODUCER_ALICE,
    kind: 'video',
  };
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [audioDescriptor, videoDescriptor],
  });
  await waitFor(() => {
    const tile = bob.container.querySelector(
      `[data-participant-id="${ALICE_ALIAS}"]`,
    );
    expect(hasMutedDot(tile)).toBe(false);
    expect(
      (
        tileStream(bob.container, ALICE_ALIAS).srcObject as
          | { getTracks(): Track[] }
          | undefined
      )?.getTracks(),
    ).toContain(ALICE_REMOTE_AUDIO_TRACK);
  });
  const originalTile = bob.container.querySelector(
    `[data-participant-id="${ALICE_ALIAS}"]`,
  );

  // The authoritative snapshot drops ONLY the audio descriptor.
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [videoDescriptor],
  });
  await waitFor(() => {
    const tile = bob.container.querySelector(
      `[data-participant-id="${ALICE_ALIAS}"]`,
    );
    expect(hasMutedDot(tile)).toBe(true);
    expect(
      (
        tileStream(bob.container, ALICE_ALIAS).srcObject as
          | { getTracks(): Track[] }
          | undefined
      )?.getTracks(),
    ).not.toContain(ALICE_REMOTE_AUDIO_TRACK);
  });
  expect(
    bob.container.querySelector(`[data-participant-id="${ALICE_ALIAS}"]`),
  ).toBe(originalTile);

  // Re-adding the audio descriptor clears the SAME tile's mute dot.
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [audioDescriptor, videoDescriptor],
  });
  await waitFor(() => {
    const tile = bob.container.querySelector(
      `[data-participant-id="${ALICE_ALIAS}"]`,
    );
    expect(hasMutedDot(tile)).toBe(false);
    expect(
      (
        tileStream(bob.container, ALICE_ALIAS).srcObject as
          | { getTracks(): Track[] }
          | undefined
      )?.getTracks(),
    ).toContain(ALICE_REMOTE_AUDIO_TRACK);
  });
  expect(
    bob.container.querySelector(`[data-participant-id="${ALICE_ALIAS}"]`),
  ).toBe(originalTile);

  process.stdout.write('    MIC_TOGGLE_MUTE_ECHO=1\n');
});

it('a camera toggle keeps the shared real track alive across producer close and republishes it with a new id (CAMERA_TOGGLE_SHARED_TRACK_SURVIVES_CLOSE)', async () => {
  uuidCounter = 1;
  remoteTrackByProducer.set(PRODUCER_ALICE_AUDIO, ALICE_REMOTE_AUDIO_TRACK);
  remoteTrackByProducer.set(PRODUCER_ALICE, ALICE_REMOTE_TRACK);
  const aliceSocket = new FakeSocket('alice');
  const bobSocket = new FakeSocket('bob');
  const alice = render(
    <CallScreen
      roomId={ROOM_ID}
      preview
      deps={makeWorld('alice', aliceSocket)}
    />,
  );
  fireEvent.click(
    within(alice.container).getByRole('button', { name: 'Join' }),
  );
  await waitFor(() => {
    expect(
      within(alice.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });
  await waitFor(() => {
    expect(aliceSocket.actions('produce').length).toBeGreaterThan(0);
  });
  const bob = render(
    <CallScreen roomId={ROOM_ID} preview deps={makeWorld('bob', bobSocket)} />,
  );
  fireEvent.click(within(bob.container).getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(
      within(bob.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });
  await waitFor(() => {
    // Both CallScreens join: Alice (camera toggler) and Bob (observer).
    expect(
      seenLogs.filter((args) => args[0] === 'CALLSCREEN_JOIN_WIRED').length,
    ).toBeGreaterThanOrEqual(2);
  });

  actReceive(bobSocket, 'room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: ALICE_ALIAS }],
  });
  const audioDescriptor = {
    alias: ALICE_ALIAS,
    producer_id: PRODUCER_ALICE_AUDIO,
    kind: 'audio',
  };
  const videoDescriptor = {
    alias: ALICE_ALIAS,
    producer_id: PRODUCER_ALICE,
    kind: 'video',
  };
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [audioDescriptor, videoDescriptor],
  });
  await waitFor(() => {
    const tile = tileStream(bob.container, ALICE_ALIAS);
    expect(tile.video).not.toBeNull();
    expect(
      (tile.srcObject as { getTracks(): Track[] } | undefined)?.getTracks(),
    ).toContain(ALICE_REMOTE_TRACK);
  });
  const originalTile = bob.container.querySelector(
    `[data-participant-id="${ALICE_ALIAS}"]`,
  );
  expect(originalTile).not.toBeNull();

  const controls = within(alice.container).getByRole('toolbar', {
    name: 'Call controls',
  });
  const camera = within(controls).getByRole('button', { name: 'Camera' });
  expect(camera.getAttribute('aria-pressed')).toBe('true');

  // Camera-off: the real track is disabled locally but NOT ended by the
  // producer close — a faithful mediasoup fake would end it by default.
  fireEvent.click(camera);
  await waitFor(() => {
    expect(aliceSocket.actions('close_producer')).toHaveLength(1);
  });
  expect(aliceSocket.actions('close_producer')[0]?.producer_id).toBe(
    PRODUCER_ALICE,
  );
  expect(producerCloses).toEqual([{ owner: 'alice', id: PRODUCER_ALICE }]);
  expect(ALICE_LOCAL_TRACK.enabled).toBe(false);
  expect(ALICE_LOCAL_TRACK.readyState).toBe('live');
  const localOff = alice.container.querySelector(
    '[data-participant-id="local"]',
  );
  expect(localOff?.querySelector('[role="img"]')).not.toBeNull();
  expect(localOff?.querySelector('video')).toBeNull();
  expect(nativeTransports.some((transport) => transport.closed)).toBe(false);

  // The authoritative removal snapshot drops that alias's video descriptor.
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [audioDescriptor],
  });
  await waitFor(() => {
    const tile = bob.container.querySelector(
      `[data-participant-id="${ALICE_ALIAS}"]`,
    );
    expect(tile?.querySelector('video')).toBeNull();
    expect(tile?.querySelector('[role="img"]')).not.toBeNull();
  });
  expect(
    bob.container.querySelector(`[data-participant-id="${ALICE_ALIAS}"]`),
  ).toBe(originalTile);
  expect(
    bob.container.querySelectorAll(`[data-participant-id="${ALICE_ALIAS}"]`),
  ).toHaveLength(1);

  // Camera-on: republish the SAME live track under a NEW producer id.
  const before = aliceSocket.actions('produce').length;
  fireEvent.click(camera);
  await waitFor(() => {
    expect(aliceSocket.actions('produce').length).toBe(before + 1);
  });
  const aliceVideoProduces = nativeProduced.filter(
    (entry) => entry.owner === 'alice' && entry.kind === 'video',
  );
  expect(aliceVideoProduces).toHaveLength(2);
  expect(aliceVideoProduces.every((entry) => entry.stopTracks === false)).toBe(
    true,
  );
  expect(aliceVideoProduces[0]?.id).toBe(PRODUCER_ALICE);
  const republishedId = aliceVideoProduces[1]?.id;
  expect(republishedId).toBeDefined();
  expect(republishedId).not.toBe(PRODUCER_ALICE);
  const republished = aliceSocket.actions('produce').at(-1);
  expect(republished?.kind).toBe('video');
  expect(
    (republished?.rtp_parameters as { track?: unknown } | undefined)?.track,
  ).toBe(ALICE_LOCAL_TRACK);
  // No second close: only the off toggle removed a producer.
  expect(aliceSocket.actions('close_producer')).toHaveLength(1);
  expect(producerCloses).toHaveLength(1);
  expect(ALICE_LOCAL_TRACK.enabled).toBe(true);
  expect(ALICE_LOCAL_TRACK.readyState).toBe('live');
  expect(camera.getAttribute('aria-pressed')).toBe('true');
  expect(nativeTransports.some((transport) => transport.closed)).toBe(false);
  await waitFor(() => {
    const local = tileStream(alice.container, 'local');
    expect(local.video).not.toBeNull();
    expect(
      (local.srcObject as { getTracks(): Track[] } | undefined)?.getTracks(),
    ).toContain(ALICE_LOCAL_TRACK);
  });

  // A later FULL snapshot re-adds the republished video to the SAME tile.
  remoteTrackByProducer.set(republishedId as string, ALICE_REMOTE_TRACK);
  actReceive(bobSocket, 'room:producers', {
    room_id: ROOM_ID,
    producers: [
      audioDescriptor,
      { ...videoDescriptor, producer_id: republishedId },
    ],
  });
  await waitFor(() => {
    const tile = tileStream(bob.container, ALICE_ALIAS);
    expect(tile.video).not.toBeNull();
    expect(
      (tile.srcObject as { getTracks(): Track[] } | undefined)?.getTracks(),
    ).toContain(ALICE_REMOTE_TRACK);
  });
  expect(
    bob.container.querySelector(`[data-participant-id="${ALICE_ALIAS}"]`),
  ).toBe(originalTile);
  expect(
    bob.container.querySelectorAll(`[data-participant-id="${ALICE_ALIAS}"]`),
  ).toHaveLength(1);

  process.stdout.write('    CAMERA_TOGGLE_TRACK_SURVIVES=1\n');
});
