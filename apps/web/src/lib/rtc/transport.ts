/**
 * Send/recv Transport lifecycle + signaling + relay envelope (TKT-207e,
 * 2026-10-16).
 *
 * `RtcTransport` wraps one mediasoup client Transport (send or recv): it
 * wires the native `connect` event to the signal server over an injected
 * `SignalingSocket` (production: `socket.io-client`), tracks
 * `new → connecting → connected → closed`, and exposes the guarded native
 * transport for produce/consume once connected.
 *
 * The relay envelope (`RelayPacket`) is what the SFU observes: a cleartext
 * `kid` header plus a ciphertext `body`. `observeRelayedPacket` reports the
 * two AC4 properties without ever seeing key material.
 *
 * Interim posture (TKT-207a `G-INTERIM-RTC-ENFORCEMENT`): zero environment
 * lookups — the signaling URL arrives as an argument — and no production
 * key module is reached. Socket and native-transport implementations are
 * injectable so suites run without a server or a browser RTC stack.
 */

import { io, type Socket } from 'socket.io-client';
import type { types } from 'mediasoup-client';
import { bytesEqual } from './types';

/** Thrown when `connectSignaling` gets an empty/non-string URL. */
export const SIGNAL_URL_INVALID = 'rtc: signaling url invalid';

/** Thrown when a closed transport is used. */
export const TRANSPORT_CLOSED = 'rtc: transport closed';

/** Thrown when the native transport is touched before `connected`. */
export const TRANSPORT_NOT_CONNECTED = 'rtc: transport not connected';

/** Raised to the native `errback` when the server refuses the connect. */
export const TRANSPORT_CONNECT_REFUSED = 'rtc: transport connect refused';

/** Thrown when a relay packet is built with an empty `kid`. */
export const RELAY_KID_EMPTY = 'rtc: relay kid empty';

/** Thrown when a relay packet is built with an empty body. */
export const RELAY_BODY_EMPTY = 'rtc: relay body empty';

/** Minimal ack shape the signal server returns for transport-connect. */
export interface SignalingAck {
  ok: boolean;
  error?: string;
}

/** Minimal structural view of the signaling socket this module drives. */
export interface SignalingSocket {
  emit(
    event: string,
    payload: Record<string, unknown>,
    ack?: (response: SignalingAck) => void,
  ): void;
  on(event: string, listener: (...args: unknown[]) => void): void;
  close(): void;
  readonly connected: boolean;
}

/** Injectable `socket.io-client` entry point (production: `io`). */
export type SignalingConnector = (
  url: string,
  options?: Record<string, unknown>,
) => SignalingSocket;

/** Production connector: a real `socket.io-client` socket (browser-side). */
export function createRealSocket(
  url: string,
  options?: Record<string, unknown>,
): SignalingSocket {
  return io(url, options) as unknown as SignalingSocket;
}

/** `Socket` re-export for call sites that keep the concrete type. */
export type SignalingNativeSocket = Socket;

/**
 * Open the signaling channel to the TKT-207c socket.io endpoint.
 * The URL is a caller argument — never read from the environment.
 */
export function connectSignaling(
  url: string,
  connect: SignalingConnector = createRealSocket,
): SignalingSocket {
  if (typeof url !== 'string' || url.length === 0)
    throw new Error(SIGNAL_URL_INVALID);
  return connect(url, { autoConnect: true });
}

/** Native `connect`-event handler shape (`{dtlsParameters}, cb, errcb`). */
export type TransportConnectHandler = (
  params: { dtlsParameters: types.DtlsParameters },
  callback: () => void,
  errback: (error: Error) => void,
) => void;

/** Native mediasoup `produce`/`consume` event info (real media path). */
export interface NativeMediaInfo {
  readonly kind: string;
  readonly rtpParameters: unknown;
  readonly producerId?: string;
}

/** Native event callback/errback mediasoup supplies to produce/consume. */
export type NativeMediaCallback = (params: { id: string }) => void;
export type NativeMediaErrback = (error: Error) => void;
export type NativeMediaHandler = (
  info: NativeMediaInfo,
  callback: NativeMediaCallback,
  errback: NativeMediaErrback,
) => void;

/** The producer/consumer handle a native transport hands back. */
export interface NativeTrackHandle {
  readonly id: string;
  readonly kind?: string;
  readonly track?: MediaStreamTrack;
  /**
   * Close THIS producer only (TKT-207an). Real mediasoup Producers carry
   * `.close()`; it is distinct from the transport-wide `RtcTransport.close()`.
   */
  close?: () => void | Promise<void>;
}

/** Real local track publication and remote attachment operands. */
export interface NativeProduceParams {
  readonly kind: string;
  readonly track: MediaStreamTrack;
  /**
   * mediasoup-client's `stopTracks` (default `true`). `false` keeps the real
   * acquired track alive across `Producer.close()` so a toggle can republish
   * the very same track instead of an ended one.
   */
  readonly stopTracks?: boolean;
}
export interface NativeConsumeParams {
  readonly id: string;
  readonly producerId?: string;
  readonly kind: string;
  readonly rtpParameters: unknown;
}

/** Minimal structural view of the mediasoup client Transport driven here. */
export interface MediaTransportLike {
  readonly id: string;
  readonly closed: boolean;
  on(event: 'connect', handler: TransportConnectHandler): void;
  close(): void;
  /**
   * Optional native event seam. Real mediasoup transports expose `.on`; fake
   * transports may supply this adapter directly. Absent ⇒ signaling-only.
   */
  onMediaEvent?: (
    event: 'produce' | 'consume',
    handler: NativeMediaHandler,
  ) => void;
  /** Publish a real local track; returns the server-backed producer handle. */
  produce?: (params: NativeProduceParams) => Promise<NativeTrackHandle>;
  /** Attach a remote producer; the handle carries the real remote track. */
  consume?: (params: NativeConsumeParams) => Promise<NativeTrackHandle>;
  /**
   * Close ONE producer by its opaque id (TKT-207an). Optional native fallback
   * for transports whose handle does not expose a per-producer `close`; it is
   * NOT the terminal transport `close()` above.
   */
  closeProducer?: (producerId: string) => Promise<void>;
}

/** Send side produces; recv side consumes. Fixed at construction. */
export type TransportDirection = 'send' | 'recv';

/** Lifecycle: wired on first produce/consume, terminal on `close`. */
export type TransportState = 'new' | 'connecting' | 'connected' | 'closed';

/**
 * One mediasoup client Transport (send or recv) with its DTLS-connect
 * handshake driven through the signaling socket.
 */
export class RtcTransport {
  private transportState: TransportState = 'new';

  constructor(
    private readonly transport: MediaTransportLike,
    readonly direction: TransportDirection,
    private readonly socket: SignalingSocket,
  ) {
    this.transport.on('connect', ({ dtlsParameters }, callback, errback) => {
      void this.handleConnect(dtlsParameters, callback, errback);
    });
  }

  /** Current lifecycle state (terminal once `closed`). */
  get state(): TransportState {
    return this.transportState;
  }

  /** The native transport id assigned by the server. */
  get id(): string {
    return this.transport.id;
  }

  /**
   * The native transport for produce/consume once connected. Guarded:
   * throws before `connected` and after `close`.
   */
  nativeTransport(): MediaTransportLike {
    if (this.transportState === 'closed') throw new Error(TRANSPORT_CLOSED);
    if (this.transportState !== 'connected')
      throw new Error(TRANSPORT_NOT_CONNECTED);
    return this.transport;
  }

  /** Terminal: close the native transport. The session socket is untouched. */
  close(): void {
    if (this.transportState === 'closed') return;
    this.transportState = 'closed';
    this.transport.close();
  }

  private handleConnect(
    dtlsParameters: types.DtlsParameters,
    callback: () => void,
    errback: (error: Error) => void,
  ): void {
    if (this.transportState === 'closed') {
      errback(new Error(TRANSPORT_CLOSED));
      return;
    }
    this.transportState = 'connecting';
    this.socket.emit(
      'transport-connect',
      { transportId: this.transport.id, dtlsParameters },
      (ack: SignalingAck) => {
        if (this.transportState === 'closed') {
          errback(new Error(TRANSPORT_CLOSED));
          return;
        }
        if (ack.ok) {
          this.transportState = 'connected';
          callback();
        } else {
          this.transportState = 'new';
          errback(new Error(TRANSPORT_CONNECT_REFUSED));
        }
      },
    );
  }
}

/**
 * What the SFU relays: a cleartext key-id header plus the sealed body.
 * The SFU holds no content key — it routes on `kid` and forwards `body`
 * opaque (TKT-207b owns the server half; this is the client-side shape).
 */
export interface RelayPacket {
  readonly kid: string;
  readonly body: Uint8Array;
}

/** Build the relay envelope (rejects empty header/body fail-closed). */
export function buildRelayPacket(kid: string, body: Uint8Array): RelayPacket {
  if (typeof kid !== 'string' || kid.length === 0)
    throw new Error(RELAY_KID_EMPTY);
  // NOTE: `ArrayBuffer.isView` (not `instanceof Uint8Array`) — suites run
  // under jsdom, whose TextEncoder hands back a foreign-realm view.
  if (!ArrayBuffer.isView(body) || body.length === 0)
    throw new Error(RELAY_BODY_EMPTY);
  return { kid, body: body as Uint8Array };
}

/** The two SFU-observable properties (AC4 contract). */
export interface RelayObservation {
  /** True when the observed body differs from the known plaintext. */
  readonly bodyIsCiphertext: boolean;
  /** True when the `kid` header is present and readable. */
  readonly kidReadable: boolean;
}

/**
 * Observe one relayed packet against the known plaintext (test/harness
 * view — the SFU itself never sees plaintext). Reports whether the body
 * is ciphertext and whether the header stayed readable.
 */
export function observeRelayedPacket(
  packet: RelayPacket,
  plaintext: Uint8Array,
): RelayObservation {
  return {
    bodyIsCiphertext:
      packet.body.length > 0 && !bytesEqual(packet.body, plaintext),
    kidReadable: packet.kid.length > 0,
  };
}
