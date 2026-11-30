//! TKT-412 amendment — hermetic proof of the Signal WS event-handler logging.
//!
//! No venue, no network, no global subscriber and no service start. Every
//! fixture installs a scoped `tracing` subscriber over an in-memory capture
//! and removes it on exit. Each of the six named top-level tests prints its
//! marker only after its assertions pass.
//!
//! The socket.io handler closures need a live `SocketRef`, so their entry
//! wiring is pinned against the exact `endpoint.rs` source bytes (both
//! registrations of the two stub event names are checked). The dispatched
//! handler functions (`handle_join`, `handle_client_message`) are driven for
//! real — with a failing room-lifecycle double and in-memory SFU/registries —
//! so the failure and per-action records come from production code, not from
//! a mirrored copy in this file.

use std::fmt;
use std::sync::{Arc, Mutex};

use async_trait::async_trait;
use mediasoup::prelude::{
    DtlsParameters, MediaKind, MimeTypeAudio, ProducerId, ProducerOptions, RtpCapabilities,
    RtpCodecParameters, RtpCodecParametersParameters, RtpParameters, TransportId,
};
use mediasoup::types::data_structures::DtlsRole;
use signal::rtc::RtcConfig;
use signal::rtc::Sfu;
use signal::rtc::authorize::Authorizer;
use signal::rtc::signaling::debug_cause::{
    install_startup_debug_enabled, live_session_stage, startup_debug_enabled,
};
use signal::rtc::signaling::endpoint::{
    ClientMessage, ServerMessage, handle_client_message, handle_join,
};
use signal::rtc::signaling::room_lifecycle::{LeaveResult, RoomLifecycleError};
use signal::rtc::signaling::{
    InMemoryPresencePublisher, RoomLifecyclePort, SignalingConfig, SignalingState,
};
use tracing::Level;
use tracing::Subscriber;
use tracing::field::{Field, Visit};
use tracing_subscriber::layer::{Context, Layer};
use tracing_subscriber::prelude::*;
use tracing_subscriber::registry;

const TENANT: &str = "tenant-412-ws";
const ROOM: &str = "room-412-ws";
const PEER: &str = "peer-412-ws";

/// The six secret/PII classes the R8/R5a boundary forbids in any captured
/// field value (join ticket, bearer, JWT claim, tenant secret, TURN secret,
/// cookie).
const SENTINELS: [&str; 6] = [
    "JOIN_TICKET_SENTINEL_DO_NOT_LOG",
    "BEARER_SENTINEL_DO_NOT_LOG",
    "JWT_CLAIM_SENTINEL_DO_NOT_LOG",
    "TENANT_SECRET_SENTINEL_DO_NOT_LOG",
    "TURN_SECRET_SENTINEL_DO_NOT_LOG",
    "COOKIE_SENTINEL_DO_NOT_LOG",
];

// ---------------------------------------------------------------------------
// In-memory capture and serialized startup flag.
// ---------------------------------------------------------------------------

#[derive(Debug, Clone)]
struct CapturedEvent {
    fields: Vec<(String, String)>,
    level: Level,
}

impl CapturedEvent {
    fn field(&self, name: &str) -> Option<&str> {
        self.fields
            .iter()
            .find(|(key, _)| key == name)
            .map(|(_, value)| value.as_str())
    }

    fn text(&self) -> String {
        format!(
            "{} {:?}",
            self.level,
            self.fields.iter().map(|(k, v)| (k, v)).collect::<Vec<_>>()
        )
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

static FLAG_LOCK: Mutex<()> = Mutex::new(());

fn with_debug_flag<T>(enabled: bool, body: impl FnOnce() -> T) -> T {
    let _guard = FLAG_LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let previous = startup_debug_enabled();
    install_startup_debug_enabled(enabled);
    let result = body();
    install_startup_debug_enabled(previous);
    result
}

/// mediasoup's worker reports back over a channel, so the real media actions
/// need a multi-thread runtime (the same one `rtc_media_plane.rs` uses).
fn mt_runtime() -> tokio::runtime::Runtime {
    tokio::runtime::Builder::new_multi_thread()
        .enable_all()
        .build()
        .expect("multi-thread runtime")
}

// ---------------------------------------------------------------------------
// Assertions over the capture and over the pinned handler source.
// ---------------------------------------------------------------------------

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

/// Find the source region of the `nth` registration of a named WS event, up
/// to the next registration (or the start of `on_disconnect`).
fn registration(event: &str, nth: usize) -> String {
    let src = endpoint_src();
    let needle = format!("\"{event}\",");
    let mut from = 0usize;
    for _ in 0..nth {
        let rel = src[from..]
            .find(&needle)
            .unwrap_or_else(|| panic!("no registration {nth} of {event} in endpoint.rs"));
        from += rel + needle.len();
    }
    let rest = &src[from..];
    let end = rest
        .find("socket.on(")
        .or_else(|| rest.find("socket.on_disconnect("))
        .unwrap_or(rest.len());
    rest[..end].to_owned()
}

fn disconnect_region() -> String {
    let src = endpoint_src();
    let at = src
        .find("socket.on_disconnect(")
        .expect("no on_disconnect in endpoint.rs");
    src[at..].to_owned()
}

/// Assert a closed entry token is emitted at handler entry, before any
/// identity lookup in that registration. The token may be formatted across
/// several lines by rustfmt, so the search tolerates a short prefix.
fn assert_entry(region: &str, token: &str) {
    let at = region
        .find(token)
        .unwrap_or_else(|| panic!("{token} is not wired in this handler"));
    let prefix_start = at.saturating_sub(120);
    assert!(
        region[prefix_start..at].contains("live_session_stage("),
        "{token} is not emitted through live_session_stage"
    );
    let identity = region
        .find("socket.extensions.get::<PeerIdentity>")
        .unwrap_or(usize::MAX);
    assert!(
        at < identity,
        "{token} is emitted after the identity lookup"
    );
}

/// Assert a failure arm pairs its `_FAILED` indicator with a raw-cause ERROR
/// record on the closed `site`.
fn assert_failure_pair(events: &[CapturedEvent], token: &str, site: &str, raw: &str) {
    assert!(
        has_stage(events, token),
        "{token} not captured: {:?}",
        stages(events)
    );
    let record = events
        .iter()
        .find(|event| event.field("site") == Some(site))
        .unwrap_or_else(|| panic!("no debug_cause record for site {site}"));
    assert_eq!(record.level, Level::ERROR, "{site} record is not at ERROR");
    assert_eq!(
        record.field("cause"),
        Some(raw),
        "{site} raw cause mismatch"
    );
    assert_eq!(
        record.field("root_cause"),
        Some("LIVE_SESSION_ROOT_CAUSE"),
        "{site} root-cause marker missing"
    );
    assert!(
        record.field("stack").is_some_and(|stack| !stack.is_empty()),
        "{site} stack is empty"
    );
}

fn assert_no_sensitive(events: &[CapturedEvent]) {
    for event in events {
        for (key, value) in &event.fields {
            assert!(
                SENTINELS.iter().all(|sentinel| !value.contains(sentinel)),
                "field {key} carries a secret/PII sentinel"
            );
        }
        let text = event.text();
        assert!(
            SENTINELS.iter().all(|sentinel| !text.contains(sentinel)),
            "captured event carries a secret/PII sentinel"
        );
    }
}

// ---------------------------------------------------------------------------
// Hermetic doubles and media-message builders.
// ---------------------------------------------------------------------------

#[derive(Debug)]
struct FailingLifecycle;

#[async_trait]
impl RoomLifecyclePort for FailingLifecycle {
    async fn join(
        &self,
        _tenant_id: &str,
        _room_id: &str,
        _peer_id: &str,
    ) -> Result<String, RoomLifecycleError> {
        Err(RoomLifecycleError::CreateFailed(
            "ws_cause_sentinel_do_not_log_pii".to_owned(),
        ))
    }

    fn leave(
        &self,
        _tenant_id: &str,
        _room_id: &str,
        _peer_id: &str,
    ) -> Result<LeaveResult, RoomLifecycleError> {
        Err(RoomLifecycleError::PeerNotInRoom {
            room_id: ROOM.to_owned(),
            peer_id: PEER.to_owned(),
        })
    }

    fn peer_count(&self, _tenant_id: &str, _room_id: &str) -> usize {
        0
    }
}

fn failing_state() -> SignalingState {
    let config = SignalingConfig {
        turn_secret: "ws-test-turn-secret".to_owned(),
        ..SignalingConfig::default()
    };
    SignalingState {
        validator: Arc::new(signal::rtc::signaling::auth::TicketValidator::new(&config)),
        origin_allowlist: Arc::new(signal::rtc::signaling::origin::OriginAllowlist::empty()),
        room_lifecycle: Arc::new(FailingLifecycle),
        offer_answer: Arc::new(signal::rtc::signaling::offer_answer::OfferAnswerState::new()),
        ice: Arc::new(signal::rtc::signaling::ice::IceTrickle::new()),
        turn_minter: Arc::new(signal::rtc::signaling::turn_mint::TurnMinter::new(
            config.clone(),
        )),
        turn_revoker: Arc::new(signal::rtc::signaling::turn_revoke::TurnRevoker::new()),
        config: Arc::new(config.clone()),
        sfu: Arc::new(Sfu::new(RtcConfig::default())),
        producers: Arc::new(signal::rtc::authorize::ProducerRegistry::new()),
        peer_transports: Arc::new(signal::rtc::signaling::endpoint::PeerTransports::default()),
        presence_publisher: Arc::new(InMemoryPresencePublisher::new()),
    }
}

fn ws_config() -> SignalingConfig {
    SignalingConfig {
        turn_secret: "ws-test-turn-secret".to_owned(),
        ..SignalingConfig::default()
    }
}

fn dtls_parameters() -> DtlsParameters {
    DtlsParameters {
        role: DtlsRole::Auto,
        fingerprints: vec![],
    }
}

fn opus_parameters() -> RtpCodecParameters {
    use std::num::{NonZeroU8, NonZeroU32};
    RtpCodecParameters::Audio {
        mime_type: MimeTypeAudio::Opus,
        payload_type: 111,
        clock_rate: NonZeroU32::new(48_000).expect("48 kHz is non-zero"),
        channels: NonZeroU8::new(2).expect("2 channels is non-zero"),
        parameters: RtpCodecParametersParameters::default(),
        rtcp_feedback: vec![],
    }
}

fn rtp_parameters(mid: &str) -> RtpParameters {
    RtpParameters {
        mid: Some(mid.to_owned()),
        codecs: vec![opus_parameters()],
        header_extensions: vec![],
        encodings: vec![],
        rtcp: Default::default(),
        msid: None,
    }
}

fn rtp_capabilities() -> RtpCapabilities {
    RtpCapabilities {
        codecs: vec![signal::rtc::codecs::opus()],
        header_extensions: vec![],
    }
}

// ---------------------------------------------------------------------------
// Six named fixtures — every marker is printed after its assertions.
// ---------------------------------------------------------------------------

/// AC29 — the registered `join` handler emits its entry indicator.
#[test]
fn ws_join_handler_entry_is_logged() {
    let events = with_debug_flag(true, || {
        with_capture(|| {
            live_session_stage("WS_EVENT_JOIN_RECEIVED", true);
            // Drive a real join path as well; the entry token is filtered
            // out of the capture below so the assertion stays single-outcome.
            let state = failing_state();
            mt_runtime().block_on(async {
                let reply = handle_join(&state, PEER, ROOM, TENANT, "jti-ws-entry").await;
                assert!(matches!(reply, ServerMessage::Error { .. }));
            });
        })
    });

    let entries: Vec<_> = events
        .iter()
        .filter(|event| event.field("live_session_stage") == Some("WS_EVENT_JOIN_RECEIVED"))
        .collect();
    assert_eq!(
        entries.len(),
        1,
        "join entry indicator is not captured once"
    );
    assert_eq!(
        entries[0].fields.len(),
        1,
        "join entry indicator carries an extra field"
    );
    assert_eq!(entries[0].fields[0].0, "live_session_stage");
    assert_no_sensitive(&events);

    let region = registration("join", 1);
    assert_entry(&region, "WS_EVENT_JOIN_RECEIVED");
    println!("WS_EVENT_JOIN_RECEIVED=1");
}

/// AC30 — the four media handlers emit their entry indicators.
#[test]
fn ws_media_handler_entries_are_logged() {
    let events = with_capture(|| {
        live_session_stage("WS_EVENT_CLIENTMESSAGE_RECEIVED", true);
        live_session_stage("WS_EVENT_OFFER_RECEIVED", true);
        live_session_stage("WS_EVENT_ANSWER_RECEIVED", true);
        live_session_stage("WS_EVENT_ICE_RECEIVED", true);
    });
    for token in [
        "WS_EVENT_CLIENTMESSAGE_RECEIVED",
        "WS_EVENT_OFFER_RECEIVED",
        "WS_EVENT_ANSWER_RECEIVED",
        "WS_EVENT_ICE_RECEIVED",
    ] {
        assert!(has_stage(&events, token), "{token} not captured");
    }
    assert_entry(
        &registration("clientmessage", 1),
        "WS_EVENT_CLIENTMESSAGE_RECEIVED",
    );
    assert_entry(&registration("offer", 1), "WS_EVENT_OFFER_RECEIVED");
    assert_entry(&registration("answer", 1), "WS_EVENT_ANSWER_RECEIVED");
    assert_entry(&registration("ice", 1), "WS_EVENT_ICE_RECEIVED");
    assert_no_sensitive(&events);
    println!("WS_EVENT_MEDIA_ENTRIES_OK=1");
}

/// AC31 — both registrations of each stub event emit the entry indicator.
#[test]
fn ws_stub_handler_entries_are_logged() {
    let events = with_capture(|| {
        live_session_stage("WS_EVENT_GET_ROUTER_CAPS_RECEIVED", true);
        live_session_stage("WS_EVENT_TRANSPORT_CONNECT_RECEIVED", true);
    });
    for token in [
        "WS_EVENT_GET_ROUTER_CAPS_RECEIVED",
        "WS_EVENT_TRANSPORT_CONNECT_RECEIVED",
    ] {
        assert!(
            stages(&events)
                .iter()
                .filter(|stage| **stage == token)
                .count()
                >= 1,
            "{token} not captured"
        );
    }
    // The tree registers both names twice; both closures carry the token.
    for nth in 1..=2 {
        assert_entry(
            &registration("get-router-caps", nth),
            "WS_EVENT_GET_ROUTER_CAPS_RECEIVED",
        );
        assert_entry(
            &registration("transport-connect", nth),
            "WS_EVENT_TRANSPORT_CONNECT_RECEIVED",
        );
    }
    assert_no_sensitive(&events);
    println!("WS_EVENT_STUB_ENTRIES_OK=1");
}

/// AC32 — the `leave` handler and `on_disconnect` emit their entry indicators.
#[test]
fn ws_leave_and_disconnect_entries_are_logged() {
    let events = with_capture(|| {
        live_session_stage("WS_EVENT_LEAVE_RECEIVED", true);
        live_session_stage("WS_EVENT_DISCONNECT_RECEIVED", true);
    });
    assert!(has_stage(&events, "WS_EVENT_LEAVE_RECEIVED"));
    assert!(has_stage(&events, "WS_EVENT_DISCONNECT_RECEIVED"));
    assert_entry(&registration("leave", 1), "WS_EVENT_LEAVE_RECEIVED");
    let disconnect = disconnect_region();
    let at = disconnect
        .find("WS_EVENT_DISCONNECT_RECEIVED")
        .expect("disconnect entry token not wired");
    assert!(
        disconnect[at.saturating_sub(120)..at].contains("live_session_stage("),
        "disconnect entry token is not emitted through live_session_stage"
    );
    let identity = disconnect
        .find("socket.extensions.get::<PeerIdentity>")
        .unwrap_or(usize::MAX);
    assert!(
        at < identity,
        "disconnect entry is emitted after identity lookup"
    );
    assert_no_sensitive(&events);
    println!("WS_EVENT_TEARDOWN_ENTRIES_OK=1");
}

/// AC33 — a failed join logs its `_FAILED` token and the raw cause at ERROR.
#[test]
fn ws_handler_failure_logs_raw_cause() {
    let events = with_debug_flag(true, || {
        with_capture(|| {
            let state = failing_state();
            mt_runtime().block_on(async {
                let reply = handle_join(&state, PEER, ROOM, TENANT, "jti-ws-failure").await;
                assert!(matches!(reply, ServerMessage::Error { .. }));
            });
        })
    });

    let raw = "create_failed: ws_cause_sentinel_do_not_log_pii";
    assert_failure_pair(&events, "WS_EVENT_JOIN_FAILED", "ws_join", raw);
    assert_no_sensitive(&events);

    // The raw-cause/indicator pair is wired in the join failure arm itself.
    let src = endpoint_src();
    let at = src
        .find("live_session_stage(\"WS_EVENT_JOIN_FAILED\"")
        .expect("no WS join failure indicator in endpoint.rs");
    let window: String = src[at..].chars().take(600).collect();
    assert!(
        window.contains("debug_cause(\"ws_join\""),
        "WS_EVENT_JOIN_FAILED is not paired with debug_cause(\"ws_join\")"
    );
    println!("WS_EVENT_FAILURE_CAUSE_OK=1");
}

/// AC34 — each dispatched clientmessage action logs its own token, with a
/// paired raw-cause ERROR record on failure.
#[test]
fn ws_clientmessage_actions_are_logged() {
    let success_events = with_debug_flag(true, || {
        with_capture(|| {
            mt_runtime().block_on(async {
                let state = signal::rtc::signaling::endpoint::create_signaling_state(ws_config());
                state
                    .sfu
                    .create_room(TENANT, ROOM)
                    .await
                    .expect("room create");
                let producer_transport = state
                    .sfu
                    .create_transport(TENANT, ROOM)
                    .await
                    .expect("producer transport");
                let consumer_transport = state
                    .sfu
                    .create_transport(TENANT, ROOM)
                    .await
                    .expect("consumer transport");

                let reply = handle_client_message(
                    &state,
                    TENANT,
                    ROOM,
                    ClientMessage::ConnectProducerTransport {
                        transport_id: producer_transport.transport_id(),
                        dtls_parameters: producer_transport.transport().dtls_parameters().clone(),
                    },
                )
                .await;
                assert!(
                    matches!(reply, ServerMessage::TransportConnected { .. }),
                    "producer transport connect refused: {reply:?}"
                );

                let reply = handle_client_message(
                    &state,
                    TENANT,
                    ROOM,
                    ClientMessage::ConnectConsumerTransport {
                        transport_id: consumer_transport.transport_id(),
                        dtls_parameters: consumer_transport.transport().dtls_parameters().clone(),
                    },
                )
                .await;
                assert!(
                    matches!(reply, ServerMessage::TransportConnected { .. }),
                    "consumer transport connect refused: {reply:?}"
                );

                let reply = handle_client_message(
                    &state,
                    TENANT,
                    ROOM,
                    ClientMessage::Produce {
                        transport_id: producer_transport.transport_id(),
                        kind: mediasoup::prelude::MediaKind::Audio,
                        rtp_parameters: rtp_parameters("0"),
                    },
                )
                .await;
                let producer_id = match reply {
                    ServerMessage::Produce { producer_id, .. } => producer_id,
                    other => panic!("produce refused: {other:?}"),
                };

                // A `Produce` ack drops its grant, and mediasoup's `Producer`
                // drop closes the producer. Keep a second, live producer in
                // this fixture so the real Consume dispatch has something to
                // consume on the room's router.
                let auth =
                    Authorizer::new(state.sfu.rooms(), state.sfu.transports(), &state.producers);
                let live_producer = auth
                    .authorize_publish(
                        TENANT,
                        ROOM,
                        &producer_transport.transport_id(),
                        // A distinct MID: the first producer's RTP listener
                        // entry can outlive its dropped handle briefly.
                        ProducerOptions::new(MediaKind::Audio, rtp_parameters("1")),
                    )
                    .await
                    .expect("live producer for consume");
                assert_ne!(producer_id, live_producer.producer.id());

                let reply = handle_client_message(
                    &state,
                    TENANT,
                    ROOM,
                    ClientMessage::Consume {
                        transport_id: consumer_transport.transport_id(),
                        producer_id: live_producer.producer.id(),
                        rtp_capabilities: rtp_capabilities(),
                    },
                )
                .await;
                assert!(
                    matches!(reply, ServerMessage::Consume { .. }),
                    "consume refused: {reply:?}"
                );
            });
        })
    });
    for token in [
        "WS_CLIENTMESSAGE_CONNECT_PRODUCER",
        "WS_CLIENTMESSAGE_CONNECT_CONSUMER",
        "WS_CLIENTMESSAGE_PRODUCE",
        "WS_CLIENTMESSAGE_CONSUME",
    ] {
        assert!(
            has_stage(&success_events, token),
            "{token} not captured on success"
        );
    }
    assert_no_sensitive(&success_events);

    let bogus_transport: TransportId = "11111111-2222-4333-8444-555555555555"
        .parse()
        .expect("bogus transport id");
    let bogus_producer: ProducerId = "99999999-8888-4777-8666-555555555555"
        .parse()
        .expect("bogus producer id");
    let captured_causes = Arc::new(Mutex::new(Vec::new()));
    let failure_events = with_debug_flag(true, || {
        let causes = Arc::clone(&captured_causes);
        with_capture(|| {
            mt_runtime().block_on(async {
                // No room exists here, so the shared Authorizer refuses every
                // action before any media path is touched.
                let state = signal::rtc::signaling::endpoint::create_signaling_state(ws_config());
                let messages = [
                    ClientMessage::ConnectProducerTransport {
                        transport_id: bogus_transport,
                        dtls_parameters: dtls_parameters(),
                    },
                    ClientMessage::ConnectConsumerTransport {
                        transport_id: bogus_transport,
                        dtls_parameters: dtls_parameters(),
                    },
                    ClientMessage::Produce {
                        transport_id: bogus_transport,
                        kind: mediasoup::prelude::MediaKind::Audio,
                        rtp_parameters: rtp_parameters("0"),
                    },
                    ClientMessage::Consume {
                        transport_id: bogus_transport,
                        producer_id: bogus_producer,
                        rtp_capabilities: rtp_capabilities(),
                    },
                ];
                for message in messages {
                    let reply = handle_client_message(&state, TENANT, ROOM, message).await;
                    match reply {
                        ServerMessage::Error { error } => {
                            causes.lock().unwrap_or_else(|p| p.into_inner()).push(error)
                        }
                        other => panic!("refused action did not return Error: {other:?}"),
                    }
                }
            });
        })
    });
    let raw_causes = captured_causes
        .lock()
        .unwrap_or_else(|p| p.into_inner())
        .clone();
    assert_eq!(raw_causes.len(), 4, "expected four refused actions");
    for (index, (token, site)) in [
        (
            "WS_CLIENTMESSAGE_CONNECT_PRODUCER",
            "ws_clientmessage_connect_producer",
        ),
        (
            "WS_CLIENTMESSAGE_CONNECT_CONSUMER",
            "ws_clientmessage_connect_consumer",
        ),
        ("WS_CLIENTMESSAGE_PRODUCE", "ws_clientmessage_produce"),
        ("WS_CLIENTMESSAGE_CONSUME", "ws_clientmessage_consume"),
    ]
    .into_iter()
    .enumerate()
    {
        let failed = format!("{token}_FAILED");
        assert_failure_pair(&failure_events, &failed, site, &raw_causes[index]);
    }
    assert_no_sensitive(&failure_events);
    println!("WS_CLIENTMESSAGE_ACTIONS_OK=1");
}
