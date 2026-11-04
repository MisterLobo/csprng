//! socket.io v5 signaling plane (TKT-207c).
//!
//! Implements ADR-022 D2 (socket.io signaling via socketioxide on axum),
//! the join-ticket auth model (single-use, consumed-`jti` cache, Origin
//! allowlist), ack-based offer/answer, ICE trickle, in-process room
//! lifecycle against the TKT-207b primitives, and TURN credential
//! minting/revocation per ADR-022a.
//!
//! # Boundaries this module keeps
//!
//! - **Ticket in `auth` only.** The join ticket travels in the socket.io
//!   `auth` payload — never in a URL query parameter (AC2).
//! - **Single-use tickets.** The consumed-`jti` cache uses atomic SET NX
//!   with a TTL ≥ ticket_max_ttl + skew_allowance (AC3).
//! - **Fail-closed Origin allowlist.** Default-deny, exact-match only,
//!   no wildcards (AC4).
//! - **D2 logging discipline.** No SDP blobs, ICE candidate IPs, SRTP
//!   keys, DTLS fingerprints, or TURN credentials in logs (AC6).
//! - **No gRPC control plane.** Room lifecycle is in-process per ADR-022a
//!   D1; TURN mint/revoke is local per D2/D4 (AC13).
//! - **No environment lookups in production code.** All configuration
//!   arrives via [`SignalingConfig`].

pub mod auth;
pub mod endpoint;
pub mod ice;
pub mod jetstream_lifecycle;
pub mod offer_answer;
pub mod origin;
pub mod room_lifecycle;
pub mod turn_mint;
pub mod turn_revoke;

pub use auth::{AuthError, TicketClaims, TicketValidator};
pub use endpoint::SignalingState;
pub use jetstream_lifecycle::{
    JetStreamRoomLifecycle, JetStreamSessionStore, SessionState, StoreError, jetstream_client_name,
};
pub use origin::{OriginAllowlist, OriginError};
pub use room_lifecycle::{LeaveResult, RoomLifecycle, RoomLifecycleError, TeardownHook};
pub use turn_mint::{TurnCredential, TurnMinter, TurnMinterError};
pub use turn_revoke::{TurnRevoker, TurnRevokerError};

/// The room lifecycle port trait — the seam between in-process (dev/test)
/// and JetStream (production) implementations.
///
/// The in-process impl ([`RoomLifecycle`]) is the default for dev/test.
/// The JetStream impl ([`JetStreamRoomLifecycle`], TKT-207r W2) is the
/// production composition — switching is a DI change, not a rewrite.
#[async_trait::async_trait]
pub trait RoomLifecyclePort: Send + Sync + std::fmt::Debug {
    /// A peer joins a room — create-or-get.
    ///
    /// On first join, creates the room and its `Router`. On subsequent joins,
    /// returns the existing `router_id`. Increments the peer count recorded
    /// for `(room_id, peer_id)`.
    async fn join(&self, room_id: &str, peer_id: &str) -> Result<String, RoomLifecycleError>;

    /// A peer leaves a room — destroy on last leave.
    ///
    /// Keyed by the leaving peer's own identity: it decrements only the count
    /// recorded for `(room_id, peer_id)`, and a leave with no matching join
    /// is refused ([`RoomLifecycleError::PeerNotInRoom`]) — TKT-207c security
    /// fix F1. When the departing peer was the room's last, the room, its
    /// `Router`, and its map entry are destroyed.
    fn leave(&self, room_id: &str, peer_id: &str) -> Result<LeaveResult, RoomLifecycleError>;

    /// Get the current peer count for a room — the sum over its peer keys.
    fn peer_count(&self, room_id: &str) -> usize;

    /// Record the Core-attested tenant for a room (TKT-207r W2).
    ///
    /// The trait's `join` carries no tenant operand, so the endpoint
    /// records the tenant from the validated join-ticket claims here.
    /// Default no-op; the JetStream impl keeps it for its persisted
    /// `SessionState` and tombstone writes.
    fn record_tenant(&self, _room_id: &str, _tenant_id: &str) {}

    /// Install the final-teardown hook (the signaling plane wires the
    /// tombstone here). Default no-op; both in-process impls forward it
    /// to the W1 grace timer they delegate to.
    fn set_teardown_hook(&self, _hook: TeardownHook) {}

    /// Whether this composition is the JetStream durable-persistence
    /// adapter (TKT-207r W2). Default `false` (in-process). The
    /// hermetic in-memory mode of the JetStream class still returns
    /// `true` — the adapter class is wired; live KV is the store's
    /// `is_jetstream_backed` distinction.
    fn is_jetstream(&self) -> bool {
        false
    }
}

/// Configuration for the signaling plane.
///
/// Every value is supplied by the caller — this module performs no
/// environment lookup (consistent with the SFU core's `G-INTERIM-RTC-ENFORCEMENT`
/// posture).
#[derive(Debug, Clone)]
pub struct SignalingConfig {
    /// Maximum age of a cached JWKS key in seconds (AC14: 3600).
    pub jwks_max_age_secs: u64,
    /// Revocation propagation bound in seconds (AC15: 60).
    pub revocation_propagation_secs: u64,
    /// Unauthenticated socket close deadline in seconds (AC16: 5).
    pub unauth_socket_deadline_secs: u64,
    /// TURN credential TTL in seconds (from TKT-207a: 600).
    pub turn_ttl_secs: u64,
    /// TURN clock-skew allowance in seconds (from TKT-207a: 60).
    pub turn_skew_secs: u64,
    /// TURN HMAC algorithm (from TKT-207a: "hmac-sha1").
    pub turn_alg: String,
    /// TURN static auth secret (from config, zeroized after use).
    pub turn_secret: String,
    /// TURN realm.
    pub turn_realm: String,
    /// Consumed-jti cache TTL in seconds.
    pub jti_cache_ttl_secs: u64,
    /// Grace-period duration in seconds before final room teardown after
    /// the last peer leaves (TKT-207q W1). Carrier name:
    /// `GRACE_PERIOD_DURATION_SECONDS`; `u32`; default `TBD` (product-
    /// capacity input, owner `product`) — the current default is `0`: 0
    /// means immediate teardown, matching TKT-207c AC8 last-leave behavior.
    /// Never a hardcoded literal at the call site: every consumer reads
    /// this carrier.
    pub grace_period_duration_secs: u32,
}

impl Default for SignalingConfig {
    fn default() -> Self {
        Self {
            jwks_max_age_secs: 3600,
            revocation_propagation_secs: 60,
            unauth_socket_deadline_secs: 5,
            turn_ttl_secs: 600,
            turn_skew_secs: 60,
            turn_alg: "hmac-sha1".to_string(),
            turn_secret: String::new(),
            turn_realm: "rtc.example.com".to_string(),
            jti_cache_ttl_secs: 660,
            grace_period_duration_secs: 0,
        }
    }
}
