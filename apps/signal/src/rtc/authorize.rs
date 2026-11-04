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
    Consumer, ConsumerOptions, Producer, ProducerId, ProducerOptions, RtpCapabilities, TransportId,
};
use mediasoup::router::RouterId;
use mediasoup::transport::Transport;

use crate::rtc::lock;
use crate::rtc::room_map::{RoomId, RoomRoute, RouterLookupError};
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

/// Producers this runtime authorized, and the room that authorized each.
///
/// Written only by [`Authorizer::authorize_publish`], read by
/// [`Authorizer::authorize_consume`]. A producer id that is not in here has no
/// authorized media path, whatever else is true of it.
#[derive(Debug, Default)]
pub struct ProducerRegistry {
    inner: Mutex<HashMap<ProducerId, (String, String)>>,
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
        lock(&self.inner).get(producer_id).cloned()
    }

    /// Producers authorized in a room.
    #[must_use]
    pub fn producers_in_room(&self, tenant_id: &str, room_id: &RoomId) -> Vec<ProducerId> {
        lock(&self.inner)
            .iter()
            .filter(|(_, owner)| owner.0 == tenant_id && owner.1 == room_id.as_str())
            .map(|(producer_id, _)| *producer_id)
            .collect()
    }

    /// Record a producer as authorized in a room.
    pub fn record(&self, producer_id: ProducerId, tenant_id: &str, room_id: RoomId) {
        lock(&self.inner).insert(
            producer_id,
            (tenant_id.to_string(), room_id.as_str().to_string()),
        );
    }

    /// Drop a producer from the registry.
    pub fn forget(&self, producer_id: &ProducerId) -> bool {
        lock(&self.inner).remove(producer_id).is_some()
    }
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
        }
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

    /// Authorize and perform a publish.
    ///
    /// The transport must be registered to the room the request names; the
    /// producer is created on that room's router through the map's route, and
    /// only then recorded in [`ProducerRegistry`], so the media path exists
    /// because the map authorized it and for no other reason.
    pub async fn authorize_publish(
        &self,
        tenant_id: &str,
        room_id: &str,
        transport_id: &TransportId,
        producer_options: ProducerOptions,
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
        self.producers
            .record(producer_id, route.tenant_id(), route.room_id().clone());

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
    /// cross-room consume never reaches the media path. mediasoup is only
    /// consulted once all three gates have passed, and its refusal is reported
    /// as [`AuthorizationError::ConsumeRefused`] — a distinct error, because it
    /// means "authorized but not negotiable", not "unauthorized".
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
        let route_key = (
            route.tenant_id().to_string(),
            route.room_id().as_str().to_string(),
        );
        if producer_room.as_ref() != Some(&route_key) {
            return Err(AuthorizationError::CrossRoom {
                room_id: route.room_id().clone(),
                producer_room,
                producer_id: *producer_id,
            });
        }

        let consumer = handle
            .transport()
            .consume(ConsumerOptions::new(*producer_id, rtp_capabilities))
            .await
            .map_err(|error| AuthorizationError::ConsumeRefused {
                room_id: route.room_id().clone(),
                reason: error.to_string(),
            })?;

        Ok(ConsumeGrant {
            room_id: route.room_id().clone(),
            router_id: route.router_id(),
            transport_id: handle.transport_id(),
            consumer,
        })
    }
}
