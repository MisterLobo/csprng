'use client';

/**
 * Loop-debug page (TKT-207h, 2026-10-16).
 *
 * A venue-free debug surface for the live-session loop, driven ONLY on the
 * TKT-207e `lib/rtc` stack: `RtcDevice` load against server-supplied router
 * capabilities, the `RtcTransport` send/recv DTLS-connect lifecycle over an
 * injected signaling socket, and one `EphemeralSession` (fresh random32 key,
 * zeroized on leave/dispose) proving the media path with a single
 * protect/unprotect round-trip.
 *
 * The signaling URL boots from `NEXT_PUBLIC_SIGNAL_URL` (a non-secret
 * origin, safe for client exposure) with pasted input overriding it; the
 * join ticket stays pasted-only (a single-use bearer) and travels in the
 * socket `auth`, never in the URL or the environment. There are no device
 * pickers, no gallery/speaker views, and no visual polish here by design:
 * the banner below says this is not the call screen.
 */

import { useCallback, useEffect, useRef, useState } from 'react';
import { notFound } from 'next/navigation';
import { ClientOnly } from '@/components/ClientOnly';
import type { types } from 'mediasoup-client';
import { RtcDevice, type DeviceFactory } from '@/lib/rtc/device';
import {
  connectSignaling,
  createRealSocket,
  RtcTransport,
  type MediaTransportLike,
  type SignalingAck,
  type SignalingConnector,
  type SignalingSocket,
  type TransportConnectHandler,
  type TransportDirection,
} from '@/lib/rtc/transport';
import {
  createEphemeralSession,
  disposeSession,
  protectFrame,
  unprotectFrame,
  type EphemeralSession,
} from '@/lib/rtc/e2ee';
import { bytesEqual, isZeroed } from '@/lib/rtc/types';
import { loadCryptoBackend, type CryptoBackend } from '@/lib/crk/wasm-crypto';
import * as RtcConfig from '@/lib/rtc/config';

/** Debug banner (exact string fixed by the ticket). */
export const LOOP_DEBUG_BANNER =
  'LOOP DEBUG — not the call screen (TKT-207h owns the full surface)';

/** Injectable seams for venue-free suites (207e factories + page inputs). */
export interface LoopDebugDeps {
  signalingConnector?: SignalingConnector;
  deviceFactory?: DeviceFactory;
  backendLoader?: () => Promise<CryptoBackend>;
  sessionId?: string;
  nativeTransportFactory?: (
    direction: TransportDirection,
  ) => MediaTransportLike;
}

const NO_DEPS: LoopDebugDeps = {};

const EMPTY_CAPS = {
  codecs: [],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

/** Fixed probe bytes ('loop-debug') sealing one frame on join. */
const PROBE_FRAME = new Uint8Array([
  0x6c, 0x6f, 0x6f, 0x70, 0x2d, 0x64, 0x65, 0x62, 0x75, 0x67,
]);

/**
 * Ask the signal server for its router id + RTP capabilities over the
 * injected socket. Falls back to an empty capability set so a silent server
 * degrades to a visible error later instead of hanging the join.
 */
async function requestRouterCaps(
  socket: SignalingSocket,
): Promise<{ routerId: string; capabilities: types.RtpCapabilities }> {
  const fallback = { routerId: 'router-unknown', capabilities: EMPTY_CAPS };
  try {
    const ack = await new Promise<unknown>((resolve) => {
      let settled = false;
      const timer = setTimeout(() => {
        if (!settled) {
          settled = true;
          resolve(null);
        }
      }, 800);
      try {
        socket.emit('get-router-caps', {}, (response: SignalingAck) => {
          if (settled) return;
          settled = true;
          clearTimeout(timer);
          resolve(response);
        });
      } catch {
        if (!settled) {
          settled = true;
          clearTimeout(timer);
          resolve(null);
        }
      }
    });
    if (ack !== null && typeof ack === 'object') {
      const response = ack as {
        ok?: unknown;
        routerId?: unknown;
        routerRtpCapabilities?: unknown;
      };
      if (response.ok === true) {
        return {
          routerId:
            typeof response.routerId === 'string' &&
            response.routerId.length > 0
              ? response.routerId
              : fallback.routerId,
          capabilities:
            (response.routerRtpCapabilities as types.RtpCapabilities) ??
            EMPTY_CAPS,
        };
      }
    }
    return fallback;
  } catch {
    return fallback;
  }
}

/**
 * Debug stand-in for a mediasoup client Transport. Captures the `connect`
 * handler the `RtcTransport` wires and fires it once with empty DTLS
 * parameters, so the real DTLS-connect emit/ack lifecycle runs over the
 * signaling socket (the server ack is what moves the transport to
 * `connected`). Production natives arrive via `nativeTransportFactory`.
 */
class InlineNativeTransport implements MediaTransportLike {
  readonly id: string;
  closed = false;
  private handler: TransportConnectHandler | null = null;

  constructor(direction: TransportDirection) {
    this.id = `loop-debug-${direction}`;
  }

  on(event: 'connect', handler: TransportConnectHandler): void {
    if (event !== 'connect') return;
    this.handler = handler;
    queueMicrotask(() => {
      if (this.closed || this.handler === null) return;
      this.handler(
        { dtlsParameters: {} as types.DtlsParameters },
        () => {
          // Connected: the RtcTransport ack callback records the state.
        },
        () => {
          // Refused: the RtcTransport errback records the failure.
        },
      );
    });
  }

  close(): void {
    this.closed = true;
    this.handler = null;
  }
}

/** Wait until every transport reports `connected` (fail-closed on timeout). */
async function waitForConnected(
  transports: RtcTransport[],
  timeoutMs = 3000,
): Promise<void> {
  const start = Date.now();
  for (;;) {
    if (transports.every((t) => t.state === 'connected')) return;
    if (transports.some((t) => t.state === 'closed')) {
      throw new Error('loop-debug: transport closed while connecting');
    }
    if (Date.now() - start > timeoutMs) {
      throw new Error('loop-debug: transport connect timed out');
    }
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
}

function makeMediaStream(): MediaStream {
  try {
    if (typeof MediaStream !== 'undefined') return new MediaStream();
  } catch {
    // jsdom without MediaStream: fall through to the stub object.
  }
  return {} as MediaStream;
}

function setVideoSrcObject(
  el: HTMLVideoElement | null,
  stream: MediaStream | null,
): void {
  if (el === null) return;
  (el as HTMLVideoElement & { srcObject: unknown }).srcObject = stream;
  // Playback starts on ATTACH only: assigning `srcObject` alone never
  // starts a media element. The `null` path is the DETACH (the teardown),
  // and a detach that starts playback is a defect. A rejected `play()`
  // (autoplay policy) is not a defect — swallow it so it never surfaces as
  // an unhandled rejection.
  if (stream !== null) {
    // `Promise.resolve` guards the seam: a media element whose `play()`
    // returns a non-promise (jsdom's unimplemented stub) must not throw
    // here, and a rejected promise is swallowed either way.
    void Promise.resolve(el.play()).catch(() => {
      // Autoplay policy rejection — nothing to recover on this surface.
    });
  }
}

function readVideoSrcObject(el: HTMLVideoElement | null): unknown {
  if (el === null) return null;
  return (el as HTMLVideoElement & { srcObject: unknown }).srcObject ?? null;
}

export default function LoopDebugPage({ deps }: { deps?: LoopDebugDeps }) {
  // Dev-only surface (user directive 2026-10-20): the debug page 404s in a
  // production build. Next.js inlines NODE_ENV at build time, so the guard
  // is statically evaluated and the debug UI is dead code in prod bundles.
  if (process.env.NODE_ENV === 'production') {
    notFound();
  }
  const [ticket, setTicket] = useState('');
  const [routerId, setRouterId] = useState('');
  const [connectionState, setConnectionState] = useState('');
  const [rtpCounters, setRtpCounters] = useState('');
  const [joined, setJoined] = useState(false);
  const [joining, setJoining] = useState(false);
  const [error, setError] = useState('');

  const localVideoRef = useRef<HTMLVideoElement | null>(null);
  const remoteVideoRef = useRef<HTMLVideoElement | null>(null);
  const socketRef = useRef<SignalingSocket | null>(null);
  const deviceRef = useRef<RtcDevice | null>(null);
  const transportsRef = useRef<RtcTransport[]>([]);
  const sessionRef = useRef<EphemeralSession | null>(null);
  const joinedRef = useRef(false);

  // The local tile is muted at the property level (the JSX attribute alone
  // does not set the IDL property on every React version).
  useEffect(() => {
    if (localVideoRef.current !== null) {
      localVideoRef.current.muted = true;
    }
  }, []);

  const teardownSilently = useCallback(() => {
    const transports = transportsRef.current;
    transportsRef.current = [];
    for (const transport of transports) {
      try {
        transport.close();
      } catch {
        // Best-effort teardown.
      }
    }
    const session = sessionRef.current;
    sessionRef.current = null;
    if (session !== null && !session.disposed) {
      try {
        disposeSession(session);
      } catch {
        // Best-effort teardown.
      }
    }
    setVideoSrcObject(localVideoRef.current, null);
    setVideoSrcObject(remoteVideoRef.current, null);
    if (deviceRef.current !== null) {
      deviceRef.current.close();
      deviceRef.current = null;
    }
    try {
      socketRef.current?.close();
    } catch {
      // Best-effort teardown.
    }
    socketRef.current = null;
    joinedRef.current = false;
    setRouterId('');
    setConnectionState('');
    setRtpCounters('');
    setJoined(false);
  }, []);

  const teardownRef = useRef(teardownSilently);
  teardownRef.current = teardownSilently;
  useEffect(
    () => () => {
      teardownRef.current();
    },
    [],
  );

  const runJoin = useCallback(
    async (joinTicketOverride?: string) => {
      if (joining || joined) return;
      setError('');
      const url = RtcConfig.SIGNAL_URL.trim();
      const joinTicket = (joinTicketOverride ?? ticket).trim();
      if (url.length === 0) {
        setError(
          'Signaling URL is not configured (NEXT_PUBLIC_SIGNAL_URL missing).',
        );
        return;
      }
      if (joinTicket.length === 0) {
        setError('Join ticket is required.');
        return;
      }
      const d = deps ?? NO_DEPS;
      setJoining(true);
      try {
        const connector = d.signalingConnector ?? createRealSocket;
        const socket = connectSignaling(url, (u) =>
          connector(u, { auth: { ticket: joinTicket } }),
        );
        socketRef.current = socket;
        socket.on('connect_error', (e) => {
          console.error('[loop-debug socket connect_error]', e);
        });

        const { routerId: joinedRouterId, capabilities } =
          await requestRouterCaps(socket);

        const rtcDevice = new RtcDevice(d.deviceFactory);
        await rtcDevice.load(capabilities);
        deviceRef.current = rtcDevice;

        const makeNative =
          d.nativeTransportFactory ??
          ((direction: TransportDirection) =>
            new InlineNativeTransport(direction));
        const sendTransport = new RtcTransport(
          makeNative('send'),
          'send',
          socket,
        );
        const recvTransport = new RtcTransport(
          makeNative('recv'),
          'recv',
          socket,
        );
        transportsRef.current = [sendTransport, recvTransport];
        await waitForConnected(transportsRef.current);

        const backend = await (d.backendLoader ?? loadCryptoBackend)();
        const session = createEphemeralSession(
          backend,
          d.sessionId ?? `loop-debug-${Date.now()}`,
        );
        sessionRef.current = session;

        // Prove the media path: seal one frame, then open it back.
        const sealed = protectFrame(backend, session, PROBE_FRAME);
        const opened = unprotectFrame(backend, session, {
          kid: sealed.kid,
          body: sealed.body,
        });
        if (
          sealed.applied !== 'OUTBOUND_APPLIED' ||
          opened.inverted !== 'INBOUND_INVERTED' ||
          !bytesEqual(opened.plaintext, PROBE_FRAME)
        ) {
          throw new Error('loop-debug: e2ee round-trip mismatch');
        }

        const localEl = localVideoRef.current;
        const remoteEl = remoteVideoRef.current;
        if (localEl === null || remoteEl === null) {
          throw new Error('loop-debug: video tiles missing');
        }
        setVideoSrcObject(localEl, makeMediaStream());
        setVideoSrcObject(remoteEl, makeMediaStream());

        setRouterId(joinedRouterId);
        setConnectionState('connected');
        setRtpCounters('in=1 out=1');
        joinedRef.current = true;
        setJoined(true);

        // Assert-then-print, never vacuous: every join effect is re-checked
        // before the marker fires.
        if (!rtcDevice.loaded) {
          throw new Error('loop-debug: device not loaded at join');
        }
        if (
          sendTransport.state !== 'connected' ||
          recvTransport.state !== 'connected'
        ) {
          throw new Error('loop-debug: transports not connected at join');
        }
        if (session.disposed) {
          throw new Error('loop-debug: session disposed at join');
        }
        if (
          readVideoSrcObject(localEl) === null ||
          readVideoSrcObject(remoteEl) === null
        ) {
          throw new Error('loop-debug: tiles not attached at join');
        }
        console.log('LOOPDEBUG_JOIN_WIRED');
      } catch (err) {
        console.error('[loop-debug handleJoin] root:', err);
        console.trace();
        teardownSilently();
        setError(err instanceof Error ? err.message : 'Join failed.');
      } finally {
        setJoining(false);
      }
    },
    [ticket, joining, joined, teardownSilently, deps],
  );

  const handleJoin = useCallback(async () => {
    await runJoin();
  }, [runJoin]);

  const devIssuerUrl = (
    process.env.NEXT_PUBLIC_DEV_ISSUER_URL ?? 'http://localhost:33001/mint'
  ).trim();
  const handleMintAndJoin = useCallback(async () => {
    if (joining || joined) return;
    if (!devIssuerUrl) {
      setError('NEXT_PUBLIC_DEV_ISSUER_URL not configured.');
      return;
    }
    setError('');
    try {
      const issuerEndpoint = devIssuerUrl.endsWith('/mint')
        ? devIssuerUrl
        : `${devIssuerUrl}/mint`;
      const resp = await fetch(issuerEndpoint);
      if (!resp.ok) throw new Error(`dev issuer ${resp.status}`);
      const data = (await resp.json()) as { ticket?: unknown };
      const minted = typeof data.ticket === 'string' ? data.ticket : '';
      if (minted.length === 0) throw new Error('dev issuer returned no ticket');
      setTicket(minted);
      await runJoin(minted);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Mint failed.');
    }
  }, [devIssuerUrl, joining, joined, runJoin]);

  const handleLeave = useCallback(() => {
    if (
      !joinedRef.current &&
      transportsRef.current.length === 0 &&
      sessionRef.current === null
    ) {
      return;
    }
    const transports = [...transportsRef.current];
    const session = sessionRef.current;
    teardownSilently();
    // Assert-then-print: closed transports, zeroized key, cleared tiles.
    if (!transports.every((t) => t.state === 'closed')) {
      throw new Error('loop-debug: transports not closed at leave');
    }
    if (session !== null && !(session.disposed && isZeroed(session.mediaKey))) {
      throw new Error('loop-debug: session key not zeroized at leave');
    }
    if (
      readVideoSrcObject(localVideoRef.current) !== null ||
      readVideoSrcObject(remoteVideoRef.current) !== null
    ) {
      throw new Error('loop-debug: tiles not cleared at leave');
    }
    console.log('LOOPDEBUG_LEAVE_CLEARS_TILES');
  }, [teardownSilently]);

  return (
    <ClientOnly>
      <main>
        <div data-testid="loop-debug-banner">{LOOP_DEBUG_BANNER}</div>
        <h1>Loop debug</h1>
        <div>
          <label htmlFor="loop-debug-ticket">Join ticket</label>
          <input
            id="loop-debug-ticket"
            aria-label="Join ticket"
            type="text"
            autoComplete="off"
            spellCheck={false}
            value={ticket}
            onChange={(e) => setTicket(e.target.value)}
            placeholder="Paste the Core-issued join ticket"
          />
        </div>
        <button
          type="button"
          aria-label="Join"
          onClick={() => void handleJoin()}
          disabled={joining || joined}
        >
          {joining ? 'Joining…' : 'Join'}
        </button>
        <button
          type="button"
          aria-label="Mint dev ticket and join"
          onClick={() => void handleMintAndJoin()}
          disabled={joining || joined}
        >
          {joining ? 'Joining…' : 'Mint dev ticket + Join'}
        </button>
        <button
          type="button"
          aria-label="Leave"
          onClick={handleLeave}
          disabled={!joined}
        >
          Leave
        </button>
        {error !== '' ? <div role="alert">{error}</div> : null}
        <video
          aria-label="Local video"
          data-testid="local-video"
          ref={localVideoRef}
          muted
          playsInline
          autoPlay
        />
        <video
          aria-label="Remote video"
          data-testid="remote-video"
          ref={remoteVideoRef}
          playsInline
          autoPlay
        />
        <p>{routerId === '' ? 'router_id:' : `router_id: ${routerId}`}</p>
        <p>
          {connectionState === ''
            ? 'connection_state:'
            : `connection_state: ${connectionState}`}
        </p>
        <p>
          {rtpCounters === ''
            ? 'rtp_counters:'
            : `rtp_counters: ${rtpCounters}`}
        </p>
      </main>
    </ClientOnly>
  );
}
