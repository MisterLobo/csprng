//! AC7 + AC8 — Room lifecycle in-process.
//!
//! AC7: room + Router created on first join (create-or-get), join returns router_id.
//! AC8: room, Router, and map entry destroyed on last leave.
//!
//! Plus the TKT-207c security fix F1 bars: room accounting is peer-keyed —
//! a leave only decrements the count recorded for the leaving peer's own
//! join, so a replayed leave or a never-joined peer cannot destroy a room
//! out from under the peers still in it.

use signal::rtc::signaling::room_lifecycle::{LeaveResult, RoomLifecycle, RoomLifecycleError};
use signal::rtc::{RtcConfig, Sfu};
use std::sync::Arc;

#[tokio::test(flavor = "multi_thread")]
async fn room_created_with_router_id() {
    let config = RtcConfig {
        max_workers: 4,
        listen_ip: std::net::IpAddr::from([127, 0, 0, 1]),
        ..RtcConfig::default()
    };
    let sfu = Sfu::new(config);
    let lifecycle = RoomLifecycle::new(Arc::new(sfu));

    // First join creates the room.
    let router_id = lifecycle.join("tenant-1", "room1", "peer-1").await.unwrap();
    assert!(!router_id.is_empty(), "router_id should be populated");

    // The room exists in the map.
    assert_eq!(lifecycle.peer_count("tenant-1", "room1"), 1);

    println!("ROOM_CREATED_WITH_ROUTER_ID");
}

#[tokio::test(flavor = "multi_thread")]
async fn join_returns_same_router_id() {
    let config = RtcConfig {
        max_workers: 4,
        listen_ip: std::net::IpAddr::from([127, 0, 0, 1]),
        ..RtcConfig::default()
    };
    let sfu = Sfu::new(config);
    let lifecycle = RoomLifecycle::new(Arc::new(sfu));

    // First join.
    let router_id1 = lifecycle.join("tenant-1", "room1", "peer-1").await.unwrap();

    // Second join to the same room returns the same router_id.
    let router_id2 = lifecycle.join("tenant-1", "room1", "peer-2").await.unwrap();
    assert_eq!(
        router_id1, router_id2,
        "duplicate join should return same router_id"
    );
    assert_eq!(lifecycle.peer_count("tenant-1", "room1"), 2);

    println!("JOIN_RETURNS_SAME_ROUTER_ID");
}

#[tokio::test(flavor = "multi_thread")]
async fn room_survives_first_leave() {
    let config = RtcConfig {
        max_workers: 4,
        listen_ip: std::net::IpAddr::from([127, 0, 0, 1]),
        ..RtcConfig::default()
    };
    let sfu = Sfu::new(config);
    let lifecycle = RoomLifecycle::new(Arc::new(sfu));

    // Two peers join.
    lifecycle.join("tenant-1", "room1", "peer-1").await.unwrap();
    lifecycle.join("tenant-1", "room1", "peer-2").await.unwrap();
    assert_eq!(lifecycle.peer_count("tenant-1", "room1"), 2);

    // First peer leaves — room survives.
    let result = lifecycle.leave("tenant-1", "room1", "peer-1").unwrap();
    assert_eq!(result, LeaveResult::RoomSurvives { remaining: 1 });
    assert_eq!(lifecycle.peer_count("tenant-1", "room1"), 1);

    println!("ROOM_SURVIVES_FIRST_LEAVE");
}

#[tokio::test(flavor = "multi_thread")]
async fn room_destroyed_on_last_leave_map_entry_gone() {
    let config = RtcConfig {
        max_workers: 4,
        listen_ip: std::net::IpAddr::from([127, 0, 0, 1]),
        ..RtcConfig::default()
    };
    let sfu = Sfu::new(config);
    let lifecycle = RoomLifecycle::new(Arc::new(sfu));

    // Two peers join.
    lifecycle.join("tenant-1", "room1", "peer-1").await.unwrap();
    lifecycle.join("tenant-1", "room1", "peer-2").await.unwrap();

    // First peer leaves.
    lifecycle.leave("tenant-1", "room1", "peer-1").unwrap();

    // Last peer leaves — room destroyed.
    let result = lifecycle.leave("tenant-1", "room1", "peer-2").unwrap();
    assert_eq!(result, LeaveResult::RoomDestroyed);

    // The map entry is gone.
    let map = lifecycle.sfu().rooms();
    assert!(map.lookup("tenant-1", "room1").is_err());

    println!("ROOM_DESTROYED_ON_LAST_LEAVE_MAP_ENTRY_GONE");
}

/// F1 — a replayed `leave` by the same peer cannot destroy a two-peer room.
///
/// Accounting is keyed by `(room_id, peer_id)`: the second leave finds no
/// join recorded for that peer, is refused, and must not take the room's
/// peer count to zero while the other peer is still connected.
#[tokio::test(flavor = "multi_thread")]
async fn double_leave_same_peer_room_survives() {
    let config = RtcConfig {
        max_workers: 4,
        listen_ip: std::net::IpAddr::from([127, 0, 0, 1]),
        ..RtcConfig::default()
    };
    let sfu = Sfu::new(config);
    let lifecycle = RoomLifecycle::new(Arc::new(sfu));

    // Two peers join.
    lifecycle.join("tenant-1", "room1", "peer-1").await.unwrap();
    lifecycle.join("tenant-1", "room1", "peer-2").await.unwrap();

    // The first peer leaves once — the room survives with one peer.
    let first = lifecycle.leave("tenant-1", "room1", "peer-1").unwrap();
    assert_eq!(first, LeaveResult::RoomSurvives { remaining: 1 });

    // The replayed leave by the same peer is refused: it was never matched
    // to a second join, so it must not drive the count to zero.
    let replayed = lifecycle.leave("tenant-1", "room1", "peer-1");
    assert!(
        matches!(replayed, Err(RoomLifecycleError::PeerNotInRoom { .. })),
        "a leave never matched to a join must be refused, got {replayed:?}"
    );

    // The room and its remaining peer are untouched.
    assert_eq!(lifecycle.peer_count("tenant-1", "room1"), 1);
    assert!(
        lifecycle.sfu().rooms().lookup("tenant-1", "room1").is_ok(),
        "the surviving peer's room must not be destroyed"
    );

    println!("DOUBLE_LEAVE_SAME_PEER_ROOM_SURVIVES");
}

/// F1 — a peer that never joined cannot destroy the room.
///
/// A socket holding a valid ticket for the room but that never emitted
/// `join` has no recorded join, so its `leave` is refused and the room
/// keeps both of its actual peers.
#[tokio::test(flavor = "multi_thread")]
async fn never_joined_peer_cannot_destroy_room() {
    let config = RtcConfig {
        max_workers: 4,
        listen_ip: std::net::IpAddr::from([127, 0, 0, 1]),
        ..RtcConfig::default()
    };
    let sfu = Sfu::new(config);
    let lifecycle = RoomLifecycle::new(Arc::new(sfu));

    // Two peers join.
    lifecycle.join("tenant-1", "room1", "peer-1").await.unwrap();
    lifecycle.join("tenant-1", "room1", "peer-2").await.unwrap();

    // A never-joined peer attempts to leave — refused.
    let refused = lifecycle.leave("tenant-1", "room1", "peer-never-joined");
    assert!(
        matches!(refused, Err(RoomLifecycleError::PeerNotInRoom { .. })),
        "a leave with no matching join must be refused, got {refused:?}"
    );
    assert_eq!(lifecycle.peer_count("tenant-1", "room1"), 2);
    assert!(
        lifecycle.sfu().rooms().lookup("tenant-1", "room1").is_ok(),
        "the room must survive a stranger's leave"
    );

    // The room is still destroyed by its peers' actual leaves.
    lifecycle.leave("tenant-1", "room1", "peer-1").unwrap();
    let last = lifecycle.leave("tenant-1", "room1", "peer-2").unwrap();
    assert_eq!(last, LeaveResult::RoomDestroyed);
    assert!(lifecycle.sfu().rooms().lookup("tenant-1", "room1").is_err());

    println!("NEVER_JOINED_PEER_CANNOT_DESTROY_ROOM");
}

/// TKT-207w AC3 — two tenants, same room id, two distinct rooms.
///
/// The room map key is `(tenant, room_id)`: joining `(tenant-a, room-x)` and
/// `(tenant-b, room-x)` creates two distinct routers, while a duplicate join
/// inside one tenant returns that tenant's own `router_id`. Tenant B's join
/// never reaches tenant A's room.
#[tokio::test(flavor = "multi_thread")]
async fn two_tenants_same_room_id_two_rooms() {
    let config = RtcConfig {
        max_workers: 4,
        listen_ip: std::net::IpAddr::from([127, 0, 0, 1]),
        ..RtcConfig::default()
    };
    let sfu = Sfu::new(config);
    let lifecycle = RoomLifecycle::new(Arc::new(sfu));

    let router_a = lifecycle
        .join("tenant-a", "room-x", "peer-a1")
        .await
        .unwrap();
    let router_b = lifecycle
        .join("tenant-b", "room-x", "peer-b1")
        .await
        .unwrap();
    assert_ne!(
        router_a, router_b,
        "the same room id under two tenants must be two distinct rooms"
    );

    // A duplicate join inside one tenant returns that tenant's router.
    let router_a2 = lifecycle
        .join("tenant-a", "room-x", "peer-a2")
        .await
        .unwrap();
    assert_eq!(
        router_a, router_a2,
        "a duplicate join in one tenant returns that tenant's router_id"
    );

    // Each tenant's key resolves to its own router; peer counts are per-tenant.
    assert_eq!(
        lifecycle
            .sfu()
            .router_for("tenant-a", "room-x")
            .unwrap()
            .router_id()
            .to_string(),
        router_a
    );
    assert_eq!(
        lifecycle
            .sfu()
            .router_for("tenant-b", "room-x")
            .unwrap()
            .router_id()
            .to_string(),
        router_b
    );
    assert_eq!(lifecycle.peer_count("tenant-a", "room-x"), 2);
    assert_eq!(lifecycle.peer_count("tenant-b", "room-x"), 1);

    println!("TWO_TENANTS_SAME_ROOM_ID_TWO_ROOMS");
}

/// TKT-207w AC4 — teardown isolation: tenant A's last-leave teardown of
/// `(tenant-a, room-x)` destroys A's room and tombstones `(A, R)`, while
/// tenant B's same-named room still resolves and is not tombstoned.
#[tokio::test(flavor = "multi_thread")]
async fn tenant_a_teardown_does_not_revoke_tenant_b_same_room() {
    use signal::rtc::signaling::TurnRevoker;

    let config = RtcConfig {
        max_workers: 4,
        listen_ip: std::net::IpAddr::from([127, 0, 0, 1]),
        ..RtcConfig::default()
    };
    let sfu = Arc::new(Sfu::new(config));
    let lifecycle = RoomLifecycle::new(Arc::clone(&sfu));

    // Zero grace: the last leave destroys immediately and runs the teardown
    // hook, wired exactly like the endpoint wires it — the compound
    // `tombstone(tenant_id, room_id)`.
    let revoker = Arc::new(TurnRevoker::new());
    let hook_revoker = Arc::clone(&revoker);
    lifecycle.set_teardown_hook(Arc::new(move |tenant_id: &str, room_id: &str| {
        hook_revoker.tombstone(tenant_id, room_id);
    }));

    let router_a = lifecycle
        .join("tenant-a", "room-x", "peer-a1")
        .await
        .unwrap();
    let router_b = lifecycle
        .join("tenant-b", "room-x", "peer-b1")
        .await
        .unwrap();
    assert_ne!(router_a, router_b);

    // Tenant A's last peer leaves: A's room is destroyed and tombstoned.
    let result = lifecycle.leave("tenant-a", "room-x", "peer-a1").unwrap();
    assert_eq!(result, LeaveResult::RoomDestroyed);
    assert!(lifecycle.sfu().router_for("tenant-a", "room-x").is_err());
    assert!(
        revoker.is_tombstoned("tenant-a", "room-x"),
        "tenant A's teardown must tombstone (A, R)"
    );

    // Tenant B's same-named room is untouched: still resolves, not tombstoned.
    assert!(
        lifecycle.sfu().router_for("tenant-b", "room-x").is_ok(),
        "tenant B's room must still resolve after tenant A's teardown"
    );
    assert!(
        !revoker.is_tombstoned("tenant-b", "room-x"),
        "tenant A's teardown must not revoke tenant B's same-named room"
    );
    assert_eq!(lifecycle.peer_count("tenant-b", "room-x"), 1);

    println!("TENANT_A_TEARDOWN_DOES_NOT_REVOKE_TENANT_B_SAME_ROOM");
}
