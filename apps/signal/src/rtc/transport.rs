//! `WebRtcTransport` lifecycle with ephemeral DTLS certificates (TKT-207b AC5).
//!
//! Every transport is created through [`RoomRoute`], so a transport cannot exist
//! without a room→router map entry authorizing it (ADR-022 D3). The registry
//! keeps the live handles and their room/worker/router provenance, which is what
//! the publish/consume authorization in [`crate::rtc::authorize`] checks against.
//!
//! # DTLS certificate granularity — measured, not assumed
//!
//! ADR-022 says the SFU's "DTLS certificate is ephemeral per transport"
//! (`webrtc-sfu.md:309`) and H8's bar is "cert differs across transport
//! creates". The mediasoup C++ worker does **not** do that. The certificate is
//! generated once per worker thread and cached in a `thread_local`
//! (`DtlsTransport::ClassInit` → `GenerateCertificateAndPrivateKey`,
//! `DtlsTransport::localFingerprints`), and `WebRtcTransport.cpp:430` reports
//! that cached value for every transport the worker creates.
//!
//! So the property that actually holds, and the one these transports carry, is:
//! **an in-memory certificate generated per worker lifetime, never read from or
//! written to disk, differing between workers.** Fingerprints are identical
//! across transports on one worker. The per-transport rotation H8 describes is a
//! prod-hardening follow-up, not a property this crate can assert today; the
//! suite asserts the real granularity and the ticket records the gap.

use std::collections::HashMap;
use std::sync::Mutex;

use mediasoup::prelude::{
    DtlsParameters, ListenInfo, Protocol, Transport, TransportId, WebRtcTransport,
    WebRtcTransportListenInfos, WebRtcTransportOptions,
};
use mediasoup::router::RouterId;
use mediasoup::types::data_structures::DtlsFingerprint;
use mediasoup::webrtc_transport::WeakWebRtcTransport;
use mediasoup::worker::WorkerId;

use crate::rtc::RtcConfig;
use crate::rtc::lock;
use crate::rtc::room_map::{RoomId, RoomRoute, RouterLookupError};

/// Refusal from a transport operation.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum TransportError {
    /// The room has no map entry, so no transport may be created for it.
    NoRoute(RouterLookupError),
    /// The transport id is not in the registry.
    Unknown {
        /// The id that was looked up.
        transport_id: TransportId,
    },
    /// The transport exists but belongs to a different room.
    RoomMismatch {
        /// The tenant the caller claimed.
        claimed_tenant: String,
        /// The room the caller claimed.
        claimed_room: RoomId,
        /// The tenant the transport actually belongs to.
        actual_tenant: String,
        /// The room the transport actually belongs to.
        actual_room: RoomId,
    },
    /// The transport exists but hangs off a different router.
    RouterMismatch {
        /// The router the transport was created on.
        transport_router: RouterId,
        /// The router the caller named.
        claimed_router: RouterId,
    },
    /// mediasoup refused to create the transport.
    Create {
        /// The room the transport was being created for.
        room_id: RoomId,
        /// mediasoup's error text.
        reason: String,
    },
}

impl std::fmt::Display for TransportError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            TransportError::NoRoute(error) => write!(f, "{error}"),
            TransportError::Unknown { transport_id } => {
                write!(f, "transport \"{transport_id}\" is not registered")
            }
            TransportError::RoomMismatch {
                claimed_tenant,
                claimed_room,
                actual_tenant,
                actual_room,
            } => write!(
                f,
                "transport belongs to room \"{actual_room}\" for tenant \"{actual_tenant}\", not \"{claimed_room}\" for tenant \"{claimed_tenant}\""
            ),
            TransportError::RouterMismatch {
                transport_router,
                claimed_router,
            } => write!(
                f,
                "transport belongs to router \"{transport_router}\", not \"{claimed_router}\""
            ),
            TransportError::Create { room_id, reason } => {
                write!(
                    f,
                    "webrtc transport create failed for room \"{room_id}\": {reason}"
                )
            }
        }
    }
}

impl std::error::Error for TransportError {}

/// The ICE listen info handed to mediasoup, derived purely from config.
///
/// Kept separate from [`TransportRegistry::create`] so the announced address
/// carried into ICE candidates can be asserted without spawning a worker or
/// opening a socket. This is the same struct the production create path uses.
#[must_use]
pub(crate) fn listen_info_from_config(config: &RtcConfig) -> ListenInfo {
    ListenInfo {
        protocol: Protocol::Udp,
        ip: config.listen_ip,
        announced_address: config.announced_address.clone(),
        expose_internal_ip: true,
        port: None,
        port_range: None,
        flags: None,
        send_buffer_size: None,
        recv_buffer_size: None,
    }
}

/// A live `WebRtcTransport` plus the room/worker/router provenance that
/// authorizes it.
#[derive(Debug, Clone)]
pub struct WebRtcTransportHandle {
    transport: WebRtcTransport,
    tenant_id: String,
    room_id: RoomId,
    worker_id: WorkerId,
    router_id: RouterId,
}

impl WebRtcTransportHandle {
    /// The transport id.
    #[must_use]
    pub fn transport_id(&self) -> TransportId {
        self.transport.id()
    }

    /// The tenant that owns this transport.
    #[must_use]
    pub fn tenant_id(&self) -> &str {
        &self.tenant_id
    }

    /// The room that owns this transport.
    #[must_use]
    pub fn room_id(&self) -> &RoomId {
        &self.room_id
    }

    /// The worker hosting the transport's router.
    #[must_use]
    pub fn worker_id(&self) -> WorkerId {
        self.worker_id
    }

    /// The router the transport was created on.
    #[must_use]
    pub fn router_id(&self) -> RouterId {
        self.router_id
    }

    /// Whether mediasoup considers the transport closed.
    #[must_use]
    pub fn closed(&self) -> bool {
        self.transport.closed()
    }

    /// The transport's local DTLS parameters, including the certificate
    /// fingerprints offered to the peer.
    #[must_use]
    pub fn dtls_parameters(&self) -> DtlsParameters {
        self.transport.dtls_parameters()
    }

    /// Every local DTLS certificate fingerprint.
    #[must_use]
    pub fn dtls_fingerprints(&self) -> Vec<DtlsFingerprint> {
        self.transport.dtls_parameters().fingerprints
    }

    /// The SHA-256 DTLS fingerprint as a colon-separated uppercase string, which
    /// is the form an SDP `a=fingerprint:sha-256` line carries.
    #[must_use]
    pub fn dtls_fingerprint_sha256(&self) -> Option<String> {
        self.dtls_fingerprints().iter().find_map(|fingerprint| {
            matches!(fingerprint, DtlsFingerprint::Sha256 { .. })
                .then(|| fingerprint.value_string())
        })
    }
    /// The underlying mediasoup transport, for produce/consume.
    #[must_use = "the transport handle is what produce/consume is called on"]
    pub fn transport(&self) -> &WebRtcTransport {
        &self.transport
    }

    /// A weak handle, used to prove the transport is really closed after the
    /// registry drops the strong one.
    #[must_use]
    pub fn downgrade(&self) -> WeakWebRtcTransport {
        self.transport.downgrade()
    }
}

/// The live `WebRtcTransport` registry.
pub struct TransportRegistry {
    inner: Mutex<HashMap<TransportId, WebRtcTransportHandle>>,
}

impl std::fmt::Debug for TransportRegistry {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("TransportRegistry")
            .field("len", &self.len())
            .finish()
    }
}

impl Default for TransportRegistry {
    fn default() -> Self {
        Self::new()
    }
}

impl TransportRegistry {
    /// An empty registry.
    #[must_use]
    pub fn new() -> Self {
        Self {
            inner: Mutex::new(HashMap::new()),
        }
    }

    /// Live transports.
    #[must_use]
    pub fn len(&self) -> usize {
        lock(&self.inner).len()
    }

    /// Whether no transport is live.
    #[must_use]
    pub fn is_empty(&self) -> bool {
        self.len() == 0
    }

    /// A transport by id.
    #[must_use]
    pub fn get(&self, transport_id: &TransportId) -> Option<WebRtcTransportHandle> {
        lock(&self.inner).get(transport_id).cloned()
    }

    /// Live transports belonging to a room.
    #[must_use]
    pub fn transports_for_room(
        &self,
        tenant_id: &str,
        room_id: &RoomId,
    ) -> Vec<WebRtcTransportHandle> {
        lock(&self.inner)
            .values()
            .filter(|handle| handle.tenant_id == tenant_id && handle.room_id == *room_id)
            .cloned()
            .collect()
    }

    /// Create a `WebRtcTransport` on the route's router and register it.
    ///
    /// The route is the authorization: there is no overload that takes a bare
    /// `Router`, so a transport cannot be created for a room the map does not
    /// know about.
    pub async fn create(
        &self,
        route: &RoomRoute,
        config: &RtcConfig,
    ) -> Result<WebRtcTransportHandle, TransportError> {
        let listen_info = listen_info_from_config(config);

        let transport = route
            .router()
            .create_webrtc_transport(WebRtcTransportOptions::new(
                WebRtcTransportListenInfos::new(listen_info),
            ))
            .await
            .map_err(|error| TransportError::Create {
                room_id: route.room_id().clone(),
                reason: error.to_string(),
            })?;

        let handle = WebRtcTransportHandle {
            transport,
            tenant_id: route.tenant_id().to_string(),
            room_id: route.room_id().clone(),
            worker_id: route.worker_id(),
            router_id: route.router_id(),
        };
        lock(&self.inner).insert(handle.transport_id(), handle.clone());
        Ok(handle)
    }

    /// Drop a transport from the registry, closing it.
    ///
    /// mediasoup closes a transport when its last strong handle is dropped, so
    /// removing the registry's entry is the close: the returned handle (and any
    /// caller's clone) must also be dropped before the peer-visible close
    /// completes.
    pub fn close(&self, transport_id: &TransportId) -> bool {
        lock(&self.inner).remove(transport_id).is_some()
    }

    /// Drop every transport belonging to a room, closing them.
    pub fn close_room(&self, tenant_id: &str, room_id: &RoomId) -> usize {
        let mut inner = lock(&self.inner);
        let doomed: Vec<TransportId> = inner
            .values()
            .filter(|handle| handle.tenant_id == tenant_id && handle.room_id == *room_id)
            .map(WebRtcTransportHandle::transport_id)
            .collect();
        for transport_id in &doomed {
            inner.remove(transport_id);
        }
        doomed.len()
    }

    /// Resolve a transport id and confirm it belongs to `room_id`.
    ///
    /// This is the check publish authorization rests on: a transport id is
    /// untrusted input from a client, and it grants nothing unless the registry
    /// says that transport belongs to the room the request names.
    pub fn require_in_room(
        &self,
        transport_id: &TransportId,
        tenant_id: &str,
        room_id: &RoomId,
    ) -> Result<WebRtcTransportHandle, TransportError> {
        let handle = self.get(transport_id).ok_or(TransportError::Unknown {
            transport_id: *transport_id,
        })?;
        if handle.tenant_id != tenant_id || handle.room_id != *room_id {
            return Err(TransportError::RoomMismatch {
                claimed_tenant: tenant_id.to_string(),
                claimed_room: room_id.clone(),
                actual_tenant: handle.tenant_id.clone(),
                actual_room: handle.room_id.clone(),
            });
        }
        Ok(handle)
    }
}
