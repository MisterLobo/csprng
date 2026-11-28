/**
 * TKT-410a — real media negotiation, hermetic (no venue, no browser RTC).
 *
 * Every case runs the device-driven media plane against a fake SignalingSocket
 * and a fake device factory. The socket records emits and returns the Signal
 * server's tagged acks; the fake device records the transport parameters it
 * was given and exposes the `connect` handlers the RtcTransport wires. No
 * getUserMedia, MediaStream, port, credential or service is touched.
 *
 * Each case emits ONE distinctive marker after its assertions. Jest's default
 * reporter indents `console.log` by four spaces, which is the AC's guard.
 */

import type { types } from 'mediasoup-client';
import {
  createMediaPlane,
  readJoinMediaAck,
  type JoinTransportParams,
  type MediaDeviceLike,
  type MediaPlane,
} from '@/lib/rtc/media-negotiation';
import type {
  MediaTransportLike,
  SignalingAck,
  SignalingSocket,
  TransportConnectHandler,
} from '@/lib/rtc/transport';

const ROUTER_CAPS = {
  codecs: [
    {
      mimeType: 'audio/OPUS',
      kind: 'audio',
      clockRate: 48000,
      channels: 2,
      parameters: {},
    },
  ],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

/** Decoy: the dev stub's empty caps must never reach the real device. */
const EMPTY_CAPS = {
  codecs: [],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

const SEND_ID = 'srv-send-410a';
const RECV_ID = 'srv-recv-410a';
const REMOTE_PRODUCER_ID = 'peer-producer-410a';
const LOCAL_PRODUCER_ID = 'local-producer-410a';
const CONSUMER_ID = 'local-consumer-410a';
const DTLS = {
  role: 'client',
  fingerprints: [{ algorithm: 'sha-256', value: 'AB:CD:EF' }],
} as unknown as types.DtlsParameters;
const RTP_PARAMETERS = {
  codecs: [{ payloadType: 111, mimeType: 'audio/OPUS' }],
};
const SDP = 'v=0\r\no=- 410a 410a IN IP4 127.0.0.1\r\n';

function transportParams(id: string): JoinTransportParams {
  return {
    transport_id: id,
    ice_parameters: {
      usernameFragment: `ufrag-${id}`,
      password: `pwd-${id}`,
    },
    ice_candidates: [
      {
        foundation: '1',
        priority: 2130706431,
        ip: '127.0.0.1',
        protocol: 'udp',
        port: 5004,
        type: 'host',
      },
    ],
    dtls_parameters: DTLS,
    dtls_fingerprints: [{ algorithm: 'sha-256', value: 'AB:CD:EF' }],
  } as unknown as JoinTransportParams;
}

const JOIN_ACK = {
  type: 'join',
  router_id: 'router-410a',
  rtp_capabilities: ROUTER_CAPS,
  producer_transport: transportParams(SEND_ID),
  consumer_transport: transportParams(RECV_ID),
};

class FakeTransport implements MediaTransportLike {
  closed = false;
  readonly handlers: TransportConnectHandler[] = [];

  constructor(readonly id: string) {}

  on(event: 'connect', handler: TransportConnectHandler): void {
    if (event === 'connect') this.handlers.push(handler);
  }

  close(): void {
    this.closed = true;
  }

  /**
   * Drive the server's DTLS connect over the wired handler. This fixture
   * models a handler-driven transport (no explicit `connect` method), so
   * `createMediaPlane` leaves it to this explicit event trigger.
   */
  triggerConnect(dtlsParameters: types.DtlsParameters): void {
    for (const handler of this.handlers) {
      handler(
        { dtlsParameters },
        () => undefined,
        (error: Error) => {
          throw error;
        },
      );
    }
  }
}

class FakeDevice implements MediaDeviceLike {
  loaded = false;
  readonly loadCalls: types.RtpCapabilities[] = [];
  sendTransport: FakeTransport | null = null;
  recvTransport: FakeTransport | null = null;
  sendParams: JoinTransportParams | null = null;
  recvParams: JoinTransportParams | null = null;

  async load(options: {
    routerRtpCapabilities: types.RtpCapabilities;
  }): Promise<void> {
    this.loadCalls.push(options.routerRtpCapabilities);
    this.loaded = true;
  }

  get rtpCapabilities(): types.RtpCapabilities {
    return ROUTER_CAPS;
  }

  createSendTransport(params: JoinTransportParams): MediaTransportLike {
    this.sendParams = params;
    this.sendTransport = new FakeTransport(params.transport_id);
    return this.sendTransport;
  }

  createRecvTransport(params: JoinTransportParams): MediaTransportLike {
    this.recvParams = params;
    this.recvTransport = new FakeTransport(params.transport_id);
    return this.recvTransport;
  }
}

class FakeSocket implements SignalingSocket {
  connected = true;
  readonly emitted: { event: string; payload: Record<string, unknown> }[] = [];
  private readonly listeners = new Map<
    string,
    ((...args: unknown[]) => void)[]
  >();

  emit(
    event: string,
    payload: Record<string, unknown>,
    ack?: (response: SignalingAck) => void,
  ): void {
    this.emitted.push({ event, payload });
    ack?.(this.response(event, payload) as unknown as SignalingAck);
  }

  on(event: string, listener: (...args: unknown[]) => void): void {
    const existing = this.listeners.get(event) ?? [];
    existing.push(listener);
    this.listeners.set(event, existing);
  }

  close(): void {
    this.connected = false;
  }

  private response(
    event: string,
    payload: Record<string, unknown>,
  ): Record<string, unknown> {
    if (event !== 'clientmessage') return { type: 'ack' };
    switch (payload.action) {
      case 'connect_producer_transport':
      case 'connect_consumer_transport':
        return {
          type: 'transport_connected',
          transport_id: payload.transport_id,
        };
      case 'produce':
        return {
          type: 'produce',
          producer_id: LOCAL_PRODUCER_ID,
          kind: payload.kind,
        };
      case 'consume':
        return {
          type: 'consume',
          consumer_id: CONSUMER_ID,
          producer_id: payload.producer_id,
          kind: 'audio',
          rtp_parameters: RTP_PARAMETERS,
        };
      default:
        return { type: 'error', error: 'unexpected action' };
    }
  }
}

interface World {
  readonly socket: FakeSocket;
  readonly device: FakeDevice;
  readonly plane: MediaPlane;
}

async function makeWorld(): Promise<World> {
  const socket = new FakeSocket();
  const device = new FakeDevice();
  const plane = await createMediaPlane({
    ack: readJoinMediaAck(JOIN_ACK),
    capabilities: EMPTY_CAPS,
    socket,
    deviceFactory: () => device,
  });
  return { socket, device, plane };
}

function clientMessages(world: World): Record<string, unknown>[] {
  return world.socket.emitted
    .filter((entry) => entry.event === 'clientmessage')
    .map((entry) => entry.payload);
}

it('loads the device from the join ack rtp capabilities (AC1_MEDIA_DEVICE_LOADED_OK)', async () => {
  const world = await makeWorld();
  expect(world.plane.mode).toBe('join');
  expect(world.device.loadCalls).toHaveLength(1);
  expect(world.device.loadCalls[0]).toBe(ROUTER_CAPS);
  expect(world.device.loadCalls[0]).not.toBe(EMPTY_CAPS);
  expect(world.plane.device.loaded).toBe(true);

  console.log('AC1_MEDIA_DEVICE_LOADED_OK');
});

it('creates the send transport from the loaded device (AC2_MEDIA_SEND_TRANSPORT_OK)', async () => {
  const world = await makeWorld();
  expect(world.device.sendParams).toEqual(JOIN_ACK.producer_transport);
  expect(world.plane.send.id).toBe(SEND_ID);
  expect(world.plane.send.id.startsWith('callscreen-')).toBe(false);
  expect(Object.keys(world.device.sendParams ?? {})).toEqual([
    'transport_id',
    'ice_parameters',
    'ice_candidates',
    'dtls_parameters',
    'dtls_fingerprints',
  ]);

  console.log('AC2_MEDIA_SEND_TRANSPORT_OK');
});

it('creates the receive transport from the loaded device (AC3_MEDIA_RECV_TRANSPORT_OK)', async () => {
  const world = await makeWorld();
  expect(world.device.recvParams).toEqual(JOIN_ACK.consumer_transport);
  expect(world.plane.recv.id).toBe(RECV_ID);
  expect(world.plane.recv.id).not.toBe(SEND_ID);

  console.log('AC3_MEDIA_RECV_TRANSPORT_OK');
});

it('connects the send transport via clientmessage connect producer transport (AC4_MEDIA_CONNECT_PRODUCER_OK)', async () => {
  const world = await makeWorld();
  world.device.sendTransport?.triggerConnect(DTLS);
  expect(clientMessages(world)).toEqual([
    {
      action: 'connect_producer_transport',
      transport_id: SEND_ID,
      dtls_parameters: DTLS,
    },
  ]);
  expect(world.plane.send.state).toBe('connected');

  console.log('AC4_MEDIA_CONNECT_PRODUCER_OK');
});

it('connects the receive transport via clientmessage connect consumer transport (AC5_MEDIA_CONNECT_CONSUMER_OK)', async () => {
  const world = await makeWorld();
  world.device.recvTransport?.triggerConnect(DTLS);
  expect(clientMessages(world)).toEqual([
    {
      action: 'connect_consumer_transport',
      transport_id: RECV_ID,
      dtls_parameters: DTLS,
    },
  ]);
  expect(world.plane.recv.state).toBe('connected');

  console.log('AC5_MEDIA_CONNECT_CONSUMER_OK');
});

it('publishes the local track via clientmessage produce (AC6_MEDIA_PRODUCE_OK)', async () => {
  const world = await makeWorld();
  const result = await world.plane.produce('audio', RTP_PARAMETERS);
  expect(clientMessages(world)).toEqual([
    {
      action: 'produce',
      transport_id: SEND_ID,
      kind: 'audio',
      rtp_parameters: RTP_PARAMETERS,
    },
  ]);
  expect(result.producer_id).toBe(LOCAL_PRODUCER_ID);

  console.log('AC6_MEDIA_PRODUCE_OK');
});

it('consumes the remote producer via clientmessage consume (AC7_MEDIA_CONSUME_OK)', async () => {
  const world = await makeWorld();
  const result = await world.plane.consume(REMOTE_PRODUCER_ID);
  expect(clientMessages(world)).toEqual([
    {
      action: 'consume',
      transport_id: RECV_ID,
      producer_id: REMOTE_PRODUCER_ID,
      rtp_capabilities: ROUTER_CAPS,
    },
  ]);
  expect(result.consumer_id).toBe(CONSUMER_ID);
  expect(result.producer_id).toBe(REMOTE_PRODUCER_ID);

  console.log('AC7_MEDIA_CONSUME_OK');
});

it('emits offer with the negotiated sdp (AC8_MEDIA_OFFER_OK)', async () => {
  const world = await makeWorld();
  world.plane.emitOffer(SDP);
  expect(world.socket.emitted).toEqual([
    { event: 'offer', payload: { sdp: SDP } },
  ]);

  console.log('AC8_MEDIA_OFFER_OK');
});

it('emits answer with the negotiated sdp (AC9_MEDIA_ANSWER_OK)', async () => {
  const world = await makeWorld();
  world.plane.emitAnswer(SDP);
  expect(world.socket.emitted).toEqual([
    { event: 'answer', payload: { sdp: SDP } },
  ]);

  console.log('AC9_MEDIA_ANSWER_OK');
});

it('emits ice candidates through the signaling socket (AC10_MEDIA_ICE_OK)', async () => {
  const world = await makeWorld();
  world.plane.emitIce(
    'candidate:410a 1 udp 1 127.0.0.1 5004 typ host',
    2,
    'audio',
  );
  expect(world.socket.emitted).toEqual([
    {
      event: 'ice',
      payload: {
        candidate: 'candidate:410a 1 udp 1 127.0.0.1 5004 typ host',
        sdp_m_line_index: 2,
        sdp_mid: 'audio',
      },
    },
  ]);

  console.log('AC10_MEDIA_ICE_OK');
});
