//! Map-scoped publish/consume authorization (TKT-207b AC6).
//!
//! Proves ADR-022 D3's guarantee — "no media path without a map entry
//! authorizing it" — on real routers and real transports. The three refusals
//! that matter:
//!
//! - a publish into an unmapped room (`unauthorized`);
//! - a publish naming another room's transport (`unauthorized`);
//! - a consume of a producer this room never authorized (`cross_room`).
//!
//! The cross-room case is the one the ADR calls the isolation boundary, and it
//! is refused **before** any consumer is created, so no media path is ever
//! opened.

#[path = "support.rs"]
mod support;

use std::num::{NonZeroU8, NonZeroU32};

use mediasoup::prelude::{
    MediaKind, MimeTypeAudio, ProducerId, RtpCapabilities, RtpCodecCapability, RtpCodecParameters,
    RtpCodecParametersParameters, RtpParameters,
};
use signal::rtc::authorize::AuthorizationError;
use signal::rtc::{Authorizer, ProducerRegistry, Sfu};

/// Producer options for a mono Opus stream, matching the router's codec caps.
fn audio_producer_options() -> mediasoup::prelude::ProducerOptions {
    mediasoup::prelude::ProducerOptions::new(
        MediaKind::Audio,
        RtpParameters {
            mid: Some("AUDIO".to_string()),
            codecs: vec![RtpCodecParameters::Audio {
                mime_type: MimeTypeAudio::Opus,
                payload_type: 111,
                clock_rate: NonZeroU32::new(48_000).expect("48 kHz is non-zero"),
                channels: NonZeroU8::new(2).expect("2 channels is non-zero"),
                parameters: RtpCodecParametersParameters::default(),
                rtcp_feedback: vec![],
            }],
            ..RtpParameters::default()
        },
    )
}

/// Consumer-side RTP capabilities that can receive Opus.
fn audio_consumer_capabilities() -> RtpCapabilities {
    RtpCapabilities {
        codecs: vec![RtpCodecCapability::Audio {
            mime_type: MimeTypeAudio::Opus,
            preferred_payload_type: Some(100),
            clock_rate: NonZeroU32::new(48_000).expect("48 kHz is non-zero"),
            channels: NonZeroU8::new(2).expect("2 channels is non-zero"),
            parameters: RtpCodecParametersParameters::default(),
            rtcp_feedback: vec![],
        }],
        ..RtpCapabilities::default()
    }
}

/// A publish in a mapped room is authorized and creates a real producer.
#[tokio::test(flavor = "multi_thread")]
async fn an_authorized_publish_creates_a_producer() {
    let sfu = Sfu::new(support::loopback_config(1));
    let producers = ProducerRegistry::new();
    sfu.create_room("tenant-1", "room-alpha")
        .await
        .expect("room is created");
    let transport = sfu
        .create_transport("tenant-1", "room-alpha")
        .await
        .expect("transport is created");

    let authorizer = Authorizer::new(sfu.rooms(), sfu.transports(), &producers);
    let grant = authorizer
        .authorize_publish(
            "tenant-1",
            "room-alpha",
            &transport.transport_id(),
            audio_producer_options(),
        )
        .await
        .expect("the publish is authorized");

    assert_eq!(grant.room_id.as_str(), "room-alpha");
    assert_eq!(grant.router_id, transport.router_id());
    assert_eq!(grant.transport_id, transport.transport_id());
    assert_eq!(
        producers.tenant_room_of(&grant.producer.id()),
        Some(("tenant-1".to_string(), "room-alpha".to_string())),
        "the producer is recorded against the (tenant, room) that authorized it"
    );
    println!(
        "unauthorized=false authorized=true room={} producer={}",
        grant.room_id,
        grant.producer.id()
    );
}

/// A publish into a room the map does not know is refused — nothing is created.
#[tokio::test(flavor = "multi_thread")]
async fn an_unauthorized_publish_is_refused() {
    let sfu = Sfu::new(support::loopback_config(1));
    let producers = ProducerRegistry::new();
    sfu.create_room("tenant-1", "room-alpha")
        .await
        .expect("room is created");
    let transport = sfu
        .create_transport("tenant-1", "room-alpha")
        .await
        .expect("transport is created");

    let authorizer = Authorizer::new(sfu.rooms(), sfu.transports(), &producers);
    let refusal = authorizer
        .authorize_publish(
            "tenant-1",
            "room-ghost",
            &transport.transport_id(),
            audio_producer_options(),
        )
        .await
        .expect_err("an unmapped room must not authorize a publish");

    match &refusal {
        AuthorizationError::NoRoute(error) => assert!(
            error.to_string().contains("no_router"),
            "the refusal carries the map's refusal: {error}"
        ),
        other => panic!("expected NoRoute, got {other:?}"),
    }
    println!("unauthorized=true publish_rejected err={refusal}");
    assert_eq!(producers.len(), 0, "a refused publish records no producer");
}

/// A publish naming a transport registered to a *different* room is refused.
///
/// This is the case socket.io room membership would let through if the map were
/// not consulted: the caller is "in" a room, names a valid transport, and only
/// the room-scoped registry check stops it.
#[tokio::test(flavor = "multi_thread")]
async fn a_publish_on_another_rooms_transport_is_refused() {
    let sfu = Sfu::new(support::loopback_config(1));
    let producers = ProducerRegistry::new();
    sfu.create_room("tenant-1", "room-alpha")
        .await
        .expect("alpha is created");
    sfu.create_room("tenant-1", "room-beta")
        .await
        .expect("beta is created");
    let alpha_transport = sfu
        .create_transport("tenant-1", "room-alpha")
        .await
        .expect("alpha transport");

    let authorizer = Authorizer::new(sfu.rooms(), sfu.transports(), &producers);
    let refusal = authorizer
        .authorize_publish(
            "tenant-1",
            "room-beta",
            &alpha_transport.transport_id(),
            audio_producer_options(),
        )
        .await
        .expect_err("another room's transport must not authorize a publish");

    match &refusal {
        AuthorizationError::Transport(error) => assert!(
            error.to_string().contains("room-alpha"),
            "the refusal names the transport's real room: {error}"
        ),
        other => panic!("expected Transport(RoomMismatch), got {other:?}"),
    }
    println!("unauthorized=true cross_room_transport err={refusal}");
    assert_eq!(producers.len(), 0, "a refused publish records no producer");
}

/// The headline case: a consume of another room's producer is refused, and
/// refused **before** a consumer exists.
#[tokio::test(flavor = "multi_thread")]
async fn a_cross_room_consume_is_rejected() {
    let sfu = Sfu::new(support::loopback_config(1));
    let producers = ProducerRegistry::new();
    sfu.create_room("tenant-1", "room-alpha")
        .await
        .expect("alpha is created");
    sfu.create_room("tenant-1", "room-beta")
        .await
        .expect("beta is created");

    let alpha_transport = sfu
        .create_transport("tenant-1", "room-alpha")
        .await
        .expect("alpha transport");
    let beta_transport = sfu
        .create_transport("tenant-1", "room-beta")
        .await
        .expect("beta transport");

    let authorizer = Authorizer::new(sfu.rooms(), sfu.transports(), &producers);

    // Room A publishes a producer, authorized against room A.
    let publish = authorizer
        .authorize_publish(
            "tenant-1",
            "room-alpha",
            &alpha_transport.transport_id(),
            audio_producer_options(),
        )
        .await
        .expect("room-alpha authorizes the publish");
    let producer_id = publish.producer.id();
    println!("unauthorized=false publish_room=room-alpha producer={producer_id}");

    // Room B tries to consume it. Same producer id, valid room-B transport,
    // different room: refused.
    let refusal = authorizer
        .authorize_consume(
            "tenant-1",
            "room-beta",
            &beta_transport.transport_id(),
            &producer_id,
            audio_consumer_capabilities(),
        )
        .await
        .expect_err("a cross-room consume must be rejected");

    match &refusal {
        AuthorizationError::CrossRoom {
            room_id,
            producer_room,
            producer_id: named,
        } => {
            assert_eq!(room_id.as_str(), "room-beta", "the refusing room is named");
            assert_eq!(*named, producer_id, "the producer is named");
            assert_eq!(
                producer_room.clone(),
                Some(("tenant-1".to_string(), "room-alpha".to_string())),
                "the refusal names the (tenant, room) that actually authorized the producer"
            );
        }
        other => panic!("expected CrossRoom, got {other:?}"),
    }

    let rendered = refusal.to_string();
    assert!(
        rendered.contains("consume_rejected"),
        "the refusal is self-describing: {rendered}"
    );
    assert!(
        rendered.contains("cross_room"),
        "the refusal names the cross-room class: {rendered}"
    );
    println!("consume_rejected=true cross_room=true err={rendered}");

    // And the same consume, in the room that authorized the producer, succeeds —
    // so the refusal above was about the room, not about the producer being
    // unusable.
    let grant = authorizer
        .authorize_consume(
            "tenant-1",
            "room-alpha",
            &alpha_transport.transport_id(),
            &producer_id,
            audio_consumer_capabilities(),
        )
        .await
        .expect("the owning room may consume its own producer");
    assert_eq!(grant.room_id.as_str(), "room-alpha");
    println!(
        "consume_rejected=false in_room=true consumer={}",
        grant.consumer.id()
    );
}

/// A producer id this runtime never authorized is refused — the registry, not
/// the router's producer table, is the gate.
#[tokio::test(flavor = "multi_thread")]
async fn a_consume_of_an_unknown_producer_is_rejected() {
    let sfu = Sfu::new(support::loopback_config(1));
    let producers = ProducerRegistry::new();
    sfu.create_room("tenant-1", "room-alpha")
        .await
        .expect("room is created");
    let transport = sfu
        .create_transport("tenant-1", "room-alpha")
        .await
        .expect("transport is created");

    // A well-formed producer id that no publish ever created. mediasoup's id
    // macro implements `From<ProducerId> for Uuid` but not the reverse, so the
    // nil UUID is minted with the `uuid` crate and parsed into the id type —
    // the point is a *parseable* id, which is what a client can actually send.
    let ghost: ProducerId = uuid::Uuid::nil()
        .to_string()
        .parse()
        .expect("the nil uuid parses as a producer id");
    let authorizer = Authorizer::new(sfu.rooms(), sfu.transports(), &producers);
    let refusal = authorizer
        .authorize_consume(
            "tenant-1",
            "room-alpha",
            &transport.transport_id(),
            &ghost,
            audio_consumer_capabilities(),
        )
        .await
        .expect_err("an unauthorized producer must not be consumable");

    match &refusal {
        AuthorizationError::CrossRoom { producer_room, .. } => assert_eq!(
            *producer_room, None,
            "no room authorized this producer, and the refusal says so"
        ),
        other => panic!("expected CrossRoom, got {other:?}"),
    }
    println!("unauthorized=true consume_rejected unknown_producer err={refusal}");
}

/// A consume in an unmapped room is refused before anything else is consulted.
#[tokio::test(flavor = "multi_thread")]
async fn a_consume_in_an_unmapped_room_is_refused() {
    let sfu = Sfu::new(support::loopback_config(1));
    let producers = ProducerRegistry::new();
    sfu.create_room("tenant-1", "room-alpha")
        .await
        .expect("room is created");
    let transport = sfu
        .create_transport("tenant-1", "room-alpha")
        .await
        .expect("transport is created");

    let authorizer = Authorizer::new(sfu.rooms(), sfu.transports(), &producers);
    let publish = authorizer
        .authorize_publish(
            "tenant-1",
            "room-alpha",
            &transport.transport_id(),
            audio_producer_options(),
        )
        .await
        .expect("the publish is authorized");

    let refusal = authorizer
        .authorize_consume(
            "tenant-1",
            "room-ghost",
            &transport.transport_id(),
            &publish.producer.id(),
            audio_consumer_capabilities(),
        )
        .await
        .expect_err("an unmapped room must not authorize a consume");

    assert!(
        matches!(refusal, AuthorizationError::NoRoute(_)),
        "expected NoRoute, got {refusal:?}"
    );
    println!("unauthorized=true consume_rejected no_router err={refusal}");
}

/// A consume naming another room's transport is refused, before the producer
/// is even considered.
#[tokio::test(flavor = "multi_thread")]
async fn a_consume_on_another_rooms_transport_is_refused() {
    let sfu = Sfu::new(support::loopback_config(1));
    let producers = ProducerRegistry::new();
    sfu.create_room("tenant-1", "room-alpha")
        .await
        .expect("alpha is created");
    sfu.create_room("tenant-1", "room-beta")
        .await
        .expect("beta is created");

    let alpha_transport = sfu
        .create_transport("tenant-1", "room-alpha")
        .await
        .expect("alpha transport");
    let beta_transport = sfu
        .create_transport("tenant-1", "room-beta")
        .await
        .expect("beta transport");

    let authorizer = Authorizer::new(sfu.rooms(), sfu.transports(), &producers);
    let publish = authorizer
        .authorize_publish(
            "tenant-1",
            "room-alpha",
            &alpha_transport.transport_id(),
            audio_producer_options(),
        )
        .await
        .expect("room-alpha authorizes the publish");

    // Room A's producer, room A's room id, but room B's transport.
    let refusal = authorizer
        .authorize_consume(
            "tenant-1",
            "room-alpha",
            &beta_transport.transport_id(),
            &publish.producer.id(),
            audio_consumer_capabilities(),
        )
        .await
        .expect_err("another room's transport must not authorize a consume");

    assert!(
        matches!(refusal, AuthorizationError::Transport(_)),
        "expected Transport, got {refusal:?}"
    );
    println!("unauthorized=true consume_rejected transport_scope err={refusal}");
}

/// A registry record whose worker producer is gone is refused as a typed
/// stale producer and pruned, before `consume` is called. `release_handle`
/// models the desync without any venue: the authorization record survives,
/// the mediasoup handle does not.
#[tokio::test(flavor = "multi_thread")]
async fn a_stale_producer_is_refused_and_pruned() {
    let sfu = Sfu::new(support::loopback_config(1));
    let producers = ProducerRegistry::new();
    sfu.create_room("tenant-1", "room-alpha")
        .await
        .expect("room is created");
    let transport = sfu
        .create_transport("tenant-1", "room-alpha")
        .await
        .expect("transport is created");

    let authorizer = Authorizer::new(sfu.rooms(), sfu.transports(), &producers);
    let publish = authorizer
        .authorize_publish(
            "tenant-1",
            "room-alpha",
            &transport.transport_id(),
            audio_producer_options(),
        )
        .await
        .expect("publish is authorized");
    let producer_id = publish.producer.id();
    assert!(producers.is_live_on_router(&producer_id));

    // The desync: the registry still says "authorized", the Router no longer
    // holds a live producer for this id.
    assert!(producers.release_handle(&producer_id));
    assert!(!producers.is_live_on_router(&producer_id));

    let refusal = authorizer
        .authorize_consume(
            "tenant-1",
            "room-alpha",
            &transport.transport_id(),
            &producer_id,
            audio_consumer_capabilities(),
        )
        .await
        .expect_err("a stale producer must be refused");

    match &refusal {
        AuthorizationError::StaleProducer {
            room_id,
            producer_id: named,
        } => {
            assert_eq!(room_id.as_str(), "room-alpha");
            assert_eq!(*named, producer_id);
        }
        other => panic!("expected StaleProducer, got {other:?}"),
    }
    let rendered = refusal.to_string();
    assert!(
        rendered.contains("stale_producer"),
        "the class token distinguishes this refusal for the web error path: {rendered}"
    );
    assert!(
        producers.tenant_room_of(&producer_id).is_none(),
        "the stale registry entry was pruned"
    );
    println!("STALE_PRODUCER_REFUSED_AND_PRUNED=1");
}

/// Removing a room from the map revokes its producers: a consume that was
/// authorized before the removal is refused after it.
#[tokio::test(flavor = "multi_thread")]
async fn removing_a_room_revokes_its_authorization() {
    let sfu = Sfu::new(support::loopback_config(1));
    let producers = ProducerRegistry::new();
    sfu.create_room("tenant-1", "room-alpha")
        .await
        .expect("room is created");
    let transport = sfu
        .create_transport("tenant-1", "room-alpha")
        .await
        .expect("transport is created");

    let authorizer = Authorizer::new(sfu.rooms(), sfu.transports(), &producers);
    let publish = authorizer
        .authorize_publish(
            "tenant-1",
            "room-alpha",
            &transport.transport_id(),
            audio_producer_options(),
        )
        .await
        .expect("the publish is authorized");
    let producer_id = publish.producer.id();

    authorizer
        .authorize_consume(
            "tenant-1",
            "room-alpha",
            &transport.transport_id(),
            &producer_id,
            audio_consumer_capabilities(),
        )
        .await
        .expect("the consume is authorized while the room is mapped");

    assert!(
        sfu.rooms().remove_room("tenant-1", "room-alpha"),
        "the room is removed"
    );
    let refusal = authorizer
        .authorize_consume(
            "tenant-1",
            "room-alpha",
            &transport.transport_id(),
            &producer_id,
            audio_consumer_capabilities(),
        )
        .await
        .expect_err("a removed room must not authorize a consume");
    assert!(
        matches!(refusal, AuthorizationError::NoRoute(_)),
        "expected NoRoute, got {refusal:?}"
    );
    println!("unauthorized=true consume_rejected after_removal err={refusal}");
}
