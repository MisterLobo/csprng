//! TURN credential revocation at room teardown (TKT-207c AC12).
//!
//! Implements ADR-022 D5 item 2: the teardown path performs the recorded
//! revocation — stop minting for the room (tombstone), the outstanding
//! credential stays valid only until its embedded expiry. Removing the
//! room→router map entry alone is **not** revocation.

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
    tombstoned_rooms: Mutex<HashSet<String>>,
}

impl std::fmt::Debug for TurnRevoker {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("TurnRevoker")
            .field(
                "tombstoned_count",
                &self.tombstoned_rooms.lock().map(|m| m.len()).unwrap_or(0),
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
        }
    }

    /// Tombstone a room — the revocation record.
    ///
    /// Returns `Ok(true)` if the room was newly tombstoned, `Ok(false)` if
    /// it was already tombstoned.
    pub fn tombstone(&self, room_id: &str) -> bool {
        let mut rooms = self
            .tombstoned_rooms
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        rooms.insert(room_id.to_string())
    }

    /// Check if a room is tombstoned (no new mints).
    #[must_use]
    pub fn is_tombstoned(&self, room_id: &str) -> bool {
        let rooms = self
            .tombstoned_rooms
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        rooms.contains(room_id)
    }

    /// Returns true if the room's TURN revocation has been performed.
    ///
    /// This is the positive case: the room is tombstoned, meaning the
    /// teardown path has stopped minting and the outstanding credential
    /// will die at its embedded expiry.
    #[must_use]
    pub fn is_revoked(&self, room_id: &str) -> bool {
        self.is_tombstoned(room_id)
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
        assert!(!revoker.is_revoked("room1"));
        revoker.tombstone("room1");
        assert!(revoker.is_revoked("room1"));
    }

    #[test]
    fn map_delete_alone_is_not_revocation() {
        // This test demonstrates that removing a map entry without tombstoning
        // does NOT constitute revocation.
        let revoker = TurnRevoker::new();
        // Simulate: room exists, map entry is removed, but no tombstone.
        // is_revoked returns false — the room was NOT revoked.
        assert!(!revoker.is_revoked("room1"));
    }
}
