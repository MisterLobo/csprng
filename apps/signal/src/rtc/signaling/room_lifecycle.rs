//! Room lifecycle in-process (TKT-207c AC7, AC8; TKT-207q W1 grace period).
//!
//! Implements ADR-022a D1: the first peer to join creates the room and its
//! mediasoup `Router` (create-or-get), the last peer to leave destroys them.
//! Driven directly against the TKT-207b primitives with no gRPC hop.
//!
//! TKT-207q W1: when the peer count reaches zero the final
//! `remove_room` (+ teardown hook, i.e. the as-is `tombstone(room_id)`)
//! is deferred by the configured grace period
//! (`SignalingConfig::grace_period_duration_secs`). A duration of 0 keeps
//! the TKT-207c immediate-teardown behavior. During the window a rejoin
//! finds the same `router_id` and cancels the pending teardown; after the
//! window the room, its `Router`, and its map entry are destroyed.

use std::collections::HashMap;
use std::sync::{Arc, Mutex};
use std::time::Duration;

pub use super::RoomLifecyclePort;
use super::debug_cause::{RedactedRoomError, debug_cause, startup_debug_enabled};
use crate::rtc::Sfu;

/// Peer counts keyed by `((tenant_id, room_id), peer_id)` (TKT-207w).
type PeerCountsMap = HashMap<((String, String), String), usize>;

/// Final-teardown hook: runs once after `remove_room` when a grace-period
/// teardown finalizes — `(tenant_id, room_id)`, tenant first (TKT-207w).
/// The signaling plane wires the compound `tombstone(tenant_id, room_id)`
/// here.
pub type TeardownHook = Arc<dyn Fn(&str, &str) + Send + Sync>;

/// Errors from room lifecycle operations.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum RoomLifecycleError {
    /// The room could not be created.
    CreateFailed(String),
    /// The room could not be destroyed.
    DestroyFailed(String),
    /// A peer left a room it never joined (TKT-207c security fix F1).
    ///
    /// Room accounting is keyed by `(room_id, peer_id)`: a leave is only
    /// honored for a peer whose join was recorded. A socket replaying
    /// `leave`, or holding a valid ticket for a room it never joined, is
    /// refused — it must not drive another room's peer count to zero and
    /// destroy it out from under the peers still in it.
    PeerNotInRoom { room_id: String, peer_id: String },
}

impl std::fmt::Display for RoomLifecycleError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::CreateFailed(reason) => write!(f, "create_failed: {reason}"),
            Self::DestroyFailed(reason) => write!(f, "destroy_failed: {reason}"),
            Self::PeerNotInRoom { room_id, peer_id } => {
                write!(f, "peer_not_in_room: {room_id}/{peer_id}")
            }
        }
    }
}

impl std::error::Error for RoomLifecycleError {}

/// Manages room lifecycle: create-or-get on first join, destroy on last leave.
///
/// The room→router map is the only path to a `Router` handle. When the last
/// peer leaves, the room, its `Router`, and its map entry are destroyed.
///
/// Peer counts are keyed by `(room_id, peer_id)`, not by room (TKT-207c
/// security fix F1): a leave decrements only the count recorded for the
/// leaving peer's own join, and a leave with no matching join is refused.
pub struct RoomLifecycle {
    sfu: Arc<Sfu>,
    /// Peer counts keyed by `((tenant_id, room_id), peer_id)`. `Arc`-wrapped
    /// so the detached grace-period finalizer shares it without a runtime
    /// context.
    peer_counts: Arc<Mutex<PeerCountsMap>>,
    /// Grace period between the peer count reaching zero and the final
    /// `remove_room` + teardown hook. Zero = immediate teardown (TKT-207c
    /// AC8 parity). Never a hardcoded literal at the call site: the wiring
    /// reads `SignalingConfig::grace_period_duration_secs`.
    grace_period: Duration,
    /// Pending teardowns keyed by `(tenant_id, room_id)`: the generation
    /// number of the latest leave-to-zero. A rejoin removes the entry, so
    /// `finalize` aborts when the generation no longer matches.
    pending_teardowns: Arc<Mutex<HashMap<(String, String), u64>>>,
    /// Final-teardown hook (the signaling plane wires the as-is
    /// `tombstone(room_id)` here). Runs after the grace window, after
    /// `remove_room`. Unset = no hook (plain lifecycle use).
    teardown_hook: Arc<Mutex<Option<TeardownHook>>>,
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
        Self::with_grace_period(sfu, Duration::ZERO)
    }

    /// Create a room lifecycle manager with a grace period between the peer
    /// count reaching zero and the final room teardown (TKT-207q W1).
    /// `Duration::ZERO` keeps the TKT-207c immediate-teardown behavior.
    #[must_use]
    pub fn with_grace_period(sfu: Arc<Sfu>, grace_period: Duration) -> Self {
        Self {
            sfu,
            peer_counts: Arc::new(Mutex::new(HashMap::new())),
            grace_period,
            pending_teardowns: Arc::new(Mutex::new(HashMap::new())),
            teardown_hook: Arc::new(Mutex::new(None)),
        }
    }

    /// Install the final-teardown hook (wired by the signaling plane to the
    /// as-is `tombstone(room_id)`). Invoked once per finalized teardown,
    /// after `remove_room`, only if the grace window elapsed with no rejoin.
    pub fn set_teardown_hook(&self, hook: TeardownHook) {
        *self
            .teardown_hook
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner()) = Some(hook);
    }

    /// Whether a teardown for `(tenant_id, room_id)` is pending (in its grace window).
    #[must_use]
    pub fn teardown_pending(&self, tenant_id: &str, room_id: &str) -> bool {
        self.pending_teardowns
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .contains_key(&(tenant_id.to_string(), room_id.to_string()))
    }

    /// A peer joins a room — create-or-get.
    ///
    /// On first join, creates the room and its `Router`. On subsequent joins,
    /// returns the existing `router_id`. Increments the peer count recorded
    /// for `(room_id, peer_id)` — the key its own leave decrements.
    pub async fn join(
        &self,
        tenant_id: &str,
        room_id: &str,
        peer_id: &str,
    ) -> Result<String, RoomLifecycleError> {
        // Create-or-get the room.
        let route = match self.sfu.create_room(tenant_id, room_id).await {
            Ok(route) => route,
            Err(crate::rtc::RoomError::AlreadyExists(_)) => {
                // Room already exists — get the existing route.
                self.sfu
                    .router_for(tenant_id, room_id)
                    .map_err(|e| RoomLifecycleError::CreateFailed(e.to_string()))?
            }
            Err(e) => return Err(RoomLifecycleError::CreateFailed(e.to_string())),
        };

        // Increment the peer count for this peer.
        let mut counts = self
            .peer_counts
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        let count = counts
            .entry((
                (tenant_id.to_string(), room_id.to_string()),
                peer_id.to_string(),
            ))
            .or_insert(0);
        *count += 1;
        drop(counts);

        // A (re)join cancels any pending grace-period teardown: the room
        // survives and the same `router_id` is returned (TKT-207q W1).
        self.pending_teardowns
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .remove(&(tenant_id.to_string(), room_id.to_string()));

        Ok(route.router_id().to_string())
    }

    /// A peer leaves a room — destroy on last leave.
    ///
    /// The leave is keyed by the leaving peer's own identity: it decrements
    /// only the count recorded for `(room_id, peer_id)`, and a leave with no
    /// matching join is refused ([`RoomLifecycleError::PeerNotInRoom`]) rather
    /// than allowed to drive the room's count to zero. When the departing
    /// peer was the room's last, the room, its `Router`, and its map entry
    /// are destroyed.
    pub fn leave(
        &self,
        tenant_id: &str,
        room_id: &str,
        peer_id: &str,
    ) -> Result<LeaveResult, RoomLifecycleError> {
        let mut counts = self
            .peer_counts
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());

        let key = (
            (tenant_id.to_string(), room_id.to_string()),
            peer_id.to_string(),
        );
        let Some(count) = counts.get_mut(&key) else {
            let err = RoomLifecycleError::PeerNotInRoom {
                room_id: room_id.to_string(),
                peer_id: peer_id.to_string(),
            };
            // Disclosed exception: room/peer ids may resolve to participant
            // PII, so only that substring is redacted; the raw variant is
            // preserved. No ticket, bearer, JWT, tenant or TURN secret exists
            // on this path.
            debug_cause(
                "room_lifecycle_leave",
                &RedactedRoomError(&err),
                startup_debug_enabled(),
            );
            return Err(err);
        };

        *count -= 1;
        if *count == 0 {
            // This peer's joins are all accounted for — drop its key.
            counts.remove(&key);
        }

        let remaining = room_peer_count(&counts, tenant_id, room_id);

        if remaining == 0 {
            drop(counts); // Release the lock before the SFU call.

            if self.grace_period.is_zero() {
                // Immediate teardown (TKT-207c AC8 parity; 0 = immediate).
                // Remove from the room→router map.
                if !self.sfu.rooms().remove_room(tenant_id, room_id) {
                    debug_cause(
                        "room_lifecycle_teardown",
                        &"teardown found no room map entry",
                        startup_debug_enabled(),
                    );
                }
                self.run_teardown_hook(tenant_id, room_id);
                Ok(LeaveResult::RoomDestroyed)
            } else {
                // Grace window (TKT-207q W1): the peer count has reached
                // zero first; only now does the timer run. The room stays
                // map-resident for `grace_period` so a rejoin finds the
                // same `router_id`; `remove_room` + the teardown hook run
                // in `finalize_teardown` once the window elapses.
                let generation = {
                    let mut pending = self
                        .pending_teardowns
                        .lock()
                        .unwrap_or_else(|poisoned| poisoned.into_inner());
                    let key = (tenant_id.to_string(), room_id.to_string());
                    let generation = pending.get(&key).copied().unwrap_or(0) + 1;
                    pending.insert(key, generation);
                    generation
                };
                self.spawn_teardown_finalize(tenant_id, room_id, generation);
                Ok(LeaveResult::TeardownPending)
            }
        } else {
            Ok(LeaveResult::RoomSurvives { remaining })
        }
    }

    /// Run the final-teardown hook (the compound
    /// `tombstone(tenant_id, room_id)`), if one is installed.
    fn run_teardown_hook(&self, tenant_id: &str, room_id: &str) {
        let hook = self
            .teardown_hook
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .clone();
        if let Some(hook) = hook {
            hook(tenant_id, room_id);
        }
    }

    /// Schedule `finalize_teardown` after the grace period without blocking
    /// the caller: a tokio timer when a runtime is present, a parked thread
    /// otherwise (hermetic tests and non-async callers).
    fn spawn_teardown_finalize(&self, tenant_id: &str, room_id: &str, generation: u64) {
        let tenant_id = tenant_id.to_string();
        let room_id = room_id.to_string();
        let grace_period = self.grace_period;
        match tokio::runtime::Handle::try_current() {
            Ok(handle) => {
                let this = self.pending_handle();
                handle.spawn(async move {
                    tokio::time::sleep(grace_period).await;
                    this.finalize_teardown(&tenant_id, &room_id, generation);
                });
            }
            Err(_) => {
                let this = self.pending_handle();
                std::thread::spawn(move || {
                    std::thread::sleep(grace_period);
                    this.finalize_teardown(&tenant_id, &room_id, generation);
                });
            }
        }
    }

    /// Shared handle handed to the detached grace-period finalizer: clones
    /// of the `Arc`-wrapped state, so the finalizer needs neither a runtime
    /// context nor a back-reference to the lifecycle.
    fn pending_handle(&self) -> PendingTeardownHandle {
        PendingTeardownHandle {
            sfu: Arc::clone(&self.sfu),
            peer_counts: Arc::clone(&self.peer_counts),
            pending_teardowns: Arc::clone(&self.pending_teardowns),
            teardown_hook: Arc::clone(&self.teardown_hook),
        }
    }

    /// Get the current peer count for a room — the sum over its peer keys.
    #[must_use]
    pub fn peer_count(&self, tenant_id: &str, room_id: &str) -> usize {
        let counts = self
            .peer_counts
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        room_peer_count(&counts, tenant_id, room_id)
    }

    /// Get a reference to the SFU.
    #[must_use]
    pub fn sfu(&self) -> &Arc<Sfu> {
        &self.sfu
    }
}

/// Shared handle carried by the detached grace-period finalizer (TKT-207q W1).
struct PendingTeardownHandle {
    sfu: Arc<Sfu>,
    peer_counts: Arc<Mutex<PeerCountsMap>>,
    pending_teardowns: Arc<Mutex<HashMap<(String, String), u64>>>,
    teardown_hook: Arc<Mutex<Option<TeardownHook>>>,
}

impl PendingTeardownHandle {
    /// Finalize a pending teardown whose grace window has elapsed: destroy
    /// the room, its `Router`, and its map entry, then run the teardown
    /// hook. Aborts (no destroy) when a rejoin cancelled the window — the
    /// pending generation no longer matches, or the peer count is non-zero
    /// again (belt-and-braces against a join racing the finalizer).
    /// Mirrors the pre-existing `leave` pattern of dropping the counts lock
    /// before the SFU `remove_room` call.
    fn finalize_teardown(&self, tenant_id: &str, room_id: &str, generation: u64) {
        let key = (tenant_id.to_string(), room_id.to_string());
        {
            let mut pending = self
                .pending_teardowns
                .lock()
                .unwrap_or_else(|poisoned| poisoned.into_inner());
            if pending.get(&key).copied() != Some(generation) {
                return;
            }
            let counts = self
                .peer_counts
                .lock()
                .unwrap_or_else(|poisoned| poisoned.into_inner());
            if room_peer_count(&counts, tenant_id, room_id) != 0 {
                pending.remove(&key);
                return;
            }
            pending.remove(&key);
        }
        // Remove from the room→router map, then run the teardown hook.
        if !self.sfu.rooms().remove_room(tenant_id, room_id) {
            debug_cause(
                "room_lifecycle_teardown",
                &"teardown found no room map entry",
                startup_debug_enabled(),
            );
        }
        let hook = self
            .teardown_hook
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .clone();
        if let Some(hook) = hook {
            hook(tenant_id, room_id);
        }
    }
}

/// The result of a peer leaving a room.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LeaveResult {
    /// The room still has peers.
    RoomSurvives { remaining: usize },
    /// The last peer left and the room was destroyed (grace period 0, or
    /// the grace window elapsed with no rejoin).
    RoomDestroyed,
    /// The last peer left; the peer count reached zero and the grace-period
    /// timer is running. The room stays map-resident until the window
    /// elapses (a rejoin cancels it and returns the same `router_id`).
    TeardownPending,
}

#[async_trait::async_trait]
impl RoomLifecyclePort for RoomLifecycle {
    async fn join(
        &self,
        tenant_id: &str,
        room_id: &str,
        peer_id: &str,
    ) -> Result<String, RoomLifecycleError> {
        RoomLifecycle::join(self, tenant_id, room_id, peer_id).await
    }

    fn leave(
        &self,
        tenant_id: &str,
        room_id: &str,
        peer_id: &str,
    ) -> Result<LeaveResult, RoomLifecycleError> {
        RoomLifecycle::leave(self, tenant_id, room_id, peer_id)
    }

    fn peer_count(&self, tenant_id: &str, room_id: &str) -> usize {
        RoomLifecycle::peer_count(self, tenant_id, room_id)
    }

    fn set_teardown_hook(&self, hook: TeardownHook) {
        RoomLifecycle::set_teardown_hook(self, hook);
    }
}

/// Total live peers in `(tenant_id, room_id)` — the sum over its peer keys.
fn room_peer_count(counts: &PeerCountsMap, tenant_id: &str, room_id: &str) -> usize {
    let wanted = (tenant_id.to_string(), room_id.to_string());
    counts
        .iter()
        .filter(|(key, _)| key.0 == wanted)
        .map(|(_, count)| *count)
        .sum()
}
