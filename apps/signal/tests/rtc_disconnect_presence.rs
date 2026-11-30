//! TKT-410b — hermetic abrupt-disconnect presence bars.
//!
//! No NATS, DB, port, credential or socket server: the room lifecycle is the
//! in-memory port, the publisher is the in-memory recorder behind the
//! `PresencePublisher` seam, and the emit under test is the same
//! `publish_disconnect_presence` function the `on_disconnect` caller invokes
//! with the `PeerDisposal` returned by `dispose_peer`.
//!
//! Pass bars (each marker is printed only after its assertions pass):
//!   `cargo test -p signal --test rtc_disconnect_presence <case> -- --nocapture`
//!   contains `DISCONNECT_PRESENCE_PUBLISHED_ONCE=1`,
//!   `DISCONNECT_PRESENCE_PUBLISH_COUNT=0`, or
//!   `PRESENCE_CARRIER_CLOSED=1` respectively.

use std::sync::Arc;

use mediasoup::prelude::ProducerId;
use signal::rtc::authorize::ProducerKind;
use signal::rtc::producer_discovery::{InMemoryProducerDiscovery, on_produce, on_removal_if_any};
use signal::rtc::signaling::endpoint::{
    ServerMessage, create_signaling_state, dispose_peer, handle_join, handle_leave,
    publish_disconnect_presence,
};
use signal::rtc::signaling::{
    InMemoryPresencePublisher, PresenceKind, SignalingConfig, live_session_msg_id_header,
};

const TENANT: &str = "tenant-410b";
const ROOM: &str = "booking-410b";
const PEER: &str = "opaque-peer-410b";

fn test_config() -> SignalingConfig {
    SignalingConfig {
        turn_secret: "disconnect-presence-test-secret".to_owned(),
        ..SignalingConfig::default()
    }
}

// AC1 — a real abrupt disconnect (verified join, no client `leave`) emits
// exactly one leave carrier. The join's own carrier goes to the state's
// original recorder so the counted carrier is the disconnect emit only.
#[tokio::test(flavor = "multi_thread")]
async fn abrupt_disconnect_publishes_exactly_one_session_left() {
    let publisher = Arc::new(InMemoryPresencePublisher::new());
    let mut state = create_signaling_state(test_config());

    let joined = handle_join(&state, PEER, ROOM, TENANT, "jti-disconnect").await;
    assert!(
        matches!(joined, ServerMessage::Join { .. }),
        "verified join succeeded"
    );
    state.presence_publisher = publisher.clone();
    assert!(publisher.is_empty(), "fresh recorder before disconnect");

    let disposal = dispose_peer(&state, TENANT, ROOM, PEER);
    assert!(disposal.room.is_ok(), "a real leave must succeed");
    publish_disconnect_presence(&state, &disposal, TENANT, ROOM, PEER).await;

    assert_eq!(
        publisher.len(),
        1,
        "exactly one carrier on an abrupt disconnect"
    );
    assert_eq!(
        publisher.events()[0].payload["kind"],
        PresenceKind::Leave.as_str()
    );
    println!("DISCONNECT_PRESENCE_PUBLISHED_ONCE=1");
}

// AC2 — success-only rule: a refused / no-op disposal emits nothing, and a
// real `leave` followed by the socket disconnect emits zero ADDITIONAL
// carriers (the second disposal is `Err(PeerNotInRoom)`).
#[tokio::test(flavor = "multi_thread")]
async fn refused_disposal_publishes_no_presence() {
    let publisher = Arc::new(InMemoryPresencePublisher::new());
    let mut state = create_signaling_state(test_config());
    state.presence_publisher = publisher.clone();

    // (A) a never-joined peer is refused by the in-memory room lifecycle.
    let unknown = "never-joined-410b";
    let refused = dispose_peer(&state, TENANT, ROOM, unknown);
    assert!(refused.room.is_err(), "never-joined disposal is refused");
    publish_disconnect_presence(&state, &refused, TENANT, ROOM, unknown).await;
    assert!(publisher.is_empty(), "a refused disposal publishes nothing");

    // (B) join, real `leave`, then the abrupt socket close.
    let joined = handle_join(&state, PEER, ROOM, TENANT, "jti-leave-then-disconnect").await;
    assert!(
        matches!(joined, ServerMessage::Join { .. }),
        "verified join succeeded"
    );
    let left = handle_leave(&state, TENANT, ROOM, PEER).await;
    assert!(
        matches!(left, ServerMessage::Leave { .. }),
        "real leave succeeded"
    );
    let after_leave = publisher.len();
    assert_eq!(after_leave, 2, "join + leave each publish exactly once");

    let disposal = dispose_peer(&state, TENANT, ROOM, PEER);
    assert!(disposal.room.is_err(), "leave already removed the peer");
    publish_disconnect_presence(&state, &disposal, TENANT, ROOM, PEER).await;
    assert_eq!(
        publisher.len(),
        after_leave,
        "no double publish after a real leave"
    );

    println!("DISCONNECT_PRESENCE_PUBLISH_COUNT=0");
}

// TKT-207aj — a refused leave still forgets the owner's producers and the
// async clearing emit fires. The peer never joined, so `room_lifecycle.leave`
// returns `Err(PeerNotInRoom)`; cleanup and the tombstone are unconditional.
#[tokio::test(flavor = "multi_thread")]
async fn refused_leave_still_forgets_producers_and_emits_tombstone() {
    let state = create_signaling_state(test_config());
    let producer_id: ProducerId = "00000000-0000-4000-8000-000000000099"
        .parse()
        .expect("well-formed producer id");
    state.producers.record(
        producer_id,
        TENANT,
        signal::rtc::room_map::RoomId::new(ROOM),
        Some(PEER),
        ProducerKind::Video,
    );
    state
        .peer_transports
        .aliases
        .insert(TENANT, ROOM, PEER, "opaque-alias");

    let port = InMemoryProducerDiscovery::new();
    on_produce(
        TENANT,
        ROOM,
        &state.producers,
        &state.peer_transports.aliases,
        &port,
    )
    .await
    .expect("produce snapshot");
    assert_eq!(port.last_payload().expect("snapshot").producers.len(), 1);

    let disposal = dispose_peer(&state, TENANT, ROOM, PEER);
    assert!(
        disposal.room.is_err(),
        "a never-joined peer's leave is refused"
    );
    assert_eq!(
        disposal.producers_removed,
        vec![producer_id],
        "the refused disposal still records the removed id"
    );
    assert!(
        state.producers.tenant_room_of(&producer_id).is_none(),
        "the stale registry entry is gone"
    );

    let emitted = on_removal_if_any(
        &disposal.producers_removed,
        TENANT,
        ROOM,
        &state.producers,
        &state.peer_transports.aliases,
        &port,
    )
    .await
    .expect("removal emit");
    assert!(emitted, "a non-empty removal set fires the emit");
    assert!(
        port.last_payload().expect("tombstone").producers.is_empty(),
        "the last producer's removal carries the empty tombstone"
    );
    println!("REFUSED_LEAVE_PRODUCERS_FORGOTTEN=1");
}

// AC3 — the disconnect carrier is the closed four-field shape with the
// pinned subject and headers: no new field, no uuid parse, no PII.
#[tokio::test(flavor = "multi_thread")]
async fn disconnect_presence_carrier_is_closed_four_field() {
    let publisher = Arc::new(InMemoryPresencePublisher::new());
    let mut state = create_signaling_state(test_config());

    let joined = handle_join(&state, PEER, ROOM, TENANT, "jti-carrier").await;
    assert!(
        matches!(joined, ServerMessage::Join { .. }),
        "verified join succeeded"
    );
    state.presence_publisher = publisher.clone();
    let disposal = dispose_peer(&state, TENANT, ROOM, PEER);
    assert!(disposal.room.is_ok(), "a real leave must succeed");
    publish_disconnect_presence(&state, &disposal, TENANT, ROOM, PEER).await;

    let events = publisher.events();
    assert_eq!(events.len(), 1, "one closed carrier");
    let carrier = &events[0];
    assert_eq!(
        carrier.subject,
        format!("live.session.presence.{TENANT}.{ROOM}")
    );
    let object = carrier.payload.as_object().expect("closed JSON object");
    assert_eq!(object.len(), 4, "exactly four payload fields");
    for key in ["tenant_id", "booking_id", "participant_id", "kind"] {
        assert!(object.contains_key(key), "missing carrier key {key}");
    }
    assert_eq!(object["tenant_id"], TENANT);
    assert_eq!(object["booking_id"], ROOM);
    assert_eq!(object["participant_id"], PEER);
    assert_eq!(object["kind"], PresenceKind::Leave.as_str());
    for forbidden in ["email", "name", "token", "ticket", "jti", "credential"] {
        assert!(
            !object.contains_key(forbidden),
            "carrier leaked {forbidden}"
        );
    }
    assert_eq!(carrier.headers["tenant_id"], TENANT);
    assert_eq!(
        carrier.headers["event_type"],
        PresenceKind::Leave.event_type()
    );
    assert_eq!(
        carrier.headers[live_session_msg_id_header()],
        format!("presence:{ROOM}:{PEER}:leave")
    );

    println!("PRESENCE_CARRIER_CLOSED=1");
}
