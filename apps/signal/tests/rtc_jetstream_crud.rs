//! TKT-207r W2 AC2 — session CRUD: `save_session_state` then
//! `load_session_state` returns the identical `SessionState` payload, and
//! `delete_session_state` then makes `load_session_state` return `None`.
//!
//! Bar: `cargo test -p signal --test rtc_jetstream_crud` exits 0.

use signal::rtc::signaling::jetstream_lifecycle::{
    JetStreamSessionStore, SessionState, jetstream_client_name,
};

fn sample_state() -> SessionState {
    SessionState {
        session_id: "sess-crud-1".to_string(),
        room_id: "room-crud".to_string(),
        tenant_id: "tenant-crud".to_string(),
        router_id: "router-crud-1".to_string(),
        peers: vec!["peer-1".to_string(), "peer-2".to_string()],
        turn_credential: Some("turn-user:turn-pass".to_string()),
        grace_started_unix: None,
        grace_duration_secs: 0,
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn save_load_delete_round_trip_returns_identical_payload() {
    let store = JetStreamSessionStore::in_memory();
    assert!(
        !store.is_jetstream_backed(),
        "hermetic mode must not claim a live JetStream backend"
    );

    let state = sample_state();
    store.save_session_state(&state).await.unwrap();

    let loaded = store
        .load_session_state("sess-crud-1")
        .await
        .unwrap()
        .expect("a saved session state must load back");
    assert_eq!(
        loaded, state,
        "load must return the identical SessionState payload"
    );
    assert_eq!(loaded.peer_count(), 2);
    assert_eq!(loaded.router_id, "router-crud-1");
    assert_eq!(
        loaded.turn_credential.as_deref(),
        Some("turn-user:turn-pass")
    );

    store.delete_session_state("sess-crud-1").await.unwrap();
    assert!(
        store
            .load_session_state("sess-crud-1")
            .await
            .unwrap()
            .is_none(),
        "after delete, load must return None"
    );

    // Delete is idempotent; load of a never-saved id is None.
    store.delete_session_state("sess-crud-1").await.unwrap();
    assert!(
        store
            .load_session_state("sess-never-saved")
            .await
            .unwrap()
            .is_none()
    );

    println!("JETSTREAM_CRUD_SAVE_LOAD_DELETE_ROUND_TRIP");
}

#[tokio::test(flavor = "multi_thread")]
async fn overwrite_replaces_payload_and_client_name_is_signal_pid() {
    let store = JetStreamSessionStore::in_memory();
    store.save_session_state(&sample_state()).await.unwrap();

    let mut updated = sample_state();
    updated.router_id = "router-crud-2".to_string();
    updated.peers = vec!["peer-1".to_string()];
    store.save_session_state(&updated).await.unwrap();

    let loaded = store
        .load_session_state("sess-crud-1")
        .await
        .unwrap()
        .unwrap();
    assert_eq!(loaded, updated, "save must overwrite the prior payload");

    // The NATS client name is `signal-${process_id}` (ticket-pinned).
    assert_eq!(
        jetstream_client_name(),
        format!("signal-{}", std::process::id())
    );

    println!("JETSTREAM_CRUD_OVERWRITE_AND_CLIENT_NAME");
}
