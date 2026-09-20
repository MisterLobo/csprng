//! Short-lived assertion issuance (TKT-070 Phase 2 spike).
//!
//! On successful PAKE verification (`crate::auth::opaque`), the Signal
//! runtime issues a short-lived assertion that the Gateway forwards to Core.
//! This is NOT a JWT and NOT a claim envelope: it carries only the stable
//! opaque `sub` plus exchange metadata (`iss`, `aud`, `exp`, single-use
//! `jti`). Tenancy and roles are derived server-side at Core mint time from
//! the validated `sub` (Repair R3) — never copied from here, never defaulted.
//!
//! Envelope (bytes-native, per the ADR-017 bytes-envelope direction):
//! `u32 BE payload length || JSON payload || 32-byte HMAC-SHA256 tag` over
//! the payload, keyed by the process-held Transit-fetched secret (TKT-138). `jti` single-use is
//! enforced with TTL-pruned tracking, so replays are rejected within the
//! assertion window. Every denial maps to [`TokenError::Invalid`]
//! ("Assertion invalid"): no enumeration oracle.

use std::collections::HashMap;
use std::fmt;
use std::time::{SystemTime, UNIX_EPOCH};

use hmac::{Hmac, Mac};
use serde::{Deserialize, Serialize};
use sha2::Sha256;
use zeroize::Zeroizing;

/// Issuer value for Signal assertions. Distinct from the Core JWT issuer by
/// construction (ADR-017 §3: Signal assertions and Core JWTs are never
/// confusable).
pub const ASSERTION_ISSUER: &str = "csprng-signal";
/// Audience value: assertions are minted for Core validation only.
pub const ASSERTION_AUDIENCE: &str = "csprng-core";
/// Short lifetime in seconds (spike value; final lifetimes OPEN per ADR-017
/// §3 and owned by the measurement rule, not this constant).
pub const ASSERTION_TTL_SECS: u64 = 300;
/// Envelope version byte.
const ENVELOPE_VERSION: u8 = 1;
/// HMAC-SHA256 tag length in bytes.
const TAG_LEN: usize = 32;

type HmacSha256 = Hmac<Sha256>;

/// Sole error for this module: every denial (tampered, expired, replayed,
/// wrong audience/issuer, malformed) maps here.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum TokenError {
    Invalid,
}

impl fmt::Display for TokenError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            TokenError::Invalid => write!(f, "Assertion invalid"),
        }
    }
}

impl std::error::Error for TokenError {}

#[derive(Serialize, Deserialize)]
struct AssertionBody {
    v: u8,
    sub: String,
    iss: String,
    aud: String,
    iat: u64,
    exp: u64,
    jti: [u8; 16],
}

/// Current Unix time in seconds (extracted for testability; callers pass
/// explicit timestamps in tests).
pub fn now_secs() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0)
}

/// Process-held assertion issuer (TKT-138).
///
/// Holds the HMAC secret (exported once from OpenBao Transit, then held for
/// the process lifetime; zeroized on drop) and the `jti` single-use set.
/// Nothing persists: restart drops the held key and invalidates outstanding
/// assertions (persistent issuance state out of scope).
pub struct AssertionIssuer {
    key: Zeroizing<[u8; 32]>,
    seen: HashMap<[u8; 16], u64>,
}

impl AssertionIssuer {
    /// Generate a fresh issuer with a random per-boot secret.
    pub fn generate() -> Self {
        let mut key = Zeroizing::new([0u8; 32]);
        rand::RngCore::fill_bytes(&mut rand::rngs::OsRng, key.as_mut());
        Self {
            key,
            seen: HashMap::new(),
        }
    }

    /// Construct an issuer from a raw key string (base64 or hex encoded
    /// 32-byte key). Pure function — no env vars, no unsafe. Returns `None`
    /// when the value cannot be decoded to exactly 32 bytes (fail-closed:
    /// callers deny issuance; no silent fallback key is ever minted here).
    pub fn from_key_str(raw: &str) -> Option<Self> {
        let trimmed = raw.trim();
        // Try base64 first (standard alphabet, with padding), then hex —
        // but each attempt must yield EXACTLY 32 bytes, else fall through.
        // A 128-hex-char key is itself valid base64 alphabet (decoding to
        // 96 bytes), so a bare `or_else` on decode success would accept the
        // base64 mis-decode and shadow hex entirely; the old silent
        // `generate()` fallback masked this vacuity (the old hex test
        // passed via the fallback, never via the hex path).
        let engine = base64::engine::general_purpose::GeneralPurpose::new(
            &base64::alphabet::STANDARD,
            base64::engine::general_purpose::PAD,
        );
        let decoded = base64::Engine::decode(&engine, trimmed.as_bytes())
            .ok()
            .filter(|bytes| bytes.len() == 32)
            .or_else(|| hex::decode(trimmed).ok().filter(|bytes| bytes.len() == 32));
        decoded.map(|bytes| {
            let mut key = [0u8; 32];
            key.copy_from_slice(&bytes);
            Self {
                key: Zeroizing::new(key),
                seen: HashMap::new(),
            }
        })
    }

    fn tag(&self, payload: &[u8]) -> Vec<u8> {
        let mut mac =
            HmacSha256::new_from_slice(self.key.as_ref()).expect("HMAC accepts any key length");
        mac.update(payload);
        mac.finalize().into_bytes().to_vec()
    }

    /// Issue an assertion for `sub` valid for [`ASSERTION_TTL_SECS`].
    /// Empty `sub` is rejected fail-closed.
    pub fn issue(&mut self, sub: &str, now: u64) -> Result<Vec<u8>, TokenError> {
        if sub.is_empty() || sub.len() > 256 {
            return Err(TokenError::Invalid);
        }
        let mut jti = [0u8; 16];
        rand::RngCore::fill_bytes(&mut rand::rngs::OsRng, &mut jti);
        let body = AssertionBody {
            v: ENVELOPE_VERSION,
            sub: sub.to_string(),
            iss: ASSERTION_ISSUER.to_string(),
            aud: ASSERTION_AUDIENCE.to_string(),
            iat: now,
            exp: now.saturating_add(ASSERTION_TTL_SECS),
            jti,
        };
        let payload = serde_json::to_vec(&body).map_err(|_| TokenError::Invalid)?;
        let tag = self.tag(&payload);
        let mut out = Vec::with_capacity(4 + payload.len() + TAG_LEN);
        out.extend_from_slice(&(payload.len() as u32).to_be_bytes());
        out.extend_from_slice(&payload);
        out.extend_from_slice(&tag);
        Ok(out)
    }

    /// Verify an assertion: envelope shape, MAC (constant-time), version,
    /// issuer/audience, lifetime, and `jti` single-use. Returns the `sub` on
    /// success. Successful verification consumes the `jti`.
    ///
    /// No in-repo production caller by design: verification of issued
    /// assertions happens at the Core exchange boundary (Core-backlog), not
    /// in Signal. Retained as the tested handoff contract, not gated
    /// `#[cfg(test)]`, so the envelope's verify path cannot rot unnoticed.
    #[allow(dead_code)]
    pub fn verify(&mut self, bytes: &[u8], now: u64) -> Result<String, TokenError> {
        let payload = self.check_envelope(bytes)?;
        let body: AssertionBody =
            serde_json::from_slice(payload).map_err(|_| TokenError::Invalid)?;
        if body.v != ENVELOPE_VERSION
            || body.iss != ASSERTION_ISSUER
            || body.aud != ASSERTION_AUDIENCE
        {
            return Err(TokenError::Invalid);
        }
        if body.sub.is_empty() || body.sub.len() > 256 {
            return Err(TokenError::Invalid);
        }
        if body.iat > now || now >= body.exp {
            return Err(TokenError::Invalid);
        }
        self.prune(now);
        if self.seen.contains_key(&body.jti) {
            return Err(TokenError::Invalid);
        }
        self.seen.insert(body.jti, body.exp);
        Ok(body.sub)
    }

    fn check_envelope<'a>(&self, bytes: &'a [u8]) -> Result<&'a [u8], TokenError> {
        if bytes.len() < 4 + TAG_LEN {
            return Err(TokenError::Invalid);
        }
        let len = u32::from_be_bytes([bytes[0], bytes[1], bytes[2], bytes[3]]) as usize;
        if bytes.len() != 4 + len + TAG_LEN {
            return Err(TokenError::Invalid);
        }
        let payload = &bytes[4..4 + len];
        let tag = &bytes[4 + len..];
        let mut mac =
            HmacSha256::new_from_slice(self.key.as_ref()).expect("HMAC accepts any key length");
        mac.update(payload);
        mac.verify_slice(tag).map_err(|_| TokenError::Invalid)?;
        Ok(payload)
    }

    /// Drop `jti` entries whose assertions have expired (entries live at
    /// most one assertion lifetime: the TTL bound is structural).
    fn prune(&mut self, now: u64) {
        self.seen.retain(|_, exp| *exp > now);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn issue_verify_round_trip_returns_sub() {
        let mut issuer = AssertionIssuer::generate();
        let now = 1_700_000_000;
        let bytes = issuer.issue("sub_01HX7", now).unwrap();
        let sub = issuer.verify(&bytes, now + 60).unwrap();
        assert_eq!(sub, "sub_01HX7");
    }

    #[test]
    fn tampered_expired_and_reused_assertions_rejected_generically() {
        let mut issuer = AssertionIssuer::generate();
        let now = 1_700_000_000;
        let expected = "Assertion invalid";

        let mut bytes = issuer.issue("sub_tamper", now).unwrap();
        let last = bytes.len() - 1;
        bytes[last] ^= 0x01;
        assert_eq!(
            issuer.verify(&bytes, now + 1).unwrap_err().to_string(),
            expected
        );

        let bytes = issuer.issue("sub_exp", now).unwrap();
        assert_eq!(
            issuer
                .verify(&bytes, now + ASSERTION_TTL_SECS + 1)
                .unwrap_err()
                .to_string(),
            expected
        );

        let bytes = issuer.issue("sub_reuse", now).unwrap();
        issuer.verify(&bytes, now + 1).unwrap();
        assert_eq!(
            issuer.verify(&bytes, now + 2).unwrap_err().to_string(),
            expected
        );

        assert_eq!(
            issuer.verify(b"too short", now).unwrap_err().to_string(),
            expected
        );
        assert_eq!(issuer.issue("", now).unwrap_err().to_string(), expected);
    }

    #[test]
    fn signal_issuer_distinct_from_core_authority() {
        // ADR-017 §3: distinct Signal vs Core `iss` values so assertions and
        // Core JWTs are never confusable. Core mints as `csprng-core`
        // (audience here); Signal asserts as `csprng-signal`.
        assert_ne!(ASSERTION_ISSUER, ASSERTION_AUDIENCE);
        assert_eq!(ASSERTION_ISSUER, "csprng-signal");
        assert_eq!(ASSERTION_AUDIENCE, "csprng-core");
    }

    #[test]
    fn expired_jtis_pruned_within_ttl_bound() {
        let mut issuer = AssertionIssuer::generate();
        let now = 1_700_000_000;
        let bytes = issuer.issue("sub_prune", now).unwrap();
        issuer.verify(&bytes, now + 1).unwrap();
        assert_eq!(issuer.seen.len(), 1);
        // A later issuance triggers pruning of the expired entry.
        let bytes = issuer
            .issue("sub_prune2", now + ASSERTION_TTL_SECS + 10)
            .unwrap();
        issuer
            .verify(&bytes, now + ASSERTION_TTL_SECS + 11)
            .unwrap();
        assert_eq!(issuer.seen.len(), 1);
    }

    // --- from_key_str() tests ---
    // Pure-function tests: no env vars, no unsafe, no shared state.

    /// A known 32-byte key (hex-encoded) for deterministic tests.
    const KNOWN_KEY_HEX: &str =
        "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
    /// The same key, base64-encoded (standard, with padding).
    const KNOWN_KEY_B64: &str = "ASNFZ4mrze8BI0VniavN7wEjRWeJq83vASNFZ4mrze8=";

    #[test]
    fn from_key_str_hex_key_produces_deterministic_issuer() {
        let mut issuer = AssertionIssuer::from_key_str(KNOWN_KEY_HEX).expect("known hex key gates");
        let now = 1_700_000_000;
        let bytes = issuer.issue("sub_hex", now).unwrap();
        let sub = issuer.verify(&bytes, now + 60).unwrap();
        assert_eq!(sub, "sub_hex");
    }

    #[test]
    fn from_key_str_base64_key_produces_deterministic_issuer() {
        let mut issuer =
            AssertionIssuer::from_key_str(KNOWN_KEY_B64).expect("known base64 key gates");
        let now = 1_700_000_000;
        let bytes = issuer.issue("sub_b64", now).unwrap();
        let sub = issuer.verify(&bytes, now + 60).unwrap();
        assert_eq!(sub, "sub_b64");
    }

    #[test]
    fn from_key_str_hex_and_base64_vectors_agree_on_key() {
        // Same logical 32 bytes via both encodings: cross-verify (each
        // issuer verifies the other's assertion) so the gate is pinned to
        // decode the identical key, not merely accept both shapes.
        let now = 1_700_000_000;
        let mut from_hex =
            AssertionIssuer::from_key_str(KNOWN_KEY_HEX).expect("known hex key gates");
        let mut from_b64 =
            AssertionIssuer::from_key_str(KNOWN_KEY_B64).expect("known base64 key gates");
        let bytes = from_hex.issue("sub_agree", now).unwrap();
        assert_eq!(from_b64.verify(&bytes, now + 60).unwrap(), "sub_agree");
    }

    #[test]
    fn from_key_str_invalid_value_denies() {
        // Not valid base64 or hex, and wrong length: fail-closed, no issuer.
        assert!(AssertionIssuer::from_key_str("not-a-valid-key").is_none());
    }

    #[test]
    fn from_key_str_wrong_length_denies() {
        // Valid hex but only 16 bytes (32 hex chars), not 32 bytes.
        assert!(AssertionIssuer::from_key_str("0123456789abcdef").is_none());
    }

    #[test]
    fn from_key_str_empty_denies() {
        assert!(AssertionIssuer::from_key_str("").is_none());
    }
}
