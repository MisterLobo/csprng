//! TKT-207r W2 AC6 — tenant threading at the tombstone call site:
//! `dispose_peer` (`endpoint.rs`) with tenant A tombstones `(A, room)` —
//! `is_revoked(A, room)` is true while `is_revoked(B, room)` is false.
//! The tenant arrives from the Core-attested join-ticket claims
//! (`TicketClaims.tenant` → `PeerIdentity.tenant_id` → `dispose_peer`).
//!
//! Bar: `cargo test -p signal --test rtc_jetstream_tenant` exits 0.

use signal::rtc::signaling::SignalingConfig;
use signal::rtc::signaling::endpoint::{create_signaling_state, dispose_peer};
use signal::rtc::signaling::room_lifecycle::LeaveResult;

#[tokio::test(flavor = "multi_thread")]
async fn dispose_peer_tombstones_only_the_disposing_tenant() {
    // Zero grace (default carrier): last-peer disposal destroys immediately.
    let state = create_signaling_state(SignalingConfig::default());

    state
        .room_lifecycle
        .join("tenant-a", "room-tenant", "peer-1")
        .await
        .unwrap();

    let disposal = dispose_peer(&state, "tenant-a", "room-tenant", "peer-1");
    assert_eq!(disposal.room, Ok(LeaveResult::RoomDestroyed));

    assert!(
        state.turn_revoker.is_revoked("tenant-a", "room-tenant"),
        "dispose_peer with tenant A must tombstone (A, room)"
    );
    assert!(
        !state.turn_revoker.is_revoked("tenant-b", "room-tenant"),
        "tenant B's same room_id must not be revoked by A's teardown"
    );
    assert!(state.turn_revoker.is_tombstoned("tenant-a", "room-tenant"));
    assert!(!state.turn_revoker.is_tombstoned("tenant-b", "room-tenant"));

    println!("JETSTREAM_TENANT_DISPOSE_PEER_TOMBSTONES_OWNING_TENANT_ONLY");
}

#[tokio::test(flavor = "multi_thread")]
async fn dispose_peer_records_tenant_for_deferred_teardown() {
    // Non-zero grace: disposal records the tenant immediately, but the
    // tombstone itself is deferred until the window elapses — and then
    // lands under the recorded tenant.
    let config = SignalingConfig {
        grace_period_duration_secs: 1,
        ..SignalingConfig::default()
    };
    let state = create_signaling_state(config);

    state
        .room_lifecycle
        .join("tenant-a", "room-deferred", "peer-1")
        .await
        .unwrap();

    let disposal = dispose_peer(&state, "tenant-a", "room-deferred", "peer-1");
    assert_eq!(disposal.room, Ok(LeaveResult::TeardownPending));
    assert!(
        !state.turn_revoker.is_revoked("tenant-a", "room-deferred"),
        "the tombstone must be deferred until the grace window elapses"
    );

    // After the window, the deferred tombstone lands under tenant A only.
    for _ in 0..80 {
        if state.turn_revoker.is_revoked("tenant-a", "room-deferred") {
            break;
        }
        tokio::time::sleep(std::time::Duration::from_millis(50)).await;
    }
    assert!(
        state.turn_revoker.is_revoked("tenant-a", "room-deferred"),
        "the deferred tombstone must land under the recorded tenant"
    );
    assert!(
        !state.turn_revoker.is_revoked("tenant-b", "room-deferred"),
        "tenant B must not be revoked by the deferred tombstone"
    );

    println!("JETSTREAM_TENANT_DEFERRED_TOMBSTONE_UNDER_RECORDED_TENANT");
}
