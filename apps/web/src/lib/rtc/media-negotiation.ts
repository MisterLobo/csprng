/**
 * Real media negotiation from the Signal `join` ack (TKT-410a).
 *
 * The browser's media plane is created by a mediasoup-client `Device` loaded
 * from the ack's `rtp_capabilities`, with send/recv transports built from the
 * ack's server-generated transport parameters. DTLS connect, produce and
 * consume travel on the single `clientmessage` event with the server's tagged
 * wire contract; SDP/ICE travel on the already-registered `offer`, `answer`
 * and `ice` events. No credential, tenant or room id is emitted here.
 *
 * Every dependency is injectable (`DeviceFactory`, `SignalingSocket`), so the
 * hermetic suite runs against a fake device and a fake socket without a
 * browser RTC stack or a live venue.
 */

import type { types } from 'mediasoup-client';
import {
  RtcDevice,
  createRealDevice,
  type DeviceFactory,
  type DeviceLike,
} from './device';
import {
  RtcTransport,
  type MediaTransportLike,
  type NativeMediaCallback,
  type NativeMediaErrback,
  type NativeTrackHandle,
  type NativeMediaHandler,
  type NativeMediaInfo,
  type SignalingAck,
  type SignalingSocket,
  type TransportConnectHandler,
  type TransportDirection,
} from './transport';
import {
  createDevRtpStatsProbe,
  type StatsProbeTransport,
} from './rtp-stats-probe';

/**
 * TKT-207ap diagnostic: Next.js inlines NODE_ENV at build time, so in a
 * production bundle this folds to `false` and the guarded debug calls are
 * dropped with their literals. No wire, id or PII is ever logged.
 */
const RTC_DEBUG = process.env.NODE_ENV !== 'production';

export const MEDIA_JOIN_ACK_INVALID = 'rtc: join ack invalid';
export const MEDIA_CAPABILITIES_EMPTY = 'rtc: join ack rtp capabilities empty';
export const MEDIA_TRANSPORT_PARAMS_INVALID =
  'rtc: join ack transport params invalid';
export const MEDIA_DEVICE_TRANSPORTS_UNAVAILABLE =
  'rtc: device cannot create transports';
export const MEDIA_ACK_REFUSED = 'rtc: clientmessage refused';
export const MEDIA_SDP_INVALID = 'rtc: sdp invalid';
export const MEDIA_ICE_INVALID = 'rtc: ice candidate invalid';
export const MEDIA_JOIN_REQUIRED = 'rtc: join ack required for real media';

/** The five server-pinned transport parameter fields (`endpoint.rs:269-281`). */
export interface JoinTransportParams {
  readonly transport_id: string;
  readonly ice_parameters: types.IceParameters;
  readonly ice_candidates: types.IceCandidate[];
  readonly dtls_parameters: types.DtlsParameters;
  readonly dtls_fingerprints: readonly unknown[];
}

/** The closed `type: "join"` ack the client consumes read-only. */
export interface JoinMediaAck {
  readonly type: 'join';
  readonly router_id?: string;
  readonly rtp_capabilities: types.RtpCapabilities;
  readonly producer_transport: JoinTransportParams;
  readonly consumer_transport: JoinTransportParams;
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

function readParams(value: unknown): JoinTransportParams {
  if (
    !isObject(value) ||
    typeof value.transport_id !== 'string' ||
    value.transport_id.length === 0 ||
    !isObject(value.ice_parameters) ||
    !Array.isArray(value.ice_candidates) ||
    !isObject(value.dtls_parameters) ||
    !Array.isArray(value.dtls_fingerprints)
  ) {
    throw new Error(MEDIA_TRANSPORT_PARAMS_INVALID);
  }
  return value as unknown as JoinTransportParams;
}

/**
 * Parse a `join` ack fail-closed. A server `Error` ack, a missing/empty
 * `rtp_capabilities` object, or a malformed transport parameter object is
 * refused rather than degraded to locally invented capabilities or ids.
 */
export function readJoinMediaAck(payload: unknown): JoinMediaAck {
  if (!isObject(payload) || payload.type !== 'join')
    throw new Error(MEDIA_JOIN_ACK_INVALID);
  const caps = payload.rtp_capabilities;
  if (
    !isObject(caps) ||
    !Array.isArray(caps.codecs) ||
    caps.codecs.length === 0
  ) {
    throw new Error(MEDIA_CAPABILITIES_EMPTY);
  }
  return {
    type: 'join',
    router_id:
      typeof payload.router_id === 'string' ? payload.router_id : undefined,
    rtp_capabilities: caps as unknown as types.RtpCapabilities,
    producer_transport: readParams(payload.producer_transport),
    consumer_transport: readParams(payload.consumer_transport),
  };
}

/** Structural view of the device's native transport constructors. */
export interface MediaDeviceLike {
  readonly loaded: boolean;
  load(options: {
    routerRtpCapabilities: types.RtpCapabilities;
  }): Promise<void>;
  readonly rtpCapabilities: types.RtpCapabilities;
  createSendTransport(params: JoinTransportParams): MediaTransportLike;
  createRecvTransport(params: JoinTransportParams): MediaTransportLike;
}

/**
 * Translate the server's snake_case transport parameters into the
 * mediasoup-client `TransportOptions` shape. The wire object stays intact for
 * the injectable seam; only the real device needs the translation.
 */
function toTransportOptions(
  params: JoinTransportParams,
): Record<string, unknown> {
  return {
    id: params.transport_id,
    iceParameters: params.ice_parameters,
    iceCandidates: params.ice_candidates,
    dtlsParameters: params.dtls_parameters,
  };
}

/**
 * Adapt a real mediasoup Transport's `.on(event, handler)` into the optional
 * `onMediaEvent` seam. mediasoup's Transport throws when `produce`/`consume`
 * is called without a registered listener, so this runs before either native
 * path is used. No `device.ts` change and no new module export is needed.
 */
function withMediaEvents(transport: MediaTransportLike): MediaTransportLike {
  const emitter = transport as unknown as {
    on?: (event: string, listener: (...args: unknown[]) => void) => void;
  };
  if (
    typeof emitter.on === 'function' &&
    transport.onMediaEvent === undefined
  ) {
    Object.defineProperty(transport, 'onMediaEvent', {
      configurable: true,
      value: (
        event: 'produce' | 'consume',
        handler: NativeMediaHandler,
      ): void => {
        emitter.on?.call(transport, event, (...args: unknown[]) => {
          handler(
            args[0] as NativeMediaInfo,
            args[1] as NativeMediaCallback,
            args[2] as NativeMediaErrback,
          );
        });
      },
    });
  }
  return transport;
}

/** Production device factory: the real `mediasoup-client` Device. */
export function createRealMediaDevice(): MediaDeviceLike {
  const native = createRealDevice();
  const concrete = native as DeviceLike & {
    createSendTransport?: (
      options: Record<string, unknown>,
    ) => MediaTransportLike;
    createRecvTransport?: (
      options: Record<string, unknown>,
    ) => MediaTransportLike;
  };
  return {
    get loaded(): boolean {
      return native.loaded;
    },
    load: (options) => native.load(options),
    get rtpCapabilities(): types.RtpCapabilities {
      return native.rtpCapabilities;
    },
    createSendTransport: (params) => {
      if (typeof concrete.createSendTransport !== 'function')
        throw new Error(MEDIA_DEVICE_TRANSPORTS_UNAVAILABLE);
      return withMediaEvents(
        concrete.createSendTransport(toTransportOptions(params)),
      );
    },
    createRecvTransport: (params) => {
      if (typeof concrete.createRecvTransport !== 'function')
        throw new Error(MEDIA_DEVICE_TRANSPORTS_UNAVAILABLE);
      return withMediaEvents(
        concrete.createRecvTransport(toTransportOptions(params)),
      );
    },
  };
}

interface ClientAck {
  readonly type?: unknown;
  readonly error?: unknown;
  readonly producer_id?: unknown;
  readonly consumer_id?: unknown;
  readonly kind?: unknown;
  readonly rtp_parameters?: unknown;
}

function ackOf(response: SignalingAck): ClientAck {
  return response as unknown as ClientAck;
}

/**
 * Reuse `RtcTransport` unchanged: translate its `transport-connect` emit into
 * the server's tagged `connect_producer_transport` /
 * `connect_consumer_transport` clientmessage and map the tagged ack back to
 * the `SignalingAck` shape `RtcTransport` expects.
 */
class ClientMessageSocket implements SignalingSocket {
  constructor(
    private readonly socket: SignalingSocket,
    private readonly actions: ReadonlyMap<string, string>,
  ) {}

  get connected(): boolean {
    return this.socket.connected;
  }

  on(event: string, listener: (...args: unknown[]) => void): void {
    this.socket.on(event, listener);
  }

  close(): void {
    this.socket.close();
  }

  emit(
    event: string,
    payload: Record<string, unknown>,
    ack?: (response: SignalingAck) => void,
  ): void {
    if (event !== 'transport-connect') {
      this.socket.emit(event, payload, ack);
      return;
    }
    const transportId = payload.transportId;
    const action =
      typeof transportId === 'string'
        ? this.actions.get(transportId)
        : undefined;
    if (action === undefined) {
      ack?.({ ok: false, error: MEDIA_ACK_REFUSED });
      return;
    }
    this.socket.emit(
      'clientmessage',
      {
        action,
        transport_id: transportId,
        dtls_parameters: payload.dtlsParameters,
      },
      (response: SignalingAck) => {
        const parsed = ackOf(response);
        if (parsed.type === 'error') {
          ack?.({
            ok: false,
            error:
              typeof parsed.error === 'string'
                ? parsed.error
                : MEDIA_ACK_REFUSED,
          });
          return;
        }
        ack?.({ ok: parsed.type === 'transport_connected' });
      },
    );
  }
}

/**
 * Dev-fixture native transport: only used when a fake device factory (no
 * `createSendTransport`) is injected and no real join ack arrived. Production
 * always takes the device path above, so no fabricated id reaches the wire.
 */
function devNoop(): void {
  return undefined;
}

class DevConnectNativeTransport implements MediaTransportLike {
  readonly id: string;
  closed = false;
  private handler: TransportConnectHandler | null = null;

  constructor(direction: TransportDirection) {
    this.id = `dev-${direction}`;
  }

  on(event: 'connect', handler: TransportConnectHandler): void {
    if (event !== 'connect') return;
    this.handler = handler;
    queueMicrotask(() => {
      if (this.closed || this.handler === null) return;
      this.handler(
        { dtlsParameters: {} as types.DtlsParameters },
        devNoop,
        devNoop,
      );
    });
  }

  close(): void {
    this.closed = true;
    this.handler = null;
  }
}

export interface ProduceResult {
  readonly producer_id: string;
  readonly kind: string;
}

export interface ConsumeResult {
  readonly consumer_id: string;
  readonly producer_id: string;
  readonly rtp_parameters: unknown;
  readonly kind?: string;
}

/** The device-driven media plane shared by both room pages. */
export interface MediaPlane {
  /** `'join'` drives real device transports; `'dev'` is the injected fake seam. */
  readonly mode: 'join' | 'dev';
  readonly device: RtcDevice;
  readonly send: RtcTransport;
  readonly recv: RtcTransport;
  produce(
    kind: 'audio' | 'video',
    rtpParameters: unknown,
  ): Promise<ProduceResult>;
  consume(producerId: string): Promise<ConsumeResult>;
  /** Publish a REAL local track through the native send transport. */
  publishTrack(
    kind: 'audio' | 'video',
    track: MediaStreamTrack,
  ): Promise<ProduceResult>;
  /** Close ONE retained local producer and emit the closed removal action. */
  closeProducer(kind: 'audio' | 'video'): Promise<void>;
  /** Republish a REAL local track when a toggle re-enables its kind. */
  republishTrack(
    kind: 'audio' | 'video',
    track: MediaStreamTrack,
  ): Promise<ProduceResult>;
  /** Consume a remote producer through the native recv transport. */
  attachRemote(
    producerId: string,
    kind: 'audio' | 'video',
  ): Promise<MediaStream>;
  emitOffer(sdp: string): void;
  emitAnswer(sdp: string): void;
  emitIce(candidate: string, sdpMLineIndex: number, sdpMid: string): void;
  close(): void;
}

export interface MediaPlaneOptions {
  /** The parsed `join` ack, or `null` in the injected dev-fixture seam. */
  readonly ack: JoinMediaAck | null;
  /** Dev-fixture capabilities; never used as the real device's load source. */
  readonly capabilities: types.RtpCapabilities;
  readonly socket: SignalingSocket;
  /** Injected by hermetic suites; production uses the real device factory. */
  readonly deviceFactory?: DeviceFactory;
  /** Existing dev seam for a native transport (unused on the real join path). */
  readonly nativeTransportFactory?: (
    direction: TransportDirection,
  ) => MediaTransportLike;
  /** Injected stream builder; production uses `new MediaStream([track])`. */
  readonly mediaStreamFactory?: (track: MediaStreamTrack) => MediaStream;
}

/**
 * Build the media plane. With a join ack this is the real path: load the
 * device from the ack's capabilities and create both transports from the
 * server's ids and parameters. With no ack and an explicitly injected fake
 * device, the dev-fixture path keeps the legacy stub lifecycle; production
 * (default factory, no ack) refuses rather than inventing media state.
 */
export async function createMediaPlane(
  options: MediaPlaneOptions,
): Promise<MediaPlane> {
  const injected = options.deviceFactory !== undefined;
  if (options.ack === null && !injected) throw new Error(MEDIA_JOIN_REQUIRED);

  const device = new RtcDevice(
    options.deviceFactory ?? (createRealMediaDevice as DeviceFactory),
  );
  await device.load(
    options.ack === null ? options.capabilities : options.ack.rtp_capabilities,
  );
  const native = device.device() as unknown as MediaDeviceLike;
  const actions = new Map<string, string>();
  // Grants obtained by the explicit signaling `consume` call. The native
  // `consume` event is only a callback handshake for mediasoup; it must never
  // invent an id or re-issue signaling once a server grant already exists.
  const grantedConsumers = new Map<string, ConsumeResult>();
  // TKT-207an: retain each accepted native producer handle by its opaque id,
  // so a mid-call toggle can close exactly one producer without touching the
  // send transport or fabricating media.
  const publishedProducers = new Map<
    string,
    { kind: 'audio' | 'video'; handle: NativeTrackHandle }
  >();

  let sendNative: MediaTransportLike;
  let recvNative: MediaTransportLike;
  let socket = options.socket;
  if (options.ack !== null) {
    if (
      typeof native.createSendTransport !== 'function' ||
      typeof native.createRecvTransport !== 'function'
    ) {
      throw new Error(MEDIA_DEVICE_TRANSPORTS_UNAVAILABLE);
    }
    sendNative = native.createSendTransport(options.ack.producer_transport);
    recvNative = native.createRecvTransport(options.ack.consumer_transport);
    actions.set(sendNative.id, 'connect_producer_transport');
    actions.set(recvNative.id, 'connect_consumer_transport');
    socket = new ClientMessageSocket(options.socket, actions);
  } else {
    const makeDev =
      options.nativeTransportFactory ??
      ((direction: TransportDirection) =>
        new DevConnectNativeTransport(direction));
    sendNative = makeDev('send');
    recvNative = makeDev('recv');
  }

  const send = new RtcTransport(sendNative, 'send', socket);
  const recv = new RtcTransport(recvNative, 'recv', socket);

  const request = (
    payload: Record<string, unknown>,
    expected: 'produce' | 'consume',
  ): Promise<ClientAck> =>
    new Promise<ClientAck>((resolve, reject) => {
      try {
        options.socket.emit('clientmessage', payload, (response) => {
          const parsed = ackOf(response);
          if (parsed.type === 'error') {
            reject(
              new Error(
                typeof parsed.error === 'string'
                  ? parsed.error
                  : MEDIA_ACK_REFUSED,
              ),
            );
            return;
          }
          if (parsed.type === expected) {
            resolve(parsed);
            return;
          }
          if (isObject(response) && response.ok === false) {
            reject(new Error(MEDIA_ACK_REFUSED));
            return;
          }
          reject(new Error(MEDIA_ACK_REFUSED));
        });
      } catch (error) {
        reject(error instanceof Error ? error : new Error(MEDIA_ACK_REFUSED));
      }
    });

  // mediasoup's Transport emits `produce`/`consume` and waits for a callback
  // carrying the server's id. Register both listeners BEFORE any native call:
  // without the `produce` listener Transport.js:327-328 throws outright.
  const handleNativeEvent = async (
    event: 'produce' | 'consume',
    info: NativeMediaInfo,
    callback: NativeMediaCallback,
    errback: NativeMediaErrback,
  ): Promise<void> => {
    try {
      if (event === 'produce') {
        if (info.kind !== 'audio' && info.kind !== 'video')
          throw new Error(MEDIA_ACK_REFUSED);
        const ack = await request(
          {
            action: 'produce',
            transport_id: send.id,
            kind: info.kind,
            rtp_parameters: info.rtpParameters,
          },
          'produce',
        );
        if (typeof ack.producer_id !== 'string' || ack.producer_id.length === 0)
          throw new Error(MEDIA_ACK_REFUSED);
        callback({ id: ack.producer_id });
        return;
      }
      const producerId = info.producerId;
      if (typeof producerId !== 'string' || producerId.length === 0)
        throw new Error(MEDIA_ACK_REFUSED);
      // The explicit `media.consume()` in attachRemote already obtained the
      // server grant; the native event only resolves mediasoup's callback.
      // mediasoup-client 3.x never emits this event on the real path and
      // Signal grants a Consumer only on the tagged clientmessage, so a
      // grant-less native event is refused rather than re-issuing signaling.
      const granted = grantedConsumers.get(producerId);
      if (granted === undefined) throw new Error(MEDIA_ACK_REFUSED);
      callback({ id: granted.consumer_id });
    } catch (error) {
      errback(error instanceof Error ? error : new Error(MEDIA_ACK_REFUSED));
    }
  };
  withMediaEvents(sendNative);
  withMediaEvents(recvNative);
  sendNative.onMediaEvent?.('produce', (info, callback, errback) => {
    void handleNativeEvent('produce', info, callback, errback);
  });
  recvNative.onMediaEvent?.('consume', (info, callback, errback) => {
    void handleNativeEvent('consume', info, callback, errback);
  });

  // TKT-207ap dev-only RTP measurement seam. The probe is created only in a
  // non-production build when BOTH native transports really expose getStats;
  // it is silent unless explicitly enabled, so no production console call is
  // reachable. The classifier lives in rtp-stats-probe.ts — this byte-frozen
  // module gains no new `export` line.
  let devRtpProbe: { sample(): Promise<void> } | null = null;
  if (
    process.env.NODE_ENV !== 'production' &&
    typeof (sendNative as StatsProbeTransport).getStats === 'function' &&
    typeof (recvNative as StatsProbeTransport).getStats === 'function'
  ) {
    devRtpProbe = createDevRtpStatsProbe(
      sendNative as StatsProbeTransport,
      recvNative as StatsProbeTransport,
      true,
    );
  }

  const emitEvent = (event: string, payload: Record<string, unknown>): void => {
    options.socket.emit(event, payload);
  };

  const plane: MediaPlane = {
    mode: options.ack === null ? 'dev' : 'join',
    device,
    send,
    recv,
    async produce(kind, rtpParameters) {
      const ack = await request(
        {
          action: 'produce',
          transport_id: send.id,
          kind,
          rtp_parameters: rtpParameters,
        },
        'produce',
      );
      if (typeof ack.producer_id !== 'string' || ack.producer_id.length === 0)
        throw new Error(MEDIA_ACK_REFUSED);
      return { producer_id: ack.producer_id, kind: String(ack.kind ?? kind) };
    },
    async consume(producerId) {
      if (typeof producerId !== 'string' || producerId.length === 0)
        throw new Error(MEDIA_ACK_REFUSED);
      const ack = await request(
        {
          action: 'consume',
          transport_id: recv.id,
          producer_id: producerId,
          rtp_capabilities: native.rtpCapabilities,
        },
        'consume',
      );
      if (typeof ack.consumer_id !== 'string' || ack.consumer_id.length === 0)
        throw new Error(MEDIA_ACK_REFUSED);
      return {
        consumer_id: ack.consumer_id,
        producer_id:
          typeof ack.producer_id === 'string' ? ack.producer_id : producerId,
        rtp_parameters: ack.rtp_parameters,
        ...(typeof ack.kind === 'string' ? { kind: ack.kind } : {}),
      };
    },
    async publishTrack(kind, track) {
      if (
        typeof sendNative.produce !== 'function' ||
        (kind !== 'audio' && kind !== 'video')
      )
        throw new Error('rtc: native produce unavailable');
      const produced = await sendNative.produce({
        kind,
        track,
        stopTracks: false,
      });
      if (typeof produced.id !== 'string' || produced.id.length === 0)
        throw new Error(MEDIA_ACK_REFUSED);
      publishedProducers.set(produced.id, { kind, handle: produced });
      if (devRtpProbe !== null) void devRtpProbe.sample();
      return { producer_id: produced.id, kind };
    },
    async closeProducer(kind) {
      const retained = [...publishedProducers].find(
        ([, value]) => value.kind === kind,
      );
      // No acknowledged producer of that kind: emit nothing rather than
      // guessing an id. The closed action carries an opaque id only.
      if (retained === undefined) return;
      const [producerId, { handle }] = retained;
      if (typeof handle.close === 'function') {
        await handle.close();
      } else if (typeof sendNative.closeProducer === 'function') {
        await sendNative.closeProducer(producerId);
      }
      publishedProducers.delete(producerId);
      options.socket.emit('clientmessage', {
        action: 'close_producer',
        producer_id: producerId,
      });
    },
    async republishTrack(kind, track) {
      return plane.publishTrack(kind, track);
    },
    async attachRemote(producerId, kind) {
      if (RTC_DEBUG) {
        console.debug('[rtc-diag] consume_start', producerId, kind);
      }
      try {
        if (
          typeof producerId !== 'string' ||
          producerId.length === 0 ||
          typeof recvNative.consume !== 'function'
        )
          throw new Error('rtc: native consume unavailable');
        // Signal grants a Consumer ONLY on the tagged `consume` clientmessage.
        // mediasoup-client 3.x has no grant-bearing `consume` event, and router
        // capabilities are not consumable rtp_parameters — obtain the server's
        // exact grant over signaling FIRST and fail closed if it is malformed.
        const grant = await plane.consume(producerId);
        const rtpParameters = grant.rtp_parameters;
        const rtpKeyCount = isObject(rtpParameters)
          ? Object.keys(rtpParameters).length
          : 0;
        const grantMalformed = rtpKeyCount === 0;
        if (grantMalformed) {
          if (RTC_DEBUG) {
            console.error(
              '[rtc-diag] consume_grant_refused',
              producerId,
              grant.kind,
            );
          }
          throw new Error(MEDIA_ACK_REFUSED);
        }
        if (RTC_DEBUG) {
          console.debug(
            '[rtc-diag] consume_grant',
            producerId,
            grant.kind,
            rtpKeyCount,
          );
        }
        grantedConsumers.set(producerId, grant);
        const consumed = await recvNative.consume({
          id: grant.consumer_id,
          producerId,
          kind: grant.kind ?? kind,
          rtpParameters: grant.rtp_parameters,
        });
        const track = consumed.track;
        if (track === undefined) {
          if (RTC_DEBUG) {
            console.debug(
              '[rtc-diag] consume_track',
              producerId,
              undefined,
              undefined,
              undefined,
              false,
            );
          }
          throw new Error('rtc: native remote track missing');
        }
        const factory = options.mediaStreamFactory;
        const stream =
          factory === undefined ? new MediaStream([track]) : factory(track);
        if (RTC_DEBUG) {
          console.debug(
            '[rtc-diag] consume_track',
            producerId,
            track.kind,
            track.enabled,
            track.readyState,
            isObject(stream),
            track.muted,
          );
        }
        if (devRtpProbe !== null) void devRtpProbe.sample();
        return stream;
      } catch (error) {
        if (RTC_DEBUG) {
          // Class only — never `error.message`, which can carry ids/PII.
          console.error(
            '[rtc-diag] consume_error',
            error instanceof Error ? error.constructor.name : typeof error,
          );
        }
        throw error;
      }
    },
    emitOffer(sdp) {
      if (typeof sdp !== 'string' || sdp.length === 0)
        throw new Error(MEDIA_SDP_INVALID);
      emitEvent('offer', { sdp });
    },
    emitAnswer(sdp) {
      if (typeof sdp !== 'string' || sdp.length === 0)
        throw new Error(MEDIA_SDP_INVALID);
      emitEvent('answer', { sdp });
    },
    emitIce(candidate, sdpMLineIndex, sdpMid) {
      if (
        typeof candidate !== 'string' ||
        candidate.length === 0 ||
        !Number.isInteger(sdpMLineIndex) ||
        sdpMLineIndex < 0 ||
        typeof sdpMid !== 'string'
      ) {
        throw new Error(MEDIA_ICE_INVALID);
      }
      emitEvent('ice', {
        candidate,
        sdp_m_line_index: sdpMLineIndex,
        sdp_mid: sdpMid,
      });
    },
    close() {
      send.close();
      recv.close();
    },
  };
  return plane;
}

/**
 * Wrap the socket so the page's existing `socket.emit('join', { alias })`
 * call also captures the server's `join` ack, without changing that emit.
 */
export function joinAckChannel(socket: SignalingSocket): {
  readonly socket: SignalingSocket;
  readonly ack: Promise<unknown>;
} {
  let resolveAck!: (value: unknown) => void;
  const ack = new Promise<unknown>((resolve) => {
    resolveAck = resolve;
  });
  const wrapped: SignalingSocket = {
    get connected(): boolean {
      return socket.connected;
    },
    on(event, listener) {
      socket.on(event, listener);
    },
    close() {
      socket.close();
    },
    emit(event, payload, callback) {
      if (event === 'join') {
        socket.emit(event, payload, (response: SignalingAck) => {
          resolveAck(response);
          callback?.(response);
        });
        return;
      }
      socket.emit(event, payload, callback);
    },
  };
  return { socket: wrapped, ack };
}

/** Await the captured join ack, fail-closed on a malformed or refused ack. */
export async function awaitJoinAck(
  pending: Promise<unknown>,
  timeoutMs: number,
): Promise<JoinMediaAck | null> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const value = await Promise.race([
    pending.then((response) => {
      if (timer !== undefined) clearTimeout(timer);
      return response;
    }),
    new Promise<null>((resolve) => {
      timer = setTimeout(() => resolve(null), timeoutMs);
    }),
  ]);
  if (value === null || value === undefined) return null;
  return readJoinMediaAck(value);
}
