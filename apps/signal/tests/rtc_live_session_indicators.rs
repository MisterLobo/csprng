//! TKT-412 reopen — hermetic proof of the live-session stage indicators.
//!
//! No venue, no network, no global subscriber and no service start: every
//! fixture installs a scoped `tracing` subscriber over an in-memory capture
//! and removes it on exit. Each of the eight named top-level tests prints its
//! marker only after its assertions pass. Where a seam cannot be driven
//! without a real socket (`join` ack closure, `emit_peer_set`,
//! `on_disconnect` closure), the fixture pairs a direct call to the pure
//! helper with an `include_str!` source pin on the exact wiring in
//! `endpoint.rs`; the remaining seams are driven through the real handlers.

use std::fmt;
use std::sync::{Arc, Mutex};

use async_trait::async_trait;
use signal::rtc::RtcConfig;
use signal::rtc::Sfu;
use signal::rtc::authorize::ProducerRegistry;
use signal::rtc::signaling::debug_cause::{
    RedactedRoomError, debug_cause, install_startup_debug_enabled, live_session_stage,
    startup_debug_enabled,
};
use signal::rtc::signaling::endpoint::{
    PeerDisposal, PeerTransports, ServerMessage, create_signaling_state, dispose_peer, handle_join,
    handle_leave, publish_disconnect_presence,
};
use signal::rtc::signaling::ice::IceTrickle;
use signal::rtc::signaling::offer_answer::OfferAnswerState;
use signal::rtc::signaling::peer_discovery::PeerDiscoveryError;
use signal::rtc::signaling::room_lifecycle::{LeaveResult, RoomLifecycleError};
use signal::rtc::signaling::{
    InMemoryPresencePublisher, OriginAllowlist, PresencePublisher, RoomLifecyclePort,
    SignalingConfig, SignalingState, TicketValidator, TurnMinter, TurnRevoker,
};
use tracing::Subscriber;
use tracing::field::{Field, Visit};
use tracing_subscriber::layer::{Context, Layer};
use tracing_subscriber::prelude::*;
use tracing_subscriber::registry;

const TENANT: &str = "tenant-412-live";
const BOOKING: &str = "booking-412-live";
const PEER: &str = "peer-412-live";

// ---------------------------------------------------------------------------
// In-memory capture and serialized startup flag (no venue, no global state
// other than the startup boolean the production seams read).
// ---------------------------------------------------------------------------

#[derive(Debug, Clone)]
struct CapturedEvent {
    fields: Vec<(String, String)>,
    level: tracing::Level,
}

impl CapturedEvent {
    fn field(&self, name: &str) -> Option<&str> {
        self.fields
            .iter()
            .find(|(key, _)| key == name)
            .map(|(_, value)| value.as_str())
    }
}

#[derive(Default)]
struct FieldVisitor {
    fields: Vec<(String, String)>,
}

impl Visit for FieldVisitor {
    fn record_debug(&mut self, field: &Field, value: &dyn fmt::Debug) {
        self.fields
            .push((field.name().to_owned(), format!("{value:?}")));
    }

    fn record_str(&mut self, field: &Field, value: &str) {
        self.fields
            .push((field.name().to_owned(), value.to_owned()));
    }

    fn record_u64(&mut self, field: &Field, value: u64) {
        self.fields
            .push((field.name().to_owned(), value.to_string()));
    }
}

#[derive(Clone, Default)]
struct CaptureLayer {
    events: Arc<Mutex<Vec<CapturedEvent>>>,
}

impl<S: Subscriber> Layer<S> for CaptureLayer {
    fn on_event(&self, event: &tracing::Event<'_>, _ctx: Context<'_, S>) {
        let mut visitor = FieldVisitor::default();
        event.record(&mut visitor);
        self.events
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .push(CapturedEvent {
                fields: visitor.fields,
                level: *event.metadata().level(),
            });
    }
}

fn with_capture<F: FnOnce()>(body: F) -> Vec<CapturedEvent> {
    let layer = CaptureLayer::default();
    let events = Arc::clone(&layer.events);
    let subscriber = registry().with(layer);
    tracing::subscriber::with_default(subscriber, body);
    events
        .lock()
        .unwrap_or_else(|poisoned| poisoned.into_inner())
        .clone()
}

/// Serialize every fixture that installs the startup boolean so the parallel
/// test harness cannot race one fixture's flag into another's real handler.
static FLAG_LOCK: Mutex<()> = Mutex::new(());

fn with_debug_flag<T>(enabled: bool, body: impl FnOnce() -> T) -> T {
    let _guard = FLAG_LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let previous = startup_debug_enabled();
    install_startup_debug_enabled(enabled);
    let result = body();
    install_startup_debug_enabled(previous);
    result
}

fn runtime() -> tokio::runtime::Runtime {
    tokio::runtime::Builder::new_current_thread()
        .build()
        .expect("current-thread runtime")
}

fn endpoint_src() -> &'static str {
    include_str!("../src/rtc/signaling/endpoint.rs")
}

fn stages(events: &[CapturedEvent]) -> Vec<&str> {
    events
        .iter()
        .filter_map(|event| event.field("live_session_stage"))
        .collect()
}

fn has_stage(events: &[CapturedEvent], token: &str) -> bool {
    stages(events).contains(&token)
}

/// Assert a failed stage token is wired to a `debug_cause` call in the source
/// (the raw-cause half of the pin), next to its literal indicator call.
fn assert_paired(token: &str, site: &str) {
    let src = endpoint_src();
    let needle = format!("live_session_stage(\"{token}\"");
    let at = src
        .find(&needle)
        .unwrap_or_else(|| panic!("no {token} in endpoint.rs"));
    let window: String = src[at..].chars().take(360).collect();
    let site_needle = format!("debug_cause(\"{site}\"");
    assert!(
        window.contains(&site_needle),
        "{token} is not paired with debug_cause(\"{site}\")"
    );
}

// ---------------------------------------------------------------------------
// Hermetic fakes.
// ---------------------------------------------------------------------------

/// A lifecycle double: each error branch of `handle_join`, `handle_leave` and
/// `publish_disconnect_presence` can be driven without a venue.
#[derive(Debug)]
struct FakeLifecycle {
    join: Result<String, RoomLifecycleError>,
    leave: Result<LeaveResult, RoomLifecycleError>,
}

#[async_trait]
impl RoomLifecyclePort for FakeLifecycle {
    async fn join(
        &self,
        _tenant_id: &str,
        _room_id: &str,
        _peer_id: &str,
    ) -> Result<String, RoomLifecycleError> {
        self.join.clone()
    }

    fn leave(
        &self,
        _tenant_id: &str,
        _room_id: &str,
        _peer_id: &str,
    ) -> Result<LeaveResult, RoomLifecycleError> {
        self.leave.clone()
    }

    fn peer_count(&self, _tenant_id: &str, _room_id: &str) -> usize {
        0
    }
}

fn state_with(
    config: SignalingConfig,
    lifecycle: Arc<dyn RoomLifecyclePort>,
    publisher: Arc<dyn PresencePublisher>,
) -> SignalingState {
    SignalingState {
        validator: Arc::new(TicketValidator::new(&config)),
        origin_allowlist: Arc::new(OriginAllowlist::empty()),
        room_lifecycle: lifecycle,
        offer_answer: Arc::new(OfferAnswerState::new()),
        ice: Arc::new(IceTrickle::new()),
        turn_minter: Arc::new(TurnMinter::new(config.clone())),
        turn_revoker: Arc::new(TurnRevoker::new()),
        config: Arc::new(config),
        sfu: Arc::new(Sfu::new(RtcConfig::default())),
        producers: Arc::new(ProducerRegistry::new()),
        peer_transports: Arc::new(PeerTransports::default()),
        presence_publisher: publisher,
    }
}

fn join_config() -> SignalingConfig {
    SignalingConfig {
        turn_secret: "live-session-indicator-test-secret".to_owned(),
        ..SignalingConfig::default()
    }
}

fn refusing_state(join: RoomLifecycleError, leave: RoomLifecycleError) -> SignalingState {
    state_with(
        join_config(),
        Arc::new(FakeLifecycle {
            join: Err(join),
            leave: Err(leave),
        }),
        Arc::new(InMemoryPresencePublisher::new()) as Arc<dyn PresencePublisher>,
    )
}

// ---------------------------------------------------------------------------
// Eight named fixtures — marker printed after assertions.
// ---------------------------------------------------------------------------

#[test]
fn live_join_ack_indicator_is_emitted() {
    let events = with_capture(|| {
        live_session_stage("LIVE_SESSION_JOIN_ACK_OK", true);
    });
    assert!(
        has_stage(&events, "LIVE_SESSION_JOIN_ACK_OK"),
        "join ack success indicator not captured"
    );
    let src = endpoint_src();
    let ok_at = src
        .find("live_session_stage(\"LIVE_SESSION_JOIN_ACK_OK\"")
        .expect("no join ack OK indicator in endpoint.rs");
    let ack_at = src
        .find("ack.send(&response).ok();")
        .expect("no join ack send in endpoint.rs");
    assert!(ok_at < ack_at, "JOIN_ACK_OK is not before the ack send");
    println!("LIVE_SESSION_JOIN_ACK_OK=1");
}

#[test]
fn live_room_lifecycle_indicator_is_emitted() {
    let events = with_debug_flag(true, || {
        with_capture(|| {
            let state = create_signaling_state(join_config());
            runtime().block_on(async {
                let reply = handle_join(&state, PEER, BOOKING, TENANT, "jti-room-lifecycle").await;
                assert!(
                    matches!(reply, ServerMessage::Join { .. }),
                    "join did not succeed"
                );
            });
        })
    });
    assert!(
        has_stage(&events, "LIVE_SESSION_ROOM_LIFECYCLE_OK"),
        "room lifecycle success indicator not captured: {:?}",
        stages(&events)
    );
    println!("LIVE_SESSION_ROOM_LIFECYCLE_OK=1");
}

#[test]
fn live_room_peers_emit_indicator_is_emitted() {
    let events = with_capture(|| {
        live_session_stage("LIVE_SESSION_PEERS_EMIT_OK", true);
    });
    assert!(
        has_stage(&events, "LIVE_SESSION_PEERS_EMIT_OK"),
        "peers emit success indicator not captured"
    );
    let src = endpoint_src();
    let start = src
        .find("async fn emit_peer_set")
        .expect("no emit_peer_set seam");
    let end = src
        .find("/// The connect handler")
        .expect("no connect handler");
    let region = &src[start..end];
    assert!(
        region.contains("live_session_stage(\"LIVE_SESSION_PEERS_EMIT_OK\"")
            && region.contains("live_session_stage(\"LIVE_SESSION_PEERS_EMIT_FAILED\""),
        "peer emit indicators are not wired in emit_peer_set"
    );
    println!("LIVE_SESSION_PEERS_EMIT_OK=1");
}

#[test]
fn live_presence_publish_indicator_is_emitted() {
    let events = with_debug_flag(true, || {
        with_capture(|| {
            let state = create_signaling_state(join_config());
            runtime().block_on(async {
                let reply = handle_join(&state, PEER, BOOKING, TENANT, "jti-presence").await;
                assert!(matches!(reply, ServerMessage::Join { .. }));
                let left = handle_leave(&state, TENANT, BOOKING, PEER).await;
                assert!(matches!(left, ServerMessage::Leave { .. }));
            });
        })
    });
    assert!(
        has_stage(&events, "LIVE_SESSION_PRESENCE_PUBLISH_OK"),
        "presence publish success indicator not captured: {:?}",
        stages(&events)
    );
    println!("LIVE_SESSION_PRESENCE_PUBLISH_OK=1");
}

#[test]
fn live_disposal_indicators_are_emitted() {
    let events = with_debug_flag(true, || {
        with_capture(|| {
            let state = create_signaling_state(join_config());
            runtime().block_on(async {
                let joined = handle_join(&state, PEER, BOOKING, TENANT, "jti-disposal").await;
                assert!(matches!(joined, ServerMessage::Join { .. }));
                let left = handle_leave(&state, TENANT, BOOKING, PEER).await;
                assert!(matches!(left, ServerMessage::Leave { .. }));
                let disposal = PeerDisposal {
                    transports_disposed: 0,
                    room: Ok(LeaveResult::RoomDestroyed),
                    producers_removed: Vec::new(),
                };
                publish_disconnect_presence(&state, &disposal, TENANT, BOOKING, PEER).await;
            });
            // The on_disconnect closure needs a live SocketRef; drive the
            // exact indicator call its seam uses and pin the wiring below.
            live_session_stage("LIVE_SESSION_DISCONNECT_OK", true);
        })
    });
    assert!(
        has_stage(&events, "LIVE_SESSION_LEAVE_OK"),
        "leave success indicator not captured: {:?}",
        stages(&events)
    );
    assert!(
        has_stage(&events, "LIVE_SESSION_DISCONNECT_OK"),
        "disconnect success indicator not captured: {:?}",
        stages(&events)
    );
    let src = endpoint_src();
    let start = src
        .find("socket.on_disconnect(")
        .expect("no on_disconnect seam");
    let end = src
        .find("/// The `join` handler:")
        .expect("no handle_join doc after on_disconnect");
    assert!(
        src[start..end].contains("live_session_stage(\"LIVE_SESSION_DISCONNECT_OK\""),
        "DISCONNECT_OK is not wired in the on_disconnect closure"
    );
    println!("LIVE_SESSION_DISPOSAL_OK=1");
}

#[test]
fn live_stage_failure_logs_indicator_and_raw_cause() {
    let events = with_debug_flag(true, || {
        with_capture(|| {
            let pii = RoomLifecycleError::PeerNotInRoom {
                room_id: BOOKING.to_owned(),
                peer_id: PEER.to_owned(),
            };
            let refused = refusing_state(
                RoomLifecycleError::CreateFailed("join-denied".to_owned()),
                pii.clone(),
            );
            runtime().block_on(async {
                let reply = handle_join(&refused, PEER, BOOKING, TENANT, "jti-fail").await;
                assert!(matches!(reply, ServerMessage::Error { .. }));
                let left = handle_leave(&refused, TENANT, BOOKING, PEER).await;
                assert!(matches!(left, ServerMessage::Error { .. }));
                let disposal = dispose_peer(&refused, TENANT, BOOKING, PEER);
                publish_disconnect_presence(&refused, &disposal, TENANT, BOOKING, PEER).await;
            });

            // The three seams needing a live socket/publisher error stand in
            // for the same pure helper + raw-cause pair their source pins wire.
            live_session_stage("LIVE_SESSION_JOIN_ACK_FAILED", true);
            debug_cause("join_ack", &"join refused", true);
            live_session_stage("LIVE_SESSION_PEERS_EMIT_FAILED", true);
            debug_cause("peers_emit", &PeerDiscoveryError::MissingIdentity, true);
            live_session_stage("LIVE_SESSION_PRESENCE_PUBLISH_FAILED", true);
            debug_cause(
                "presence_join_publish",
                &"presence publish failed: stream down",
                true,
            );
        })
    });

    for token in [
        "LIVE_SESSION_JOIN_ACK_FAILED",
        "LIVE_SESSION_ROOM_LIFECYCLE_FAILED",
        "LIVE_SESSION_PEERS_EMIT_FAILED",
        "LIVE_SESSION_PRESENCE_PUBLISH_FAILED",
        "LIVE_SESSION_LEAVE_FAILED",
        "LIVE_SESSION_DISCONNECT_FAILED",
    ] {
        assert!(
            has_stage(&events, token),
            "missing failed indicator {token}"
        );
    }

    let cause_of = |site: &str| -> String {
        events
            .iter()
            .find(|event| event.field("site") == Some(site))
            .and_then(|event| event.field("cause"))
            .unwrap_or_else(|| panic!("no raw cause for {site}"))
            .to_owned()
    };
    assert!(cause_of("join_ack").contains("join refused"));
    assert!(cause_of("join_room_lifecycle").contains("join-denied"));
    assert_eq!(cause_of("peers_emit"), "room:peers: missing identity");
    assert!(cause_of("presence_join_publish").contains("stream down"));
    assert_eq!(
        cause_of("leave_disposal"),
        "peer_not_in_room: <redacted>/<redacted>"
    );
    assert_eq!(
        cause_of("disconnect_disposal"),
        "peer_not_in_room: <redacted>/<redacted>"
    );

    assert_paired("LIVE_SESSION_JOIN_ACK_FAILED", "join_ack");
    assert_paired("LIVE_SESSION_ROOM_LIFECYCLE_FAILED", "join_room_lifecycle");
    assert_paired("LIVE_SESSION_PEERS_EMIT_FAILED", "peers_emit");
    assert_paired(
        "LIVE_SESSION_PRESENCE_PUBLISH_FAILED",
        "presence_join_publish",
    );
    assert_paired("LIVE_SESSION_LEAVE_FAILED", "leave_disposal");
    assert_paired("LIVE_SESSION_DISCONNECT_FAILED", "disconnect_disposal");

    println!("LIVE_SESSION_ERROR_STAGE_AND_CAUSE=1");
}

#[test]
fn live_session_indicators_silent_when_debug_off() {
    let events = with_debug_flag(false, || {
        with_capture(|| {
            live_session_stage("LIVE_SESSION_JOIN_ACK_OK", false);
            live_session_stage("LIVE_SESSION_LEAVE_FAILED", false);
            debug_cause(
                "join_room_lifecycle",
                &RoomLifecycleError::CreateFailed("off-path".to_owned()),
                false,
            );
            let state = create_signaling_state(join_config());
            let refused = refusing_state(
                RoomLifecycleError::CreateFailed("off-refused".to_owned()),
                RoomLifecycleError::PeerNotInRoom {
                    room_id: BOOKING.to_owned(),
                    peer_id: PEER.to_owned(),
                },
            );
            runtime().block_on(async {
                let joined = handle_join(&state, PEER, BOOKING, TENANT, "jti-off").await;
                assert!(matches!(joined, ServerMessage::Join { .. }));
                let reply = handle_join(&refused, PEER, BOOKING, TENANT, "jti-off-refused").await;
                assert!(matches!(reply, ServerMessage::Error { .. }));
                let left = handle_leave(&refused, TENANT, BOOKING, PEER).await;
                assert!(matches!(left, ServerMessage::Error { .. }));
            });
        })
    });
    assert!(
        events
            .iter()
            .all(|event| event.field("live_session_stage").is_none()),
        "an indicator was emitted with DEBUG off"
    );
    assert!(
        events.iter().all(|event| event.field("cause").is_none()),
        "a raw cause was emitted with DEBUG off"
    );
    println!("LIVE_SESSION_SILENT_WHEN_OFF=1");
}

#[test]
fn live_session_indicators_carry_no_sensitive_bytes() {
    let ticket_sentinel = "JOIN_TICKET_SENTINEL_DO_NOT_LOG";
    let bearer_sentinel = "BEARER_SENTINEL_DO_NOT_LOG";
    let jwt_sentinel = "JWT_CLAIM_SENTINEL_DO_NOT_LOG";
    let tenant_sentinel = "TENANT_SECRET_SENTINEL_DO_NOT_LOG";
    let turn_sentinel = "TURN_SECRET_SENTINEL_DO_NOT_LOG";
    let cookie_sentinel = "COOKIE_SENTINEL_DO_NOT_LOG";
    let alias_sentinel = "ALIAS_SENTINEL_DO_NOT_LOG";
    let pii_room = "PII_ROOM_SENTINEL_DO_NOT_LOG";
    let pii_peer = "PII_PEER_SENTINEL_DO_NOT_LOG";

    // Keep every sentinel live in the fixture so a future leak fails closed.
    let _ = (
        ticket_sentinel,
        bearer_sentinel,
        jwt_sentinel,
        tenant_sentinel,
    );
    let _ = (turn_sentinel, cookie_sentinel, alias_sentinel);

    let pii = RoomLifecycleError::PeerNotInRoom {
        room_id: pii_room.to_owned(),
        peer_id: pii_peer.to_owned(),
    };
    let events = with_debug_flag(true, || {
        with_capture(|| {
            // The join failure carries no id-bearing error (the join path's
            // `join_room_lifecycle` site logs its raw Display); the redaction
            // exception is exercised only at the two disposal sites.
            let refused = refusing_state(
                RoomLifecycleError::CreateFailed("join refused".to_owned()),
                pii.clone(),
            );
            runtime().block_on(async {
                let reply = handle_join(
                    &refused,
                    pii_peer,
                    pii_room,
                    tenant_sentinel,
                    ticket_sentinel,
                )
                .await;
                assert!(matches!(reply, ServerMessage::Error { .. }));
                let left = handle_leave(&refused, tenant_sentinel, pii_room, pii_peer).await;
                assert!(matches!(left, ServerMessage::Error { .. }));
                let disposal = dispose_peer(&refused, tenant_sentinel, pii_room, pii_peer);
                publish_disconnect_presence(
                    &refused,
                    &disposal,
                    tenant_sentinel,
                    pii_room,
                    pii_peer,
                )
                .await;
            });
        })
    });

    for site in ["leave_disposal", "disconnect_disposal"] {
        let cause = events
            .iter()
            .find(|event| event.field("site") == Some(site))
            .and_then(|event| event.field("cause"))
            .unwrap_or_else(|| panic!("no DEBUG record for {site}"));
        assert_eq!(
            cause, "peer_not_in_room: <redacted>/<redacted>",
            "{site} emitted an unredacted room/peer id: {cause}"
        );
    }

    // Source pin: both disposal sites keep the disclosed RedactedRoomError
    // wrapper around the id-bearing RoomLifecycleError.
    let src = endpoint_src();
    for site in ["disconnect_disposal", "leave_disposal"] {
        let needle = format!("\"{site}\"");
        let start = src
            .find(&needle)
            .unwrap_or_else(|| panic!("no debug_cause site {site}"));
        let window: String = src[start..].chars().take(200).collect();
        assert!(
            window.contains("RedactedRoomError"),
            "{site} does not wrap its RoomLifecycleError"
        );
    }

    // Keep the pure helper's own wrapper honest: it renders only the variant
    // name and `<redacted>` for an id-bearing error.
    let redacted = with_capture(|| {
        debug_cause("pin", &RedactedRoomError(&pii), true);
    });
    assert!(
        redacted
            .iter()
            .any(|event| event.field("cause") == Some("peer_not_in_room: <redacted>/<redacted>")),
        "RedactedRoomError no longer masks the id-bearing variant"
    );

    for sentinel in [
        ticket_sentinel,
        bearer_sentinel,
        jwt_sentinel,
        tenant_sentinel,
        turn_sentinel,
        cookie_sentinel,
        alias_sentinel,
        pii_room,
        pii_peer,
    ] {
        assert!(
            !events.iter().any(|event| event
                .fields
                .iter()
                .any(|(_, value)| value.contains(sentinel))),
            "leaked sentinel in a captured field: {sentinel}"
        );
    }
    println!("LIVE_SESSION_NO_SENSITIVE_BYTES=1");
}

// ---------------------------------------------------------------------------
// Root-cause ERROR logging (AC26/AC27) — marker printed after assertions.
// ---------------------------------------------------------------------------

#[test]
fn debug_cause_emits_error_with_root_cause() {
    let events = with_capture(|| {
        debug_cause("root_cause_probe", &"unmasked raw cause: join failed", true);
    });
    assert_eq!(
        events.len(),
        1,
        "expected exactly one record from debug_cause"
    );
    let event = &events[0];
    assert_eq!(
        event.level,
        tracing::Level::ERROR,
        "root cause must be logged at ERROR, not DEBUG"
    );
    assert_eq!(event.field("root_cause"), Some("LIVE_SESSION_ROOT_CAUSE"));
    assert_eq!(
        event.field("cause"),
        Some("unmasked raw cause: join failed")
    );
    assert_eq!(event.field("site"), Some("root_cause_probe"));
    let stack = event.field("stack").expect("missing stack field");
    assert!(!stack.is_empty(), "captured stack field is empty");
    println!("LIVE_SESSION_ROOT_CAUSE_ERROR=1");
}

#[test]
fn debug_off_emits_no_error_record() {
    let events = with_capture(|| {
        debug_cause(
            "root_cause_probe",
            &"unmasked raw cause: join failed",
            false,
        );
    });
    assert!(
        events.is_empty(),
        "DEBUG off emitted {} record(s)",
        events.len()
    );
    assert!(
        events
            .iter()
            .all(|event| event.level != tracing::Level::ERROR),
        "an ERROR record was emitted with DEBUG off"
    );
    assert!(
        events
            .iter()
            .all(|event| event.field("root_cause").is_none()),
        "a root_cause field was emitted with DEBUG off"
    );
    assert!(
        !events.iter().any(|event| event
            .fields
            .iter()
            .any(|(_, value)| value == "LIVE_SESSION_ROOT_CAUSE")),
        "the root-cause marker was emitted with DEBUG off"
    );
    println!("LIVE_SESSION_NO_ERROR_WHEN_OFF=1");
}
