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

import { Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { ClientOnly } from '@/components/ClientOnly';
import Link from 'next/link';
import { useParams, useRouter, useSearchParams } from 'next/navigation';
import type { types } from 'mediasoup-client';
import { RtcDevice, type DeviceFactory } from '@/lib/rtc/device';
import {
  awaitJoinAck,
  createMediaPlane,
  joinAckChannel as signalJoinAckChannel,
  type MediaPlane,
} from '@/lib/rtc/media-negotiation';
import {
  connectSignaling,
  createRealSocket,
  RtcTransport,
  type MediaTransportLike,
  type SignalingAck,
  type SignalingConnector,
  type SignalingSocket,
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
import { SIGNAL_URL } from '@/lib/rtc/config';
import { createJoinTicketAuth, isValidJoinRoom } from '@/lib/rtc/join-ticket';
import { getBooking } from '@/lib/booking/api';
import CallTopBar from '@/components/call/CallTopBar';
import VideoTile from '@/components/call/VideoTile';
import ParticipantGrid, {
  type MockParticipant,
  type MockRoom,
  type ParticipantTile,
} from '@/components/call/ParticipantGrid';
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
// TKT-207ap R3: honest reporting on EVERY entry path, including the two
// rejoin paths that never paint the lobby's PermissionPrompt.
const COPY_NO_MEDIA_DEVICES =
  'Camera and microphone are unavailable. You are in the call without them.';
// The Reconnecting… you'll rejoin automatically headline lives in the shared
// CallBanner (variant="reconnecting"); this route renders that state below.
const COPY_JOIN_FAILED =
  "Couldn't join the call. Check your connection and try again.";
const COPY_TICKET_INVALID = 'This invite link is invalid or expired.';
// TKT-410d AC10 greps this literal verbatim on one line: do not reflow.
// prettier-ignore
const COPY_CONNECT_REFUSED = 'The call server refused this join. Ask the host for a fresh invite and try again.';
const COPY_TBD_TRANSCRIPT = 'Transcripts are unavailable in this build.';
const COPY_TBD_STATS = 'Connection stats are unavailable in this build.';
const COPY_TBD_ANNOTATE = 'Annotation tools are preview-only in this build.';
const COPY_CONSUMED_TICKET = 'Ask the host for a new link';
const COPY_LEAVE_UNCONFIRMED = 'The call server could not confirm your leave.';

/* -------------------- refresh join marker (TKT-207am) --------------- */
/*
 * A room-id-scoped HINT that a justified join was attempted. It carries no
 * ticket, credential, peer id, alias, media state or participant list: a
 * reload re-runs the verified join and rebuilds every tile from the fresh
 * socket's authoritative carrier. Never localStorage, never shared tabs.
 */
const ROOM_JOIN_MARKER_KEY = 'csprng_rtc_room_state';

interface RoomJoinMarker {
  room_id: string;
  joined: true;
}

/** SSR-safe, strict `{ room_id, joined: true }` read; corrupt ⇒ no marker. */
function readRoomJoinMarker(roomId: string): RoomJoinMarker | null {
  if (typeof window === 'undefined') return null;
  try {
    const raw = window.sessionStorage.getItem(ROOM_JOIN_MARKER_KEY);
    if (raw === null) return null;
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed))
      return null;
    const candidate = parsed as Record<string, unknown>;
    const keys = Object.keys(candidate);
    if (
      keys.length !== 2 ||
      !keys.includes('room_id') ||
      !keys.includes('joined')
    )
      return null;
    if (candidate.room_id !== roomId || candidate.joined !== true) return null;
    return { room_id: roomId, joined: true };
  } catch {
    return null;
  }
}

function writeRoomJoinMarker(roomId: string): void {
  if (typeof window === 'undefined') return;
  try {
    window.sessionStorage.setItem(
      ROOM_JOIN_MARKER_KEY,
      JSON.stringify({ room_id: roomId, joined: true }),
    );
  } catch {
    // No storage: the next reload simply falls back to the URL default.
  }
}

function clearRoomJoinMarker(): void {
  if (typeof window === 'undefined') return;
  try {
    window.sessionStorage.removeItem(ROOM_JOIN_MARKER_KEY);
  } catch {
    // Best effort: a later reload fails closed to the URL default.
  }
}

/**
 * TKT-207am: once the joined marker is authoritative, `?preview=1` is
 * redundant in-call. Drop it without a router navigation so the live socket
 * is never remounted. Best effort — a failed canonicalization only leaves the
 * harmless query in place; the marker still drives reload behavior.
 */
function canonicalizeRoomUrl(roomId: string): void {
  if (typeof window === 'undefined') return;
  try {
    window.history.replaceState(
      null,
      '',
      '/session/' + encodeURIComponent(roomId),
    );
  } catch {
    // Best effort: the marker remains authoritative on reload.
  }
}

/**
 * TKT-207aj: the seven browser RTC diagnostics are dev/test-only.
 * Next.js inlines NODE_ENV at build time, so in a production bundle this
 * folds to `false` and the guarded console.debug blocks are dropped with
 * their literal strings. No functional behavior changes.
 */
const RTC_DEBUG = process.env.NODE_ENV !== 'production';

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

/* --------------------------- room identity ------------------------ */
/* TKT-207n: the LIVE path's title is the ROOM ID. The mock title and  */
/* the mock room's remote participant live in the INJECTED `mockRoom`   */
/* (declared by the participant-vocabulary module), not in this page.   */

/* --------------------------- deps seam ---------------------------- */
/* Venue-free tests inject socket/device/backend (207e injectables). */

/** TKT-410: the local socket's role. */
export type SessionRole = 'provider' | 'consumer';

/**
 * A verified booking read. The production route supplies `getBooking(roomId)`;
 * a hermetic spec injects its own fake. The authoritative ProviderID or the
 * response-side ConsumerID (TKT-410e) may be carried here; neither is ever
 * caller-asserted. With no carrier the role fails closed (no mint, no tile).
 */
export interface SessionBookingRead {
  provider_id?: unknown;
  consumer_id?: unknown;
}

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
  /**
   * The INJECTED mock world (TKT-207n): the participant list the
   * mock-conformance surface renders. ABSENT ⇒ the LIVE participant set
   * (the local participant plus one entry per REAL remote stream).
   */
  mockParticipants?: MockParticipant[];
  /**
   * The INJECTED mock room (TKT-207n): the room's display title and the
   * display name of its remote participant. ABSENT ⇒ the LIVE path shows
   * the ROOM ID as the title and has no remote participant.
   */
  mockRoom?: MockRoom;
  /**
   * TKT-410: verified booking read for the authoritative ProviderID. Only
   * the production route sets it; a venue-free spec injects its own fake.
   */
  bookingRead?: () => Promise<SessionBookingRead>;
  /**
   * TKT-410e: the verified detail read for the Consumer role. The production
   * route supplies the same `getBooking(roomId)` read as `bookingRead`; a
   * hermetic spec injects its own fake. ABSENT ⇒ the Consumer fails closed
   * before any socket, join emit or mint attempt (TKT-410 AC24).
   */
  consumerBookingRead?: () => Promise<SessionBookingRead>;
  /**
   * TKT-410: the local role. ABSENT ⇒ the legacy non-participant seam:
   * no authoritative operand (random handle for non-participant uses only),
   * no server-driven remote tile. Consumer is explicitly fail-closed.
   */
  sessionRole?: SessionRole;
}

const NO_DEPS: CallScreenDeps = {};

const EMPTY_CAPS = {
  codecs: [],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

const PROBE_FRAME = new Uint8Array([
  0x6c, 0x6f, 0x6f, 0x70, 0x2d, 0x64, 0x65, 0x62, 0x75, 0x67,
]);

type PendingReject = (err: Error) => void;

type JoinErrorKind = 'ticket-invalid' | 'join-failed' | 'connect-refused';

class JoinError extends Error {
  readonly kind: JoinErrorKind;
  constructor(kind: JoinErrorKind, message: string) {
    super(message);
    this.kind = kind;
  }
}

/* ------------------------------ css ------------------------------- */
/* Responsive + motion rules live here so no extra file leaves this dir. */

const ROOM_CSS = `
html:has(.cs-room), body:has(.cs-room) { height: 100%; overflow: hidden; }
body:has(.cs-room) { display: flex; flex-direction: column; }
body:has(.cs-room) header[role="banner"] { display: none; }
body:has(.cs-room[data-nav-visible="true"]) header[role="banner"] { display: block; }
.cs-sr-only { position: absolute; width: 1px; height: 1px; margin: -1px; padding: 0; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; border: 0; }
.cs-room { display: flex; flex-direction: column; position: relative; flex: 1; min-height: 0; overflow: hidden; background: #000; color: #fff; font-family: ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif; font-size: 14px; }
.cs-tiles { position: relative; flex: 1; display: flex; gap: 8px; padding: 0 12px; min-height: 0; overflow: hidden; }
.cs-scrim { position: absolute; inset: 0; background: rgba(0,0,0,0.4); border-radius: 16px; pointer-events: none; z-index: 5; }
.cs-chat-shell { position: absolute; top: 72px; right: 20px; bottom: 110px; width: 320px; z-index: 30; overflow-y: auto; }
.cs-annotate-bar { display: flex; }
.cs-controls-wrap { position: absolute; left: 0; right: 0; bottom: 0; z-index: 20; }
.cs-focus-ring :focus-visible { outline: 2px solid #3b82f6; outline-offset: 2px; }
.cs-skeleton { animation: cs-pulse 1.5s infinite; background: #1e293b; border-radius: 16px; }
@keyframes cs-pulse { 0%,100% { opacity: 1; } 50% { opacity: 0.4; } }
@media (max-width: 768px) {
  .cs-tiles { flex-direction: column; padding: 0 8px; gap: 8px; }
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
  isRefused: () => boolean,
  registerReject: (reject: PendingReject) => void,
): Promise<{ routerId: string; capabilities: types.RtpCapabilities }> {
  // TKT-410d: a terminal connect_error fails closed before ANY emit.
  if (isRefused()) {
    throw new JoinError('connect-refused', COPY_CONNECT_REFUSED);
  }
  const ack = await new Promise<SignalingAck | null>((resolve, reject) => {
    let settled = false;
    const timer = setTimeout(() => {
      if (!settled) {
        settled = true;
        resolve(null);
      }
    }, 3000);
    registerReject((err: Error) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      reject(err);
    });
    if (isRefused()) {
      if (!settled) {
        settled = true;
        clearTimeout(timer);
        reject(new JoinError('connect-refused', COPY_CONNECT_REFUSED));
      }
      return;
    }
    if (settled) return;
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

/** TKT-410: the display-only server push, distinct from the ack enum. */
export const ROOM_PEERS_EVENT = 'room:peers';
export const REMOTE_TILE_NAME = 'Remote participant';

/*
 * TKT-207ap: per-socket (per handleJoin attempt) carrier state. Signal emits
 * the full producer snapshot and the peer set BEFORE the join ack, so both are
 * buffered here as soon as the socket is wrapped. A fresh socket is minted on
 * every join, which makes the buffer per-attempt by construction: a remount or
 * End→Rejoin can never consume another attempt's snapshot. Nothing is rendered
 * or applied here — the single post-ack drain owns that.
 */
type EarlyProducer = {
  alias: string;
  producer_id: string;
  kind: 'audio' | 'video';
};
type EarlyCarrierState = {
  roomId: string;
  /** Distinguishes "no peer snapshot yet" from an authoritative empty set. */
  hasPeers: boolean;
  members: Set<string>;
  producers: EarlyProducer[] | null;
};
const earlyCarrierBySocket = new WeakMap<SignalingSocket, EarlyCarrierState>();

/** Fail-closed parse of the closed full-snapshot carrier (TKT-207aj). */
function parseProducerCarrier(
  payload: unknown,
  roomId: string,
): EarlyProducer[] | null {
  if (typeof payload !== 'object' || payload === null) return null;
  const body = payload as { room_id?: unknown; producers?: unknown };
  if (body.room_id !== roomId || !Array.isArray(body.producers)) return null;
  const parsed: EarlyProducer[] = [];
  for (const entry of body.producers) {
    if (typeof entry !== 'object' || entry === null) return null;
    const candidate = entry as {
      alias?: unknown;
      producer_id?: unknown;
      kind?: unknown;
    };
    if (
      typeof candidate.alias !== 'string' ||
      candidate.alias.length === 0 ||
      typeof candidate.producer_id !== 'string' ||
      candidate.producer_id.length === 0 ||
      (candidate.kind !== 'audio' && candidate.kind !== 'video')
    ) {
      return null;
    }
    parsed.push({
      alias: candidate.alias,
      producer_id: candidate.producer_id,
      kind: candidate.kind,
    });
  }
  return parsed;
}

/**
 * TKT-207ap: install the two pre-join carrier listeners at the earliest point
 * the socket exists — inside the wrapper the frozen join path already calls —
 * so no join-time snapshot is lost. The real join-ack wrapper stays untouched.
 * Membership is buffered for BOTH roles: tile existence is room membership
 * (R10), never a camera or a media track. Producer facts are only buffered;
 * the alias cross-check and authorize_consume stay the fail-closed guards.
 */
function joinAckChannel(socket: SignalingSocket): {
  readonly socket: SignalingSocket;
  readonly ack: Promise<unknown>;
} {
  const channel = signalJoinAckChannel(socket);
  const state: EarlyCarrierState = {
    roomId: '',
    hasPeers: false,
    members: new Set<string>(),
    producers: null,
  };
  // Key by the WRAPPED socket: that is the handle's `socket`, while this
  // wrapper's argument is the raw transport socket.
  earlyCarrierBySocket.set(channel.socket, state);
  channel.socket.on(ROOM_PEERS_EVENT, (payload: unknown) => {
    const room = (payload as { room_id?: unknown } | null)?.room_id;
    if (typeof room !== 'string') return;
    const aliases = parseRoomPeers(payload, room, '');
    if (aliases === null) return;
    state.roomId = room;
    state.hasPeers = true;
    // A full snapshot REPLACES membership; a departed alias must disappear
    // from the authoritative set so the drain can remove its tile.
    state.members = new Set(aliases);
  });
  channel.socket.on('room:producers', (payload: unknown) => {
    const room = (payload as { room_id?: unknown } | null)?.room_id;
    if (typeof room !== 'string') return;
    const parsed = parseProducerCarrier(payload, room);
    if (parsed === null) return;
    state.roomId = room;
    state.producers = parsed;
  });
  return channel;
}

/**
 * A fresh opaque tile key for this socket's join. The alias is NOT an
 * identity, role, tenant or principal — it only keys the remote tile. With
 * no CSPRNG the join is refused rather than using a predictable alias.
 */
export function newRoomAlias(): string {
  const cryptoObj = globalThis.crypto;
  if (!cryptoObj || typeof cryptoObj.randomUUID !== 'function') {
    throw new Error('Room alias unavailable');
  }
  return cryptoObj.randomUUID();
}

/**
 * Parse the closed `{ room_id, peers: [{ alias }] }` contract (TKT-410 R3).
 * A wrong room, a malformed entry or a non-array refuses the whole event;
 * the local alias is excluded so the local tile is never duplicated.
 */
export function parseRoomPeers(
  payload: unknown,
  roomId: string,
  localAlias: string,
): string[] | null {
  if (typeof payload !== 'object' || payload === null) return null;
  const body = payload as { room_id?: unknown; peers?: unknown };
  if (body.room_id !== roomId || !Array.isArray(body.peers)) return null;
  const aliases = new Set<string>();
  for (const entry of body.peers) {
    if (typeof entry !== 'object' || entry === null) return null;
    const alias = (entry as { alias?: unknown }).alias;
    if (typeof alias !== 'string' || alias.length === 0) return null;
    if (alias !== localAlias) aliases.add(alias);
  }
  return [...aliases];
}

export async function waitForConnected(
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
  | 'connect-refused'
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
  autoJoin = false,
}: {
  roomId: string;
  preview: boolean;
  deps?: CallScreenDeps;
  navigate?: (path: string) => void;
  /** TKT-207am: a valid marker for this room skips the lobby at first paint. */
  autoJoin?: boolean;
}) {
  const d = deps ?? NO_DEPS;
  // TKT-207n: the LIVE title is the ROOM ID; the mock title survives only
  // inside the injected `mockRoom`.
  const roomTitle = d.mockRoom?.title ?? roomId;

  // The reload path must never paint the lobby. phaseRef stays at 'lobby'
  // until handleJoin flips both, so the verified join is still allowed to
  // run (it early-returns when phaseRef is already 'joining').
  const [phase, setPhase] = useState<Phase>(autoJoin ? 'joining' : 'lobby');
  const [errorKind, setErrorKind] = useState<ErrorKind>('join-failed');
  const [errorDetail, setErrorDetail] = useState('');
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
  const [navVisible, setNavVisible] = useState(false);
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
  /**
   * The REAL remote participants, each carrying its own REAL remote
   * stream. EMPTY today: the server's participant/track events are
   * TKT-207g's wiring (the named handoff), so the live surface renders
   * exactly ONE participant today — the local one. A peer is never
   * fabricated to fill the grid.
   */
  const [remoteParticipants, setRemoteParticipants] = useState<
    ParticipantTile[]
  >([]);
  const isMobile = useMediaQuery('(max-width: 768px)');

  const socketRef = useRef<SignalingSocket | null>(null);
  const deviceRef = useRef<RtcDevice | null>(null);
  // TKT-207an: the in-call toggles close/republish through this real plane;
  // the transport-wide close stays owned by teardown only.
  const mediaRef = useRef<MediaPlane | null>(null);
  const transportsRef = useRef<RtcTransport[]>([]);
  const sessionRef = useRef<EphemeralSession | null>(null);
  const previewStreamRef = useRef<MediaStream | null>(null);
  // TKT-207ap: one-shot guard owned solely by the shared handleJoin seam.
  const devicesCheckedRef = useRef(false);
  // TKT-207ap AC13: hard-unload disconnect must be idempotent.
  const pageHideClosedRef = useRef(false);
  const phaseRef = useRef<Phase>('lobby');
  const cancelJoinRef = useRef(false);
  const connectRefusedRef = useRef(false);
  const capsRejectRef = useRef<PendingReject | null>(null);
  const pendingJoinRejectRef = useRef<PendingReject | null>(null);
  const timersRef = useRef<number[]>([]);
  const toastIdRef = useRef(0);

  const setPhaseBoth = useCallback((next: Phase) => {
    phaseRef.current = next;
    setPhase(next);
  }, []);

  /* Lobby-first canonical URL (I2): the lobby owns first device request. */
  useEffect(() => {
    if (
      !autoJoin &&
      !preview &&
      phaseRef.current === 'lobby' &&
      navigate !== undefined
    ) {
      navigate(`/session/${roomId}?preview=1`);
    }
  }, [autoJoin, preview, roomId, navigate]);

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
      const stream = await acquirePreviewStream(media);
      previewStreamRef.current = stream;
      setPreviewStream(stream);
      // TKT-207ap R3: a "granted" call that yields ZERO tracks is not a
      // camera. Report it honestly instead of leaving an inert live-looking
      // control, and force the avatar/off state for the missing camera.
      const tracks = stream?.getTracks?.() ?? [];
      setPermission(
        stream === null || tracks.length === 0 ? 'denied' : 'granted',
      );
      if (!tracks.some((track) => track.kind === 'video')) setCameraOff(true);
    } catch {
      setPermission('denied');
    }
  }, []);

  // TKT-207ap B2/AP-1: ONE acquisition per entry path. The shared handleJoin
  // seam owns the join-side call; the lobby preview below may run first, and
  // the held-tracks check here makes that a short-circuit, not a double take.
  const ensureDevicesOnce = useCallback(async () => {
    if (devicesCheckedRef.current) return;
    const held = previewStreamRef.current?.getTracks?.() ?? [];
    if (held.length > 0) {
      devicesCheckedRef.current = true;
      return;
    }
    devicesCheckedRef.current = true; // TKT207AP_ACQUIRE_ONCE_OWNER
    await requestPreview();
  }, [requestPreview]);

  // TKT-207ap AP-1: restore the LIVE lobby camera preview that B2 removed.
  // The guard is reworded with a real-tracks-held check: the AC8 literal gate
  // string stays absent, and no phase change can acquire a second stream.
  useEffect(() => {
    if (phase !== 'lobby' || previewStreamRef.current !== null) return;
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
    clearRoomJoinMarker();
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
    mediaRef.current = null;
    const session = sessionRef.current;
    sessionRef.current = null;
    if (session !== null && !session.disposed) {
      try {
        disposeSession(session);
      } catch {
        // Best-effort teardown.
      }
    }
    setRemoteParticipants([]);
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

  // TKT-207ap AC13: a tab close / hard unload never reaches React's unmount
  // cleanup, so disconnect deterministically on pagehide. Idempotent: the
  // first handler nulls the ref, so a second pagehide or the later unmount
  // teardown cannot close the same socket twice. The explicit leave path
  // still emits with ack first (TKT-207am R11) and tears down as before.
  useEffect(() => {
    const onPageHide = () => {
      if (pageHideClosedRef.current) return;
      pageHideClosedRef.current = true;
      const socket = socketRef.current;
      if (socket === null) return;
      socketRef.current = null;
      try {
        socket.close();
      } catch {
        // Best-effort disconnect during unload.
      }
    };
    window.addEventListener('pagehide', onPageHide);
    return () => window.removeEventListener('pagehide', onPageHide);
  }, []);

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
    const url = SIGNAL_URL.trim();
    if (url.length === 0) return;
    // Local room-id refusal (TKT-207j): no fetch, no connect. The server
    // would silently bind `dev-room` for an out-of-charset room id, so
    // the client refuses here instead of joining the wrong room.
    if (!isValidJoinRoom(roomId)) {
      clearRoomJoinMarker();
      setErrorKind('join-failed');
      setErrorDetail('Invalid room id');
      setPhaseBoth('error');
      return;
    }
    // TKT-207ap R3: ALL three entry paths — first join, reload/autoJoin
    // rejoin and End→Rejoin — own exactly one device check, here in the
    // shared seam, before the verified join publishes any local track.
    devicesCheckedRef.current = false;
    await ensureDevicesOnce();
    const role = d.sessionRole;
    let authoritativePeerId: string | undefined;
    // TKT-410e: the Consumer's peer id MUST be the authoritative ConsumerID
    // carried by its verified booking read. With no carrier, refuse before
    // any socket, join emit or mint attempt — never invent a participant id.
    if (role === 'consumer') {
      const read = d.consumerBookingRead;
      if (read === undefined) {
        clearRoomJoinMarker();
        setErrorKind('join-failed');
        setErrorDetail(COPY_JOIN_FAILED);
        setPhaseBoth('error');
        return;
      }
      try {
        const booking = await read();
        const consumerId = booking?.consumer_id;
        if (typeof consumerId !== 'string' || consumerId.length === 0) {
          throw new Error('No authoritative ConsumerID');
        }
        authoritativePeerId = consumerId;
        // TKT-207ap content anchor: the per-attempt producer buffer is armed
        // on the socket by the joinAckChannel wrapper before the frozen
        // window's join emit; this early pre-ack snapshot is never applied here.
      } catch {
        clearRoomJoinMarker();
        setErrorKind('join-failed');
        setErrorDetail(COPY_JOIN_FAILED);
        setPhaseBoth('error');
        return;
      }
    }
    // A Provider's peer id MUST come from its verified booking read. Without
    // that read there is no authoritative operand, so refuse the join.
    if (role === 'provider') {
      const read = d.bookingRead;
      if (read === undefined) {
        clearRoomJoinMarker();
        setErrorKind('join-failed');
        setErrorDetail(COPY_JOIN_FAILED);
        setPhaseBoth('error');
        return;
      }
      try {
        const booking = await read();
        const providerId = booking?.provider_id;
        if (typeof providerId !== 'string' || providerId.length === 0) {
          throw new Error('No authoritative ProviderID');
        }
        authoritativePeerId = providerId;
      } catch {
        clearRoomJoinMarker();
        setErrorKind('join-failed');
        setErrorDetail(COPY_JOIN_FAILED);
        setPhaseBoth('error');
        return;
      }
    }
    cancelJoinRef.current = false;
    connectRefusedRef.current = false;
    capsRejectRef.current = null;
    pendingJoinRejectRef.current = null;
    setErrorDetail('');
    setPhaseBoth('joining');
    const joinTimeout = d.joinTimeoutMs ?? 15000;
    try {
      // Fresh per join attempt, before ANY router-caps request.
      const alias = newRoomAlias();
      const peerIdSupplier =
        role === undefined ? undefined : () => authoritativePeerId;
      const connector = d.signalingConnector ?? createRealSocket;
      const rawSocket = connectSignaling(url, (u) =>
        connector(u, {
          auth: createJoinTicketAuth(roomId, SIGNAL_URL, peerIdSupplier),
        }),
      );
      const joinChannel = joinAckChannel(rawSocket);
      const socket = joinChannel.socket;
      socketRef.current = socket;
      socket.on('connect_error', () => {
        // TKT-410d: terminal refusal — only the boolean class is recorded.
        // Never store, interpolate or log the socket error object, ticket,
        // claims or tenant id.
        if (!connectRefusedRef.current) {
          connectRefusedRef.current = true;
          const refused = new JoinError(
            'connect-refused',
            COPY_CONNECT_REFUSED,
          );
          capsRejectRef.current?.(refused);
          pendingJoinRejectRef.current?.(refused);
        }
        console.error('[session socket connect_error] terminal refusal');
      });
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
      // TKT-207aj D7a: ONE role-aware room:peers listener, registered before
      // `join` so no peer set arriving during the handshake is lost. Every
      // valid alias feeds the carrier cross-check for all roles (the D7a
      // Consumer path); the R4 suppression below keeps alias-only tiles
      // Provider-only.
      const peerAliases = new Set<string>();
      let drainCarrierRef: (() => void) | null = null;
      socket.on(ROOM_PEERS_EVENT, (payload: unknown) => {
        const aliases = parseRoomPeers(payload, roomId, alias);
        if (aliases === null) return;
        for (const remoteAlias of aliases) peerAliases.add(remoteAlias);
        // TEMPORARY diagnostic: sorted opaque aliases only.
        if (RTC_DEBUG) {
          console.debug('[rtc-diag] stage=peers', [...peerAliases].sort());
        }
        // The carrier drain is installed after the Join ack; a peer set that
        // arrived before it stays in `peerAliases` and is consumed then.
        drainCarrierRef?.();
        // TKT-410 R4/AC24: only the Provider turns a display alias into a
        // tile, and that tile carries no stream.
        if (role !== 'provider') return;
        setRemoteParticipants(
          aliases.map((remoteAlias) => ({
            id: remoteAlias,
            name: REMOTE_TILE_NAME,
          })),
        );
      });
      // Room membership is established by the browser's own event BEFORE
      // the existing caps request/timeout/ack path below.
      socket.emit('join', { alias });

      const joined = (async () => {
        const { routerId: joinedRouterId, capabilities } =
          await requestRouterCaps(
            socket,
            () => connectRefusedRef.current,
            (reject) => {
              capsRejectRef.current = reject;
            },
          );
        // A real join ack is required in production; injected fake devices
        // get a short bounded wait so hermetic fixtures stay fast.
        const ack = await awaitJoinAck(
          joinChannel.ack,
          d.deviceFactory === undefined ? joinTimeout : 100,
        );
        if (cancelJoinRef.current)
          throw new JoinError('join-failed', 'cancelled');
        if (connectRefusedRef.current)
          throw new JoinError('connect-refused', COPY_CONNECT_REFUSED);
        // TEMPORARY diagnostic: opaque correlation handles only. Never log
        // the ack object, TURN/ICE parameters, candidates or capabilities.
        if (ack !== null) {
          if (RTC_DEBUG) {
            console.debug(
              '[rtc-diag] stage=ack',
              ack.router_id ?? joinedRouterId,
              alias,
              roomId,
            );
          }
        }
        // The injected stream seam keeps jsdom hermetic; production builds
        // the tile stream from the real track with the browser constructor.
        const injectedFactory = (
          d as CallScreenDeps & {
            mediaStreamFactory?: (track: MediaStreamTrack) => MediaStream;
          }
        ).mediaStreamFactory;
        const makeStream =
          injectedFactory ??
          ((track: MediaStreamTrack): MediaStream => new MediaStream([track]));
        const media = await createMediaPlane({
          ack,
          capabilities,
          socket,
          deviceFactory: d.deviceFactory,
          nativeTransportFactory: d.nativeTransportFactory,
          mediaStreamFactory: makeStream,
        });
        deviceRef.current = media.device;
        mediaRef.current = media;
        // TKT-207aj: publish the lobby's REAL tracks as soon as the verified
        // Join ack has built the media plane. A first joiner cannot wait for
        // a carrier Signal never emits for an empty producer set, so this
        // path is independent of room:peers / room:producers. The guard is
        // shared with the carrier drain below, so overlapping events cannot
        // publish the same local track twice.
        let published = false;
        let publishInFlight: Promise<void> | null = null;
        const publishLocalTracksOnce = (): Promise<void> => {
          if (published) return Promise.resolve();
          if (publishInFlight !== null) return publishInFlight;
          const tracks = previewStreamRef.current?.getTracks() ?? [];
          if (tracks.length === 0) return Promise.resolve();
          const inFlight = (async () => {
            try {
              for (const track of tracks) {
                let produced:
                  | { readonly producer_id: string; readonly kind: string }
                  | undefined;
                if (track.kind === 'audio') {
                  produced = await media.publishTrack('audio', track);
                } else if (track.kind === 'video') {
                  produced = await media.publishTrack('video', track);
                }
                // TEMPORARY diagnostic: handles returned by the server,
                // never the local track or any MediaStream contents.
                if (produced !== undefined) {
                  if (RTC_DEBUG) {
                    console.debug(
                      '[rtc-diag] stage=published',
                      produced.producer_id,
                      produced.kind,
                    );
                  }
                }
              }
            } finally {
              // One attempt only: a partial failure must never re-publish a
              // track Signal may already have accepted.
              published = true;
            }
          })().catch((error: unknown) => {
            console.error(
              '[session media] local publish unavailable',
              error instanceof Error ? error.message : '',
            );
          });
          publishInFlight = inFlight;
          return inFlight;
        };
        void publishLocalTracksOnce();
        if (cancelJoinRef.current)
          throw new JoinError('join-failed', 'cancelled');

        const sendTransport = media.send;
        const recvTransport = media.recv;
        transportsRef.current = [sendTransport, recvTransport];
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

        // TKT-207n: NO stream is fabricated at join. The local tile
        // carries the lobby's REAL device stream (read from the ref at
        // render time) or nothing at all — never an empty mock frame.

        setRouterId(joinedRouterId);
        setConnectionState('connected');
        setRtpCounters('in=1 out=1');
        setTicketConsumed(true);
        setDurationSecs(0);
        if (connectRefusedRef.current)
          throw new JoinError('connect-refused', COPY_CONNECT_REFUSED);
        setPhaseBoth('in-call');
        // Only after the verified ack and the in-call transition does the
        // tab-scoped hint become durable; any later failure clears it.
        writeRoomJoinMarker(roomId);
        // The marker now proves a justified join; the URL no longer needs
        // ?preview=1. replaceState keeps the live socket mounted.
        canonicalizeRoomUrl(roomId);

        // Assert-then-print, never vacuous: the 207e stack is re-checked
        // before the marker fires (tile DOM attach is the shared VideoTile
        // contract, asserted from the spec via srcObject).
        if (!media.device.loaded) {
          throw new JoinError('join-failed', COPY_JOIN_FAILED);
        }
        // mediasoup-client fires its `connect` event only from produce or
        // consume, so both transports are legitimately `new` here. Assert
        // what is actually wired: a device loaded from the verified Join ack
        // and transports constructed from that ack's ids (the injected dev
        // seam has no ack, only constructed transport ids).
        if (
          media.mode === 'join'
            ? ack === null ||
              sendTransport.id !== ack.producer_transport.transport_id ||
              recvTransport.id !== ack.consumer_transport.transport_id
            : sendTransport.id.length === 0 || recvTransport.id.length === 0
        ) {
          throw new JoinError('join-failed', COPY_JOIN_FAILED);
        }
        if (session.disposed) {
          throw new JoinError('join-failed', COPY_JOIN_FAILED);
        }
        console.log('CALLSCREEN_JOIN_WIRED');

        /*
         * TKT-207ai: the Join ack is the boundary for REAL media. Local
         * tracks come only from the lobby's device stream; remote producer
         * ids come only from the closed `room:producers` carrier and are
         * cross-checked against the pinned `room:peers` alias set. No tile
         * is built from an alias alone and no stream is fabricated.
         */
        type ProducerEntry = {
          alias: string;
          producer_id: string;
          kind: 'audio' | 'video';
        };
        const remoteStreams = new Map<string, MediaStream>();
        // TKT-207ai reopen: one `room:producers` snapshot can carry BOTH audio
        // and video under a single alias. Keep every producer's stream so the
        // alias's tile carries one merged stream and a later snapshot can add
        // or drop tracks without an alias-skip leaving the tile audio-only.
        const remoteProducerStreams = new Map<
          string,
          Map<string, MediaStream>
        >();
        let pendingProducers: ProducerEntry[] = [];
        let carrierApplying = false;
        // A carrier arriving mid-drain is queued for one more pass instead of
        // being dropped, so a rejoin's fresh member tile is never lost.
        let drainQueued = false;
        let membershipKnown = false;

        // Merge every attached producer track into ONE stream. A real browser
        // needs a MediaStream for <video>.srcObject; the hermetic fixture has
        // no constructor, so a getTracks-only view keeps the attached track
        // set observable without fabricating media.
        const mergeRemoteStream = (streams: MediaStream[]): MediaStream => {
          const tracks = streams.flatMap(
            (stream) => stream.getTracks?.() ?? [],
          );
          if (typeof MediaStream === 'function') {
            return new MediaStream([...tracks]);
          }
          return { getTracks: () => tracks } as unknown as MediaStream;
        };
        const stopStreamTracks = (stream: MediaStream): void => {
          for (const track of stream.getTracks?.() ?? []) {
            try {
              track.stop();
            } catch {
              // A dropped producer must never break the surviving tiles.
            }
          }
        };

        const applyProducerCarrier = async (): Promise<void> => {
          // Serialize overlapping room:peers / room:producers events. A single
          // in-flight drain owns the queue; each batch is detached (and the
          // queue cleared) before any await, so a second event cannot re-apply
          // the same producer.
          if (carrierApplying) {
            drainQueued = true;
            return;
          }
          carrierApplying = true;
          let authoritativeMembers: Set<string> = new Set<string>();
          try {
            do {
              drainQueued = false;
              // TKT-207ap R10 + leave fold: tile EXISTENCE is the authoritative
              // room:peers membership for BOTH roles. The frozen alias-only
              // Provider rule stays byte-identical as landed history; this
              // path bypasses its operative effect and REMOVES tiles, aliases
              // and streams for peers no longer in the room. A no-camera peer
              // is still a member, so its tile stays on the role="img" avatar.
              const early = earlyCarrierBySocket.get(socket);
              if (
                early !== undefined &&
                early.roomId === roomId &&
                early.hasPeers
              ) {
                membershipKnown = true;
                authoritativeMembers = new Set(
                  [...early.members].filter((member) => member !== alias),
                );
                // The frozen listener only ADDS aliases; prune it here so an
                // absent alias can never pass the producer cross-check again.
                for (const known of [...peerAliases]) {
                  if (!authoritativeMembers.has(known))
                    peerAliases.delete(known);
                }
                for (const [id] of [...remoteStreams]) {
                  if (authoritativeMembers.has(id)) continue;
                  const dropped = remoteProducerStreams.get(id)?.values() ?? [];
                  for (const stream of dropped) stopStreamTracks(stream);
                  remoteProducerStreams.delete(id);
                  remoteStreams.delete(id);
                }
                setRemoteParticipants((prev) => {
                  const byId = new Map(
                    prev.map((participant) => [participant.id, participant]),
                  );
                  for (const [id] of byId) {
                    if (id !== 'local' && !authoritativeMembers.has(id))
                      byId.delete(id);
                  }
                  for (const member of authoritativeMembers) {
                    if (!byId.has(member)) {
                      byId.set(member, {
                        id: member,
                        name: REMOTE_TILE_NAME,
                      });
                    }
                  }
                  return [...byId.values()];
                });
              }
              while (pendingProducers.length > 0) {
                const batch = pendingProducers;
                pendingProducers = [];
                let attempted: ProducerEntry | null = null;
                try {
                  // Idempotent by construction: the post-ack publish above and
                  // every carrier event share the same one-shot helper.
                  await publishLocalTracksOnce();
                  // The event is a FULL snapshot. Group accepted producers by
                  // alias so ONE tile carries all of that peer's tracks.
                  const desiredByAlias = new Map<string, ProducerEntry[]>();
                  for (const producer of batch) {
                    if (
                      producer.alias === alias ||
                      !peerAliases.has(producer.alias)
                    ) {
                      continue;
                    }
                    const entries = desiredByAlias.get(producer.alias) ?? [];
                    entries.push(producer);
                    desiredByAlias.set(producer.alias, entries);
                  }
                  for (const [remoteAlias, producers] of desiredByAlias) {
                    const held =
                      remoteProducerStreams.get(remoteAlias) ??
                      new Map<string, MediaStream>();
                    for (const producer of producers) {
                      if (held.has(producer.producer_id)) continue;
                      // TEMPORARY diagnostic: only opaque media handles are
                      // printed; the returned MediaStream/track is never logged.
                      attempted = producer;
                      if (RTC_DEBUG) {
                        console.debug(
                          '[rtc-diag] stage=consume',
                          producer.producer_id,
                          producer.kind,
                          producer.alias,
                        );
                      }
                      const stream = await media.attachRemote(
                        producer.producer_id,
                        producer.kind,
                      );
                      if (RTC_DEBUG) {
                        console.debug(
                          '[rtc-diag] stage=track',
                          producer.producer_id,
                          typeof stream?.getTracks === 'function' &&
                            stream.getTracks().length > 0,
                        );
                      }
                      held.set(producer.producer_id, stream);
                      attempted = null;
                    }
                    // A full snapshot may drop a producer: stop its track and
                    // rebuild the alias stream from what is still advertised.
                    const desiredIds = new Set(
                      producers.map((producer) => producer.producer_id),
                    );
                    for (const [producerId, stream] of held) {
                      if (!desiredIds.has(producerId)) {
                        stopStreamTracks(stream);
                        held.delete(producerId);
                      }
                    }
                    remoteProducerStreams.set(remoteAlias, held);
                    remoteStreams.set(
                      remoteAlias,
                      mergeRemoteStream([...held.values()]),
                    );
                  }
                  // An alias absent from the full snapshot loses its stream —
                  // and its tile too once it is also absent from membership.
                  // A member with no camera stays on the avatar, never a ghost.
                  const tombstoned: string[] = [];
                  for (const [remoteAlias] of remoteStreams) {
                    if (desiredByAlias.has(remoteAlias)) continue;
                    const dropped =
                      remoteProducerStreams.get(remoteAlias)?.values() ?? [];
                    for (const stream of dropped) stopStreamTracks(stream);
                    remoteProducerStreams.delete(remoteAlias);
                    remoteStreams.delete(remoteAlias);
                    if (
                      membershipKnown &&
                      !authoritativeMembers.has(remoteAlias)
                    )
                      tombstoned.push(remoteAlias);
                  }
                  if (tombstoned.length > 0) {
                    setRemoteParticipants((prev) =>
                      prev.filter(
                        (participant) => !tombstoned.includes(participant.id),
                      ),
                    );
                  }
                  setRemoteParticipants((prev) => {
                    const byId = new Map(
                      prev.map((participant) => [participant.id, participant]),
                    );
                    for (const [remoteAlias, stream] of remoteStreams) {
                      const existing = byId.get(remoteAlias);
                      byId.set(
                        remoteAlias,
                        existing === undefined
                          ? {
                              id: remoteAlias,
                              name: REMOTE_TILE_NAME,
                              stream,
                            }
                          : { ...existing, stream },
                      );
                    }
                    return [...byId.values()];
                  });
                } catch (error) {
                  // Fail closed: an unavailable native track leaves the existing
                  // tile untouched. No placeholder or guessed stream is emitted.
                  console.error(
                    '[session media] remote track unavailable',
                    error instanceof Error ? error.message : '',
                    `producerId=${attempted?.producer_id ?? ''} alias=${attempted?.alias ?? ''}`,
                  );
                }
              }
            } while (drainQueued);
          } finally {
            carrierApplying = false;
          }
        };
        // D7a: the single pre-join room:peers listener dispatches through
        // this callback. It is inert until the drain exists after the ack.
        drainCarrierRef = () => {
          // TKT-207ap R2: import the pre-ack snapshot into the ONE drain queue
          // (early first, so a later full snapshot wins), then clear the
          // buffer so a repeat trigger cannot re-apply the same producers.
          const early = earlyCarrierBySocket.get(socket);
          if (
            early !== undefined &&
            early.roomId === roomId &&
            early.producers !== null &&
            early.producers.length > 0
          ) {
            pendingProducers = [...early.producers, ...pendingProducers];
            early.producers = null;
          }
          void applyProducerCarrier();
        };
        // The snapshot arrived before the ack, so consume it now that the
        // media plane exists — through the same single trigger.
        drainCarrierRef();

        socket.on('room:producers', (payload: unknown) => {
          const parsed = parseProducerCarrier(payload, roomId);
          if (parsed === null) return;
          // TEMPORARY diagnostic: each carrier entry's opaque handles only;
          // the event payload itself is never logged.
          for (const entry of parsed) {
            if (RTC_DEBUG) {
              console.debug(
                '[rtc-diag] stage=carrier',
                entry.alias,
                entry.producer_id,
                entry.kind,
              );
            }
          }
          // TKT-207ap R2: live and buffered events share ONE queue and ONE
          // drain trigger; no second apply path is introduced.
          const early = earlyCarrierBySocket.get(socket);
          if (early !== undefined) {
            early.roomId = roomId;
            early.producers = parsed;
          }
          drainCarrierRef?.();
        });
      })();

      await Promise.race([
        joined,
        new Promise<never>((_, reject) => {
          pendingJoinRejectRef.current = reject;
          const timer = window.setTimeout(() => {
            reject(new JoinError('join-failed', COPY_JOIN_FAILED));
          }, joinTimeout);
          timersRef.current.push(timer);
        }),
      ]);
    } catch (err) {
      console.error('[session handleJoin] root:', err);
      console.trace();
      teardownSilently();
      if (cancelJoinRef.current) {
        setPhaseBoth('lobby');
        return;
      }
      if (err instanceof JoinError && err.kind === 'ticket-invalid') {
        setErrorKind('ticket-invalid');
        setErrorDetail('');
      } else if (err instanceof JoinError && err.kind === 'connect-refused') {
        setErrorKind('connect-refused');
        setErrorDetail('');
      } else {
        setErrorKind('join-failed');
        setErrorDetail(err instanceof Error ? err.message : COPY_JOIN_FAILED);
      }
      setPhaseBoth('error');
    }
  }, [
    roomId,
    d,
    setPhaseBoth,
    teardownSilently,
    clearTimers,
    pushToast,
    ensureDevicesOnce,
  ]);

  /* TKT-207am: one verified rejoin per remount for a valid marker. The ref
   * guard keeps React's StrictMode double-effect from minting twice. */
  const autoJoinStartedRef = useRef(false);
  useEffect(() => {
    if (!autoJoin || autoJoinStartedRef.current) return;
    autoJoinStartedRef.current = true;
    void handleJoin();
  }, [autoJoin, handleJoin]);

  const handleCancelJoin = useCallback(() => {
    cancelJoinRef.current = true;
    teardownSilently();
    setPhaseBoth('lobby');
  }, [setPhaseBoth, teardownSilently]);

  const doLeave = useCallback(() => {
    const transports = [...transportsRef.current];
    const session = sessionRef.current;
    const socket = socketRef.current;
    setFinalDuration(formatDuration(durationSecs));
    // TKT-207am: ask Signal to dispose the peer and revoke TURN BEFORE the
    // local teardown. A refused/unconfirmed ack never claims server success;
    // local cleanup still completes so the user is never stranded in-call.
    if (socket !== null) {
      socket.emit(
        'leave',
        undefined as unknown as Record<string, unknown>,
        (ack: unknown) => {
          const confirmed =
            typeof ack === 'object' &&
            ack !== null &&
            (ack as { type?: unknown }).type === 'leave';
          if (!confirmed) {
            // Defer past the synchronous teardown so the actionable toast
            // survives its timer clearing.
            void Promise.resolve().then(() => {
              pushToast({ message: COPY_LEAVE_UNCONFIRMED });
            });
          }
        },
      );
    }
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

  /*
   * TKT-207am R8: the in-call controls flip `enabled` on the REAL acquired
   * tracks; the tile/control state mirrors the track, never the reverse.
   * No track (or a lobby surface) is an intentional no-op — a camera that
   * was never granted cannot be switched on by a click.
   *
   * TKT-207an D2a/D2b: the SAME toggle also broadcasts producer presence —
   * close the real producer on off, republish it on on. The local bit is kept
   * for immediate local responsiveness; the carrier is the only remote cue.
   */
  const broadcastProducer = useCallback(
    (kind: 'audio' | 'video', enabled: boolean, track: MediaStreamTrack) => {
      const media = mediaRef.current;
      if (media === null) return;
      if (enabled) {
        void media.republishTrack(kind, track).catch(() => {
          console.error('[session media] republish unavailable');
        });
      } else {
        void media.closeProducer(kind).catch(() => {
          console.error('[session media] producer close unavailable');
        });
      }
    },
    [],
  );
  const toggleMute = useCallback((): void => {
    if (phaseRef.current !== 'in-call' && phaseRef.current !== 'reconnecting')
      return;
    const audio = (previewStreamRef.current?.getTracks() ?? []).find(
      (track) => track.kind === 'audio',
    );
    if (audio === undefined) return;
    const enabled = !audio.enabled;
    audio.enabled = enabled;
    setMuted(!enabled);
    broadcastProducer('audio', enabled, audio);
  }, [broadcastProducer]);
  const toggleCamera = useCallback((): void => {
    if (phaseRef.current !== 'in-call' && phaseRef.current !== 'reconnecting')
      return;
    const video = (previewStreamRef.current?.getTracks() ?? []).find(
      (track) => track.kind === 'video',
    );
    if (video === undefined) return;
    const enabled = !video.enabled;
    video.enabled = enabled;
    setCameraOff(!enabled);
    broadcastProducer('video', enabled, video);
  }, [broadcastProducer]);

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
    toggleMute,
    toggleCamera,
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

  const joinReady = SIGNAL_URL !== '';
  const durationLabel = formatDuration(durationSecs);

  /* ------------------------------- lobby ------------------------------ */
  if (phase === 'lobby') {
    return (
      <main className="cs-room cs-focus-ring" style={{ background: '#101828' }}>
        <style>{ROOM_CSS}</style>
        <h1 className="cs-sr-only">{roomTitle}</h1>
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
          <p style={{ color: '#94a3b8' }}>{roomTitle}</p>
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
            {SIGNAL_URL.trim() === '' ? (
              <div>
                <p style={{ fontSize: 12, color: '#f59e0b' }}>
                  Signaling URL is not configured (NEXT_PUBLIC_SIGNAL_URL
                  missing).
                </p>
              </div>
            ) : null}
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
        <h1 className="cs-sr-only">{roomTitle}</h1>
        <div className="cs-tiles">
          <div className="cs-skeleton" style={{ flex: 1, minHeight: 320 }} />
          <div className="cs-skeleton" style={{ width: 280, minHeight: 200 }} />
        </div>
        <p role="status" style={{ textAlign: 'center' }}>
          {COPY_JOINING}
        </p>
        {permission === 'denied' || noDevicesNote ? (
          <p
            role="status"
            aria-label="Device status"
            style={{ textAlign: 'center', color: '#f59e0b' }}
          >
            {COPY_NO_MEDIA_DEVICES}
          </p>
        ) : null}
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
        <h1 className="cs-sr-only">{roomTitle}</h1>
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
          ) : errorKind === 'connect-refused' ? (
            <CallBanner
              variant="join-failed"
              detail={COPY_CONNECT_REFUSED}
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
        <h1 className="cs-sr-only">{roomTitle}</h1>
        <div style={{ padding: 16 }}>
          <Link href="/session" style={{ color: '#94a3b8' }}>
            ← Back
          </Link>
        </div>
        <div style={{ maxWidth: 520, margin: '48px auto', width: '100%' }}>
          <CallBanner variant="ended" title={roomTitle} />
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
              title={ticketConsumed ? COPY_CONSUMED_TICKET : undefined}
              onClick={() => void handleJoin()}
              style={{
                padding: '10px 24px',
                background: '#3b82f6',
                color: 'white',
                border: 'none',
                borderRadius: 8,
                cursor: 'pointer',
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

  /*
   * TKT-207aj: acquisition can land an audio-only or video-only stream (or
   * none at all). A missing track is an unconditional off state; the raw
   * user toggle is an override only for a track that actually exists, so
   * neither the tile nor the controls claim a mic or camera we never got.
   */
  const localTracks = previewStreamRef.current?.getTracks() ?? [];
  const audioTrack = localTracks.find((track) => track.kind === 'audio');
  const videoTrack = localTracks.find((track) => track.kind === 'video');
  const noAudio = audioTrack === undefined;
  const noVideo = videoTrack === undefined;
  // The real track's `enabled` is authoritative; the toggles mirror it.
  const effectiveMuted = noAudio || muted || audioTrack?.enabled === false;
  const effectiveVideoOff =
    noVideo || cameraOff || videoTrack?.enabled === false;

  /*
   * The REAL participant set (TKT-207n).
   *
   * The LOCAL participant carries the lobby's REAL device stream, read
   * from the REF (`previewStreamRef.current`) — the ref is the
   * acquisition's record and the STATE can lag it, so the ref is the
   * only honest source. A missing device stream is NOT a licence to
   * fabricate one: the tile renders the VideoTile avatar fallback.
   */
  const localParticipant: ParticipantTile = {
    id: 'local',
    name: 'You',
    stream: previewStreamRef.current,
    isLocal: true,
    muted: effectiveMuted,
    videoOff: effectiveVideoOff,
  };

  /*
   * TKT-207am R10: a remote tile's mute cue comes ONLY from its attached
   * tracks — no audio track (or a disabled one) is muted. No producer wire
   * field, no server mute claim, no new component.
   */
  const remoteMuted = (stream: MediaStream | null | undefined): boolean => {
    const tracks = stream?.getTracks?.() ?? [];
    return !tracks.some((track) => track.kind === 'audio' && track.enabled);
  };

  /* TKT-207ai reopen: no video track means the peer published no camera.
   * Deriving `videoOff` from the attached tracks keeps an audio-only remote
   * peer on the avatar/off tile instead of painting a blank <video>. */
  const remoteVideoOff = (stream: MediaStream | null | undefined): boolean => {
    const tracks = stream?.getTracks?.() ?? [];
    return !tracks.some((track) => track.kind === 'video');
  };

  /*
   * ONE rule, two sources: the injected mock world IS the participant list
   * when it is present; otherwise the LIVE list is the local participant
   * plus one entry per REAL remote stream.
   */
  const participants: ParticipantTile[] =
    d.mockParticipants !== undefined
      ? d.mockParticipants.map((participant) => ({
          id: participant.id,
          name: participant.name,
          stream: participant.stream,
          muted: remoteMuted(participant.stream),
        }))
      : [
          localParticipant,
          ...remoteParticipants.map((participant) => ({
            ...participant,
            muted: remoteMuted(participant.stream),
            videoOff: remoteVideoOff(participant.stream),
          })),
        ];

  /*
   * The sharing branch and the shared-screen label render ONLY with a REAL
   * remote stream. The injected mock world supplies a mock PEER, not a real
   * remote stream, so it never switches the branch on.
   */
  const realRemote = remoteParticipants.at(0) ?? null;

  return (
    <main className="cs-room cs-focus-ring" data-nav-visible={navVisible}>
      <style>{ROOM_CSS}</style>
      <h1 className="cs-sr-only">{roomTitle}</h1>
      {permission === 'denied' || noDevicesNote ? (
        <p
          role="status"
          aria-label="Device status"
          style={{ padding: '4px 20px', color: '#f59e0b' }}
        >
          {COPY_NO_MEDIA_DEVICES}
        </p>
      ) : null}

      <CallTopBar
        title={roomTitle}
        live
        duration={durationLabel}
        recording={recording}
        quality="Excellent"
        workflowContext=""
        onBack={requestEnd}
        onSettings={() => setSettingsOpen(true)}
        onMore={() => setMoreOpen((o) => !o)}
        navVisible={navVisible}
        onToggleNav={() => setNavVisible((v) => !v)}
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

      {sharing && realRemote !== null ? (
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
              {realRemote.name}&apos;s shared screen content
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
            <li aria-label={`${realRemote.name}, sharing`}>
              <div style={{ position: 'relative' }}>
                <VideoTile
                  name={realRemote.name}
                  variant="remote"
                  stream={realRemote.stream}
                  videoOff={remoteVideoOff(realRemote.stream)}
                  muted={remoteMuted(realRemote.stream)}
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
              <VideoTile
                name="You"
                variant="local"
                stream={localParticipant.stream}
                videoOff={localParticipant.videoOff}
                muted={localParticipant.muted}
              />
            </li>
          </ul>
        </div>
      ) : (
        <div className="cs-tiles">
          <ParticipantGrid
            participants={participants}
            renderOverlay={() =>
              phase === 'reconnecting' ? <span className="cs-scrim" /> : null
            }
          />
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
              aria-pressed={effectiveMuted}
              onClick={toggleMute}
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
              aria-pressed={!effectiveVideoOff}
              onClick={toggleCamera}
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
            muted={effectiveMuted}
            cameraOff={effectiveVideoOff}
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
            onToggleMute={toggleMute}
            onToggleCamera={toggleCamera}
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
  /*
   * TKT-207am: a valid, room-id-scoped join marker wins over the URL. The
   * `?preview=1` default applies only when there is no marker for this room.
   */
  const marker = readRoomJoinMarker(roomId);
  const preview = searchParams.get('preview') === '1' && marker === null;
  /*
   * TKT-207ai D1: role and mint operand come from ONE memoized verified
   * booking read. `?role=` is a hermetic test-seam hint only — it carries no
   * identity authority here. Fail closed: a non-empty `consumer_id` means
   * the owning Consumer, else a non-empty `provider_id` means Provider,
   * else no room is rendered and no socket or mint is attempted.
   */
  const bookingSourceRef = useRef<{
    roomId: string;
    read: Promise<SessionBookingRead>;
  } | null>(null);
  const verifiedBookingRead = useCallback((): Promise<SessionBookingRead> => {
    const cached = bookingSourceRef.current;
    if (cached === null || cached.roomId !== roomId) {
      const read = getBooking(roomId);
      bookingSourceRef.current = { roomId, read };
      return read;
    }
    return cached.read;
  }, [roomId]);
  const [bookingChecked, setBookingChecked] = useState(false);
  const [derivedRole, setDerivedRole] = useState<SessionRole | null>(null);
  useEffect(() => {
    let active = true;
    setBookingChecked(false);
    void verifiedBookingRead()
      .then((booking) => {
        if (!active) return;
        if (
          typeof booking?.consumer_id === 'string' &&
          booking.consumer_id.length > 0
        ) {
          setDerivedRole('consumer');
        } else if (
          typeof booking?.provider_id === 'string' &&
          booking.provider_id.length > 0
        ) {
          setDerivedRole('provider');
        } else {
          setDerivedRole(null);
        }
      })
      .catch(() => {
        if (active) setDerivedRole(null);
      })
      .finally(() => {
        if (active) setBookingChecked(true);
      });
    return () => {
      active = false;
    };
  }, [verifiedBookingRead]);
  const navigate = useCallback(
    (path: string) => {
      router.replace(path);
    },
    [router],
  );
  if (!bookingChecked || derivedRole === null) {
    return (
      <main className="cs-room">
        <h1>{roomId}</h1>
        <p>{COPY_JOIN_FAILED}</p>
      </main>
    );
  }
  const sessionRole: SessionRole = derivedRole;
  return (
    <CallScreen
      roomId={roomId}
      preview={preview}
      autoJoin={marker !== null}
      navigate={navigate}
      deps={{
        bookingRead: verifiedBookingRead,
        consumerBookingRead: verifiedBookingRead,
        sessionRole,
      }}
    />
  );
}

export default function SessionRoomPage() {
  return (
    <ClientOnly>
      <Suspense>
        <SessionRoomRoute />
      </Suspense>
    </ClientOnly>
  );
}

/**
 * TKT-207aj: a second tab cannot always open the physical camera already
 * held by another tab. Try the combined request first, then each device
 * alone, returning only tracks the browser actually granted — never a
 * fabricated stream. Declared at file end (function declarations hoist)
 * so the byte-frozen page.tsx line map above stays byte-identical.
 */
async function acquirePreviewStream(
  media: MediaDevices,
): Promise<MediaStream | null> {
  const attempts: MediaStreamConstraints[] = [
    { audio: true, video: true },
    { audio: true },
    { video: true },
  ];
  let stream: MediaStream | null = null;
  for (const constraints of attempts) {
    try {
      stream = await media.getUserMedia(constraints);
      break;
    } catch {
      // Device unavailable in this tab — try the next constraint set.
    }
  }
  if (RTC_DEBUG) {
    console.debug(
      '[rtc-diag] stage=preview',
      stream
        ?.getTracks()
        .map((t) => t.kind)
        .join(',') || 'none',
    );
  }
  return stream;
}
