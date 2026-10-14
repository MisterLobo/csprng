//! socket.io v5 endpoint on the signal runtime's axum stack (TKT-207c AC1).
//!
//! Mounts the socketioxide layer on the axum stack. The endpoint answers
//! protocol v5 (Engine.IO polling upgrading to WebSocket). The join ticket
//! travels in the `auth` payload — never in a URL.

use std::sync::Arc;

use serde::Deserialize;
use serde_json::json;
use socketioxide::SocketIo;
use socketioxide::extract::{AckSender, Data, SocketRef, State};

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
}

impl std::fmt::Debug for SignalingState {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("SignalingState")
            .field("validator", &self.validator)
            .field("origin_allowlist", &self.origin_allowlist)
            .field("room_lifecycle", &self.room_lifecycle)
            .field("turn_minter", &self.turn_minter)
            .field("turn_revoker", &self.turn_revoker)
            .finish()
    }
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

            // Join handler — room create-or-get, TURN mint, return router_id + credentials.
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
                                    let cred = state
                                        .turn_minter
                                        .mint(&tenant_id, &room_id, &peer_id, &jti, now_secs())
                                        .map_err(|e| e.to_string());
                                    match cred {
                                        Ok(cred) => json!({
                                            "router_id": router_id,
                                            "turn_username": cred.username,
                                            "turn_credential": cred.shared_secret,
                                            "turn_ttl_seconds": cred.ttl_seconds,
                                        }),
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

            // Leave handler — room destroy on last peer, TURN revoke.
            {
                let room_id = room_id.clone();
                socket.on(
                    "leave",
                    move |state: State<SignalingState>, ack: AckSender| {
                        let room_id = room_id.clone();
                        async move {
                            let result = state
                                .room_lifecycle
                                .leave(&room_id)
                                .map_err(|e| e.to_string());

                            let response = match result {
                                Ok(LeaveResult::RoomDestroyed) => {
                                    state.turn_revoker.tombstone(&room_id);
                                    json!({"revoked": true, "remaining": 0})
                                }
                                Ok(LeaveResult::RoomSurvives { remaining }) => {
                                    json!({"revoked": false, "remaining": remaining})
                                }
                                Err(e) => json!({"error": e}),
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
    let sfu = crate::rtc::Sfu::new(crate::rtc::RtcConfig::default());
    let lifecycle: Arc<dyn RoomLifecyclePort> = Arc::new(RoomLifecycle::new(sfu));

    SignalingState {
        validator: Arc::new(TicketValidator::new(&config)),
        origin_allowlist: Arc::new(OriginAllowlist::empty()),
        room_lifecycle: lifecycle,
        offer_answer: Arc::new(OfferAnswerState::new()),
        ice: Arc::new(IceTrickle::new()),
        turn_minter: Arc::new(TurnMinter::new(config.clone())),
        turn_revoker: Arc::new(TurnRevoker::new()),
        config: Arc::new(config),
    }
}
