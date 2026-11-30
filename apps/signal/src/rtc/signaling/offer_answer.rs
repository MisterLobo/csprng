//! Ack-based offer/answer with idempotence (TKT-207c AC5).
//!
//! Handlers are idempotent: a duplicated offer replaces the previous one
//! (ack-with-timeout), and a duplicated join returns the same `router_id`.

use std::collections::HashMap;
use std::sync::Mutex;

/// Errors from offer/answer handling.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum OfferAnswerError {
    /// No pending offer for the peer.
    NoPendingOffer,
    /// The offer was invalid.
    InvalidOffer(String),
}

impl std::fmt::Display for OfferAnswerError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::NoPendingOffer => write!(f, "no_pending_offer"),
            Self::InvalidOffer(reason) => write!(f, "invalid_offer: {reason}"),
        }
    }
}

impl std::error::Error for OfferAnswerError {}

/// Manages offer/answer state with ack-based idempotence.
///
/// A duplicated offer replaces the previous one (the latest offer wins).
/// The ack-with-timeout contract means the sender retries until it receives
/// an ack, so the server must be idempotent.
pub struct OfferAnswerState {
    /// Pending offers per `(tenant, room)`: peer_id → SDP offer.
    offers: Mutex<HashMap<(String, String), HashMap<String, String>>>,
}

impl std::fmt::Debug for OfferAnswerState {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("OfferAnswerState").finish()
    }
}

impl OfferAnswerState {
    /// Create a new offer/answer state manager.
    #[must_use]
    pub fn new() -> Self {
        Self {
            offers: Mutex::new(HashMap::new()),
        }
    }

    /// Submit an offer for a peer in a room.
    ///
    /// If the peer already has a pending offer, it is replaced (idempotent).
    /// Returns true if this was a replacement.
    pub fn submit_offer(&self, tenant_id: &str, room_id: &str, peer_id: &str, sdp: &str) -> bool {
        let mut offers = self
            .offers
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        let room_offers = offers
            .entry((tenant_id.to_string(), room_id.to_string()))
            .or_default();
        let replaced = room_offers.contains_key(peer_id);
        room_offers.insert(peer_id.to_string(), sdp.to_string());
        replaced
    }

    /// Take the pending offer for a peer (consume it).
    pub fn take_offer(&self, tenant_id: &str, room_id: &str, peer_id: &str) -> Option<String> {
        let mut offers = self
            .offers
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        offers
            .get_mut(&(tenant_id.to_string(), room_id.to_string()))
            .and_then(|room_offers| room_offers.remove(peer_id))
    }

    /// Get the number of pending offers for a room.
    #[must_use]
    pub fn pending_count(&self, tenant_id: &str, room_id: &str) -> usize {
        self.offers
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .get(&(tenant_id.to_string(), room_id.to_string()))
            .map_or(0, |room_offers| room_offers.len())
    }
}

impl Default for OfferAnswerState {
    fn default() -> Self {
        Self::new()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn duplicate_offer_replaces() {
        let state = OfferAnswerState::new();
        assert!(!state.submit_offer("tenant1", "room1", "peer1", "sdp-v1"));
        assert!(state.submit_offer("tenant1", "room1", "peer1", "sdp-v2"));
        let offer = state.take_offer("tenant1", "room1", "peer1");
        assert_eq!(offer, Some("sdp-v2".to_string()));
    }

    #[test]
    fn take_offer_consumes() {
        let state = OfferAnswerState::new();
        state.submit_offer("tenant1", "room1", "peer1", "sdp-v1");
        assert!(state.take_offer("tenant1", "room1", "peer1").is_some());
        assert!(state.take_offer("tenant1", "room1", "peer1").is_none());
    }
}
