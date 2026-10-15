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
    let router_id = lifecycle.join("room1", "peer-1").await.unwrap();
    assert!(!router_id.is_empty(), "router_id should be populated");

    // The room exists in the map.
    assert_eq!(lifecycle.peer_count("room1"), 1);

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
    let router_id1 = lifecycle.join("room1", "peer-1").await.unwrap();

    // Second join to the same room returns the same router_id.
    let router_id2 = lifecycle.join("room1", "peer-2").await.unwrap();
    assert_eq!(
        router_id1, router_id2,
        "duplicate join should return same router_id"
    );
    assert_eq!(lifecycle.peer_count("room1"), 2);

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
    lifecycle.join("room1", "peer-1").await.unwrap();
    lifecycle.join("room1", "peer-2").await.unwrap();
    assert_eq!(lifecycle.peer_count("room1"), 2);

    // First peer leaves — room survives.
    let result = lifecycle.leave("room1", "peer-1").unwrap();
    assert_eq!(result, LeaveResult::RoomSurvives { remaining: 1 });
    assert_eq!(lifecycle.peer_count("room1"), 1);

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
    lifecycle.join("room1", "peer-1").await.unwrap();
    lifecycle.join("room1", "peer-2").await.unwrap();

    // First peer leaves.
    lifecycle.leave("room1", "peer-1").unwrap();

    // Last peer leaves — room destroyed.
    let result = lifecycle.leave("room1", "peer-2").unwrap();
    assert_eq!(result, LeaveResult::RoomDestroyed);

    // The map entry is gone.
    let map = lifecycle.sfu().rooms();
    assert!(map.lookup("room1").is_err());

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
    lifecycle.join("room1", "peer-1").await.unwrap();
    lifecycle.join("room1", "peer-2").await.unwrap();

    // The first peer leaves once — the room survives with one peer.
    let first = lifecycle.leave("room1", "peer-1").unwrap();
    assert_eq!(first, LeaveResult::RoomSurvives { remaining: 1 });

    // The replayed leave by the same peer is refused: it was never matched
    // to a second join, so it must not drive the count to zero.
    let replayed = lifecycle.leave("room1", "peer-1");
    assert!(
        matches!(replayed, Err(RoomLifecycleError::PeerNotInRoom { .. })),
        "a leave never matched to a join must be refused, got {replayed:?}"
    );

    // The room and its remaining peer are untouched.
    assert_eq!(lifecycle.peer_count("room1"), 1);
    assert!(
        lifecycle.sfu().rooms().lookup("room1").is_ok(),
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
    lifecycle.join("room1", "peer-1").await.unwrap();
    lifecycle.join("room1", "peer-2").await.unwrap();

    // A never-joined peer attempts to leave — refused.
    let refused = lifecycle.leave("room1", "peer-never-joined");
    assert!(
        matches!(refused, Err(RoomLifecycleError::PeerNotInRoom { .. })),
        "a leave with no matching join must be refused, got {refused:?}"
    );
    assert_eq!(lifecycle.peer_count("room1"), 2);
    assert!(
        lifecycle.sfu().rooms().lookup("room1").is_ok(),
        "the room must survive a stranger's leave"
    );

    // The room is still destroyed by its peers' actual leaves.
    lifecycle.leave("room1", "peer-1").unwrap();
    let last = lifecycle.leave("room1", "peer-2").unwrap();
    assert_eq!(last, LeaveResult::RoomDestroyed);
    assert!(lifecycle.sfu().rooms().lookup("room1").is_err());

    println!("NEVER_JOINED_PEER_CANNOT_DESTROY_ROOM");
}
