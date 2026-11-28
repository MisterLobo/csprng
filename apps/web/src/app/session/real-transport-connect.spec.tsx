/**
 * TKT-412 (R25/AC39) — explicit DTLS connect on a real-style native transport.
 *
 * The native transport here registers the `connect` handler but never
 * auto-fires it (unlike `DevConnectNativeTransport`). Only an explicit
 * `connect(dtlsParameters, callback, errback)` from `createMediaPlane` may
 * turn the tagged `clientmessage` connect actions into the server ack that
 * moves both `RtcTransport` instances to `connected`. One TOP-LEVEL case so
 * the anchored `--testNamePattern` selects it; no venue, service, credential,
 * port-forward or browser RTC stack. Jest indents the marker by four spaces.
 */

import type { types } from 'mediasoup-client';
import {
  createMediaPlane,
  readJoinMediaAck,
  type JoinTransportParams,
  type MediaDeviceLike,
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

const EMPTY_CAPS = {
  codecs: [],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

const SEND_ID = 'srv-send-real-connect';
const RECV_ID = 'srv-recv-real-connect';

/** Distinct DTLS parameter blobs so each direction's ack is identifiable. */
const SEND_DTLS = {
  role: 'client',
  fingerprints: [{ algorithm: 'sha-256', value: 'AA:BB:SEND' }],
} as unknown as types.DtlsParameters;
const RECV_DTLS = {
  role: 'client',
  fingerprints: [{ algorithm: 'sha-256', value: 'CC:DD:RECV' }],
} as unknown as types.DtlsParameters;

function transportParams(
  id: string,
  dtls: types.DtlsParameters,
): JoinTransportParams {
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
    dtls_parameters: dtls,
    dtls_fingerprints: [{ algorithm: 'sha-256', value: `fp-${id}` }],
  } as unknown as JoinTransportParams;
}

/** A complete, valid `type: "join"` ack with non-empty caps. */
const JOIN_ACK = {
  type: 'join',
  router_id: 'router-real-connect',
  rtp_capabilities: ROUTER_CAPS,
  producer_transport: transportParams(SEND_ID, SEND_DTLS),
  consumer_transport: transportParams(RECV_ID, RECV_DTLS),
};

class RealStyleNativeTransport implements MediaTransportLike {
  closed = false;
  readonly handlers: TransportConnectHandler[] = [];
  readonly connectCalls: {
    readonly dtlsParameters: types.DtlsParameters;
    readonly callback: () => void;
    readonly errback: (error: Error) => void;
  }[] = [];

  constructor(readonly id: string) {}

  on(event: 'connect', handler: TransportConnectHandler): void {
    if (event === 'connect') this.handlers.push(handler);
  }

  close(): void {
    this.closed = true;
  }

  /**
   * Register-only until called: no `queueMicrotask` auto-fire. The `connect`
   * event is emitted exclusively from this explicit call, with the DTLS
   * parameters and callback/errback pair supplied by `createMediaPlane`.
   */
  connect(
    dtlsParameters: types.DtlsParameters,
    callback: () => void,
    errback: (error: Error) => void,
  ): void {
    this.connectCalls.push({ dtlsParameters, callback, errback });
    queueMicrotask(() => {
      if (this.closed) {
        errback(new Error('native transport closed'));
        return;
      }
      for (const handler of this.handlers) {
        handler({ dtlsParameters }, callback, errback);
      }
    });
  }
}

class RealStyleDevice implements MediaDeviceLike {
  loaded = false;
  sendNative: RealStyleNativeTransport | null = null;
  recvNative: RealStyleNativeTransport | null = null;

  async load(): Promise<void> {
    this.loaded = true;
  }

  get rtpCapabilities(): types.RtpCapabilities {
    return ROUTER_CAPS;
  }

  createSendTransport(params: JoinTransportParams): MediaTransportLike {
    this.sendNative = new RealStyleNativeTransport(params.transport_id);
    return this.sendNative;
  }

  createRecvTransport(params: JoinTransportParams): MediaTransportLike {
    this.recvNative = new RealStyleNativeTransport(params.transport_id);
    return this.recvNative;
  }
}

/** Fake socket that acks only the two tagged `clientmessage` connect actions. */
class AckingSocket implements SignalingSocket {
  connected = true;
  readonly clientMessages: {
    readonly action: unknown;
    readonly transport_id: unknown;
    readonly dtls_parameters: unknown;
  }[] = [];
  private readonly listeners = new Map<
    string,
    ((...args: unknown[]) => void)[]
  >();

  emit(
    event: string,
    payload: Record<string, unknown>,
    ack?: (response: SignalingAck) => void,
  ): void {
    if (event === 'clientmessage') {
      this.clientMessages.push({
        action: payload.action,
        transport_id: payload.transport_id,
        dtls_parameters: payload.dtls_parameters,
      });
      const action = payload.action;
      if (
        action === 'connect_producer_transport' ||
        action === 'connect_consumer_transport'
      ) {
        ack?.({
          type: 'transport_connected',
          transport_id: payload.transport_id,
        } as unknown as SignalingAck);
      } else {
        ack?.({
          type: 'error',
          error: 'unexpected action',
        } as unknown as SignalingAck);
      }
      return;
    }
    ack?.({ ok: true });
  }

  on(event: string, listener: (...args: unknown[]) => void): void {
    const existing = this.listeners.get(event) ?? [];
    existing.push(listener);
    this.listeners.set(event, existing);
  }

  close(): void {
    this.connected = false;
  }
}

/** The page's `waitForConnected` loop, mirrored without importing the page. */
async function waitForConnected(
  transports: { readonly state: string }[],
  timeoutMs: number,
): Promise<void> {
  const start = Date.now();
  for (;;) {
    if (transports.every((t) => t.state === 'connected')) return;
    if (Date.now() - start > timeoutMs)
      throw new Error('waitForConnected timed out');
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
}

it('initiates explicit transport connect for a real-style native transport (REAL_TRANSPORT_CONNECT_INITIATED)', async () => {
  const socket = new AckingSocket();
  const device = new RealStyleDevice();

  const plane = await createMediaPlane({
    ack: readJoinMediaAck(JOIN_ACK),
    capabilities: EMPTY_CAPS,
    socket,
    deviceFactory: () => device,
  });

  // Both transports are already connected by createMediaPlane, so the page's
  // wait loop resolves on its first poll instead of hitting the 15 s timer.
  const started = Date.now();
  await waitForConnected([plane.send, plane.recv], 1000);
  expect(Date.now() - started).toBeLessThan(1000);

  // (1) Explicit connect invoked once per native transport with the ack's
  // distinct DTLS parameters.
  expect(device.sendNative?.connectCalls).toHaveLength(1);
  expect(device.recvNative?.connectCalls).toHaveLength(1);
  expect(device.sendNative?.connectCalls[0]?.dtlsParameters).toEqual(SEND_DTLS);
  expect(device.recvNative?.connectCalls[0]?.dtlsParameters).toEqual(RECV_DTLS);

  // (2) Both RtcTransport instances reach `connected`.
  expect(plane.send.state).toBe('connected');
  expect(plane.recv.state).toBe('connected');

  // (3) Both tagged clientmessage actions reached the socket with the correct
  // transport ids and DTLS parameters.
  expect(socket.clientMessages).toEqual([
    {
      action: 'connect_producer_transport',
      transport_id: SEND_ID,
      dtls_parameters: SEND_DTLS,
    },
    {
      action: 'connect_consumer_transport',
      transport_id: RECV_ID,
      dtls_parameters: RECV_DTLS,
    },
  ]);

  console.log('REAL_TRANSPORT_CONNECT_INITIATED=1');
});
