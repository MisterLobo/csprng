//! Primitive length pins (TKT-181 P1, TKT-249a extraction).
//! All values are byte lengths for the pinned constructions.

/// AES-256-GCM: 32-byte key.
pub const CRYPTO_KEY_LEN: usize = 32;
/// AES-256-GCM: 12-byte nonce / 96-bit (TKT-181 P1).
pub const CRYPTO_NONCE_LEN: usize = 12;
/// AES-256-GCM: 16-byte authentication tag (TKT-181 P1).
pub const CRYPTO_TAG_LEN: usize = 16;
/// Ed25519 seed length (RFC 8032 §5.1.5).
pub const ED25519_SEED_LEN: usize = 32;
/// Ed25519 public key length.
pub const ED25519_PUBLIC_LEN: usize = 32;
/// Ed25519 signature length.
pub const ED25519_SIG_LEN: usize = 64;
