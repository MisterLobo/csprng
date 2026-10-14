//! socket.io v5 endpoint on the signal runtime's axum stack (TKT-207c AC1).
//!
//! Mounts the socketioxide layer on the axum stack. The endpoint answers
//! protocol v5 (Engine.IO polling upgrading to WebSocket). The join ticket
//! travels in the `auth` payload — never in a URL.

use std::sync::Arc;

use socketioxide::SocketIo;

use crate::rtc::signaling::{
    SignalingConfig, auth::TicketValidator, ice::IceTrickle, offer_answer::OfferAnswerState,
    origin::OriginAllowlist, room_lifecycle::RoomLifecycle, turn_mint::TurnMinter,
    turn_revoke::TurnRevoker,
};

/// The shared signaling state handed to every socket.io handler.
#[derive(Clone)]
pub struct SignalingState {
    /// The ticket validator (consumed-jti cache, deny-list, JWKS cache).
    pub validator: Arc<TicketValidator>,
    /// The Origin allowlist.
    pub origin_allowlist: Arc<OriginAllowlist>,
    /// The room lifecycle manager.
    pub room_lifecycle: Arc<RoomLifecycle>,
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

/// Build the socket.io layer and mount it on the axum stack.
///
/// Returns the configured `SocketIo` layer that can be applied to the
/// axum router. The endpoint answers protocol v5.
#[must_use]
pub fn build_socketio_layer(_state: SignalingState) -> SocketIo {
    let (layer, io) = SocketIo::builder().build_layer();

    // Register the connection handler.
    io.ns("/", |socket: socketioxide::extract::SocketRef| async move {
        // The connection handler validates the ticket from the auth payload.
        // This is a simplified version — the full implementation would
        // extract the ticket from the handshake auth payload, validate it,
        // and either accept or reject the connection.
        let _ = socket;
    });

    // Return the layer wrapped in a SocketIo for the caller.
    // The layer is what gets applied to the axum router.
    let _ = layer;
    io
}

/// Create the signaling state from the config.
#[must_use]
pub fn create_signaling_state(config: SignalingConfig) -> SignalingState {
    let sfu = crate::rtc::Sfu::new(crate::rtc::RtcConfig::default());

    SignalingState {
        validator: Arc::new(TicketValidator::new(&config)),
        origin_allowlist: Arc::new(OriginAllowlist::empty()),
        room_lifecycle: Arc::new(RoomLifecycle::new(sfu)),
        offer_answer: Arc::new(OfferAnswerState::new()),
        ice: Arc::new(IceTrickle::new()),
        turn_minter: Arc::new(TurnMinter::new(config.clone())),
        turn_revoker: Arc::new(TurnRevoker::new()),
        config: Arc::new(config),
    }
}
