//! TURN credential minting at room join (TKT-207c AC9, AC10, AC11).
//!
//! Implements ADR-022 D5: per-session HMAC credentials with the grammar
//! `<expiry-unix>:<tenant-id>:<room-id>:<peer-id>:<room-jwt-jti>` and
//! `base64(HMAC-<alg>(static-auth-secret, username))`.
//!
//! The mint arithmetic is `expiry = now + TTL − skew` (TKT-207a's recorded
//! values, read at run time). The algorithm is read from TKT-07a's
//! `TURN-LIFECYCLE(username)` row. The secret is zeroized after use.

use hmac::{Hmac, Mac};
use sha1::Sha1;
use zeroize::Zeroize;

use super::debug_cause::{debug_cause, startup_debug_enabled};
use crate::rtc::signaling::SignalingConfig;

type HmacSha1 = Hmac<Sha1>;

/// A minted TURN credential returned on the signaling plane.
#[derive(Debug, Clone)]
pub struct TurnCredential {
    /// The TURN username (grammar: `<expiry>:<tenant>:<room>:<peer>:<jti>`).
    pub username: String,
    /// The TURN shared-secret HMAC (`base64(HMAC-<alg>(secret, username))`).
    pub shared_secret: String,
    /// The TTL in seconds.
    pub ttl_seconds: u64,
    /// The expiry unix timestamp.
    pub expiry: u64,
}

/// Errors from TURN minting.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum TurnMinterError {
    /// The algorithm is not supported.
    UnsupportedAlg(String),
    /// The secret is empty.
    EmptySecret,
}

impl std::fmt::Display for TurnMinterError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::UnsupportedAlg(alg) => write!(f, "unsupported algorithm: {alg}"),
            Self::EmptySecret => write!(f, "empty secret"),
        }
    }
}

impl std::error::Error for TurnMinterError {}

/// Mints TURN credentials at room join.
pub struct TurnMinter {
    config: SignalingConfig,
}

impl std::fmt::Debug for TurnMinter {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("TurnMinter")
            .field("turn_ttl_secs", &self.config.turn_ttl_secs)
            .field("turn_skew_secs", &self.config.turn_skew_secs)
            .field("turn_alg", &self.config.turn_alg)
            .field("turn_realm", &self.config.turn_realm)
            .finish_non_exhaustive()
    }
}

impl TurnMinter {
    /// Create a new TURN minter from the signaling config.
    #[must_use]
    pub fn new(config: SignalingConfig) -> Self {
        Self { config }
    }

    /// Mint a TURN credential for a room join.
    ///
    /// The username grammar is `<expiry>:<tenant>:<room>:<peer>:<jti>`.
    /// The expiry is `now + TTL − skew`. The shared_secret is
    /// `base64(HMAC-<alg>(secret, username))`. The secret is zeroized
    /// after use.
    pub fn mint(
        &self,
        tenant_id: &str,
        room_id: &str,
        peer_id: &str,
        jti: &str,
        now: u64,
    ) -> Result<TurnCredential, TurnMinterError> {
        if self.config.turn_secret.is_empty() {
            let err = TurnMinterError::EmptySecret;
            debug_cause("turn_mint", &err, startup_debug_enabled());
            return Err(err);
        }

        let expiry = now + self.config.turn_ttl_secs - self.config.turn_skew_secs;
        let username = format!("{expiry}:{tenant_id}:{room_id}:{peer_id}:{jti}");

        let shared_secret = self.compute_shared_secret(&username)?;

        Ok(TurnCredential {
            username,
            shared_secret,
            ttl_seconds: self.config.turn_ttl_secs,
            expiry,
        })
    }

    /// Compute the TURN shared_secret: `base64(HMAC-<alg>(secret, username))`.
    fn compute_shared_secret(&self, username: &str) -> Result<String, TurnMinterError> {
        use base64::Engine;
        let mut secret = self.config.turn_secret.clone();

        let debug_enabled = startup_debug_enabled();
        let unsupported_alg = |alg: &str| {
            let err = TurnMinterError::UnsupportedAlg(alg.to_string());
            debug_cause("turn_mint", &err, debug_enabled);
            err
        };
        let result = match self.config.turn_alg.as_str() {
            "hmac-sha1" => {
                let mut mac = HmacSha1::new_from_slice(secret.as_bytes())
                    .map_err(|_| unsupported_alg("hmac-sha1"))?;
                mac.update(username.as_bytes());
                let tag = mac.finalize().into_bytes();
                base64::engine::general_purpose::STANDARD.encode(tag)
            }
            "hmac-sha256" => {
                use hmac::Hmac;
                use sha2::Sha256;
                type HmacSha256 = Hmac<Sha256>;
                let mut mac = HmacSha256::new_from_slice(secret.as_bytes())
                    .map_err(|_| unsupported_alg("hmac-sha256"))?;
                mac.update(username.as_bytes());
                let tag = mac.finalize().into_bytes();
                base64::engine::general_purpose::STANDARD.encode(tag)
            }
            other => return Err(unsupported_alg(other)),
        };

        secret.zeroize();
        Ok(result)
    }

    /// Get the configured algorithm.
    #[must_use]
    pub fn algorithm(&self) -> &str {
        &self.config.turn_alg
    }

    /// Get the configured TTL.
    #[must_use]
    pub fn ttl_secs(&self) -> u64 {
        self.config.turn_ttl_secs
    }

    /// Get the configured skew.
    #[must_use]
    pub fn skew_secs(&self) -> u64 {
        self.config.turn_skew_secs
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn mint_produces_correct_username_grammar() {
        let config = SignalingConfig {
            turn_ttl_secs: 600,
            turn_skew_secs: 60,
            turn_alg: "hmac-sha1".to_string(),
            turn_secret: "test-secret".to_string(),
            turn_realm: "example.com".to_string(),
            ..SignalingConfig::default()
        };
        let minter = TurnMinter::new(config);
        let cred = minter
            .mint("tenant1", "room1", "peer1", "jti1", 1000)
            .unwrap();

        // Username grammar: <expiry>:<tenant>:<room>:<peer>:<jti>
        let parts: Vec<&str> = cred.username.split(':').collect();
        assert_eq!(parts.len(), 5);
        assert_eq!(parts[0], "1540"); // 1000 + 600 - 60
        assert_eq!(parts[1], "tenant1");
        assert_eq!(parts[2], "room1");
        assert_eq!(parts[3], "peer1");
        assert_eq!(parts[4], "jti1");
    }

    #[test]
    fn mint_computes_correct_hmac() {
        let config = SignalingConfig {
            turn_ttl_secs: 600,
            turn_skew_secs: 60,
            turn_alg: "hmac-sha1".to_string(),
            turn_secret: "test-secret".to_string(),
            turn_realm: "example.com".to_string(),
            ..SignalingConfig::default()
        };
        let minter = TurnMinter::new(config);
        let cred = minter
            .mint("tenant1", "room1", "peer1", "jti1", 1000)
            .unwrap();

        // Verify the shared_secret is base64(HMAC-SHA1(secret, username))
        use base64::Engine;
        let expected = {
            let mut mac = HmacSha1::new_from_slice(b"test-secret").unwrap();
            mac.update(cred.username.as_bytes());
            base64::engine::general_purpose::STANDARD.encode(mac.finalize().into_bytes())
        };
        assert_eq!(cred.shared_secret, expected);
    }

    #[test]
    fn empty_secret_is_refused() {
        let config = SignalingConfig {
            turn_secret: String::new(),
            ..SignalingConfig::default()
        };
        let minter = TurnMinter::new(config);
        assert!(minter.mint("t", "r", "p", "j", 0).is_err());
    }
}
