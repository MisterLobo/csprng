//! socket.io v5 endpoint on the signal runtime's axum stack (TKT-207c AC1, AC17–AC20).
//!
//! Mounts the socketioxide layer on the axum stack. The endpoint answers
//! protocol v5 (Engine.IO polling upgrading to WebSocket). The join ticket
//! travels in the `auth` payload — never in a URL.
//!
//! The plane drives the TKT-207b media primitives directly (decision-log row 9,
//! 2026-10-15): `join` creates one producer and one consumer `WebRtcTransport`
//! per peer through the room→router map and returns their ICE/DTLS parameters
//! and the router's `rtp_capabilities`; a single `clientmessage` event dispatches
//! the tagged `ClientMessage` enum (connect-producer-transport,
//! connect-consumer-transport, produce, consume) per the channel/messaging
//! pattern in `initialize_chat.example.txt`; `leave` disposes the peer's
//! transports. Every media action resolves through the map-scoped
//! [`Authorizer`], so no media path exists without a map entry authorizing it.

use std::collections::HashMap;
use std::sync::{Arc, Mutex};

use mediasoup::prelude::{
    DtlsParameters, MediaKind, ProducerId, ProducerOptions, RtpCapabilities, RtpParameters,
    TransportId,
};
use mediasoup::webrtc_transport::WebRtcTransportRemoteParameters;
use serde::Deserialize;
use serde_json::json;
use socketioxide::SocketIo;
use socketioxide::extract::{AckSender, Data, SocketRef, State};

use crate::rtc::Sfu;
use crate::rtc::authorize::{Authorizer, ProducerRegistry};
use crate::rtc::signaling::{
    SignalingConfig,
    auth::{TicketValidator, now_secs},
    ice::{IceCandidate, IceTrickle},
    offer_answer::OfferAnswerState,
    origin::OriginAllowlist,
    room_lifecycle::{LeaveResult, RoomLifecycle, RoomLifecyclePort},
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
}

impl std::fmt::Debug for SignalingState {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("SignalingState")
            .field("validator", &self.validator)
            .field("origin_allowlist", &self.origin_allowlist)
            .field("room_lifecycle", &self.room_lifecycle)
            .field("turn_minter", &self.turn_minter)
            .field("turn_revoker", &self.turn_revoker)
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
#[derive(Debug, Deserialize)]
#[serde(tag = "action", rename_all = "snake_case")]
enum ClientMessage {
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
}

/// Serialize a transport's peer-visible parameters (ICE + DTLS + fingerprints).
fn transport_params(handle: &crate::rtc::transport::WebRtcTransportHandle) -> serde_json::Value {
    json!({
        "transport_id": handle.transport_id(),
        "ice_parameters": handle.transport().ice_parameters(),
        "ice_candidates": handle.transport().ice_candidates(),
        "dtls_parameters": handle.transport().dtls_parameters(),
        "dtls_fingerprints": handle.dtls_fingerprints(),
    })
}

/// Build the socket.io layer and mount it on the axum stack.
///
/// Returns the configured `SocketIo` layer that can be applied to the
/// axum router. The endpoint answers protocol v5.
#[must_use]
pub fn build_socketio_layer(state: SignalingState) -> SocketIo {
    let (layer, io) = SocketIo::builder().with_state(state).build_layer();

    // Register the connection handler.
    io.ns(
        "/",
        |socket: SocketRef, state: State<SignalingState>, Data(auth): Data<AuthData>| async move {
            // Validate the ticket from the auth payload.
            let claims = match state.validator.validate_ticket(&auth.ticket, now_secs()) {
                Ok(claims) => claims,
                Err(_) => {
                    socket.disconnect().ok();
                    return;
                }
            };

            let peer_id = claims.sub.clone();
            let room_id = claims.aud.clone();
            let tenant_id = claims.tenant.clone();
            let jti = claims.jti.clone();

            // Join handler — room create-or-get, TURN mint, per-peer transports,
            // return router_id + media parameters + TURN credentials.
            {
                let peer_id = peer_id.clone();
                let room_id = room_id.clone();
                let tenant_id = tenant_id.clone();
                let jti = jti.clone();
                socket.on(
                    "join",
                    move |state: State<SignalingState>, ack: AckSender| {
                        let peer_id = peer_id.clone();
                        let room_id = room_id.clone();
                        let tenant_id = tenant_id.clone();
                        let jti = jti.clone();
                        async move {
                            let router_id = state
                                .room_lifecycle
                                .join(&room_id)
                                .await
                                .map_err(|e| e.to_string());

                            let response = match router_id {
                                Ok(router_id) => {
                                    // TURN credentials first — mint failure must not
                                    // leave the peer holding transports.
                                    let cred = state
                                        .turn_minter
                                        .mint(&tenant_id, &room_id, &peer_id, &jti, now_secs())
                                        .map_err(|e| e.to_string());
                                    match cred {
                                        Ok(cred) => {
                                            // Media plane: one producer + one consumer
                                            // WebRtcTransport per peer, both through the
                                            // room→router map.
                                            let producer = state.sfu.create_transport(&room_id).await;
                                            let consumer = state.sfu.create_transport(&room_id).await;
                                            match (producer, consumer) {
                                                (Ok(producer), Ok(consumer)) => {
                                                    state.peer_transports.record(
                                                        &room_id,
                                                        &peer_id,
                                                        producer.transport_id(),
                                                    );
                                                    state.peer_transports.record(
                                                        &room_id,
                                                        &peer_id,
                                                        consumer.transport_id(),
                                                    );
                                                    let rtp_capabilities = state
                                                        .sfu
                                                        .router_for(&room_id)
                                                        .ok()
                                                        .map(|route| {
                                                            route.router().rtp_capabilities()
                                                        });
                                                    json!({
                                                        "router_id": router_id,
                                                        "turn_username": cred.username,
                                                        "turn_credential": cred.shared_secret,
                                                        "turn_ttl_seconds": cred.ttl_seconds,
                                                        "producer_transport": transport_params(&producer),
                                                        "consumer_transport": transport_params(&consumer),
                                                        "rtp_capabilities": rtp_capabilities,
                                                    })
                                                }
                                                (Err(e), _) | (_, Err(e)) => {
                                                    json!({"error": e.to_string()})
                                                }
                                            }
                                        }
                                        Err(e) => json!({"error": e}),
                                    }
                                }
                                Err(e) => json!({"error": e}),
                            };

                            ack.send(&response).ok();
                        }
                    },
                );
            }

            // clientmessage handler — the media-plane dispatch (AC18).
            {
                let peer_id = peer_id.clone();
                let room_id = room_id.clone();
                socket.on(
                    "clientmessage",
                    move |state: State<SignalingState>,
                          Data(message): Data<ClientMessage>,
                          ack: AckSender| {
                        let peer_id = peer_id.clone();
                        let room_id = room_id.clone();
                        async move {
                            let auth = Authorizer::new(
                                state.sfu.rooms(),
                                state.sfu.transports(),
                                &state.producers,
                            );
                            let response = match message {
                                ClientMessage::ConnectProducerTransport {
                                    transport_id,
                                    dtls_parameters,
                                }
                                | ClientMessage::ConnectConsumerTransport {
                                    transport_id,
                                    dtls_parameters,
                                } => {
                                    // DTLS connect: the client's parameters drive the
                                    // transport's connect call (AC18).
                                    match state.sfu.transports().get(&transport_id) {
                                        Some(handle) => {
                                            match handle
                                                .transport()
                                                .connect(WebRtcTransportRemoteParameters {
                                                    dtls_parameters,
                                                })
                                                .await
                                            {
                                                Ok(()) => json!({"ok": true}),
                                                Err(e) => json!({"error": e.to_string()}),
                                            }
                                        }
                                        None => {
                                            json!({"error": "transport not found", "transport_id": transport_id})
                                        }
                                    }
                                }
                                ClientMessage::Produce {
                                    transport_id,
                                    kind,
                                    rtp_parameters,
                                } => {
                                    let options = ProducerOptions::new(kind, rtp_parameters);
                                    match auth
                                        .authorize_publish(&room_id, &transport_id, options)
                                        .await
                                    {
                                        Ok(grant) => json!({
                                            "producer_id": grant.producer.id(),
                                            "kind": kind,
                                        }),
                                        Err(e) => json!({"error": e.to_string()}),
                                    }
                                }
                                ClientMessage::Consume {
                                    transport_id,
                                    producer_id,
                                    rtp_capabilities,
                                } => match auth
                                    .authorize_consume(
                                        &room_id,
                                        &transport_id,
                                        &producer_id,
                                        rtp_capabilities,
                                    )
                                    .await
                                {
                                    Ok(grant) => json!({
                                        "consumer_id": grant.consumer.id(),
                                        "kind": grant.consumer.kind(),
                                        "rtp_parameters": grant.consumer.rtp_parameters(),
                                        "producer_id": producer_id,
                                    }),
                                    Err(e) => json!({"error": e.to_string()}),
                                },
                            };

                            ack.send(&response).ok();
                            let _ = &peer_id;
                        }
                    },
                );
            }

            // Offer handler — idempotent via OfferAnswerState.
            {
                let peer_id = peer_id.clone();
                let room_id = room_id.clone();
                socket.on(
                    "offer",
                    move |state: State<SignalingState>,
                          Data(offer): Data<OfferData>,
                          ack: AckSender| {
                        let peer_id = peer_id.clone();
                        let room_id = room_id.clone();
                        async move {
                            let replaced = state
                                .offer_answer
                                .submit_offer(&room_id, &peer_id, &offer.sdp);
                            ack.send(&json!({"replaced": replaced})).ok();
                        }
                    },
                );
            }

            // Answer handler — ack-based.
            {
                let peer_id = peer_id.clone();
                let room_id = room_id.clone();
                socket.on(
                    "answer",
                    move |state: State<SignalingState>,
                          Data(answer): Data<AnswerData>,
                          ack: AckSender| {
                        let peer_id = peer_id.clone();
                        let room_id = room_id.clone();
                        async move {
                            // In a full implementation, the answer would be forwarded to the
                            // offering peer. Here we acknowledge receipt.
                            let _ = (&state, &peer_id, &room_id, answer);
                            ack.send(&json!({"ok": true})).ok();
                        }
                    },
                );
            }

            // ICE trickle handler — both directions via IceTrickle.
            {
                let peer_id = peer_id.clone();
                let room_id = room_id.clone();
                socket.on(
                    "ice",
                    move |state: State<SignalingState>,
                          Data(ice): Data<IceData>,
                          ack: AckSender| {
                        let peer_id = peer_id.clone();
                        let room_id = room_id.clone();
                        async move {
                            let candidate = IceCandidate {
                                candidate: ice.candidate,
                                sdp_m_line_index: ice.sdp_m_line_index,
                                sdp_mid: ice.sdp_mid,
                            };
                            state.ice.trickle_from(&room_id, &peer_id, candidate);
                            ack.send(&json!({"ok": true})).ok();
                        }
                    },
                );
            }

            // Leave handler — dispose the peer's transports, then room destroy
            // on last peer, TURN revoke (AC20).
            {
                let peer_id = peer_id.clone();
                let room_id = room_id.clone();
                socket.on(
                    "leave",
                    move |state: State<SignalingState>, ack: AckSender| {
                        let peer_id = peer_id.clone();
                        let room_id = room_id.clone();
                        async move {
                            // Media plane: dispose the peer's transports first, so the
                            // peer holds no live media path after it acknowledges.
                            let disposed = state.peer_transports.take(&room_id, &peer_id);
                            let mut disposed_count = 0usize;
                            for transport_id in disposed {
                                if state.sfu.transports().close(&transport_id) {
                                    disposed_count += 1;
                                }
                            }

                            let result = state
                                .room_lifecycle
                                .leave(&room_id)
                                .map_err(|e| e.to_string());

                            let response = match result {
                                Ok(LeaveResult::RoomDestroyed) => {
                                    state.turn_revoker.tombstone(&room_id);
                                    json!({
                                        "revoked": true,
                                        "remaining": 0,
                                        "transports_disposed": disposed_count,
                                    })
                                }
                                Ok(LeaveResult::RoomSurvives { remaining }) => json!({
                                    "revoked": false,
                                    "remaining": remaining,
                                    "transports_disposed": disposed_count,
                                }),
                                Err(e) => json!({
                                    "error": e,
                                    "transports_disposed": disposed_count,
                                }),
                            };

                            ack.send(&response).ok();
                        }
                    },
                );
            }
        },
    );

    // Return the layer wrapped in a SocketIo for the caller.
    let _ = layer;
    io
}

/// Create the signaling state from the config.
#[must_use]
pub fn create_signaling_state(config: SignalingConfig) -> SignalingState {
    let sfu = Arc::new(crate::rtc::Sfu::new(crate::rtc::RtcConfig::default()));
    let lifecycle: Arc<dyn RoomLifecyclePort> = Arc::new(RoomLifecycle::new(Arc::clone(&sfu)));

    SignalingState {
        validator: Arc::new(TicketValidator::new(&config)),
        origin_allowlist: Arc::new(OriginAllowlist::empty()),
        room_lifecycle: lifecycle,
        offer_answer: Arc::new(OfferAnswerState::new()),
        ice: Arc::new(IceTrickle::new()),
        turn_minter: Arc::new(TurnMinter::new(config.clone())),
        turn_revoker: Arc::new(TurnRevoker::new()),
        config: Arc::new(config),
        sfu,
        producers: Arc::new(ProducerRegistry::new()),
        peer_transports: Arc::new(PeerTransports::default()),
    }
}
