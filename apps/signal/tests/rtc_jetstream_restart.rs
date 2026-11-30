//! TKT-207r W2 AC3 — restart durability: state written before a
//! crash-equivalent (dropping the in-process impl, keeping the durable
//! backing) is readable after recovery via `JetStreamRoomLifecycle`.
//!
//! The shared backing is the KV bucket: it outlives the lifecycle/store
//! instances exactly as a JetStream bucket outlives a NATS client across
//! SIGKILL + restart. The recovered lifecycle is a fresh SFU + fresh
//! delegate over the same backing.
//!
//! Bar: `cargo test -p signal --test rtc_jetstream_restart` exits 0.

use signal::rtc::Sfu;
use signal::rtc::signaling::RoomLifecyclePort;
use signal::rtc::signaling::jetstream_lifecycle::{JetStreamRoomLifecycle, JetStreamSessionStore};
use std::sync::Arc;
use std::time::Duration;

#[tokio::test(flavor = "multi_thread")]
async fn durable_state_survives_crash_and_restart() {
    let backing = JetStreamSessionStore::shared_backing();

    // --- Boot 1: create a 1-1 session, join two peers. ---
    let router_id_before;
    {
        let sfu = Arc::new(Sfu::new(signal::rtc::RtcConfig::default()));
        let store = JetStreamSessionStore::in_memory_shared(Arc::clone(&backing));
        let lifecycle =
            JetStreamRoomLifecycle::in_memory_shared(Arc::clone(&sfu), store, Duration::ZERO);
        router_id_before = lifecycle
            .join("tenant-restart", "room-restart", "peer-1")
            .await
            .unwrap();
        let second = lifecycle
            .join("tenant-restart", "room-restart", "peer-2")
            .await
            .unwrap();
        assert_eq!(router_id_before, second);
        assert_eq!(lifecycle.peer_count("tenant-restart", "room-restart"), 2);
        // Crash-equivalent: drop the SFU, the store, and the lifecycle.
        // Only the durable backing (the KV bucket) survives.
    }

    // --- Restart: fresh SFU + fresh delegate, same durable backing. ---
    let sfu = Arc::new(Sfu::new(signal::rtc::RtcConfig::default()));
    let store = JetStreamSessionStore::in_memory_shared(Arc::clone(&backing));
    let recovered =
        JetStreamRoomLifecycle::in_memory_shared(Arc::clone(&sfu), store.clone(), Duration::ZERO);

    // The pre-crash durable record is readable after recovery.
    let loaded = store
        .load_session_state("tenant-restart.room-restart")
        .await
        .unwrap()
        .expect("durable session state must survive the restart");
    assert_eq!(loaded.room_id, "room-restart");
    assert_eq!(loaded.router_id, router_id_before);
    assert_eq!(
        loaded.peers,
        vec!["peer-1".to_string(), "peer-2".to_string()],
        "both pre-crash peers must be in the recovered record"
    );
    assert_eq!(loaded.peer_count(), 2);
    assert_eq!(loaded.tenant_id, "tenant-restart");
    assert!(loaded.grace_started_unix.is_none());

    // The recovered lifecycle is usable: a fresh join persists afresh.
    let new_router = recovered
        .join("tenant-restart", "room-restart", "peer-3")
        .await
        .unwrap();
    assert!(
        !new_router.is_empty(),
        "the recovered lifecycle must serve joins"
    );
    assert_eq!(recovered.peer_count("tenant-restart", "room-restart"), 1);

    println!("JETSTREAM_RESTART_DURABLE_STATE_SURVIVES");
}

#[tokio::test(flavor = "multi_thread")]
async fn tombstone_record_survives_restart() {
    let backing = JetStreamSessionStore::shared_backing();
    {
        let store = JetStreamSessionStore::in_memory_shared(Arc::clone(&backing));
        store
            .save_tombstone("tenant-restart", "room-gone")
            .await
            .unwrap();
    }
    // Restart: a new store over the same backing still sees the tombstone.
    let store = JetStreamSessionStore::in_memory_shared(backing);
    assert!(
        store
            .load_tombstone("tenant-restart", "room-gone")
            .await
            .unwrap(),
        "the tombstone KV record must survive the restart"
    );
    assert!(
        !store
            .load_tombstone("tenant-other", "room-gone")
            .await
            .unwrap(),
        "another tenant's room must not be tombstoned"
    );

    println!("JETSTREAM_RESTART_TOMBSTONE_SURVIVES");
}
