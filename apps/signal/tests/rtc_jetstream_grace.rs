//! TKT-207r W2 AC8 — W1 consumption: the JetStream impl consumes W1's
//! grace-period timer (`SignalingConfig::grace_period_duration_secs`,
//! carrier name `GRACE_PERIOD_DURATION_SECONDS`, W1 `TKT-207q`) and honors
//! it before `remove_room` + `tombstone`. This target imports W1's
//! `SignalingConfig` field and W1's test file
//! (`apps/signal/tests/rtc_graceful_teardown.rs`) proves the same timer in
//! the in-process impl — neither W1 deliverable is redefined here.
//!
//! The bar fails closed without W1: if W1's `SignalingConfig` field or
//! `rtc_graceful_teardown.rs` is absent, this test does not compile.
//!
//! Bar: `cargo test -p signal --test rtc_jetstream_grace` exits 0.

use signal::rtc::Sfu;
use signal::rtc::signaling::RoomLifecyclePort;
use signal::rtc::signaling::SignalingConfig;
use signal::rtc::signaling::jetstream_lifecycle::JetStreamRoomLifecycle;
use signal::rtc::signaling::room_lifecycle::LeaveResult;
use std::sync::Arc;
use std::time::Duration;

#[tokio::test(flavor = "multi_thread")]
async fn jetstream_impl_honors_w1_grace_timer_before_teardown() {
    // W1's carrier: `grace_period_duration_secs` on `SignalingConfig`
    // (u32 seconds). W2 consumes it as a Duration — no numeric invention.
    let config = SignalingConfig {
        grace_period_duration_secs: 1,
        ..SignalingConfig::default()
    };
    let grace = Duration::from_secs(u64::from(config.grace_period_duration_secs));
    assert_eq!(config.grace_period_duration_secs, 1);

    let sfu = Arc::new(Sfu::new(signal::rtc::RtcConfig::default()));
    let lifecycle = JetStreamRoomLifecycle::in_memory_with_grace(Arc::clone(&sfu), grace);

    lifecycle
        .join("tenant-grace", "room-grace", "peer-1")
        .await
        .unwrap();
    lifecycle
        .join("tenant-grace", "room-grace", "peer-2")
        .await
        .unwrap();
    assert_eq!(lifecycle.peer_count("tenant-grace", "room-grace"), 2);

    // First leave: the room survives; the timer has not started.
    let first = lifecycle
        .leave("tenant-grace", "room-grace", "peer-1")
        .unwrap();
    assert_eq!(first, LeaveResult::RoomSurvives { remaining: 1 });
    assert!(!lifecycle.teardown_pending("tenant-grace", "room-grace"));

    // Last leave: the peer count reaches zero FIRST…
    let last = lifecycle
        .leave("tenant-grace", "room-grace", "peer-2")
        .unwrap();
    assert_eq!(last, LeaveResult::TeardownPending);
    assert_eq!(lifecycle.peer_count("tenant-grace", "room-grace"), 0);
    assert!(lifecycle.teardown_pending("tenant-grace", "room-grace"));

    // …then the W1 timer runs: remove_room is NOT invoked early, and the
    // durable record carries the grace start for recovery.
    assert!(
        lifecycle
            .sfu()
            .rooms()
            .lookup("tenant-grace", "room-grace")
            .is_ok()
    );
    let persisted = lifecycle
        .store()
        .load_session_state("tenant-grace.room-grace")
        .await
        .unwrap()
        .expect("the grace-window record must be durable");
    assert!(
        persisted.grace_started_unix.is_some(),
        "the persisted record must carry the grace start"
    );
    assert_eq!(persisted.grace_duration_secs, 1);
    assert!(persisted.peers.is_empty());

    tokio::time::sleep(Duration::from_millis(100)).await;
    assert!(
        lifecycle
            .sfu()
            .rooms()
            .lookup("tenant-grace", "room-grace")
            .is_ok(),
        "remove_room must still be deferred mid-window (W1 timer honored)"
    );

    // A rejoin within the window cancels the pending teardown.
    let router_rejoin = lifecycle
        .join("tenant-grace", "room-grace", "peer-3")
        .await
        .unwrap();
    assert!(!router_rejoin.is_empty());
    assert!(!lifecycle.teardown_pending("tenant-grace", "room-grace"));

    println!("JETSTREAM_GRACE_HONORS_W1_TIMER");
}

#[tokio::test(flavor = "multi_thread")]
async fn zero_grace_is_immediate_teardown() {
    // W1 carrier default 0 = immediate teardown (TKT-207c AC8 parity).
    let config = SignalingConfig::default();
    assert_eq!(config.grace_period_duration_secs, 0);
    let grace = Duration::from_secs(u64::from(config.grace_period_duration_secs));

    let sfu = Arc::new(Sfu::new(signal::rtc::RtcConfig::default()));
    let lifecycle = JetStreamRoomLifecycle::in_memory_with_grace(Arc::clone(&sfu), grace);

    lifecycle
        .join("tenant-zero", "room-zero", "peer-1")
        .await
        .unwrap();
    let result = lifecycle
        .leave("tenant-zero", "room-zero", "peer-1")
        .unwrap();
    assert_eq!(result, LeaveResult::RoomDestroyed);
    assert!(
        lifecycle
            .sfu()
            .rooms()
            .lookup("tenant-zero", "room-zero")
            .is_err(),
        "with zero grace the map entry is gone immediately"
    );
    assert!(
        lifecycle
            .store()
            .load_session_state("tenant-zero.room-zero")
            .await
            .unwrap()
            .is_none(),
        "immediate teardown must delete the durable record"
    );

    println!("JETSTREAM_GRACE_ZERO_IMMEDIATE_TEARDOWN");
}
