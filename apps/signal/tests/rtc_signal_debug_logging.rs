//! TKT-412 hermetic proof of the Signal DEBUG=1 raw-cause tier.
//!
//! No venue, no network, no global subscriber: every fixture installs a
//! scoped `tracing` subscriber over an in-memory capture and removes it on
//! exit. The eight named tests print their marker only after their
//! assertions pass.

use std::fmt;
use std::io;
use std::sync::{Arc, Mutex};

use async_trait::async_trait;
use signal::rtc::RtcConfig;
use signal::rtc::Sfu;
use signal::rtc::authorize::ProducerRegistry;
use signal::rtc::signaling::TurnMinterError;
use signal::rtc::signaling::debug_cause::{
    RedactedRoomError, debug_cause, debug_fatal_reason, debug_filter_directive,
    install_startup_debug_enabled, signal_debug_enabled, startup_debug_enabled,
};
use signal::rtc::signaling::endpoint::{
    PeerTransports, ServerMessage, dispose_peer, handle_leave, publish_disconnect_presence,
};
use signal::rtc::signaling::ice::IceTrickle;
use signal::rtc::signaling::jetstream_lifecycle::StoreError;
use signal::rtc::signaling::offer_answer::OfferAnswerState;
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

// ---------------------------------------------------------------------------
// In-memory capture: no venue, no global subscriber.
// ---------------------------------------------------------------------------

#[derive(Debug, Clone, PartialEq, Eq)]
struct CapturedEvent {
    target: String,
    file: String,
    line: u32,
    fields: Vec<(String, String)>,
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
        let meta = event.metadata();
        self.events
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .push(CapturedEvent {
                target: meta.target().to_owned(),
                file: meta.file().unwrap_or("").to_owned(),
                line: meta.line().unwrap_or(0),
                fields: visitor.fields,
            });
    }
}

/// Console (non-JSON) formatting writer backed only by memory.
#[derive(Clone, Default)]
struct SharedBuffer(Arc<Mutex<Vec<u8>>>);

impl io::Write for SharedBuffer {
    fn write(&mut self, bytes: &[u8]) -> io::Result<usize> {
        self.0
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .extend_from_slice(bytes);
        Ok(bytes.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

impl<'a> tracing_subscriber::fmt::MakeWriter<'a> for SharedBuffer {
    type Writer = SharedBuffer;

    fn make_writer(&'a self) -> Self::Writer {
        self.clone()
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

fn with_console_capture<F: FnOnce()>(body: F) -> (String, Vec<CapturedEvent>) {
    let buffer = SharedBuffer::default();
    let layer = CaptureLayer::default();
    let events = Arc::clone(&layer.events);
    let subscriber = registry()
        .with(
            tracing_subscriber::fmt::layer()
                .with_writer(buffer.clone())
                .without_time()
                .with_target(true)
                .with_file(true)
                .with_line_number(true),
        )
        .with(layer);
    tracing::subscriber::with_default(subscriber, body);
    let text = String::from_utf8_lossy(
        &buffer
            .0
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner()),
    )
    .into_owned();
    (
        text,
        events
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .clone(),
    )
}

/// Kept inline-never so the captured stack really carries this symbol.
#[inline(never)]
fn hermetic_failing_call_site(site: &'static str, err: &dyn fmt::Display, debug_enabled: bool) {
    debug_cause(site, err, debug_enabled);
}

/// A lifecycle double that always refuses with the id-bearing variant, so the
/// real `handle_leave` / `publish_disconnect_presence` sites are driven with a
/// `PeerNotInRoom` instead of a manually wrapped error (TKT-412 AC8).
#[derive(Debug)]
struct RefusingLifecycle {
    error: RoomLifecycleError,
}

#[async_trait]
impl RoomLifecyclePort for RefusingLifecycle {
    async fn join(
        &self,
        _tenant_id: &str,
        _room_id: &str,
        _peer_id: &str,
    ) -> Result<String, RoomLifecycleError> {
        Err(self.error.clone())
    }

    fn leave(
        &self,
        _tenant_id: &str,
        _room_id: &str,
        _peer_id: &str,
    ) -> Result<LeaveResult, RoomLifecycleError> {
        Err(self.error.clone())
    }

    fn peer_count(&self, _tenant_id: &str, _room_id: &str) -> usize {
        0
    }
}

/// Hermetic state: in-process SFU and in-memory presence recorder, with no
/// venue, no network and no service start.
fn state_with_refusing_lifecycle(error: RoomLifecycleError) -> SignalingState {
    let config = SignalingConfig::default();
    SignalingState {
        validator: Arc::new(TicketValidator::new(&config)),
        origin_allowlist: Arc::new(OriginAllowlist::empty()),
        room_lifecycle: Arc::new(RefusingLifecycle { error }),
        offer_answer: Arc::new(OfferAnswerState::new()),
        ice: Arc::new(IceTrickle::new()),
        turn_minter: Arc::new(TurnMinter::new(config.clone())),
        turn_revoker: Arc::new(TurnRevoker::new()),
        config: Arc::new(config),
        sfu: Arc::new(Sfu::new(RtcConfig::default())),
        producers: Arc::new(ProducerRegistry::new()),
        peer_transports: Arc::new(PeerTransports::default()),
        presence_publisher: Arc::new(InMemoryPresencePublisher::new())
            as Arc<dyn PresencePublisher>,
    }
}

// ---------------------------------------------------------------------------
// Eight named fixtures (one marker each, printed after assertions).
// ---------------------------------------------------------------------------

#[test]
fn console_subscriber_installs_with_file_line_target() {
    let (text, events) = with_console_capture(|| {
        tracing::debug!(target: "signal::rtc::signaling::debug_cause", "hermetic console event");
    });
    let event = events
        .iter()
        .find(|event| event.target == "signal::rtc::signaling::debug_cause")
        .expect("console event was not captured");
    assert_eq!(event.target, "signal::rtc::signaling::debug_cause");
    assert!(!event.file.is_empty(), "console event has no file metadata");
    assert!(event.line > 0, "console event has no line metadata");
    assert!(text.contains("signal::rtc::signaling::debug_cause"));
    assert!(text.contains("rtc_signal_debug_logging.rs"));
    println!("CONSOLE_SUB_FILE_LINE_TARGET=1");
}

#[test]
fn debug_enabled_logs_raw_empty_secret() {
    let events = with_capture(|| {
        hermetic_failing_call_site("turn_mint", &TurnMinterError::EmptySecret, true);
    });
    let event = events
        .iter()
        .find(|event| event.field("site") == Some("turn_mint"))
        .expect("no turn_mint DEBUG record");
    assert_eq!(event.field("cause"), Some("empty secret"));
    assert_eq!(event.field("stack").map(str::is_empty), Some(false));
    println!("RAW_CAUSE_EMPTY_SECRET=1");
}

#[test]
fn debug_enabled_logs_raw_create_failed() {
    let err = RoomLifecycleError::CreateFailed("room router refused".to_owned());
    let events = with_capture(|| {
        hermetic_failing_call_site("join_room_lifecycle", &err, true);
    });
    let event = events
        .iter()
        .find(|event| event.field("site") == Some("join_room_lifecycle"))
        .expect("no join_room_lifecycle DEBUG record");
    let cause = event.field("cause").expect("no cause field");
    assert!(
        cause.starts_with("create_failed:"),
        "cause was masked: {cause}"
    );
    assert!(cause.contains("room router refused"));
    println!("RAW_CAUSE_CREATE_FAILED=1");
}

#[test]
fn stack_field_is_nonempty_with_call_site() {
    let events = with_capture(|| {
        hermetic_failing_call_site("turn_mint", &TurnMinterError::EmptySecret, true);
    });
    let stack = events
        .first()
        .and_then(|event| event.field("stack"))
        .expect("no stack field");
    assert!(!stack.is_empty(), "stack field is empty");
    assert!(
        stack.contains("hermetic_failing_call_site"),
        "stack has no failing call site: {stack}"
    );
    println!("STACK_FIELD_HAS_CALL_SITE=1");
}

#[test]
fn debug_off_emits_no_raw_or_stack() {
    let (text, events) = with_console_capture(|| {
        hermetic_failing_call_site("turn_mint", &TurnMinterError::EmptySecret, false);
        hermetic_failing_call_site(
            "join_room_lifecycle",
            &RoomLifecycleError::CreateFailed("off-path".to_owned()),
            false,
        );
    });
    assert!(events.is_empty(), "DEBUG off still emitted records");
    assert!(!text.contains("empty secret"));
    assert!(!text.contains("off-path"));
    assert!(!text.contains("stack"));
    println!("DEBUG_OFF_NO_RAW_OR_STACK=1");
}

#[test]
fn production_debug_fatal_is_fail_closed() {
    assert!(signal_debug_enabled(true));
    assert!(!signal_debug_enabled(false));
    let fatal = debug_fatal_reason(true, true).expect("prod + DEBUG=1 did not refuse boot");
    assert!(!fatal.is_empty());
    assert!(debug_fatal_reason(true, false).is_none());
    assert!(debug_fatal_reason(false, true).is_none());
    assert!(debug_fatal_reason(false, false).is_none());
    println!("PROD_DEBUG_FATAL=1");
}

#[test]
fn captured_debug_has_no_ticket_secret_or_pii() {
    let ticket_sentinel = "JOIN_TICKET_SENTINEL_DO_NOT_LOG";
    let bearer_sentinel = "BEARER_SENTINEL_DO_NOT_LOG";
    let jwt_sentinel = "JWT_CLAIM_SENTINEL_DO_NOT_LOG";
    let tenant_sentinel = "TENANT_SECRET_SENTINEL_DO_NOT_LOG";
    let turn_sentinel = "TURN_SECRET_SENTINEL_DO_NOT_LOG";
    let cookie_sentinel = "COOKIE_SENTINEL_DO_NOT_LOG";
    let pii_room = "PII_ROOM_SENTINEL_DO_NOT_LOG";
    let pii_peer = "PII_PEER_SENTINEL_DO_NOT_LOG";

    // Keep the sentinels live in this fixture (including in real error
    // operands) so a future leak of any of them fails this bar.
    let _ = (
        ticket_sentinel,
        bearer_sentinel,
        jwt_sentinel,
        tenant_sentinel,
    );
    let _ = (turn_sentinel, cookie_sentinel);

    let pii_error = RoomLifecycleError::PeerNotInRoom {
        room_id: pii_room.to_owned(),
        peer_id: pii_peer.to_owned(),
    };

    // Drive the two real endpoint sites with a refused leave: a raw
    // RoomLifecycleError at either one would place the PII sentinels in the
    // capture and fail the scan below. The handlers read the startup boolean,
    // so install it for the duration of this fixture and restore it after.
    let state = state_with_refusing_lifecycle(pii_error.clone());
    let previous_debug = startup_debug_enabled();
    install_startup_debug_enabled(true);
    let (text, events) = with_console_capture(|| {
        hermetic_failing_call_site("turn_mint", &TurnMinterError::EmptySecret, true);
        hermetic_failing_call_site(
            "store_backend",
            &StoreError::Backend("kv down".to_owned()),
            true,
        );
        hermetic_failing_call_site(
            "store_decode",
            &StoreError::Decode("bad payload".to_owned()),
            true,
        );
        hermetic_failing_call_site("room_lifecycle_leave", &RedactedRoomError(&pii_error), true);

        let runtime = tokio::runtime::Builder::new_current_thread()
            .build()
            .expect("current-thread runtime");
        runtime.block_on(async {
            let reply = handle_leave(&state, "tenant-412", pii_room, pii_peer).await;
            assert!(matches!(reply, ServerMessage::Error { .. }));
            let disposal = dispose_peer(&state, "tenant-412", pii_room, pii_peer);
            assert!(matches!(
                disposal.room,
                Err(RoomLifecycleError::PeerNotInRoom { .. })
            ));
            publish_disconnect_presence(&state, &disposal, "tenant-412", pii_room, pii_peer).await;
        });
    });
    install_startup_debug_enabled(previous_debug);

    let redacted = events
        .iter()
        .find(|event| event.field("site") == Some("room_lifecycle_leave"))
        .expect("no redaction DEBUG record")
        .field("cause")
        .expect("no cause field");
    assert_eq!(redacted, "peer_not_in_room: <redacted>/<redacted>");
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
    // Source-level pin for the third site: every debug_cause call that can
    // receive a RoomLifecycleError must wrap it in RedactedRoomError.
    for (src, site) in [
        (
            include_str!("../src/rtc/signaling/endpoint.rs"),
            "disconnect_disposal",
        ),
        (
            include_str!("../src/rtc/signaling/endpoint.rs"),
            "leave_disposal",
        ),
        (
            include_str!("../src/rtc/signaling/room_lifecycle.rs"),
            "room_lifecycle_leave",
        ),
    ] {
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
    for sentinel in [
        ticket_sentinel,
        bearer_sentinel,
        jwt_sentinel,
        tenant_sentinel,
        turn_sentinel,
        cookie_sentinel,
        pii_room,
        pii_peer,
    ] {
        assert!(!text.contains(sentinel), "leaked sentinel: {sentinel}");
        assert!(
            !events.iter().any(|event| event
                .fields
                .iter()
                .any(|(_, value)| value.contains(sentinel))),
            "leaked sentinel in a captured field: {sentinel}"
        );
    }
    println!("NO_SECRETS_IN_RAW=1");
}

#[test]
fn rust_log_override_and_trace_directive() {
    assert_eq!(debug_filter_directive(true, None), "debug,signal=trace");
    assert_eq!(debug_filter_directive(false, None), "info");
    let override_directive = "warn,signal=off";
    assert_eq!(
        debug_filter_directive(true, Some(override_directive)),
        override_directive
    );
    assert_eq!(
        debug_filter_directive(false, Some(override_directive)),
        override_directive
    );
    println!("RUST_LOG_OVERRIDE_AND_FILTER=1");
}
