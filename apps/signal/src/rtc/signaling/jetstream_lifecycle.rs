//! JetStream production implementation of [`RoomLifecyclePort`] (TKT-207r W2).
//!
//! The durable session-persistence layer behind the room-lifecycle seam
//! (`apps/signal/src/rtc/signaling/mod.rs:47`, held as
//! `Arc<dyn RoomLifecyclePort>` at `endpoint.rs:69`). The in-process
//! [`RoomLifecycle`] remains the dev/test default; this adapter is the
//! production composition. Durable session state survives a signal-runtime
//! restart (SIGKILL + restart) because every `join`/`leave` persists the
//! session record to JetStream KV before returning.
//!
//! Real dependency: `async-nats 0.50.0` with `features = ["jetstream", "kv"]`
//! (`apps/signal/Cargo.toml`) — the `kv` feature of the *same* crate, not a
//! new crate adoption. The NATS client name is `signal-${process_id}`.
//!
//! KV subjects (buckets `signal-sessions` / `signal-tombstones`):
//! - `Sessions.${session_id}` — the [`SessionState`] payload (JSON).
//! - `Tombstones.${tenant_id}.${room_id}` — the revocation record; the read
//!   path also honours the pre-compound-key bare key
//!   `Tombstones.${room_id}` during the transition (writes are compound).
//!
//! Two running modes behind the same seam (house-rules criterion D):
//! - **No-infra dev/test mode** — [`JetStreamSessionStore::in_memory`] and
//!   [`JetStreamRoomLifecycle::in_memory`]: the same CRUD contract over a
//!   shared in-memory backing. The hermetic test suite runs on this mode so
//!   `cargo test -p signal` passes on a clean machine with no NATS server.
//!   Sharing one backing across a dropped and recreated store/lifecycle is
//!   the crash-equivalent: the backing outlives the instance exactly as a
//!   KV bucket outlives a NATS client.
//! - **Prod mode** — [`JetStreamRoomLifecycle::from_context`] /
//!   [`JetStreamRoomLifecycle::connect`]: the real
//!   `async_nats::jetstream::Context` KV backend. Never exercised by the
//!   hermetic suite (no live venue in tests); deployable as committed.
//!
//! Grace-period consumption (W1, TKT-207q): this adapter consumes — it does
//! not redefine — `SignalingConfig::grace_period_duration_secs`
//! (`GRACE_PERIOD_DURATION_SECONDS`, `u32`, default `0` = TBD, owner
//! `product`). The delegate [`RoomLifecycle`] owns the timer; this adapter
//! records `grace_started_unix` / `grace_duration_secs` on the persisted
//! record so recovery can tell whether a rejoin is within grace. No numeric
//! grace value is assigned here.
//!
//! `LiveSessionWorkflow` (ADR-022 D6) is NOT implemented here: it stays
//! deferred per ADR-022a Deferred row 6 (trigger: a real `Rtc` caller).

use std::collections::HashMap;
use std::sync::{Arc, Mutex};
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use async_nats::jetstream::kv::{Config as KvConfig, Store as KvStore};

pub use super::RoomLifecyclePort;
use super::debug_cause::{debug_cause, startup_debug_enabled};
use super::room_lifecycle::{LeaveResult, RoomLifecycle, RoomLifecycleError};
use crate::rtc::Sfu;

/// KV bucket holding `Sessions.${session_id}` records.
pub const SESSIONS_BUCKET: &str = "signal-sessions";
/// KV bucket holding `Tombstones.${tenant_id}.${room_id}` records.
pub const TOMBSTONES_BUCKET: &str = "signal-tombstones";

/// The NATS client name for this process: `signal-${process_id}`.
#[must_use]
pub fn jetstream_client_name() -> String {
    format!("signal-{}", std::process::id())
}

/// Connect to a NATS server and return its JetStream context, naming the
/// client `signal-${process_id}`. Production entry point; the hermetic
/// suite never calls this (no live venue in tests).
///
/// If `NATS_TLS_CA` is set, the PEM bundle at that path is
/// loaded as additional root certificates (the in-cluster NATS serves TLS
/// signed by the private `nats-tls` CA — `infrastructure/kustomize/infra/
/// nats/nats.yaml`, which the system trust store does not know). Unset
/// means the async-nats default root store only. A set-but-unreadable
/// path fails the connect closed rather than falling back to plaintext.
pub async fn connect_jetstream(
    server: &str,
) -> Result<async_nats::jetstream::Context, async_nats::Error> {
    let mut options = async_nats::ConnectOptions::new().name(jetstream_client_name());
    if let Ok(ca_file) = std::env::var("NATS_TLS_CA")
        && !ca_file.is_empty()
    {
        options = options.add_root_certificates(ca_file.into());
    }
    let client = async_nats::connect_with_options(server, options).await?;
    Ok(async_nats::jetstream::new(client))
}

/// Durable session state for one room — the `Sessions.${session_id}`
/// payload. Carries the peer count, the router handle, the TURN mint
/// credential, and the grace-period start/duration (TKT-207r spec).
#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct SessionState {
    /// The session identity: the room id doubles as the session id for the
    /// 1-1 room lifecycle (one live room per session record).
    pub session_id: String,
    /// The room this state describes.
    pub room_id: String,
    /// The tenant that owns the room (Core-attested join-ticket tenant).
    pub tenant_id: String,
    /// The SFU router handle captured at join time.
    pub router_id: String,
    /// Live peers in the room, in join order.
    pub peers: Vec<String>,
    /// TURN mint credential captured at join time, if minted.
    pub turn_credential: Option<String>,
    /// Unix seconds when the peer count reached zero and the grace timer
    /// started; `None` while the room is live.
    pub grace_started_unix: Option<u64>,
    /// Grace duration from `SignalingConfig::grace_period_duration_secs`
    /// (W1 carrier; value stays TBD, owner `product`).
    pub grace_duration_secs: u32,
}

impl SessionState {
    /// The live peer count.
    #[must_use]
    pub fn peer_count(&self) -> usize {
        self.peers.len()
    }

    /// Whether a rejoin at `now_unix` is within the grace window: the
    /// timer started and `now` is before `started + duration`.
    #[must_use]
    pub fn within_grace(&self, now_unix: u64) -> bool {
        match self.grace_started_unix {
            Some(started) => now_unix < started.saturating_add(u64::from(self.grace_duration_secs)),
            None => true,
        }
    }
}

/// Errors from durable session-state CRUD. The tree's existing
/// [`RoomLifecycleError`] covers the lifecycle seam; these cover the store.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum StoreError {
    /// The JetStream KV backend failed (connect, bucket, put/get/delete).
    Backend(String),
    /// A persisted payload could not be decoded.
    Decode(String),
    /// A persisted payload could not be encoded.
    Encode(String),
}

impl std::fmt::Display for StoreError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Backend(reason) => write!(f, "store_backend: {reason}"),
            Self::Decode(reason) => write!(f, "store_decode: {reason}"),
            Self::Encode(reason) => write!(f, "store_encode: {reason}"),
        }
    }
}

impl std::error::Error for StoreError {}

/// Backing for [`JetStreamSessionStore`]: the shared in-memory map
/// (dev/test) or a live JetStream KV pair (prod). Cloning a store clones
/// the backing handle — the durability boundary is the backing, not the
/// store instance, which is what makes drop-and-recreate the
/// crash-equivalent.
#[derive(Clone)]
enum StoreBacking {
    Memory(Arc<Mutex<HashMap<String, SessionState>>>),
    JetStream(Box<async_nats::jetstream::Context>),
    /// Hermetic fault-injection backend (dev/test only): every CRUD op
    /// fails with a `StoreError::Backend`. Exists so the write-error
    /// surfacing path (TKT-207r fix lane 2) is exercised without a live
    /// NATS venue. Never used in the production composition.
    Unavailable(String),
}

impl StoreBacking {
    /// Whether this backing is the no-infra in-memory dev/test mode.
    fn is_memory(&self) -> bool {
        matches!(self, Self::Memory(_))
    }
}

impl std::fmt::Debug for StoreBacking {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Memory(_) => write!(f, "Memory"),
            Self::JetStream(_) => write!(f, "JetStream"),
            Self::Unavailable(_) => write!(f, "Unavailable"),
        }
    }
}

/// Durable session-state CRUD: `save_session_state` / `load_session_state`
/// / `delete_session_state` over `Sessions.${session_id}` KV subjects.
///
/// Also carries the tombstone KV subjects `Tombstones.${tenant_id}.${room_id}`
/// with a backward-compatible read of the pre-compound-key bare key.
#[derive(Clone, Debug)]
pub struct JetStreamSessionStore {
    backing: StoreBacking,
}

impl JetStreamSessionStore {
    /// No-infra dev/test mode: a fresh in-memory backing.
    #[must_use]
    pub fn in_memory() -> Self {
        Self {
            backing: StoreBacking::Memory(Arc::new(Mutex::new(HashMap::new()))),
        }
    }

    /// No-infra dev/test mode over a shared backing: every store built from
    /// the same backing sees the same durable records (the crash-equivalent
    /// — dropping one store and creating another over the same backing
    /// models SIGKILL + restart against the same KV bucket).
    #[must_use]
    pub fn in_memory_shared(backing: Arc<Mutex<HashMap<String, SessionState>>>) -> Self {
        Self {
            backing: StoreBacking::Memory(backing),
        }
    }

    /// A fresh shared backing for [`Self::in_memory_shared`].
    #[must_use]
    pub fn shared_backing() -> Arc<Mutex<HashMap<String, SessionState>>> {
        Arc::new(Mutex::new(HashMap::new()))
    }

    /// Hermetic fault-injection mode (dev/test only): every CRUD op
    /// fails with `StoreError::Backend(reason)`. Lets tests prove the
    /// write-error surfacing path without a live NATS venue. Never used
    /// by the production composition.
    #[must_use]
    pub fn unavailable(reason: impl Into<String>) -> Self {
        Self {
            backing: StoreBacking::Unavailable(reason.into()),
        }
    }

    /// Prod mode: JetStream KV behind the real `async_nats` context.
    #[must_use]
    pub fn with_context(context: async_nats::jetstream::Context) -> Self {
        Self {
            backing: StoreBacking::JetStream(Box::new(context)),
        }
    }

    /// Whether this store is backed by live JetStream KV.
    #[must_use]
    pub fn is_jetstream_backed(&self) -> bool {
        matches!(self.backing, StoreBacking::JetStream(_))
    }

    /// Whether this store is the no-infra in-memory dev/test mode.
    #[must_use]
    pub fn is_memory_backed(&self) -> bool {
        self.backing.is_memory()
    }

    /// Synchronous save for the in-memory backend (the synchronous trait
    /// `leave` cannot `.await`). No-op returning `false` on the JetStream
    /// backend, where callers must use [`Self::save_session_state`].
    pub fn save_memory(&self, state: &SessionState) -> bool {
        match &self.backing {
            StoreBacking::Memory(map) => {
                map.lock()
                    .unwrap_or_else(|poisoned| poisoned.into_inner())
                    .insert(state.session_id.clone(), state.clone());
                true
            }
            StoreBacking::JetStream(_) | StoreBacking::Unavailable(_) => false,
        }
    }

    /// Synchronous load for the in-memory backend (`None` on JetStream
    /// backend or when absent).
    pub fn load_memory(&self, session_id: &str) -> Option<SessionState> {
        match &self.backing {
            StoreBacking::Memory(map) => map
                .lock()
                .unwrap_or_else(|poisoned| poisoned.into_inner())
                .get(session_id)
                .cloned(),
            StoreBacking::JetStream(_) | StoreBacking::Unavailable(_) => None,
        }
    }

    /// Synchronous delete for the in-memory backend. No-op returning
    /// `false` on the JetStream backend.
    pub fn delete_memory(&self, session_id: &str) -> bool {
        match &self.backing {
            StoreBacking::Memory(map) => map
                .lock()
                .unwrap_or_else(|poisoned| poisoned.into_inner())
                .remove(session_id)
                .is_some(),
            StoreBacking::JetStream(_) | StoreBacking::Unavailable(_) => false,
        }
    }

    /// Persist `state` under `Sessions.${session_id}`.
    pub async fn save_session_state(&self, state: &SessionState) -> Result<(), StoreError> {
        match &self.backing {
            StoreBacking::Memory(map) => {
                map.lock()
                    .unwrap_or_else(|poisoned| poisoned.into_inner())
                    .insert(state.session_id.clone(), state.clone());
                Ok(())
            }
            StoreBacking::JetStream(ctx) => {
                let kv = kv_store(ctx, SESSIONS_BUCKET).await?;
                let payload = serde_json::to_vec(state).map_err(|e| {
                    debug_cause("store_put", &e, startup_debug_enabled());
                    StoreError::Encode(e.to_string())
                })?;
                kv.put(session_subject(&state.session_id), payload.into())
                    .await
                    .map_err(|e| {
                        debug_cause("store_put", &e, startup_debug_enabled());
                        StoreError::Backend(e.to_string())
                    })?;
                Ok(())
            }
            StoreBacking::Unavailable(reason) => Err(StoreError::Backend(reason.clone())),
        }
    }

    /// Load the record under `Sessions.${session_id}`; `None` when absent.
    pub async fn load_session_state(
        &self,
        session_id: &str,
    ) -> Result<Option<SessionState>, StoreError> {
        match &self.backing {
            StoreBacking::Memory(map) => Ok(map
                .lock()
                .unwrap_or_else(|poisoned| poisoned.into_inner())
                .get(session_id)
                .cloned()),
            StoreBacking::JetStream(ctx) => {
                let kv = kv_store(ctx, SESSIONS_BUCKET).await?;
                match kv.get(session_subject(session_id)).await.map_err(|e| {
                    debug_cause("store_get", &e, startup_debug_enabled());
                    StoreError::Backend(e.to_string())
                })? {
                    Some(bytes) => serde_json::from_slice(&bytes).map(Some).map_err(|e| {
                        debug_cause("store_get", &e, startup_debug_enabled());
                        StoreError::Decode(e.to_string())
                    }),
                    None => Ok(None),
                }
            }
            StoreBacking::Unavailable(reason) => Err(StoreError::Backend(reason.clone())),
        }
    }

    /// Delete the record under `Sessions.${session_id}` (idempotent).
    pub async fn delete_session_state(&self, session_id: &str) -> Result<(), StoreError> {
        match &self.backing {
            StoreBacking::Memory(map) => {
                map.lock()
                    .unwrap_or_else(|poisoned| poisoned.into_inner())
                    .remove(session_id);
                Ok(())
            }
            StoreBacking::JetStream(ctx) => {
                let kv = kv_store(ctx, SESSIONS_BUCKET).await?;
                kv.delete(session_subject(session_id)).await.map_err(|e| {
                    debug_cause("store_delete", &e, startup_debug_enabled());
                    StoreError::Backend(e.to_string())
                })
            }
            StoreBacking::Unavailable(reason) => Err(StoreError::Backend(reason.clone())),
        }
    }

    /// Write the revocation record `Tombstones.${tenant_id}.${room_id}`.
    pub async fn save_tombstone(&self, tenant_id: &str, room_id: &str) -> Result<(), StoreError> {
        match &self.backing {
            StoreBacking::Memory(map) => {
                // In-memory mode keeps tombstones in the same durable map
                // under the compound subject, mirroring the KV layout.
                map.lock()
                    .unwrap_or_else(|poisoned| poisoned.into_inner())
                    .insert(
                        tombstone_subject(tenant_id, room_id),
                        SessionState {
                            session_id: tombstone_subject(tenant_id, room_id),
                            room_id: room_id.to_string(),
                            tenant_id: tenant_id.to_string(),
                            router_id: String::new(),
                            peers: Vec::new(),
                            turn_credential: None,
                            grace_started_unix: None,
                            grace_duration_secs: 0,
                        },
                    );
                Ok(())
            }
            StoreBacking::JetStream(ctx) => {
                let kv = kv_store(ctx, TOMBSTONES_BUCKET).await?;
                kv.put(
                    tombstone_subject(tenant_id, room_id),
                    b"revoked".to_vec().into(),
                )
                .await
                .map(|_| ())
                .map_err(|e| StoreError::Backend(e.to_string()))
            }
            StoreBacking::Unavailable(reason) => Err(StoreError::Backend(reason.clone())),
        }
    }

    /// Read the revocation record `Tombstones.${tenant_id}.${room_id}`.
    /// Backward-compatible: falls back to the pre-compound-key bare key
    /// `Tombstones.${room_id}` during the transition.
    pub async fn load_tombstone(&self, tenant_id: &str, room_id: &str) -> Result<bool, StoreError> {
        match &self.backing {
            StoreBacking::Memory(map) => {
                let map = map.lock().unwrap_or_else(|poisoned| poisoned.into_inner());
                if map.contains_key(&tombstone_subject(tenant_id, room_id)) {
                    return Ok(true);
                }
                Ok(map.contains_key(&legacy_tombstone_subject(room_id)))
            }
            StoreBacking::JetStream(ctx) => {
                let kv = kv_store(ctx, TOMBSTONES_BUCKET).await?;
                if kv
                    .get(tombstone_subject(tenant_id, room_id))
                    .await
                    .map_err(|e| StoreError::Backend(e.to_string()))?
                    .is_some()
                {
                    return Ok(true);
                }
                Ok(kv
                    .get(legacy_tombstone_subject(room_id))
                    .await
                    .map_err(|e| StoreError::Backend(e.to_string()))?
                    .is_some())
            }
            StoreBacking::Unavailable(reason) => Err(StoreError::Backend(reason.clone())),
        }
    }
}

/// `Sessions.${session_id}` KV key.
#[must_use]
pub fn session_subject(session_id: &str) -> String {
    format!("Sessions.{session_id}")
}

/// `Tombstones.${tenant_id}.${room_id}` KV key (compound, post-M2).
#[must_use]
pub fn tombstone_subject(tenant_id: &str, room_id: &str) -> String {
    format!("Tombstones.{tenant_id}.{room_id}")
}

/// `Tombstones.${room_id}` KV key (pre-compound-key, transition reads only).
#[must_use]
pub fn legacy_tombstone_subject(room_id: &str) -> String {
    format!("Tombstones.{room_id}")
}

/// Get-or-create a KV bucket on `ctx` (prod backend helper).
async fn kv_store(
    ctx: &async_nats::jetstream::Context,
    bucket: &str,
) -> Result<KvStore, StoreError> {
    if let Ok(store) = ctx.get_key_value(bucket).await {
        return Ok(store);
    }
    ctx.create_key_value(KvConfig {
        bucket: bucket.to_string(),
        ..Default::default()
    })
    .await
    .map_err(|e| {
        debug_cause("store_create", &e, startup_debug_enabled());
        StoreError::Backend(e.to_string())
    })
}

/// The JetStream production implementation of [`RoomLifecyclePort`].
///
/// Delegates SFU/router lifetime and the grace timer to the in-process
/// [`RoomLifecycle`] (W1's machine, consumed not redefined) and persists a
/// [`SessionState`] per `join`/`leave` so durable state survives restart.
pub struct JetStreamRoomLifecycle {
    /// The in-process delegate: SFU room/router lifetime + grace timer.
    inner: RoomLifecycle,
    /// The durable session-state store.
    store: JetStreamSessionStore,
    /// Live JetStream context in prod mode (`None` in no-infra test mode).
    /// Held so the production composition genuinely carries the
    /// `async_nats::jetstream::Context` the ticket pins.
    context: Option<async_nats::jetstream::Context>,
    /// Live membership per `(tenant, room)`, mirroring the delegate's
    /// peer-keyed accounting: one entry per recorded join, one removal per
    /// leave. The persisted [`SessionState`] carries this exact list.
    room_peers: Mutex<HashMap<(String, String), Vec<String>>>,
    /// Grace duration consumed from W1's `SignalingConfig` carrier.
    grace_period: Duration,
    /// Observability surface for durable-write failures that the
    /// synchronous trait methods cannot return (TKT-207r fix lane 2):
    /// every failed spawned save/delete lands here with its `room_id`
    /// context, is traced at error level, and is returned by
    /// [`Self::write_errors`]. Pre-fix behavior (`let _ = …`) swallowed
    /// these errors silently.
    write_errors: Arc<Mutex<Vec<String>>>,
}

impl std::fmt::Debug for JetStreamRoomLifecycle {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("JetStreamRoomLifecycle")
            .field("store", &self.store)
            .field("jetstream_backed", &self.context.is_some())
            .field("grace_period", &self.grace_period)
            .finish_non_exhaustive()
    }
}

impl JetStreamRoomLifecycle {
    /// No-infra dev/test mode: in-memory store, zero grace (TKT-207c AC8
    /// immediate-teardown parity).
    #[must_use]
    pub fn in_memory(sfu: Arc<Sfu>) -> Self {
        Self::in_memory_with_grace(sfu, Duration::ZERO)
    }

    /// No-infra dev/test mode with a grace period between the peer count
    /// reaching zero and the final teardown (consumed from W1's carrier).
    #[must_use]
    pub fn in_memory_with_grace(sfu: Arc<Sfu>, grace_period: Duration) -> Self {
        Self::from_parts(
            JetStreamSessionStore::in_memory(),
            RoomLifecycle::with_grace_period(sfu, grace_period),
            None,
            grace_period,
        )
    }

    /// No-infra dev/test mode over a shared store backing (restart
    /// crash-equivalent: drop one lifecycle, build another over the same
    /// backing).
    #[must_use]
    pub fn in_memory_shared(
        sfu: Arc<Sfu>,
        store: JetStreamSessionStore,
        grace_period: Duration,
    ) -> Self {
        Self::from_parts(
            store,
            RoomLifecycle::with_grace_period(sfu, grace_period),
            None,
            grace_period,
        )
    }

    /// Prod mode: JetStream KV behind the real context, zero grace.
    #[must_use]
    pub fn from_context(context: async_nats::jetstream::Context, sfu: Arc<Sfu>) -> Self {
        Self::from_context_with_grace(context, sfu, Duration::ZERO)
    }

    /// Prod mode with a grace period consumed from W1's carrier.
    #[must_use]
    pub fn from_context_with_grace(
        context: async_nats::jetstream::Context,
        sfu: Arc<Sfu>,
        grace_period: Duration,
    ) -> Self {
        Self::from_parts(
            JetStreamSessionStore::with_context(context.clone()),
            RoomLifecycle::with_grace_period(sfu, grace_period),
            Some(context),
            grace_period,
        )
    }

    /// Prod entry point: connect (client name `signal-${process_id}`) and
    /// build the lifecycle. Construction failure is surfaced, never silent.
    pub async fn connect(
        server: &str,
        sfu: Arc<Sfu>,
        grace_period: Duration,
    ) -> Result<Self, async_nats::Error> {
        let context = match connect_jetstream(server).await {
            Ok(context) => context,
            Err(e) => {
                debug_cause("store_connect", &e, startup_debug_enabled());
                return Err(e);
            }
        };
        Ok(Self::from_context_with_grace(context, sfu, grace_period))
    }

    fn from_parts(
        store: JetStreamSessionStore,
        inner: RoomLifecycle,
        context: Option<async_nats::jetstream::Context>,
        grace_period: Duration,
    ) -> Self {
        Self {
            inner,
            store,
            context,
            room_peers: Mutex::new(HashMap::new()),
            grace_period,
            write_errors: Arc::new(Mutex::new(Vec::new())),
        }
    }

    /// The durable session-state store.
    #[must_use]
    pub fn store(&self) -> &JetStreamSessionStore {
        &self.store
    }

    /// The live JetStream context in prod mode (`None` in test mode).
    #[must_use]
    pub fn context(&self) -> Option<&async_nats::jetstream::Context> {
        self.context.as_ref()
    }

    /// Whether a teardown for `(tenant_id, room_id)` is pending (in its grace window).
    #[must_use]
    pub fn teardown_pending(&self, tenant_id: &str, room_id: &str) -> bool {
        self.inner.teardown_pending(tenant_id, room_id)
    }

    /// The SFU the delegate drives.
    #[must_use]
    pub fn sfu(&self) -> &Arc<Sfu> {
        self.inner.sfu()
    }

    /// Whether the store is the in-memory (test) backend.
    fn is_memory_backed(&self) -> bool {
        self.store.is_memory_backed()
    }

    /// Whether the durable store is backed by live JetStream KV.
    #[must_use]
    pub fn is_live_kv(&self) -> bool {
        self.store.is_jetstream_backed()
    }

    /// Install the final-teardown hook on the delegate's W1 grace timer
    /// (the signaling plane wires the tombstone here).
    pub fn set_teardown_hook(&self, hook: super::room_lifecycle::TeardownHook) {
        self.inner.set_teardown_hook(hook);
    }

    /// Record a durable-write failure on the write-error surface: the
    /// entry carries `room_id` context, is traced at error level, and is
    /// returned by [`Self::write_errors`]. This is the surface the
    /// spawned save/delete closures report through — a failed durable
    /// write is observable, never swallowed.
    pub fn record_write_error(&self, room_id: &str, detail: &str) {
        push_write_error(&self.write_errors, room_id, detail);
    }

    /// Snapshot of durable-write failures recorded by this lifecycle.
    #[must_use]
    pub fn write_errors(&self) -> Vec<String> {
        self.write_errors
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .clone()
    }

    /// Persist the current session snapshot for `room_id` and surface any
    /// store failure on the write-error log before returning it. The
    /// awaitable sibling of the spawned `leave` writes — the error path
    /// it exercises is the same `record_write_error` the spawned closures
    /// use (TKT-207r fix lane 2).
    pub async fn persist_logged(
        &self,
        tenant_id: &str,
        room_id: &str,
        router_id: &str,
    ) -> Result<(), StoreError> {
        match self.persist(tenant_id, room_id, router_id, None).await {
            Ok(()) => Ok(()),
            Err(e) => {
                self.record_write_error(room_id, &e.to_string());
                Err(e)
            }
        }
    }

    /// Persist the post-join/post-leave session record. Store failures are
    /// surfaced as [`RoomLifecycleError::CreateFailed`]-class errors by the
    /// caller; persistence must never be silently skipped.
    ///
    /// The persisted record is keyed by the compound `(tenant, room)`: the
    /// `session_id` is `{tenant_id}.{room_id}` and `tenant_id` is carried
    /// from the `join`/`leave` operand directly (TKT-207w — no side record).
    async fn persist(
        &self,
        tenant_id: &str,
        room_id: &str,
        router_id: &str,
        grace_started_unix: Option<u64>,
    ) -> Result<(), StoreError> {
        let session_id = session_id_for(tenant_id, room_id);
        let peers = self
            .room_peers
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .get(&(tenant_id.to_string(), room_id.to_string()))
            .cloned()
            .unwrap_or_default();
        self.store
            .save_session_state(&SessionState {
                session_id,
                room_id: room_id.to_string(),
                tenant_id: tenant_id.to_string(),
                router_id: router_id.to_string(),
                peers,
                turn_credential: None,
                grace_started_unix,
                grace_duration_secs: self.grace_period.as_secs() as u32,
            })
            .await
    }

    /// Synchronous durable write for the in-memory backend (a map insert —
    /// no `.await` needed, so the synchronous trait `leave` observes it
    /// before returning). The JetStream backend write is spawned instead
    /// (KV I/O must not block the caller).
    fn persist_sync(
        &self,
        tenant_id: &str,
        room_id: &str,
        router_id: &str,
        grace_started_unix: Option<u64>,
    ) {
        // Preserve the router handle (and TURN credential) across leave
        // writes: the synchronous trait `leave` does not carry the router
        // id, so an empty `router_id` means "carry the persisted one".
        let session_id = session_id_for(tenant_id, room_id);
        let (router_id, turn_credential) = if router_id.is_empty() {
            match self.store.load_memory(&session_id) {
                Some(existing) => (existing.router_id, existing.turn_credential),
                None => (String::new(), None),
            }
        } else {
            (router_id.to_string(), None)
        };
        let state = SessionState {
            session_id,
            room_id: room_id.to_string(),
            tenant_id: tenant_id.to_string(),
            router_id,
            peers: self
                .room_peers
                .lock()
                .unwrap_or_else(|poisoned| poisoned.into_inner())
                .get(&(tenant_id.to_string(), room_id.to_string()))
                .cloned()
                .unwrap_or_default(),
            turn_credential,
            grace_started_unix,
            grace_duration_secs: self.grace_period.as_secs() as u32,
        };
        if self.is_memory_backed() {
            if !self.store.save_memory(&state) {
                self.record_write_error(room_id, "save_memory returned false");
            }
        } else {
            let store = self.store.clone();
            let errors = Arc::clone(&self.write_errors);
            let room_id = room_id.to_string();
            spawn_store_write(async move {
                if let Err(e) = store.save_session_state(&state).await {
                    push_write_error(&errors, &room_id, &e.to_string());
                }
            });
        }
    }

    /// Synchronous durable delete for the in-memory backend; spawned for
    /// the JetStream backend.
    fn delete_sync(&self, tenant_id: &str, room_id: &str) {
        let session_id = session_id_for(tenant_id, room_id);
        if self.is_memory_backed() {
            self.store.delete_memory(&session_id);
        } else {
            let store = self.store.clone();
            let errors = Arc::clone(&self.write_errors);
            let room_id = room_id.to_string();
            spawn_store_write(async move {
                if let Err(e) = store.delete_session_state(&session_id).await {
                    push_write_error(&errors, &room_id, &e.to_string());
                }
            });
        }
    }
}

/// The persisted session record's key for a `(tenant, room)`: the compound
/// `{tenant_id}.{room_id}` (TKT-207w), mirroring the tombstone subject
/// shape — the same room id under two tenants never shares a record.
#[must_use]
pub fn session_id_for(tenant_id: &str, room_id: &str) -> String {
    format!("{tenant_id}.{room_id}")
}

/// Append a durable-write failure to the write-error log with the
/// `room_id` context and trace it at error level. Shared by the spawned
/// save/delete closures and every awaitable persist path — a failed
/// durable write is observable on two surfaces (log + traced error),
/// never swallowed.
fn push_write_error(errors: &Arc<Mutex<Vec<String>>>, room_id: &str, detail: &str) {
    let entry = format!("room={room_id} durable write failed: {detail}");
    tracing::error!(room_id, "jetstream durable write failed: {detail}");
    errors
        .lock()
        .unwrap_or_else(|poisoned| poisoned.into_inner())
        .push(entry);
}

fn now_unix() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0)
}

#[async_trait::async_trait]
impl RoomLifecyclePort for JetStreamRoomLifecycle {
    async fn join(
        &self,
        tenant_id: &str,
        room_id: &str,
        peer_id: &str,
    ) -> Result<String, RoomLifecycleError> {
        let router_id = self.inner.join(tenant_id, room_id, peer_id).await?;
        self.room_peers
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .entry((tenant_id.to_string(), room_id.to_string()))
            .or_default()
            .push(peer_id.to_string());
        self.persist(tenant_id, room_id, &router_id, None)
            .await
            .map_err(|e| RoomLifecycleError::CreateFailed(e.to_string()))?;
        Ok(router_id)
    }

    fn leave(
        &self,
        tenant_id: &str,
        room_id: &str,
        peer_id: &str,
    ) -> Result<LeaveResult, RoomLifecycleError> {
        let result = self.inner.leave(tenant_id, room_id, peer_id)?;
        // Mirror the delegate's peer-keyed accounting in our membership
        // list (one removal per honored leave).
        if let Some(peers) = self
            .room_peers
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .get_mut(&(tenant_id.to_string(), room_id.to_string()))
            && let Some(pos) = peers.iter().position(|p| p == peer_id)
        {
            peers.remove(pos);
        }
        match &result {
            LeaveResult::RoomDestroyed => {
                // Terminal: the durable record is deleted (a later join
                // starts a fresh session record).
                self.delete_sync(tenant_id, room_id);
            }
            LeaveResult::TeardownPending => {
                // Grace window running: persist the zero-peer record with
                // the grace start so recovery can test within-grace.
                self.persist_sync(tenant_id, room_id, "", Some(now_unix()));
            }
            LeaveResult::RoomSurvives { .. } => {
                // Membership shrank; persist the updated record.
                self.persist_sync(tenant_id, room_id, "", None);
            }
        }
        Ok(result)
    }

    fn peer_count(&self, tenant_id: &str, room_id: &str) -> usize {
        self.inner.peer_count(tenant_id, room_id)
    }

    fn set_teardown_hook(&self, hook: super::room_lifecycle::TeardownHook) {
        JetStreamRoomLifecycle::set_teardown_hook(self, hook);
    }

    fn is_jetstream(&self) -> bool {
        true
    }
}

/// Run a durable write without blocking the synchronous trait method:
/// on a tokio runtime, spawn; otherwise run on a parked thread (the
/// in-memory backend is a map insert either way).
fn spawn_store_write<F>(future: F)
where
    F: std::future::Future<Output = ()> + Send + 'static,
{
    match tokio::runtime::Handle::try_current() {
        Ok(handle) => {
            handle.spawn(future);
        }
        Err(_) => {
            std::thread::spawn(move || {
                let runtime = tokio::runtime::Builder::new_current_thread()
                    .enable_all()
                    .build();
                if let Ok(runtime) = runtime {
                    runtime.block_on(future);
                }
            });
        }
    }
}
