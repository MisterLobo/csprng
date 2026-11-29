//! socket.io v5 endpoint on the signal runtime's axum stack (TKT-207c AC1, AC17–AC20).
//!
//! Mounts the socketioxide layer on the axum stack. The endpoint answers
//! protocol v5 (Engine.IO polling upgrading to WebSocket). The join ticket
//! travels in the `auth` payload — never in a URL — and a ticket that fails
//! validation is refused through the protocol's own mechanism: the connect
//! middleware returns `Err`, socketioxide sends a `connect_error` packet
//! carrying a generic `unauthorized` message and closes the connection, so
//! the client learns it was refused instead of the socket vanishing
//! silently.
//!
//! The plane drives the TKT-207b media primitives directly (decision-log row 9,
//! 2026-10-15): `join` creates one producer and one consumer `WebRtcTransport`
//! per peer through the room→router map and returns their ICE/DTLS parameters
//! and the router's `rtp_capabilities`; a single `clientmessage` event dispatches
//! the tagged `ClientMessage` enum (connect-producer-transport,
//! connect-consumer-transport, produce, consume) per the channel/messaging
//! pattern in `initialize_chat.example.txt`; `leave` disposes the peer's
//! transports, and the socket's `on_disconnect` handler runs the identical
//! disposal for an abrupt close (security fix F2, 2026-10-15) — no orphaned
//! transport, elevated peer count, or live TURN credential survives a socket
//! close. The same per-peer record holds the TKT-410 display alias, so a
//! departed socket is removed from the discovery set at the same points.
//! Room accounting is peer-keyed (security fix F1): a `leave` only ever
//! decrements the count recorded for the leaving peer's own join, so a
//! replayed `leave` or a never-joined ticket holder cannot destroy a room
//! out from under the peers still in it. Every media action resolves through
//! the map-scoped [`Authorizer`], so no media path exists without a map entry
//! authorizing it.
//!
//! The wire contract is typed on both sides — [`ClientMessage`] client→server,
//! [`ServerMessage`] server→client — and each event handler's body lives in a
//! named function below the layer builder, so the connection chain only
//! validates the ticket, captures the peer identity, and dispatches.

use std::collections::HashMap;
use std::sync::{Arc, Mutex};

use mediasoup::prelude::{
    ConsumerId, DtlsParameters, IceCandidate, IceParameters, MediaKind, ProducerId,
    ProducerOptions, RtpCapabilities, RtpCapabilitiesFinalized, RtpParameters, TransportId,
};
use mediasoup::types::data_structures::DtlsFingerprint;
use mediasoup::webrtc_transport::WebRtcTransportRemoteParameters;
use serde::{Deserialize, Serialize};
use socketioxide::SocketIo;
use socketioxide::extract::{AckSender, Data, SocketRef, State, TryData};
use socketioxide::handler::ConnectHandler;

use crate::rtc::Sfu;
use crate::rtc::authorize::{Authorizer, ConsumerRegistry, ProducerRegistry};
use crate::rtc::signaling::debug_cause::{
    RedactedRoomError, debug_cause, live_session_stage, startup_debug_enabled,
};
use crate::rtc::signaling::jetstream_lifecycle::JetStreamRoomLifecycle;
use crate::rtc::signaling::{InMemoryPresencePublisher, JetStreamPresencePublisher};
use crate::rtc::signaling::{
    PresenceKind, PresencePublisher, SignalingConfig,
    auth::{TicketValidator, now_secs},
    ice::{IceCandidate as TrickleCandidate, IceTrickle},
    offer_answer::OfferAnswerState,
    origin::OriginAllowlist,
    peer_discovery::{self, PeerAliasRegistry, PeerDiscoveryPort, RoomPeers},
    room_lifecycle::{LeaveResult, RoomLifecycleError, RoomLifecyclePort},
    turn_mint::TurnMinter,
    turn_revoke::TurnRevoker,
};

/// The shared signaling state handed to every socket.io handler.
#[derive(Clone)]
pub struct SignalingState {
    /// The ticket validator (consumed-jti cache, deny-list, JWKS cache).
    pub validator: Arc<TicketValidator>,
    /// The Origin allowlist.
    pub origin_allowlist: Arc<OriginAllowlist>,
    /// The room lifecycle manager (trait object: in-process or JetStream).
    pub room_lifecycle: Arc<dyn RoomLifecyclePort>,
    /// The offer/answer state.
    pub offer_answer: Arc<OfferAnswerState>,
    /// The ICE trickle manager.
    pub ice: Arc<IceTrickle>,
    /// The TURN minter.
    pub turn_minter: Arc<TurnMinter>,
    /// The TURN revoker.
    pub turn_revoker: Arc<TurnRevoker>,
    /// The signaling config.
    pub config: Arc<SignalingConfig>,
    /// The SFU core — the only source of `Router`/`WebRtcTransport` handles
    /// (TKT-207b). The signaling plane drives it; it does not own it.
    pub sfu: Arc<Sfu>,
    /// The producer registry — records which producers a room authorized.
    pub producers: Arc<ProducerRegistry>,
    /// Per-peer transport tracking for leave-time disposal.
    pub peer_transports: Arc<PeerTransports>,
    /// Presence lifecycle-trigger port (TKT-207ah). The dev/test
    /// composition wires the in-memory recorder; the production
    /// composition wires the JetStream publisher. Non-optional: an absent
    /// publisher cannot be constructed, so no handler can silently skip
    /// the bridge.
    pub presence_publisher: Arc<dyn PresencePublisher>,
}

impl std::fmt::Debug for SignalingState {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("SignalingState")
            .field("validator", &self.validator)
            .field("origin_allowlist", &self.origin_allowlist)
            .field("room_lifecycle", &self.room_lifecycle)
            .field("turn_minter", &self.turn_minter)
            .field("turn_revoker", &self.turn_revoker)
            .field("presence_publisher", &self.presence_publisher)
            .finish_non_exhaustive()
    }
}

/// Per-peer transport tracking: `(room_id, peer_id)` → the `TransportId`s this
/// plane created for the peer (producer + consumer).
///
/// `leave` disposes them; when the last peer leaves, the room's remaining
/// transports go with the room. Keeping the mapping in the signaling layer —
/// not in the SFU core — keeps the TKT-207b primitives room-scoped and lets the
/// port/adapter seam (decision-log rows 7/8) survive a transport-policy change.
#[derive(Default)]
pub struct PeerTransports {
    inner: Mutex<HashMap<(String, String), Vec<TransportId>>>,
    /// TKT-410 display aliases for peer discovery, keyed by
    /// `(tenant, room, peer)`. Cleared at the same leave/disconnect points
    /// as the transport entries, so a departed socket is never advertised
    /// as a live peer.
    pub aliases: PeerAliasRegistry,
    /// TKT-207ao: the strong consumer handles this plane authorized for its
    /// peers. Released by the same disposal that takes these transports.
    pub consumers: ConsumerRegistry,
}

impl PeerTransports {
    /// Record a transport created for `(room, peer)`.
    pub fn record(&self, room_id: &str, peer_id: &str, transport_id: TransportId) {
        lock(&self.inner)
            .entry((room_id.to_owned(), peer_id.to_owned()))
            .or_default()
            .push(transport_id);
    }

    /// Take the peer's transport ids, clearing the entry.
    pub fn take(&self, room_id: &str, peer_id: &str) -> Vec<TransportId> {
        lock(&self.inner)
            .remove(&(room_id.to_owned(), peer_id.to_owned()))
            .unwrap_or_default()
    }
}

fn lock<T>(m: &Mutex<T>) -> std::sync::MutexGuard<'_, T> {
    m.lock().unwrap_or_else(|poison| poison.into_inner())
}

/// Auth payload from the client handshake.
#[derive(Debug, Deserialize)]
struct AuthData {
    ticket: String,
}

/// The client-supplied opaque display alias on `join` (TKT-410).
///
/// `TryData` is used on the handler so an absent or malformed payload is not
/// a refusal: [`peer_discovery::display_alias`] substitutes a server-minted
/// UUID. The value is a tile key only — never an identity or mint operand.
#[derive(Debug, Deserialize)]
struct JoinAlias {
    alias: Option<String>,
}

/// The peer identity, captured from the validated join ticket and carried on
/// the socket's extensions.
///
/// `SocketRef` is cheap and clonable, so every handler extracts it and reads
/// its identity from here — the same pattern `initialize_chat.example.txt`
/// uses (`sock.extensions.insert(SocketId(...))`) — instead of the connection
/// closure capturing four cloned `String`s per registration.
#[derive(Debug, Clone)]
struct PeerIdentity {
    peer_id: String,
    room_id: String,
    tenant_id: String,
    jti: String,
}

/// The connect rejection: the join ticket failed validation.
///
/// Returned by [`connect_middleware`], whose `Err` makes socketioxide send
/// a `connect_error` packet carrying this message to the client and close
/// the connection when the send fails — the protocol's rejection
/// mechanism, so the client learns it was refused instead of the socket
/// vanishing silently.
///
/// The message is deliberately generic (`unauthorized`): it names the
/// refusal and never the reason — no expired/replayed/revoked distinction,
/// no claim or ticket content — keeping AC6's forbidden-field discipline
/// (no SDP/ICE/secret material, no credential detail).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct AuthError;

impl std::fmt::Display for AuthError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "unauthorized")
    }
}

impl std::error::Error for AuthError {}

/// Offer payload from the client.
#[derive(Debug, Deserialize)]
struct OfferData {
    sdp: String,
}

/// Answer payload from the client.
#[derive(Debug, Deserialize)]
#[allow(dead_code)]
struct AnswerData {
    sdp: String,
}

/// ICE candidate payload from the client.
#[derive(Debug, Deserialize)]
struct IceData {
    candidate: String,
    sdp_m_line_index: u32,
    sdp_mid: String,
}

/// The client→server message contract on the single `clientmessage` event.
///
/// Tagged dispatch on the `action` field, per the channel/messaging pattern in
/// `initialize_chat.example.txt` (Actix-based, ported here to socketioxide on
/// axum). Each variant names the media-plane primitive it drives; the
/// `TransportId`s it carries were minted at `join` through the room→router map,
/// so an id this room did not create is refused by the [`Authorizer`]'s
/// require-in-room gate.
///
/// Public so the integration suite dispatches the production wire contract
/// itself rather than a mirrored copy of it.
#[derive(Debug, Deserialize)]
#[serde(tag = "action", rename_all = "snake_case")]
pub enum ClientMessage {
    /// Client DTLS parameters for its producer transport: the `connect` call.
    ConnectProducerTransport {
        transport_id: TransportId,
        dtls_parameters: DtlsParameters,
    },
    /// Client DTLS parameters for its consumer transport: the `connect` call.
    ConnectConsumerTransport {
        transport_id: TransportId,
        dtls_parameters: DtlsParameters,
    },
    /// Authorize and register a producer on the named transport.
    Produce {
        transport_id: TransportId,
        kind: MediaKind,
        rtp_parameters: RtpParameters,
    },
    /// Authorize a consume of a same-room producer on the named transport.
    Consume {
        transport_id: TransportId,
        producer_id: ProducerId,
        rtp_capabilities: RtpCapabilities,
    },
    /// Remove one previously published producer mid-call. The id is opaque
    /// and server-issued; ownership and the `(tenant, room)` scope are checked
    /// against the registry, never taken from this payload.
    CloseProducer { producer_id: ProducerId },
}

/// The class-name-only refusal for a `close_producer` request. No producer id,
/// peer id, tenant, room or payload is carried in this text or its log line.
const PRODUCER_REMOVAL_REFUSED: &str = "producer-removal-refused";

/// A transport's peer-visible parameters, as returned on `join`.
///
/// The server half of the wire contract is typed exactly like the client
/// half: [`ServerMessage`] carries this struct rather than an inline
/// `json!` object, so the shape is stated once and compiler-checked.
#[derive(Debug, Serialize)]
pub struct TransportParams {
    /// The transport this peer created (producer or consumer).
    pub transport_id: TransportId,
    /// ICE username fragment / secret for the transport.
    pub ice_parameters: IceParameters,
    /// The server's ICE candidates (announced, not trickled).
    pub ice_candidates: Vec<IceCandidate>,
    /// The server's DTLS role and fingerprints.
    pub dtls_parameters: DtlsParameters,
    /// The server's DTLS fingerprints (SHA-256 first).
    pub dtls_fingerprints: Vec<DtlsFingerprint>,
}

impl TransportParams {
    /// Build the peer-visible parameters from a live transport handle.
    fn of(handle: &crate::rtc::transport::WebRtcTransportHandle) -> Self {
        Self {
            transport_id: handle.transport_id(),
            ice_parameters: handle.transport().ice_parameters().clone(),
            ice_candidates: handle.transport().ice_candidates().clone(),
            dtls_parameters: handle.transport().dtls_parameters().clone(),
            dtls_fingerprints: handle.dtls_fingerprints(),
        }
    }
}

/// The server→client message contract — the server half of the channel/
/// messaging pattern in `initialize_chat.example.txt` (the client half is
/// [`ClientMessage`]).
///
/// Every reply on the plane is one of these variants, serialized with its
/// `type` tag. Typed both directions means the wire contract lives in one
/// place per side and the compiler checks it; `Error` is the single failure
/// shape, so a client switches on `type` and nothing else.
///
/// The `Join` variant is intentionally large: it carries the full peer-visible
/// transport parameters for both transports plus the router capabilities, and
/// boxing it would wrap the wire payload the client contract (TKT-207c
/// impl-details) pins — the variant size is the contract, not a code smell.
#[derive(Debug, Serialize)]
#[allow(clippy::large_enum_variant)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum ServerMessage {
    /// The `join` reply: room id, TURN credentials, per-peer transports and
    /// the router's receive capabilities.
    Join {
        router_id: String,
        turn_username: String,
        turn_credential: String,
        turn_ttl_seconds: u64,
        producer_transport: TransportParams,
        consumer_transport: TransportParams,
        rtp_capabilities: Option<RtpCapabilitiesFinalized>,
    },
    /// A transport's DTLS connect succeeded.
    TransportConnected { transport_id: TransportId },
    /// A producer was authorized through the map-scoped gates and registered.
    Produce {
        producer_id: ProducerId,
        kind: MediaKind,
    },
    /// A consumer was authorized for a same-room producer.
    Consume {
        consumer_id: ConsumerId,
        kind: MediaKind,
        rtp_parameters: RtpParameters,
        producer_id: ProducerId,
    },
    /// The `leave` reply: TURN revocation state and transports disposed.
    Leave {
        revoked: bool,
        remaining: usize,
        transports_disposed: usize,
    },
    /// A duplicated offer replaced the previous one.
    OfferReplaced { replaced: bool },
    /// A plain acknowledgement (answer received, ICE candidate stored).
    Ack,
    /// The single failure shape on the plane.
    Error { error: String },
}

/// Build the socket.io layer and mount it on the axum stack.
///
/// Returns the configured `SocketIo` layer that can be applied to the
/// axum router. The endpoint answers protocol v5.
///
/// The connection is a middleware chain: [`connect_middleware`] validates
/// the join ticket first — a refused ticket returns `Err`, which
/// socketioxide turns into a `connect_error` packet to the client plus a
/// connection close (ns.rs:101-124), so a rejected ticket is an explicit
/// protocol rejection, never a silent drop and never a half-open socket —
/// and inserts the peer identity into the socket's extensions; then
/// [`connect_handler`] registers the event handlers, each of which extracts
/// the (cheap, clonable) `SocketRef`, reads its identity from the
/// extensions, and dispatches to the named handler functions below.
#[must_use]
pub fn build_socketio_layer_full(
    state: SignalingState,
) -> (impl tower::Layer<axum::routing::Route>, SocketIo) {
    // The unauthenticated-socket deadline (AC16, 5 s by default) is the
    // socketioxide connect timeout: a socket that has not successfully
    // joined a namespace within this window is closed by the layer
    // (io.rs `connect_timeout`, io.rs:128 default of 45 s). Without it the
    // default applies and a rejected connect — one whose `connect_error`
    // packet was delivered successfully, so ns.rs:116-124 does not close it
    // — lingers for up to 45 s, breaking the deadline. The value comes from
    // the same `SignalingConfig` the validator was built with, so the
    // builder and the ticket validator can never disagree on it.
    let connect_timeout = std::time::Duration::from_secs(state.config.unauth_socket_deadline_secs);

    let (layer, io) = SocketIo::builder()
        .connect_timeout(connect_timeout)
        .with_state(state)
        .build_layer();

    // Register the connection: the auth middleware runs first — a refused
    // ticket produces a `connect_error` packet and a closed connection,
    // never a silent drop — then the handler registers the per-socket
    // events. `ConnectHandler::with` chains the middleware ahead of the
    // handler (socketioxide 0.18.7, handler/connect.rs).
    io.ns("/", connect_handler.with(connect_middleware));

    // Return the layer wrapped in a SocketIo for the caller.
    (layer, io)
}

/// The connect middleware: validate the join ticket from the `auth` payload.
///
/// Returning `Err` makes socketioxide send a `connect_error` packet to the
/// client carrying the error's message, and close the connection when that
/// send fails (`Namespace::connect`, ns.rs:101-124) — the protocol's own
/// rejection mechanism, so a refused ticket is an explicit refusal the
/// client sees, never a socket that vanishes silently, and never a
/// half-open socket holding event handlers with no validated identity.
///
/// The rejection message is deliberately generic (`unauthorized`): it names
/// the refusal and never the reason — no expired/replayed/revoked
/// distinction, no claim or ticket content — keeping the AC6
/// forbidden-field discipline (no SDP/ICE/secret material, no credential
/// detail) that `TicketValidator`'s own error strings also never reach.
/// On success the validated claims are carried on the socket's extensions
/// as [`PeerIdentity`], which every handler registered below reads back.
async fn connect_middleware(
    state: State<SignalingState>,
    socket: SocketRef,
    TryData(auth): TryData<AuthData>,
) -> Result<(), AuthError> {
    // A missing or malformed `auth` payload is refused with the same
    // generic message as a failed ticket, never with the extractor's own
    // `ParserError` text: serde's message names the expected schema field
    // (e.g. `missing field \`ticket\``), which would contradict the
    // generic-`unauthorized` discipline documented above. `TryData` moves
    // that deserialization failure into the handler body, where it maps to
    // the identical rejection — the refused socket is closed within the
    // connect deadline either way.
    let auth = auth.map_err(|_| AuthError)?;

    let debug_enabled = startup_debug_enabled();
    let claims = state
        .validator
        .validate_ticket(&auth.ticket, now_secs())
        .map_err(|e| {
            debug_cause("connect_middleware_ticket_rejected", &e, debug_enabled);
            tracing::warn!("connect_middleware: ticket rejected: {:?}", e);
            AuthError
        })?;

    socket.extensions.insert(PeerIdentity {
        peer_id: claims.sub.clone(),
        room_id: claims.aud.clone(),
        tenant_id: claims.tenant.clone(),
        jti: claims.jti.clone(),
    });

    Ok(())
}

/// Production discovery adapter over the current socket.
///
/// `within` includes the joining socket as well as the other room members,
/// so every member receives the closed peer set and filters its own alias
/// client-side. The socket is added to the room before the emit, so the
/// joiner cannot be skipped by a race with the room adapter.
#[derive(Clone)]
struct SocketPeerDiscovery {
    socket: SocketRef,
}

impl SocketPeerDiscovery {
    fn new(socket: SocketRef) -> Self {
        Self { socket }
    }
}

impl std::fmt::Debug for SocketPeerDiscovery {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("SocketPeerDiscovery")
            .finish_non_exhaustive()
    }
}

#[async_trait::async_trait]
impl PeerDiscoveryPort for SocketPeerDiscovery {
    async fn join_room(&self, room: &str) {
        // `SocketRef::join` is a synchronous local-adapter operation; the
        // room name is owned because `RoomParam` requires `'static`.
        self.socket.join(room.to_owned());
    }

    async fn emit_peer_set(&self, room: &str, payload: &RoomPeers) {
        let debug_enabled = startup_debug_enabled();
        if let Err(e) = self
            .socket
            .within(room.to_owned())
            .emit(peer_discovery::ROOM_PEERS_EVENT, payload)
            .await
        {
            live_session_stage("LIVE_SESSION_PEERS_EMIT_FAILED", debug_enabled);
            debug_cause("peers_emit", &e, debug_enabled);
            tracing::warn!("room:peers socket emit refused");
        } else {
            live_session_stage("LIVE_SESSION_PEERS_EMIT_OK", debug_enabled);
        }
    }
}

/// Production discovery adapter for `room:producers` (TKT-207aj). A sibling
/// of [`SocketPeerDiscovery`] over the same tenant-scoped socket room. The
/// closed payload is the only thing emitted; a refusal is logged as a class
/// token only — never a snapshot, producer id, peer id or tenant value.
#[derive(Clone)]
struct SocketProducerDiscovery {
    socket: SocketRef,
}

impl SocketProducerDiscovery {
    fn new(socket: SocketRef) -> Self {
        Self { socket }
    }
}

impl std::fmt::Debug for SocketProducerDiscovery {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("SocketProducerDiscovery")
            .finish_non_exhaustive()
    }
}

#[async_trait::async_trait]
impl crate::rtc::producer_discovery::ProducerDiscoveryPort for SocketProducerDiscovery {
    async fn emit_producer_snapshot(
        &self,
        room: &str,
        payload: &crate::rtc::producer_discovery::RoomProducers,
    ) {
        let debug_enabled = startup_debug_enabled();
        if debug_enabled {
            let entries = payload
                .producers
                .iter()
                .map(|entry| format!("{}:{}", entry.alias, entry.producer_id))
                .collect::<Vec<_>>()
                .join(",");
            tracing::debug!(
                site = "diag_producers_emit",
                cause = %format!("room={} producers=[{entries}]", payload.room_id)
            );
        }
        if self
            .socket
            .within(room.to_owned())
            .emit(
                crate::rtc::producer_discovery::ROOM_PRODUCERS_EVENT,
                payload,
            )
            .await
            .is_err()
        {
            live_session_stage("LIVE_SESSION_PRODUCERS_EMIT_FAILED", debug_enabled);
            debug_cause("producers_emit", &"socket emit refused", debug_enabled);
            tracing::warn!("room:producers socket emit refused");
        } else {
            live_session_stage("LIVE_SESSION_PRODUCERS_EMIT_OK", debug_enabled);
        }
    }
}

/// The connect handler: register the per-socket event handlers.
///
/// Runs only after [`connect_middleware`] accepted the ticket, so the
/// [`PeerIdentity`] it inserted is present for every handler. The handlers
/// each extract the (cheap, clonable) `SocketRef` — plus their own
/// `State<SignalingState>` — read the identity from the extensions, and
/// dispatch to the named handler functions below.
async fn connect_handler(socket: SocketRef) {
    // Join handler — room create-or-get, TURN mint, per-peer transports.
    socket.on(
        "join",
        |state: State<SignalingState>,
         socket: SocketRef,
         TryData(alias): TryData<JoinAlias>,
         ack: AckSender| async move {
            live_session_stage("WS_EVENT_JOIN_RECEIVED", startup_debug_enabled());
            let debug_enabled = startup_debug_enabled();
            let Some(identity) = socket.extensions.get::<PeerIdentity>() else {
                live_session_stage("LIVE_SESSION_JOIN_ACK_FAILED", debug_enabled);
                live_session_stage("WS_EVENT_JOIN_FAILED", startup_debug_enabled());
                debug_cause("join_ack", &"no peer identity", debug_enabled);
                debug_cause("ws_join", &"no peer identity", startup_debug_enabled());
                ack.send(&ServerMessage::Error {
                    error: "no peer identity".to_owned(),
                })
                .ok();
                return;
            };
            let response = handle_join(
                &state,
                &identity.peer_id,
                &identity.room_id,
                &identity.tenant_id,
                &identity.jti,
            )
            .await;
            // TKT-410: a refused join admits nobody and emits nothing. Only
            // the successful verified join joins the tenant-scoped room and
            // publishes the closed alias-only peer set to its members.
            if matches!(response, ServerMessage::Join { .. }) {
                let discovery = SocketPeerDiscovery::new(socket.clone());
                let alias = peer_discovery::display_alias(
                    alias.ok().and_then(|payload| payload.alias).as_deref(),
                );
                if let Err(e) = peer_discovery::register_peer(
                    &state.peer_transports.aliases,
                    &discovery,
                    &identity.tenant_id,
                    &identity.room_id,
                    &identity.peer_id,
                    &alias,
                )
                .await
                {
                    live_session_stage("WS_EVENT_JOIN_FAILED", startup_debug_enabled());
                    debug_cause("ws_join", &e, startup_debug_enabled());
                    debug_cause("join_peer_discovery", &e, debug_enabled);
                    tracing::warn!("room:peers join discovery refused: {e}");
                }
                // TKT-207aj: a successful verified join also receives the
                // authoritative full producer snapshot. An empty room emits
                // nothing here; id operands come only from the registries.
                let producer_discovery = SocketProducerDiscovery::new(socket.clone());
                if let Err(e) = crate::rtc::producer_discovery::on_join(
                    &identity.tenant_id,
                    &identity.room_id,
                    &state.producers,
                    &state.peer_transports.aliases,
                    &producer_discovery,
                )
                .await
                {
                    debug_cause("producers_join_discovery", &e, debug_enabled);
                    tracing::warn!("room:producers join emit refused");
                }
                live_session_stage("LIVE_SESSION_JOIN_ACK_OK", debug_enabled);
            } else {
                live_session_stage("LIVE_SESSION_JOIN_ACK_FAILED", debug_enabled);
                live_session_stage("WS_EVENT_JOIN_FAILED", startup_debug_enabled());
                if let ServerMessage::Error { error } = &response {
                    debug_cause("join_ack", error, debug_enabled);
                    debug_cause("ws_join", error, startup_debug_enabled());
                }
            }
            ack.send(&response).ok();
        },
    );

    // clientmessage handler — the media-plane dispatch (AC18).
    socket.on(
        "clientmessage",
        |state: State<SignalingState>,
         socket: SocketRef,
         Data(message): Data<ClientMessage>,
         ack: AckSender| async move {
            live_session_stage("WS_EVENT_CLIENTMESSAGE_RECEIVED", startup_debug_enabled());
            let Some(identity) = socket.extensions.get::<PeerIdentity>() else {
                live_session_stage("WS_EVENT_CLIENTMESSAGE_FAILED", startup_debug_enabled());
                debug_cause(
                    "ws_clientmessage",
                    &"no peer identity",
                    startup_debug_enabled(),
                );
                ack.send(&ServerMessage::Error {
                    error: "no peer identity".to_owned(),
                })
                .ok();
                return;
            };
            let producer_discovery = SocketProducerDiscovery::new(socket.clone());
            let response = handle_client_message_for_peer(
                &state,
                &identity.tenant_id,
                &identity.room_id,
                Some(&identity.peer_id),
                Some(&producer_discovery),
                message,
            )
            .await;
            ack.send(&response).ok();
        },
    );

    // Offer handler — idempotent via OfferAnswerState.
    socket.on(
        "offer",
        |state: State<SignalingState>,
         socket: SocketRef,
         Data(offer): Data<OfferData>,
         ack: AckSender| async move {
            live_session_stage("WS_EVENT_OFFER_RECEIVED", startup_debug_enabled());
            let Some(identity) = socket.extensions.get::<PeerIdentity>() else {
                live_session_stage("WS_EVENT_OFFER_FAILED", startup_debug_enabled());
                debug_cause("ws_offer", &"no peer identity", startup_debug_enabled());
                ack.send(&ServerMessage::Error {
                    error: "no peer identity".to_owned(),
                })
                .ok();
                return;
            };
            let response = handle_offer(
                &state,
                &identity.tenant_id,
                &identity.room_id,
                &identity.peer_id,
                &offer.sdp,
            );
            ack.send(&response).ok();
        },
    );

    // Answer handler — ack-based.
    socket.on(
        "answer",
        |state: State<SignalingState>, socket: SocketRef, ack: AckSender| async move {
            live_session_stage("WS_EVENT_ANSWER_RECEIVED", startup_debug_enabled());
            let Some(identity) = socket.extensions.get::<PeerIdentity>() else {
                live_session_stage("WS_EVENT_ANSWER_FAILED", startup_debug_enabled());
                debug_cause("ws_answer", &"no peer identity", startup_debug_enabled());
                ack.send(&ServerMessage::Error {
                    error: "no peer identity".to_owned(),
                })
                .ok();
                return;
            };
            let response = handle_answer(
                &state,
                &identity.tenant_id,
                &identity.room_id,
                &identity.peer_id,
            );
            ack.send(&response).ok();
        },
    );

    // ICE trickle handler — both directions via IceTrickle.
    socket.on(
        "ice",
        |state: State<SignalingState>,
         socket: SocketRef,
         Data(ice): Data<IceData>,
         ack: AckSender| async move {
            live_session_stage("WS_EVENT_ICE_RECEIVED", startup_debug_enabled());
            let Some(identity) = socket.extensions.get::<PeerIdentity>() else {
                live_session_stage("WS_EVENT_ICE_FAILED", startup_debug_enabled());
                debug_cause("ws_ice", &"no peer identity", startup_debug_enabled());
                ack.send(&ServerMessage::Error {
                    error: "no peer identity".to_owned(),
                })
                .ok();
                return;
            };
            let response = handle_ice(
                &state,
                &identity.tenant_id,
                &identity.room_id,
                &identity.peer_id,
                &ice,
            );
            ack.send(&response).ok();
        },
    );

    // Dev-only `get-router-caps`: exposes a router-capabilities payload so
    // the 207e client `RtcDevice` can load in dev mode; hermetic under
    // `CSPRNG_DEV_ISSUER=1` (no real SFU provisioning), matcher the unit
    // tests' empty/stub caps shape.
    socket.on(
        "get-router-caps",
        |socket: SocketRef, ack: AckSender| async move {
            live_session_stage("WS_EVENT_GET_ROUTER_CAPS_RECEIVED", startup_debug_enabled());
            let router_id = match socket.extensions.get::<PeerIdentity>() {
                Some(id) => id.room_id.clone(),
                None => "dev-router".to_owned(),
            };
            ack.send(&serde_json::json!({
                "ok": true,
                "routerId": router_id,
                "routerRtpCapabilities": {
                    "codecs": [],
                    "headerExtensions": []
                }
            }))
            .ok();
        },
    );

    // Dev-only `transport-connect`: signals WebRTC transport readiness ack
    // to the client. In-process dev path; same-origin plus CORS now both
    // reach signal. RTCPeerConnection media is NOT negotiated here — that
    // is 207b/server-side cond and tracked separately.
    socket.on("transport-connect", |ack: AckSender| async move {
        live_session_stage(
            "WS_EVENT_TRANSPORT_CONNECT_RECEIVED",
            startup_debug_enabled(),
        );
        ack.send(&serde_json::json!({"ok": true})).ok();
    });

    // Dev-only (per 207h in-process seam) transport readiness handlers backing
    // the surface UI join path; harmless under production because connect_handler
    // only runs on authenticated sockets and the acks are no media transfers.
    socket.on(
        "get-router-caps",
        |_state: State<SignalingState>, socket: SocketRef, ack: AckSender| async move {
            live_session_stage("WS_EVENT_GET_ROUTER_CAPS_RECEIVED", startup_debug_enabled());
            let router_id = match socket.extensions.get::<PeerIdentity>() {
                Some(id) => id.room_id.clone(),
                None => "dev-router".to_owned(),
            };
            ack.send(&serde_json::json!({
                "ok": true,
                "routerId": router_id,
                "routerRtpCapabilities": {
                    "codecs": [],
                    "headerExtensions": []
                }
            }))
            .ok();
        },
    );

    socket.on(
        "transport-connect",
        |_state: State<SignalingState>, ack: AckSender| async move {
            live_session_stage(
                "WS_EVENT_TRANSPORT_CONNECT_RECEIVED",
                startup_debug_enabled(),
            );
            ack.send(&serde_json::json!({"ok": true})).ok();
        },
    );

    // Leave handler — dispose the peer's transports, then room destroy (AC20).
    socket.on(
        "leave",
        |state: State<SignalingState>, socket: SocketRef, ack: AckSender| async move {
            live_session_stage("WS_EVENT_LEAVE_RECEIVED", startup_debug_enabled());
            let Some(identity) = socket.extensions.get::<PeerIdentity>() else {
                live_session_stage("WS_EVENT_LEAVE_FAILED", startup_debug_enabled());
                debug_cause("ws_leave", &"no peer identity", startup_debug_enabled());
                ack.send(&ServerMessage::Error {
                    error: "no peer identity".to_owned(),
                })
                .ok();
                return;
            };
            let (response, disposal) = handle_leave_with_disposal(
                &state,
                &identity.tenant_id,
                &identity.room_id,
                &identity.peer_id,
            )
            .await;
            // TKT-410: re-emit the remaining aliases to the survivors after
            // the lifecycle mutation. A refused leave removes nobody.
            if matches!(response, ServerMessage::Leave { .. }) {
                let discovery = SocketPeerDiscovery::new(socket.clone());
                if let Err(e) = peer_discovery::on_leave(
                    &state.peer_transports.aliases,
                    &discovery,
                    &identity.tenant_id,
                    &identity.room_id,
                    &identity.peer_id,
                )
                .await
                {
                    live_session_stage("WS_EVENT_LEAVE_FAILED", startup_debug_enabled());
                    debug_cause("ws_leave", &e, startup_debug_enabled());
                    tracing::warn!("room:peers leave discovery refused: {e}");
                }
            }
            // TKT-207aj: the clearing snapshot is gated on producers actually
            // removed, not on the room result — a refused leave can still drop
            // stale entries, and the survivors must see the empty tombstone.
            emit_producer_removal(
                &state,
                &socket,
                &identity.tenant_id,
                &identity.room_id,
                &disposal.producers_removed,
            )
            .await;
            ack.send(&response).ok();
        },
    );

    // Disconnect handler — an abrupt socket close runs the same
    // disposal as `leave` (security fix F2). Without it, a peer that
    // vanishes without emitting `leave` leaves its `PeerTransports`
    // entry and both `TransportRegistry` entries live, the room's
    // peer count elevated, and its TURN credential valid to expiry —
    // and the orphaned transport ids stay drivable by any socket
    // holding a ticket for the room. Peer-keyed accounting makes the
    // disposal idempotent, so a `leave` that already ran is not
    // double-counted: the second pass takes no transports and the
    // room leave is refused.
    socket.on_disconnect(
        |state: State<SignalingState>, socket: SocketRef| async move {
            live_session_stage("WS_EVENT_DISCONNECT_RECEIVED", startup_debug_enabled());
            if let Some(identity) = socket.extensions.get::<PeerIdentity>() {
                let disposal = dispose_peer(
                    &state,
                    &identity.tenant_id,
                    &identity.room_id,
                    &identity.peer_id,
                );
                // TKT-410b: the ack-less presence emit lives on this path
                // only. The `PeerDisposal` gate is the same success-only
                // rule `handle_leave` applies, so a real `leave` followed
                // by a disconnect emits nothing a second time.
                publish_disconnect_presence(
                    &state,
                    &disposal,
                    &identity.tenant_id,
                    &identity.room_id,
                    &identity.peer_id,
                )
                .await;
                if disposal.room.is_ok() {
                    live_session_stage("LIVE_SESSION_DISCONNECT_OK", startup_debug_enabled());
                }
                // TKT-410: the closing socket is already out of the room;
                // the updated set therefore reaches only the survivors.
                let discovery = SocketPeerDiscovery::new(socket.clone());
                if let Err(e) = peer_discovery::on_disconnect(
                    &state.peer_transports.aliases,
                    &discovery,
                    &identity.tenant_id,
                    &identity.room_id,
                    &identity.peer_id,
                )
                .await
                {
                    live_session_stage("WS_EVENT_DISCONNECT_FAILED", startup_debug_enabled());
                    debug_cause("ws_disconnect", &e, startup_debug_enabled());
                    tracing::warn!("room:peers disconnect discovery refused: {e}");
                }
                // The async counterpart of the sync `forget_by_owner` in
                // `dispose_peer`: survivors get the clearing snapshot whenever
                // producers were actually removed, even on a refused leave.
                emit_producer_removal(
                    &state,
                    &socket,
                    &identity.tenant_id,
                    &identity.room_id,
                    &disposal.producers_removed,
                )
                .await;
            }
        },
    );
}

/// The `join` handler: room create-or-get, TURN mint, per-peer transports.
///
/// Order matters: TURN mint failure must not leave the peer holding
/// transports, so the credentials are minted before any transport is created.
pub async fn handle_join(
    state: &SignalingState,
    peer_id: &str,
    room_id: &str,
    tenant_id: &str,
    jti: &str,
) -> ServerMessage {
    let debug_enabled = startup_debug_enabled();
    let router_id = match state.room_lifecycle.join(tenant_id, room_id, peer_id).await {
        Ok(router_id) => {
            live_session_stage("LIVE_SESSION_ROOM_LIFECYCLE_OK", debug_enabled);
            router_id
        }
        Err(e) => {
            live_session_stage("LIVE_SESSION_ROOM_LIFECYCLE_FAILED", debug_enabled);
            live_session_stage("WS_EVENT_JOIN_FAILED", debug_enabled);
            debug_cause("join_room_lifecycle", &e, debug_enabled);
            debug_cause("ws_join", &e, debug_enabled);
            return ServerMessage::Error {
                error: e.to_string(),
            };
        }
    };

    let cred = match state
        .turn_minter
        .mint(tenant_id, room_id, peer_id, jti, now_secs())
    {
        Ok(cred) => cred,
        Err(e) => {
            debug_cause("join_turn_mint", &e, debug_enabled);
            return ServerMessage::Error {
                error: e.to_string(),
            };
        }
    };

    // Media plane: one producer + one consumer WebRtcTransport per peer,
    // both through the room→router map.
    let producer = match state.sfu.create_transport(tenant_id, room_id).await {
        Ok(producer) => producer,
        Err(e) => {
            debug_cause("join_producer_transport", &e, debug_enabled);
            return ServerMessage::Error {
                error: e.to_string(),
            };
        }
    };
    let consumer = match state.sfu.create_transport(tenant_id, room_id).await {
        Ok(consumer) => consumer,
        Err(e) => {
            debug_cause("join_consumer_transport", &e, debug_enabled);
            return ServerMessage::Error {
                error: e.to_string(),
            };
        }
    };

    state
        .peer_transports
        .record(room_id, peer_id, producer.transport_id());
    state
        .peer_transports
        .record(room_id, peer_id, consumer.transport_id());

    let rtp_capabilities = match state.sfu.router_for(tenant_id, room_id) {
        Ok(route) => Some(route.router().rtp_capabilities()),
        Err(e) => {
            debug_cause("join_router_capability", &e, debug_enabled);
            None
        }
    };

    if debug_enabled {
        tracing::debug!(
            site = "diag_join_router",
            cause = %format!("room={room_id} router={router_id}")
        );
    }

    let response = ServerMessage::Join {
        router_id,
        turn_username: cred.username,
        turn_credential: cred.shared_secret,
        turn_ttl_seconds: cred.ttl_seconds,
        producer_transport: TransportParams::of(&producer),
        consumer_transport: TransportParams::of(&consumer),
        rtp_capabilities,
    };

    // TKT-207ah AC14: publish ONLY here — after room join, TURN mint and
    // both transport creations succeeded. Every earlier error return is a
    // refusal and emits nothing. Presence is a lifecycle trigger, never
    // an admission gate: a publish failure is logged (no ids or payload)
    // and never changes the successful join.
    if let Err(e) = state
        .presence_publisher
        .publish(PresenceKind::Join, tenant_id, room_id, peer_id)
        .await
    {
        live_session_stage("LIVE_SESSION_PRESENCE_PUBLISH_FAILED", debug_enabled);
        debug_cause("presence_join_publish", &e, debug_enabled);
        tracing::warn!("presence join publish failed: {e}");
    } else {
        live_session_stage("LIVE_SESSION_PRESENCE_PUBLISH_OK", debug_enabled);
    }
    response
}

/// The `clientmessage` handler: the tagged media-plane dispatch (AC18).
///
/// Every action resolves through the map-scoped [`Authorizer`], whose
/// require-in-room gate refuses a `TransportId` this room did not create.
pub async fn handle_client_message(
    state: &SignalingState,
    tenant_id: &str,
    room_id: &str,
    message: ClientMessage,
) -> ServerMessage {
    // Direct media-plane callers have no validated socket identity and no
    // emit port: producers they publish are recorded owner-less and therefore
    // omitted from `room:producers` (fail-closed).
    handle_client_message_for_peer(state, tenant_id, room_id, None, None, message).await
}

/// The single refusal shape for `close_producer`: a class name only, under a
/// class-token log site with no id, peer, tenant or room value at any level.
fn producer_removal_refused(debug_enabled: bool) -> ServerMessage {
    live_session_stage("WS_CLIENTMESSAGE_CLOSE_PRODUCER_FAILED", debug_enabled);
    debug_cause(
        "ws_clientmessage_close_producer",
        &PRODUCER_REMOVAL_REFUSED,
        debug_enabled,
    );
    ServerMessage::Error {
        error: PRODUCER_REMOVAL_REFUSED.to_owned(),
    }
}

/// The socket path of the same dispatcher. The owner peer id comes from the
/// validated socket extension, and a successful Produce emits the full
/// snapshot through the production discovery port.
pub async fn handle_client_message_for_peer(
    state: &SignalingState,
    tenant_id: &str,
    room_id: &str,
    peer_id: Option<&str>,
    producer_discovery: Option<&dyn crate::rtc::producer_discovery::ProducerDiscoveryPort>,
    message: ClientMessage,
) -> ServerMessage {
    let debug_enabled = startup_debug_enabled();
    let auth = Authorizer::new(state.sfu.rooms(), state.sfu.transports(), &state.producers);

    match message {
        ClientMessage::ConnectProducerTransport {
            transport_id,
            dtls_parameters,
        } => {
            // DTLS connect: the client's parameters drive the transport's
            // connect call (AC18). The connect variants carry an untrusted
            // `TransportId` exactly like produce/consume, so they resolve
            // through the map-scoped Authorizer first — a transport this
            // room did not create is refused before the connect call.
            let authorized = auth.authorize_connect(tenant_id, room_id, &transport_id);
            if let Err(e) = &authorized {
                live_session_stage("WS_CLIENTMESSAGE_CONNECT_PRODUCER_FAILED", debug_enabled);
                debug_cause("ws_clientmessage_connect_producer", e, debug_enabled);
            }
            let handle = match authorized {
                Ok(handle) => handle,
                Err(e) => {
                    return ServerMessage::Error {
                        error: e.to_string(),
                    };
                }
            };
            let connected = handle
                .transport()
                .connect(WebRtcTransportRemoteParameters { dtls_parameters })
                .await;
            match &connected {
                Ok(()) => live_session_stage("WS_CLIENTMESSAGE_CONNECT_PRODUCER", debug_enabled),
                Err(e) => {
                    live_session_stage("WS_CLIENTMESSAGE_CONNECT_PRODUCER_FAILED", debug_enabled);
                    debug_cause("ws_clientmessage_connect_producer", e, debug_enabled);
                }
            }
            match connected {
                Ok(()) => ServerMessage::TransportConnected { transport_id },
                Err(e) => ServerMessage::Error {
                    error: e.to_string(),
                },
            }
        }
        ClientMessage::ConnectConsumerTransport {
            transport_id,
            dtls_parameters,
        } => {
            let authorized = auth.authorize_connect(tenant_id, room_id, &transport_id);
            if let Err(e) = &authorized {
                live_session_stage("WS_CLIENTMESSAGE_CONNECT_CONSUMER_FAILED", debug_enabled);
                debug_cause("ws_clientmessage_connect_consumer", e, debug_enabled);
            }
            let handle = match authorized {
                Ok(handle) => handle,
                Err(e) => {
                    return ServerMessage::Error {
                        error: e.to_string(),
                    };
                }
            };
            let connected = handle
                .transport()
                .connect(WebRtcTransportRemoteParameters { dtls_parameters })
                .await;
            match &connected {
                Ok(()) => live_session_stage("WS_CLIENTMESSAGE_CONNECT_CONSUMER", debug_enabled),
                Err(e) => {
                    live_session_stage("WS_CLIENTMESSAGE_CONNECT_CONSUMER_FAILED", debug_enabled);
                    debug_cause("ws_clientmessage_connect_consumer", e, debug_enabled);
                }
            }
            match connected {
                Ok(()) => ServerMessage::TransportConnected { transport_id },
                Err(e) => ServerMessage::Error {
                    error: e.to_string(),
                },
            }
        }
        ClientMessage::Produce {
            transport_id,
            kind,
            rtp_parameters,
        } => {
            let options = ProducerOptions::new(kind, rtp_parameters);
            let published = match peer_id {
                // The owner comes from the ticket-derived socket extension,
                // never from the client's Produce payload.
                Some(peer) => {
                    auth.authorize_publish_with_owner(
                        tenant_id,
                        room_id,
                        &transport_id,
                        options,
                        peer,
                    )
                    .await
                }
                None => {
                    auth.authorize_publish(tenant_id, room_id, &transport_id, options)
                        .await
                }
            };
            match &published {
                Ok(_) => live_session_stage("WS_CLIENTMESSAGE_PRODUCE", debug_enabled),
                Err(e) => {
                    live_session_stage("WS_CLIENTMESSAGE_PRODUCE_FAILED", debug_enabled);
                    debug_cause("ws_clientmessage_produce", e, debug_enabled);
                }
            }
            match published {
                Ok(grant) => {
                    if debug_enabled {
                        let owner = peer_id
                            .and_then(|peer| {
                                state
                                    .peer_transports
                                    .aliases
                                    .alias_for(tenant_id, room_id, peer)
                            })
                            .unwrap_or_else(|| "none".to_owned());
                        tracing::debug!(
                            site = "diag_produce",
                            cause = %format!(
                                "producer_id={} router_id={} owner={owner}",
                                grant.producer.id(),
                                grant.router_id
                            )
                        );
                    }
                    if let Some(discovery) = producer_discovery
                        && let Err(e) = crate::rtc::producer_discovery::on_produce(
                            tenant_id,
                            room_id,
                            &state.producers,
                            &state.peer_transports.aliases,
                            discovery,
                        )
                        .await
                    {
                        debug_cause("producers_produce_discovery", &e, debug_enabled);
                        tracing::warn!("room:producers produce emit refused");
                    }
                    ServerMessage::Produce {
                        producer_id: grant.producer.id(),
                        kind,
                    }
                }
                Err(e) => ServerMessage::Error {
                    error: e.to_string(),
                },
            }
        }
        ClientMessage::Consume {
            transport_id,
            producer_id,
            rtp_capabilities,
        } => {
            // TKT-207ao: before the grant is built, arm the authorizer with the
            // validated owner and the retention registry. `authorize_consume`
            // inserts the strong consumer at grant creation, so the ack below
            // can read from the grant and drop it without closing the consumer
            // on the worker. A direct caller has no owner key and retains
            // nothing (fail closed, no partial key).
            let consume_auth = match peer_id {
                Some(peer) => auth.with_consumer_retention(&state.peer_transports.consumers, peer),
                None => auth,
            };
            let consumed = consume_auth
                .authorize_consume(
                    tenant_id,
                    room_id,
                    &transport_id,
                    &producer_id,
                    rtp_capabilities,
                )
                .await;
            match &consumed {
                Ok(_) => live_session_stage("WS_CLIENTMESSAGE_CONSUME", debug_enabled),
                Err(e) => {
                    live_session_stage("WS_CLIENTMESSAGE_CONSUME_FAILED", debug_enabled);
                    debug_cause("ws_clientmessage_consume", e, debug_enabled);
                }
            }
            match consumed {
                Ok(grant) => ServerMessage::Consume {
                    consumer_id: grant.consumer.id(),
                    kind: grant.consumer.kind(),
                    rtp_parameters: grant.consumer.rtp_parameters().clone(),
                    producer_id,
                },
                Err(e) => ServerMessage::Error {
                    error: e.to_string(),
                },
            }
        }
        ClientMessage::CloseProducer { producer_id } => {
            // Fail closed: a direct media-plane caller has no validated socket
            // identity, so it cannot remove a producer it cannot be shown to
            // own. The client supplies only the opaque id.
            let Some(peer) = peer_id else {
                return producer_removal_refused(debug_enabled);
            };

            // The registry triple is the only authority. Both lookups are
            // server-side: tenant and room come from the socket's validated
            // context, and the owner is the peer recorded at Produce time.
            let in_scope = state
                .producers
                .tenant_room_of(&producer_id)
                .is_some_and(|(tenant, room)| tenant == tenant_id && room == room_id);
            let owned = state
                .producers
                .production_of(&producer_id)
                .is_some_and(|(owner, _kind)| owner.as_deref() == Some(peer));
            if !in_scope || !owned {
                return producer_removal_refused(debug_enabled);
            }

            // `release_handle` is best effort: a metadata-only fixture record
            // has no live worker handle to drop. `forget` is the atomic gate —
            // a second removal of the same id finds no record and is refused
            // (idempotency), with no mutation left behind and no emit.
            state.producers.release_handle(&producer_id);
            if !state.producers.forget(&producer_id) {
                return producer_removal_refused(debug_enabled);
            }

            // The clearing snapshot is unconditional (ADR-022f D4b): a real
            // removal emits a full authoritative snapshot even if it leaves
            // the room empty. `on_removal_if_any` builds it with the existing
            // `build_producer_snapshot` and emits to the tenant-scoped room
            // name from `room_name(tenant_id, room_id)` through the threaded
            // port, exactly as the leave/disconnect emitters do.
            if let Some(discovery) = producer_discovery
                && let Err(e) = crate::rtc::producer_discovery::on_removal_if_any(
                    &[producer_id],
                    tenant_id,
                    room_id,
                    &state.producers,
                    &state.peer_transports.aliases,
                    discovery,
                )
                .await
            {
                debug_cause("producers_removal_discovery", &e, debug_enabled);
                tracing::warn!("room:producers removal emit refused");
            }

            live_session_stage("WS_CLIENTMESSAGE_CLOSE_PRODUCER", debug_enabled);
            ServerMessage::Ack
        }
    }
}

/// The `offer` handler: idempotent submit via `OfferAnswerState`.
fn handle_offer(
    state: &SignalingState,
    tenant_id: &str,
    room_id: &str,
    peer_id: &str,
    sdp: &str,
) -> ServerMessage {
    let replaced = state
        .offer_answer
        .submit_offer(tenant_id, room_id, peer_id, sdp);
    ServerMessage::OfferReplaced { replaced }
}

/// The `answer` handler: ack-based receipt.
///
/// In a full implementation the answer would be forwarded to the offering
/// peer; the plane acknowledges receipt and the forwarding path is a later
/// concern (TKT-207e client contract).
fn handle_answer(
    _state: &SignalingState,
    _tenant_id: &str,
    _room_id: &str,
    _peer_id: &str,
) -> ServerMessage {
    ServerMessage::Ack
}

/// The `ice` handler: store a candidate for both directions via `IceTrickle`.
fn handle_ice(
    state: &SignalingState,
    tenant_id: &str,
    room_id: &str,
    peer_id: &str,
    ice: &IceData,
) -> ServerMessage {
    let candidate = TrickleCandidate {
        candidate: ice.candidate.clone(),
        sdp_m_line_index: ice.sdp_m_line_index,
        sdp_mid: ice.sdp_mid.clone(),
    };
    state
        .ice
        .trickle_from(tenant_id, room_id, peer_id, candidate);
    ServerMessage::Ack
}

/// The outcome of disposing a departing peer.
///
/// Shared by the `leave` handler (which maps it into the ack) and the
/// `on_disconnect` handler (which has no client to answer): both run the
/// identical disposal, so an abrupt close leaves exactly what a `leave`
/// leaves — no more, no less.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PeerDisposal {
    /// Tracked transports taken from the peer-transport map and closed.
    pub transports_disposed: usize,
    /// What the room accounting did: the room was destroyed, it survives
    /// with `remaining` peers, or the leave was refused because this peer
    /// never joined ([`RoomLifecycleError::PeerNotInRoom`]).
    pub room: Result<LeaveResult, RoomLifecycleError>,
    /// Producer ids actually removed from the registry by this disposal.
    /// Cleanup is unconditional, so a refused leave can still carry ids; the
    /// async callers emit the clearing snapshot whenever this is non-empty.
    pub producers_removed: Vec<ProducerId>,
}

/// Dispose a departing peer: close its tracked transports and release it
/// from room accounting, tombstoning the room's TURN credentials when the
/// room is destroyed.
///
/// The `leave` handler wraps the outcome in an ack; the `on_disconnect`
/// handler runs the same function for an abrupt close (security fix F2).
/// Peer-keyed accounting makes this idempotent: a second call — the
/// disconnect firing after a `leave`, or a replayed `leave` — finds no
/// transports to take and no join to match, so it disposes nothing and the
/// room leave is refused rather than driving another room's count to zero.
pub fn dispose_peer(
    state: &SignalingState,
    tenant_id: &str,
    room_id: &str,
    peer_id: &str,
) -> PeerDisposal {
    let mut transports_disposed = 0usize;
    for transport_id in state.peer_transports.take(room_id, peer_id) {
        if state.sfu.transports().close(&transport_id) {
            transports_disposed += 1;
        }
    }

    // TKT-207ao: release the departing peer's retained consumers on the same
    // leave/disconnect/transport-teardown path. The tenant+room+owner-peer key
    // is exact, so another tenant's consumer survives this disposal.
    state
        .peer_transports
        .consumers
        .forget_by_owner(tenant_id, room_id, peer_id);

    let room = state.room_lifecycle.leave(tenant_id, room_id, peer_id);
    // TKT-207aj: producer cleanup is unconditional. A refused leave
    // (`PeerNotInRoom`) still closes the peer's transports above, so any
    // registry entry that survived must be dropped here too; otherwise its
    // worker producer is gone while the id stays advertised and every consume
    // fails. The removed ids travel in `PeerDisposal` so the async callers can
    // emit the clearing snapshot even when the room mutation was refused.
    let producers_removed = state.producers.forget_by_owner(tenant_id, room_id, peer_id);
    if matches!(room, Ok(LeaveResult::RoomDestroyed)) {
        state.turn_revoker.tombstone(tenant_id, room_id);
    }

    PeerDisposal {
        transports_disposed,
        room,
        producers_removed,
    }
}

/// Emit the authoritative clearing snapshot after a disposal that actually
/// removed producers. Gated on the removal set, not the room result: a refused
/// leave still forgets stale entries, so the survivors need the tombstone
/// even when `PeerDisposal.room` is `Err(PeerNotInRoom)`. Refusals are logged
/// as a class token only — no snapshot, producer id, peer id or tenant value.
async fn emit_producer_removal(
    state: &SignalingState,
    socket: &SocketRef,
    tenant_id: &str,
    room_id: &str,
    removed: &[ProducerId],
) {
    let discovery = SocketProducerDiscovery::new(socket.clone());
    match crate::rtc::producer_discovery::on_removal_if_any(
        removed,
        tenant_id,
        room_id,
        &state.producers,
        &state.peer_transports.aliases,
        &discovery,
    )
    .await
    {
        Ok(true) => live_session_stage("LIVE_SESSION_PRODUCERS_EMIT_OK", startup_debug_enabled()),
        Ok(false) => {}
        Err(e) => {
            debug_cause("producers_removal_discovery", &e, startup_debug_enabled());
            tracing::warn!("room:producers removal emit refused");
        }
    }
}

/// The ack-less presence emit for an abrupt disconnect (TKT-410b). Called
/// only from the `on_disconnect` caller with the `PeerDisposal` it just
/// obtained — never from `dispose_peer`, `handle_leave` or the join path.
/// A refused / no-op disposal publishes nothing, and a publish failure is
/// logged and swallowed exactly as on `handle_leave`.
pub async fn publish_disconnect_presence(
    state: &SignalingState,
    disposal: &PeerDisposal,
    tenant_id: &str,
    room_id: &str,
    peer_id: &str,
) {
    let debug_enabled = startup_debug_enabled();
    if let Err(e) = &disposal.room {
        live_session_stage("LIVE_SESSION_DISCONNECT_FAILED", debug_enabled);
        live_session_stage("WS_EVENT_DISCONNECT_FAILED", debug_enabled);
        debug_cause("disconnect_disposal", &RedactedRoomError(e), debug_enabled);
        debug_cause("ws_disconnect", &RedactedRoomError(e), debug_enabled);
        return;
    }
    if let Err(e) = state
        .presence_publisher
        .publish(PresenceKind::Leave, tenant_id, room_id, peer_id)
        .await
    {
        live_session_stage("LIVE_SESSION_PRESENCE_PUBLISH_FAILED", debug_enabled);
        live_session_stage("WS_EVENT_DISCONNECT_FAILED", debug_enabled);
        debug_cause("presence_leave_publish", &e, debug_enabled);
        debug_cause("ws_disconnect", &e, debug_enabled);
        tracing::warn!("presence leave publish failed: {e}");
    } else {
        live_session_stage("LIVE_SESSION_PRESENCE_PUBLISH_OK", debug_enabled);
    }
}

/// The `leave` handler: dispose the peer's transports first — so the peer
/// holds no live media path after it acknowledges — then room destroy on last
/// peer and TURN revoke (AC20).
pub async fn handle_leave(
    state: &SignalingState,
    tenant_id: &str,
    room_id: &str,
    peer_id: &str,
) -> ServerMessage {
    handle_leave_with_disposal(state, tenant_id, room_id, peer_id)
        .await
        .0
}

/// The socket-path variant: the ack plus the disposal that produced it, so
/// the caller can gate the `room:producers` tombstone on producers actually
/// removed even when the room mutation was refused. The ack and presence
/// behavior are identical to [`handle_leave`].
pub async fn handle_leave_with_disposal(
    state: &SignalingState,
    tenant_id: &str,
    room_id: &str,
    peer_id: &str,
) -> (ServerMessage, PeerDisposal) {
    let debug_enabled = startup_debug_enabled();
    let disposal = dispose_peer(state, tenant_id, room_id, peer_id);
    let transports_disposed = disposal.transports_disposed;

    if disposal.room.is_ok() {
        live_session_stage("LIVE_SESSION_LEAVE_OK", debug_enabled);
    }
    let response = match &disposal.room {
        Ok(LeaveResult::RoomDestroyed) => ServerMessage::Leave {
            revoked: true,
            remaining: 0,
            transports_disposed,
        },
        // Grace window running (TKT-207q W1): the room is not yet destroyed
        // and its TURN credentials are not yet tombstoned.
        Ok(LeaveResult::TeardownPending) => ServerMessage::Leave {
            revoked: false,
            remaining: 0,
            transports_disposed,
        },
        Ok(LeaveResult::RoomSurvives { remaining }) => ServerMessage::Leave {
            revoked: false,
            remaining: *remaining,
            transports_disposed,
        },
        Err(e) => {
            live_session_stage("LIVE_SESSION_LEAVE_FAILED", debug_enabled);
            live_session_stage("WS_EVENT_LEAVE_FAILED", debug_enabled);
            debug_cause("leave_disposal", &RedactedRoomError(e), debug_enabled);
            debug_cause("ws_leave", &RedactedRoomError(e), debug_enabled);
            return (
                ServerMessage::Error {
                    error: e.to_string(),
                },
                disposal,
            );
        }
    };

    // TKT-207ah AC14: an Ok(LeaveResult::…) is the only leave publish
    // point. `Err(PeerNotInRoom)` returned above emits nothing, and the
    // `on_disconnect` disposal path never calls this handler (disclosed
    // exclusion, Risk R6). A publish failure never changes the leave ack.
    if let Err(e) = state
        .presence_publisher
        .publish(PresenceKind::Leave, tenant_id, room_id, peer_id)
        .await
    {
        live_session_stage("LIVE_SESSION_PRESENCE_PUBLISH_FAILED", debug_enabled);
        live_session_stage("WS_EVENT_LEAVE_FAILED", debug_enabled);
        debug_cause("presence_leave_publish", &e, debug_enabled);
        debug_cause("ws_leave", &e, debug_enabled);
        tracing::warn!("presence leave publish failed: {e}");
    } else {
        live_session_stage("LIVE_SESSION_PRESENCE_PUBLISH_OK", debug_enabled);
    }
    (response, disposal)
}

/// Create the signaling state from the config.
///
/// TKT-207r W2 production composition: the `Arc<dyn RoomLifecyclePort>`
/// is the `JetStreamRoomLifecycle` adapter (hermetic in-memory mode —
/// the no-infra dev/test backing behind the prod seam; live JetStream
/// KV is the `create_signaling_state_jetstream` composition below).
/// The in-process `RoomLifecycle` is consumed as the adapter's delegate
/// (SFU/router lifetime + W1 grace timer, unchanged), never constructed
/// directly here.
#[must_use]
pub fn create_signaling_state(config: SignalingConfig) -> SignalingState {
    let sfu = Arc::new(crate::rtc::Sfu::new(crate::rtc::RtcConfig::default()));
    let grace_period = std::time::Duration::from_secs(u64::from(config.grace_period_duration_secs));
    let lifecycle: Arc<dyn RoomLifecyclePort> = Arc::new(
        JetStreamRoomLifecycle::in_memory_with_grace(Arc::clone(&sfu), grace_period),
    );
    wire_signaling_state(
        config,
        sfu,
        lifecycle,
        Arc::new(InMemoryPresencePublisher::new()),
    )
}

/// Production composition with live JetStream KV: connect to the NATS
/// server (client name `signal-${process_id}`) and build the
/// `JetStreamRoomLifecycle` over the real `async_nats::jetstream::Context`
/// (`Tombstones/Sessions` KV buckets). Failures are typed so the selector
/// can distinguish a NATS connect failure (narrow degrade to the in-memory
/// pair) from an internal composition error (fail closed).
pub async fn create_signaling_state_jetstream(
    config: SignalingConfig,
    nats_server: &str,
) -> Result<SignalingState, super::store_selector::LiveComposeError> {
    let sfu = Arc::new(crate::rtc::Sfu::new(crate::rtc::RtcConfig::default()));
    let grace_period = std::time::Duration::from_secs(u64::from(config.grace_period_duration_secs));
    let lifecycle = JetStreamRoomLifecycle::connect(nats_server, Arc::clone(&sfu), grace_period)
        .await
        .map_err(|e| super::store_selector::LiveComposeError::Connect(e.to_string()))?;
    // Fail closed: a JetStream lifecycle without a context cannot carry
    // presence; falling back to the in-memory recorder would be a silent
    // downgrade to volatile state. This is an INTERNAL error, deliberately
    // NOT classified as a NATS connect failure for degradation.
    let context = lifecycle.context().cloned().ok_or_else(|| {
        super::store_selector::LiveComposeError::Internal(
            "jetstream context missing for presence publisher".to_owned(),
        )
    })?;
    Ok(wire_signaling_state(
        config,
        sfu,
        Arc::new(lifecycle),
        Arc::new(JetStreamPresencePublisher::new(context)),
    ))
}

/// Assemble the shared signaling state around a room lifecycle: the
/// TKT-207q W1 grace-period timer sits inside the lifecycle between the
/// peer count reaching zero and the final `remove_room`; the teardown
/// hook tombstones the room only once the window elapses with no rejoin.
/// The TKT-207w hook carries `(tenant, room)` directly from the
/// lifecycle's tenant-carrying operands, so the deferred tombstone is
/// the compound record with no lookup and no legacy-bare fallback.
fn wire_signaling_state(
    config: SignalingConfig,
    sfu: Arc<Sfu>,
    lifecycle: Arc<dyn RoomLifecyclePort>,
    presence_publisher: Arc<dyn PresencePublisher>,
) -> SignalingState {
    let turn_revoker = Arc::new(TurnRevoker::new());
    let hook_revoker = Arc::clone(&turn_revoker);
    lifecycle.set_teardown_hook(Arc::new(move |tenant_id: &str, room_id: &str| {
        hook_revoker.tombstone(tenant_id, room_id);
    }));

    SignalingState {
        validator: Arc::new(TicketValidator::new(&config)),
        origin_allowlist: Arc::new(OriginAllowlist::empty()),
        room_lifecycle: lifecycle,
        offer_answer: Arc::new(OfferAnswerState::new()),
        ice: Arc::new(IceTrickle::new()),
        turn_minter: Arc::new(TurnMinter::new(config.clone())),
        turn_revoker,
        config: Arc::new(config),
        sfu,
        producers: Arc::new(ProducerRegistry::new()),
        peer_transports: Arc::new(PeerTransports::default()),
        presence_publisher,
    }
}

/// Public helper used by the initializer to attach the production middleware.
pub fn attach_signal_handlers(io: SocketIo, _state: SignalingState) {
    use crate::rtc::signaling::endpoint::connect_middleware;
    // `connect_handler` is private to this module but accessible here.
    io.ns("/", connect_handler.with(connect_middleware));
}
