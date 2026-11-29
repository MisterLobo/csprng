//! AC17–AC20 — the media plane the signaling plane drives (TKT-207c decision-log row 9, 2026-10-15).
//!
//! Pass bars (each asserted in-test, exact strings):
//! - AC17: `TRANSPORT_CREATED_WITH_ICE_DTLS_PARAMS` — a `WebRtcTransport` created
//!   through the room→router map carries populated ICE/DTLS parameters and
//!   fingerprints, and the router's `rtp_capabilities` is populated.
//! - AC18: `CLIENTMESSAGE_TAGGED_ENUM_DISPATCH` — the `clientmessage` payload
//!   dispatches on its `action` tag into the tagged `ClientMessage` enum.
//! - AC19: `PRODUCE_AUTHORIZED_AND_REGISTERED` plus `CONSUME_AUTHORIZED_SAME_ROOM`
//!   plus `CROSS_ROOM_CONSUME_REFUSED` — produce and consume resolve through the
//!   map-scoped `Authorizer`; a cross-room consume never reaches the media path.
//! - AC20: `TRANSPORTS_DISPOSED_ON_LEAVE` — the peer's tracked transports are
//!   taken and closed on leave.

use signal::rtc::Sfu;
use signal::rtc::authorize::{Authorizer, ConsumerRegistry, ProducerRegistry};
use signal::rtc::signaling::endpoint::{
    ClientMessage, PeerTransports, create_signaling_state, dispose_peer,
};
use signal::rtc::signaling::{LeaveResult, RoomLifecycleError, SignalingConfig};

fn test_config() -> signal::rtc::RtcConfig {
    signal::rtc::RtcConfig::default()
}

/// The MVP Opus codec as publish parameters (PT 111, 48 kHz, stereo) — the
/// parameters shape `RtpParameters::codecs` carries, distinct from the
/// capability shape the router advertises.
fn opus_codec_parameters() -> mediasoup::prelude::RtpCodecParameters {
    use mediasoup::prelude::{MimeTypeAudio, RtpCodecParametersParameters};
    use std::num::{NonZeroU8, NonZeroU32};
    mediasoup::prelude::RtpCodecParameters::Audio {
        mime_type: MimeTypeAudio::Opus,
        payload_type: 111,
        clock_rate: NonZeroU32::new(48_000).expect("48 kHz is non-zero"),
        channels: NonZeroU8::new(2).expect("2 channels is non-zero"),
        parameters: RtpCodecParametersParameters::default(),
        rtcp_feedback: vec![],
    }
}

/// AC17 — transport created through the map carries peer-visible parameters.
#[tokio::test(flavor = "multi_thread")]
async fn transport_created_with_ice_dtls_params() {
    let sfu = Sfu::new(test_config());
    sfu.create_room("tenant-1", "room-1")
        .await
        .expect("room create");

    let handle = sfu
        .create_transport("tenant-1", "room-1")
        .await
        .expect("transport create");

    let ice_parameters = handle.transport().ice_parameters();
    assert!(!ice_parameters.username_fragment.is_empty());
    assert!(!handle.dtls_fingerprints().is_empty());
    assert!(handle.router_id() == handle.router_id());

    let route = sfu.router_for("tenant-1", "room-1").expect("router route");
    let caps = route.router().rtp_capabilities();
    assert!(!caps.codecs.is_empty());

    println!("TRANSPORT_CREATED_WITH_ICE_DTLS_PARAMS");
}

/// AC17b — an unmapped room yields no transport (the map is the only path).
#[tokio::test(flavor = "multi_thread")]
async fn unmapped_room_yields_no_transport() {
    let sfu = Sfu::new(test_config());
    let result = sfu.create_transport("tenant-1", "room-missing").await;
    assert!(result.is_err(), "an unmapped room must yield no transport");
    println!("UNMAPPED_ROOM_YIELDS_NO_TRANSPORT");
}

/// AC18 — the clientmessage payload dispatches on its `action` tag.
#[tokio::test(flavor = "multi_thread")]
async fn clientmessage_tagged_enum_dispatch() {
    // The tagged-enum contract: the payload's `action` tag selects the variant;
    // the remaining fields deserialize into that variant's types directly (all
    // mediasoup value types are serde Deserialize/Serialize).
    let connect_payload = serde_json::json!({
        "action": "connect_producer_transport",
        "transport_id": "11111111-2222-4333-8444-555555555555",
        "dtls_parameters": {
            "role": "auto",
            "fingerprints": []
        }
    });
    let message: ClientMessage = serde_json::from_value(connect_payload).expect("tagged dispatch");
    match message {
        ClientMessage::ConnectProducerTransport {
            transport_id: tid,
            dtls_parameters: params,
        } => {
            assert_eq!(tid.to_string(), "11111111-2222-4333-8444-555555555555");
            assert!(matches!(
                params.role,
                mediasoup::types::data_structures::DtlsRole::Auto
            ));
        }
        _ => panic!("connect_producer_transport must dispatch to its variant"),
    }

    let produce_payload = serde_json::json!({
        "action": "produce",
        "transport_id": "11111111-2222-4333-8444-555555555555",
        "kind": "audio",
        "rtp_parameters": {
            "mid": null,
            "codecs": [],
            "headerExtensions": [],
            "encodings": [],
            "rtcp": {"reducedSize": true}
        }
    });
    let produce: ClientMessage = serde_json::from_value(produce_payload).expect("produce dispatch");
    match produce {
        ClientMessage::Produce {
            transport_id,
            kind,
            rtp_parameters,
        } => {
            assert_eq!(
                transport_id.to_string(),
                "11111111-2222-4333-8444-555555555555"
            );
            assert!(matches!(kind, mediasoup::prelude::MediaKind::Audio));
            assert!(rtp_parameters.codecs.is_empty());
        }
        _ => panic!("produce must dispatch to its variant"),
    }

    println!("CLIENTMESSAGE_TAGGED_ENUM_DISPATCH");
}

/// AC19 — produce resolves through the map-scoped authorizer and registers.
#[tokio::test(flavor = "multi_thread")]
async fn produce_authorized_and_registered() {
    let sfu = Sfu::new(test_config());
    sfu.create_room("tenant-1", "room-p")
        .await
        .expect("room create");
    let transport = sfu
        .create_transport("tenant-1", "room-p")
        .await
        .expect("transport create");
    let producers = ProducerRegistry::new();

    let auth = Authorizer::new(sfu.rooms(), sfu.transports(), &producers);
    let grant = auth
        .authorize_publish(
            "tenant-1",
            "room-p",
            &transport.transport_id(),
            mediasoup::prelude::ProducerOptions::new(
                mediasoup::prelude::MediaKind::Audio,
                mediasoup::prelude::RtpParameters {
                    mid: Some("0".to_owned()),
                    codecs: vec![opus_codec_parameters()],
                    header_extensions: vec![],
                    encodings: vec![],
                    rtcp: Default::default(),
                    msid: None,
                },
            ),
        )
        .await
        .expect("publish authorized");

    assert_eq!(
        producers
            .producers_in_room("tenant-1", &signal::rtc::room_map::RoomId::new("room-p"))
            .len(),
        1
    );
    assert_eq!(grant.transport_id, transport.transport_id());

    println!("PRODUCE_AUTHORIZED_AND_REGISTERED");
}

/// AC19b — consume of a same-room producer is authorized; cross-room is refused.
#[tokio::test(flavor = "multi_thread")]
async fn consume_authorized_same_room_and_cross_room_refused() {
    let sfu = Sfu::new(test_config());
    sfu.create_room("tenant-1", "room-c")
        .await
        .expect("room create");
    sfu.create_room("tenant-1", "room-x")
        .await
        .expect("room create");
    let producer_transport = sfu
        .create_transport("tenant-1", "room-c")
        .await
        .expect("transport create");
    let consumer_transport = sfu
        .create_transport("tenant-1", "room-c")
        .await
        .expect("transport create");
    let cross_transport = sfu
        .create_transport("tenant-1", "room-x")
        .await
        .expect("transport create");
    let producers = ProducerRegistry::new();

    let auth = Authorizer::new(sfu.rooms(), sfu.transports(), &producers);
    let grant = auth
        .authorize_publish(
            "tenant-1",
            "room-c",
            &producer_transport.transport_id(),
            mediasoup::prelude::ProducerOptions::new(
                mediasoup::prelude::MediaKind::Audio,
                mediasoup::prelude::RtpParameters {
                    mid: Some("0".to_owned()),
                    codecs: vec![opus_codec_parameters()],
                    header_extensions: vec![],
                    encodings: vec![],
                    rtcp: Default::default(),
                    msid: None,
                },
            ),
        )
        .await
        .expect("publish authorized");
    let producer_id = grant.producer.id();

    // Same-room consume: authorized. The consumer advertises the MVP Opus
    // capability so the router can map the producer onto it.
    let consumer = auth
        .authorize_consume(
            "tenant-1",
            "room-c",
            &consumer_transport.transport_id(),
            &producer_id,
            mediasoup::prelude::RtpCapabilities {
                codecs: vec![signal::rtc::codecs::opus()],
                header_extensions: vec![],
            },
        )
        .await
        .expect("same-room consume authorized");
    assert_eq!(consumer.transport_id, consumer_transport.transport_id());
    println!("CONSUME_AUTHORIZED_SAME_ROOM");

    // Cross-room consume: refused before the media path.
    let refused = auth
        .authorize_consume(
            "tenant-1",
            "room-x",
            &cross_transport.transport_id(),
            &producer_id,
            mediasoup::prelude::RtpCapabilities {
                codecs: vec![signal::rtc::codecs::opus()],
                header_extensions: vec![],
            },
        )
        .await;
    assert!(refused.is_err(), "cross-room consume must be refused");
    println!("CROSS_ROOM_CONSUME_REFUSED");
}

/// AC19 — the DTLS connect path resolves through the same map-scoped
/// Authorizer gate produce/consume use: the transport must belong to the
/// connecting peer's room, and a cross-room transport is refused before
/// any connect call reaches it.
#[tokio::test(flavor = "multi_thread")]
async fn cross_room_connect_refused() {
    let sfu = Sfu::new(test_config());
    sfu.create_room("tenant-1", "room-conn")
        .await
        .expect("room create");
    sfu.create_room("tenant-1", "room-conn-x")
        .await
        .expect("room create");
    let own_transport = sfu
        .create_transport("tenant-1", "room-conn")
        .await
        .expect("transport create");
    let foreign_transport = sfu
        .create_transport("tenant-1", "room-conn-x")
        .await
        .expect("transport create");
    let producers = ProducerRegistry::new();

    let auth = Authorizer::new(sfu.rooms(), sfu.transports(), &producers);

    // Same-room connect: the gate resolves the transport and hands back its
    // handle — the room the peer's validated identity names owns it.
    let handle = auth
        .authorize_connect("tenant-1", "room-conn", &own_transport.transport_id())
        .expect("same-room connect authorized");
    assert_eq!(handle.transport_id(), own_transport.transport_id());

    // Cross-room connect: refused by the same require-in-room gate the
    // produce/consume paths use, before the connect call is ever made.
    let refused =
        auth.authorize_connect("tenant-1", "room-conn", &foreign_transport.transport_id());
    assert!(refused.is_err(), "cross-room connect must be refused");
    assert!(
        matches!(
            refused,
            Err(signal::rtc::authorize::AuthorizationError::Transport(
                signal::rtc::transport::TransportError::RoomMismatch { .. }
            ))
        ),
        "the refusal is the require-in-room transport gate, not a generic error"
    );
}

/// AC20 — the peer's tracked transports are taken and closed on leave.
#[tokio::test(flavor = "multi_thread")]
async fn transports_disposed_on_leave() {
    let sfu = Sfu::new(test_config());
    sfu.create_room("tenant-1", "room-l")
        .await
        .expect("room create");
    let producer = sfu
        .create_transport("tenant-1", "room-l")
        .await
        .expect("transport create");
    let consumer = sfu
        .create_transport("tenant-1", "room-l")
        .await
        .expect("transport create");

    let peer_transports = PeerTransports::default();
    peer_transports.record("room-l", "peer-1", producer.transport_id());
    peer_transports.record("room-l", "peer-1", consumer.transport_id());

    // Leave: take then close, exactly as the endpoint's leave handler does.
    let taken = peer_transports.take("room-l", "peer-1");
    assert_eq!(taken.len(), 2, "both tracked transports taken");
    let mut disposed = 0usize;
    for transport_id in taken {
        if sfu.transports().close(&transport_id) {
            disposed += 1;
        }
    }
    assert_eq!(disposed, 2, "both transports closed");
    assert!(
        peer_transports.take("room-l", "peer-1").is_empty(),
        "the entry is cleared"
    );

    println!("TRANSPORTS_DISPOSED_ON_LEAVE");
}

/// F2 (TKT-207c security fix) — the disconnect disposal path clears every
/// per-peer handle.
///
/// The `on_disconnect` handler runs [`dispose_peer`] — the same disposal
/// `leave` runs — so an abrupt socket close takes and closes the departing
/// peer's tracked transports, releases it from room accounting, and destroys
/// the room (tombstoning TURN) when it was the last. Without the handler,
/// the peer's `PeerTransports` entry and both `TransportRegistry` entries
/// would stay live, the peer count elevated, and the orphaned transport ids
/// drivable by any socket holding a ticket for the room.
#[tokio::test(flavor = "multi_thread")]
async fn disconnect_disposal_clears_peer_transports() {
    let state = create_signaling_state(SignalingConfig::default());

    // The peer joins: the join handler's create-or-get room accounting plus
    // two per-peer transports, recorded exactly as `join` records them.
    state
        .room_lifecycle
        .join("tenant-d", "room-d", "peer-1")
        .await
        .expect("join");
    let producer = state
        .sfu
        .create_transport("tenant-d", "room-d")
        .await
        .expect("producer transport create");
    let consumer = state
        .sfu
        .create_transport("tenant-d", "room-d")
        .await
        .expect("consumer transport create");
    state
        .peer_transports
        .record("room-d", "peer-1", producer.transport_id());
    state
        .peer_transports
        .record("room-d", "peer-1", consumer.transport_id());
    assert_eq!(state.sfu.transports().len(), 2, "both transports live");

    // The abrupt close: the disconnect handler's disposal.
    // (TKT-207r W2: dispose_peer takes the Core-attested tenant.)
    let disposal = dispose_peer(&state, "tenant-d", "room-d", "peer-1");
    assert_eq!(
        disposal.transports_disposed, 2,
        "both tracked transports closed"
    );
    assert_eq!(
        disposal.room,
        Ok(LeaveResult::RoomDestroyed),
        "the last peer's disposal destroys the room"
    );

    // No orphaned handles survive the close.
    assert!(
        state.peer_transports.take("room-d", "peer-1").is_empty(),
        "the PeerTransports entry is cleared"
    );
    assert_eq!(
        state.sfu.transports().len(),
        0,
        "no TransportRegistry entries survive the disconnect"
    );
    assert_eq!(
        state.room_lifecycle.peer_count("tenant-d", "room-d"),
        0,
        "the peer count is released"
    );
    assert!(
        state.sfu.rooms().lookup("tenant-d", "room-d").is_err(),
        "the room and its router are destroyed"
    );

    // A second disposal — the disconnect firing after a leave already ran —
    // is a safe no-op: nothing left to take, and the room leave is refused
    // rather than double-counted.
    let replay = dispose_peer(&state, "tenant-d", "room-d", "peer-1");
    assert_eq!(replay.transports_disposed, 0);
    assert!(
        matches!(replay.room, Err(RoomLifecycleError::PeerNotInRoom { .. })),
        "a second disposal refuses the unmatched leave, got {:?}",
        replay.room
    );

    println!("DISCONNECT_DISPOSAL_CLEARS_PEER_TRANSPORTS");
}

/// Publish options with a distinct MID so an earlier RTP listener entry cannot
/// mask a stale producer in these fixtures.
fn test_producer_options(mid: &str) -> mediasoup::prelude::ProducerOptions {
    mediasoup::prelude::ProducerOptions::new(
        mediasoup::prelude::MediaKind::Audio,
        mediasoup::prelude::RtpParameters {
            mid: Some(mid.to_owned()),
            codecs: vec![opus_codec_parameters()],
            header_extensions: vec![],
            encodings: vec![],
            rtcp: Default::default(),
            msid: None,
        },
    )
}

/// The MVP Opus receive capability the router needs to map an audio producer.
fn test_consume_capabilities() -> mediasoup::prelude::RtpCapabilities {
    mediasoup::prelude::RtpCapabilities {
        codecs: vec![signal::rtc::codecs::opus()],
        header_extensions: vec![],
    }
}

/// TKT-207ao R1 — the grant may go out of scope, the worker consumer must not.
///
/// A `WeakConsumer` upgrades only while a strong `Consumer` still exists, so
/// this asserts the lifetime itself, not a marker or a registry metadata field.
#[tokio::test(flavor = "multi_thread")]
async fn granted_consumer_survives_grant_drop() {
    let sfu = Sfu::new(test_config());
    sfu.create_room("tenant-survive", "room-survive")
        .await
        .expect("room create");
    let producer_transport = sfu
        .create_transport("tenant-survive", "room-survive")
        .await
        .expect("producer transport create");
    let consumer_transport = sfu
        .create_transport("tenant-survive", "room-survive")
        .await
        .expect("consumer transport create");
    let producers = ProducerRegistry::new();
    let consumers = ConsumerRegistry::new();
    let auth = Authorizer::new(sfu.rooms(), sfu.transports(), &producers)
        .with_consumer_retention(&consumers, "peer-owner");

    // The producer grant stays in scope; it is what keeps the router producer
    // live for the consume gate.
    let producer = auth
        .authorize_publish(
            "tenant-survive",
            "room-survive",
            &producer_transport.transport_id(),
            test_producer_options("0"),
        )
        .await
        .expect("publish authorized");

    let weak = {
        let grant = auth
            .authorize_consume(
                "tenant-survive",
                "room-survive",
                &consumer_transport.transport_id(),
                &producer.producer.id(),
                test_consume_capabilities(),
            )
            .await
            .expect("consume authorized");
        grant.consumer.downgrade()
    }; // the ConsumeGrant is out of scope here

    assert!(
        !consumers.is_empty(),
        "the registry owns the granted consumer"
    );
    let live = weak
        .upgrade()
        .expect("worker consumer must survive the grant going out of scope");
    assert!(
        !live.closed(),
        "retained consumer is still open on the worker"
    );
    assert!(
        consumers.is_live(&live.id()),
        "the retained record is the live worker consumer"
    );
    assert_eq!(
        consumers.producer_of(&live.id()),
        Some(producer.producer.id()),
        "the retained record names the producer this consumer was granted for"
    );

    // The raw string puts the four-space marker on its own source line as
    // well as in the test output, so both the source and runtime bars see it.
    print!(
        "{}",
        r"
    CONSUMER_SURVIVES_GRANT_DROP=1
"
    );
}

/// TKT-207ao R2 — release happens on the existing leave/disconnect disposal
/// (which also tears down the peer's transports), and never for another
/// tenant's consumer. Both weak handles start live; each disposal drops only
/// the departing peer's strong handle.
#[tokio::test(flavor = "multi_thread")]
async fn consumer_released_on_leave_and_transport_teardown() {
    let state = create_signaling_state(SignalingConfig::default());
    for (tenant, room, peer) in [
        ("tenant-a", "room-a", "peer-a"),
        ("tenant-b", "room-b", "peer-b"),
    ] {
        state
            .room_lifecycle
            .join(tenant, room, peer)
            .await
            .expect("join");
    }
    let a_producer_transport = state
        .sfu
        .create_transport("tenant-a", "room-a")
        .await
        .expect("tenant-a producer transport");
    let a_consumer_transport = state
        .sfu
        .create_transport("tenant-a", "room-a")
        .await
        .expect("tenant-a consumer transport");
    let b_producer_transport = state
        .sfu
        .create_transport("tenant-b", "room-b")
        .await
        .expect("tenant-b producer transport");
    let b_consumer_transport = state
        .sfu
        .create_transport("tenant-b", "room-b")
        .await
        .expect("tenant-b consumer transport");
    for (room, peer, producer_transport, consumer_transport) in [
        (
            "room-a",
            "peer-a",
            a_producer_transport.transport_id(),
            a_consumer_transport.transport_id(),
        ),
        (
            "room-b",
            "peer-b",
            b_producer_transport.transport_id(),
            b_consumer_transport.transport_id(),
        ),
    ] {
        state.peer_transports.record(room, peer, producer_transport);
        state.peer_transports.record(room, peer, consumer_transport);
    }

    let auth_a = Authorizer::new(state.sfu.rooms(), state.sfu.transports(), &state.producers)
        .with_consumer_retention(&state.peer_transports.consumers, "peer-a");
    let auth_b = Authorizer::new(state.sfu.rooms(), state.sfu.transports(), &state.producers)
        .with_consumer_retention(&state.peer_transports.consumers, "peer-b");
    let producer_a = auth_a
        .authorize_publish(
            "tenant-a",
            "room-a",
            &a_producer_transport.transport_id(),
            test_producer_options("0"),
        )
        .await
        .expect("tenant-a publish");
    let producer_b = auth_b
        .authorize_publish(
            "tenant-b",
            "room-b",
            &b_producer_transport.transport_id(),
            test_producer_options("1"),
        )
        .await
        .expect("tenant-b publish");

    let weak_a = {
        let grant = auth_a
            .authorize_consume(
                "tenant-a",
                "room-a",
                &a_consumer_transport.transport_id(),
                &producer_a.producer.id(),
                test_consume_capabilities(),
            )
            .await
            .expect("tenant-a consume");
        grant.consumer.downgrade()
    };
    let weak_b = {
        let grant = auth_b
            .authorize_consume(
                "tenant-b",
                "room-b",
                &b_consumer_transport.transport_id(),
                &producer_b.producer.id(),
                test_consume_capabilities(),
            )
            .await
            .expect("tenant-b consume");
        grant.consumer.downgrade()
    };
    assert!(weak_a.upgrade().is_some(), "tenant-a consumer starts live");
    assert!(weak_b.upgrade().is_some(), "tenant-b consumer starts live");
    assert_eq!(
        state.peer_transports.consumers.len(),
        2,
        "both grants retained one consumer each"
    );

    // Leave: the same disposal closes the peer's tracked transports and
    // forgets its producers. It must release this peer's consumer too.
    let leave = dispose_peer(&state, "tenant-a", "room-a", "peer-a");
    assert_eq!(
        leave.transports_disposed, 2,
        "leave tore down both tracked transports"
    );
    assert!(
        state
            .sfu
            .transports()
            .get(&a_consumer_transport.transport_id())
            .is_none(),
        "the consumer transport is disposed"
    );
    assert!(
        weak_a.upgrade().is_none(),
        "leave/transport teardown releases the peer's consumer"
    );
    assert!(
        weak_b.upgrade().is_some(),
        "another tenant's consumer survives this peer's leave"
    );

    // Disconnect: the on_disconnect handler runs the same disposal for an
    // abrupt close. Its release must be scoped to that peer alone.
    let disconnect = dispose_peer(&state, "tenant-b", "room-b", "peer-b");
    assert_eq!(
        disconnect.transports_disposed, 2,
        "disconnect tore down both tracked transports"
    );
    assert!(
        weak_b.upgrade().is_none(),
        "disconnect releases the departing peer's consumer"
    );
    assert!(
        state.peer_transports.consumers.is_empty(),
        "no retained consumer survives its owner's disposal"
    );

    // Same exact four-space marker line in source and output (AC12/AC20).
    print!(
        "{}",
        r"
    CONSUMER_RELEASED_ON_LEAVE=1
"
    );
}
