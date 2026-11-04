//! TKT-207r W2 AC5 — tombstone key shape: `tombstone(tenant, room)` marks
//! `(tenant, room)` revoked and does not mark a different tenant's same
//! `room_id` revoked. The pre-compound-key bare-key read path stays
//! backward-compatible during the transition.
//!
//! Bar: `cargo test -p signal --test rtc_jetstream_tombstone` exits 0.

use signal::rtc::signaling::jetstream_lifecycle::{
    JetStreamSessionStore, legacy_tombstone_subject, tombstone_subject,
};
use signal::rtc::signaling::turn_revoke::TurnRevoker;

#[test]
fn tombstone_marks_compound_key_revoked_tenant_scoped() {
    let revoker = TurnRevoker::new();
    assert!(!revoker.is_revoked("tenant-a", "room-1"));

    assert!(
        revoker.tombstone("tenant-a", "room-1"),
        "first tombstone must report newly-tombstoned"
    );
    assert!(
        revoker.is_revoked("tenant-a", "room-1"),
        "the tombstoned (tenant, room) must be revoked"
    );
    assert!(
        !revoker.is_revoked("tenant-b", "room-1"),
        "a different tenant's same room_id must NOT be revoked"
    );

    // Idempotent: a second tombstone reports already-tombstoned.
    assert!(!revoker.tombstone("tenant-a", "room-1"));

    println!("JETSTREAM_TOMBSTONE_COMPOUND_KEY_TENANT_SCOPED");
}

#[test]
fn legacy_bare_tombstone_read_stays_backward_compatible() {
    let revoker = TurnRevoker::new();
    revoker.tombstone_legacy("room-old");
    assert!(
        revoker.is_revoked("tenant-a", "room-old"),
        "a pre-compound-key bare revocation must remain effective on read"
    );
    assert!(!revoker.is_revoked("tenant-a", "room-new"));

    // KV subjects: writes are compound, the bare key is read-only legacy.
    assert_eq!(
        tombstone_subject("tenant-a", "room-1"),
        "Tombstones.tenant-a.room-1"
    );
    assert_eq!(legacy_tombstone_subject("room-1"), "Tombstones.room-1");

    println!("JETSTREAM_TOMBSTONE_LEGACY_READ_COMPATIBLE");
}

#[tokio::test(flavor = "multi_thread")]
async fn store_tombstone_kv_subjects_are_tenant_scoped() {
    let store = JetStreamSessionStore::in_memory();
    assert!(!store.load_tombstone("tenant-a", "room-1").await.unwrap());

    store.save_tombstone("tenant-a", "room-1").await.unwrap();
    assert!(store.load_tombstone("tenant-a", "room-1").await.unwrap());
    assert!(
        !store.load_tombstone("tenant-b", "room-1").await.unwrap(),
        "the KV tombstone record must be tenant-scoped"
    );

    println!("JETSTREAM_TOMBSTONE_KV_TENANT_SCOPED");
}
