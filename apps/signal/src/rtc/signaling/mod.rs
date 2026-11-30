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
pub mod debug_cause;
pub mod endpoint;
pub mod ice;
pub mod jetstream_lifecycle;
pub mod offer_answer;
pub mod origin;
pub mod peer_discovery;
pub mod room_lifecycle;
pub mod store_selector;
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

use std::collections::BTreeMap;
use std::net::IpAddr;
use std::sync::{Arc, Mutex};

use crate::rtc::RtcConfig;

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
    /// for `((tenant_id, room_id), peer_id)`.
    async fn join(
        &self,
        tenant_id: &str,
        room_id: &str,
        peer_id: &str,
    ) -> Result<String, RoomLifecycleError>;

    /// A peer leaves a room — destroy on last leave.
    ///
    /// Keyed by the leaving peer's own identity: it decrements only the count
    /// recorded for `((tenant_id, room_id), peer_id)`, and a leave with no
    /// matching join is refused ([`RoomLifecycleError::PeerNotInRoom`]) —
    /// TKT-207c security fix F1. When the departing peer was the room's last,
    /// the room, its `Router`, and its map entry are destroyed.
    fn leave(
        &self,
        tenant_id: &str,
        room_id: &str,
        peer_id: &str,
    ) -> Result<LeaveResult, RoomLifecycleError>;

    /// Get the current peer count for a room — the sum over its peer keys.
    fn peer_count(&self, tenant_id: &str, room_id: &str) -> usize;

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

// ---------------------------------------------------------------------------
// Presence publisher port (TKT-207ah)
// ---------------------------------------------------------------------------
//
// The lifecycle trigger carrier is a narrow fact: one opaque participant id,
// the tenant scope, the booking/room id and a join/leave kind. It has no
// workflow id, no workflow-SDK dependency and no PII. The port is the seam
// between the in-memory recorder (dev/test) and the real JetStream context
// (production); no `Option` is used — a state without a publisher cannot be
// constructed, so an absent publisher cannot silently disable the bridge.

/// The two closed presence kinds. These are JetStream carrier kinds, NOT
/// workflow signal names: Core maps them onto its own closed signal set.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum PresenceKind {
    Join,
    Leave,
}

impl PresenceKind {
    /// The `kind` payload literal.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Join => "join",
            Self::Leave => "leave",
        }
    }

    /// The `event_type` header literal.
    #[must_use]
    pub const fn event_type(self) -> &'static str {
        match self {
            Self::Join => "SessionPresenceJoined",
            Self::Leave => "SessionPresenceLeft",
        }
    }
}

/// The closed carrier built by both publisher implementations: exact
/// subject, exact four-key payload and the three pinned headers.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PresenceCarrier {
    pub subject: String,
    pub payload: serde_json::Value,
    pub headers: BTreeMap<String, String>,
}

/// Build the one carrier shape used by the in-memory and JetStream
/// publishers. Single-sourced so the hermetic test asserts the same bytes
/// production puts on the stream.
#[must_use]
pub fn build_presence_carrier(
    kind: PresenceKind,
    tenant_id: &str,
    booking_id: &str,
    participant_id: &str,
) -> PresenceCarrier {
    let subject = format!("live.session.presence.{tenant_id}.{booking_id}");
    let payload = serde_json::json!({
        "tenant_id": tenant_id,
        "booking_id": booking_id,
        "participant_id": participant_id,
        "kind": kind.as_str(),
    });
    let headers = BTreeMap::from([
        ("tenant_id".to_owned(), tenant_id.to_owned()),
        ("event_type".to_owned(), kind.event_type().to_owned()),
        (
            live_session_msg_id_header().to_owned(),
            format!("presence:{booking_id}:{participant_id}:{}", kind.as_str()),
        ),
    ]);
    PresenceCarrier {
        subject,
        payload,
        headers,
    }
}

/// The wire spelling of the JetStream dedup header. Named here once so the
/// carrier builder and the production publisher cannot drift.
#[must_use]
pub const fn live_session_msg_id_header() -> &'static str {
    "Nats-Msg-Id"
}

/// A publish failure. The message is a class, never a payload, id or
/// credential: presence is a lifecycle trigger, not admission input.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PresencePublishError(String);

impl PresencePublishError {
    fn new(reason: impl Into<String>) -> Self {
        Self(reason.into())
    }
}

impl std::fmt::Display for PresencePublishError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "presence publish failed: {}", self.0)
    }
}

impl std::error::Error for PresencePublishError {}

/// The presence port beside [`RoomLifecyclePort`]. Implementations record
/// the carrier in memory (dev/test) or publish it on the existing JetStream
/// context (production); Signal never learns a workflow id or calls
/// workflow SDK (ADR-052 D7/D10).
#[async_trait::async_trait]
pub trait PresencePublisher: Send + Sync + std::fmt::Debug {
    async fn publish(
        &self,
        kind: PresenceKind,
        tenant_id: &str,
        booking_id: &str,
        participant_id: &str,
    ) -> Result<(), PresencePublishError>;
}

/// No-infra dev/test publisher: records carriers in memory so hermetic
/// tests assert the exact subject, payload and headers. Refused in
/// production by construction — only [`create_signaling_state`](endpoint::create_signaling_state)
/// wires it; the JetStream composition wires the real publisher.
#[derive(Debug, Default, Clone)]
pub struct InMemoryPresencePublisher {
    published: Arc<Mutex<Vec<PresenceCarrier>>>,
}

impl InMemoryPresencePublisher {
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    /// A snapshot of every carrier published so far, in order.
    #[must_use]
    pub fn events(&self) -> Vec<PresenceCarrier> {
        self.published
            .lock()
            .unwrap_or_else(|poison| poison.into_inner())
            .clone()
    }

    /// Number of carriers published so far.
    #[must_use]
    pub fn len(&self) -> usize {
        self.published
            .lock()
            .unwrap_or_else(|poison| poison.into_inner())
            .len()
    }

    /// Whether no carrier has been published yet.
    #[must_use]
    pub fn is_empty(&self) -> bool {
        self.len() == 0
    }
}

#[async_trait::async_trait]
impl PresencePublisher for InMemoryPresencePublisher {
    async fn publish(
        &self,
        kind: PresenceKind,
        tenant_id: &str,
        booking_id: &str,
        participant_id: &str,
    ) -> Result<(), PresencePublishError> {
        let carrier = build_presence_carrier(kind, tenant_id, booking_id, participant_id);
        self.published
            .lock()
            .unwrap_or_else(|poison| poison.into_inner())
            .push(carrier);
        Ok(())
    }
}

/// Production publisher: publishes the carrier on the already-open
/// JetStream context (`connect_jetstream` / `NATS_TLS_CA`); no new stream,
/// consumer, transport, credential or environment name.
#[derive(Clone)]
pub struct JetStreamPresencePublisher {
    context: async_nats::jetstream::Context,
}

impl std::fmt::Debug for JetStreamPresencePublisher {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("JetStreamPresencePublisher")
            .finish_non_exhaustive()
    }
}

impl JetStreamPresencePublisher {
    #[must_use]
    pub const fn new(context: async_nats::jetstream::Context) -> Self {
        Self { context }
    }
}

#[async_trait::async_trait]
impl PresencePublisher for JetStreamPresencePublisher {
    async fn publish(
        &self,
        kind: PresenceKind,
        tenant_id: &str,
        booking_id: &str,
        participant_id: &str,
    ) -> Result<(), PresencePublishError> {
        let carrier = build_presence_carrier(kind, tenant_id, booking_id, participant_id);
        let bytes = serde_json::to_vec(&carrier.payload)
            .map_err(|e| PresencePublishError::new(format!("payload encode: {e}")))?;
        let publish = async_nats::jetstream::message::PublishMessage::build()
            .payload(bytes.into())
            .header("tenant_id", tenant_id)
            .header("event_type", kind.event_type())
            .message_id(&carrier.headers[live_session_msg_id_header()]);
        let ack = self
            .context
            .send_publish(carrier.subject, publish)
            .await
            .map_err(|e| PresencePublishError::new(format!("publish: {e}")))?;
        ack.await
            .map_err(|e| PresencePublishError::new(format!("ack: {e}")))?;
        Ok(())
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
    /// RTC/SFU configuration carried into both signaling compositions.
    /// The `RtcConfig` module still performs no environment lookup; this
    /// config is the carrier from the startup path into `Sfu`.
    pub rtc_config: RtcConfig,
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
            // Local-safe default: bind and announce loopback so ICE candidates
            // are reachable in the native single-host setup. `RtcConfig::default()`
            // itself is unchanged (0.0.0.0 / no announcement) for every other
            // caller; only the signaling composition opts in here.
            rtc_config: RtcConfig {
                listen_ip: IpAddr::from([127, 0, 0, 1]),
                announced_address: Some("127.0.0.1".to_owned()),
                ..RtcConfig::default()
            },
        }
    }
}

impl SignalingConfig {
    /// Startup-path constructor (TKT-207k): carry the runtime TURN static-auth
    /// secret into `turn_secret` while every other field keeps its `Default`
    /// value. `Default` itself stays empty/fail-closed; a missing secret is
    /// rejected by the mint guard, never defaulted to a literal or logged.
    #[must_use]
    pub fn from_env() -> Self {
        let mut config = Self {
            turn_secret: std::env::var("CSPRNG_TURN_SECRET").unwrap_or_default(),
            ..Self::default()
        };
        // Nonblank override from the startup path only. A blank, whitespace-
        // padded or unparseable value fails closed to the local-safe default
        // rather than being handed to ICE as an announced candidate address.
        if let Ok(raw) = std::env::var("CSPRNG_RTC_ANNOUNCED_ADDRESS") {
            let announced = raw.trim();
            if valid_announced_address(announced) {
                config.rtc_config.announced_address = Some(announced.to_owned());
            }
        }
        config
    }
}

/// Conservative check for an announced-address override: a literal IP or a
/// simple DNS host name. Empty values, internal whitespace and malformed
/// labels are rejected so no unvalidated string reaches ICE candidates.
fn valid_announced_address(value: &str) -> bool {
    if value.is_empty() || value.len() > 253 || value.chars().any(char::is_whitespace) {
        return false;
    }
    if value.parse::<IpAddr>().is_ok() {
        return true;
    }
    let host = value.strip_suffix('.').unwrap_or(value);
    !host.is_empty()
        && host.split('.').all(|label| {
            !label.is_empty()
                && label.len() <= 63
                && label
                    .as_bytes()
                    .first()
                    .is_some_and(u8::is_ascii_alphanumeric)
                && label
                    .as_bytes()
                    .last()
                    .is_some_and(u8::is_ascii_alphanumeric)
                && label.chars().all(|c| c.is_ascii_alphanumeric() || c == '-')
        })
}
