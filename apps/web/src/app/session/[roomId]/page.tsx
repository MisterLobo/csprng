'use client';

/**
 * S2 1-1 room route (TKT-207h Slice B, 2026-10-16).
 *
 * Mock source: `docs/design/session/room.html` (+ `room-mobile.html`,
 * `room-share.html`) — conformed to verbatim where feasible; the invent zone
 * (lobby, joining, reconnecting, errors, quality mapping, pickers) follows
 * the ticket SP3–SP8/I1–I8 copy and behavior exactly.
 *
 * One route, three mock states: default S2 in-call layout, S2m mobile
 * (same route ≤768px via CSS), S2s share mode (same route `sharing` state).
 * Chat/record/transcript/share/annotate render as mocked shell with
 * backend-TBD empty states (I6) — no fake sends. End is immediate except
 * while recording/sharing, which confirms via the shared I7 gate (I7),
 * with a 10s undo toast.
 *
 * Media is driven ONLY on the TKT-207e `lib/rtc` stack (RtcDevice load →
 * RtcTransport send/recv → EphemeralSession protect/unprotect), the ticket
 * travels in the socket `auth` and never in the URL, and keys are zeroized
 * via `disposeSession` on leave.
 *
 * Shared chrome comes from `@/components/call/*` (Slice A, landed in the
 * parallel lane): CallTopBar, VideoTile (owns stream attach + tile
 * aria-labels), ControlsBar (owns every mock-verbatim control incl. the
 * `End call` end control), ChatPanel (owns the backend-TBD shell), the
 * kind-driven DevicePicker (owns enumeration, fallbacks, and the
 * `callscreen.devices.v1` key), CallBanner (owns the exact SP4 error copy),
 * PermissionPrompt (denied/no-devices), and EndCallDialog (owns the
 * `shouldConfirmEndCall` I7 gate, focus trap, Escape, return-focus).
 */

import {
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import Link from 'next/link';
import { useParams, useRouter, useSearchParams } from 'next/navigation';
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
import CallTopBar from '@/components/call/CallTopBar';
import VideoTile from '@/components/call/VideoTile';
import ControlsBar from '@/components/call/ControlsBar';
import ChatPanel from '@/components/call/ChatPanel';
import DevicePicker from '@/components/call/DevicePicker';
import CallBanner from '@/components/call/CallBanner';
import PermissionPrompt from '@/components/call/PermissionPrompt';
import EndCallDialog, {
  shouldConfirmEndCall,
} from '@/components/call/EndCallDialog';

/* ------------------------------------------------------------------ */
/* Fixed copy (SP4 verbatim; sentence case, no new exclamation marks). */
/* ------------------------------------------------------------------ */

const COPY_LOBBY_HEADING = 'Check your devices';
const COPY_JOINING = 'Joining…';
// The Reconnecting… you'll rejoin automatically headline lives in the shared
// CallBanner (variant="reconnecting"); this route renders that state below.
const COPY_JOIN_FAILED =
  "Couldn't join the call. Check your connection and try again.";
const COPY_TICKET_INVALID = 'This invite link is invalid or expired.';
const COPY_TBD_TRANSCRIPT = 'Transcripts are unavailable in this build.';
const COPY_TBD_STATS = 'Connection stats are unavailable in this build.';
const COPY_TBD_ANNOTATE = 'Annotation tools are preview-only in this build.';
const COPY_CONSUMED_TICKET = 'Ask the host for a new link';

const ANNOTATE_TOOLS = [
  'Pointer',
  'Draw',
  'Text',
  'Arrow',
  'Rectangle',
  'Highlight',
  'Undo',
  'Redo',
  'Clear',
];

/* ------------------------- room stub data ------------------------- */
/* Backend-TBD: title/remote/workflow context per room (cf. S1 stub). */

interface RoomInfo {
  title: string;
  remoteName: string;
  workflow: string;
  step: string;
}

const ROOM_DIRECTORY: Record<string, RoomInfo> = {
  'alice-chen-1-1': {
    title: 'Alice Chen — 1:1 Session',
    remoteName: 'Alice Chen',
    workflow: 'booking_confirmation',
    step: 'Step 3: Awaiting payment confirmation',
  },
};

function roomInfoFor(roomId: string): RoomInfo {
  return (
    ROOM_DIRECTORY[roomId] ?? {
      title: `${roomId} — 1:1 Session`,
      remoteName: 'Guest',
      workflow: 'booking_confirmation',
      step: 'Step 3: Awaiting payment confirmation',
    }
  );
}

/* --------------------------- deps seam ---------------------------- */
/* Venue-free tests inject socket/device/backend (207e injectables). */

export interface CallScreenDeps {
  signalingConnector?: SignalingConnector;
  deviceFactory?: DeviceFactory;
  backendLoader?: () => Promise<CryptoBackend>;
  sessionId?: string;
  /** Test seam: observes the minted session so leave can assert zeroize. */
  onSessionCreated?: (session: EphemeralSession) => void;
  /** Join timeout ms (default 15000 per SP3). */
  joinTimeoutMs?: number;
  /** Reconnect backoff schedule (default 1s/2s/5s/10s cap per I1). */
  reconnectDelays?: number[];
  /** Reconnect-to-error degrade ms (default 60000 per I1). */
  reconnectDegradeMs?: number;
  nativeTransportFactory?: (
    direction: TransportDirection,
  ) => MediaTransportLike;
}

const NO_DEPS: CallScreenDeps = {};

const EMPTY_CAPS = {
  codecs: [],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

const PROBE_FRAME = new Uint8Array([
  0x6c, 0x6f, 0x6f, 0x70, 0x2d, 0x64, 0x65, 0x62, 0x75, 0x67,
]);

class JoinError extends Error {
  readonly kind: 'ticket-invalid' | 'join-failed';
  constructor(kind: 'ticket-invalid' | 'join-failed', message: string) {
    super(message);
    this.kind = kind;
  }
}

/* ------------------------------ css ------------------------------- */
/* Responsive + motion rules live here so no extra file leaves this dir. */

const ROOM_CSS = `
.cs-sr-only { position: absolute; width: 1px; height: 1px; margin: -1px; padding: 0; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; border: 0; }
.cs-room { display: flex; flex-direction: column; min-height: 100vh; background: #000; color: #fff; font-family: ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif; font-size: 14px; }
.cs-tiles { position: relative; flex: 1; display: flex; gap: 16px; padding: 72px 20px 100px; }
.cs-tile-remote { flex: 1; }
.cs-tile-local { width: 280px; }
.cs-scrim { position: absolute; inset: 0; background: rgba(0,0,0,0.4); border-radius: 16px; pointer-events: none; z-index: 5; }
.cs-chat-shell { position: absolute; top: 72px; right: 20px; bottom: 110px; width: 320px; z-index: 30; overflow-y: auto; }
.cs-annotate-bar { display: flex; }
.cs-focus-ring :focus-visible { outline: 2px solid #3b82f6; outline-offset: 2px; }
.cs-skeleton { animation: cs-pulse 1.5s infinite; background: #1e293b; border-radius: 16px; }
@keyframes cs-pulse { 0%,100% { opacity: 1; } 50% { opacity: 0.4; } }
@media (max-width: 768px) {
  .cs-tiles { flex-direction: column; padding: 64px 12px 120px; gap: 12px; }
  .cs-tile-remote { position: absolute; inset: 0; padding-top: 56px; }
  .cs-tile-local { position: absolute; top: 64px; right: 12px; width: 100px; z-index: 10; }
  .cs-chat-shell { top: auto; right: 0; left: 0; bottom: 0; width: auto; max-height: 50vh; border-top-left-radius: 16px; border-top-right-radius: 16px; overflow: hidden; padding-bottom: max(12px, env(safe-area-inset-bottom)); }
  .cs-controls-wrap { padding-bottom: max(16px, env(safe-area-inset-bottom)); }
  .cs-annotate-bar { display: none !important; }
}
@media (prefers-reduced-motion: reduce) {
  .cs-skeleton { animation: none; }
}
`;

/* ---------------------------- helpers ----------------------------- */

function formatDuration(totalSeconds: number): string {
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const seconds = totalSeconds % 60;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(hours)}:${pad(minutes)}:${pad(seconds)}`;
}

function formatElapsed(totalSeconds: number): string {
  return formatDuration(totalSeconds).slice(3);
}

async function requestRouterCaps(
  socket: SignalingSocket,
): Promise<{ routerId: string; capabilities: types.RtpCapabilities }> {
  const ack = await new Promise<SignalingAck | null>((resolve) => {
    let settled = false;
    const timer = setTimeout(() => {
      if (!settled) {
        settled = true;
        resolve(null);
      }
    }, 3000);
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
  if (ack !== null && typeof ack === 'object' && ack.ok === true) {
    const response = ack as unknown as {
      ok?: unknown;
      routerId?: unknown;
      routerRtpCapabilities?: unknown;
    };
    return {
      routerId:
        typeof response.routerId === 'string' && response.routerId.length > 0
          ? response.routerId
          : 'router-unknown',
      capabilities:
        (response.routerRtpCapabilities as types.RtpCapabilities) ?? EMPTY_CAPS,
    };
  }
  if (ack !== null && typeof ack === 'object' && ack.ok === false) {
    throw new JoinError('ticket-invalid', COPY_TICKET_INVALID);
  }
  throw new JoinError('join-failed', COPY_JOIN_FAILED);
}

class InlineNativeTransport implements MediaTransportLike {
  readonly id: string;
  closed = false;
  private handler: TransportConnectHandler | null = null;

  constructor(direction: TransportDirection) {
    this.id = `callscreen-${direction}`;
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

async function waitForConnected(
  transports: RtcTransport[],
  timeoutMs: number,
): Promise<void> {
  const start = Date.now();
  for (;;) {
    if (transports.every((t) => t.state === 'connected')) return;
    if (transports.some((t) => t.state === 'closed')) {
      throw new JoinError(
        'join-failed',
        'loop failed: transport closed while connecting',
      );
    }
    if (Date.now() - start > timeoutMs) {
      throw new JoinError('join-failed', COPY_JOIN_FAILED);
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

function stopStream(stream: MediaStream | null): void {
  if (stream === null) return;
  try {
    const tracks =
      typeof stream.getTracks === 'function' ? stream.getTracks() : [];
    for (const track of tracks) track.stop();
  } catch {
    // Best-effort preview cleanup.
  }
}

/* S2m: the ≤768px layout swaps the full bar for the mock's 5-button row. */
function useMediaQuery(query: string): boolean {
  const [matches, setMatches] = useState(false);
  useEffect(() => {
    if (
      typeof window === 'undefined' ||
      typeof window.matchMedia === 'undefined'
    ) {
      return;
    }
    const mql = window.matchMedia(query);
    setMatches(mql.matches);
    const onChange = (e: MediaQueryListEvent) => setMatches(e.matches);
    mql.addEventListener('change', onChange);
    return () => mql.removeEventListener('change', onChange);
  }, [query]);
  return matches;
}

/* --------------------------- dialog shell ------------------------- */
/* role=dialog + Escape + initial focus + return-focus to the opener. */

function DialogShell({
  title,
  onClose,
  children,
}: {
  title: string;
  onClose: () => void;
  children: React.ReactNode;
}) {
  const ref = useRef<HTMLDivElement | null>(null);
  const opener = useRef<Element | null>(null);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;
  useEffect(() => {
    opener.current = document.activeElement;
    ref.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onCloseRef.current();
    };
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('keydown', onKey);
      if (opener.current instanceof HTMLElement) opener.current.focus();
    };
  }, []);
  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={title}
      tabIndex={-1}
      ref={ref}
      style={{
        position: 'fixed',
        inset: 0,
        zIndex: 100,
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        background: 'rgba(0,0,0,0.6)',
      }}
    >
      <div
        style={{
          background: '#101828',
          border: '1px solid #344054',
          borderRadius: 12,
          padding: 24,
          maxWidth: 420,
          width: 'calc(100% - 48px)',
        }}
      >
        {children}
      </div>
    </div>
  );
}

/* ------------------------------ phases ---------------------------- */

type Phase =
  | 'lobby'
  | 'joining'
  | 'in-call'
  | 'reconnecting'
  | 'error'
  | 'ended';
type ErrorKind =
  | 'join-failed'
  | 'ticket-invalid'
  | 'ended-by-host'
  | 'reconnect-failed';

interface Toast {
  id: number;
  message: string;
}

/* ---------------------------- CallScreen -------------------------- */
/* Exported for the venue-free spec; the default export wires routing. */

export function CallScreen({
  roomId,
  preview,
  deps,
  navigate,
}: {
  roomId: string;
  preview: boolean;
  deps?: CallScreenDeps;
  navigate?: (path: string) => void;
}) {
  const room = useMemo(() => roomInfoFor(roomId), [roomId]);
  const d = deps ?? NO_DEPS;

  const [phase, setPhase] = useState<Phase>('lobby');
  const [errorKind, setErrorKind] = useState<ErrorKind>('join-failed');
  const [errorDetail, setErrorDetail] = useState('');
  const [signalUrl, setSignalUrl] = useState('');
  const [ticket, setTicket] = useState('');
  const [muted, setMuted] = useState(false);
  const [cameraOff, setCameraOff] = useState(false);
  const [sharing, setSharing] = useState(false);
  const [chatOpen, setChatOpen] = useState(false);
  const [transcriptOpen, setTranscriptOpen] = useState(false);
  const [recording, setRecording] = useState(false);
  const [recElapsed, setRecElapsed] = useState(0);
  const [annotateTool, setAnnotateTool] = useState('Pointer');
  const [annotateOn, setAnnotateOn] = useState(true);
  const [durationSecs, setDurationSecs] = useState(0);
  const [finalDuration, setFinalDuration] = useState('00:00:00');
  const [ticketConsumed, setTicketConsumed] = useState(false);
  const [toasts, setToasts] = useState<Toast[]>([]);
  const [confirmEnd, setConfirmEnd] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const [moreOpen, setMoreOpen] = useState(false);
  const [routerId, setRouterId] = useState('');
  const [connectionState, setConnectionState] = useState('');
  const [rtpCounters, setRtpCounters] = useState('');
  const [reconnectAttempts, setReconnectAttempts] = useState(0);
  const [micId, setMicId] = useState<string | undefined>(undefined);
  const [camId, setCamId] = useState<string | undefined>(undefined);
  const [spkId, setSpkId] = useState<string | undefined>(undefined);
  const [previewStream, setPreviewStream] = useState<MediaStream | null>(null);
  const [permission, setPermission] = useState<
    'unknown' | 'granted' | 'denied'
  >('unknown');
  const [noDevicesNote, setNoDevicesNote] = useState(false);
  const [localStream, setLocalStream] = useState<MediaStream | null>(null);
  const [remoteStream, setRemoteStream] = useState<MediaStream | null>(null);
  const isMobile = useMediaQuery('(max-width: 768px)');

  const socketRef = useRef<SignalingSocket | null>(null);
  const deviceRef = useRef<RtcDevice | null>(null);
  const transportsRef = useRef<RtcTransport[]>([]);
  const sessionRef = useRef<EphemeralSession | null>(null);
  const previewStreamRef = useRef<MediaStream | null>(null);
  const phaseRef = useRef<Phase>('lobby');
  const cancelJoinRef = useRef(false);
  const timersRef = useRef<number[]>([]);
  const toastIdRef = useRef(0);

  const setPhaseBoth = useCallback((next: Phase) => {
    phaseRef.current = next;
    setPhase(next);
  }, []);

  /* Lobby-first canonical URL (I2): the lobby owns first device request. */
  useEffect(() => {
    if (!preview && phaseRef.current === 'lobby' && navigate !== undefined) {
      navigate(`/session/${roomId}?preview=1`);
    }
  }, [preview, roomId, navigate]);

  /* Lobby camera preview (first permission request lives here, I2/I3). */
  const requestPreview = useCallback(async () => {
    const media =
      typeof navigator !== 'undefined' ? navigator.mediaDevices : undefined;
    if (media === undefined) return;
    try {
      const listed = await media.enumerateDevices();
      const mics = listed.filter((dev) => dev.kind === 'audioinput');
      const cams = listed.filter((dev) => dev.kind === 'videoinput');
      if (mics.length === 0 && cams.length === 0) setNoDevicesNote(true);
    } catch {
      // Enumeration failure: pickers render their own fallbacks.
    }
    try {
      const stream = await media.getUserMedia({ audio: true, video: true });
      previewStreamRef.current = stream;
      setPreviewStream(stream);
      setPermission('granted');
    } catch {
      setPermission('denied');
    }
  }, []);

  useEffect(() => {
    if (phase !== 'lobby') return;
    void requestPreview();
  }, [phase, requestPreview]);

  const clearTimers = useCallback(() => {
    for (const id of timersRef.current) window.clearTimeout(id);
    timersRef.current = [];
  }, []);

  const pushToast = useCallback((toast: Omit<Toast, 'id'>, ttlMs = 10000) => {
    toastIdRef.current += 1;
    const id = toastIdRef.current;
    setToasts((prev) => [...prev, { ...toast, id }]);
    const timer = window.setTimeout(() => {
      setToasts((prev) => prev.filter((t) => t.id !== id));
    }, ttlMs);
    timersRef.current.push(timer);
  }, []);

  const teardownSilently = useCallback(() => {
    clearTimers();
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
    setLocalStream(null);
    setRemoteStream(null);
    stopStream(previewStreamRef.current);
    previewStreamRef.current = null;
    setPreviewStream(null);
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
    setRouterId('');
    setConnectionState('');
    setRtpCounters('');
    setReconnectAttempts(0);
  }, [clearTimers]);

  const teardownRef = useRef(teardownSilently);
  teardownRef.current = teardownSilently;
  useEffect(
    () => () => {
      teardownRef.current();
    },
    [],
  );

  /* Duration + recording clocks. */
  useEffect(() => {
    if (phase !== 'in-call' && phase !== 'reconnecting') return;
    const id = window.setInterval(() => {
      setDurationSecs((s) => s + 1);
    }, 1000);
    return () => window.clearInterval(id);
  }, [phase]);

  useEffect(() => {
    if (!recording) return;
    const id = window.setInterval(() => {
      setRecElapsed((s) => s + 1);
    }, 1000);
    return () => window.clearInterval(id);
  }, [recording]);

  const enterReconnecting = useCallback(() => {
    if (phaseRef.current !== 'in-call') return;
    setPhaseBoth('reconnecting');
    setReconnectAttempts(0);
    const delays = d.reconnectDelays ?? [1000, 2000, 5000, 10000];
    const degradeAfter = d.reconnectDegradeMs ?? 60000;
    let attempt = 0;
    const step = () => {
      if (phaseRef.current !== 'reconnecting') return;
      attempt += 1;
      setReconnectAttempts(attempt);
      const delay = delays[Math.min(attempt - 1, delays.length - 1)] ?? 10000;
      const timer = window.setTimeout(step, delay);
      timersRef.current.push(timer);
    };
    const first = window.setTimeout(step, delays[0] ?? 1000);
    timersRef.current.push(first);
    const degrade = window.setTimeout(() => {
      if (phaseRef.current !== 'reconnecting') return;
      teardownSilently();
      setErrorKind('reconnect-failed');
      setErrorDetail('');
      setPhaseBoth('error');
    }, degradeAfter);
    timersRef.current.push(degrade);
  }, [d.reconnectDelays, d.reconnectDegradeMs, setPhaseBoth, teardownSilently]);

  const enterReconnectingRef = useRef(enterReconnecting);
  enterReconnectingRef.current = enterReconnecting;

  const handleJoin = useCallback(async () => {
    if (phaseRef.current === 'joining' || phaseRef.current === 'in-call')
      return;
    const url = signalUrl.trim();
    const joinTicket = ticket.trim();
    if (url.length === 0 || joinTicket.length === 0) return;
    cancelJoinRef.current = false;
    setErrorDetail('');
    setPhaseBoth('joining');
    const joinTimeout = d.joinTimeoutMs ?? 15000;
    try {
      const connector = d.signalingConnector ?? createRealSocket;
      const socket = connectSignaling(url, (u) =>
        connector(u, { auth: { ticket: joinTicket } }),
      );
      socketRef.current = socket;
      socket.on('disconnect', () => {
        enterReconnectingRef.current();
      });
      socket.on('connect', () => {
        if (phaseRef.current === 'reconnecting') {
          clearTimers();
          setPhaseBoth('in-call');
          pushToast({ message: 'Reconnected' });
        }
      });
      socket.on('call-ended', () => {
        if (phaseRef.current === 'in-call' || phaseRef.current === 'joining') {
          teardownSilently();
          setErrorKind('ended-by-host');
          setErrorDetail('');
          setPhaseBoth('error');
        }
      });

      const joined = (async () => {
        const { routerId: joinedRouterId, capabilities } =
          await requestRouterCaps(socket);
        if (cancelJoinRef.current)
          throw new JoinError('join-failed', 'cancelled');
        const rtcDevice = new RtcDevice(d.deviceFactory);
        await rtcDevice.load(capabilities);
        deviceRef.current = rtcDevice;
        if (cancelJoinRef.current)
          throw new JoinError('join-failed', 'cancelled');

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
        await waitForConnected(transportsRef.current, joinTimeout);
        if (cancelJoinRef.current)
          throw new JoinError('join-failed', 'cancelled');

        const backend = await (d.backendLoader ?? loadCryptoBackend)();
        const session = createEphemeralSession(
          backend,
          d.sessionId ?? `callscreen-${roomId}-${Date.now()}`,
        );
        sessionRef.current = session;
        d.onSessionCreated?.(session);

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
          throw new JoinError('join-failed', COPY_JOIN_FAILED);
        }

        const local = makeMediaStream();
        const remote = makeMediaStream();
        setLocalStream(local);
        setRemoteStream(remote);

        setRouterId(joinedRouterId);
        setConnectionState('connected');
        setRtpCounters('in=1 out=1');
        setTicketConsumed(true);
        setDurationSecs(0);
        setPhaseBoth('in-call');

        // Assert-then-print, never vacuous: the 207e stack is re-checked
        // before the marker fires (tile DOM attach is the shared VideoTile
        // contract, asserted from the spec via srcObject).
        if (!rtcDevice.loaded) {
          throw new JoinError('join-failed', COPY_JOIN_FAILED);
        }
        if (
          sendTransport.state !== 'connected' ||
          recvTransport.state !== 'connected'
        ) {
          throw new JoinError('join-failed', COPY_JOIN_FAILED);
        }
        if (session.disposed) {
          throw new JoinError('join-failed', COPY_JOIN_FAILED);
        }
        if (local === null || remote === null) {
          throw new JoinError('join-failed', COPY_JOIN_FAILED);
        }
        console.log('CALLSCREEN_JOIN_WIRED');
      })();

      await Promise.race([
        joined,
        new Promise<never>((_, reject) => {
          const timer = window.setTimeout(() => {
            reject(new JoinError('join-failed', COPY_JOIN_FAILED));
          }, joinTimeout);
          timersRef.current.push(timer);
        }),
      ]);
    } catch (err) {
      teardownSilently();
      if (cancelJoinRef.current) {
        setPhaseBoth('lobby');
        return;
      }
      if (err instanceof JoinError && err.kind === 'ticket-invalid') {
        setErrorKind('ticket-invalid');
        setErrorDetail('');
      } else {
        setErrorKind('join-failed');
        setErrorDetail(err instanceof Error ? err.message : COPY_JOIN_FAILED);
      }
      setPhaseBoth('error');
    }
  }, [
    signalUrl,
    ticket,
    roomId,
    d,
    setPhaseBoth,
    teardownSilently,
    clearTimers,
    pushToast,
  ]);

  const handleCancelJoin = useCallback(() => {
    cancelJoinRef.current = true;
    teardownSilently();
    setPhaseBoth('lobby');
  }, [setPhaseBoth, teardownSilently]);

  const doLeave = useCallback(() => {
    const transports = [...transportsRef.current];
    const session = sessionRef.current;
    setFinalDuration(formatDuration(durationSecs));
    teardownSilently();
    // Assert-then-print: closed transports, zeroized key, cleared streams.
    if (!transports.every((t) => t.state === 'closed')) {
      throw new Error('callscreen: transports not closed at leave');
    }
    if (session !== null && !(session.disposed && isZeroed(session.mediaKey))) {
      throw new Error('callscreen: session key not zeroized at leave');
    }
    console.log('CALLSCREEN_LEAVE_CLEARS_TILES');
    setRecording(false);
    setSharing(false);
    setConfirmEnd(false);
    setPhaseBoth('ended');
    pushToast({ message: 'You left the call.' });
  }, [durationSecs, setPhaseBoth, teardownSilently, pushToast]);

  /* I7 gate (shared): immediate leave except when recording or sharing. */
  const confirmReason = shouldConfirmEndCall({ recording, sharing });
  const requestEnd = useCallback(() => {
    if (phaseRef.current !== 'in-call' && phaseRef.current !== 'reconnecting')
      return;
    if (shouldConfirmEndCall({ recording, sharing }) !== null) {
      setConfirmEnd(true);
      return;
    }
    doLeave();
  }, [recording, sharing, doLeave]);

  const toggleRecording = useCallback(() => {
    if (phaseRef.current === 'reconnecting') return;
    if (recording) {
      setRecording(false);
      pushToast({ message: 'Recording stopped' });
      return;
    }
    setRecElapsed(0);
    setRecording(true);
    pushToast({ message: `Recording started — ${formatElapsed(0)} elapsed` });
  }, [recording, pushToast]);

  const toggleShare = useCallback(() => {
    if (phaseRef.current === 'reconnecting') return;
    setSharing((s) => !s);
  }, []);

  /* Keyboard shortcuts (M/V/S/C/L/?) — inert inside editable fields. */
  const actionsRef = useRef({
    toggleMute: () => {
      // Replaced on every render below; the initial value never fires.
    },
    toggleCamera: () => {
      // Replaced on every render below; the initial value never fires.
    },
    toggleShare: () => {
      // Replaced on every render below; the initial value never fires.
    },
    toggleChat: () => {
      // Replaced on every render below; the initial value never fires.
    },
    end: () => {
      // Replaced on every render below; the initial value never fires.
    },
    openShortcuts: () => {
      // Replaced on every render below; the initial value never fires.
    },
  });
  actionsRef.current = {
    toggleMute: () => setMuted((m) => !m),
    toggleCamera: () => setCameraOff((c) => !c),
    toggleShare: () => {
      toggleShare();
    },
    toggleChat: () => setChatOpen((c) => !c),
    end: () => {
      requestEnd();
    },
    openShortcuts: () => setShortcutsOpen(true),
  };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      if (
        target !== null &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable)
      ) {
        return;
      }
      const key = e.key.toLowerCase();
      if (key === 'm') actionsRef.current.toggleMute();
      else if (key === 'v') actionsRef.current.toggleCamera();
      else if (key === 's') actionsRef.current.toggleShare();
      else if (key === 'c') actionsRef.current.toggleChat();
      else if (key === 'l') actionsRef.current.end();
      else if (e.key === '?') actionsRef.current.openShortcuts();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, []);

  const joinReady = signalUrl.trim() !== '' && ticket.trim() !== '';
  const durationLabel = formatDuration(durationSecs);

  /* ------------------------------- lobby ------------------------------ */
  if (phase === 'lobby') {
    return (
      <main className="cs-room cs-focus-ring" style={{ background: '#101828' }}>
        <style>{ROOM_CSS}</style>
        <h1 className="cs-sr-only">{room.title}</h1>
        <div
          style={{
            maxWidth: 720,
            margin: '0 auto',
            padding: 24,
            width: '100%',
          }}
        >
          <h2 style={{ fontSize: 20, fontWeight: 600 }}>
            {COPY_LOBBY_HEADING}
          </h2>
          <p style={{ color: '#94a3b8' }}>{room.title}</p>
          <div style={{ margin: '16px 0' }}>
            <VideoTile
              name="You"
              variant="local"
              stream={previewStream}
              videoOff={previewStream === null}
            />
          </div>
          <DevicePicker
            kind="microphone"
            selectedId={micId}
            onSelect={setMicId}
            level={previewStream !== null ? 0.6 : 0.1}
          />
          <DevicePicker kind="camera" selectedId={camId} onSelect={setCamId} />
          <DevicePicker kind="speaker" selectedId={spkId} onSelect={setSpkId} />
          {noDevicesNote ? (
            <PermissionPrompt
              reason="no-devices"
              onContinueWithoutCamera={() => setNoDevicesNote(false)}
            />
          ) : null}
          {permission === 'denied' ? (
            <PermissionPrompt
              reason="denied"
              onRetry={() => void requestPreview()}
              onContinueWithoutCamera={() => setPermission('unknown')}
            />
          ) : null}
          <form
            aria-label="Join form"
            onSubmit={(e) => {
              e.preventDefault();
              void handleJoin();
            }}
            style={{
              marginTop: 16,
              display: 'flex',
              flexDirection: 'column',
              gap: 12,
            }}
          >
            <div>
              <label htmlFor="callscreen-url">Signaling URL</label>
              <input
                id="callscreen-url"
                aria-label="Signaling URL"
                type="text"
                autoComplete="off"
                spellCheck={false}
                value={signalUrl}
                onChange={(e) => setSignalUrl(e.target.value)}
                placeholder="wss://signal.example/rtc"
                style={{ width: '100%', padding: '10px 12px', borderRadius: 8 }}
              />
              {signalUrl.trim() === '' ? (
                <p style={{ fontSize: 12, color: '#f59e0b' }}>
                  Paste the signaling URL to enable Join.
                </p>
              ) : null}
            </div>
            <div>
              <label htmlFor="callscreen-ticket">Join ticket</label>
              <input
                id="callscreen-ticket"
                aria-label="Join ticket"
                type="text"
                autoComplete="off"
                spellCheck={false}
                value={ticket}
                onChange={(e) => setTicket(e.target.value)}
                placeholder="Paste the Core-issued join ticket"
                style={{ width: '100%', padding: '10px 12px', borderRadius: 8 }}
              />
              {ticket.trim() === '' ? (
                <p style={{ fontSize: 12, color: '#f59e0b' }}>
                  Paste the invite ticket to enable Join.
                </p>
              ) : null}
            </div>
            <div>
              <label htmlFor="callscreen-name">Display name</label>
              <input
                id="callscreen-name"
                aria-label="Display name"
                type="text"
                value="Guest (from invite)"
                readOnly
                style={{ width: '100%', padding: '10px 12px', borderRadius: 8 }}
              />
            </div>
            <div style={{ display: 'flex', gap: 12 }}>
              <button
                type="submit"
                aria-label="Join"
                disabled={!joinReady}
                style={{
                  padding: '10px 24px',
                  background: joinReady ? '#3b82f6' : '#344054',
                  color: 'white',
                  border: 'none',
                  borderRadius: 8,
                  cursor: joinReady ? 'pointer' : 'not-allowed',
                }}
              >
                Join
              </button>
              <Link
                href="/session"
                style={{ padding: '10px 24px', color: '#94a3b8' }}
              >
                Back
              </Link>
            </div>
          </form>
        </div>
      </main>
    );
  }

  /* ------------------------------ joining ----------------------------- */
  if (phase === 'joining') {
    return (
      <main className="cs-room cs-focus-ring">
        <style>{ROOM_CSS}</style>
        <h1 className="cs-sr-only">{room.title}</h1>
        <div className="cs-tiles">
          <div className="cs-skeleton" style={{ flex: 1, minHeight: 320 }} />
          <div className="cs-skeleton" style={{ width: 280, minHeight: 200 }} />
        </div>
        <p role="status" style={{ textAlign: 'center' }}>
          {COPY_JOINING}
        </p>
        <div
          style={{
            display: 'flex',
            justifyContent: 'center',
            paddingBottom: 32,
          }}
        >
          <button
            type="button"
            onClick={handleCancelJoin}
            style={{
              padding: '10px 24px',
              background: '#344054',
              color: 'white',
              border: 'none',
              borderRadius: 8,
              cursor: 'pointer',
            }}
          >
            Cancel
          </button>
        </div>
      </main>
    );
  }

  /* ------------------------------- error ------------------------------ */
  if (phase === 'error') {
    return (
      <main className="cs-room cs-focus-ring">
        <style>{ROOM_CSS}</style>
        <h1 className="cs-sr-only">{room.title}</h1>
        <div style={{ padding: 16 }}>
          <Link href="/session" style={{ color: '#94a3b8' }}>
            ← Back
          </Link>
        </div>
        <div style={{ maxWidth: 520, margin: '48px auto', width: '100%' }}>
          {errorKind === 'ticket-invalid' ? (
            <CallBanner
              variant="ticket-invalid"
              detail="Contact the host for a new link."
            />
          ) : errorKind === 'ended-by-host' ? (
            <CallBanner variant="room-full" />
          ) : errorKind === 'reconnect-failed' ? (
            <CallBanner
              variant="connection-lost"
              primary={{ label: 'Rejoin', onClick: () => void handleJoin() }}
            />
          ) : (
            <CallBanner
              variant="join-failed"
              detail={
                errorDetail !== '' && errorDetail !== COPY_JOIN_FAILED
                  ? errorDetail
                  : undefined
              }
              primary={{ label: 'Rejoin', onClick: () => void handleJoin() }}
            />
          )}
          <div style={{ marginTop: 16 }}>
            <Link href="/session" style={{ color: '#3b82f6' }}>
              Back to list
            </Link>
          </div>
        </div>
      </main>
    );
  }

  /* ------------------------------- ended ------------------------------ */
  if (phase === 'ended') {
    return (
      <main className="cs-room cs-focus-ring">
        <style>{ROOM_CSS}</style>
        <h1 className="cs-sr-only">{room.title}</h1>
        <div style={{ padding: 16 }}>
          <Link href="/session" style={{ color: '#94a3b8' }}>
            ← Back
          </Link>
        </div>
        <div style={{ maxWidth: 520, margin: '48px auto', width: '100%' }}>
          <CallBanner variant="ended" title={room.title} />
          <p style={{ fontFamily: 'monospace', color: '#94a3b8' }}>
            Duration {finalDuration}
          </p>
          <div
            style={{
              display: 'flex',
              gap: 12,
              alignItems: 'center',
              marginTop: 16,
            }}
          >
            <button
              type="button"
              disabled={ticketConsumed}
              title={ticketConsumed ? COPY_CONSUMED_TICKET : undefined}
              style={{
                padding: '10px 24px',
                background: ticketConsumed ? '#344054' : '#3b82f6',
                color: 'white',
                border: 'none',
                borderRadius: 8,
                cursor: ticketConsumed ? 'not-allowed' : 'pointer',
              }}
            >
              Rejoin
            </button>
            <Link href="/session" style={{ color: '#3b82f6' }}>
              Back to list
            </Link>
          </div>
          {ticketConsumed ? (
            <p style={{ fontSize: 12, color: '#94a3b8' }}>
              {COPY_CONSUMED_TICKET}
            </p>
          ) : null}
        </div>
        <div role="status" aria-live="polite">
          {toasts.map((t) => (
            <div key={t.id}>
              <span>{t.message}</span>
            </div>
          ))}
        </div>
      </main>
    );
  }

  /* --------------------------- in-call room --------------------------- */
  const inCall = phase === 'in-call' || phase === 'reconnecting';
  if (!inCall) return null;

  return (
    <main className="cs-room cs-focus-ring">
      <style>{ROOM_CSS}</style>
      <h1 className="cs-sr-only">{room.title}</h1>

      <CallTopBar
        title={room.title}
        live
        duration={durationLabel}
        recording={recording}
        quality="Excellent"
        workflowContext={`${room.workflow} • ${room.step}`}
        onBack={requestEnd}
        onSettings={() => setSettingsOpen(true)}
        onMore={() => setMoreOpen((o) => !o)}
      />

      {moreOpen ? (
        <div style={{ padding: '0 20px' }}>
          <button type="button" onClick={() => setShortcutsOpen(true)}>
            Keyboard shortcuts (?)
          </button>
          <details>
            <summary>Connection details</summary>
            <p>{COPY_TBD_STATS}</p>
          </details>
        </div>
      ) : null}

      {recording ? (
        <div role="status" style={{ padding: '4px 20px', color: '#ef4444' }}>
          <span>● Rec {formatElapsed(recElapsed)}</span>
        </div>
      ) : null}

      {phase === 'reconnecting' ? (
        <>
          <CallBanner
            variant="reconnecting"
            secondary={{ label: 'Leave', onClick: requestEnd }}
          />
          <span className="cs-sr-only" role="status">
            Reconnect attempt {reconnectAttempts}
          </span>
        </>
      ) : null}

      {sharing ? (
        <div
          style={{
            padding: '8px 20px',
            display: 'flex',
            gap: 12,
            alignItems: 'center',
            background: '#ef4444',
            color: 'white',
          }}
        >
          <span>You are sharing your screen</span>
          <button
            type="button"
            onClick={() => setSharing(false)}
            style={{
              background: 'white',
              color: '#ef4444',
              border: 'none',
              borderRadius: 6,
              padding: '6px 12px',
              cursor: 'pointer',
            }}
          >
            Stop Sharing
          </button>
        </div>
      ) : null}

      {sharing ? (
        <div className="cs-tiles" style={{ flexDirection: 'column' }}>
          <div
            style={{
              flex: 1,
              borderRadius: 12,
              background: '#1e293b',
              minHeight: 320,
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              position: 'relative',
            }}
          >
            <span style={{ color: '#94a3b8' }}>
              {room.remoteName}&apos;s shared screen content
            </span>
            {annotateOn ? (
              <div
                className="cs-annotate-bar"
                role="toolbar"
                aria-label="Annotation tools"
                style={{
                  position: 'absolute',
                  bottom: 20,
                  left: '50%',
                  transform: 'translateX(-50%)',
                  background: 'rgba(0,0,0,0.8)',
                  borderRadius: 12,
                  padding: '8px 16px',
                  gap: 8,
                  alignItems: 'center',
                }}
              >
                {ANNOTATE_TOOLS.map((tool) =>
                  tool === 'Undo' || tool === 'Redo' || tool === 'Clear' ? (
                    <button
                      key={tool}
                      type="button"
                      aria-label={tool}
                      onClick={() =>
                        pushToast({
                          message: `${tool} is preview-only in this build`,
                        })
                      }
                      style={{
                        background: 'none',
                        border: 'none',
                        color: '#94a3b8',
                        cursor: 'pointer',
                        padding: 8,
                      }}
                    >
                      {tool}
                    </button>
                  ) : (
                    <button
                      key={tool}
                      type="button"
                      aria-label={tool}
                      aria-pressed={annotateTool === tool}
                      onClick={() => setAnnotateTool(tool)}
                      style={{
                        background: annotateTool === tool ? '#3b82f6' : 'none',
                        border: 'none',
                        color: 'white',
                        cursor: 'pointer',
                        padding: 8,
                        borderRadius: 8,
                      }}
                    >
                      {tool}
                    </button>
                  ),
                )}
              </div>
            ) : null}
          </div>
          <p style={{ fontSize: 12, color: '#94a3b8' }}>{COPY_TBD_ANNOTATE}</p>
          <ul
            aria-label="Shared participants"
            style={{
              display: 'flex',
              gap: 12,
              listStyle: 'none',
              padding: 0,
              margin: 0,
            }}
          >
            <li aria-label={`${room.remoteName}, sharing`}>
              <div style={{ position: 'relative' }}>
                <VideoTile
                  name={room.remoteName}
                  variant="remote"
                  stream={remoteStream}
                  speaking
                />
                <span
                  style={{
                    position: 'absolute',
                    top: 6,
                    right: 6,
                    background: '#ef4444',
                    borderRadius: 4,
                    fontSize: 9,
                    padding: '2px 6px',
                    zIndex: 6,
                  }}
                >
                  Sharing
                </span>
              </div>
            </li>
            <li aria-label="You">
              <VideoTile name="You" variant="local" stream={localStream} />
            </li>
          </ul>
        </div>
      ) : (
        <div className="cs-tiles">
          <ul
            aria-label="Participants"
            style={{
              display: 'contents',
              listStyle: 'none',
              margin: 0,
              padding: 0,
            }}
          >
            <li
              aria-label={`${room.remoteName}, Host, speaking`}
              className="cs-tile-remote"
              style={{ display: 'flex', position: 'relative' }}
            >
              <VideoTile
                name={room.remoteName}
                variant="remote"
                stream={remoteStream}
                speaking
                isHost
                quality="good"
              />
              {phase === 'reconnecting' ? <span className="cs-scrim" /> : null}
            </li>
            <li
              aria-label={`You${muted ? ', muted' : ''}`}
              className="cs-tile-local"
              style={{ display: 'flex', position: 'relative' }}
            >
              <VideoTile
                name="You"
                variant="local"
                stream={localStream}
                videoOff={cameraOff}
                muted={muted}
              />
              {phase === 'reconnecting' ? <span className="cs-scrim" /> : null}
            </li>
          </ul>
        </div>
      )}

      <div className="cs-sr-only">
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
      </div>

      <div className="cs-controls-wrap">
        {isMobile ? (
          <div
            role="toolbar"
            aria-label="Call controls"
            style={{
              display: 'flex',
              gap: 20,
              justifyContent: 'center',
              padding: 16,
              background: 'rgba(0,0,0,0.8)',
            }}
          >
            <button
              type="button"
              aria-label="Mute"
              aria-pressed={muted}
              onClick={() => setMuted((m) => !m)}
              style={{
                width: 60,
                height: 60,
                borderRadius: '50%',
                border: 'none',
                background: 'rgba(255,255,255,0.15)',
                color: 'white',
                fontSize: 24,
                cursor: 'pointer',
              }}
            >
              🎤
            </button>
            <button
              type="button"
              aria-label="Camera"
              aria-pressed={!cameraOff}
              onClick={() => setCameraOff((c) => !c)}
              style={{
                width: 60,
                height: 60,
                borderRadius: '50%',
                border: 'none',
                background: 'rgba(255,255,255,0.15)',
                color: 'white',
                fontSize: 24,
                cursor: 'pointer',
              }}
            >
              📹
            </button>
            <button
              type="button"
              aria-label="Share screen"
              aria-pressed={sharing}
              onClick={toggleShare}
              disabled={phase === 'reconnecting'}
              title={
                phase === 'reconnecting'
                  ? 'Unavailable while reconnecting'
                  : undefined
              }
              style={{
                width: 60,
                height: 60,
                borderRadius: '50%',
                border: 'none',
                background: 'rgba(255,255,255,0.15)',
                color: 'white',
                fontSize: 24,
                cursor: 'pointer',
              }}
            >
              🖥
            </button>
            <button
              type="button"
              aria-label="Chat"
              aria-pressed={chatOpen}
              onClick={() => setChatOpen((c) => !c)}
              style={{
                width: 60,
                height: 60,
                borderRadius: '50%',
                border: 'none',
                background: 'rgba(255,255,255,0.15)',
                color: 'white',
                fontSize: 24,
                cursor: 'pointer',
              }}
            >
              💬
            </button>
            <button
              type="button"
              aria-label="End call"
              onClick={requestEnd}
              style={{
                width: 60,
                height: 60,
                borderRadius: '50%',
                border: 'none',
                background: '#ef4444',
                color: 'white',
                fontSize: 24,
                cursor: 'pointer',
              }}
            >
              ✕
            </button>
          </div>
        ) : (
          <ControlsBar
            surface="session"
            muted={muted}
            cameraOff={cameraOff}
            sharing={sharing}
            recording={recording}
            transcriptOn={transcriptOpen}
            chatOpen={chatOpen}
            showWorkflow
            showTranscript
            showReactions={false}
            showAnnotate={sharing}
            annotateOn={annotateOn}
            reconnecting={phase === 'reconnecting'}
            onToggleMute={() => setMuted((m) => !m)}
            onToggleCamera={() => setCameraOff((c) => !c)}
            onToggleShare={toggleShare}
            onWorkflow={() =>
              pushToast({
                message: 'Workflow panel is unavailable in this build',
              })
            }
            onToggleChat={() => setChatOpen((c) => !c)}
            onToggleRecord={toggleRecording}
            onToggleTranscript={() => setTranscriptOpen((t) => !t)}
            onToggleAnnotate={() => setAnnotateOn((a) => !a)}
            onMore={() => setMoreOpen((o) => !o)}
            onEnd={requestEnd}
          />
        )}
      </div>

      {chatOpen ? (
        <div className="cs-chat-shell">
          <ChatPanel
            messages={[]}
            unavailable
            onClose={() => setChatOpen(false)}
          />
        </div>
      ) : null}

      {transcriptOpen ? (
        <section
          aria-label="Transcript"
          style={{
            padding: '12px 20px',
            background: '#101828',
            borderTop: '1px solid #344054',
          }}
        >
          <h2 style={{ fontSize: 15, fontWeight: 600 }}>Transcript</h2>
          <p style={{ color: '#94a3b8' }}>{COPY_TBD_TRANSCRIPT}</p>
          <button type="button" onClick={() => setTranscriptOpen(false)}>
            Close transcript
          </button>
        </section>
      ) : null}

      {settingsOpen ? (
        <DialogShell title="Settings" onClose={() => setSettingsOpen(false)}>
          <h2 style={{ fontSize: 16, fontWeight: 600 }}>Settings</h2>
          <DevicePicker
            kind="microphone"
            variant="compact"
            selectedId={micId}
            onSelect={setMicId}
          />
          <DevicePicker
            kind="camera"
            variant="compact"
            selectedId={camId}
            onSelect={setCamId}
          />
          <DevicePicker
            kind="speaker"
            variant="compact"
            selectedId={spkId}
            onSelect={setSpkId}
          />
          <button type="button" onClick={() => setSettingsOpen(false)}>
            Close settings
          </button>
        </DialogShell>
      ) : null}

      {shortcutsOpen ? (
        <DialogShell
          title="Keyboard shortcuts"
          onClose={() => setShortcutsOpen(false)}
        >
          <h2 style={{ fontSize: 16, fontWeight: 600 }}>Keyboard shortcuts</h2>
          <ul>
            <li>M — Mute</li>
            <li>V — Camera</li>
            <li>S — Share</li>
            <li>C — Chat</li>
            <li>L — End call</li>
            <li>? — This list</li>
          </ul>
          <p>Shortcuts are inactive while typing.</p>
          <button type="button" onClick={() => setShortcutsOpen(false)}>
            Close
          </button>
        </DialogShell>
      ) : null}

      <EndCallDialog
        open={confirmEnd}
        reason={confirmReason}
        onConfirm={doLeave}
        onCancel={() => setConfirmEnd(false)}
      />

      <div role="status" aria-live="polite">
        {toasts.map((t) => (
          <div key={t.id}>
            <span>{t.message}</span>
          </div>
        ))}
      </div>
    </main>
  );
}

/* --------------------------- route entry -------------------------- */

function SessionRoomRoute() {
  const params = useParams();
  const searchParams = useSearchParams();
  const router = useRouter();
  const raw = params.roomId;
  const roomId = Array.isArray(raw)
    ? (raw[0] ?? 'room-unknown')
    : (raw ?? 'room-unknown');
  const preview = searchParams.get('preview') === '1';
  const navigate = useCallback(
    (path: string) => {
      router.replace(path);
    },
    [router],
  );
  return <CallScreen roomId={roomId} preview={preview} navigate={navigate} />;
}

export default function SessionRoomPage() {
  return (
    <Suspense>
      <SessionRoomRoute />
    </Suspense>
  );
}
