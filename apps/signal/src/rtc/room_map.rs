//! Room → Router map (TKT-207b AC4).
//!
//! ADR-022 D3: one `Router` per room, and the server-authoritative room→router
//! map is the isolation boundary — "no media path without a map entry
//! authorizing it" (ADR-022:197-213). This module is therefore the *only* place
//! a `Router` handle is reachable from: nothing else in the SFU core holds one,
//! and an id absent from the map yields an error rather than a handle.
//!
//! The map is bidirectional on purpose. `room_id -> router` answers "where does
//! this room live"; `router_id -> room_id` answers the question a consume
//! request actually asks — "which room owns the router this request names".
//! Without the reverse direction, a `router_id` that no room owns would have no
//! defined answer, which is exactly the unmapped-router case AC4 refuses.

use std::collections::HashMap;
use std::sync::Mutex;

use mediasoup::prelude::{Router, RouterOptions};
use mediasoup::router::RouterId;
use mediasoup::worker::{Worker, WorkerId};

use crate::rtc::{codecs::mvp_media_codecs, lock};

/// Server-authoritative room identifier.
///
/// A newtype rather than a bare `String` so a room id cannot be passed where a
/// router id, worker id, or arbitrary string is expected.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct RoomId(String);

impl RoomId {
    /// Wrap a room id.
    #[must_use]
    pub fn new(id: &str) -> Self {
        Self(id.to_string())
    }

    /// The id as a string slice.
    #[must_use]
    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl std::fmt::Display for RoomId {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str(&self.0)
    }
}

impl From<&str> for RoomId {
    fn from(id: &str) -> Self {
        Self::new(id)
    }
}

/// Why a router lookup produced no handle.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum RouterLookupError {
    /// The room has no entry in the map — `router_not_found`.
    NoRouter {
        /// The tenant that was asked for.
        tenant_id: String,
        /// The room that was asked for.
        room_id: RoomId,
    },
    /// The room has an entry, but the router behind it is not in the reverse
    /// map — `unmapped_router`.
    UnmappedRouter {
        /// The tenant that was asked for.
        tenant_id: String,
        /// The room whose entry is inconsistent.
        room_id: RoomId,
        /// The router id that has no owning room.
        router_id: RouterId,
    },
    /// A router id was supplied that no room owns — `unmapped_router`.
    RouterNotOwned {
        /// The router id that no room owns.
        router_id: RouterId,
    },
}

impl std::fmt::Display for RouterLookupError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            RouterLookupError::NoRouter { tenant_id, room_id } => write!(
                f,
                "no_router: room \"{room_id}\" for tenant \"{tenant_id}\" is not in the room→router map"
            ),
            RouterLookupError::UnmappedRouter {
                tenant_id,
                room_id,
                router_id,
            } => write!(
                f,
                "unmapped_router: room \"{room_id}\" for tenant \"{tenant_id}\" points at router \"{router_id}\", which no room owns"
            ),
            RouterLookupError::RouterNotOwned { router_id } => {
                write!(
                    f,
                    "unmapped_router: router \"{router_id}\" is owned by no room"
                )
            }
        }
    }
}

impl std::error::Error for RouterLookupError {}

/// A resolved room→router entry: the only way a `Router` handle leaves this
/// module, and it always carries the room that authorized it.
#[derive(Debug, Clone)]
pub struct RoomRoute {
    tenant_id: String,
    room_id: RoomId,
    worker_id: WorkerId,
    router: Router,
}

impl RoomRoute {
    /// The tenant this route belongs to — the key's tenant is the room's
    /// tenancy; there is no separate tenancy fact.
    #[must_use]
    pub fn tenant_id(&self) -> &str {
        &self.tenant_id
    }

    /// The room this route belongs to.
    #[must_use]
    pub fn room_id(&self) -> &RoomId {
        &self.room_id
    }

    /// The worker hosting the router.
    #[must_use]
    pub fn worker_id(&self) -> WorkerId {
        self.worker_id
    }

    /// The router id, without handing out the handle.
    #[must_use]
    pub fn router_id(&self) -> RouterId {
        self.router.id()
    }

    /// The router handle, for the codec/transport surface that needs it.
    #[must_use = "the router handle is the map's authorization for this room"]
    pub fn router(&self) -> &Router {
        &self.router
    }
}

/// The server-authoritative room→router map, keyed by `(tenant, room_id)`
/// (TKT-207w): the key's tenant is the room's tenancy, so the same room id
/// under two tenants is two distinct rooms.
pub struct RoomRouterMap {
    rooms: Mutex<HashMap<(String, String), RoomRoute>>,
    by_router: Mutex<HashMap<RouterId, (String, String)>>,
}

impl std::fmt::Debug for RoomRouterMap {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        let rooms = lock(&self.rooms);
        f.debug_struct("RoomRouterMap")
            .field("room_count", &rooms.len())
            .field("router_count", &lock(&self.by_router).len())
            .finish()
    }
}

impl Default for RoomRouterMap {
    fn default() -> Self {
        Self::new()
    }
}

impl RoomRouterMap {
    /// An empty map.
    #[must_use]
    pub fn new() -> Self {
        Self {
            rooms: Mutex::new(HashMap::new()),
            by_router: Mutex::new(HashMap::new()),
        }
    }

    /// Rooms currently mapped.
    #[must_use]
    pub fn room_count(&self) -> usize {
        lock(&self.rooms).len()
    }

    /// Rooms currently mapped onto a given worker.
    #[must_use]
    pub fn rooms_on_worker(&self, worker_id: WorkerId) -> usize {
        lock(&self.rooms)
            .values()
            .filter(|route| route.worker_id == worker_id)
            .count()
    }

    /// Every mapped room id, sorted so callers get a stable order.
    #[must_use]
    pub fn room_ids(&self) -> Vec<RoomId> {
        let mut ids: Vec<RoomId> = lock(&self.rooms)
            .keys()
            .map(|(_, room_id)| RoomId::new(room_id))
            .collect();
        ids.sort();
        ids
    }

    /// Resolve a room to its router, or refuse.
    ///
    /// Both directions are checked: a room entry whose router is not in the
    /// reverse map is reported as [`RouterLookupError::UnmappedRouter`] rather
    /// than returning a handle the map cannot account for.
    pub fn lookup(&self, tenant_id: &str, room_id: &str) -> Result<RoomRoute, RouterLookupError> {
        let key = (tenant_id.to_string(), room_id.to_string());
        let route =
            lock(&self.rooms)
                .get(&key)
                .cloned()
                .ok_or_else(|| RouterLookupError::NoRouter {
                    tenant_id: tenant_id.to_string(),
                    room_id: RoomId::new(room_id),
                })?;

        let owner = lock(&self.by_router).get(&route.router_id()).cloned();
        match owner {
            Some(owner)
                if owner
                    == (
                        route.tenant_id().to_string(),
                        route.room_id().as_str().to_string(),
                    ) =>
            {
                Ok(route)
            }
            _ => Err(RouterLookupError::UnmappedRouter {
                tenant_id: tenant_id.to_string(),
                room_id: route.room_id.clone(),
                router_id: route.router_id(),
            }),
        }
    }

    /// Resolve a router id to the room that owns it, or refuse.
    ///
    /// No caller tenant operand: a `RouterId` is unique per `(tenant, room)`
    /// router, so the reverse index's compound value carries the tenant.
    pub fn lookup_router(&self, router_id: &RouterId) -> Result<RoomRoute, RouterLookupError> {
        let (tenant_id, room_id) = lock(&self.by_router).get(router_id).cloned().ok_or(
            RouterLookupError::RouterNotOwned {
                router_id: *router_id,
            },
        )?;
        self.lookup(&tenant_id, &room_id)
    }

    /// Create a router on `worker` and map `room_id` to it.
    ///
    /// The router is created with the MVP codec set (Opus + VP8 + H.264), so
    /// every room's router advertises the same caps.
    ///
    /// A room id that is already mapped is refused with [`RoomError::AlreadyExists`]
    /// rather than silently overwriting the existing entry — overwriting would
    /// leave the old router id in the reverse map pointing at this room, so a
    /// caller holding the old router would resolve to the wrong route.
    pub async fn create_room(
        &self,
        tenant_id: &str,
        room_id: &str,
        worker: &Worker,
        worker_id: WorkerId,
    ) -> Result<RoomRoute, crate::rtc::RoomError> {
        let room_id = RoomId::new(room_id);
        let key = (tenant_id.to_string(), room_id.as_str().to_string());

        if lock(&self.rooms).contains_key(&key) {
            return Err(crate::rtc::RoomError::AlreadyExists(room_id));
        }

        let router = worker
            .create_router(RouterOptions::new(mvp_media_codecs()))
            .await
            .map_err(|error| crate::rtc::RoomError::RouterCreate {
                room_id: room_id.clone(),
                reason: error.to_string(),
            })?;

        let route = RoomRoute {
            tenant_id: tenant_id.to_string(),
            room_id: room_id.clone(),
            worker_id,
            router,
        };
        let router_id = route.router_id();
        lock(&self.rooms).insert(key.clone(), route.clone());
        lock(&self.by_router).insert(router_id, key);
        Ok(route)
    }

    /// Drop a room and its reverse entry. Returns whether anything was removed.
    pub fn remove_room(&self, tenant_id: &str, room_id: &str) -> bool {
        let key = (tenant_id.to_string(), room_id.to_string());
        let removed = lock(&self.rooms).remove(&key);
        match removed {
            Some(route) => {
                lock(&self.by_router).remove(&route.router_id());
                true
            }
            None => false,
        }
    }
}
