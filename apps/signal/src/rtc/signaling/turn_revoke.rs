//! TURN credential revocation at room teardown (TKT-207c AC12; TKT-207r W2 M2).
//!
//! Implements ADR-022 D5 item 2: the teardown path performs the recorded
//! revocation — stop minting for the room (tombstone), the outstanding
//! credential stays valid only until its embedded expiry. Removing the
//! room→router map entry alone is **not** revocation.
//!
//! TKT-207r W2 (M2, revocation record only): the tombstone key is the
//! compound `(tenant_id, room_id)` — `HashSet<(String, String)>` — so one
//! tenant's teardown never revokes another tenant's room that happens to
//! share a `room_id`. The tenant operand is the Core-attested tenant from
//! the validated join-ticket claims, threaded through `dispose_peer`
//! (`endpoint.rs`). The full ADR-022b Deferred row 10 authorization-path
//! rekey is the M2 build's scope (TKT-207l), not this record.
//!
//! Backward-compatible read: revocations written before the compound-key
//! change as bare `room_id` keys are still honoured by the read path
//! (`is_tombstoned` / `is_revoked` consult the legacy bare set as well as
//! the compound set); writes always use the compound key. A legacy bare
//! entry therefore revokes the room for every tenant during the transition
//! — losing a revocation would be worse than over-revoking — while new
//! compound entries are strictly tenant-scoped.

use std::collections::HashSet;
use std::sync::Mutex;

/// Errors from TURN revocation.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum TurnRevokerError {
    /// The room was already tombstoned.
    AlreadyTombstoned,
}

/// Manages TURN revocation by tombstoning rooms.
///
/// A tombstoned room: (1) refuses new mints, (2) does not count as "revoked"
/// by map-entry removal alone — the tombstone is the revocation record.
pub struct TurnRevoker {
    /// Compound revocation record: `(tenant_id, room_id)` (TKT-207r W2 M2).
    tombstoned_rooms: Mutex<HashSet<(String, String)>>,
    /// Legacy bare `room_id` revocations written before the compound-key
    /// change. Read-only during the transition: honoured by the read path,
    /// never written by new code (except the explicit
    /// [`TurnRevoker::tombstone_legacy`] escape hatch).
    legacy_tombstoned_rooms: Mutex<HashSet<String>>,
}

impl std::fmt::Debug for TurnRevoker {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("TurnRevoker")
            .field(
                "tombstoned_count",
                &self.tombstoned_rooms.lock().map(|m| m.len()).unwrap_or(0),
            )
            .field(
                "legacy_tombstoned_count",
                &self
                    .legacy_tombstoned_rooms
                    .lock()
                    .map(|m| m.len())
                    .unwrap_or(0),
            )
            .finish()
    }
}

impl TurnRevoker {
    /// Create a new TURN revoker.
    #[must_use]
    pub fn new() -> Self {
        Self {
            tombstoned_rooms: Mutex::new(HashSet::new()),
            legacy_tombstoned_rooms: Mutex::new(HashSet::new()),
        }
    }

    /// Tombstone a room — the revocation record (compound key).
    ///
    /// Returns `true` if the `(tenant_id, room_id)` pair was newly
    /// tombstoned, `false` if it was already tombstoned. Tombstoning one
    /// tenant's room never marks another tenant's same `room_id` revoked.
    pub fn tombstone(&self, tenant_id: &str, room_id: &str) -> bool {
        let mut rooms = self
            .tombstoned_rooms
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        rooms.insert((tenant_id.to_string(), room_id.to_string()))
    }

    /// Record a legacy bare `room_id` tombstone (pre-compound-key shape).
    ///
    /// New code does not call this: it exists so the read path's
    /// backward-compatibility behaviour is explicit and testable, and for
    /// the grace-finalizer fallback when no tenant was recorded for a room
    /// (a bare revocation is safer than no revocation). Returns `true` if
    /// the bare key was newly recorded.
    pub fn tombstone_legacy(&self, room_id: &str) -> bool {
        let mut rooms = self
            .legacy_tombstoned_rooms
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        rooms.insert(room_id.to_string())
    }

    /// Check if a room is tombstoned (no new mints).
    ///
    /// Backward-compatible read: true when the compound `(tenant_id,
    /// room_id)` record exists or a legacy bare `room_id` record exists
    /// from before the key-shape change.
    #[must_use]
    pub fn is_tombstoned(&self, tenant_id: &str, room_id: &str) -> bool {
        let compound = self
            .tombstoned_rooms
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .contains(&(tenant_id.to_string(), room_id.to_string()));
        if compound {
            return true;
        }
        self.legacy_tombstoned_rooms
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .contains(room_id)
    }

    /// Returns true if the room's TURN revocation has been performed.
    ///
    /// This is the positive case: the room is tombstoned, meaning the
    /// teardown path has stopped minting and the outstanding credential
    /// will die at its embedded expiry.
    #[must_use]
    pub fn is_revoked(&self, tenant_id: &str, room_id: &str) -> bool {
        self.is_tombstoned(tenant_id, room_id)
    }
}

impl Default for TurnRevoker {
    fn default() -> Self {
        Self::new()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn tombstone_marks_room_revoked() {
        let revoker = TurnRevoker::new();
        assert!(!revoker.is_revoked("tenant1", "room1"));
        revoker.tombstone("tenant1", "room1");
        assert!(revoker.is_revoked("tenant1", "room1"));
    }

    #[test]
    fn map_delete_alone_is_not_revocation() {
        // This test demonstrates that removing a map entry without tombstoning
        // does NOT constitute revocation.
        let revoker = TurnRevoker::new();
        // Simulate: room exists, map entry is removed, but no tombstone.
        // is_revoked returns false — the room was NOT revoked.
        assert!(!revoker.is_revoked("tenant1", "room1"));
    }

    #[test]
    fn tombstone_is_tenant_scoped() {
        let revoker = TurnRevoker::new();
        revoker.tombstone("tenant-a", "room1");
        assert!(revoker.is_revoked("tenant-a", "room1"));
        assert!(
            !revoker.is_revoked("tenant-b", "room1"),
            "one tenant's tombstone must not revoke another tenant's same room_id"
        );
    }

    #[test]
    fn legacy_bare_tombstone_is_still_honoured_on_read() {
        let revoker = TurnRevoker::new();
        revoker.tombstone_legacy("room-old");
        assert!(
            revoker.is_revoked("any-tenant", "room-old"),
            "a pre-compound-key bare revocation must remain effective during the transition"
        );
        assert!(!revoker.is_revoked("any-tenant", "room-other"));
    }
}
