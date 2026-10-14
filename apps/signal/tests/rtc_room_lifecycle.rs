//! AC7 + AC8 — Room lifecycle in-process.
//!
//! AC7: room + Router created on first join (create-or-get), join returns router_id.
//! AC8: room, Router, and map entry destroyed on last leave.

use signal::rtc::signaling::room_lifecycle::{LeaveResult, RoomLifecycle};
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
    let router_id = lifecycle.join("room1").await.unwrap();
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
    let router_id1 = lifecycle.join("room1").await.unwrap();

    // Second join to the same room returns the same router_id.
    let router_id2 = lifecycle.join("room1").await.unwrap();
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
    lifecycle.join("room1").await.unwrap();
    lifecycle.join("room1").await.unwrap();
    assert_eq!(lifecycle.peer_count("room1"), 2);

    // First peer leaves — room survives.
    let result = lifecycle.leave("room1").unwrap();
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
    lifecycle.join("room1").await.unwrap();
    lifecycle.join("room1").await.unwrap();

    // First peer leaves.
    lifecycle.leave("room1").unwrap();

    // Last peer leaves — room destroyed.
    let result = lifecycle.leave("room1").unwrap();
    assert_eq!(result, LeaveResult::RoomDestroyed);

    // The map entry is gone.
    let map = lifecycle.sfu().rooms();
    assert!(map.lookup("room1").is_err());

    println!("ROOM_DESTROYED_ON_LAST_LEAVE_MAP_ENTRY_GONE");
}
