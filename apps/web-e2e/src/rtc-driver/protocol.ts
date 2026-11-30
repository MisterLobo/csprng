/**
 * Shared loop-driver protocol (TKT-207g, 2026-10-16).
 *
 * Types shared by the page-side peer driver (`peer-driver.ts`, bundled into
 * the browser by `loop-harness.ts`) and the Node-side specs. This file must
 * stay free of `window`/`document` references — it loads in both runtimes.
 *
 * Wire-contract sources (read, never restated as new truth):
 * - join/leave/clientmessage shapes: TKT-207c `## Implementation details`
 *   (join ack carries `router_id`, TURN credentials, per-peer transports,
 *   `rtp_capabilities`; `clientmessage` dispatches the tagged
 *   `ClientMessage` enum; leave disposes transports then destroys the room
 *   on last peer) as served by `apps/signal/src/rtc/signaling/endpoint.rs`
 *   (`ServerMessage` serde `type` tag, `ClientMessage` serde `action` tag,
 *   both `snake_case`).
 * - TURN username grammar + HMAC algorithm + TTL/skew: TKT-207a
 *   `TURN-LIFECYCLE` rows (consumed, never re-derived here).
 */

/** Exact stdout markers the specs print (and assert) per the AC bars. */
export const MARK_TWO_PEERS_ONE_ROUTER = 'RTC_SESSION_TWO_PEERS_ONE_ROUTER';
export const MARK_RTP_COUNTERS_NONZERO_BOTH_PEERS =
  'RTC_SESSION_RTP_COUNTERS_NONZERO_BOTH_PEERS';
export const MARK_TEARDOWN_REJOIN_NEW_ROUTER =
  'RTC_SESSION_TEARDOWN_REJOIN_NEW_ROUTER';
export const MARK_TEARDOWN_FRESH_MINT_ON_REJOIN =
  'RTC_SESSION_TEARDOWN_FRESH_MINT_ON_REJOIN';
export const MARK_TEARDOWN_NO_ORPHANED_WORKER =
  'RTC_SESSION_TEARDOWN_NO_ORPHANED_WORKER';
export const MARK_RELAY_PAIR_TYPE_RELAY_BOTH_PEERS =
  'RTC_RELAY_PAIR_TYPE_RELAY_BOTH_PEERS';
export const MARK_RELAY_RTP_COUNTERS_NONZERO_BOTH_PEERS =
  'RTC_RELAY_RTP_COUNTERS_NONZERO_BOTH_PEERS';

/** Page-side driver entry points exposed on `window.__rtcLoopDriver`. */
export const DRIVER_GLOBAL = '__rtcLoopDriver';

/** One peer's run arguments (structured-clone safe — no functions). */
export interface PeerBootArgs {
  /** Live venue signaling ingress (207f; cookie affinity applies). */
  signalUrl: string;
  /** Core-issued single-use join ticket (in `auth`, never a URL). */
  ticket: string;
  /** Venue coturn URLs for the peer's ICE servers (207f manifests). */
  turnUrls: string[];
  /** `all` for the direct loop, `relay` for the relay-only loop (AC5). */
  iceTransportPolicy: 'all' | 'relay';
  /** Harness-mediated ephemeral outbound media key, base64 (32 B). */
  e2eeSendKeyB64: string;
  /** Harness-mediated remote peer's outbound media key, base64 (32 B). */
  e2eeRecvKeyB64: string;
  /** Per-operation deadline in ms (fail-closed, never hangs). */
  opTimeoutMs: number;
  /** Human label for diagnostics (`peer-a` / `peer-b`; no secrets). */
  label: string;
}

/** Second-phase arguments: consume the remote peer's producer. */
export interface PeerConsumeArgs {
  /** Producer id the remote peer published (harness-mediated). */
  remoteProducerId: string;
  /** Per-operation deadline in ms. */
  opTimeoutMs: number;
}

/** What `bootAndProduce` returns (asserted + partially printed spec-side). */
export interface BootReport {
  routerId: string;
  /** True when the TURN credential fields are present and non-empty. */
  turnCredentialPresent: boolean;
  /** Stable digest of the TURN credential for re-mint comparison. */
  turnCredentialDigest: string;
  producerId: string;
  /** In-page E2EE probe: sealed body differs from plaintext and re-opens. */
  e2eeProbeCiphertext: boolean;
}

/** What `consumeAndVerifyMedia` returns (asserted spec-side). */
export interface MediaReport {
  outboundBytesSent: number;
  inboundBytesReceived: number;
  /** Selected send-side ICE pair local candidate type (e.g. `relay`). */
  selectedLocalCandidateType: string;
  /** Selected send-side ICE pair remote candidate type. */
  selectedRemoteCandidateType: string;
}

/** What `leaveAndDispose` returns (asserted spec-side). */
export interface LeaveReport {
  revoked: boolean;
  remaining: number;
  transportsDisposed: number;
}

/** Per-transport wire params as served on the join ack (207c). */
export interface TransportParamsWire {
  transport_id: string;
  ice_parameters: unknown;
  ice_candidates: unknown;
  dtls_parameters: unknown;
}

/** Page-side driver surface (implemented by `peer-driver.ts` in-page). */
export interface LoopDriverApi {
  bootAndProduce: (args: PeerBootArgs) => Promise<BootReport>;
  consumeAndVerifyMedia: (args: PeerConsumeArgs) => Promise<MediaReport>;
  leaveAndDispose: (opTimeoutMs: number) => Promise<LeaveReport>;
}

declare global {
  interface Window {
    __rtcLoopDriver: LoopDriverApi;
  }
}
