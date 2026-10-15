/// <reference lib="dom" />
/* eslint-disable @nx/enforce-module-boundaries -- TKT-207g: the loop
 * driver must run the real TKT-207e client (device/transport/frame
 * layout) inside Chromium; 207e ships as app sources (no exportable lib
 * exists), so the bundle-time import crosses the app boundary by ticket
 * mandate. No new dependency, no runtime inversion — webpack inlines the
 * modules into the page bundle. */
/**
 * Page-side RTC loop peer driver (TKT-207g, 2026-10-16).
 *
 * Runs INSIDE a real Chromium page (bundled by `loop-harness.ts` with the
 * workspace webpack + babel toolchain — no new dependencies; both are
 * already adopted). Two pages (two browser contexts) each run one peer
 * against the live venue's TKT-207c signaling ingress, driving the real
 * TKT-207e Device/Transport lifecycle (`mediasoup-client =3.21.0`,
 * `socket.io-client =4.8.3`) with inline Insertable-Streams E2EE.
 *
 * Boundaries (which half is whose):
 * - TKT-207c owns the wire contract (auth/join/clientmessage/leave shapes,
 *   create-or-get, mint/revoke). This driver only drives it.
 * - TKT-207e owns the client lifecycle (`RtcDevice`, `RtcTransport`,
 *   `connectSignaling`, ephemeral sessions, the pinned frame layout). This
 *   driver runs those modules — it reimplements no primitive.
 * - The `transport-connect` → `clientmessage` adaptation below is THIS
 *   ticket's seam: 207e emits `transport-connect`, 207c serves
 *   `clientmessage` — the adapter translates, inventing no event.
 * - E2EE sealing uses real AES-256-GCM via `crypto.subtle` on the exact
 *   207e pinned layout (`buildAad` + `concat` + `DR_*` constants imported
 *   from the 207e modules, so layout drift is impossible by construction;
 *   only the AES call site differs from the WASM backend, which cannot run
 *   here — its `--target web` build output is gitignored and sync AES-GCM
 *   does not exist in WebCrypto). Session/key lifecycle (create/dispose,
 *   zeroization) is the real 207e `e2ee.ts` path. Key distribution between
 *   the two harness peers is harness-mediated (spec passes each peer its
 *   send key and the remote's key) — NOT the production DH exchange, which
 *   stays 207e-hermetic.
 *
 * Logging discipline (mirrors 207c D2): errors carry op names, the peer
 * label, and non-secret observables only. Tickets, TURN credentials,
 * media keys, and frame plaintext NEVER enter messages or reports — the
 * TURN credential leaves the page only as an FNV-1a digest used for the
 * fresh-mint equality check.
 */

import { Device, type types as MediasoupTypes } from 'mediasoup-client';
import { io, type Socket } from 'socket.io-client';
// NOTE: cross-project imports use the workspace scope (not relative
// paths) per @nx/enforce-module-boundaries — `@csprng/web` links to
// `apps/web`, so these resolve to the 207e client sources.
import { RtcDevice } from '@csprng/web/src/lib/rtc/device';
import {
  RtcTransport,
  connectSignaling,
  type SignalingAck,
  type SignalingSocket,
} from '@csprng/web/src/lib/rtc/transport';
import {
  E2EE_MEDIA_KEY_LEN,
  createEphemeralSession,
  disposeSession,
  type EphemeralSession,
} from '@csprng/web/src/lib/rtc/e2ee';
import { buildAad } from '@csprng/web/src/lib/rtc/frame';
import { concat } from '@csprng/web/src/lib/rtc/chain';
import {
  DR_AAD_LEN,
  DR_GCM_TAG_LEN,
  DR_IV_LEN,
  DR_SENDER_ID_LEN,
} from '@csprng/web/src/lib/rtc/constants';
import { ReplayTracker } from '@csprng/web/src/lib/rtc/frame';
import type {
  BootReport,
  LeaveReport,
  LoopDriverApi,
  MediaReport,
  PeerBootArgs,
  PeerConsumeArgs,
  TransportParamsWire,
} from './protocol';

/** Machine-readable failure classes (spec maps them to fail vs NOT-RUN). */
export const ERR_VENUE_UNREACHABLE = 'VENUE_UNREACHABLE';
export const ERR_TICKET_REFUSED = 'TICKET_REFUSED';
export const ERR_PROTOCOL = 'PROTOCOL';
export const ERR_MEDIA_TIMEOUT = 'MEDIA_TIMEOUT';
export const ERR_E2EE = 'E2EE';

/**
 * Insertable-Streams surface used by the inline E2EE transforms.
 *
 * `createEncodedStreams` is stable in Chromium but was never added to
 * TS's `lib.dom.d.ts`, so the page driver declares the sliver it drives
 * (sender/receiver hooks plus the readable/writable pair). The encoded
 * chunk shape is structural — only `data` is touched.
 */
declare global {
  interface RTCRtpSender {
    createEncodedStreams(): RTCEncodedStreamPair;
  }
  interface RTCRtpReceiver {
    createEncodedStreams(): RTCEncodedStreamPair;
  }
  interface RTCEncodedStreamPair {
    readonly readable: ReadableStream<EncodedFrameChunk>;
    readonly writable: WritableStream<EncodedFrameChunk>;
  }
  interface EncodedFrameChunk {
    data: ArrayBuffer | undefined;
  }
}

export class PeerError extends Error {
  readonly code: string;

  constructor(code: string, detail: string) {
    super(`${code}: ${detail}`);
    this.name = 'PeerError';
    this.code = code;
  }
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null;
}

function withDeadline<T>(
  promise: Promise<T>,
  ms: number,
  code: string,
  detail: string,
): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const timeout = new Promise<never>((_, reject) => {
    timer = setTimeout(
      () => reject(new PeerError(code, `${detail} (deadline ${ms}ms)`)),
      ms,
    );
  });
  return Promise.race([promise, timeout]).finally(() => {
    if (timer !== undefined) clearTimeout(timer);
  });
}

function b64ToBytes(b64: string): Uint8Array {
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

/**
 * Exact-length ArrayBuffer copy of a view.
 *
 * TS 5.7+ types `Uint8Array` as generic over its backing (`ArrayBufferLike`
 * admits `SharedArrayBuffer`), while WebCrypto `BufferSource` and encoded
 * frame `data` require a real `ArrayBuffer`. Views built here are fresh
 * (offset 0, exact length) at runtime, but only a copy carries the narrow
 * type — so every subtle/chunk boundary goes through this one cast, kept
 * in this helper and nowhere else.
 */
function bytesToBuffer(view: Uint8Array): ArrayBuffer {
  const out = new Uint8Array(view.length);
  out.set(view);
  return out.buffer as ArrayBuffer;
}

/** FNV-1a/32 hex — credential-equality oracle only, never a secret holder. */
function fnv1aHex(data: string): string {
  let h = 0x811c9dc5;
  for (let i = 0; i < data.length; i++) {
    h ^= data.charCodeAt(i);
    h = Math.imul(h, 0x01000193);
  }
  return (h >>> 0).toString(16).padStart(8, '0');
}

/**
 * The 207e↔207c adaptation seam (this ticket's work): 207e `RtcTransport`
 * emits `transport-connect`; the 207c plane serves `clientmessage` with the
 * tagged `connect_*_transport` actions. The adapter translates between
 * them, choosing the action by matching the transport id against the join
 * reply's producer/consumer ids. Every other call delegates to the real
 * socket opened by 207e `connectSignaling`.
 */
class ClientMessageAdapter implements SignalingSocket {
  private readonly raw: Socket;
  private readonly producerTransportId: string;
  private readonly consumerTransportId: string;

  constructor(
    raw: Socket,
    producerTransportId: string,
    consumerTransportId: string,
  ) {
    this.raw = raw;
    this.producerTransportId = producerTransportId;
    this.consumerTransportId = consumerTransportId;
  }

  emit(
    event: string,
    payload: Record<string, unknown>,
    ack?: (response: SignalingAck) => void,
  ): void {
    if (event === 'transport-connect' && ack !== undefined) {
      const transportId =
        typeof payload['transportId'] === 'string'
          ? (payload['transportId'] as string)
          : '';
      const action =
        transportId === this.producerTransportId
          ? 'connect_producer_transport'
          : transportId === this.consumerTransportId
            ? 'connect_consumer_transport'
            : '';
      if (action === '') {
        ack({ ok: false, error: 'unknown transport for connect' });
        return;
      }
      this.raw.emit(
        'clientmessage',
        {
          action,
          transport_id: transportId,
          dtls_parameters: payload['dtlsParameters'],
        },
        (res: unknown) => {
          const ok = isRecord(res) && res['type'] === 'transport_connected';
          ack({
            ok,
            error: ok ? undefined : `clientmessage ${action} refused`,
          });
        },
      );
      return;
    }
    this.raw.emit(event, payload, ack as never);
  }

  on(event: string, listener: (...args: unknown[]) => void): void {
    this.raw.on(event, listener as never);
  }

  close(): void {
    this.raw.disconnect();
  }

  get connected(): boolean {
    return this.raw.connected;
  }
}

/** Per-page peer state (one peer per page — never shared across pages). */
interface PeerState {
  raw: Socket;
  rtcDevice: RtcDevice;
  concrete: Device;
  sendNative: MediasoupTypes.Transport;
  recvNative: MediasoupTypes.Transport;
  sendTransport: RtcTransport;
  recvTransport: RtcTransport;
  producer: MediasoupTypes.Producer;
  consumer: MediasoupTypes.Consumer | null;
  sendSession: EphemeralSession;
  sendKey: CryptoKey;
  recvKey: CryptoKey;
  sendCounter: number;
  inboundReplay: ReplayTracker;
  inboundTransformError: string | null;
  outboundTransformError: string | null;
  micStream: MediaStream;
  joinRouterId: string;
  turnCredentialDigest: string;
  label: string;
}

let state: PeerState | null = null;

async function importAesKey(raw: Uint8Array): Promise<CryptoKey> {
  return crypto.subtle.importKey(
    'raw',
    bytesToBuffer(raw),
    { name: 'AES-GCM' },
    false,
    ['encrypt', 'decrypt'],
  );
}

/** socket.io emit-with-ack raced against the op deadline. */
function emitAck(
  socket: Socket,
  event: string,
  payload: Record<string, unknown>,
  ms: number,
): Promise<unknown> {
  return withDeadline(
    new Promise<unknown>((resolve) => {
      socket.emit(event, payload, (res: unknown) => resolve(res));
    }),
    ms,
    ERR_PROTOCOL,
    `ack timeout on ${event}`,
  );
}

function requireType(
  res: unknown,
  type: string,
  op: string,
): Record<string, unknown> {
  if (!isRecord(res))
    throw new PeerError(ERR_PROTOCOL, `${op}: ack not an object`);
  if (res['type'] !== type) {
    const err =
      res['type'] === 'error' && typeof res['error'] === 'string'
        ? res['error']
        : `unexpected type ${String(res['type'])}`;
    throw new PeerError(ERR_PROTOCOL, `${op}: ${err}`);
  }
  return res;
}

/**
 * Phase 1: connect with the Core ticket, join (create-or-get), load the
 * 207e Device against the router capabilities, bring up both transports
 * through the 207e `RtcTransport` lifecycle, produce fake-device audio
 * with the inline E2EE transform, and run the ciphertext probe gate.
 */
export async function bootAndProduce(args: PeerBootArgs): Promise<BootReport> {
  if (state !== null) throw new PeerError(ERR_PROTOCOL, 'peer already booted');
  const ms = args.opTimeoutMs;

  const sendKeyRaw = b64ToBytes(args.e2eeSendKeyB64);
  const recvKeyRaw = b64ToBytes(args.e2eeRecvKeyB64);
  if (
    sendKeyRaw.length !== E2EE_MEDIA_KEY_LEN ||
    recvKeyRaw.length !== E2EE_MEDIA_KEY_LEN
  )
    throw new PeerError(ERR_E2EE, 'harness keys are not 32 B');

  // The real 207e signaling connector (auth ticket in `auth`, never a
  // URL): venue options ride the connector's designed injection seam, and
  // `withCredentials` carries the 207f affinity cookie on the polling leg.
  const socket = connectSignaling(args.signalUrl, (url) =>
    io(url, {
      auth: { ticket: args.ticket },
      withCredentials: true,
      timeout: ms,
      autoConnect: true,
    }),
  ) as unknown as Socket;
  await withDeadline(
    new Promise<void>((resolve, reject) => {
      socket.once('connect', () => resolve());
      socket.once('connect_error', (err: unknown) => {
        reject(
          new PeerError(
            ERR_TICKET_REFUSED,
            `connect refused (${args.label}): ${err instanceof Error ? err.message : String(err)}`,
          ),
        );
      });
    }),
    ms,
    ERR_VENUE_UNREACHABLE,
    `signaling connect (${args.label}) to ${args.signalUrl}`,
  );

  // Join takes no payload — identity comes from the validated ticket.
  const joinRes = requireType(
    await emitAck(socket, 'join', {}, ms),
    'join',
    `join (${args.label})`,
  );
  const routerId =
    typeof joinRes['router_id'] === 'string'
      ? (joinRes['router_id'] as string)
      : '';
  const turnUsername =
    typeof joinRes['turn_username'] === 'string'
      ? (joinRes['turn_username'] as string)
      : '';
  const turnCredential =
    typeof joinRes['turn_credential'] === 'string'
      ? (joinRes['turn_credential'] as string)
      : '';
  const producerParams = joinRes['producer_transport'] as TransportParamsWire;
  const consumerParams = joinRes['consumer_transport'] as TransportParamsWire;
  const rtpCapabilities = joinRes['rtp_capabilities'] as
    | MediasoupTypes.RtpCapabilities
    | null
    | undefined;
  if (
    routerId === '' ||
    turnUsername === '' ||
    turnCredential === '' ||
    !isRecord(producerParams) ||
    !isRecord(consumerParams) ||
    !isRecord(rtpCapabilities)
  )
    throw new PeerError(
      ERR_PROTOCOL,
      `join reply missing fields (${args.label})`,
    );

  // Real 207e Device lifecycle against the router capabilities. One
  // concrete Device (the same object the 207e factory would build —
  // `createRealDevice` is `new Device()`); the factory closure hands that
  // loaded instance to `RtcDevice` so transports come from it.
  const concrete = new Device();
  const rtcDevice = new RtcDevice(() => concrete);
  await withDeadline(
    rtcDevice.load(rtpCapabilities),
    ms,
    ERR_PROTOCOL,
    `device load (${args.label})`,
  );
  const device = concrete;

  const iceServers = [
    { urls: args.turnUrls, username: turnUsername, credential: turnCredential },
  ];
  const sendNative = device.createSendTransport({
    id: String(producerParams['transport_id']),
    iceParameters: producerParams[
      'ice_parameters'
    ] as MediasoupTypes.IceParameters,
    iceCandidates: producerParams[
      'ice_candidates'
    ] as MediasoupTypes.IceCandidate[],
    dtlsParameters: producerParams[
      'dtls_parameters'
    ] as MediasoupTypes.DtlsParameters,
    iceServers,
    iceTransportPolicy: args.iceTransportPolicy,
  });
  const recvNative = device.createRecvTransport({
    id: String(consumerParams['transport_id']),
    iceParameters: consumerParams[
      'ice_parameters'
    ] as MediasoupTypes.IceParameters,
    iceCandidates: consumerParams[
      'ice_candidates'
    ] as MediasoupTypes.IceCandidate[],
    dtlsParameters: consumerParams[
      'dtls_parameters'
    ] as MediasoupTypes.DtlsParameters,
    iceServers,
    iceTransportPolicy: args.iceTransportPolicy,
  });
  const adapter = new ClientMessageAdapter(
    socket,
    sendNative.id,
    recvNative.id,
  );
  const sendTransport = new RtcTransport(sendNative, 'send', adapter);
  const recvTransport = new RtcTransport(recvNative, 'recv', adapter);

  // Ephemeral 207e session for the outbound direction (random32-only
  // backend: session/key lifecycle is real 207e; AES runs on subtle).
  const randomBackend = {
    random32: (): Uint8Array => {
      const out = new Uint8Array(32);
      crypto.getRandomValues(out);
      return out;
    },
  };
  const sendSession = createEphemeralSession(
    randomBackend as never,
    `loop-${args.label}`,
  );
  const sendKey = await importAesKey(sendKeyRaw);
  const recvKey = await importAesKey(recvKeyRaw);
  const inboundReplay = new ReplayTracker();
  const peer: PeerState = {
    raw: socket,
    rtcDevice,
    concrete: device,
    sendNative,
    recvNative,
    sendTransport,
    recvTransport,
    producer: null as unknown as MediasoupTypes.Producer,
    consumer: null,
    sendSession,
    sendKey,
    recvKey,
    sendCounter: 0,
    inboundReplay,
    inboundTransformError: null,
    outboundTransformError: null,
    micStream: null as unknown as MediaStream,
    joinRouterId: routerId,
    turnCredentialDigest: fnv1aHex(turnCredential),
    label: args.label,
  };
  state = peer;

  // Ciphertext probe gate (fail-closed): a sealed probe must differ from
  // its plaintext and must re-open — otherwise the E2EE path is vacuous.
  const probe = new TextEncoder().encode('rtc-loop-probe-frame');
  const probeAad = buildAad(sendSession.senderId, 0, 999999);
  const probeIv = new Uint8Array(DR_IV_LEN);
  crypto.getRandomValues(probeIv);
  let probeCt: ArrayBuffer;
  try {
    probeCt = await crypto.subtle.encrypt(
      {
        name: 'AES-GCM',
        iv: bytesToBuffer(probeIv),
        additionalData: bytesToBuffer(probeAad),
      },
      sendKey,
      bytesToBuffer(probe),
    );
  } catch {
    throw new PeerError(ERR_E2EE, `probe seal failed (${args.label})`);
  }
  const probeBody = new Uint8Array(probeCt);
  const probeDiffers =
    probeBody.length !== probe.length ||
    probeBody.some((b, i) => b !== probe[i]);
  if (!probeDiffers || probeBody.length !== probe.length + DR_GCM_TAG_LEN)
    throw new PeerError(ERR_E2EE, `probe not ciphertext (${args.label})`);
  try {
    const opened = await crypto.subtle.decrypt(
      {
        name: 'AES-GCM',
        iv: bytesToBuffer(probeIv),
        additionalData: bytesToBuffer(probeAad),
      },
      sendKey,
      bytesToBuffer(probeBody),
    );
    const back = new Uint8Array(opened);
    if (back.length !== probe.length || back.some((b, i) => b !== probe[i]))
      throw new Error('mismatch');
  } catch {
    throw new PeerError(ERR_E2EE, `probe re-open failed (${args.label})`);
  }

  // Fake-device audio (chromium launched with fake media flags).
  const micStream = await withDeadline(
    navigator.mediaDevices.getUserMedia({ audio: true }),
    ms,
    ERR_MEDIA_TIMEOUT,
    `getUserMedia (${args.label})`,
  );
  peer.micStream = micStream;
  const track = micStream.getAudioTracks()[0];
  if (!track)
    throw new PeerError(ERR_MEDIA_TIMEOUT, `no audio track (${args.label})`);

  // Produce through the 207e-connected transport; the native `produce`
  // event drives the 207c `produce` action (identity from the ticket).
  const produceDone = new Promise<string>((resolve, reject) => {
    sendNative.on('produce', ({ kind, rtpParameters }, callback, errback) => {
      emitAck(
        socket,
        'clientmessage',
        {
          action: 'produce',
          transport_id: sendNative.id,
          kind,
          rtp_parameters: rtpParameters,
        },
        ms,
      ).then(
        (res) => {
          try {
            const ok = requireType(res, 'produce', `produce (${args.label})`);
            if (typeof ok['producer_id'] !== 'string') throw new Error('no id');
            callback({ id: ok['producer_id'] as string });
            resolve(ok['producer_id'] as string);
          } catch (e) {
            errback(e instanceof Error ? e : new Error(String(e)));
            reject(e);
          }
        },
        (e) => {
          errback(e instanceof Error ? e : new Error(String(e)));
          reject(e);
        },
      );
    });
  });
  const producer = await withDeadline(
    sendNative.produce({
      track,
      stopTracks: false,
      onRtpSender: (sender) => attachOutboundE2ee(peer, sender),
    }),
    ms,
    ERR_PROTOCOL,
    `produce handshake (${args.label}, transport state ${sendTransport.state})`,
  );
  const producerId = await withDeadline(
    produceDone,
    ms,
    ERR_PROTOCOL,
    `produce ack (${args.label})`,
  );
  peer.producer = producer;

  return {
    routerId,
    turnCredentialPresent: true,
    turnCredentialDigest: peer.turnCredentialDigest,
    producerId,
    e2eeProbeCiphertext: true,
  };
}

/** Inline E2EE on the sender's encoded frames (public `onRtpSender` hook). */
function attachOutboundE2ee(peer: PeerState, sender: RTCRtpSender): void {
  const streams = sender.createEncodedStreams();
  const xform = new TransformStream({
    transform: async (chunk, controller) => {
      try {
        const plaintext = new Uint8Array(chunk.data as ArrayBuffer);
        const aad = buildAad(peer.sendSession.senderId, 0, peer.sendCounter);
        peer.sendCounter += 1;
        const iv = new Uint8Array(DR_IV_LEN);
        crypto.getRandomValues(iv);
        const ct = await crypto.subtle.encrypt(
          { name: 'AES-GCM', iv, additionalData: bytesToBuffer(aad) },
          peer.sendKey,
          bytesToBuffer(plaintext),
        );
        chunk.data = bytesToBuffer(concat(aad, iv, new Uint8Array(ct)));
        controller.enqueue(chunk);
      } catch (e) {
        if (peer.outboundTransformError === null)
          peer.outboundTransformError =
            e instanceof Error ? e.message : String(e);
        controller.error(e);
      }
    },
  });
  void streams.readable
    .pipeThrough(xform)
    .pipeTo(streams.writable)
    .then(undefined, () => {
      /* terminal transform errors are surfaced via peer state, never thrown */
    });
}

/** Inline E2EE-open on the receiver's encoded frames (public hook). */
function attachInboundE2ee(peer: PeerState, receiver: RTCRtpReceiver): void {
  const streams = receiver.createEncodedStreams();
  const xform = new TransformStream({
    transform: async (chunk, controller) => {
      try {
        const wire = new Uint8Array(chunk.data as ArrayBuffer);
        if (wire.length < DR_AAD_LEN + DR_IV_LEN + DR_GCM_TAG_LEN)
          throw new Error('short wire frame');
        const aad = wire.slice(0, DR_AAD_LEN);
        const iv = wire.slice(DR_AAD_LEN, DR_AAD_LEN + DR_IV_LEN);
        const ct = wire.slice(DR_AAD_LEN + DR_IV_LEN);
        const senderId = aad.slice(0, DR_SENDER_ID_LEN);
        const view = new DataView(aad.buffer, aad.byteOffset, aad.byteLength);
        const epochHigh = view.getUint32(16);
        const epochLow = view.getUint32(20);
        const counterHigh = view.getUint32(24);
        const counterLow = view.getUint32(28);
        if (epochHigh !== 0 || epochLow !== 0)
          throw new Error('non-zero epoch');
        if (
          !peer.inboundReplay.check(
            senderId,
            0,
            counterHigh * 2 ** 32 + counterLow,
          )
        )
          throw new Error('replay rejected');
        const open = await crypto.subtle.decrypt(
          {
            name: 'AES-GCM',
            iv: bytesToBuffer(iv),
            additionalData: bytesToBuffer(aad),
          },
          peer.recvKey,
          bytesToBuffer(ct),
        );
        const plain = new Uint8Array(open);
        chunk.data = bytesToBuffer(plain);
        controller.enqueue(chunk);
      } catch (e) {
        if (peer.inboundTransformError === null)
          peer.inboundTransformError =
            e instanceof Error ? e.message : String(e);
        controller.error(e);
      }
    },
  });
  void streams.readable
    .pipeThrough(xform)
    .pipeTo(streams.writable)
    .then(undefined, () => {
      /* terminal transform errors are surfaced via peer state, never thrown */
    });
}

interface StatsSummary {
  outboundBytes: number;
  inboundBytes: number;
  localType: string;
  remoteType: string;
  consumerPaused: boolean;
  trackMuted: boolean;
}

async function readStats(peer: PeerState): Promise<StatsSummary> {
  const [sendStats, recvStats] = await Promise.all([
    peer.producer.getStats(),
    peer.consumer === null ? null : peer.consumer.getStats(),
  ]);
  let outboundBytes = 0;
  let inboundBytes = 0;
  let localType = 'unknown';
  let remoteType = 'unknown';
  const byId = new Map<string, Record<string, unknown>>();
  sendStats.forEach((v, k) =>
    byId.set(k, v as unknown as Record<string, unknown>),
  );
  if (recvStats !== null)
    recvStats.forEach((v, k) =>
      byId.set(k, v as unknown as Record<string, unknown>),
    );
  for (const rep of byId.values()) {
    if (rep['type'] === 'outbound-rtp' && typeof rep['bytesSent'] === 'number')
      outboundBytes = Math.max(outboundBytes, rep['bytesSent'] as number);
    if (
      rep['type'] === 'inbound-rtp' &&
      typeof rep['bytesReceived'] === 'number'
    )
      inboundBytes = Math.max(inboundBytes, rep['bytesReceived'] as number);
  }
  for (const rep of byId.values()) {
    if (rep['type'] !== 'candidate-pair') continue;
    const selected =
      rep['nominated'] === true ||
      rep['selected'] === true ||
      rep['state'] === 'succeeded';
    if (!selected) continue;
    const local = byId.get(String(rep['localCandidateId']));
    const remote = byId.get(String(rep['remoteCandidateId']));
    if (local !== undefined && typeof local['candidateType'] === 'string')
      localType = local['candidateType'] as string;
    if (remote !== undefined && typeof remote['candidateType'] === 'string')
      remoteType = remote['candidateType'] as string;
    if (localType !== 'unknown') break;
  }
  return {
    outboundBytes,
    inboundBytes,
    localType,
    remoteType,
    consumerPaused: peer.consumer === null ? true : peer.consumer.paused,
    trackMuted:
      peer.consumer === null || peer.consumer.track === null
        ? true
        : peer.consumer.track.muted,
  };
}

/**
 * Phase 2: consume the remote peer's producer (id handed over through the
 * spec harness — never a server broadcast, which 207c does not define),
 * attach the inbound E2EE transform, and poll real RTP stats until media
 * flows both directions or the deadline fails the run closed.
 */
export async function consumeAndVerifyMedia(
  args: PeerConsumeArgs,
): Promise<MediaReport> {
  if (state === null) throw new PeerError(ERR_PROTOCOL, 'peer not booted');
  const peer = state;
  const ms = args.opTimeoutMs;

  const consumeRes = requireType(
    await emitAck(
      peer.raw,
      'clientmessage',
      {
        action: 'consume',
        transport_id: peer.recvNative.id,
        producer_id: args.remoteProducerId,
        rtp_capabilities: peer.concrete.rtpCapabilities,
      },
      ms,
    ),
    'consume',
    `consume (${peer.label})`,
  );
  const consumerId =
    typeof consumeRes['consumer_id'] === 'string'
      ? (consumeRes['consumer_id'] as string)
      : '';
  const kind = consumeRes['kind'];
  const rtpParameters = consumeRes[
    'rtp_parameters'
  ] as MediasoupTypes.RtpParameters;
  if (
    consumerId === '' ||
    (kind !== 'audio' && kind !== 'video') ||
    !isRecord(rtpParameters)
  )
    throw new PeerError(
      ERR_PROTOCOL,
      `consume reply missing fields (${peer.label})`,
    );

  // The recv transport's DTLS connect runs through the same 207e
  // `RtcTransport` lifecycle as the send side.
  const consumer = await withDeadline(
    peer.recvNative.consume({
      id: consumerId,
      producerId: args.remoteProducerId,
      kind,
      rtpParameters,
      onRtpReceiver: (receiver) => attachInboundE2ee(peer, receiver),
    }),
    ms,
    ERR_PROTOCOL,
    `consumer creation (${peer.label}, transport state ${peer.recvTransport.state})`,
  );
  peer.consumer = consumer;

  const start = Date.now();
  let last: StatsSummary | null = null;
  for (;;) {
    last = await readStats(peer);
    if (last.outboundBytes > 0 && last.inboundBytes > 0) break;
    if (Date.now() - start > ms) {
      const detail =
        `no two-way media (${peer.label}): out=${last.outboundBytes} ` +
        `in=${last.inboundBytes} consumerPaused=${last.consumerPaused} ` +
        `trackMuted=${last.trackMuted} sendState=${peer.sendTransport.state} ` +
        `recvState=${peer.recvTransport.state} ` +
        `inboundXform=${peer.inboundTransformError ?? 'ok'} ` +
        `outboundXform=${peer.outboundTransformError ?? 'ok'}`;
      throw new PeerError(ERR_MEDIA_TIMEOUT, detail);
    }
    await new Promise((r) => setTimeout(r, 500));
  }
  return {
    outboundBytesSent: last.outboundBytes,
    inboundBytesReceived: last.inboundBytes,
    selectedLocalCandidateType: last.localType,
    selectedRemoteCandidateType: last.remoteType,
  };
}

/** Phase 3: leave (last leave tears the room down), dispose everything. */
export async function leaveAndDispose(
  opTimeoutMs: number,
): Promise<LeaveReport> {
  if (state === null) throw new PeerError(ERR_PROTOCOL, 'peer not booted');
  const peer = state;
  state = null;
  let revoked = false;
  let remaining = -1;
  let transportsDisposed = -1;
  try {
    const leaveRes = requireType(
      await emitAck(peer.raw, 'leave', {}, opTimeoutMs),
      'leave',
      `leave (${peer.label})`,
    );
    revoked = leaveRes['revoked'] === true;
    remaining =
      typeof leaveRes['remaining'] === 'number'
        ? (leaveRes['remaining'] as number)
        : -1;
    transportsDisposed =
      typeof leaveRes['transports_disposed'] === 'number'
        ? (leaveRes['transports_disposed'] as number)
        : -1;
  } finally {
    try {
      peer.producer.close();
    } catch {
      /* terminal cleanup is best-effort */
    }
    try {
      if (peer.consumer !== null) peer.consumer.close();
    } catch {
      /* terminal cleanup is best-effort */
    }
    peer.sendTransport.close();
    peer.recvTransport.close();
    peer.rtcDevice.close();
    disposeSession(peer.sendSession);
    for (const track of peer.micStream.getTracks()) track.stop();
    peer.raw.disconnect();
  }
  return { revoked, remaining, transportsDisposed };
}

const driverApi: LoopDriverApi = {
  bootAndProduce,
  consumeAndVerifyMedia,
  leaveAndDispose,
};

window.__rtcLoopDriver = driverApi;
