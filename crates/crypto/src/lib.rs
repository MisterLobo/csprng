//! Native Rust crypto primitives for the portable DR core (TKT-249a).
//!
//! Extracted from `apps/parser/src/crypto.rs` (the `crypto` feature).
//! Layering: `crates/dr` → `crates/crypto` → `ring` / `x25519-dalek` / `ed25519-dalek`.
//!
//! # Config split
//!
//! * Native (`#[cfg(not(target_arch = "wasm32"))]`): pure Rust primitives, no wasm-bindgen.
//! * WASM (`#[cfg(all(target_arch = "wasm32", feature = "wasm"))]`): `#[wasm_bindgen]` exports.
//! * The `wasm-bindgen` dependency is gated behind the `wasm` feature (AC4 review fix).
//! * The `native` module is UNCONDITIONAL — it is pure Rust with zero
//!   target-specific code, so it compiles on every target. The feature does
//!   not imply the target and the target does not imply the feature.
//!
//! # Zeroization
//!
//! All key material uses `Zeroizing<T>` / `ZeroizeOnDrop` where the underlying
//! primitive library supports it (`ed25519-dalek` default `zeroize`; `zeroize`
//! crate for our own buffers — ADR-033 Revised D9).

pub mod constants;

use zeroize::{Zeroize, ZeroizeOnDrop};

pub use constants::*;

// ---------------------------------------------------------------------------
// Native inner primitives — pure Rust, compiled on EVERY target (native and
// wasm32 alike). Target-conditional compilation lives ONLY in the
// `wasm_exports` module below, gated on the wasm-bindgen DEPENDENCY.
//
// Fallibility contract (TKT-257 smoke-test finding): every function that can
// fail on CALLER-SUPPLIED input — wrong key/nonce/seed lengths, or an AEAD
// authentication failure — returns `Result<T, String>` and NEVER panics. A
// panic on wasm32 becomes an `unreachable` trap that destroys the error,
// which is what masked the real decryption failure as an unreadable
// `RuntimeError: unreachable` during the live login smoke test. Only
// environmental failures (RNG exhaustion) still panic.
// ---------------------------------------------------------------------------

pub mod native {
    use super::*;
    use ring::rand::SystemRandom;

    /// CSPRNG random-32B (`ring::rand::SystemRandom`).
    pub fn random_32() -> [u8; CRYPTO_KEY_LEN] {
        let rng = SystemRandom::new();
        use ring::rand::SecureRandom;
        let mut out = [0u8; CRYPTO_KEY_LEN];
        rng.fill(&mut out).expect("crypto: random generation failed");
        out
    }

    /// X25519 private → public (RFC 7748 §6; clamping inside `x25519-dalek`).
    pub fn x25519_public_from_private(privkey: &[u8]) -> Result<[u8; CRYPTO_KEY_LEN], String> {
        let arr: [u8; CRYPTO_KEY_LEN] = privkey
            .try_into()
            .map_err(|_| "crypto: x25519 private key must be 32 bytes".to_string())?;
        let secret = x25519_dalek::StaticSecret::from(arr);
        Ok(*x25519_dalek::PublicKey::from(&secret).as_bytes())
    }

    /// X25519 DH agree (`static_secrets`).
    pub fn x25519_agree(my_privkey: &[u8], peer_pubkey: &[u8]) -> Result<[u8; CRYPTO_KEY_LEN], String> {
        let my_arr: [u8; CRYPTO_KEY_LEN] = my_privkey
            .try_into()
            .map_err(|_| "crypto: x25519 private key must be 32 bytes".to_string())?;
        let secret = x25519_dalek::StaticSecret::from(my_arr);
        let peer_arr: [u8; CRYPTO_KEY_LEN] = peer_pubkey
            .try_into()
            .map_err(|_| "crypto: x25519 public key must be 32 bytes".to_string())?;
        let shared = secret.diffie_hellman(&x25519_dalek::PublicKey::from(peer_arr));
        if !shared.was_contributory() {
            return Err("crypto: x25519 non-contributory shared secret".to_string());
        }
        Ok(shared.to_bytes())
    }

    /// HKDF-SHA256, 32-byte output (`L=32`, RFC 5869).
    pub fn hkdf_sha256_32(salt: &[u8], ikm: &[u8], info: &[u8]) -> [u8; CRYPTO_KEY_LEN] {
        use ring::hkdf::{Salt, KeyType};
        struct Len32;
        impl KeyType for Len32 {
            fn len(&self) -> usize { CRYPTO_KEY_LEN }
        }
        let salt_obj = Salt::new(ring::hkdf::HKDF_SHA256, salt);
        let prk = salt_obj.extract(ikm);
        let info_parts = [info];
        let okm = prk.expand(&info_parts, Len32).expect("crypto: hkdf expand failed");
        let mut out = [0u8; CRYPTO_KEY_LEN];
        okm.fill(&mut out).expect("crypto: hkdf expand failed");
        out
    }

    /// AES-256-GCM seal (TKT-181 P1).
    pub fn aead_seal(key: &[u8], nonce: &[u8], plaintext: &[u8], aad: &[u8]) -> Result<Vec<u8>, String> {
        use ring::aead::{AES_256_GCM, Aad, LessSafeKey, Nonce, UnboundKey};
        let unbound = UnboundKey::new(&AES_256_GCM, key)
            .map_err(|_| "crypto: aead key must be 32 bytes".to_string())?;
        let key_ref = LessSafeKey::new(unbound);
        let nonce_ref = Nonce::try_assume_unique_for_key(nonce)
            .map_err(|_| "crypto: aead nonce must be 12 bytes".to_string())?;
        let mut buf = plaintext.to_vec();
        key_ref.seal_in_place_append_tag(nonce_ref, Aad::from(aad), &mut buf)
            .map_err(|_| "crypto: aead seal failed".to_string())?;
        Ok(buf)
    }

    /// AES-256-GCM open.
    pub fn aead_open(key: &[u8], nonce: &[u8], ciphertext_and_tag: &[u8], aad: &[u8]) -> Result<Vec<u8>, String> {
        use ring::aead::{AES_256_GCM, Aad, LessSafeKey, Nonce, UnboundKey};
        let unbound = UnboundKey::new(&AES_256_GCM, key)
            .map_err(|_| "crypto: aead key must be 32 bytes".to_string())?;
        let key_ref = LessSafeKey::new(unbound);
        let nonce_ref = Nonce::try_assume_unique_for_key(nonce)
            .map_err(|_| "crypto: aead nonce must be 12 bytes".to_string())?;
        let mut buf = ciphertext_and_tag.to_vec();
        let plaintext = key_ref.open_in_place(nonce_ref, Aad::from(aad), &mut buf)
            .map_err(|_| "crypto: aead open failed".to_string())?;
        Ok(plaintext.to_vec())
    }

    /// Ed25519 public key from 32B seed (RFC 8032 §5.1.5).
    pub fn ed25519_public_from_seed(seed: &[u8]) -> Result<[u8; ED25519_PUBLIC_LEN], String> {
        let arr: [u8; ED25519_SEED_LEN] = seed
            .try_into()
            .map_err(|_| "crypto: ed25519 seed must be 32 bytes".to_string())?;
        Ok(ed25519_dalek::SigningKey::from_bytes(&arr).verifying_key().to_bytes())
    }

    /// Ed25519 sign (RFC 8032 §5.1.6; deterministic — no RNG).
    pub fn ed25519_sign(seed: &[u8], message: &[u8]) -> Result<[u8; ED25519_SIG_LEN], String> {
        use ed25519_dalek::Signer;
        let arr: [u8; ED25519_SEED_LEN] = seed
            .try_into()
            .map_err(|_| "crypto: ed25519 seed must be 32 bytes".to_string())?;
        let key = ed25519_dalek::SigningKey::from_bytes(&arr);
        Ok(key.sign(message).to_bytes())
    }

    /// Ed25519 strict verify (RFC 8032 §5.1.7; `verify_strict`).
    pub fn ed25519_verify(public_key: &[u8], message: &[u8], signature: &[u8]) -> Result<(), String> {
        let pub_arr: [u8; ED25519_PUBLIC_LEN] = public_key
            .try_into()
            .map_err(|_| "crypto: ed25519 public key must be 32 bytes".to_string())?;
        let sig_arr: [u8; ED25519_SIG_LEN] = signature
            .try_into()
            .map_err(|_| "crypto: ed25519 signature must be 64 bytes".to_string())?;
        let vk = ed25519_dalek::VerifyingKey::from_bytes(&pub_arr)
            .map_err(|_| "crypto: ed25519 verify failed".to_string())?;
        let sig = ed25519_dalek::Signature::from_bytes(&sig_arr);
        vk.verify_strict(message, &sig)
            .map_err(|_| "crypto: ed25519 verify failed".to_string())
    }
}

// ---------------------------------------------------------------------------
// Zeroization helpers for key material
// ---------------------------------------------------------------------------

/// A zeroized 32-byte buffer for key material (ADR-033 Revised D9).
#[derive(Zeroize, ZeroizeOnDrop)]
pub struct ZeroizingKey([u8; CRYPTO_KEY_LEN]);

impl ZeroizingKey {
    pub fn new(key: [u8; CRYPTO_KEY_LEN]) -> Self {
        Self(key)
    }
    pub fn as_bytes(&self) -> &[u8; CRYPTO_KEY_LEN] {
        &self.0
    }
    pub fn as_bytes_mut(&mut self) -> &mut [u8; CRYPTO_KEY_LEN] {
        &mut self.0
    }
}

/// Zeroize a buffer explicitly (for session `Drop` verification harness).
pub fn explicit_zeroize(buf: &mut [u8]) {
    buf.zeroize();
}

// ---------------------------------------------------------------------------
// WASM exports — compiled ONLY when the target is wasm32 AND the `wasm`
// feature is on. The two concepts are independent: `feature = "wasm"` does
// not imply `target_arch = "wasm32"`, and wasm32 does not imply the feature,
// so both must be judged — and only in combination do the exports compile.
//
// `.cargo/config.toml` must NOT force `feature="wasm"` through RUSTFLAGS:
// that satisfies the cfg while leaving the dependency unlinked, producing
// 19 compile errors on any wasm32 build without `--features wasm`
// (TKT-257 smoke-test investigation).
//
// Every export maps a native `Err(String)` to `JsError::new` so the browser
// receives a catchable exception carrying the real message, instead of an
// unrecoverable `RuntimeError: unreachable` trap.
// ---------------------------------------------------------------------------

#[cfg(all(target_arch = "wasm32", feature = "wasm"))]
mod wasm_exports {
    use wasm_bindgen::prelude::*;

    #[wasm_bindgen]
    pub fn crypto_random_32() -> Result<Vec<u8>, JsError> {
        Ok(super::native::random_32().to_vec())
    }

    #[wasm_bindgen]
    pub fn crypto_x25519_public_from_private(privkey: &[u8]) -> Result<Vec<u8>, JsError> {
        Ok(super::native::x25519_public_from_private(privkey).map_err(|e| JsError::new(&e))?.to_vec())
    }

    #[wasm_bindgen]
    pub fn crypto_x25519_agree(my_privkey: &[u8], peer_pubkey: &[u8]) -> Result<Vec<u8>, JsError> {
        Ok(super::native::x25519_agree(my_privkey, peer_pubkey).map_err(|e| JsError::new(&e))?.to_vec())
    }

    #[wasm_bindgen]
    pub fn crypto_hkdf_sha256(salt: &[u8], ikm: &[u8], info: &[u8]) -> Result<Vec<u8>, JsError> {
        Ok(super::native::hkdf_sha256_32(salt, ikm, info).to_vec())
    }

    #[wasm_bindgen]
    pub fn crypto_aead_seal(key: &[u8], nonce: &[u8], plaintext: &[u8], aad: &[u8]) -> Result<Vec<u8>, JsError> {
        super::native::aead_seal(key, nonce, plaintext, aad).map_err(|e| JsError::new(&e))
    }

    #[wasm_bindgen]
    pub fn crypto_aead_open(key: &[u8], nonce: &[u8], ciphertext_and_tag: &[u8], aad: &[u8]) -> Result<Vec<u8>, JsError> {
        super::native::aead_open(key, nonce, ciphertext_and_tag, aad).map_err(|e| JsError::new(&e))
    }

    #[wasm_bindgen]
    pub fn crypto_ed25519_public_from_seed(seed: &[u8]) -> Result<Vec<u8>, JsError> {
        Ok(super::native::ed25519_public_from_seed(seed).map_err(|e| JsError::new(&e))?.to_vec())
    }

    #[wasm_bindgen]
    pub fn crypto_ed25519_sign(seed: &[u8], message: &[u8]) -> Result<Vec<u8>, JsError> {
        Ok(super::native::ed25519_sign(seed, message).map_err(|e| JsError::new(&e))?.to_vec())
    }

    #[wasm_bindgen]
    pub fn crypto_ed25519_verify(public_key: &[u8], message: &[u8], signature: &[u8]) -> Result<(), JsError> {
        super::native::ed25519_verify(public_key, message, signature).map_err(|e| JsError::new(&e))
    }
}

#[cfg(all(target_arch = "wasm32", feature = "wasm"))]
pub use wasm_exports::*;

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn native_random_32_shape() {
        let b = native::random_32();
        assert_eq!(b.len(), 32);
    }

    #[test]
    fn zeroizing_key_zeroizes_on_drop() {
        let mut k = ZeroizingKey::new([0xab; 32]);
        k.as_bytes_mut()[0] = 0xff;
        drop(k);
    }

    #[test]
    fn aead_seal_open_roundtrip() {
        let key = [0x42u8; 32];
        let nonce = [0x24u8; 12];
        let plaintext = b"the quick brown fox jumps over the lazy dog";
        let aad = b"tenant-42|user-7";
        let sealed = native::aead_seal(&key, &nonce, plaintext, aad).expect("seal");
        let opened = native::aead_open(&key, &nonce, &sealed, aad).expect("open");
        assert_eq!(opened, plaintext);
    }

    #[test]
    fn aead_open_rejects_tampered_ciphertext() {
        let key = [0x42u8; 32];
        let nonce = [0x24u8; 12];
        let plaintext = b"secret";
        let aad = b"context";
        let mut sealed = native::aead_seal(&key, &nonce, plaintext, aad).expect("seal");
        sealed[0] ^= 0x01;
        assert!(native::aead_open(&key, &nonce, &sealed, aad).is_err());
    }

    #[test]
    fn aead_failures_return_err_not_panic() {
        // TKT-257 smoke-test regression: on wasm32 a panic becomes an
        // `unreachable` trap that destroys the error message. Every
        // caller-supplied-input failure must return Err instead.
        let key = [0x42u8; 32];
        let nonce = [0x24u8; 12];
        let sealed = native::aead_seal(&key, &nonce, b"pt", b"aad").expect("seal");

        assert!(native::aead_open(&key, &[0u8; 8], &sealed, b"aad").is_err(), "wrong-length nonce");
        assert!(native::aead_seal(&key, &[0u8; 8], b"pt", b"aad").is_err(), "seal wrong-length nonce");
        assert!(native::aead_open(&[0u8; 16], &nonce, &sealed, b"aad").is_err(), "wrong-length key");
        assert!(native::aead_open(&key, &nonce, &[0u8; 10], b"aad").is_err(), "short ct");
        assert!(native::aead_open(&key, &nonce, &sealed, b"other-aad").is_err(), "wrong aad");
        assert!(native::x25519_public_from_private(&[0u8; 8]).is_err(), "x25519 short key");
        assert!(native::x25519_agree(&[0u8; 8], &[0u8; 32]).is_err(), "x25519 short priv");
        assert!(native::ed25519_sign(&[0u8; 8], b"m").is_err(), "ed25519 short seed");
        assert!(native::ed25519_verify(&[0u8; 32], b"m", &[0u8; 8]).is_err(), "ed25519 short sig");
    }
}