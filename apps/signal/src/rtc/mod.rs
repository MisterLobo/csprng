//! SFU core — mediasoup `Worker`/`Router`/`WebRtcTransport` on the signal runtime (TKT-207b).
//!
//! Implements ADR-022 D1 (mediasoup-rust is the SFU, compiled into the signal
//! binary) and D3 (one `Router` per room, with the server-authoritative
//! room→router map as the isolation boundary). socket.io signaling (TKT-207c),
//! the `Rtc` gRPC service and TURN/coturn (TKT-207d) are out of scope and
//! absent here.
//!
//! # Boundaries this module keeps
//!
//! - **No environment lookups.** `G-INTERIM-RTC-ENFORCEMENT` scans
//!   `apps/signal/src/rtc/**` against an exact-name environment allowlist that
//!   is currently empty, so configuration arrives as [`RtcConfig`] and is never
//!   read from the process environment in this module.
//! - **No `unsafe`.** The crate-level `forbid(unsafe_code)` covers production
//!   builds; nothing here needs an exception to it.
//! - **No long-lived key material.** DTLS certificates are generated in memory
//!   by the mediasoup worker (`WorkerSettings::dtls_files` stays `None`); no
//!   PEM file is written, read, or committed.
//! - **Map-scoped authorization.** [`RoomRouterMap`] is the only path to a
//!   [`Router`] handle, and every publish/consume resolves through it.
//!
//! # Shape
//!
//! ```text
//! Sfu
//!  ├── WorkerPool         bounded count of mediasoup Worker threads   (AC3)
//!  ├── RoomRouterMap      room_id -> Router, router_id -> room_id     (AC4)
//!  ├── TransportRegistry  WebRtcTransport lifecycle + DTLS prints     (AC5)
//!  └── authorize / produce / consume, all map-scoped                  (AC6)
//! ```

use std::net::IpAddr;
use std::sync::{Mutex, MutexGuard};

use mediasoup::prelude::Router;
use mediasoup::worker::{WorkerId, WorkerLogLevel};

pub mod authorize;
pub mod codecs;
pub mod producer_discovery;
pub mod room_map;
pub mod signaling;
pub mod transport;
pub mod worker;

#[cfg(test)]
#[path = "tests/rtc_announced_address.rs"]
mod rtc_announced_address;

pub use authorize::{AuthorizationError, Authorizer, ConsumeGrant, ProducerRegistry, PublishGrant};
pub use codecs::mvp_media_codecs;
pub use room_map::{RoomId, RoomRoute, RoomRouterMap, RouterLookupError};
pub use transport::{TransportError, TransportRegistry, WebRtcTransportHandle};
pub use worker::{WorkerPool, WorkerSpawnError};

/// Bounded SFU configuration.
///
/// Every value is supplied by the caller — this module performs no environment
/// lookup (see the module docs). The deployment wiring that fills these fields
/// from ConfigMaps is TKT-207c/207d work.
#[derive(Debug, Clone)]
pub struct RtcConfig {
    /// Hard upper bound on concurrently live mediasoup `Worker`s.
    pub max_workers: usize,
    /// First RTC port of the range handed to worker slot 0.
    pub rtc_port_base: u16,
    /// Distance between consecutive worker slots' port ranges.
    pub rtc_port_stride: u16,
    /// Width of each worker slot's port range, minus one.
    pub rtc_port_span: u16,
    /// Address the worker's ICE/DTLS/RTP sockets bind to.
    pub listen_ip: IpAddr,
    /// Optional address announced to ICE candidates (NAT/ingress deployments).
    pub announced_address: Option<String>,
    /// Verbosity of the mediasoup worker's own log output.
    pub worker_log_level: WorkerLogLevel,
}

impl Default for RtcConfig {
    fn default() -> Self {
        Self {
            max_workers: 4,
            rtc_port_base: 10_000,
            rtc_port_stride: 1_000,
            rtc_port_span: 999,
            listen_ip: IpAddr::from([0, 0, 0, 0]),
            announced_address: None,
            worker_log_level: WorkerLogLevel::Error,
        }
    }
}

impl RtcConfig {
    /// Configuration with an explicit worker bound and every other field at its
    /// default.
    #[must_use]
    pub fn with_max_workers(max_workers: usize) -> Self {
        Self {
            max_workers,
            ..Self::default()
        }
    }

    /// The exclusive RTC port range for a worker slot.
    ///
    /// Disjoint per slot so co-located workers never contend for a port. Returns
    /// `None` when the computed range would run past `u16::MAX`.
    #[must_use]
    pub fn port_range_for_slot(&self, slot: usize) -> Option<std::ops::RangeInclusive<u16>> {
        let start = u32::from(self.rtc_port_base) + (slot as u32) * u32::from(self.rtc_port_stride);
        let end = start + u32::from(self.rtc_port_span);
        if end > u32::from(u16::MAX) {
            return None;
        }
        Some((start as u16)..=(end as u16))
    }
}

/// Lock a mutex, recovering from poisoning.
///
/// A panic while a lock is held leaves the guarded maps structurally intact
/// (every mutation is a single map operation), so recovering is strictly better
/// than turning an unrelated panic into a second panic here.
pub(crate) fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex
        .lock()
        .unwrap_or_else(|poisoned| poisoned.into_inner())
}

/// Failure to create a room.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum RoomError {
    /// The worker pool could not provide a worker.
    Worker(WorkerSpawnError),
    /// A room with this id already has a router.
    AlreadyExists(RoomId),
    /// mediasoup refused to create the router.
    RouterCreate { room_id: RoomId, reason: String },
}

impl std::fmt::Display for RoomError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            RoomError::Worker(error) => write!(f, "{error}"),
            RoomError::AlreadyExists(room_id) => {
                write!(f, "room \"{room_id}\" already has a router")
            }
            RoomError::RouterCreate { room_id, reason } => {
                write!(f, "router create failed for room \"{room_id}\": {reason}")
            }
        }
    }
}

impl std::error::Error for RoomError {}

impl From<WorkerSpawnError> for RoomError {
    fn from(error: WorkerSpawnError) -> Self {
        RoomError::Worker(error)
    }
}

/// The SFU core: a bounded worker pool, the room→router map, and the transport
/// registry, with map-scoped authorization over both.
pub struct Sfu {
    config: RtcConfig,
    pool: WorkerPool,
    rooms: RoomRouterMap,
    transports: TransportRegistry,
}

impl std::fmt::Debug for Sfu {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("Sfu")
            .field("max_workers", &self.config.max_workers)
            .field("worker_count", &self.pool.worker_count())
            .field("room_count", &self.rooms.room_count())
            .field("transport_count", &self.transports.len())
            .finish()
    }
}

impl Default for Sfu {
    fn default() -> Self {
        Self::new(RtcConfig::default())
    }
}

impl Sfu {
    /// Build the SFU core. No worker is spawned until one is asked for.
    #[must_use]
    pub fn new(config: RtcConfig) -> Self {
        Self {
            pool: WorkerPool::new(config.clone()),
            config,
            rooms: RoomRouterMap::new(),
            transports: TransportRegistry::new(),
        }
    }

    /// The configuration this SFU was built with.
    #[must_use]
    pub fn config(&self) -> &RtcConfig {
        &self.config
    }

    /// Live mediasoup workers.
    #[must_use]
    pub fn worker_count(&self) -> usize {
        self.pool.worker_count()
    }

    /// The enforced worker bound.
    #[must_use]
    pub fn max_workers(&self) -> usize {
        self.pool.max_workers()
    }

    /// The room→router map.
    #[must_use]
    pub fn rooms(&self) -> &RoomRouterMap {
        &self.rooms
    }

    /// The transport registry.
    #[must_use]
    pub fn transports(&self) -> &TransportRegistry {
        &self.transports
    }

    /// Spawn a worker, subject to the bound.
    pub async fn spawn_worker(&self) -> Result<WorkerId, WorkerSpawnError> {
        self.pool.spawn_worker().await
    }

    /// The router for a room, or the map's refusal. The only router accessor.
    pub fn router_for(
        &self,
        tenant_id: &str,
        room_id: &str,
    ) -> Result<RoomRoute, RouterLookupError> {
        self.rooms.lookup(tenant_id, room_id)
    }

    /// Create the router for a room and record it in the room→router map.
    ///
    /// The room is placed on the least-loaded live worker; a worker is spawned
    /// only when the pool is empty, so a bounded pool packs rooms onto workers
    /// instead of growing one worker per room.
    pub async fn create_room(
        &self,
        tenant_id: &str,
        room_id: &str,
    ) -> Result<RoomRoute, RoomError> {
        if self.rooms.lookup(tenant_id, room_id).is_ok() {
            return Err(RoomError::AlreadyExists(RoomId::new(room_id)));
        }

        let worker_id = match self.pick_worker() {
            Some(worker_id) => worker_id,
            None => self.spawn_worker().await?,
        };
        let worker = self
            .pool
            .worker(worker_id)
            .ok_or_else(|| RoomError::RouterCreate {
                room_id: RoomId::new(room_id),
                reason: format!("worker \"{worker_id}\" vanished from the pool"),
            })?;

        self.rooms
            .create_room(tenant_id, room_id, &worker, worker_id)
            .await
    }

    /// Create a `WebRtcTransport` for a room, through the room→router map.
    ///
    /// This is the only way to obtain a transport: the map is consulted first,
    /// and an unmapped room yields no router and therefore no transport.
    pub async fn create_transport(
        &self,
        tenant_id: &str,
        room_id: &str,
    ) -> Result<WebRtcTransportHandle, TransportError> {
        let route = self
            .rooms
            .lookup(tenant_id, room_id)
            .map_err(TransportError::NoRoute)?;
        self.transports.create(&route, &self.config).await
    }

    /// The least-loaded live worker, ties broken by the worker id so the choice
    /// is deterministic.
    fn pick_worker(&self) -> Option<WorkerId> {
        self.pool
            .worker_ids()
            .into_iter()
            .min_by_key(|worker_id| (self.rooms.rooms_on_worker(*worker_id), *worker_id))
    }
}

/// Re-export so callers can name the router type without importing mediasoup.
pub type RouterHandle = Router;
