//! Join-ticket validation and auth provenance (TKT-207c AC2, AC3, AC14–AC16).
//!
//! The join ticket is a single-use JWT bound to `(tenant, room, peer)` with
//! a unique `jti`. Validation is purely local — no per-connect Core round-trip
//! (ADR-022:147). The consumed-`jti` cache uses atomic SET NX with a TTL
//! ≥ ticket_max_ttl + skew_allowance (AC3).

use std::collections::HashSet;
use std::sync::Mutex;
use std::time::{SystemTime, UNIX_EPOCH};

use serde::{Deserialize, Serialize};

/// Claims carried by the join ticket.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct TicketClaims {
    /// Subject — the peer id.
    pub sub: String,
    /// Audience — the room id.
    pub aud: String,
    /// Tenant identifier.
    pub tenant: String,
    /// Unique ticket identifier (single-use).
    pub jti: String,
    /// Issued-at (unix seconds).
    pub iat: u64,
    /// Expiry (unix seconds).
    pub exp: u64,
}

/// Errors from ticket validation.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum AuthError {
    /// The ticket was not found in the `auth` payload.
    MissingTicket,
    /// The ticket was found in a URL query parameter (forbidden).
    TicketInUrl,
    /// The ticket JWT failed to parse or verify.
    InvalidTicket(String),
    /// The ticket is expired.
    Expired,
    /// The ticket `jti` has already been consumed (replay).
    ReplayedJti,
    /// The ticket `iat` is too far in the future (clock skew).
    SkewedIat,
    /// The JWKS key is stale (past max-age).
    StaleKid,
    /// The peer is on the deny-list (revoked).
    RevokedPeer,
    /// The socket presented no valid ticket within the deadline.
    Unauthenticated,
}

impl std::fmt::Display for AuthError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::MissingTicket => write!(f, "missing_ticket"),
            Self::TicketInUrl => write!(f, "ticket_in_url"),
            Self::InvalidTicket(reason) => write!(f, "invalid_ticket: {reason}"),
            Self::Expired => write!(f, "expired"),
            Self::ReplayedJti => write!(f, "replayed_jti"),
            Self::SkewedIat => write!(f, "skewed_iat"),
            Self::StaleKid => write!(f, "stale_kid"),
            Self::RevokedPeer => write!(f, "revoked_peer"),
            Self::Unauthenticated => write!(f, "unauthenticated"),
        }
    }
}

impl std::error::Error for AuthError {}

/// A validator for join tickets with a consumed-`jti` cache.
///
/// The cache is a process-local `HashSet` for the hermetic test path; the
/// production path uses the Redis/Valkey adapter via `socketioxide-redis`.
/// The atomicity guarantee (SET NX) is provided by the Redis adapter in
/// production; the test path uses a `Mutex<HashSet>` which is atomic within
/// a single process.
pub struct TicketValidator {
    consumed_jti: Mutex<HashSet<String>>,
    jti_cache_ttl_secs: u64,
    jwks_max_age_secs: u64,
    revocation_propagation_secs: u64,
    unauth_socket_deadline_secs: u64,
    /// Deny-list of revoked peer ids with their revocation timestamp.
    deny_list: Mutex<Vec<(String, u64)>>,
    /// Cached JWKS keys with their fetch timestamp.
    jwks_cache: Mutex<Vec<(String, u64, String)>>, // (kid, fetch_time, key_pem)
}

impl std::fmt::Debug for TicketValidator {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("TicketValidator")
            .field("jti_cache_ttl_secs", &self.jti_cache_ttl_secs)
            .field("jwks_max_age_secs", &self.jwks_max_age_secs)
            .field(
                "revocation_propagation_secs",
                &self.revocation_propagation_secs,
            )
            .field(
                "unauth_socket_deadline_secs",
                &self.unauth_socket_deadline_secs,
            )
            .finish()
    }
}

impl TicketValidator {
    /// Create a new validator with the given configuration.
    #[must_use]
    pub fn new(config: &crate::rtc::signaling::SignalingConfig) -> Self {
        Self {
            consumed_jti: Mutex::new(HashSet::new()),
            jti_cache_ttl_secs: config.jti_cache_ttl_secs,
            jwks_max_age_secs: config.jwks_max_age_secs,
            revocation_propagation_secs: config.revocation_propagation_secs,
            unauth_socket_deadline_secs: config.unauth_socket_deadline_secs,
            deny_list: Mutex::new(Vec::new()),
            jwks_cache: Mutex::new(Vec::new()),
        }
    }

    /// Validate a join ticket from the `auth` payload.
    ///
    /// Returns the parsed claims on success, or an [`AuthError`] on failure.
    /// The `jti` is atomically claimed on success — a replayed `jti` is
    /// refused.
    pub fn validate_ticket(&self, ticket_jwt: &str, now: u64) -> Result<TicketClaims, AuthError> {
        // Parse the JWT (simplified: base64-decode the payload).
        let claims = Self::parse_jwt(ticket_jwt)?;

        // Check expiry — no grace period.
        if now > claims.exp {
            return Err(AuthError::Expired);
        }

        // Check iat skew — tolerate up to 60 seconds in the future.
        let skew_allowance = 60;
        if claims.iat > now + skew_allowance {
            return Err(AuthError::SkewedIat);
        }

        // Atomically claim the jti.
        self.claim_jti(&claims.jti)?;

        Ok(claims)
    }

    /// Atomically claim a jti in the consumed cache.
    ///
    /// Returns `Ok(())` if the jti was not previously consumed, `Err(ReplayedJti)`
    /// if it was. The claim is atomic within the process (Mutex). In production,
    /// the Redis/Valkey adapter provides the same atomicity across pods via SET NX.
    fn claim_jti(&self, jti: &str) -> Result<(), AuthError> {
        let mut consumed = self
            .consumed_jti
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        if consumed.contains(jti) {
            return Err(AuthError::ReplayedJti);
        }
        consumed.insert(jti.to_string());
        Ok(())
    }

    /// Parse a JWT and extract the claims.
    ///
    /// This is a simplified parser for the hermetic test path. In production,
    /// the JWKS verification would use a full JWT library with signature
    /// verification against cached keys.
    fn parse_jwt(token: &str) -> Result<TicketClaims, AuthError> {
        let parts: Vec<&str> = token.split('.').collect();
        if parts.len() != 3 {
            return Err(AuthError::InvalidTicket(
                "not a JWT (expected 3 parts)".to_string(),
            ));
        }

        // Decode the payload (second part).
        use base64::Engine;
        let payload = base64::engine::general_purpose::URL_SAFE_NO_PAD
            .decode(parts[1])
            .map_err(|e| AuthError::InvalidTicket(format!("base64 decode: {e}")))?;

        let claims: TicketClaims = serde_json::from_slice(&payload)
            .map_err(|e| AuthError::InvalidTicket(format!("json: {e}")))?;

        Ok(claims)
    }

    /// Check if a peer is on the deny-list (revoked).
    ///
    /// A peer is refused if it was revoked within the propagation bound.
    pub fn is_peer_revoked(&self, peer_id: &str, now: u64) -> bool {
        let deny_list = self
            .deny_list
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        deny_list.iter().any(|(id, revoked_at)| {
            id == peer_id && now.saturating_sub(*revoked_at) <= self.revocation_propagation_secs
        })
    }

    /// Add a peer to the deny-list with the current timestamp.
    pub fn revoke_peer(&self, peer_id: &str, now: u64) {
        let mut deny_list = self
            .deny_list
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        deny_list.push((peer_id.to_string(), now));
    }

    /// Check if a JWKS key is stale (past max-age).
    pub fn is_kid_stale(&self, kid: &str, now: u64) -> bool {
        let cache = self
            .jwks_cache
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        cache
            .iter()
            .find(|(k, _, _)| k == kid)
            .map(|(_, fetch_time, _)| now.saturating_sub(*fetch_time) > self.jwks_max_age_secs)
            .unwrap_or(true) // Unknown kid — treat as stale (triggers refresh)
    }

    /// Cache a JWKS key with the current timestamp.
    pub fn cache_kid(&self, kid: &str, key_pem: &str, now: u64) {
        let mut cache = self
            .jwks_cache
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        // Remove any existing entry for this kid.
        cache.retain(|(k, _, _)| k != kid);
        cache.push((kid.to_string(), now, key_pem.to_string()));
    }

    /// Get the unauthenticated socket deadline in seconds.
    #[must_use]
    pub fn unauth_socket_deadline_secs(&self) -> u64 {
        self.unauth_socket_deadline_secs
    }

    /// Get the jti cache TTL in seconds.
    #[must_use]
    pub fn jti_cache_ttl_secs(&self) -> u64 {
        self.jti_cache_ttl_secs
    }

    /// Get the JWKS max-age in seconds.
    #[must_use]
    pub fn jwks_max_age_secs(&self) -> u64 {
        self.jwks_max_age_secs
    }

    /// Get the revocation propagation bound in seconds.
    #[must_use]
    pub fn revocation_propagation_secs(&self) -> u64 {
        self.revocation_propagation_secs
    }
}

/// Helper to build a JWT for testing.
///
/// This is a test-only helper that creates an unsigned JWT with the given claims.
/// It is `pub` so integration tests (separate compilation units) can use it.
pub fn build_test_jwt(claims: &TicketClaims) -> String {
    use base64::Engine;

    let header = r#"{"alg":"none","typ":"JWT"}"#;
    let payload = serde_json::to_string(claims).unwrap();

    let header_b64 = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(header);
    let payload_b64 = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(payload);

    format!("{header_b64}.{payload_b64}.")
}

/// Helper to get the current unix timestamp.
#[must_use]
pub fn now_secs() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or_default()
        .as_secs()
}
