//! TKT-207r W2 fix lane 2 — production-composition wiring + write-error
//! surfacing (fix findings D/F of the 8ada8c4f REQUESTED-CHANGES review).
//!
//! F: the production composition (`create_signaling_state`) must carry
//! the `JetStreamRoomLifecycle` adapter — not the bare in-process
//! `RoomLifecycle`. This suite proves it hermetically: the trait object
//! is the JetStream class, `join` persists a durable record, and the
//! tenant recorded through the trait chain lands the compound
//! `(tenant, room)` tombstone under a live grace window.
//!
//! D: spawned durable-write failures that the synchronous trait methods
//! cannot return must surface, never be swallowed. `persist_logged`
//! drives the same `record_write_error` the spawned closures use; the
//! `unavailable` hermetic fault-injection store makes every write fail
//! without a live NATS venue.
//!
//! Bar: `cargo test -p signal --test rtc_jetstream_wiring` exits 0.

use signal::rtc::Sfu;
use signal::rtc::signaling::SignalingConfig;
use signal::rtc::signaling::endpoint::{create_signaling_state, dispose_peer};
use signal::rtc::signaling::jetstream_lifecycle::{JetStreamRoomLifecycle, JetStreamSessionStore};
use signal::rtc::signaling::room_lifecycle::LeaveResult;
use std::sync::Arc;
use std::time::Duration;

#[tokio::test(flavor = "multi_thread")]
async fn production_composition_is_jetstream_adapter() {
    let state = create_signaling_state(SignalingConfig::default());

    // The composed `Arc<dyn RoomLifecyclePort>` is the JetStream adapter
    // class (hermetic in-memory mode — the store is not live KV in test
    // mode, which is exactly the two-modes distinction).
    assert!(
        state.room_lifecycle.is_jetstream(),
        "create_signaling_state must compose the JetStreamRoomLifecycle adapter"
    );
    let debug = format!("{:?}", state.room_lifecycle);
    assert!(
        debug.contains("JetStreamRoomLifecycle"),
        "the composed lifecycle's Debug must name the adapter, got: {debug}"
    );

    let router_id = state
        .room_lifecycle
        .join("tenant-wiring", "room-wiring", "peer-1")
        .await
        .unwrap();
    assert!(!router_id.is_empty(), "join must return a router_id");
    assert_eq!(
        state
            .room_lifecycle
            .peer_count("tenant-wiring", "room-wiring"),
        1
    );

    // The trait chain records the tenant on the adapter and disposal
    // tombstones the compound record under the owning tenant only.
    let disposal = dispose_peer(&state, "tenant-wiring", "room-wiring", "peer-1");
    assert_eq!(disposal.room, Ok(LeaveResult::RoomDestroyed));
    assert!(
        state
            .turn_revoker
            .is_revoked("tenant-wiring", "room-wiring"),
        "disposal must tombstone the compound (tenant, room) record"
    );
    assert!(
        !state.turn_revoker.is_revoked("tenant-other", "room-wiring"),
        "a different tenant's same room_id must not be revoked"
    );

    println!("JETSTREAM_WIRING_PRODUCTION_COMPOSITION_IS_JETSTREAM_ADAPTER");
}

#[tokio::test(flavor = "multi_thread")]
async fn composition_grace_and_tenant_flow_through_deferred_tombstone() {
    let config = SignalingConfig {
        grace_period_duration_secs: 1,
        ..SignalingConfig::default()
    };
    let state = create_signaling_state(config);

    assert!(state.room_lifecycle.is_jetstream());
    state
        .room_lifecycle
        .join("tenant-wiring", "room-wiring-grace", "peer-1")
        .await
        .unwrap();

    let disposal = dispose_peer(&state, "tenant-wiring", "room-wiring-grace", "peer-1");
    assert_eq!(disposal.room, Ok(LeaveResult::TeardownPending));
    assert!(
        !state
            .turn_revoker
            .is_revoked("tenant-wiring", "room-wiring-grace"),
        "the tombstone must be deferred until the grace window elapses"
    );

    for _ in 0..80 {
        if state
            .turn_revoker
            .is_revoked("tenant-wiring", "room-wiring-grace")
        {
            break;
        }
        tokio::time::sleep(Duration::from_millis(50)).await;
    }
    assert!(
        state
            .turn_revoker
            .is_revoked("tenant-wiring", "room-wiring-grace"),
        "the deferred tombstone must land under the tenant recorded through the composed lifecycle"
    );
    assert!(
        !state
            .turn_revoker
            .is_revoked("tenant-other", "room-wiring-grace"),
        "the deferred tombstone must not cross tenants"
    );

    println!("JETSTREAM_WIRING_COMPOSITION_GRACE_TENANT_DEFERRED_TOMBSTONE");
}

#[tokio::test(flavor = "multi_thread")]
async fn spawned_write_failures_surface_on_the_write_error_log() {
    // Hermetic fault injection: every durable write fails, no NATS needed.
    let sfu = Arc::new(Sfu::new(signal::rtc::RtcConfig::default()));
    let store = JetStreamSessionStore::unavailable("injected write failure");
    let lifecycle =
        JetStreamRoomLifecycle::in_memory_shared(Arc::clone(&sfu), store, Duration::ZERO);

    // The awaitable persist path surfaces the failure on the same
    // `record_write_error` surface the spawned `leave` closures use.
    let err = lifecycle
        .persist_logged("tenant-fault", "room-fault", "router-fault")
        .await
        .expect_err("a failing store must surface the write error");
    assert_eq!(err.to_string(), "store_backend: injected write failure");

    let errors = lifecycle.write_errors();
    assert_eq!(errors.len(), 1, "exactly one failure must be logged");
    assert!(
        errors[0].contains("room-fault") && errors[0].contains("injected write failure"),
        "the write-error entry must carry the room_id context, got: {:?}",
        errors[0]
    );

    // A successful persist logs nothing.
    let sfu2 = Arc::new(Sfu::new(signal::rtc::RtcConfig::default()));
    let healthy = JetStreamRoomLifecycle::in_memory(Arc::clone(&sfu2));
    healthy
        .persist_logged("tenant-ok", "room-ok", "router-ok")
        .await
        .expect("in-memory write must succeed");
    assert!(
        healthy.write_errors().is_empty(),
        "a successful write must not record a failure"
    );

    println!("JETSTREAM_WIRING_SPAWNED_WRITE_FAILURES_SURFACE_ON_ERROR_LOG");
}
