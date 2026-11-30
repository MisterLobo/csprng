//! Map-scoped authorization for publish/consume (TKT-207b AC6).
//!
//! ADR-022 D3's clarification is the contract here: "isolation is the
//! server-authoritative room→router map, not any API shape … The guarantee is:
//! no media path without a map entry authorizing it, and pipes are privileged
//! control-plane operations only." socket.io room membership is a signaling
//! convenience layered on top of that map, never a substitute for it
//! (`ADR-022:197-213`).
//!
//! # The three gates
//!
//! Every publish and every consume passes all three, in order:
//!
//! 1. **The room resolves through the room→router map.** A room the map does not
//!    know yields `no_router` and nothing further happens.
//! 2. **The named transport is registered to that room.** A `transport_id` is
//!    untrusted client input; it grants nothing unless the registry says that
//!    transport belongs to the room the request names.
//! 3. **The named producer was authorized in that same room.** A `producer_id`
//!    is likewise untrusted input, and a producer this room never authorized is
//!    refused as `cross_room` **before** any consumer is created — so the
//!    request never reaches the media path.
//!
//! The DTLS `connect` path (transport connect) passes gates 1 and 2 through
//! [`Authorizer::authorize_connect`], so a peer cannot DTLS-connect a
//! transport another room owns — the same gate publish and consume run
//! before touching the media path.
//!
//! Gate 3 reads [`ProducerRegistry`], which is written only by
//! [`Authorizer::authorize_publish`]. That is what makes it map-scoped rather
//! than codec-scoped: the question is "did this room authorize this producer",
//! not "would this producer's codec negotiate". Codec negotiation is mediasoup's
//! answer to give, and it surfaces as [`AuthorizationError::ConsumeRefused`] —
//! a different refusal with a different meaning, kept distinct on purpose.

use std::collections::HashMap;
use std::sync::Mutex;

use mediasoup::prelude::{
    ConsumeError, Consumer, ConsumerId, ConsumerOptions, MediaKind, Producer, ProducerId,
    ProducerOptions, RtpCapabilities, TransportId,
};
use mediasoup::router::RouterId;
use mediasoup::transport::Transport;
use serde::{Deserialize, Serialize};

use crate::rtc::lock;
use crate::rtc::room_map::{RoomId, RoomRoute, RouterLookupError};
use crate::rtc::signaling::debug_cause::{debug_cause, startup_debug_enabled};
use crate::rtc::transport::{TransportError, WebRtcTransportHandle};
use crate::rtc::{RoomRouterMap, TransportRegistry};

/// Why a publish/consume was refused.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum AuthorizationError {
    /// The room is not in the room→router map (`no_router` / `unmapped_router`).
    NoRoute(RouterLookupError),
    /// The transport named by the request is not usable for the claimed room.
    Transport(TransportError),
    /// The producer was never authorized in the room the request names — a
    /// cross-room consume, refused.
    CrossRoom {
        /// The room the request claimed.
        room_id: RoomId,
        /// The compound `(tenant, room)` that actually authorized the
        /// producer, when one did.
        producer_room: Option<(String, String)>,
        /// The producer the request named.
        producer_id: ProducerId,
    },
    /// The producer was authorized in this room but is no longer on its
    /// mediasoup Router: the registry record is stale and has been pruned.
    /// Distinct from [`Self::CrossRoom`] (never authorized here) and from
    /// [`Self::ConsumeRefused`] (authorized and present, but not negotiable).
    StaleProducer {
        /// The room the consume was attempted in.
        room_id: RoomId,
        /// The stale producer that was pruned.
        producer_id: ProducerId,
    },
    /// The publish was refused by mediasoup (bad RTP parameters, codec not
    /// negotiated, …).
    PublishRefused {
        /// The room the publish was attempted in.
        room_id: RoomId,
        /// mediasoup's error text.
        reason: String,
    },
    /// The consume was refused by mediasoup (codec not negotiated for the
    /// consumer's capabilities, …).
    ConsumeRefused {
        /// The room the consume was attempted in.
        room_id: RoomId,
        /// mediasoup's error text.
        reason: String,
    },
}

impl std::fmt::Display for AuthorizationError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            AuthorizationError::NoRoute(error) => write!(f, "{error}"),
            AuthorizationError::Transport(error) => write!(f, "{error}"),
            AuthorizationError::CrossRoom {
                room_id,
                producer_room,
                producer_id,
            } => {
                let owner = match producer_room {
                    Some((tenant, room)) => {
                        format!("was authorized in room \"{room}\" for tenant \"{tenant}\"")
                    }
                    None => "was never authorized by any room".to_string(),
                };
                write!(
                    f,
                    "cross_room consume_rejected: producer \"{producer_id}\" {owner}, \
                     not in room \"{room_id}\""
                )
            }
            AuthorizationError::StaleProducer {
                room_id,
                producer_id,
            } => {
                // Stable class token so the web error path can distinguish a
                // stale producer from a cross-room or codec refusal without
                // parsing the opaque ids. Only opaque ids are rendered.
                write!(
                    f,
                    "stale_producer consume_rejected: producer \"{producer_id}\" is no longer on the router in room \"{room_id}\""
                )
            }
            AuthorizationError::PublishRefused { room_id, reason } => {
                write!(f, "publish refused in room \"{room_id}\": {reason}")
            }
            AuthorizationError::ConsumeRefused { room_id, reason } => {
                write!(f, "consume refused in room \"{room_id}\": {reason}")
            }
        }
    }
}

impl std::error::Error for AuthorizationError {}

impl From<RouterLookupError> for AuthorizationError {
    fn from(error: RouterLookupError) -> Self {
        AuthorizationError::NoRoute(error)
    }
}

impl From<TransportError> for AuthorizationError {
    fn from(error: TransportError) -> Self {
        AuthorizationError::Transport(error)
    }
}

/// A publish authorized against the room→router map.
#[derive(Debug, Clone)]
pub struct PublishGrant {
    /// The room the publish was authorized in.
    pub room_id: RoomId,
    /// The router the publish was authorized on.
    pub router_id: RouterId,
    /// The transport the producer was created on.
    pub transport_id: TransportId,
    /// The created producer.
    pub producer: Producer,
}

/// A consume authorized against the room→router map.
#[derive(Debug, Clone)]
pub struct ConsumeGrant {
    /// The room the consume was authorized in.
    pub room_id: RoomId,
    /// The router the consume was authorized on.
    pub router_id: RouterId,
    /// The transport the consumer was created on.
    pub transport_id: TransportId,
    /// The created consumer.
    pub consumer: Consumer,
}

/// The closed, server-retained track kind of an authorized producer.
///
/// This is the kind of the mediasoup `Producer` the server created, never a
/// value echoed from a client payload. It is the exact two-value set the
/// `room:producers` carrier pins (`audio`/`video`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum ProducerKind {
    /// An audio track.
    Audio,
    /// A video track.
    Video,
}

impl ProducerKind {
    /// The closed wire literal.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Audio => "audio",
            Self::Video => "video",
        }
    }
}

impl From<MediaKind> for ProducerKind {
    fn from(kind: MediaKind) -> Self {
        match kind {
            MediaKind::Audio => Self::Audio,
            MediaKind::Video => Self::Video,
        }
    }
}

/// What the server knows about one authorized producer: the tenant/room that
/// authorized it, the validated socket that published it (when there is one),
/// the server-retained track kind, and the strong mediasoup `Producer` handle
/// that keeps the worker-side producer alive. No client payload contributes a
/// field.
///
/// The handle is not incidental. mediasoup 0.33.1 closes a worker producer when
/// its last strong `Producer` is dropped (`mediasoup-0.33.1/src/router/
/// producer.rs:642-650`); without a retained copy the Produce handler drops the
/// only handle at the end of its match arm and every id in this registry is
/// stale. Holding it here ties the producer's lifetime to its authorization.
#[derive(Debug, Clone)]
struct ProducerRecord {
    tenant_id: String,
    room_id: String,
    owner_peer_id: Option<String>,
    kind: ProducerKind,
    handle: Option<Producer>,
}

/// Producers this runtime authorized, and the room that authorized each.
///
/// Written only by [`Authorizer::authorize_publish`] (and its socket-owned
/// sibling), read by [`Authorizer::authorize_consume`] and the producer
/// advertisement builder. A producer id that is not in here has no authorized
/// media path, whatever else is true of it.
#[derive(Debug, Default)]
pub struct ProducerRegistry {
    inner: Mutex<HashMap<ProducerId, ProducerRecord>>,
}

impl ProducerRegistry {
    /// An empty registry.
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    /// Producers authorized so far.
    #[must_use]
    pub fn len(&self) -> usize {
        lock(&self.inner).len()
    }

    /// Whether no producer has been authorized.
    #[must_use]
    pub fn is_empty(&self) -> bool {
        self.len() == 0
    }

    /// The compound `(tenant, room)` that authorized a producer, if any.
    #[must_use]
    pub fn tenant_room_of(&self, producer_id: &ProducerId) -> Option<(String, String)> {
        lock(&self.inner)
            .get(producer_id)
            .map(|record| (record.tenant_id.clone(), record.room_id.clone()))
    }

    /// The server-side owner peer and retained kind of a producer, when one is
    /// registered. The owner is `None` for the direct media-plane entry point,
    /// which therefore advertises nothing (fail-closed).
    #[must_use]
    pub fn production_of(
        &self,
        producer_id: &ProducerId,
    ) -> Option<(Option<String>, ProducerKind)> {
        lock(&self.inner)
            .get(producer_id)
            .map(|record| (record.owner_peer_id.clone(), record.kind))
    }

    /// Producers authorized in a room. This is the sole source of producer ids
    /// on the `room:producers` wire.
    #[must_use]
    pub fn producers_in_room(&self, tenant_id: &str, room_id: &RoomId) -> Vec<ProducerId> {
        lock(&self.inner)
            .iter()
            .filter(|(_, record)| {
                record.tenant_id == tenant_id && record.room_id == room_id.as_str()
            })
            .map(|(producer_id, _)| *producer_id)
            .collect()
    }

    /// Record a producer as authorized in a room, retaining its validated
    /// owner peer and the server-known track kind. A client payload supplies
    /// neither operand: the peer id comes from the socket extension and the
    /// kind from the mediasoup `Producer` the server created.
    pub fn record(
        &self,
        producer_id: ProducerId,
        tenant_id: &str,
        room_id: RoomId,
        owner_peer_id: Option<&str>,
        kind: ProducerKind,
    ) {
        lock(&self.inner).insert(
            producer_id,
            ProducerRecord {
                tenant_id: tenant_id.to_string(),
                room_id: room_id.as_str().to_string(),
                owner_peer_id: owner_peer_id.map(str::to_owned),
                kind,
                handle: None,
            },
        );
    }

    /// Retain the mediasoup `Producer` created by an authorized publish, so the
    /// worker-side producer lives exactly as long as its registry record.
    /// Dropping the record (via [`Self::forget`] / [`Self::forget_by_owner`])
    /// drops this handle and closes the producer.
    pub fn retain(&self, producer_id: ProducerId, producer: Producer) -> bool {
        let mut inner = lock(&self.inner);
        let Some(record) = inner.get_mut(&producer_id) else {
            return false;
        };
        record.handle = Some(producer);
        true
    }

    /// Whether the mediasoup Router still holds this producer.
    ///
    /// mediasoup 0.33.1 keeps `Router::has_producer` / `Router::get_producer`
    /// private (`src/router.rs:1708-1713`) and its public `can_consume` probe
    /// conflates an absent producer with a codec mismatch, so the exact
    /// answer comes from the strong `Producer` handle the Router tracks: once
    /// the worker closes it, `Producer::closed()` is true. A metadata-only
    /// record (no retained handle) is not live — it is either a fixture record
    /// or a desynced entry, and the typed `ConsumeError::ProducerNotFound`
    /// fallback below agrees.
    #[must_use]
    pub fn is_live_on_router(&self, producer_id: &ProducerId) -> bool {
        lock(&self.inner)
            .get(producer_id)
            .and_then(|record| record.handle.as_ref())
            .is_some_and(|producer| !producer.closed())
    }

    /// Release only the retained worker handle, leaving the authorization
    /// record intact. This is the shape of the registry/Router desync the
    /// stale gate defends against; production never calls it, fixtures do.
    pub fn release_handle(&self, producer_id: &ProducerId) -> bool {
        let mut inner = lock(&self.inner);
        let Some(record) = inner.get_mut(producer_id) else {
            return false;
        };
        record.handle.take().is_some()
    }

    /// Drop a producer from the registry.
    pub fn forget(&self, producer_id: &ProducerId) -> bool {
        lock(&self.inner).remove(producer_id).is_some()
    }

    /// Drop every producer a departing peer owned in one tenant-scoped room.
    /// Called synchronously from the peer-disposal path; the caller emits the
    /// clearing snapshot after the room mutation succeeds.
    pub fn forget_by_owner(
        &self,
        tenant_id: &str,
        room_id: &str,
        owner_peer_id: &str,
    ) -> Vec<ProducerId> {
        let mut inner = lock(&self.inner);
        let removed: Vec<ProducerId> = inner
            .iter()
            .filter(|(_, record)| {
                record.tenant_id == tenant_id
                    && record.room_id == room_id
                    && record.owner_peer_id.as_deref() == Some(owner_peer_id)
            })
            .map(|(producer_id, _)| *producer_id)
            .collect();
        for producer_id in &removed {
            inner.remove(producer_id);
        }
        removed
    }
}

/// What the server knows about one authorized consumer: the tenant/room and
/// validated owner peer that requested it, the producer it consumes, the
/// server-created consumer id, and the strong mediasoup `Consumer` handle that
/// keeps the worker-side consumer alive. No client payload contributes a field.
///
/// mediasoup 0.33.1 closes a consumer when its last strong handle is dropped
/// (`mediasoup-0.33.1/src/router/consumer.rs:748-758`), so the signaling ack
/// cannot be its only owner. Holding the handle here ties the consumer's
/// lifetime to its authorization; dropping this record is the release.
struct ConsumerRecord {
    tenant_id: String,
    room_id: String,
    owner_peer_id: String,
    producer_id: ProducerId,
    consumer_id: ConsumerId,
    handle: Consumer,
}

/// Consumers this runtime authorized, keyed by the full
/// `(tenant, room, owner peer, consumer id)` identity.
///
/// The compound key is the isolation boundary: a disposal naming one
/// tenant/room/peer cannot drop another tenant's consumer. A key whose three
/// identity parts cannot all be resolved is refused rather than stored under a
/// partial key.
#[derive(Default)]
pub struct ConsumerRegistry {
    inner: Mutex<HashMap<(String, String, String, ConsumerId), ConsumerRecord>>,
}

impl ConsumerRegistry {
    /// An empty registry.
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    /// Consumers retained so far.
    #[must_use]
    pub fn len(&self) -> usize {
        lock(&self.inner).len()
    }

    /// Whether no consumer has been retained.
    #[must_use]
    pub fn is_empty(&self) -> bool {
        self.len() == 0
    }

    /// Retain the mediasoup `Consumer` created by an authorized consume.
    ///
    /// Returns `false` — storing nothing — when the tenant, room or owner peer
    /// cannot be resolved. Failure is fail-closed: the caller must not ack a
    /// consumer it cannot keep alive.
    pub fn retain(
        &self,
        tenant_id: &str,
        room_id: &str,
        owner_peer_id: &str,
        producer_id: ProducerId,
        consumer: &Consumer,
    ) -> bool {
        if tenant_id.is_empty() || room_id.is_empty() || owner_peer_id.is_empty() {
            return false;
        }
        let consumer_id = consumer.id();
        let key = (
            tenant_id.to_owned(),
            room_id.to_owned(),
            owner_peer_id.to_owned(),
            consumer_id,
        );
        lock(&self.inner).insert(
            key,
            ConsumerRecord {
                tenant_id: tenant_id.to_owned(),
                room_id: room_id.to_owned(),
                owner_peer_id: owner_peer_id.to_owned(),
                producer_id,
                consumer_id,
                handle: consumer.clone(),
            },
        );
        true
    }

    /// The producer this retained consumer was authorized to consume.
    #[must_use]
    pub fn producer_of(&self, consumer_id: &ConsumerId) -> Option<ProducerId> {
        lock(&self.inner)
            .values()
            .find(|record| record.consumer_id == *consumer_id)
            .map(|record| record.producer_id)
    }

    /// Whether a retained consumer is still present and open on its worker.
    #[must_use]
    pub fn is_live(&self, consumer_id: &ConsumerId) -> bool {
        lock(&self.inner)
            .values()
            .any(|record| record.consumer_id == *consumer_id && !record.handle.closed())
    }

    /// Release every consumer this tenant/room/peer owns. Called synchronously
    /// from the peer-disposal path that closes the same peer's transports; the
    /// full key makes a leave tenant- and peer-scoped.
    pub fn forget_by_owner(
        &self,
        tenant_id: &str,
        room_id: &str,
        owner_peer_id: &str,
    ) -> Vec<ConsumerId> {
        let mut inner = lock(&self.inner);
        let keys: Vec<_> = inner
            .iter()
            .filter(|(_, record)| {
                record.tenant_id == tenant_id
                    && record.room_id == room_id
                    && record.owner_peer_id == owner_peer_id
            })
            .map(|(key, _)| key.clone())
            .collect();
        let released: Vec<ConsumerId> = keys.iter().map(|key| key.3).collect();
        for key in keys {
            inner.remove(&key);
        }
        released
    }
}

/// Gate 3 as a pure predicate: whether this producer was authorized in exactly
/// this tenant-scoped room. [`Authorizer::authorize_consume`] runs this before
/// mediasoup is consulted, so a guessed, stale or cross-room id is refused.
#[must_use]
pub fn producer_authorized_for(
    producers: &ProducerRegistry,
    tenant_id: &str,
    room_id: &RoomId,
    producer_id: &ProducerId,
) -> bool {
    let expected = (tenant_id.to_owned(), room_id.as_str().to_owned());
    producers.tenant_room_of(producer_id).as_ref() == Some(&expected)
}

/// The authorization surface: every publish and consume in the SFU core passes
/// through these two methods.
///
/// Holding the room→router map, the transport registry and the producer registry
/// behind one type is deliberate — the check is a sequence, and a caller cannot
/// perform half of it.
pub struct Authorizer<'a> {
    rooms: &'a RoomRouterMap,
    transports: &'a TransportRegistry,
    producers: &'a ProducerRegistry,
    /// The consumer retention target and validated owner, armed only on the
    /// socket path where an owner peer is available. A direct media-plane
    /// caller has neither and therefore retains nothing (fail closed).
    consumers: Option<&'a ConsumerRegistry>,
    consumer_owner: Option<&'a str>,
}

impl std::fmt::Debug for Authorizer<'_> {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("Authorizer").finish()
    }
}

impl<'a> Authorizer<'a> {
    /// An authorizer over the given map and registries.
    #[must_use]
    pub fn new(
        rooms: &'a RoomRouterMap,
        transports: &'a TransportRegistry,
        producers: &'a ProducerRegistry,
    ) -> Self {
        Self {
            rooms,
            transports,
            producers,
            consumers: None,
            consumer_owner: None,
        }
    }

    /// Arm this authorizer with the consumer registry and the ticket-derived
    /// owner peer, so a consume grant retains its worker consumer at creation.
    /// Called from the socket path before `authorize_consume`; the direct
    /// media-plane path stays unarmed and cannot write a partial key.
    #[must_use]
    pub fn with_consumer_retention(
        mut self,
        consumers: &'a ConsumerRegistry,
        owner_peer_id: &'a str,
    ) -> Self {
        self.consumers = Some(consumers);
        self.consumer_owner = Some(owner_peer_id);
        self
    }

    /// Gates 1 and 2: resolve the room, then confirm the named transport belongs
    /// to it.
    fn resolve(
        &self,
        tenant_id: &str,
        room_id: &str,
        transport_id: &TransportId,
    ) -> Result<(RoomRoute, WebRtcTransportHandle), AuthorizationError> {
        let route = self.rooms.lookup(tenant_id, room_id)?;
        let handle = self
            .transports
            .require_in_room(transport_id, tenant_id, route.room_id())?;
        Ok((route, handle))
    }

    /// Authorize a DTLS connect on the named transport.
    ///
    /// The connect variants carry an untrusted `TransportId` exactly like
    /// produce and consume do, so they pass the same room-scoped resolution:
    /// gates 1 and 2 — the room resolves through the map, then the transport
    /// is confirmed to belong to it — and only then is the live handle handed
    /// back for the caller's `connect` call. A transport another room owns is
    /// refused here, before any media path is touched.
    pub fn authorize_connect(
        &self,
        tenant_id: &str,
        room_id: &str,
        transport_id: &TransportId,
    ) -> Result<WebRtcTransportHandle, AuthorizationError> {
        let (_route, handle) = self.resolve(tenant_id, room_id, transport_id)?;
        Ok(handle)
    }

    /// Authorize and perform a publish from a caller with no validated socket
    /// identity (direct media-plane fixtures). The producer is recorded with
    /// no owner and is therefore omitted from `room:producers` — fail-closed.
    pub async fn authorize_publish(
        &self,
        tenant_id: &str,
        room_id: &str,
        transport_id: &TransportId,
        producer_options: ProducerOptions,
    ) -> Result<PublishGrant, AuthorizationError> {
        self.publish(tenant_id, room_id, transport_id, producer_options, None)
            .await
    }

    /// Authorize and perform a publish owned by a validated socket peer. The
    /// owner id is supplied by the signaling layer from the ticket-derived
    /// socket extension, never from the client payload.
    pub async fn authorize_publish_with_owner(
        &self,
        tenant_id: &str,
        room_id: &str,
        transport_id: &TransportId,
        producer_options: ProducerOptions,
        owner_peer_id: &str,
    ) -> Result<PublishGrant, AuthorizationError> {
        self.publish(
            tenant_id,
            room_id,
            transport_id,
            producer_options,
            Some(owner_peer_id),
        )
        .await
    }

    /// The one publish path both entry points share.
    async fn publish(
        &self,
        tenant_id: &str,
        room_id: &str,
        transport_id: &TransportId,
        producer_options: ProducerOptions,
        owner_peer_id: Option<&str>,
    ) -> Result<PublishGrant, AuthorizationError> {
        let (route, handle) = self.resolve(tenant_id, room_id, transport_id)?;

        let producer = handle
            .transport()
            .produce(producer_options)
            .await
            .map_err(|error| AuthorizationError::PublishRefused {
                room_id: route.room_id().clone(),
                reason: error.to_string(),
            })?;

        let producer_id = producer.id();
        let kind = ProducerKind::from(producer.kind());
        self.producers.record(
            producer_id,
            route.tenant_id(),
            route.room_id().clone(),
            owner_peer_id,
            kind,
        );
        // mediasoup closes a producer when its last strong handle is dropped.
        // Keep one here so the id above stays on the Router until the registry
        // record is forgotten; the grant may be dropped by its caller.
        self.producers.retain(producer_id, producer.clone());

        Ok(PublishGrant {
            room_id: route.room_id().clone(),
            router_id: route.router_id(),
            transport_id: handle.transport_id(),
            producer,
        })
    }

    /// Authorize and perform a consume.
    ///
    /// Gate 3 runs before the consumer is created: a producer this room did not
    /// authorize is refused with [`AuthorizationError::CrossRoom`], so a
    /// cross-room consume never reaches the media path. Gate 3b then checks the
    /// retained worker handle against the Router: an authorized id whose
    /// producer has been closed is pruned and refused as
    /// [`AuthorizationError::StaleProducer`] before `consume` is called. Only
    /// after both gates pass is mediasoup consulted, and a codec-level refusal
    /// is reported as [`AuthorizationError::ConsumeRefused`] — a distinct
    /// error, because it means "authorized and present, but not negotiable".
    pub async fn authorize_consume(
        &self,
        tenant_id: &str,
        room_id: &str,
        transport_id: &TransportId,
        producer_id: &ProducerId,
        rtp_capabilities: RtpCapabilities,
    ) -> Result<ConsumeGrant, AuthorizationError> {
        let (route, handle) = self.resolve(tenant_id, room_id, transport_id)?;

        let producer_room = self.producers.tenant_room_of(producer_id);
        if !producer_authorized_for(
            self.producers,
            route.tenant_id(),
            route.room_id(),
            producer_id,
        ) {
            return Err(AuthorizationError::CrossRoom {
                room_id: route.room_id().clone(),
                producer_room,
                producer_id: *producer_id,
            });
        }

        // Gate 3b — the registry can legitimately hold an id whose worker-side
        // producer is gone (a transport close or room teardown closes it).
        // Refuse with a typed class and prune the desynced record instead of
        // letting mediasoup throw an opaque `ProducerNotFound`.
        if !self.producers.is_live_on_router(producer_id) {
            self.producers.forget(producer_id);
            let refusal = AuthorizationError::StaleProducer {
                room_id: route.room_id().clone(),
                producer_id: *producer_id,
            };
            debug_cause("consume_stale_producer", &refusal, startup_debug_enabled());
            return Err(refusal);
        }

        if startup_debug_enabled() {
            let producer_router = producer_room
                .as_ref()
                .and_then(|(tenant, room)| {
                    self.rooms
                        .lookup(tenant, room)
                        .ok()
                        .map(|route| route.router_id().to_string())
                })
                .unwrap_or_else(|| "none".to_owned());
            tracing::debug!(
                site = "diag_consume_route",
                cause = %format!(
                    "transport_id={transport_id} router_id={} producer_id={producer_id} producer_router_id={producer_router}",
                    route.router_id()
                )
            );
        }

        let consumer = handle
            .transport()
            .consume(ConsumerOptions::new(*producer_id, rtp_capabilities))
            .await
            .map_err(|error| match error {
                // Backstop for an entry whose handle was never retained (or a
                // worker-side disappearance the handle has not observed yet):
                // mediasoup's own typed answer is authoritative here.
                ConsumeError::ProducerNotFound(stale) => {
                    self.producers.forget(&stale);
                    let refusal = AuthorizationError::StaleProducer {
                        room_id: route.room_id().clone(),
                        producer_id: stale,
                    };
                    debug_cause("consume_stale_producer", &refusal, startup_debug_enabled());
                    refusal
                }
                other => AuthorizationError::ConsumeRefused {
                    room_id: route.room_id().clone(),
                    reason: other.to_string(),
                },
            })?;

        // mediasoup closes a consumer when its last strong handle is dropped.
        // Retain one here, at grant creation, so the signaling ack can build
        // from the grant and drop it without tearing the worker consumer down.
        // The key is the full tenant/room/owner identity; an unresolved key is
        // refused instead of silently retaining under a partial key.
        if let (Some(consumers), Some(owner_peer_id)) = (self.consumers, self.consumer_owner)
            && !consumers.retain(
                route.tenant_id(),
                route.room_id().as_str(),
                owner_peer_id,
                *producer_id,
                &consumer,
            )
        {
            return Err(AuthorizationError::ConsumeRefused {
                room_id: route.room_id().clone(),
                reason: "consumer retention key unresolved".to_owned(),
            });
        }

        Ok(ConsumeGrant {
            room_id: route.room_id().clone(),
            router_id: route.router_id(),
            transport_id: handle.transport_id(),
            consumer,
        })
    }
}
