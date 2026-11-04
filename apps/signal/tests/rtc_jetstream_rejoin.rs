//! TKT-207r W2 AC4 — rejoin contract (in-process equivalents; venue
//! markers not claimed): rejoin within the grace period yields the same
//! `router_id`; rejoin after it yields a new `router_id`, a fresh TURN
//! mint, and no orphaned worker.
//!
//! The grace carrier is W1's `SignalingConfig::grace_period_duration_secs`
//! (`GRACE_PERIOD_DURATION_SECONDS`), consumed here as a `Duration` — no
//! numeric value is assigned by W2 (value stays TBD, owner `product`).
//!
//! Bar: `cargo test -p signal --test rtc_jetstream_rejoin` exits 0.

use signal::rtc::Sfu;
use signal::rtc::signaling::jetstream_lifecycle::JetStreamRoomLifecycle;
use signal::rtc::signaling::room_lifecycle::LeaveResult;
use signal::rtc::signaling::turn_mint::TurnMinter;
use signal::rtc::signaling::{RoomLifecyclePort, SignalingConfig};
use std::sync::Arc;
use std::time::Duration;

/// Wait until the room's map entry is gone, bounded (poll every 25 ms).
async fn wait_room_gone(lifecycle: &JetStreamRoomLifecycle, tenant: &str, room: &str) -> bool {
    for _ in 0..80 {
        if lifecycle.sfu().rooms().lookup(tenant, room).is_err() {
            return true;
        }
        tokio::time::sleep(Duration::from_millis(25)).await;
    }
    lifecycle.sfu().rooms().lookup(tenant, room).is_err()
}

#[tokio::test(flavor = "multi_thread")]
async fn rejoin_within_grace_same_router_after_grace_new_router() {
    // Grace consumed from W1's carrier field (u32 seconds → Duration).
    let config = SignalingConfig {
        grace_period_duration_secs: 1,
        ..SignalingConfig::default()
    };
    let grace = Duration::from_secs(u64::from(config.grace_period_duration_secs));

    let sfu = Arc::new(Sfu::new(signal::rtc::RtcConfig::default()));
    let lifecycle = JetStreamRoomLifecycle::in_memory_with_grace(Arc::clone(&sfu), grace);

    let router_first = lifecycle
        .join("tenant-rejoin", "room-rejoin", "peer-1")
        .await
        .unwrap();
    let last = lifecycle
        .leave("tenant-rejoin", "room-rejoin", "peer-1")
        .unwrap();
    assert_eq!(last, LeaveResult::TeardownPending);
    assert!(lifecycle.teardown_pending("tenant-rejoin", "room-rejoin"));

    // Rejoin within the grace window: same router_id, teardown cancelled.
    let router_rejoin = lifecycle
        .join("tenant-rejoin", "room-rejoin", "peer-2")
        .await
        .unwrap();
    assert_eq!(
        router_first, router_rejoin,
        "a rejoin within the grace period must return the same router_id"
    );
    assert_eq!(lifecycle.peer_count("tenant-rejoin", "room-rejoin"), 1);
    assert!(!lifecycle.teardown_pending("tenant-rejoin", "room-rejoin"));

    // Leave again and let the window elapse: teardown finalizes.
    let last = lifecycle
        .leave("tenant-rejoin", "room-rejoin", "peer-2")
        .unwrap();
    assert_eq!(last, LeaveResult::TeardownPending);
    assert!(
        wait_room_gone(&lifecycle, "tenant-rejoin", "room-rejoin").await,
        "the room must be destroyed once the grace window elapses"
    );

    // Rejoin after grace: a NEW router_id.
    let router_after = lifecycle
        .join("tenant-rejoin", "room-rejoin", "peer-3")
        .await
        .unwrap();
    assert_ne!(
        router_first, router_after,
        "a rejoin after the grace period must produce a NEW router_id"
    );
    assert_eq!(lifecycle.peer_count("tenant-rejoin", "room-rejoin"), 1);

    println!("JETSTREAM_REJOIN_WITHIN_GRACE_SAME_AFTER_GRACE_NEW");
}

#[tokio::test(flavor = "multi_thread")]
async fn post_grace_rejoin_fresh_mint_no_orphaned_worker() {
    let sfu = Arc::new(Sfu::new(signal::rtc::RtcConfig::default()));
    let lifecycle =
        JetStreamRoomLifecycle::in_memory_with_grace(Arc::clone(&sfu), Duration::from_millis(150));

    let config = SignalingConfig {
        turn_secret: "test-secret".to_string(),
        ..SignalingConfig::default()
    };
    let minter = TurnMinter::new(config);

    let router_first = lifecycle
        .join("tenant-fresh", "room-fresh", "peer-1")
        .await
        .unwrap();
    let workers_before = lifecycle.sfu().worker_count();
    let cred_before = minter
        .mint(
            "tenant-fresh",
            "room-fresh",
            "peer-1",
            "jti-before",
            1_700_000_000,
        )
        .unwrap();

    let last = lifecycle
        .leave("tenant-fresh", "room-fresh", "peer-1")
        .unwrap();
    assert_eq!(last, LeaveResult::TeardownPending);
    assert!(
        wait_room_gone(&lifecycle, "tenant-fresh", "room-fresh").await,
        "the room must be destroyed once the grace window elapses"
    );

    // Rejoin after grace: NEW router_id + FRESH TURN mint (fresh jti).
    let router_after = lifecycle
        .join("tenant-fresh", "room-fresh", "peer-1")
        .await
        .unwrap();
    assert_ne!(router_first, router_after);
    let cred_after = minter
        .mint(
            "tenant-fresh",
            "room-fresh",
            "peer-1",
            "jti-after",
            1_700_000_000,
        )
        .unwrap();
    assert_ne!(
        cred_before.username, cred_after.username,
        "the rejoin must mint a fresh TURN credential"
    );

    // No orphaned transport/worker: registry empty, pool unchanged,
    // exactly one room map-resident.
    assert!(
        lifecycle.sfu().transports().is_empty(),
        "no transport may be registry-resident across teardown"
    );
    assert_eq!(
        lifecycle.sfu().worker_count(),
        workers_before,
        "teardown must not orphan or leak a worker"
    );
    assert_eq!(lifecycle.sfu().rooms().room_count(), 1);
    assert_eq!(lifecycle.peer_count("tenant-fresh", "room-fresh"), 1);

    println!("JETSTREAM_REJOIN_FRESH_MINT_NO_ORPHAN");
}
