//! Signal DH transport — ticket-channel carriage plus resync (TKT-248c).
//!
//! Server side of the ADR-033 Amendment 1 channel pin: every DR handshake
//! payload (DH pubs, `sign_pub`, nonces, timestamps, signatures, resync
//! signals) travels the authenticated room-ticket channel and never an SCTP
//! data channel; reconnect emits an epoch-0 resync carrying the fresh DH pub;
//! room tickets validate against the full claim set; retry exhaustion tears
//! the session down with no half-open remainder.
//!
//! This module is intentionally hermetic: it models the route-layer carriage,
//! ticket store, and session table as in-memory doubles so the TKT-248c
//! suites (`rtc_dh_transport`, `rtc_dh_resync`, `rtc_dh_ticket`,
//! `rtc_dh_retry`) prove the behavior without live infra. It does NOT touch
//! the `app.rs after_routes` seam — the real wiring lands with TKT-207c and
//! reconciles here at TKT-248d. No real cryptography is performed: payloads
//! are opaque byte arrays and ticket MACs use HMAC-SHA256 only as a
//! tamper-evidence seal on the test doubles.

use std::collections::HashMap;
use std::fmt;

use hmac::{Hmac, Mac};
use serde::{Deserialize, Serialize};
use sha2::Sha256;
use zeroize::Zeroizing;

type HmacSha256 = Hmac<Sha256>;

/// Envelope tag length (HMAC-SHA256).
const TAG_LEN: usize = 32;
/// Audience every room ticket must carry (`webrtc-sfu.md:282` ticket path).
pub const TICKET_AUDIENCE: &str = "csprng-room";
/// Retry budget pin (ADR-033 Amendment 1: 5 retries, then terminate).
pub const MAX_HANDSHAKE_RETRIES: u32 = 5;
/// Backoff schedule pin: 1s, 2s, 4s, 8s, 16s, capped at 32s.
pub const RETRY_BACKOFF_SECS: [u64; 5] = [1, 2, 4, 8, 16];
/// Backoff cap pin.
pub const RETRY_BACKOFF_CAP_SECS: u64 = 32;

// ---------------------------------------------------------------------------
// AC1 — ticket-channel carriage with SCTP refusal
// ---------------------------------------------------------------------------

/// DH handshake payload carried over signaling (double: opaque bytes).
///
/// Shape mirrors the ADR-033 Amendment 1 exchange payload
/// (`dh_pub || sign_pub || nonce || timestamp || signature`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DhHandshakePayload {
    pub dh_pub: [u8; 32],
    pub sign_pub: [u8; 32],
    pub nonce: [u8; 16],
    pub timestamp_ms: u64,
    pub signature: [u8; 64],
}

impl DhHandshakePayload {
    /// Deterministic fixture payload (test double — no key material).
    pub fn fixture(seed: u8) -> Self {
        Self {
            dh_pub: [seed; 32],
            sign_pub: [seed ^ 0xA5; 32],
            nonce: [seed ^ 0x5A; 16],
            timestamp_ms: 1_700_000_000_000 + u64::from(seed),
            signature: [seed ^ 0x3C; 64],
        }
    }
}

/// Signaling path a payload is offered to.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Channel {
    /// Authenticated room-ticket channel (`webrtc-sfu.md:282`) — allowed.
    Ticket,
    /// SCTP data channel — DH carriage refused here, always.
    SctpData,
}

/// Carriage refusal: the single SCTP error for this module.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum TransportError {
    /// DH material offered to an SCTP data channel: refused, zero bytes out.
    SctpDhRefused,
}

impl fmt::Display for TransportError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            TransportError::SctpDhRefused => {
                write!(f, "DH carriage over SCTP data channel refused")
            }
        }
    }
}

impl std::error::Error for TransportError {}

/// Route-layer carriage double: relays ticket-channel payloads, refuses SCTP.
#[derive(Debug, Default)]
pub struct TicketChannelRelay {
    forwarded: Vec<DhHandshakePayload>,
    sctp_bytes_forwarded: u64,
}

impl TicketChannelRelay {
    pub fn new() -> Self {
        Self::default()
    }

    /// Offer a payload to a channel. Ticket → relayed; SCTP → refused with
    /// no bytes forwarded.
    pub fn send(
        &mut self,
        channel: Channel,
        payload: DhHandshakePayload,
    ) -> Result<(), TransportError> {
        match channel {
            Channel::Ticket => {
                self.forwarded.push(payload);
                Ok(())
            }
            Channel::SctpData => Err(TransportError::SctpDhRefused),
        }
    }

    /// Payloads relayed over the ticket channel.
    pub fn forwarded(&self) -> &[DhHandshakePayload] {
        &self.forwarded
    }

    /// Bytes forwarded over SCTP — pinned at zero by the refusal above.
    pub fn sctp_bytes_forwarded(&self) -> u64 {
        self.sctp_bytes_forwarded
    }
}

// ---------------------------------------------------------------------------
// AC3 — ticket claim set (tenant, room, peer, audience, expiry, unique jti)
// ---------------------------------------------------------------------------

/// Room-ticket claim set per `webrtc-sfu.md:282`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct RoomTicketClaims {
    pub tenant: String,
    pub room: String,
    pub peer: String,
    pub aud: String,
    pub iat: u64,
    pub exp: u64,
    pub jti: [u8; 16],
}

/// Every ticket denial maps here — no enumeration oracle.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum TicketError {
    Forged,
    Expired,
    ReplayedJti,
    ClaimMismatch,
}

impl fmt::Display for TicketError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        // Single generic message for all denials.
        let _ = self;
        write!(f, "room ticket invalid")
    }
}

impl std::error::Error for TicketError {}

/// Successful validation: the only path to a room join.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ValidatedJoin {
    pub tenant: String,
    pub room: String,
    pub peer: String,
}

/// Ticket issuer/validator double: HMAC-sealed claims plus a `jti`
/// single-use store with TTL pruning (mirrors the `token.rs` discipline).
pub struct TicketIssuer {
    key: Zeroizing<[u8; 32]>,
    seen_jti: HashMap<[u8; 16], u64>,
}

impl TicketIssuer {
    /// Deterministic issuer for hermetic tests (NOT production keying).
    pub fn fixture() -> Self {
        Self {
            key: Zeroizing::new([0x77; 32]),
            seen_jti: HashMap::new(),
        }
    }

    fn tag(&self, payload: &[u8]) -> Vec<u8> {
        let mut mac =
            HmacSha256::new_from_slice(self.key.as_ref()).expect("HMAC accepts any key length");
        mac.update(payload);
        mac.finalize().into_bytes().to_vec()
    }

    /// Mint a ticket for explicit claims (lets tests build expired /
    /// wrong-audience fixtures under the valid key).
    pub fn issue_claims(&mut self, claims: &RoomTicketClaims) -> Vec<u8> {
        let payload = serde_json::to_vec(claims).expect("claims serialize");
        let tag = self.tag(&payload);
        let mut out = Vec::with_capacity(4 + payload.len() + TAG_LEN);
        out.extend_from_slice(&(payload.len() as u32).to_be_bytes());
        out.extend_from_slice(&payload);
        out.extend_from_slice(&tag);
        out
    }

    /// Mint a well-formed ticket (fresh random `jti`).
    pub fn issue(
        &mut self,
        tenant: &str,
        room: &str,
        peer: &str,
        now: u64,
        ttl_secs: u64,
    ) -> Vec<u8> {
        let mut jti = [0u8; 16];
        rand::RngCore::fill_bytes(&mut rand::rngs::OsRng, &mut jti);
        self.issue_claims(&RoomTicketClaims {
            tenant: tenant.to_string(),
            room: room.to_string(),
            peer: peer.to_string(),
            aud: TICKET_AUDIENCE.to_string(),
            iat: now,
            exp: now.saturating_add(ttl_secs),
            jti,
        })
    }

    /// Validate a ticket: envelope, MAC, claim set, lifetime, `jti`
    /// single-use. Success consumes the `jti` (replay rejected).
    pub fn validate(&mut self, bytes: &[u8], now: u64) -> Result<ValidatedJoin, TicketError> {
        let payload = self.check_envelope(bytes)?;
        let claims: RoomTicketClaims =
            serde_json::from_slice(payload).map_err(|_| TicketError::Forged)?;
        if claims.tenant.is_empty()
            || claims.room.is_empty()
            || claims.peer.is_empty()
            || claims.aud != TICKET_AUDIENCE
        {
            return Err(TicketError::ClaimMismatch);
        }
        if claims.iat > now || now >= claims.exp {
            return Err(TicketError::Expired);
        }
        self.prune(now);
        if self.seen_jti.contains_key(&claims.jti) {
            return Err(TicketError::ReplayedJti);
        }
        self.seen_jti.insert(claims.jti, claims.exp);
        Ok(ValidatedJoin {
            tenant: claims.tenant,
            room: claims.room,
            peer: claims.peer,
        })
    }

    fn check_envelope<'a>(&self, bytes: &'a [u8]) -> Result<&'a [u8], TicketError> {
        if bytes.len() < 4 + TAG_LEN {
            return Err(TicketError::Forged);
        }
        let len = u32::from_be_bytes([bytes[0], bytes[1], bytes[2], bytes[3]]) as usize;
        if bytes.len() != 4 + len + TAG_LEN {
            return Err(TicketError::Forged);
        }
        let payload = &bytes[4..4 + len];
        let tag = &bytes[4 + len..];
        let mut mac =
            HmacSha256::new_from_slice(self.key.as_ref()).expect("HMAC accepts any key length");
        mac.update(payload);
        mac.verify_slice(tag).map_err(|_| TicketError::Forged)?;
        Ok(payload)
    }

    fn prune(&mut self, now: u64) {
        self.seen_jti.retain(|_, exp| *exp > now);
    }
}

/// Room-membership double: joins happen only from a [`ValidatedJoin`], so a
/// rejected ticket can never produce membership.
#[derive(Debug, Default)]
pub struct RoomRegistry {
    members: Vec<(String, String)>,
}

impl RoomRegistry {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn join(&mut self, validated: ValidatedJoin) {
        self.members.push((validated.room, validated.peer));
    }

    pub fn member_count(&self) -> usize {
        self.members.len()
    }
}

// ---------------------------------------------------------------------------
// AC2 — epoch-0 resync on reconnect carrying the fresh DH pub
// ---------------------------------------------------------------------------

/// Reconnection signal: epoch 0 plus the reconnecting peer's fresh DH pub so
/// peers derive the same new chain (ADR-033 Revised D7).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ResyncSignal {
    pub epoch: u64,
    pub dh_pub: [u8; 32],
    pub sign_pub: [u8; 32],
    pub nonce: [u8; 16],
    pub timestamp_ms: u64,
}

/// Per-peer chain cursor (epoch + frame counter).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PeerChain {
    pub epoch: u64,
    pub frame_counter: u64,
    pub peer_dh_pub: Option<[u8; 32]>,
}

impl PeerChain {
    pub fn established(epoch: u64, frame_counter: u64) -> Self {
        Self {
            epoch,
            frame_counter,
            peer_dh_pub: None,
        }
    }

    /// Emit the reconnect resync: always epoch 0, always carrying the fresh
    /// DH pub.
    pub fn emit_resync(
        fresh_dh_pub: [u8; 32],
        sign_pub: [u8; 32],
        nonce: [u8; 16],
        timestamp_ms: u64,
    ) -> ResyncSignal {
        ResyncSignal {
            epoch: 0,
            dh_pub: fresh_dh_pub,
            sign_pub,
            nonce,
            timestamp_ms,
        }
    }

    /// Apply a peer's resync: reset epoch and frame counter to 0 and adopt
    /// the fresh DH pub for the new chain.
    pub fn apply_resync(&mut self, signal: &ResyncSignal) {
        self.epoch = signal.epoch;
        self.frame_counter = 0;
        self.peer_dh_pub = Some(signal.dh_pub);
    }
}

// ---------------------------------------------------------------------------
// AC5 — retry-budget exhaustion terminates with zero half-open state
// ---------------------------------------------------------------------------

/// Backoff for a given consecutive-failure count (1-based): 1s, 2s, 4s, 8s,
/// 16s, capped at 32s.
pub fn backoff_for_attempt(failure_count: u32) -> u64 {
    if failure_count == 0 {
        return 0;
    }
    let idx = (failure_count - 1).min(4) as usize;
    RETRY_BACKOFF_SECS[idx].min(RETRY_BACKOFF_CAP_SECS)
}

/// Handshake session lifecycle on the server-visible side.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SessionState {
    HalfOpen,
    Terminated,
}

/// Outcome of recording one more exchange failure.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RetryOutcome {
    /// Budget remains: wait `wait_secs` then retry.
    Retrying { wait_secs: u64 },
    /// Budget exhausted: session torn down.
    Terminated,
}

/// One handshake session: counts failures against the pinned budget and, on
/// exhaustion, terminates and zeroizes its DH private material.
#[derive(Debug)]
pub struct HandshakeSession {
    state: SessionState,
    failures: u32,
    dh_priv: [u8; 32],
}

impl HandshakeSession {
    pub fn new_half_open(dh_priv_seed: u8) -> Self {
        Self {
            state: SessionState::HalfOpen,
            failures: 0,
            dh_priv: [dh_priv_seed; 32],
        }
    }

    pub fn state(&self) -> SessionState {
        self.state
    }

    pub fn failures(&self) -> u32 {
        self.failures
    }

    /// DH private material: zeroed once terminated.
    pub fn dh_priv(&self) -> &[u8; 32] {
        &self.dh_priv
    }

    pub fn record_failure(&mut self) -> RetryOutcome {
        if self.state == SessionState::Terminated {
            return RetryOutcome::Terminated;
        }
        self.failures += 1;
        if self.failures >= MAX_HANDSHAKE_RETRIES {
            self.state = SessionState::Terminated;
            self.dh_priv = [0u8; 32];
            RetryOutcome::Terminated
        } else {
            RetryOutcome::Retrying {
                wait_secs: backoff_for_attempt(self.failures),
            }
        }
    }
}

/// Server-visible session table: terminated sessions are reaped so no
/// half-open state survives retry exhaustion.
#[derive(Debug, Default)]
pub struct SessionTable {
    sessions: HashMap<String, HandshakeSession>,
}

impl SessionTable {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn insert(&mut self, id: &str, session: HandshakeSession) {
        self.sessions.insert(id.to_string(), session);
    }

    pub fn get_mut(&mut self, id: &str) -> Option<&mut HandshakeSession> {
        self.sessions.get_mut(id)
    }

    /// Reap every terminated session. Returns the number reaped.
    pub fn reap_terminated(&mut self) -> usize {
        let before = self.sessions.len();
        self.sessions
            .retain(|_, s| s.state() != SessionState::Terminated);
        before - self.sessions.len()
    }

    /// Half-open sessions still held — must be zero after exhaustion+reap.
    pub fn half_open_count(&self) -> usize {
        self.sessions
            .values()
            .filter(|s| s.state() == SessionState::HalfOpen)
            .count()
    }

    pub fn len(&self) -> usize {
        self.sessions.len()
    }

    pub fn is_empty(&self) -> bool {
        self.sessions.is_empty()
    }
}
