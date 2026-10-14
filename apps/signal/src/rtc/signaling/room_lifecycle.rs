//! Room lifecycle in-process (TKT-207c AC7, AC8).
//!
//! Implements ADR-022a D1: the first peer to join creates the room and its
//! mediasoup `Router` (create-or-get), the last peer to leave destroys them.
//! Driven directly against the TKT-207b primitives with no gRPC hop.

use std::collections::HashMap;
use std::sync::{Arc, Mutex};

pub use super::RoomLifecyclePort;
use crate::rtc::Sfu;

/// Errors from room lifecycle operations.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum RoomLifecycleError {
    /// The room could not be created.
    CreateFailed(String),
    /// The room could not be destroyed.
    DestroyFailed(String),
}

impl std::fmt::Display for RoomLifecycleError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::CreateFailed(reason) => write!(f, "create_failed: {reason}"),
            Self::DestroyFailed(reason) => write!(f, "destroy_failed: {reason}"),
        }
    }
}

impl std::error::Error for RoomLifecycleError {}

/// Manages room lifecycle: create-or-get on first join, destroy on last leave.
///
/// The room→router map is the only path to a `Router` handle. When the last
/// peer leaves, the room, its `Router`, and its map entry are destroyed.
pub struct RoomLifecycle {
    sfu: Arc<Sfu>,
    /// Peer count per room.
    peer_counts: Mutex<HashMap<String, usize>>,
}

impl std::fmt::Debug for RoomLifecycle {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("RoomLifecycle")
            .field("sfu", &self.sfu)
            .finish()
    }
}

impl RoomLifecycle {
    /// Create a new room lifecycle manager with the given SFU.
    ///
    /// The SFU is shared with the signaling plane (TKT-207c decision-log row 9,
    /// 2026-10-15): the lifecycle drives room→`Router` lifetime while the
    /// endpoint drives per-peer transports — one `Sfu`, two drivers, both
    /// resolving through the same room→router map.
    #[must_use]
    pub fn new(sfu: Arc<Sfu>) -> Self {
        Self {
            sfu,
            peer_counts: Mutex::new(HashMap::new()),
        }
    }

    /// A peer joins a room — create-or-get.
    ///
    /// On first join, creates the room and its `Router`. On subsequent joins,
    /// returns the existing `router_id`. Increments the peer count.
    pub async fn join(&self, room_id: &str) -> Result<String, RoomLifecycleError> {
        // Create-or-get the room.
        let route = match self.sfu.create_room(room_id).await {
            Ok(route) => route,
            Err(crate::rtc::RoomError::AlreadyExists(_)) => {
                // Room already exists — get the existing route.
                self.sfu
                    .router_for(room_id)
                    .map_err(|e| RoomLifecycleError::CreateFailed(e.to_string()))?
            }
            Err(e) => return Err(RoomLifecycleError::CreateFailed(e.to_string())),
        };

        // Increment peer count.
        let mut counts = self
            .peer_counts
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        let count = counts.entry(room_id.to_string()).or_insert(0);
        *count += 1;

        Ok(route.router_id().to_string())
    }

    /// A peer leaves a room — destroy on last leave.
    ///
    /// Decrements the peer count. When the count reaches zero, destroys the
    /// room, its `Router`, and its map entry.
    pub fn leave(&self, room_id: &str) -> Result<LeaveResult, RoomLifecycleError> {
        let mut counts = self
            .peer_counts
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());

        let count = counts
            .get_mut(room_id)
            .ok_or_else(|| RoomLifecycleError::DestroyFailed("room not found".to_string()))?;

        *count -= 1;

        if *count == 0 {
            // Last peer left — destroy the room.
            counts.remove(room_id);
            drop(counts); // Release the lock before async work.

            // Remove from the room→router map.
            self.sfu.rooms().remove_room(room_id);

            Ok(LeaveResult::RoomDestroyed)
        } else {
            Ok(LeaveResult::RoomSurvives { remaining: *count })
        }
    }

    /// Get the current peer count for a room.
    #[must_use]
    pub fn peer_count(&self, room_id: &str) -> usize {
        self.peer_counts
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .get(room_id)
            .copied()
            .unwrap_or(0)
    }

    /// Get a reference to the SFU.
    #[must_use]
    pub fn sfu(&self) -> &Arc<Sfu> {
        &self.sfu
    }
}

/// The result of a peer leaving a room.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LeaveResult {
    /// The room still has peers.
    RoomSurvives { remaining: usize },
    /// The last peer left and the room was destroyed.
    RoomDestroyed,
}

#[async_trait::async_trait]
impl RoomLifecyclePort for RoomLifecycle {
    async fn join(&self, room_id: &str) -> Result<String, RoomLifecycleError> {
        RoomLifecycle::join(self, room_id).await
    }

    fn leave(&self, room_id: &str) -> Result<LeaveResult, RoomLifecycleError> {
        RoomLifecycle::leave(self, room_id)
    }

    fn peer_count(&self, room_id: &str) -> usize {
        RoomLifecycle::peer_count(self, room_id)
    }
}
