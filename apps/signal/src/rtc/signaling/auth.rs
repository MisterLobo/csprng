//! Join-ticket validation and auth provenance (TKT-207c AC2, AC3, AC14–AC16).
//!
//! The join ticket is a single-use JWT bound to `(tenant, room, peer)` with
//! a unique `jti`. Validation is purely local — no per-connect Core round-trip
//! (ADR-022:147). The consumed-`jti` cache uses atomic SET NX with a TTL
//! ≥ ticket_max_ttl + skew_allowance (AC3).

use std::collections::HashSet;
use std::sync::Mutex;
use std::time::{SystemTime, UNIX_EPOCH};

use hmac::{Hmac, Mac};
use serde::{Deserialize, Serialize};
use sha2::Sha256;

type HmacSha256 = Hmac<Sha256>;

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

/// The JWT header fields the validator reads.
#[derive(Debug, Clone, Deserialize)]
struct JwtHeader {
    /// The signing algorithm — only `HS256` is accepted.
    alg: String,
    /// The JWKS key id — resolved against the cached JWKS.
    kid: Option<String>,
}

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
    ///
    /// **Fail-closed contract (TKT-207c hardening):** every check that
    /// cannot complete is a refusal, never an admission. The signature is
    /// verified (an empty signature segment — the `alg: none` shape — is
    /// refused before anything else), the deny-list is consulted for the
    /// ticket's subject, and the header `kid` must resolve to a non-stale
    /// cached JWKS key (an unknown `kid` is treated as stale, so an
    /// unrefreshed key refuses the connect until the refresh lands).
    pub fn validate_ticket(&self, ticket_jwt: &str, now: u64) -> Result<TicketClaims, AuthError> {
        // Structural check first: a JWT is three segments and the third
        // (the signature) must be present. An empty third segment is the
        // `alg: none` forgery shape — refused before any claim is read.
        let parts: Vec<&str> = ticket_jwt.split('.').collect();
        if parts.len() != 3 {
            return Err(AuthError::InvalidTicket(
                "not a JWT (expected 3 parts)".to_string(),
            ));
        }
        if parts[2].is_empty() {
            return Err(AuthError::InvalidTicket(
                "empty signature segment".to_string(),
            ));
        }

        // Parse the header and accept HS256 or the new asymmetric alg.
        let header = Self::parse_header(parts[0])?;
        if !["HS256", "RS256", "ES256", "PS256"]
            .iter()
            .any(|a| *a == header.alg.as_str())
        {
            return Err(AuthError::InvalidTicket(format!(
                "unsupported alg: {}",
                header.alg
            )));
        }

        // Kid freshness: an unknown kid is stale (`is_kid_stale`'s
        // `unwrap_or(true)` default), so a connect carrying a kid the
        // JWKS refresh has not yet served is refused — the refresh must
        // land (and the refreshed key must verify) before validation
        // proceeds.
        let kid = header
            .kid
            .ok_or_else(|| AuthError::InvalidTicket("missing kid".to_string()))?;
        if self.is_kid_stale(&kid, now) {
            return Err(AuthError::StaleKid);
        }

        // Signature: asymmetric or HS256 over `header.payload` with the cached
        // JWKS key, compared in constant time.
        self.verify_signature(&header.alg, &kid, parts[0], parts[1], parts[2])?;

        // Parse the claims (payload).
        let claims = Self::parse_claims(parts[1])?;

        // Deny-list: a revoked peer is refused within the propagation
        // bound.
        if self.is_peer_revoked(&claims.sub, now) {
            return Err(AuthError::RevokedPeer);
        }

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

    /// Parse the JWT header (first segment).
    fn parse_header(header_b64: &str) -> Result<JwtHeader, AuthError> {
        use base64::Engine;
        let header_json = base64::engine::general_purpose::URL_SAFE_NO_PAD
            .decode(header_b64)
            .map_err(|e| AuthError::InvalidTicket(format!("base64 decode: {e}")))?;

        serde_json::from_slice(&header_json)
            .map_err(|e| AuthError::InvalidTicket(format!("json: {e}")))
    }

    /// Parse the JWT claims (second segment).
    fn parse_claims(payload_b64: &str) -> Result<TicketClaims, AuthError> {
        use base64::Engine;
        let payload = base64::engine::general_purpose::URL_SAFE_NO_PAD
            .decode(payload_b64)
            .map_err(|e| AuthError::InvalidTicket(format!("base64 decode: {e}")))?;

        serde_json::from_slice(&payload).map_err(|e| AuthError::InvalidTicket(format!("json: {e}")))
    }

    /// Verify the signature over `header_b64.payload_b64` against
    /// the cached JWKS key for `kid`.
    ///
    /// The algorithm is dispatched from the header's `alg` field.
    /// Supported: HS256 (HMAC-SHA256), RS256 (RSA-PKCS1v15+SHA256),
    /// ES256 (ECDSA P-256+SHA256), PS256 (RSA-PSS+SHA256).
    ///
    /// The comparison is constant-time for HMAC (`Mac::verify_slice`).
    /// RSA/ECDSA verification uses constant-time operations from
    /// the underlying crypto libraries. A key that is not in the cache
    /// fails closed here even though the kid was already passed through
    /// [`is_kid_stale`](Self::is_kid_stale) — the staleness gate is the
    /// refresh trigger, this is the proof.
    fn verify_signature(
        &self,
        alg: &str,
        kid: &str,
        header_b64: &str,
        payload_b64: &str,
        sig_b64: &str,
    ) -> Result<(), AuthError> {
        use base64::Engine;
        // `rsa` re-exports `pkcs8` (`rsa::pkcs8`); the trait covers BOTH the
        // RSA SPKI parse and the ECDSA SPKI parse (single pkcs8 0.10 crate
        // version is unified across rsa/p256/ecdsa in the lockfile).
        use ecdsa::{VerifyingKey, signature::Verifier};
        use p256::NistP256;
        use rsa::{Pss, RsaPublicKey, pkcs1v15, pkcs8::DecodePublicKey};

        let key_pem = self
            .jwks_key_for(kid)
            .ok_or_else(|| AuthError::InvalidTicket("unknown kid".to_string()))?;
        let sig = base64::engine::general_purpose::URL_SAFE_NO_PAD
            .decode(sig_b64)
            .map_err(|e| AuthError::InvalidTicket(format!("base64 decode: {e}")))?;

        let signing_input = format!("{header_b64}.{payload_b64}");
        let signing_input_bytes = signing_input.as_bytes();

        match alg {
            "HS256" => {
                let mut mac = Hmac::<Sha256>::new_from_slice(key_pem.as_bytes())
                    .map_err(|e| AuthError::InvalidTicket(format!("hmac key: {e}")))?;
                mac.update(signing_input_bytes);
                mac.verify_slice(&sig).map_err(|_| {
                    AuthError::InvalidTicket("signature verification failed".to_string())
                })
            }
            "RS256" => {
                // The cached key is OpenBao Transit's `public_key` PEM —
                // SPKI ("PUBLIC KEY", MarshalPKIXPublicKey), never PKCS#1 —
                // so parse with the SPKI decoder.
                let key = RsaPublicKey::from_public_key_pem(&key_pem)
                    .map_err(|e| AuthError::InvalidTicket(format!("rsa key parse: {e}")))?;
                let pad = pkcs1v15::Pkcs1v15Sign::new::<Sha256>();
                key.verify(pad, signing_input_bytes, &sig).map_err(|_| {
                    AuthError::InvalidTicket("signature verification failed".to_string())
                })
            }
            "PS256" => {
                // Same SPKI shape as RS256 — see the branch comment above.
                let key = RsaPublicKey::from_public_key_pem(&key_pem)
                    .map_err(|e| AuthError::InvalidTicket(format!("rsa key parse: {e}")))?;
                let pad = Pss::new::<Sha256>();
                key.verify(pad, signing_input_bytes, &sig).map_err(|_| {
                    AuthError::InvalidTicket("signature verification failed".to_string())
                })
            }
            "ES256" => {
                // Parse PEM manually using pem crate, then use from_public_key_der
                let der = {
                    let pem = pem::parse(&key_pem)
                        .map_err(|e| AuthError::InvalidTicket(format!("pem parse: {e}")))?;
                    if pem.tag() != "PUBLIC KEY" {
                        return Err(AuthError::InvalidTicket("not a public key".to_string()));
                    }
                    pem.contents().to_vec()
                };
                let key = VerifyingKey::<NistP256>::from_public_key_der(&der)
                    .map_err(|e| AuthError::InvalidTicket(format!("ecdsa key construct: {e}")))?;
                let sig = ecdsa::Signature::from_der(&sig)
                    .map_err(|e| AuthError::InvalidTicket(format!("ecdsa sig parse: {e}")))?;
                key.verify(signing_input_bytes, &sig).map_err(|_| {
                    AuthError::InvalidTicket("signature verification failed".to_string())
                })
            }
            _ => Err(AuthError::InvalidTicket(format!("unsupported alg: {alg}"))),
        }
    }

    /// Get the cached JWKS key material for `kid`, if present.
    fn jwks_key_for(&self, kid: &str) -> Option<String> {
        let cache = self
            .jwks_cache
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        cache
            .iter()
            .find(|(k, _, _)| k == kid)
            .map(|(_, _, key)| key.clone())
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

/// The JWKS `kid` used by the hermetic test tokens.
///
/// Tests seed it into the validator's JWKS cache with
/// [`seed_test_jwks`] before validating; a token carrying this kid
/// against an unseeded (or stale) cache is refused, which is exactly
/// the fail-closed path the bars exercise.
pub const TEST_JWT_KID: &str = "test-jwks-kid-1";

/// The HMAC-SHA256 key [`build_test_jwt`] signs with — hermetic test
/// material only, never a production secret.
pub const TEST_JWT_KEY: &str = "hermetic-test-ticket-signing-key";

/// Seed the hermetic test JWKS key into the validator's cache.
///
/// The production path fetches the JWKS and caches keys via
/// [`TicketValidator::cache_kid`]; tests do the same with the shared
/// test key so [`build_test_jwt`] tokens verify.
pub fn seed_test_jwks(validator: &TicketValidator, now: u64) {
    validator.cache_kid(TEST_JWT_KID, TEST_JWT_KEY, now);
}

/// The JWKS `kid` for the asymmetric core-jwt public key (TKT-289b).
pub const CORE_JWT_KID: &str = "core-jwt";

/// Cache the core-jwt SPKI public key (read from Valkey `core:pubkey`)
/// into the validator's JWKS cache under `core-jwt` (and its HS256-era
/// alias `phase1-hs256`), so `is_kid_stale` returns false for the
/// asymmetric kid. Keeps the existing HS256 test path intact.
pub fn seed_core_jwt_jwks(validator: &TicketValidator, pem: &str, now: u64) {
    validator.cache_kid(CORE_JWT_KID, pem, now);
    validator.cache_kid("phase1-hs256", pem, now);
}

/// Deterministic test seam for the periodic dev-mint re-stamp (TKT-207i).
///
/// The spawned periodic re-stamp task (dev gate only) delegates every tick
/// to this function so tests advance the timestamp directly instead of
/// racing a real-time spawn. It refreshes the seeded test JWKS entry's
/// fetch timestamp through the existing [`TicketValidator::cache_kid`]
/// seam — entries are refreshed, never exempted — and the validator's
/// stale-kid refusal stays byte-identical: an entry left un-stamped past
/// `jwks_max_age_secs` is refused exactly as before, and so is an unknown
/// `kid`.
pub fn re_stamp_test_jwks(validator: &TicketValidator, now: u64) {
    seed_test_jwks(validator, now);
}

/// Generate the `jti` of a dev-gated `/mint` join ticket (TKT-207i).
///
/// The production generator, called by the mint handler: a fresh v4 UUID
/// per mint, `dev-`-prefixed — never time-derived, so two mints inside the
/// same wall-clock second can never collide into a replay refusal. It is
/// `pub` so integration tests reach the production path instead of
/// re-implementing the format (a test that generates its own `jti` stays
/// green when the production site regresses to a time-derived value).
#[must_use]
pub fn new_dev_mint_jti() -> String {
    format!("dev-{}", uuid::Uuid::new_v4())
}

/// Parse the `?room=` parameter of a dev `/mint` request (TKT-207i).
///
/// The production parser, called by the mint handler. Semantics, unchanged
/// from the handler's inline implementation: the raw query string is split
/// on `&`; the FIRST `room=` pair wins; an empty value is dropped (a bare
/// `room=` yields `None`); the value is the RAW form — no percent-decoding
/// (a room id is a plain ASCII identifier on this dev surface). `None` for
/// an absent parameter, an empty query string, or an empty value. Validity
/// of the resolved room (length, ASCII, control characters, path
/// separators) is NOT decided here — [`build_dev_mint_claims`] resolves
/// every non-conforming value back to `"dev-room"`.
#[must_use]
pub fn parse_room_param(raw_query: Option<&str>) -> Option<String> {
    raw_query
        .and_then(|q| {
            q.split('&')
                .find_map(|kv| kv.strip_prefix("room="))
                .filter(|v| !v.is_empty())
        })
        .map(str::to_owned)
}

/// Build the claims of a dev-gated `/mint` join ticket (TKT-207i).
///
/// Extracted from the private `mint_dev_ticket` handler so integration
/// tests reach the mint contract over the crate's `pub` API path. The
/// claims shape: `sub = "dev-peer"`, `tenant = "dev-tenant"`, `jti` as
/// supplied (the handler passes `dev-<uuid-v4>` — never time-derived), and
/// `aud` resolved from the requested room: a provided room binds exactly
/// when it is `<=64 bytes`, `ASCII only`, without control characters or
/// path separators (`'/'`) — everything else (including `None`) resolves
/// to the default `"dev-room"`. `iat = now`, `exp = now + 3600`.
pub fn build_dev_mint_claims(room: Option<&str>, now: u64, jti: &str) -> TicketClaims {
    let aud = match room.filter(|r| r.len() <= 64) {
        Some(r) if r.is_ascii() && !r.chars().any(char::is_control) && !r.contains('/') => {
            r.to_owned()
        }
        _ => "dev-room".to_owned(),
    };
    TicketClaims {
        sub: "dev-peer".to_owned(),
        aud,
        tenant: "dev-tenant".to_owned(),
        jti: jti.to_owned(),
        iat: now,
        exp: now + 3600,
    }
}

/// Helper to build a signed HS256 JWT for testing.
///
/// The token is signed over `header.payload` with [`TEST_JWT_KEY`] and
/// carries [`TEST_JWT_KID`], so it verifies against a validator seeded
/// via [`seed_test_jwks`]. It is `pub` so integration tests (separate
/// compilation units) can use it.
pub fn build_test_jwt(claims: &TicketClaims) -> String {
    use base64::Engine;

    let header = format!(r#"{{"alg":"HS256","typ":"JWT","kid":"{TEST_JWT_KID}"}}"#);
    let payload = serde_json::to_string(claims).unwrap();

    let header_b64 = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(header);
    let payload_b64 = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(payload);

    let signing_input = format!("{header_b64}.{payload_b64}");
    let mut mac =
        HmacSha256::new_from_slice(TEST_JWT_KEY.as_bytes()).expect("HMAC accepts any key length");
    mac.update(signing_input.as_bytes());
    let sig = mac.finalize().into_bytes();
    let sig_b64 = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(sig);

    format!("{signing_input}.{sig_b64}")
}

/// Helper to build an unsigned (`alg: none`) JWT for testing.
///
/// This is the forgery shape: a token with an empty signature segment
/// that no verifier may accept. Used by the fail-closed signature
/// tests; `pub` for the same reason as [`build_test_jwt`].
pub fn build_test_jwt_unsigned(claims: &TicketClaims) -> String {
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
