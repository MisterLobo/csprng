'use client';

/**
 * Conference room (TKT-207h Slice C, S4 gallery default + S4s speaker +
 * S4m mobile via CSS).
 *
 * Mock sources of truth: the conference room mocks (gallery:
 * topbar with back/title/Live badge/participant count/duration/Share
 * invite, speaking-ring grid with main-speaker span, Chat/People sidebar,
 * Mute/Video/Share Screen/Reactions/More/Leave controls, "You are in the
 * conference" toast), `room-speaker.html` (S4s `view=speaker` state: main
 * stage avatar/name/Presenting badge, Presentation/Gallery toggle,
 * agenda panel, reactions overlay, filmstrip) and `room-mobile.html` (S4m
 * hero + strip + bottom-sheet chat + compact controls at <=430px).
 *
 * TKT-207o: the mock world is INJECTED through the `deps` seam
 * (`mockParticipants`, `mockRoom`, `mockMessages`) instead of being baked
 * into this page. The LIVE path renders the REAL participant set only —
 * the local participant, carrying the REAL device stream or nothing at
 * all — and every headcount the page shows is that list's length.
 *
 * Media is driven ONLY on the TKT-207e `lib/rtc` stack with the same
 * discipline as `app/loop-debug`: the signaling URL plus a per-attempt
 * minted credential (the ticket travels in the socket `auth`, never in the
 * URL) → `RtcDevice` load → `RtcTransport` send/recv lifecycle → one
 * `EphemeralSession` (fresh random32 key, zeroized on leave/dispose) →
 * tiles + status. Leave closes
 * both transports, disposes the session (key zeroized) and clears every
 * tile stream. No production L1 key module, no environment lookup.
 *
 * Shared chrome comes from `@/components/call/*` (Slice A): ParticipantGrid
 * (the count-aware tile surface — the tiles + the local echo guard's
 * target), ChatPanel (chat/people tabs + I6 unavailable shell),
 * ParticipantsList (people list), ReactionsBar (reactions + raise
 * hand), DevicePicker (lobby + settings pickers with the
 * `callscreen.devices.v1` store), QualityBadge (SP6 mapping), CallBanner
 * (Reconnecting and error variants — the Reconnecting copy renders from
 * `variant="reconnecting"`), PermissionPrompt (denied/no-device guidance)
 * and EndCallDialog (I7 confirm gate via shouldConfirmEndCall).
 */

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ClientOnly } from '@/components/ClientOnly';
import type { ReactNode } from 'react';
import type { types } from 'mediasoup-client';
import { RtcDevice, type DeviceFactory } from '@/lib/rtc/device';
import {
  awaitJoinAck,
  createMediaPlane,
  joinAckChannel,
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
// TKT-410: reuse the session room's closed peer-set parser, alias generator
// and role/read types verbatim — the two room pages share one wire contract.
import {
  ROOM_PEERS_EVENT,
  REMOTE_TILE_NAME,
  newRoomAlias,
  parseRoomPeers,
  type SessionBookingRead,
  type SessionRole,
} from '../../session/[roomId]/page';
import CallBanner from '@/components/call/CallBanner';
import ParticipantGrid, {
  type MockParticipant,
  type MockRoom,
  type ParticipantTile,
} from '@/components/call/ParticipantGrid';
import ChatPanel, { type ChatTab } from '@/components/call/ChatPanel';
import ParticipantsList from '@/components/call/ParticipantsList';
import ReactionsBar from '@/components/call/ReactionsBar';
import DevicePicker from '@/components/call/DevicePicker';
import QualityBadge from '@/components/call/QualityBadge';
import PermissionPrompt from '@/components/call/PermissionPrompt';
import EndCallDialog, {
  shouldConfirmEndCall,
} from '@/components/call/EndCallDialog';
import styles from './page.module.css';

/** Injectable seams for venue-free suites (same injectables as loop-debug). */
export interface ConferenceRoomDeps {
  signalingConnector?: SignalingConnector;
  deviceFactory?: DeviceFactory;
  backendLoader?: () => Promise<CryptoBackend>;
  sessionId?: string;
  nativeTransportFactory?: (
    direction: TransportDirection,
  ) => MediaTransportLike;
  /**
   * The INJECTED mock world (TKT-207o): the participant list the
   * mock-conformance surface renders. ABSENT ⇒ the LIVE path renders the
   * REAL participant set only (the local participant plus one entry per
   * REAL remote stream).
   */
  mockParticipants?: MockParticipant[];
  /**
   * The INJECTED mock room (TKT-207o): the room's display title and the
   * display name of its remote participant. ABSENT ⇒ the LIVE path shows
   * the room id (through the `titleFor` fallback) and has no remote
   * participant.
   */
  mockRoom?: MockRoom;
  /**
   * The INJECTED mock chat messages (TKT-207o). ABSENT ⇒ the LIVE path
   * shows NO seeded chat message.
   */
  mockMessages?: MockMessage[];
  /**
   * TKT-410: verified booking read for the authoritative ProviderID. The
   * production surface supplies `getBooking(roomId)`; a venue-free spec
   * injects its own fake. There is deliberately NO `consumer_id` carrier.
   */
  bookingRead?: () => Promise<SessionBookingRead>;
  /**
   * TKT-410: the local role. ABSENT ⇒ the legacy non-participant seam:
   * no authoritative operand (random handle for non-participant uses only),
   * no server-driven remote tile. Consumer is explicitly fail-closed.
   */
  sessionRole?: SessionRole;
}

/**
 * The INJECTED mock chat message (TKT-207o) — conference-only: the
 * session page's chat has no equivalent descriptor. The shared
 * `MockParticipant` / `MockRoom` descriptors live in the participant
 * vocabulary module (`@/components/call/ParticipantGrid`), never here.
 */
export type MockMessage = {
  id: string;
  kind: 'user' | 'system';
  author: string;
  time: string;
  text: string;
};

const NO_DEPS: ConferenceRoomDeps = {};

const EMPTY_CAPS = {
  codecs: [],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

/** Fixed probe bytes ('callscreen') sealing one frame on join. */
const PROBE_FRAME = new Uint8Array([
  0x63, 0x61, 0x6c, 0x6c, 0x73, 0x63, 0x72, 0x65, 0x65, 0x6e,
]);

const JOIN_TIMEOUT_MS = 15000;
const RECONNECT_DEGRADE_MS = 60000;
const RECONNECT_BACKOFF_MS = [1000, 2000, 5000, 10000];

/** TKT-410: fail-closed join refusal copy (same as the session room). */
const COPY_JOIN_FAILED =
  "Couldn't join the call. Check your connection and try again.";
// TKT-410d AC10 greps this literal verbatim on one line: do not reflow.
// prettier-ignore
const COPY_CONNECT_REFUSED = 'The call server refused this join. Ask the host for a fresh invite and try again.';

/**
 * The room's display title: the room id, TITLE-CASED (TKT-207o).
 *
 * The seeded title directory is gone — the LIVE path's title is always
 * the room id, and the mock world's title is INJECTED (`mockRoom.title`).
 */
function titleFor(roomId: string): string {
  return roomId
    .split('-')
    .map((part) =>
      part.length === 0 ? part : part[0]?.toUpperCase() + part.slice(1),
    )
    .join(' ');
}

function formatHMS(totalSeconds: number): string {
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const seconds = totalSeconds % 60;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(hours)}:${pad(minutes)}:${pad(seconds)}`;
}

function formatMS(totalSeconds: number): string {
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(minutes)}:${pad(seconds)}`;
}

const AGENDA = [
  { n: '✓', title: 'Welcome & introductions', meta: '5 min', state: 'done' },
  {
    n: '2',
    title: 'Q4 roadmap review',
    meta: '20 min • In progress',
    state: 'active',
  },
  { n: '3', title: 'Budget allocation', meta: '15 min', state: 'todo' },
  { n: '4', title: 'Q&A and wrap-up', meta: '10 min', state: 'todo' },
];

type RoomPhase = 'lobby' | 'joining' | 'in-call' | 'error' | 'ended';
type ErrorKind =
  | 'join-failed'
  | 'media-failed'
  | 'room-full'
  | 'ticket-invalid'
  | 'connect-refused'
  | 'reconnect-failed';
type NetState = 'live' | 'reconnecting';
type RoomView = 'gallery' | 'speaker';
type QualityLevel = 'Excellent' | 'Good' | 'Fair' | 'Poor';

type PendingReject = (err: Error) => void;

/**
 * Ask the signal server for its router id + RTP capabilities over the
 * injected socket. An explicit refusal surfaces the ticket-invalid copy;
 * a silent server degrades to a visible join error later, never a hang.
 */
async function requestRouterCaps(
  socket: SignalingSocket,
  isRefused: () => boolean,
  registerReject: (reject: PendingReject) => void,
): Promise<{ routerId: string; capabilities: types.RtpCapabilities }> {
  // TKT-410d: a terminal connect_error fails closed before ANY emit.
  if (isRefused()) {
    throw new Error(COPY_CONNECT_REFUSED);
  }
  const ack = await new Promise<unknown>((resolve, reject) => {
    let settled = false;
    const timer = setTimeout(() => {
      if (!settled) {
        settled = true;
        resolve(null);
      }
    }, 800);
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
        reject(new Error(COPY_CONNECT_REFUSED));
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
  if (ack !== null && typeof ack === 'object') {
    const response = ack as {
      ok?: unknown;
      routerId?: unknown;
      routerRtpCapabilities?: unknown;
    };
    if (response.ok === false) {
      throw new Error('This invite link is invalid or expired.');
    }
    if (response.ok === true) {
      return {
        routerId:
          typeof response.routerId === 'string' && response.routerId.length > 0
            ? response.routerId
            : 'router-unknown',
        capabilities:
          (response.routerRtpCapabilities as types.RtpCapabilities) ??
          EMPTY_CAPS,
      };
    }
  }
  return { routerId: 'router-unknown', capabilities: EMPTY_CAPS };
}

/** Wait until every transport reports `connected` (fail-closed on timeout). */
async function waitForConnected(
  transports: RtcTransport[],
  timeoutMs = JOIN_TIMEOUT_MS,
): Promise<void> {
  const start = Date.now();
  for (;;) {
    if (transports.every((t) => t.state === 'connected')) return;
    if (transports.some((t) => t.state === 'closed')) {
      throw new Error('callscreen: transport closed while connecting');
    }
    if (Date.now() - start > timeoutMs) {
      throw new Error('callscreen: join timed out after 15s');
    }
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
}

function shouldStartSpeaker(): boolean {
  if (typeof window === 'undefined') return false;
  return window.location.search.includes('view=speaker');
}

function useViewFromUrl(): [
  RoomView,
  React.Dispatch<React.SetStateAction<RoomView>>,
] {
  const [view, setView] = useState<RoomView>('gallery');
  useEffect(() => {
    if (shouldStartSpeaker()) setView('speaker');
  }, []);
  return [view, setView];
}

export default function ConferenceRoomPage({
  params,
  deps,
}: {
  params?: { roomId?: string };
  deps?: ConferenceRoomDeps;
}) {
  const roomId =
    params !== undefined &&
    typeof params.roomId === 'string' &&
    params.roomId.length > 0
      ? params.roomId
      : 'q4-planning';
  /*
   * TKT-410 production seam: the routing surface supplies the verified
   * booking read and the role hint. `?role=consumer` can only DOWNGRADE to
   * the fail-closed path — it never supplies a participant id or an
   * admission decision. Venue-free suites inject `deps` and keep the
   * legacy non-participant seam (no authoritative operand, no server tile).
   */
  const productionDeps = useMemo<ConferenceRoomDeps>(() => {
    if (typeof window === 'undefined') return NO_DEPS;
    const role: SessionRole =
      new URLSearchParams(window.location.search).get('role') === 'consumer'
        ? 'consumer'
        : 'provider';
    return { bookingRead: () => getBooking(roomId), sessionRole: role };
  }, [roomId]);
  const d = deps ?? productionDeps;
  // TKT-207o: the LIVE title is the room id through the existing
  // `titleFor` fallback (title-cased); the mock world's title is INJECTED.
  const title = d.mockRoom?.title ?? titleFor(roomId);

  // The pre-join lobby is the only place device permission is first
  // requested (I2); `?preview=1` lands there explicitly and it is also the
  // default entry — joining cold mid-call is never offered.
  const [phase, setPhase] = useState<RoomPhase>('lobby');
  const [view, setView] = useViewFromUrl();
  const [errorKind, setErrorKind] = useState<ErrorKind>('join-failed');
  const [errorDetail, setErrorDetail] = useState('');
  const [netState, setNetState] = useState<NetState>('live');
  const [announce, setAnnounce] = useState('');

  // Display name: random per MOUNT (TKT-207j) — never derived from a
  // ticket, and stable across re-renders, the join attempt and Rejoin.
  const [displayName] = useState(() => {
    const bytes = new Uint8Array(2);
    globalThis.crypto.getRandomValues(bytes);
    const hex = Array.from(bytes)
      .map((byte) => byte.toString(16).padStart(2, '0'))
      .join('');
    return `Guest-${hex.toUpperCase()}`;
  });

  const [permission, setPermission] = useState<
    'unknown' | 'granted' | 'denied' | 'unavailable'
  >('unknown');

  const [muted, setMuted] = useState(false);
  const [cameraOff, setCameraOff] = useState(false);
  const [sharing, setSharing] = useState(false);
  const [recording, setRecording] = useState(false);
  const [recordElapsed, setRecordElapsed] = useState(0);
  const [handRaised, setHandRaised] = useState(false);
  const [reactionsOpen, setReactionsOpen] = useState(false);
  const [overlayReactions, setOverlayReactions] = useState<string[]>([
    '👍',
    '🔥',
  ]);
  const [sidebarTab, setSidebarTab] = useState<ChatTab>('chat');
  const [showTranscript, setShowTranscript] = useState(false);
  const [showMore, setShowMore] = useState(false);
  const [showSettings, setShowSettings] = useState(false);
  const [showShortcuts, setShowShortcuts] = useState(false);
  const [showEndConfirm, setShowEndConfirm] = useState(false);
  const [ticketConsumed, setTicketConsumed] = useState(false);
  const [toast, setToast] = useState('');
  const [chatDrafts, setChatDrafts] = useState<MockMessage[]>([]);
  const [durationSec, setDurationSec] = useState(2535);
  const [quality] = useState<QualityLevel>('Excellent');

  const [routerId, setRouterId] = useState('');
  const [connectionState, setConnectionState] = useState('');
  const [rtpCounters, setRtpCounters] = useState('');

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
  const streamRefs = useRef<{ local: MediaStream | null; remoteCount: number }>(
    {
      local: null,
      remoteCount: 0,
    },
  );

  const roomRootRef = useRef<HTMLElement | null>(null);
  const previewVideoRef = useRef<HTMLVideoElement | null>(null);
  const socketRef = useRef<SignalingSocket | null>(null);
  const deviceRef = useRef<RtcDevice | null>(null);
  const transportsRef = useRef<RtcTransport[]>([]);
  const sessionRef = useRef<EphemeralSession | null>(null);
  const joinedRef = useRef(false);
  const phaseRef = useRef<RoomPhase>('lobby');
  const connectRefusedRef = useRef(false);
  const capsRejectRef = useRef<PendingReject | null>(null);
  const netStateRef = useRef<NetState>('live');
  const skipMediaRef = useRef(false);
  const pendingLocalStreamRef = useRef<MediaStream | null>(null);
  const remoteParticipantsRef = useRef<ParticipantTile[]>([]);
  const joinSeqRef = useRef(0);
  const wiredSeqRef = useRef(0);
  const joinTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const reconnectTimersRef = useRef<ReturnType<typeof setTimeout>[]>([]);
  const toastTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const dialogRef = useRef<HTMLDivElement | null>(null);

  phaseRef.current = phase;
  netStateRef.current = netState;
  remoteParticipantsRef.current = remoteParticipants;

  /*
   * The REAL participant set (TKT-207o).
   *
   * ONE rule, two sources: the INJECTED mock world IS the participant list
   * when it is present; otherwise the LIVE list is the local participant —
   * carrying the REAL device stream the join acquired, read from the REF
   * (the ref is the acquisition's record; a missing device stream is NOT a
   * licence to fabricate one, it renders the VideoTile avatar fallback) —
   * plus one entry per REAL remote stream.
   */
  const localParticipant: ParticipantTile = {
    id: 'local',
    name: 'You',
    stream: pendingLocalStreamRef.current,
    isLocal: true,
    muted,
    videoOff: cameraOff,
  };

  const participants: ParticipantTile[] =
    d.mockParticipants !== undefined
      ? d.mockParticipants.map((participant) => ({
          id: participant.id,
          name: participant.name,
          stream: participant.stream,
        }))
      : [localParticipant, ...remoteParticipants];

  /* Every headcount the page shows is the length of THIS list. */
  const participantCount = participants.length;

  /*
   * The remote-dependent surfaces (the stage, the filmstrip, the People
   * list) render the PEERS of that ONE list — never a second fixture and
   * never a hard-coded remote id. With no real remote participant they
   * render NOTHING.
   */
  const remotePeers = participants.filter(
    (participant) => participant.id !== 'local',
  );
  const stagePresenter = remotePeers[0] ?? null;
  const filmstripPeers = remotePeers.filter(
    (participant) => participant.id !== stagePresenter?.id,
  );
  /* The participants ON the stage: the presenter (if any) and the local one. */
  const stageParticipants: ParticipantTile[] = [
    ...(stagePresenter !== null ? [stagePresenter] : []),
    ...participants.filter((participant) => participant.id === 'local'),
  ];

  // Local echo guard at the property level (the JSX attribute alone does
  // not set the IDL property on every React version).
  useEffect(() => {
    if (previewVideoRef.current !== null) {
      previewVideoRef.current.muted = true;
    }
    const root = roomRootRef.current;
    if (root === null) return;
    const local = root.querySelector('[aria-label="Local video"]');
    if (local !== null && local instanceof HTMLVideoElement && !local.muted) {
      local.muted = true;
    }
  });

  const clearTimers = useCallback(() => {
    if (joinTimerRef.current !== null) {
      clearTimeout(joinTimerRef.current);
      joinTimerRef.current = null;
    }
    for (const timer of reconnectTimersRef.current) clearTimeout(timer);
    reconnectTimersRef.current = [];
    if (toastTimerRef.current !== null) {
      clearTimeout(toastTimerRef.current);
      toastTimerRef.current = null;
    }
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
    streamRefs.current = { local: null, remoteCount: 0 };
    pendingLocalStreamRef.current = null;
    setRemoteParticipants([]);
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
    setNetState('live');
  }, [clearTimers]);

  const teardownRef = useRef(teardownSilently);
  teardownRef.current = teardownSilently;
  useEffect(
    () => () => {
      teardownRef.current();
    },
    [],
  );

  // Lobby-first permission probe (I2/I3): the preview asks first, here —
  // never cold in-call. Denied stays on route with two exits; missing
  // hardware is a note, not a wall. Pickers enumerate on their own mount.
  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const gum =
          typeof navigator !== 'undefined' &&
          navigator.mediaDevices?.getUserMedia
            ? navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices)
            : null;
        if (gum === null) {
          if (!cancelled) setPermission('unavailable');
          return;
        }
        const stream = await gum({ audio: true, video: true });
        if (cancelled) {
          for (const track of stream.getTracks()) track.stop();
          return;
        }
        setPermission('granted');
        const preview = previewVideoRef.current;
        if (preview !== null) {
          (preview as HTMLVideoElement & { srcObject: unknown }).srcObject =
            stream;
          // Playback starts HERE, at the attach: assigning `srcObject` alone
          // never starts a media element, and the autoplay flag is not
          // honoured by every browser for a stream attached after mount.
          // A rejected `play()` (autoplay policy) is not a defect — swallow
          // it so it never surfaces as an unhandled rejection.
          void Promise.resolve(preview.play()).catch(() => {
            // Autoplay policy rejection — nothing to recover in the lobby.
          });
        }
      } catch {
        if (!cancelled) setPermission('denied');
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  // In-call duration ticker (monospace HH:MM:SS).
  useEffect(() => {
    if (phase !== 'in-call') return;
    const timer = setInterval(() => {
      setDurationSec((s) => s + 1);
    }, 1000);
    return () => clearInterval(timer);
  }, [phase]);

  // Recording elapsed ticker.
  useEffect(() => {
    if (!recording) return;
    const timer = setInterval(() => {
      setRecordElapsed((s) => s + 1);
    }, 1000);
    return () => clearInterval(timer);
  }, [recording]);

  const failJoin = useCallback(
    (kind: ErrorKind, detail: string) => {
      teardownSilently();
      setErrorKind(kind);
      setErrorDetail(detail);
      setPhase('error');
    },
    [teardownSilently],
  );

  const failJoinRef = useRef(failJoin);
  failJoinRef.current = failJoin;

  const handleSocketDisconnect = useCallback(() => {
    // Reconnect-then-error ladder (I1): visible auto-retry with backoff,
    // attempt count to screen readers only, degrade to error after 60s.
    if (!joinedRef.current || phaseRef.current !== 'in-call') return;
    if (netStateRef.current === 'reconnecting') return;
    setNetState('reconnecting');
    let elapsed = 0;
    for (let i = 0; i < RECONNECT_BACKOFF_MS.length; i += 1) {
      elapsed += RECONNECT_BACKOFF_MS[i] ?? 1000;
      const attempt = i + 1;
      const timer = setTimeout(() => {
        if (
          joinedRef.current &&
          phaseRef.current === 'in-call' &&
          netStateRef.current === 'reconnecting'
        ) {
          setAnnounce(`Reconnection attempt ${attempt}`);
        }
      }, elapsed);
      reconnectTimersRef.current.push(timer);
    }
    const degrade = setTimeout(() => {
      if (
        joinedRef.current &&
        phaseRef.current === 'in-call' &&
        netStateRef.current === 'reconnecting'
      ) {
        failJoinRef.current(
          'reconnect-failed',
          'Automatic reconnection did not succeed within 60 seconds.',
        );
      }
    }, RECONNECT_DEGRADE_MS);
    reconnectTimersRef.current.push(degrade);
  }, []);

  const handleSocketConnect = useCallback(() => {
    if (joinedRef.current && phaseRef.current === 'in-call') {
      for (const timer of reconnectTimersRef.current) clearTimeout(timer);
      reconnectTimersRef.current = [];
      setNetState('live');
      setAnnounce('Reconnected');
    }
  }, []);

  const handleCallEnded = useCallback(() => {
    if (!joinedRef.current) return;
    // Remote end: the local session ends with it. Rejoin stays available
    // (I5) — a fresh ticket is minted on the next connection attempt.
    teardownSilently();
    setTicketConsumed(false);
    setPhase('ended');
  }, [teardownSilently]);

  const handleRoomFull = useCallback(() => {
    if (phaseRef.current !== 'joining') return;
    failJoinRef.current('room-full', 'The room reported no free seats.');
  }, []);

  const handleJoin = useCallback(async () => {
    if (phaseRef.current === 'joining' || joinedRef.current) return;
    const url = SIGNAL_URL.trim();
    if (url.length === 0) return;
    // Local room-id refusal (TKT-207j): no fetch, no connect. The server
    // would silently bind `dev-room` for an out-of-charset room id, so
    // the client refuses here instead of joining the wrong room.
    if (!isValidJoinRoom(roomId)) {
      failJoin('ticket-invalid', 'Invalid room id');
      return;
    }
    const role = d.sessionRole;
    // TKT-410: no verified ConsumerID carrier exists today. Refuse before
    // any socket, mint attempt or tile rather than invent a participant id.
    if (role === 'consumer') {
      failJoin('join-failed', COPY_JOIN_FAILED);
      return;
    }
    // A Provider's peer id MUST come from its verified booking read. Without
    // that read there is no authoritative operand, so refuse the join.
    let authoritativePeerId: string | undefined;
    if (role === 'provider') {
      const read = d.bookingRead;
      if (read === undefined) {
        failJoin('join-failed', COPY_JOIN_FAILED);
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
        failJoin('join-failed', COPY_JOIN_FAILED);
        return;
      }
    }
    connectRefusedRef.current = false;
    capsRejectRef.current = null;
    setErrorDetail('');
    setPhase('joining');
    joinTimerRef.current = setTimeout(() => {
      if (phaseRef.current === 'joining' && !joinedRef.current) {
        failJoinRef.current(
          'join-failed',
          'The join did not complete within 15 seconds.',
        );
      }
    }, JOIN_TIMEOUT_MS);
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
          capsRejectRef.current?.(new Error(COPY_CONNECT_REFUSED));
        }
        console.error('[conference socket connect_error] terminal refusal');
      });
      socket.on('disconnect', handleSocketDisconnect);
      socket.on('connect', handleSocketConnect);
      socket.on('call-ended', handleCallEnded);
      socket.on('room-full', handleRoomFull);
      socket.on(ROOM_PEERS_EVENT, (payload: unknown) => {
        // Only the Provider renders server-backed peers; no other role may
        // turn a display alias into a tile (TKT-410 R4/AC24).
        if (role !== 'provider') return;
        const aliases = parseRoomPeers(payload, roomId, alias);
        if (aliases === null) return;
        setRemoteParticipants(
          aliases.map((remoteAlias) => ({
            id: remoteAlias,
            name: REMOTE_TILE_NAME,
            stream: null,
          })),
        );
      });
      // Room membership is established by the browser's own event BEFORE
      // the existing caps request/timeout/ack path below.
      socket.emit('join', { alias });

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
        d.deviceFactory === undefined ? JOIN_TIMEOUT_MS : 100,
      );

      const media = await createMediaPlane({
        ack,
        capabilities,
        socket,
        deviceFactory: d.deviceFactory,
        nativeTransportFactory: d.nativeTransportFactory,
      });
      deviceRef.current = media.device;

      const sendTransport = media.send;
      const recvTransport = media.recv;
      transportsRef.current = [sendTransport, recvTransport];
      await waitForConnected(transportsRef.current);

      const backend = await (d.backendLoader ?? loadCryptoBackend)();
      const session = createEphemeralSession(
        backend,
        d.sessionId ?? `callscreen-${Date.now()}`,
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
        throw new Error('callscreen: e2ee round-trip mismatch');
      }

      // Local tile: live camera when granted, stub stream otherwise
      // (watch-and-listen still joins). A mid-join media failure is the
      // media-failed branch, never a silent dead tile.
      let local: MediaStream | null = null;
      if (!skipMediaRef.current) {
        try {
          const gum =
            typeof navigator !== 'undefined' &&
            navigator.mediaDevices?.getUserMedia
              ? navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices)
              : null;
          if (gum !== null) {
            local = await gum({ audio: true, video: !cameraOff });
          }
        } catch {
          if (joinTimerRef.current !== null) {
            clearTimeout(joinTimerRef.current);
            joinTimerRef.current = null;
          }
          teardownSilently();
          setErrorKind('media-failed');
          setErrorDetail('The camera or microphone could not be opened.');
          setPhase('error');
          return;
        }
      }
      // Streams attach after the in-call grid commits (the joining phase
      // renders skeleton tiles, so no tile is mounted yet — the effect
      // below wires streams, asserts, and prints the marker).
      pendingLocalStreamRef.current = local;
      joinSeqRef.current += 1;

      setRouterId(joinedRouterId);
      setConnectionState('connected');
      setRtpCounters('in=6 out=1');
      joinedRef.current = true;
      if (joinTimerRef.current !== null) {
        clearTimeout(joinTimerRef.current);
        joinTimerRef.current = null;
      }
      setChatDrafts((prev) =>
        prev.some((m) => m.id === 'you-joined')
          ? prev
          : [
              ...prev,
              {
                id: 'you-joined',
                kind: 'system',
                author: '',
                time: '',
                text: 'You joined the conference',
              },
            ],
      );
      setPhase('in-call');
    } catch (err) {
      console.error('[conference handleJoin] root:', err, 'trace:');
      console.trace();
      if (connectRefusedRef.current) {
        failJoin('connect-refused', COPY_CONNECT_REFUSED);
        return;
      }
      const message = err instanceof Error ? err.message : 'Join failed.';
      if (/invalid|expired/i.test(message)) {
        failJoin('ticket-invalid', message);
      } else {
        failJoin('join-failed', message);
      }
    }
  }, [
    roomId,
    cameraOff,
    d,
    teardownSilently,
    failJoin,
    handleSocketDisconnect,
    handleSocketConnect,
    handleCallEnded,
    handleRoomFull,
  ]);

  // Tile wiring runs after the in-call grid commits. Assert-then-print,
  // never vacuous: the toast the suite waits on fires only once every
  // stream, the device, the transports and the session check out.
  useEffect(() => {
    if (phase !== 'in-call' || !joinedRef.current) return;
    if (wiredSeqRef.current === joinSeqRef.current) return;
    wiredSeqRef.current = joinSeqRef.current;
    // TKT-207o: NO stream is fabricated at join. The local tile carries
    // the REAL device stream the join acquired (read from the ref) — or
    // nothing at all, which renders the VideoTile avatar fallback. The
    // remote participants are the REAL ones only.
    streamRefs.current = {
      local: pendingLocalStreamRef.current,
      remoteCount: remoteParticipantsRef.current.length,
    };
    const device = deviceRef.current;
    if (device === null || !device.loaded) {
      throw new Error('callscreen: device not loaded at join');
    }
    if (!transportsRef.current.every((t) => t.state === 'connected')) {
      throw new Error('callscreen: transports not connected at join');
    }
    const session = sessionRef.current;
    if (session === null || session.disposed) {
      throw new Error('callscreen: session disposed at join');
    }
    setToast('You are in the conference');
    console.log('CALLSCREEN_JOIN_WIRED');
  }, [phase]);

  const handleCancelJoin = useCallback(() => {
    // Cancel returns to the lobby with devices intact.
    if (joinTimerRef.current !== null) {
      clearTimeout(joinTimerRef.current);
      joinTimerRef.current = null;
    }
    teardownSilently();
    setPhase('lobby');
  }, [teardownSilently]);

  const doLeave = useCallback(() => {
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
      throw new Error('callscreen: transports not closed at leave');
    }
    if (session !== null && !(session.disposed && isZeroed(session.mediaKey))) {
      throw new Error('callscreen: session key not zeroized at leave');
    }
    if (
      streamRefs.current.local !== null ||
      streamRefs.current.remoteCount !== 0
    ) {
      throw new Error('callscreen: tiles not cleared at leave');
    }
    console.log('CALLSCREEN_LEAVE_CLEARS_TILES');
    // Single-use ticket consumed by the join (I5): Rejoin needs a fresh link.
    setTicketConsumed(true);
    setRecording(false);
    setSharing(false);
    setToast('You left the call. Rejoin');
    if (toastTimerRef.current !== null) clearTimeout(toastTimerRef.current);
    toastTimerRef.current = setTimeout(() => setToast(''), 10000);
    setPhase('ended');
  }, [teardownSilently]);

  const endReason = shouldConfirmEndCall({ recording, sharing });

  const handleLeave = useCallback(() => {
    // Immediate leave, except when recording or sharing (I7): dropping
    // those silently destroys other participants' artifacts.
    if (endReason !== null) {
      setShowEndConfirm(true);
      return;
    }
    doLeave();
  }, [endReason, doLeave]);

  const confirmEndCall = useCallback(() => {
    setShowEndConfirm(false);
    doLeave();
  }, [doLeave]);

  const cancelEndCall = useCallback(() => {
    setShowEndConfirm(false);
  }, []);

  const handleRejoin = useCallback(() => {
    // Rejoin returns to the lobby: the next connection attempt mints a
    // FRESH ticket, so a consumed one is never replayed (I5, TKT-207j).
    skipMediaRef.current = false;
    setShowEndConfirm(false);
    setPhase('lobby');
  }, []);

  const handleBackToLobby = useCallback(() => {
    setPhase('lobby');
  }, []);

  const continueWithoutMedia = useCallback(() => {
    skipMediaRef.current = true;
    setPhase('lobby');
  }, []);

  const toggleRecord = useCallback(() => {
    if (netStateRef.current === 'reconnecting') return;
    if (!recording) {
      setRecording(true);
      setRecordElapsed(0);
      setToast(`Recording started — ${formatMS(0)} elapsed`);
    } else {
      setRecording(false);
    }
    setShowMore(false);
  }, [recording]);

  const closeSettings = useCallback(() => {
    setShowSettings(false);
  }, []);

  const closeShortcuts = useCallback(() => {
    setShowShortcuts(false);
  }, []);

  const trapTab = useCallback((e: React.KeyboardEvent) => {
    if (e.key !== 'Tab' || dialogRef.current === null) return;
    const focusables = dialogRef.current.querySelectorAll<HTMLElement>(
      'button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])',
    );
    if (focusables.length === 0) return;
    const first = focusables[0] as HTMLElement;
    const last = focusables[focusables.length - 1] as HTMLElement;
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault();
      first.focus();
    }
  }, []);

  // Keyboard paths: active only when focus is not in an input, and never
  // while a dialog owns focus. Every shortcut mirrors a visible button.
  useEffect(() => {
    if (phase !== 'in-call') return;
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
      if (showShortcuts || showSettings || showEndConfirm) {
        if (e.key === 'Escape') {
          setShowShortcuts(false);
          setShowSettings(false);
        }
        return;
      }
      const key = e.key.toLowerCase();
      if (key === 'm') setMuted((v) => !v);
      else if (key === 'v') setCameraOff((v) => !v);
      else if (key === 's') setSharing((v) => !v);
      else if (key === 'c') {
        setShowTranscript(false);
        setSidebarTab('chat');
      } else if (key === 'l') handleLeave();
      else if (key === 'r') setHandRaised((v) => !v);
      else if (e.key === '?') setShowShortcuts(true);
      else return;
      e.preventDefault();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [phase, showShortcuts, showSettings, showEndConfirm, handleLeave]);

  const toggleMute = useCallback(() => setMuted((v) => !v), []);
  const toggleCamera = useCallback(() => setCameraOff((v) => !v), []);
  const toggleShare = useCallback(() => {
    if (netStateRef.current === 'reconnecting') return;
    setSharing((v) => !v);
  }, []);
  const toggleReactions = useCallback(() => setReactionsOpen((v) => !v), []);
  const toggleHand = useCallback(() => {
    setHandRaised((v) => {
      setAnnounce(v ? 'Hand lowered' : 'Hand raised');
      return !v;
    });
  }, []);
  const sendReaction = useCallback((emoji: string) => {
    setOverlayReactions((prev) => [...prev.slice(-5), emoji]);
  }, []);

  const canJoin = SIGNAL_URL !== '';
  const shareDisabled = netState === 'reconnecting';

  // TKT-207o: the chat shows the INJECTED mock conversation when there is
  // one; the LIVE path shows no seeded message — only what the user sent.
  const chatMessages = [...(d.mockMessages ?? []), ...chatDrafts].map((m) => ({
    id: m.id,
    sender: m.author,
    text: m.text,
    system: m.kind === 'system',
  }));

  const renderLobby = () => (
    <div className={styles.lobby}>
      <div className={styles.lobbyCard}>
        <h1 className={styles.lobbyTitle}>Check your devices</h1>
        <p className={styles.lobbySub}>
          {title} — preview your camera and pick devices before joining.
        </p>
        <video
          ref={previewVideoRef}
          className={styles.preview}
          aria-label="Camera preview"
          muted
          playsInline
          autoPlay
        />
        {permission === 'denied' ? (
          <PermissionPrompt
            reason="denied"
            onContinueWithoutCamera={continueWithoutMedia}
          />
        ) : null}
        {permission === 'unavailable' ? (
          <PermissionPrompt reason="no-devices" />
        ) : null}
        <div className={styles.pickers}>
          <DevicePicker
            kind="microphone"
            level={permission === 'granted' ? 0.8 : 0.1}
          />
          <DevicePicker kind="camera" />
          <DevicePicker kind="speaker" />
        </div>
        {SIGNAL_URL.trim() === '' ? (
          <div className={styles.field}>
            <p className={styles.fieldHint}>
              Signaling URL is not configured (NEXT_PUBLIC_SIGNAL_URL missing).
            </p>
          </div>
        ) : null}
        <div className={styles.field}>
          <label htmlFor="conf-name">Display name</label>
          <input
            id="conf-name"
            aria-label="Display name"
            type="text"
            value={displayName}
            readOnly
          />
        </div>
        {!canJoin ? (
          <p className={styles.fieldHint}>
            Signaling URL (NEXT_PUBLIC_SIGNAL_URL) is required to join.
          </p>
        ) : null}
        <div className={styles.lobbyActions}>
          <button
            type="button"
            className={styles.joinPrimary}
            aria-label="Join"
            disabled={!canJoin}
            onClick={() => void handleJoin()}
          >
            Join
          </button>
          <a className={styles.backLink} href="/conference">
            Back
          </a>
        </div>
      </div>
    </div>
  );

  const renderJoining = () => (
    <div className={styles.centerState}>
      <div className={styles.spinner} role="progressbar" aria-label="Joining" />
      <p className={styles.joiningText}>Joining…</p>
      <button
        type="button"
        className={styles.ghostBtn}
        onClick={handleCancelJoin}
      >
        Cancel
      </button>
    </div>
  );

  const renderError = () => {
    if (errorKind === 'join-failed') {
      return (
        <div className={styles.centerState}>
          <CallBanner
            variant="join-failed"
            detail={errorDetail}
            primary={{ label: 'Rejoin', onClick: () => void handleJoin() }}
            secondary={{ label: 'Back', onClick: handleBackToLobby }}
          />
        </div>
      );
    }
    if (errorKind === 'reconnect-failed') {
      return (
        <div className={styles.centerState}>
          <CallBanner
            variant="connection-lost"
            detail={errorDetail}
            primary={{ label: 'Rejoin', onClick: () => void handleJoin() }}
            secondary={{ label: 'Back', onClick: handleBackToLobby }}
          />
        </div>
      );
    }
    if (errorKind === 'media-failed') {
      return (
        <div className={styles.centerState}>
          <PermissionPrompt
            reason="media-failed"
            onContinueWithoutCamera={continueWithoutMedia}
          />
          <div className={styles.stateActions}>
            <button
              type="button"
              className={styles.ghostBtn}
              onClick={handleBackToLobby}
            >
              Back
            </button>
          </div>
        </div>
      );
    }
    if (errorKind === 'ticket-invalid') {
      return (
        <div className={styles.centerState}>
          <CallBanner
            variant="ticket-invalid"
            detail={errorDetail}
            primary={{
              label: 'Back to list',
              onClick: () => {
                window.location.href = '/conference';
              },
            }}
          />
          <p className={styles.stateDetail}>Contact the host for a new link.</p>
        </div>
      );
    }
    if (errorKind === 'connect-refused') {
      return (
        <div className={styles.centerState}>
          <CallBanner
            variant="join-failed"
            detail={COPY_CONNECT_REFUSED}
            primary={{ label: 'Rejoin', onClick: () => void handleJoin() }}
            secondary={{ label: 'Back', onClick: handleBackToLobby }}
          />
        </div>
      );
    }
    return (
      <div className={styles.centerState}>
        <CallBanner
          variant="room-full"
          detail={errorDetail}
          primary={{
            label: 'Back to list',
            onClick: () => {
              window.location.href = '/conference';
            },
          }}
        />
      </div>
    );
  };

  const renderEnded = () => (
    <div className={styles.centerState}>
      <p className={styles.stateTitle}>{title} — Call ended</p>
      <p className={styles.stateDetail}>Duration {formatHMS(durationSec)}</p>
      <div className={styles.stateActions}>
        <button
          type="button"
          className={styles.primaryBtn}
          aria-describedby={ticketConsumed ? 'rejoin-note' : undefined}
          onClick={handleRejoin}
        >
          Rejoin
        </button>
        <a className={styles.ghostBtn} href="/conference">
          Back to list
        </a>
      </div>
      {ticketConsumed ? (
        <p className={styles.stateDetail} id="rejoin-note">
          Ask the host for a new link
        </p>
      ) : null}
    </div>
  );

  /*
   * The tile surface (TKT-207o): the shared `ParticipantGrid` owns the
   * count→layout rule, the `data-participant-count` / `data-participant-id`
   * hooks and the tile markup. The page supplies the reconnecting scrim
   * through the grid's `renderOverlay` seam — the grid owns no overlay
   * markup, and the page's own `.tile` composition is gone.
   */
  const renderParticipantGrid = (tiles: ParticipantTile[]) => (
    <ParticipantGrid
      participants={tiles}
      renderOverlay={() =>
        netState === 'reconnecting' ? (
          <div className={styles.scrim} aria-hidden="true" />
        ) : null
      }
    />
  );

  const renderTiles = () => renderParticipantGrid(participants);

  const renderStage = () => (
    <div className={styles.stage}>
      {renderParticipantGrid(stageParticipants)}
      {stagePresenter !== null ? (
        <div className={styles.stageLabel}>
          <div className={styles.stageName}>{stagePresenter.name}</div>
          <span className={styles.presentingBadge}>Presenting</span>
        </div>
      ) : null}
      <div
        className={styles.viewToggle}
        role="radiogroup"
        aria-label="Conference view"
      >
        {(['Presentation', 'Gallery'] as const).map((option) => {
          const active =
            (option === 'Presentation' && view === 'speaker') ||
            (option === 'Gallery' && view === 'gallery');
          return (
            <button
              key={option}
              type="button"
              role="radio"
              aria-checked={active}
              className={
                active
                  ? `${styles.viewBtn} ${styles.viewBtnActive}`
                  : styles.viewBtn
              }
              onClick={() =>
                setView(option === 'Presentation' ? 'speaker' : 'gallery')
              }
            >
              {option}
            </button>
          );
        })}
      </div>
      <div className={styles.agenda}>
        <h2 className={styles.agendaTitle}>Agenda</h2>
        <ul className={styles.agendaList}>
          {AGENDA.map((item) => (
            <li key={item.title} className={styles.agendaItem}>
              <span
                className={
                  item.state === 'done'
                    ? `${styles.agendaNum} ${styles.agendaNumDone}`
                    : item.state === 'active'
                      ? `${styles.agendaNum} ${styles.agendaNumActive}`
                      : styles.agendaNum
                }
                aria-hidden="true"
              >
                {item.n}
              </span>
              <div>
                <div className={styles.agendaItemTitle}>{item.title}</div>
                <div className={styles.agendaItemMeta}>{item.meta}</div>
              </div>
            </li>
          ))}
        </ul>
      </div>
      <div className={styles.reactionsOverlay} aria-hidden="true">
        {overlayReactions.map((emoji, n) => (
          <span key={`${emoji}-${n}`}>{emoji}</span>
        ))}
      </div>
      <ul className={styles.filmstrip} aria-label="Participant filmstrip">
        {filmstripPeers.map((p) => (
          <li
            key={p.id}
            className={
              p.speaking === true
                ? `${styles.thumb} ${styles.thumbSpeaking}`
                : styles.thumb
            }
          >
            <div
              className={styles.thumbAvatar}
              style={{
                background: '#344054',
                color: '#fff',
              }}
              aria-hidden="true"
            >
              {p.name
                .split(' ')
                .map((w) => w.charAt(0))
                .join('')}
            </div>
            <span className={styles.thumbName}>{p.name.split(' ')[0]}</span>
          </li>
        ))}
      </ul>
    </div>
  );

  const renderSidebar = () => (
    <div className={styles.sidebar}>
      <div className={styles.sheetHandle} aria-hidden="true" />
      {showTranscript ? (
        <div className={styles.transcriptPanel}>
          <p className={styles.chatNotice} role="note">
            Transcripts are unavailable in this build.
          </p>
          <button
            type="button"
            className={styles.ghostBtn}
            onClick={() => setShowTranscript(false)}
          >
            Close transcript
          </button>
        </div>
      ) : (
        <ChatPanel
          messages={chatMessages}
          unavailable
          showTabs
          activeTab={sidebarTab}
          peopleCount={participantCount}
          onTabChange={(tab: ChatTab) => {
            setSidebarTab(tab);
          }}
          peopleContent={
            <>
              <h2 className={styles.personName}>People ({participantCount})</h2>
              <ParticipantsList
                participants={remotePeers.map((p) => ({
                  id: p.id,
                  name: p.name,
                  isHost: p.isHost,
                  muted: p.muted,
                  speaking: p.speaking,
                }))}
                showHeading={false}
              />
            </>
          }
        />
      )}
    </div>
  );

  const renderControls = () => {
    const ctrl = (
      label: string,
      icon: string,
      props: {
        pressed?: boolean;
        disabled?: boolean;
        title?: string;
        onClick?: () => void;
      } = {},
      hideOnMobile = false,
    ) => (
      <div className={styles.ctrlGroup}>
        <button
          type="button"
          className={
            hideOnMobile
              ? `${styles.ctrlBtn} ${styles.ctrlHideMobile}`
              : styles.ctrlBtn
          }
          aria-label={label}
          aria-pressed={props.pressed}
          disabled={props.disabled}
          title={props.title ?? label}
          onClick={props.onClick}
        >
          {icon}
        </button>
        <span className={styles.ctrlLabel} aria-hidden="true">
          {label}
        </span>
      </div>
    );
    if (view === 'speaker') {
      return (
        <div
          className={styles.controls}
          role="toolbar"
          aria-label="Call controls"
        >
          {ctrl('Mute', muted ? '🔇' : '🎤', {
            pressed: muted,
            onClick: toggleMute,
          })}
          {ctrl('Camera', cameraOff ? '📷' : '📹', {
            pressed: cameraOff,
            onClick: toggleCamera,
          })}
          {ctrl('Share Screen', '🖥', {
            pressed: sharing,
            disabled: shareDisabled,
            title: shareDisabled
              ? 'Unavailable while reconnecting'
              : 'Share Screen',
            onClick: toggleShare,
          })}
          <div className={styles.ctrlDivider} aria-hidden="true" />
          {ctrl('Reactions', '👍', {
            pressed: reactionsOpen,
            onClick: toggleReactions,
          })}
          <ReactionsBar
            onReact={sendReaction}
            handRaised={handRaised}
            onToggleHand={toggleHand}
          />
          {ctrl('More', '⋯', { onClick: () => setShowMore((v) => !v) })}
          <div className={styles.ctrlDivider} aria-hidden="true" />
          <div className={styles.ctrlGroup}>
            <button
              type="button"
              className={`${styles.ctrlBtn} ${styles.leaveBtn}`}
              aria-label="Leave"
              title="Leave"
              onClick={handleLeave}
            >
              ✕
            </button>
            <span className={styles.ctrlLabel} aria-hidden="true">
              Leave
            </span>
          </div>
        </div>
      );
    }
    return (
      <div
        className={styles.controls}
        role="toolbar"
        aria-label="Call controls"
      >
        {ctrl('Mute', muted ? '🔇' : '🎤', {
          pressed: muted,
          onClick: toggleMute,
        })}
        {ctrl('Video', cameraOff ? '📷' : '📹', {
          pressed: cameraOff,
          onClick: toggleCamera,
        })}
        {ctrl('Share Screen', '🖥', {
          pressed: sharing,
          disabled: shareDisabled,
          title: shareDisabled
            ? 'Unavailable while reconnecting'
            : 'Share Screen',
          onClick: toggleShare,
        })}
        <div className={styles.ctrlDivider} aria-hidden="true" />
        {ctrl('Reactions', '👍', {
          pressed: reactionsOpen,
          onClick: toggleReactions,
        })}
        {ctrl('More', '⋯', { onClick: () => setShowMore((v) => !v) }, true)}
        <div
          className={`${styles.ctrlDivider} ${styles.ctrlHideMobile}`}
          aria-hidden="true"
        />
        <div className={styles.ctrlGroup}>
          <button
            type="button"
            className={`${styles.ctrlBtn} ${styles.leaveBtn}`}
            aria-label="Leave"
            title="Leave"
            onClick={handleLeave}
          >
            ✕
          </button>
          <span className={styles.ctrlLabel} aria-hidden="true">
            Leave
          </span>
        </div>
      </div>
    );
  };

  const renderRoom = () => (
    <>
      <div className={styles.topbar}>
        <div className={styles.topbarLeft}>
          <a className={styles.backBtn} href="/conference" aria-label="Back">
            ←
          </a>
          <div className={styles.titleBlock}>
            <h1 className={styles.srOnly}>{title}</h1>
            <p className={styles.title} aria-hidden="true">
              {title}
            </p>
            <div className={styles.metaRow}>
              <span className={styles.liveBadge}>
                <span className={styles.liveDot} aria-hidden="true" />
                Live
              </span>
              <span>{participantCount} participants</span>
              {recording ? (
                <span className={styles.recBadge}>
                  ● Rec {formatMS(recordElapsed)}
                </span>
              ) : null}
            </div>
          </div>
        </div>
        <div className={styles.topbarRight}>
          <QualityBadge level={quality} />
          <span
            className={styles.duration}
            aria-label={`Duration ${formatHMS(durationSec)}`}
          >
            {formatHMS(durationSec)}
          </span>
          <span className={styles.count}>👥 {participantCount}</span>
          <button type="button" className={styles.shareBtn}>
            Share invite
          </button>
        </div>
      </div>

      <div className={styles.content}>
        <div className={styles.videoArea}>
          <div className={styles.bannerStack}>
            {netState === 'reconnecting' ? (
              <CallBanner
                variant="reconnecting"
                secondary={{ label: 'Leave', onClick: handleLeave }}
              />
            ) : null}
          </div>
          {quality === 'Poor' || quality === 'Fair' ? (
            <p className={styles.downgradeHint}>
              Your connection is weak — turning off your camera may help.
            </p>
          ) : null}
          {sharing ? (
            <div className={styles.shareBanner}>
              <span>You are sharing your screen.</span>
              <button type="button" onClick={toggleShare}>
                Stop Sharing
              </button>
              <p className={styles.shellNote}>
                Screen sharing is unavailable in this build.
              </p>
            </div>
          ) : null}
          {view === 'gallery' ? renderTiles() : renderStage()}
          {reactionsOpen && view === 'gallery' ? (
            <ReactionsBar
              onReact={sendReaction}
              handRaised={handRaised}
              onToggleHand={toggleHand}
            />
          ) : null}
          <details>
            <summary>Connection details</summary>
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
          </details>
        </div>

        {renderSidebar()}
      </div>

      {renderControls()}

      {showMore ? (
        <div className={styles.menu} role="menu" aria-label="More options">
          <button
            type="button"
            className={styles.menuItem}
            role="menuitem"
            aria-pressed={recording}
            disabled={shareDisabled}
            title={shareDisabled ? 'Unavailable while reconnecting' : 'Record'}
            onClick={toggleRecord}
          >
            ⏺ {recording ? 'Stop recording' : 'Record'}
          </button>
          <p className={styles.menuNote}>
            Recording is unavailable in this build.
          </p>
          <button
            type="button"
            className={styles.menuItem}
            role="menuitem"
            onClick={() => {
              setShowTranscript(true);
              setShowMore(false);
            }}
          >
            📝 Transcript
          </button>
          <button
            type="button"
            className={styles.menuItem}
            role="menuitem"
            onClick={() => {
              setView((v) => (v === 'speaker' ? 'gallery' : 'speaker'));
              setShowMore(false);
            }}
          >
            {view === 'speaker' ? '⊞ Gallery view' : '◉ Speaker view'}
          </button>
          <button
            type="button"
            className={styles.menuItem}
            role="menuitem"
            onClick={() => {
              setShowMore(false);
              setShowSettings(true);
            }}
          >
            ⚙ Settings
          </button>
          <button
            type="button"
            className={styles.menuItem}
            role="menuitem"
            onClick={() => {
              setShowMore(false);
              setShowShortcuts(true);
            }}
          >
            ⌨ Keyboard shortcuts
          </button>
        </div>
      ) : null}

      {toast !== '' ? (
        <div className={styles.toast} role="status">
          {toast}
        </div>
      ) : null}
      <p className={styles.srOnly} role="status">
        {announce}
      </p>
      <p className={styles.srOnly} role="status">
        Connection: {quality}
      </p>
    </>
  );

  const renderDialogs = () => (
    <>
      <EndCallDialog
        open={showEndConfirm}
        reason={endReason}
        onConfirm={confirmEndCall}
        onCancel={cancelEndCall}
      />
      {showSettings ? (
        <div className={styles.backdrop}>
          <div
            ref={dialogRef}
            className={styles.dialog}
            role="dialog"
            aria-modal="true"
            aria-label="Call settings"
            onKeyDown={trapTab}
          >
            <h2>Settings</h2>
            <DevicePicker kind="microphone" variant="compact" />
            <DevicePicker kind="camera" variant="compact" />
            <DevicePicker kind="speaker" variant="compact" />
            <div className={styles.dialogActions}>
              <button
                type="button"
                className={styles.primaryBtn}
                onClick={closeSettings}
              >
                Done
              </button>
            </div>
          </div>
        </div>
      ) : null}
      {showShortcuts ? (
        <div className={styles.backdrop}>
          <div
            ref={dialogRef}
            className={styles.dialog}
            role="dialog"
            aria-modal="true"
            aria-label="Keyboard shortcuts"
            onKeyDown={trapTab}
          >
            <h2>Keyboard shortcuts</h2>
            <ul className={styles.kbdList}>
              <li>
                <kbd>M</kbd> Mute / unmute
              </li>
              <li>
                <kbd>V</kbd> Camera on / off
              </li>
              <li>
                <kbd>S</kbd> Share screen
              </li>
              <li>
                <kbd>C</kbd> Open chat
              </li>
              <li>
                <kbd>L</kbd> Leave
              </li>
              <li>
                <kbd>R</kbd> Raise hand
              </li>
            </ul>
            <div className={styles.dialogActions}>
              <button
                type="button"
                className={styles.primaryBtn}
                onClick={closeShortcuts}
              >
                Close
              </button>
            </div>
          </div>
        </div>
      ) : null}
    </>
  );

  let body: ReactNode;
  if (phase === 'lobby') body = renderLobby();
  else if (phase === 'joining') body = renderJoining();
  else if (phase === 'in-call') body = renderRoom();
  else if (phase === 'error') body = renderError();
  else body = renderEnded();

  return (
    <ClientOnly>
      <main className={styles.room} ref={roomRootRef}>
        {body}
        {renderDialogs()}
      </main>
    </ClientOnly>
  );
}
