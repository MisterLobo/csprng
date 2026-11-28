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
const PRODUCER_BOB = 'producer-bob-video';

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
  stop(): void;
}

function makeTrack(id: string, kind: 'audio' | 'video'): Track {
  return { id, kind, stop: () => undefined };
}

/** The exact objects the consume seam hands back — identity is asserted. */
const ALICE_REMOTE_TRACK = makeTrack('alice-remote-video', 'video');
const BOB_REMOTE_TRACK = makeTrack('bob-remote-video', 'video');
const ALICE_LOCAL_TRACK = makeTrack('alice-local-video', 'video');
const BOB_LOCAL_TRACK = makeTrack('bob-local-video', 'video');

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

  constructor(
    readonly id: string,
    private readonly owner: Owner,
  ) {}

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
  }: NativeProduceParams): Promise<NativeTrackHandle> {
    const handler = this.handlers.get('produce');
    if (handler === undefined) throw new Error('no native produce listener');
    const id = this.owner === 'alice' ? PRODUCER_ALICE : PRODUCER_BOB;
    await new Promise<void>((resolve, reject) => {
      handler({ kind, rtpParameters: { track } }, () => resolve(), reject);
    });
    return { id, kind, track: track as unknown as MediaStreamTrack };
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
      producerId === PRODUCER_ALICE ? ALICE_REMOTE_TRACK : BOB_REMOTE_TRACK;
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
          producer_id: this.owner === 'alice' ? PRODUCER_ALICE : PRODUCER_BOB,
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
let localTrackQueue: Track[] = [];
let seenLogs: unknown[][] = [];
let logSpy: jest.SpyInstance | null = null;
/** Ordered seam log: proves signaling consume precedes native consume. */
let operationLog: string[] = [];
let nativeConsumeCalls: { owner: Owner; params: NativeConsumeParams }[] = [];
let malformedConsumeAck = false;

function makeWorld(owner: Owner, socket: FakeSocket): CallScreenDeps {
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
  malformedConsumeAck = false;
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
  localTrackQueue = [ALICE_LOCAL_TRACK, BOB_LOCAL_TRACK];
  Object.defineProperty(navigator, 'mediaDevices', {
    configurable: true,
    writable: true,
    value: {
      enumerateDevices: async () => [
        { kind: 'videoinput', deviceId: 'cam-1', label: 'Cam', groupId: 'g' },
      ],
      getUserMedia: async () =>
        fakeStream(localTrackQueue.shift() ?? ALICE_LOCAL_TRACK),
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

/** Synchronous server push to a fake socket (no timer, no venue). */
function actReceive(socket: FakeSocket, event: string, payload: unknown): void {
  act(() => {
    socket.receive(event, payload);
  });
}
