//! TKT-207q W1 — graceful teardown with rejoin grace period (hermetic).
//!
//! AC1: the signal teardown path honors a configurable grace-period timer
//! between the peer count reaching zero and the final `remove_room` +
//! as-is `tombstone(room_id)`; 0 = immediate teardown (TKT-207c AC8 parity);
//! a rejoin within the window returns the same `router_id`. AC2: after
//! teardown, a rejoin yields a NEW `router_id`, a FRESH TURN mint, and no
//! orphaned transport/worker (in-process equivalents only — the venue-level
//! marker strings are NOT emitted or claimed here).
//!
//! Bar: `cargo test -p signal --test rtc_graceful_teardown` exits 0.

use signal::rtc::Sfu;
use signal::rtc::signaling::SignalingConfig;
use signal::rtc::signaling::room_lifecycle::{LeaveResult, RoomLifecycle};
use signal::rtc::signaling::turn_mint::TurnMinter;
use signal::rtc::signaling::turn_revoke::TurnRevoker;
use std::sync::Arc;
use std::time::Duration;

fn lifecycle_with_grace(grace_ms: u64) -> (RoomLifecycle, Arc<Sfu>) {
    let sfu = Arc::new(Sfu::new(signal::rtc::RtcConfig::default()));
    let lifecycle =
        RoomLifecycle::with_grace_period(Arc::clone(&sfu), Duration::from_millis(grace_ms));
    (lifecycle, sfu)
}

/// Wait until the room's map entry is gone, bounded (poll every 25 ms).
async fn wait_room_gone(lifecycle: &RoomLifecycle, tenant: &str, room: &str) -> bool {
    for _ in 0..80 {
        if lifecycle.sfu().rooms().lookup(tenant, room).is_err() {
            return true;
        }
        tokio::time::sleep(Duration::from_millis(25)).await;
    }
    lifecycle.sfu().rooms().lookup(tenant, room).is_err()
}

/// AC1(a)(b) — grace timer honored, with depth: the peer count reaches zero
/// first, then the timer runs; `remove_room` is NOT invoked before the delay
/// elapses.
#[tokio::test(flavor = "multi_thread")]
async fn grace_timer_honored_remove_room_deferred() {
    let (lifecycle, _sfu) = lifecycle_with_grace(300);

    lifecycle
        .join("tenant-1", "room-grace", "peer-1")
        .await
        .unwrap();
    lifecycle
        .join("tenant-1", "room-grace", "peer-2")
        .await
        .unwrap();
    assert_eq!(lifecycle.peer_count("tenant-1", "room-grace"), 2);

    // First leave: the room survives (TKT-207c AC8 parity).
    let first = lifecycle.leave("tenant-1", "room-grace", "peer-1").unwrap();
    assert_eq!(first, LeaveResult::RoomSurvives { remaining: 1 });
    assert!(
        lifecycle
            .sfu()
            .rooms()
            .lookup("tenant-1", "room-grace")
            .is_ok()
    );

    // Last leave: the peer count reaches zero FIRST…
    let last = lifecycle.leave("tenant-1", "room-grace", "peer-2").unwrap();
    assert_eq!(last, LeaveResult::TeardownPending);
    assert_eq!(lifecycle.peer_count("tenant-1", "room-grace"), 0);
    assert!(lifecycle.teardown_pending("tenant-1", "room-grace"));

    // …then the timer runs: `remove_room` is not invoked before the delay.
    assert!(
        lifecycle
            .sfu()
            .rooms()
            .lookup("tenant-1", "room-grace")
            .is_ok(),
        "remove_room must not run before the grace delay elapses"
    );
    tokio::time::sleep(Duration::from_millis(100)).await;
    assert!(
        lifecycle
            .sfu()
            .rooms()
            .lookup("tenant-1", "room-grace")
            .is_ok(),
        "remove_room must still be deferred mid-window"
    );

    // After the window, the room is destroyed.
    assert!(
        wait_room_gone(&lifecycle, "tenant-1", "room-grace").await,
        "the room must be destroyed once the grace window elapses"
    );
    assert!(!lifecycle.teardown_pending("tenant-1", "room-grace"));

    println!("GRACE_TIMER_HONORED_REMOVE_ROOM_DEFERRED");
}

/// AC1(c) — `GRACE_PERIOD_DURATION_SECONDS = 0` ⇒ immediate teardown, the
/// same observable end-state as TKT-207c AC8 last-leave.
#[tokio::test(flavor = "multi_thread")]
async fn zero_grace_immediate_teardown() {
    let sfu = Arc::new(Sfu::new(signal::rtc::RtcConfig::default()));
    let lifecycle = RoomLifecycle::new(Arc::clone(&sfu));
    // The default carrier value is the TBD representation: 0 = immediate.
    assert_eq!(SignalingConfig::default().grace_period_duration_secs, 0);

    lifecycle
        .join("tenant-1", "room-zero", "peer-1")
        .await
        .unwrap();
    let result = lifecycle.leave("tenant-1", "room-zero", "peer-1").unwrap();
    assert_eq!(result, LeaveResult::RoomDestroyed);
    assert_eq!(lifecycle.peer_count("tenant-1", "room-zero"), 0);
    assert!(
        lifecycle
            .sfu()
            .rooms()
            .lookup("tenant-1", "room-zero")
            .is_err(),
        "with zero grace the map entry is gone immediately (AC8 parity)"
    );

    println!("ZERO_GRACE_IMMEDIATE_TEARDOWN");
}

/// AC1(d) — a rejoin within the grace window returns the same `router_id`
/// and cancels the pending teardown.
#[tokio::test(flavor = "multi_thread")]
async fn rejoin_within_window_same_router() {
    let (lifecycle, _sfu) = lifecycle_with_grace(400);

    let router_first = lifecycle
        .join("tenant-1", "room-rejoin", "peer-1")
        .await
        .unwrap();
    let last = lifecycle
        .leave("tenant-1", "room-rejoin", "peer-1")
        .unwrap();
    assert_eq!(last, LeaveResult::TeardownPending);

    // Rejoin inside the window: same router, teardown cancelled.
    let router_rejoin = lifecycle
        .join("tenant-1", "room-rejoin", "peer-2")
        .await
        .unwrap();
    assert_eq!(
        router_first, router_rejoin,
        "a rejoin within the grace window must return the same router_id"
    );
    assert_eq!(lifecycle.peer_count("tenant-1", "room-rejoin"), 1);
    assert!(!lifecycle.teardown_pending("tenant-1", "room-rejoin"));

    // Well past the original window, the room still lives.
    tokio::time::sleep(Duration::from_millis(600)).await;
    assert!(
        lifecycle
            .sfu()
            .rooms()
            .lookup("tenant-1", "room-rejoin")
            .is_ok(),
        "the cancelled teardown must not fire after a rejoin"
    );
    assert_eq!(lifecycle.peer_count("tenant-1", "room-rejoin"), 1);

    println!("REJOIN_WITHIN_WINDOW_SAME_ROUTER");
}

/// AC2 — post-teardown rejoin contract (hermetic, in-process): a NEW
/// `router_id`, a FRESH TURN mint, and no orphaned transport/worker.
/// The tombstone hook runs after the window (TKT-207r W2 compound
/// `tombstone(tenant, room)`), so the dead room mints nothing.
#[tokio::test(flavor = "multi_thread")]
async fn post_teardown_rejoin_new_router_fresh_mint_no_orphan() {
    let (lifecycle, _sfu) = lifecycle_with_grace(150);
    let revoker = Arc::new(TurnRevoker::new());
    let hook_revoker = Arc::clone(&revoker);
    lifecycle.set_teardown_hook(Arc::new(move |tenant_id: &str, room_id: &str| {
        hook_revoker.tombstone(tenant_id, room_id);
    }));

    let config = SignalingConfig {
        turn_secret: "test-secret".to_string(),
        ..SignalingConfig::default()
    };
    let minter = TurnMinter::new(config);

    let router_first = lifecycle
        .join("tenant1", "room-post", "peer-1")
        .await
        .unwrap();
    let workers_before = lifecycle.sfu().worker_count();
    let cred_before = minter
        .mint(
            "tenant1",
            "room-post",
            "peer-1",
            "jti-before",
            1_700_000_000,
        )
        .unwrap();

    // Last leave → grace window → teardown finalizes.
    let last = lifecycle.leave("tenant1", "room-post", "peer-1").unwrap();
    assert_eq!(last, LeaveResult::TeardownPending);
    assert!(
        !revoker.is_tombstoned("tenant1", "room-post"),
        "the tombstone must not be written before the window elapses"
    );
    assert!(
        wait_room_gone(&lifecycle, "tenant1", "room-post").await,
        "the room must be destroyed once the grace window elapses"
    );
    // (b) the dead room mints nothing: the tombstone is the revocation record.
    assert!(
        revoker.is_tombstoned("tenant1", "room-post"),
        "after teardown the room must be tombstoned (dead room mints nothing)"
    );

    // Rejoin with a fresh single-use ticket: a NEW router_id.
    let router_second = lifecycle
        .join("tenant1", "room-post", "peer-1")
        .await
        .unwrap();
    assert_ne!(
        router_first, router_second,
        "a rejoin after teardown must produce a NEW router_id"
    );

    // …and a FRESH TURN mint (fresh jti ⇒ fresh credential).
    let cred_after = minter
        .mint("tenant1", "room-post", "peer-1", "jti-after", 1_700_000_000)
        .unwrap();
    assert_ne!(
        cred_before.username, cred_after.username,
        "the rejoin must mint a fresh TURN credential"
    );

    // (c) no orphaned transport/worker: the transport registry is empty,
    // the worker pool is unchanged, and exactly one room is map-resident.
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
    assert_eq!(lifecycle.peer_count("tenant1", "room-post"), 1);

    println!("POST_TEARDOWN_REJOIN_NEW_ROUTER_FRESH_MINT_NO_ORPHAN");
}

/// AC1 wired end-to-end through `create_signaling_state` + `dispose_peer`:
/// the config carrier drives the lifecycle's grace timer, and the teardown
/// hook tombstones the room only after the window elapses.
#[tokio::test(flavor = "multi_thread")]
async fn dispose_peer_honors_configured_grace() {
    use signal::rtc::signaling::endpoint::{create_signaling_state, dispose_peer};

    let config = SignalingConfig {
        grace_period_duration_secs: 1,
        ..SignalingConfig::default()
    };
    let state = create_signaling_state(config);
    assert_eq!(state.config.grace_period_duration_secs, 1);

    // Join through the lifecycle port, then dispose via the shared path.
    let router_id = state
        .room_lifecycle
        .join("tenant-wired", "room-wired", "peer-1")
        .await
        .unwrap();
    assert!(!router_id.is_empty());

    let disposal = dispose_peer(&state, "tenant-wired", "room-wired", "peer-1");
    assert_eq!(disposal.room, Ok(LeaveResult::TeardownPending));
    assert!(
        state
            .sfu
            .rooms()
            .lookup("tenant-wired", "room-wired")
            .is_ok(),
        "the room must survive during the configured grace window"
    );
    assert!(
        !state
            .turn_revoker
            .is_tombstoned("tenant-wired", "room-wired"),
        "the tombstone must be deferred until the window elapses"
    );

    // After the window (1 s), the map entry is gone and the room tombstoned.
    for _ in 0..80 {
        if state
            .sfu
            .rooms()
            .lookup("tenant-wired", "room-wired")
            .is_err()
        {
            break;
        }
        tokio::time::sleep(Duration::from_millis(50)).await;
    }
    assert!(
        state
            .sfu
            .rooms()
            .lookup("tenant-wired", "room-wired")
            .is_err()
    );
    assert!(
        state
            .turn_revoker
            .is_tombstoned("tenant-wired", "room-wired")
    );

    println!("DISPOSE_PEER_HONORS_CONFIGURED_GRACE");
}

/// 207c AC8 parity under grace: the room survives the first leave even when
/// a non-zero grace period is configured (the timer starts only at zero).
#[tokio::test(flavor = "multi_thread")]
async fn room_survives_first_leave_with_grace_configured() {
    let (lifecycle, _sfu) = lifecycle_with_grace(200);

    lifecycle
        .join("tenant-1", "room-parity", "peer-1")
        .await
        .unwrap();
    lifecycle
        .join("tenant-1", "room-parity", "peer-2")
        .await
        .unwrap();

    let first = lifecycle
        .leave("tenant-1", "room-parity", "peer-1")
        .unwrap();
    assert_eq!(first, LeaveResult::RoomSurvives { remaining: 1 });
    assert!(!lifecycle.teardown_pending("tenant-1", "room-parity"));
    assert!(
        lifecycle
            .sfu()
            .rooms()
            .lookup("tenant-1", "room-parity")
            .is_ok()
    );

    println!("ROOM_SURVIVES_FIRST_LEAVE_WITH_GRACE_CONFIGURED");
}
