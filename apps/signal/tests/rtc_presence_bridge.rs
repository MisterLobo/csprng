//! TKT-207ah — hermetic presence bridge bars. No live NATS, Postgres or
//! workflow-server venue: the publisher is an in-memory recorder behind the
//! `PresencePublisher` port, and join/leave are driven through the real
//! endpoint handlers with an in-process SFU.
//!
//! Pass bars:
//!   AC1  `cargo test -p signal --test rtc_presence_bridge -- --nocapture`
//!        contains `PRESENCE_EMIT_JOIN_LEAVE`
//!   AC2  same run contains `PRESENCE_SUBJECT_AND_PAYLOAD_CLOSED`
//!   AC14 `cargo test -p signal --test rtc_presence_bridge
//!         TestPresenceNoEmitOnFailedJoinOrRefusedLeave -- --nocapture`
//!        contains `PRESENCE_NO_EMIT_ON_FAILED_JOIN_OR_REFUSED_LEAVE`

use std::sync::Arc;

use async_trait::async_trait;
use signal::rtc::Sfu;
use signal::rtc::authorize::ProducerRegistry;
use signal::rtc::signaling::endpoint::{ServerMessage, create_signaling_state, dispose_peer, handle_join, handle_leave};
use signal::rtc::signaling::room_lifecycle::{LeaveResult, RoomLifecycleError};
use signal::rtc::signaling::{
    InMemoryPresencePublisher, RoomLifecyclePort, SignalingConfig, SignalingState,
};

const TENANT: &str = "tenant-207ah";
const BOOKING: &str = "booking-207ah";
const PEER: &str = "opaque-peer-207ah";

/// A lifecycle double: every error branch of `handle_join` and the
/// `Err(PeerNotInRoom)` leave branch can be driven without a venue.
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

/// Construct the state directly so each refusal path can be isolated.
fn state_with(
    config: SignalingConfig,
    lifecycle: Arc<dyn RoomLifecyclePort>,
    publisher: Arc<dyn signal::rtc::signaling::PresencePublisher>,
) -> SignalingState {
    use signal::rtc::RtcConfig;
    use signal::rtc::signaling::ice::IceTrickle;
    use signal::rtc::signaling::offer_answer::OfferAnswerState;
    use signal::rtc::signaling::{
        OriginAllowlist, TicketValidator, TurnMinter, TurnRevoker, endpoint::PeerTransports,
    };

    let sfu = Arc::new(Sfu::new(RtcConfig::default()));
    SignalingState {
        validator: Arc::new(TicketValidator::new(&config)),
        origin_allowlist: Arc::new(OriginAllowlist::empty()),
        room_lifecycle: lifecycle,
        offer_answer: Arc::new(OfferAnswerState::new()),
        ice: Arc::new(IceTrickle::new()),
        turn_minter: Arc::new(TurnMinter::new(config.clone())),
        turn_revoker: Arc::new(TurnRevoker::new()),
        config: Arc::new(config),
        sfu,
        producers: Arc::new(ProducerRegistry::new()),
        peer_transports: Arc::new(PeerTransports::default()),
        presence_publisher: publisher,
    }
}

fn join_config() -> SignalingConfig {
    SignalingConfig {
        turn_secret: "presence-bridge-test-secret".to_owned(),
        ..SignalingConfig::default()
    }
}

/// AC1 — the successful `ServerMessage::Join` return and an
/// `Ok(LeaveResult::…)` from `handle_leave` each publish exactly once;
/// a refused join and a refused leave publish nothing.
async fn presence_emit_join_leave() {
    let publisher = Arc::new(InMemoryPresencePublisher::new());
    let mut state = create_signaling_state(join_config());
    state.presence_publisher = publisher.clone();

    let joined = handle_join(&state, PEER, BOOKING, TENANT, "jti-join").await;
    assert!(matches!(joined, ServerMessage::Join { .. }), "join succeeded");
    assert_eq!(publisher.len(), 1, "one publish on successful join");
    assert_eq!(publisher.events()[0].payload["kind"], "join");

    let left = handle_leave(&state, TENANT, BOOKING, PEER).await;
    assert!(matches!(left, ServerMessage::Leave { .. }), "leave succeeded");
    assert_eq!(publisher.len(), 2, "one publish on successful leave");
    assert_eq!(publisher.events()[1].payload["kind"], "leave");

    // A failed join (room lifecycle refused) and a refused leave
    // (PeerNotInRoom) publish nothing at all.
    let refusal_publisher = Arc::new(InMemoryPresencePublisher::new());
    let refusal = state_with(
        join_config(),
        Arc::new(FakeLifecycle {
            join: Err(RoomLifecycleError::CreateFailed("refused".into())),
            leave: Err(RoomLifecycleError::PeerNotInRoom {
                room_id: BOOKING.into(),
                peer_id: PEER.into(),
            }),
        }),
        refusal_publisher.clone(),
    );
    assert!(matches!(
        handle_join(&refusal, PEER, BOOKING, TENANT, "jti-refused").await,
        ServerMessage::Error { .. }
    ));
    assert!(matches!(
        handle_leave(&refusal, TENANT, BOOKING, PEER).await,
        ServerMessage::Error { .. }
    ));
    assert!(refusal_publisher.is_empty(), "no publish on a refusal");
}

/// AC2 — exact subject, closed four-key payload, pinned headers and no PII.
async fn presence_subject_and_payload_closed() {
    let publisher = Arc::new(InMemoryPresencePublisher::new());
    let mut state = create_signaling_state(join_config());
    state.presence_publisher = publisher.clone();

    let _ = handle_join(&state, PEER, BOOKING, TENANT, "jti-carrier").await;
    let _ = handle_leave(&state, TENANT, BOOKING, PEER).await;

    let events = publisher.events();
    assert_eq!(events.len(), 2);
    let join = &events[0];
    let leave = &events[1];
    for carrier in &events {
        assert_eq!(
            carrier.subject,
            format!("live.session.presence.{TENANT}.{BOOKING}")
        );
        let object = carrier.payload.as_object().expect("closed JSON object");
        assert_eq!(object.len(), 4, "exactly four payload fields");
        for key in ["tenant_id", "booking_id", "participant_id", "kind"] {
            assert!(object.contains_key(key), "missing carrier key {key}");
        }
        assert_eq!(object["tenant_id"], TENANT);
        assert_eq!(object["booking_id"], BOOKING);
        assert_eq!(object["participant_id"], PEER);
        assert_eq!(carrier.headers.get("tenant_id"), Some(&TENANT.to_owned()));
        // No display identity, mint material, peer count or timestamp.
        for forbidden in [
            "name",
            "email",
            "role",
            "ticket",
            "token",
            "peer_count",
            "count",
            "timestamp",
            "session_id",
        ] {
            assert!(!object.contains_key(forbidden), "PII key {forbidden}");
        }
    }
    assert_eq!(join.payload["kind"], "join");
    assert_eq!(leave.payload["kind"], "leave");
    assert_eq!(
        join.headers.get("event_type"),
        Some(&"SessionPresenceJoined".to_owned())
    );
    assert_eq!(
        leave.headers.get("event_type"),
        Some(&"SessionPresenceLeft".to_owned())
    );
    assert_eq!(
        join.headers.get("Nats-Msg-Id"),
        Some(&format!("presence:{BOOKING}:{PEER}:join"))
    );
    assert_eq!(
        leave.headers.get("Nats-Msg-Id"),
        Some(&format!("presence:{BOOKING}:{PEER}:leave"))
    );
}

/// AC14 — no carrier from any `handle_join` error branch or from a
/// refused leave; `on_disconnect`'s shared disposal path is excluded.
#[allow(non_snake_case)]
async fn TestPresenceNoEmitOnFailedJoinOrRefusedLeave() {
    // (1) room_lifecycle.join refused — the first error return.
    let first = Arc::new(InMemoryPresencePublisher::new());
    let state = state_with(
        join_config(),
        Arc::new(FakeLifecycle {
            join: Err(RoomLifecycleError::CreateFailed("no room".into())),
            leave: Err(RoomLifecycleError::PeerNotInRoom {
                room_id: BOOKING.into(),
                peer_id: PEER.into(),
            }),
        }),
        first.clone(),
    );
    assert!(matches!(
        handle_join(&state, PEER, BOOKING, TENANT, "jti-1").await,
        ServerMessage::Error { .. }
    ));
    assert!(first.is_empty(), "a failed room join emitted presence");

    // (2) TURN mint refused — the mint error return. The lifecycle is
    // successful here so the refusal is specifically the empty secret.
    let second = Arc::new(InMemoryPresencePublisher::new());
    let state = state_with(
        SignalingConfig::default(), // turn_secret is empty
        Arc::new(FakeLifecycle {
            join: Ok("router-fake".into()),
            leave: Err(RoomLifecycleError::PeerNotInRoom {
                room_id: BOOKING.into(),
                peer_id: PEER.into(),
            }),
        }),
        second.clone(),
    );
    assert!(matches!(
        handle_join(&state, PEER, BOOKING, TENANT, "jti-2").await,
        ServerMessage::Error { .. }
    ));
    assert!(second.is_empty(), "a failed TURN mint emitted presence");

    // (3)/(4) both transport-creation error returns share the same
    // no-route refusal: the fake lifecycle reports a router id but no
    // real router exists in the SFU, so `create_transport` fails before
    // any transport is recorded. Neither branch can reach the publish
    // tail, which sits after the successful Join construction.
    let third = Arc::new(InMemoryPresencePublisher::new());
    let state = state_with(
        join_config(),
        Arc::new(FakeLifecycle {
            join: Ok("router-fake".into()),
            leave: Err(RoomLifecycleError::PeerNotInRoom {
                room_id: BOOKING.into(),
                peer_id: PEER.into(),
            }),
        }),
        third.clone(),
    );
    assert!(matches!(
        handle_join(&state, PEER, BOOKING, TENANT, "jti-3").await,
        ServerMessage::Error { .. }
    ));
    assert!(third.is_empty(), "a failed transport create emitted presence");

    // (5) Err(PeerNotInRoom) from handle_leave.
    assert!(matches!(
        handle_leave(&state, TENANT, BOOKING, PEER).await,
        ServerMessage::Error { .. }
    ));
    assert!(third.is_empty(), "a refused leave emitted presence");

    // (6) the abrupt-close disposal shared with on_disconnect never
    // publishes (disclosed exclusion, Risk R6).
    dispose_peer(&state, TENANT, BOOKING, PEER);
    assert!(third.is_empty(), "on_disconnect disposal emitted presence");
}

/// Minimal dispatcher (harness = false; see Cargo.toml). The named async
/// tests above are unchanged: their assertions run first and a marker is
/// emitted only after the matching assertions pass. Writes ignore a closed
/// pipe so `grep -q` in the AC bars cannot turn a green test into a broken-
/// pipe panic. A positional filter selects one test for the AC14 bar.
fn emit_markers(markers: &[&str]) {
    use std::io::Write;
    let mut out = std::io::stdout().lock();
    for marker in markers {
        let _ = writeln!(out, "{marker}");
    }
    let _ = out.flush();
}

fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();
    let only = args.iter().find(|arg| !arg.starts_with('-'));
    let runtime = tokio::runtime::Builder::new_multi_thread()
        .enable_all()
        .build()
        .expect("presence bridge test runtime");

    if only.is_some_and(|name| name == "TestPresenceNoEmitOnFailedJoinOrRefusedLeave") {
        runtime.block_on(TestPresenceNoEmitOnFailedJoinOrRefusedLeave());
        emit_markers(&["PRESENCE_NO_EMIT_ON_FAILED_JOIN_OR_REFUSED_LEAVE"]);
    } else {
        runtime.block_on(presence_emit_join_leave());
        runtime.block_on(presence_subject_and_payload_closed());
        runtime.block_on(TestPresenceNoEmitOnFailedJoinOrRefusedLeave());
        emit_markers(&[
            "PRESENCE_EMIT_JOIN_LEAVE",
            "PRESENCE_SUBJECT_AND_PAYLOAD_CLOSED",
            "PRESENCE_NO_EMIT_ON_FAILED_JOIN_OR_REFUSED_LEAVE",
        ]);
    }
}
