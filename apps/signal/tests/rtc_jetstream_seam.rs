//! TKT-207r W2 AC1 — seam implemented: `JetStreamRoomLifecycle` implements
//! the existing `RoomLifecyclePort` trait (`join`/`leave`/`peer_count`
//! callable through `Arc<dyn RoomLifecyclePort>`), holds the JetStream
//! session store, and persists a durable record on join.
//!
//! Bar: `cargo test -p signal --test rtc_jetstream_seam` exits 0.

use signal::rtc::Sfu;
use signal::rtc::signaling::RoomLifecyclePort;
use signal::rtc::signaling::jetstream_lifecycle::{JetStreamRoomLifecycle, JetStreamSessionStore};
use signal::rtc::signaling::room_lifecycle::LeaveResult;
use std::sync::Arc;
use std::time::Duration;

#[tokio::test(flavor = "multi_thread")]
async fn jetstream_lifecycle_implements_room_lifecycle_port() {
    let sfu = Arc::new(Sfu::new(signal::rtc::RtcConfig::default()));
    let lifecycle = JetStreamRoomLifecycle::in_memory(Arc::clone(&sfu));

    // Through the trait object — the exact seam the endpoint holds.
    let port: Arc<dyn RoomLifecyclePort> = Arc::new(lifecycle);
    let router_id = port
        .join("tenant-seam", "room-seam", "peer-1")
        .await
        .unwrap();
    assert!(!router_id.is_empty(), "join must return a router_id");
    assert_eq!(port.peer_count("tenant-seam", "room-seam"), 1);

    let second = port
        .join("tenant-seam", "room-seam", "peer-2")
        .await
        .unwrap();
    assert_eq!(router_id, second, "create-or-get: same router_id");
    assert_eq!(port.peer_count("tenant-seam", "room-seam"), 2);

    let first_leave = port.leave("tenant-seam", "room-seam", "peer-1").unwrap();
    assert_eq!(first_leave, LeaveResult::RoomSurvives { remaining: 1 });
    assert_eq!(port.peer_count("tenant-seam", "room-seam"), 1);

    let last_leave = port.leave("tenant-seam", "room-seam", "peer-2").unwrap();
    assert_eq!(last_leave, LeaveResult::RoomDestroyed);
    assert_eq!(port.peer_count("tenant-seam", "room-seam"), 0);

    println!("JETSTREAM_SEAM_PORT_IMPLEMENTED");
}

#[tokio::test(flavor = "multi_thread")]
async fn jetstream_lifecycle_persists_join_and_deletes_on_destroy() {
    let sfu = Arc::new(Sfu::new(signal::rtc::RtcConfig::default()));
    let backing = JetStreamSessionStore::shared_backing();
    let store = JetStreamSessionStore::in_memory_shared(Arc::clone(&backing));
    let lifecycle =
        JetStreamRoomLifecycle::in_memory_shared(Arc::clone(&sfu), store.clone(), Duration::ZERO);

    let router_id = lifecycle
        .join("tenant-seam", "room-seam2", "peer-1")
        .await
        .unwrap();

    // Durable record written by join, readable back through the store.
    let saved = store
        .load_session_state("tenant-seam.room-seam2")
        .await
        .unwrap()
        .expect("join must persist a SessionState record");
    assert_eq!(saved.room_id, "room-seam2");
    assert_eq!(saved.router_id, router_id);
    assert_eq!(saved.peers, vec!["peer-1".to_string()]);
    assert_eq!(saved.peer_count(), 1);
    assert_eq!(saved.tenant_id, "tenant-seam");

    // Last leave destroys the room and deletes the durable record.
    lifecycle
        .leave("tenant-seam", "room-seam2", "peer-1")
        .unwrap();
    assert!(
        store
            .load_session_state("tenant-seam.room-seam2")
            .await
            .unwrap()
            .is_none(),
        "RoomDestroyed must delete the durable session record"
    );

    println!("JETSTREAM_SEAM_PERSIST_JOIN_DELETE_ON_DESTROY");
}
