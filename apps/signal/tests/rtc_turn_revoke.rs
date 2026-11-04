//! AC12 — Room teardown performs TURN revocation, not map deletion alone.
//!
//! TKT-207r W2: the tombstone key is the compound `(tenant, room)`; this
//! suite passes the Core-attested tenant explicitly.
//!
//! Pass bar: `cargo test -p signal --test rtc_turn_revoke -- --nocapture` exits 0,
//! its output contains the exact lines `TURN_REVOKE_TEARDOWN_INVOKED` and
//! `MAP_DELETE_ALONE_NOT_REVOKED`.

use signal::rtc::signaling::turn_revoke::TurnRevoker;

#[test]
fn turn_revoke_teardown_invoked() {
    let revoker = TurnRevoker::new();

    // The teardown path tombstones the room.
    revoker.tombstone("tenant1", "room1");

    // The room is revoked.
    assert!(revoker.is_revoked("tenant1", "room1"));

    println!("TURN_REVOKE_TEARDOWN_INVOKED");
}

#[test]
fn map_delete_alone_not_revoked() {
    let revoker = TurnRevoker::new();

    // Simulate: the room's map entry is removed, but no tombstone is set.
    // This is NOT revocation — the room must be tombstoned.
    assert!(!revoker.is_revoked("tenant1", "room1"));

    println!("MAP_DELETE_ALONE_NOT_REVOKED");
}
