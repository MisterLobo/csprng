//! TKT-410 — the display-safe `room:peers` discovery plane.
//!
//! This is a second, closed server-initiated contract beside the ack-only
//! [`ServerMessage`](super::endpoint::ServerMessage) enum: its payload has
//! exactly two fields (`room_id`, `peers`) and each peer has exactly one field
//! (`alias`), an opaque per-socket tile key. No tenant id, participant id,
//! principal, role, name, ticket material or timestamp ever crosses this
//! boundary.
//!
//! Delivery is tenant-scoped by construction: the room name is
//! `format!("{tenant_id}\u{1f}{room_id}")` with U+001F as the separator, and
//! an id that is empty or contains the separator is refused before any room
//! join or emit. The port ([`PeerDiscoveryPort`]) is the seam between the
//! in-memory recorder used by hermetic tests and the real socket.io room
//! adapter wired in `endpoint.rs`.

use std::collections::HashMap;
use std::sync::{Arc, Mutex, MutexGuard};

use async_trait::async_trait;
use serde::Serialize;

/// The one server-initiated event name. Not a `ServerMessage` variant.
pub const ROOM_PEERS_EVENT: &str = "room:peers";

/// U+001F (unit separator) — the tenant/room room-name delimiter.
pub const ROOM_SEPARATOR: char = '\u{1f}';

/// A discovery refusal. The messages are class names only: no id, alias,
/// tenant value or other material is carried into a log line.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum PeerDiscoveryError {
    /// A tenant, room or peer id was empty.
    MissingIdentity,
    /// An id contained the reserved room-name separator.
    ReservedSeparator,
}

impl std::fmt::Display for PeerDiscoveryError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::MissingIdentity => write!(f, "room:peers: missing identity"),
            Self::ReservedSeparator => write!(f, "room:peers: reserved separator in identity"),
        }
    }
}

impl std::error::Error for PeerDiscoveryError {}

/// The closed client-visible payload: exactly `{ room_id, peers }`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct RoomPeers {
    /// The verified room id (the booking id), never the tenant.
    pub room_id: String,
    /// One opaque display alias per live socket in the room.
    pub peers: Vec<PeerAlias>,
}

/// One display-only tile key. Never an identity or an authorization input.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct PeerAlias {
    /// An opaque UUID supplied by the client (or server-generated if absent).
    pub alias: String,
}

/// Build the tenant-scoped room name, failing closed on empty ids and on any
/// id carrying the U+001F separator (which would permit a room-name collision
/// across tenants).
pub fn tenant_scoped_room(tenant_id: &str, room_id: &str) -> Result<String, PeerDiscoveryError> {
    if tenant_id.is_empty() || room_id.is_empty() {
        return Err(PeerDiscoveryError::MissingIdentity);
    }
    if tenant_id.contains(ROOM_SEPARATOR) || room_id.contains(ROOM_SEPARATOR) {
        return Err(PeerDiscoveryError::ReservedSeparator);
    }
    Ok(format!("{tenant_id}{ROOM_SEPARATOR}{room_id}"))
}

/// Resolve the alias a socket advertises: an absent, blank or malformed value
/// is replaced by a fresh server-generated UUID. The alias is never parsed as
/// an identity and never used as a mint predicate.
#[must_use]
pub fn display_alias(alias: Option<&str>) -> String {
    alias
        .map(str::trim)
        .filter(|value| !value.is_empty())
        .map(str::to_owned)
        .unwrap_or_else(|| uuid::Uuid::new_v4().to_string())
}

fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(|poison| poison.into_inner())
}

/// The alias map key is the full tenant/room/peer triple.
type AliasMap = HashMap<(String, String, String), String>;

/// The per-socket display aliases, keyed by `(tenant, room, peer)`.
///
/// The double-track key is what keeps the same booking id in two tenants
/// disjoint: a snapshot for one tenant can never see another tenant's socket.
#[derive(Debug, Default, Clone)]
pub struct PeerAliasRegistry {
    aliases: Arc<Mutex<AliasMap>>,
}

impl PeerAliasRegistry {
    /// Record (or replace) one peer's display alias.
    pub fn insert(&self, tenant_id: &str, room_id: &str, peer_id: &str, alias: &str) {
        lock(&self.aliases).insert(
            (tenant_id.to_owned(), room_id.to_owned(), peer_id.to_owned()),
            alias.to_owned(),
        );
    }

    /// Remove one peer's alias. Idempotent: an unknown peer removes nothing.
    pub fn remove(&self, tenant_id: &str, room_id: &str, peer_id: &str) -> bool {
        lock(&self.aliases)
            .remove(&(tenant_id.to_owned(), room_id.to_owned(), peer_id.to_owned()))
            .is_some()
    }

    /// A deterministic (sorted, deduplicated) alias snapshot for one
    /// tenant-scoped room. Determinism keeps the emitted payload testable.
    #[must_use]
    pub fn aliases(&self, tenant_id: &str, room_id: &str) -> Vec<String> {
        let mut aliases: Vec<String> = lock(&self.aliases)
            .iter()
            .filter(|((tenant, room, _), _)| tenant == tenant_id && room == room_id)
            .map(|(_, alias)| alias.clone())
            .collect();
        aliases.sort();
        aliases.dedup();
        aliases
    }

    /// Resolve one peer's opaque alias on the same `(tenant, room, peer)` key
    /// that [`Self::insert`] writes. Absence is refusal: a producer whose owner
    /// has no alias in this room is omitted from the advertisement rather than
    /// emitted with a guessed or empty alias.
    #[must_use]
    pub fn alias_for(&self, tenant_id: &str, room_id: &str, peer_id: &str) -> Option<String> {
        lock(&self.aliases)
            .get(&(tenant_id.to_owned(), room_id.to_owned(), peer_id.to_owned()))
            .cloned()
    }
}

/// Build the closed payload, or `None` when no peer remains (no emit).
#[must_use]
pub fn build_peer_set(
    registry: &PeerAliasRegistry,
    tenant_id: &str,
    room_id: &str,
) -> Option<RoomPeers> {
    let aliases = registry.aliases(tenant_id, room_id);
    if aliases.is_empty() {
        return None;
    }
    Some(RoomPeers {
        room_id: room_id.to_owned(),
        peers: aliases
            .into_iter()
            .map(|alias| PeerAlias { alias })
            .collect(),
    })
}

/// The delivery seam: join a tenant-scoped room and emit the closed payload
/// to its members. The in-memory implementation is the no-infra dev/test
/// mode; the socket.io implementation is the production mode.
#[async_trait]
pub trait PeerDiscoveryPort: Send + Sync + std::fmt::Debug {
    /// Add the current socket to the named room.
    async fn join_room(&self, room: &str);

    /// Emit the closed peer set to every member of the named room.
    async fn emit_peer_set(&self, room: &str, payload: &RoomPeers);
}

/// Read the registry and emit one full peer set. Returns `false` when the set
/// is empty — the pinned "no event on an empty set" behavior.
async fn emit_peer_set(
    registry: &PeerAliasRegistry,
    discovery: &dyn PeerDiscoveryPort,
    tenant_id: &str,
    room_id: &str,
    room: &str,
) -> bool {
    match build_peer_set(registry, tenant_id, room_id) {
        Some(payload) => {
            discovery.emit_peer_set(room, &payload).await;
            true
        }
        None => false,
    }
}

/// Record a verified join's display alias, join the socket to the tenant-
/// scoped room, and emit the updated set. A refusal leaves the registry and
/// the room untouched and emits nothing.
pub async fn register_peer(
    registry: &PeerAliasRegistry,
    discovery: &dyn PeerDiscoveryPort,
    tenant_id: &str,
    room_id: &str,
    peer_id: &str,
    alias: &str,
) -> Result<bool, PeerDiscoveryError> {
    let room = tenant_scoped_room(tenant_id, room_id)?;
    if peer_id.is_empty() {
        return Err(PeerDiscoveryError::MissingIdentity);
    }
    discovery.join_room(&room).await;
    registry.insert(tenant_id, room_id, peer_id, alias);
    Ok(emit_peer_set(registry, discovery, tenant_id, room_id, &room).await)
}

async fn unregister_peer(
    registry: &PeerAliasRegistry,
    discovery: &dyn PeerDiscoveryPort,
    tenant_id: &str,
    room_id: &str,
    peer_id: &str,
) -> Result<bool, PeerDiscoveryError> {
    let room = tenant_scoped_room(tenant_id, room_id)?;
    if peer_id.is_empty() {
        return Err(PeerDiscoveryError::MissingIdentity);
    }
    registry.remove(tenant_id, room_id, peer_id);
    Ok(emit_peer_set(registry, discovery, tenant_id, room_id, &room).await)
}

/// The `leave` emit point. Called after the lifecycle mutation completes.
pub async fn on_leave(
    registry: &PeerAliasRegistry,
    discovery: &dyn PeerDiscoveryPort,
    tenant_id: &str,
    room_id: &str,
    peer_id: &str,
) -> Result<bool, PeerDiscoveryError> {
    unregister_peer(registry, discovery, tenant_id, room_id, peer_id).await
}

/// The `on_disconnect` emit point. Called after `dispose_peer`; the departing
/// socket is already gone from the room, so the update reaches the survivors.
pub async fn on_disconnect(
    registry: &PeerAliasRegistry,
    discovery: &dyn PeerDiscoveryPort,
    tenant_id: &str,
    room_id: &str,
    peer_id: &str,
) -> Result<bool, PeerDiscoveryError> {
    unregister_peer(registry, discovery, tenant_id, room_id, peer_id).await
}

/// No-infra recorder: captures room joins and emitted `(event, payload)`
/// pairs so hermetic tests assert the exact wire shape without a socket
/// server, port, credential or venue. Never wired by a production composer.
#[derive(Debug, Default, Clone)]
pub struct InMemoryPeerDiscovery {
    joined: Arc<Mutex<Vec<String>>>,
    emitted: Arc<Mutex<Vec<(String, RoomPeers)>>>,
}

impl InMemoryPeerDiscovery {
    /// An empty recorder.
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    /// The room names joined, in order.
    #[must_use]
    pub fn rooms(&self) -> Vec<String> {
        lock(&self.joined).clone()
    }

    /// Every `(event name, payload)` emitted, in order.
    #[must_use]
    pub fn emissions(&self) -> Vec<(String, RoomPeers)> {
        lock(&self.emitted).clone()
    }

    /// The most recently emitted payload, if any.
    #[must_use]
    pub fn last_payload(&self) -> Option<RoomPeers> {
        lock(&self.emitted)
            .last()
            .map(|(_, payload)| payload.clone())
    }
}

#[async_trait]
impl PeerDiscoveryPort for InMemoryPeerDiscovery {
    async fn join_room(&self, room: &str) {
        lock(&self.joined).push(room.to_owned());
    }

    async fn emit_peer_set(&self, _room: &str, payload: &RoomPeers) {
        lock(&self.emitted).push((ROOM_PEERS_EVENT.to_owned(), payload.clone()));
    }
}
