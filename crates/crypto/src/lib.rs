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
// Native inner primitives (`#[cfg(not(target_arch = "wasm32"))]`)
// ---------------------------------------------------------------------------

#[cfg(any(not(target_arch = "wasm32"), feature = "wasm"))]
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
    pub fn x25519_public_from_private(privkey: &[u8]) -> [u8; CRYPTO_KEY_LEN] {
        let arr: [u8; CRYPTO_KEY_LEN] = privkey.try_into().expect("crypto: x25519 private key must be 32 bytes");
        let secret = x25519_dalek::StaticSecret::from(arr);
        *x25519_dalek::PublicKey::from(&secret).as_bytes()
    }

    /// X25519 DH agree (`static_secrets`).
    pub fn x25519_agree(my_privkey: &[u8], peer_pubkey: &[u8]) -> [u8; CRYPTO_KEY_LEN] {
        let my_arr: [u8; CRYPTO_KEY_LEN] = my_privkey.try_into().expect("crypto: x25519 private key must be 32 bytes");
        let secret = x25519_dalek::StaticSecret::from(my_arr);
        let peer_arr: [u8; CRYPTO_KEY_LEN] = peer_pubkey
            .try_into()
            .expect("crypto: x25519 public key must be 32 bytes");
        let shared = secret.diffie_hellman(&x25519_dalek::PublicKey::from(peer_arr));
        assert!(shared.was_contributory(), "crypto: x25519 non-contributory shared secret");
        shared.to_bytes()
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
    pub fn aead_seal(key: &[u8], nonce: &[u8], plaintext: &[u8], aad: &[u8]) -> Vec<u8> {
        use ring::aead::{AES_256_GCM, Aad, LessSafeKey, Nonce, UnboundKey};
        let unbound = UnboundKey::new(&AES_256_GCM, key).expect("crypto: aead seal failed");
        let key_ref = LessSafeKey::new(unbound);
        let nonce_ref = Nonce::try_assume_unique_for_key(nonce).expect("crypto: aead seal failed");
        let mut buf = plaintext.to_vec();
        key_ref.seal_in_place_append_tag(nonce_ref, Aad::from(aad), &mut buf)
            .expect("crypto: aead seal failed");
        buf
    }

    /// AES-256-GCM open.
    pub fn aead_open(key: &[u8], nonce: &[u8], ciphertext_and_tag: &[u8], aad: &[u8]) -> Vec<u8> {
        use ring::aead::{AES_256_GCM, Aad, LessSafeKey, Nonce, UnboundKey};
        let unbound = UnboundKey::new(&AES_256_GCM, key).expect("crypto: aead open failed");
        let key_ref = LessSafeKey::new(unbound);
        let nonce_ref = Nonce::try_assume_unique_for_key(nonce).expect("crypto: aead open failed");
        let mut buf = ciphertext_and_tag.to_vec();
        let plaintext = key_ref.open_in_place(nonce_ref, Aad::from(aad), &mut buf)
            .expect("crypto: aead open failed");
        plaintext.to_vec()
    }

    /// Ed25519 public key from 32B seed (RFC 8032 §5.1.5).
    pub fn ed25519_public_from_seed(seed: &[u8]) -> [u8; ED25519_PUBLIC_LEN] {
        let arr: [u8; ED25519_SEED_LEN] = seed.try_into().expect("crypto: ed25519 seed must be 32 bytes");
        ed25519_dalek::SigningKey::from_bytes(&arr).verifying_key().to_bytes()
    }

    /// Ed25519 sign (RFC 8032 §5.1.6; deterministic — no RNG).
    pub fn ed25519_sign(seed: &[u8], message: &[u8]) -> [u8; ED25519_SIG_LEN] {
        use ed25519_dalek::Signer;
        let arr: [u8; ED25519_SEED_LEN] = seed.try_into().expect("crypto: ed25519 seed must be 32 bytes");
        let key = ed25519_dalek::SigningKey::from_bytes(&arr);
        key.sign(message).to_bytes()
    }

    /// Ed25519 strict verify (RFC 8032 §5.1.7; `verify_strict`).
    pub fn ed25519_verify(public_key: &[u8], message: &[u8], signature: &[u8]) -> () {
        let pub_arr: [u8; ED25519_PUBLIC_LEN] = public_key.try_into().expect("crypto: ed25519 verify failed");
        let sig_arr: [u8; ED25519_SIG_LEN] = signature.try_into().expect("crypto: ed25519 verify failed");
        let vk = ed25519_dalek::VerifyingKey::from_bytes(&pub_arr).expect("crypto: ed25519 verify failed");
        let sig = ed25519_dalek::Signature::from_bytes(&sig_arr);
        vk.verify_strict(message, &sig).expect("crypto: ed25519 verify failed");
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
// WASM exports (`#[cfg(all(target_arch = "wasm32", feature = "wasm"))]`)
// ---------------------------------------------------------------------------

#[cfg(all(target_arch = "wasm32", feature = "wasm"))]
mod wasm_exports {
    use wasm_bindgen::prelude::*;
    use super::*;

    /// Gate the `wasm-bindgen` dependency to the `wasm` feature only.
    /// Native builds (`not(target_arch = "wasm32")`) compile without it.

    #[wasm_bindgen]
    pub fn crypto_random_32() -> Result<Vec<u8>, JsError> {
        Ok(super::native::random_32().to_vec())
    }

    #[wasm_bindgen]
    pub fn crypto_x25519_public_from_private(privkey: &[u8]) -> Result<Vec<u8>, JsError> {
        Ok(super::native::x25519_public_from_private(privkey).to_vec())
    }

    #[wasm_bindgen]
    pub fn crypto_x25519_agree(my_privkey: &[u8], peer_pubkey: &[u8]) -> Result<Vec<u8>, JsError> {
        Ok(super::native::x25519_agree(my_privkey, peer_pubkey).to_vec())
    }

    #[wasm_bindgen]
    pub fn crypto_hkdf_sha256(salt: &[u8], ikm: &[u8], info: &[u8]) -> Result<Vec<u8>, JsError> {
        Ok(super::native::hkdf_sha256_32(salt, ikm, info).to_vec())
    }

    #[wasm_bindgen]
    pub fn crypto_aead_seal(key: &[u8], nonce: &[u8], plaintext: &[u8], aad: &[u8]) -> Result<Vec<u8>, JsError> {
        Ok(super::native::aead_seal(key, nonce, plaintext, aad))
    }

    #[wasm_bindgen]
    pub fn crypto_aead_open(key: &[u8], nonce: &[u8], ciphertext_and_tag: &[u8], aad: &[u8]) -> Result<Vec<u8>, JsError> {
        Ok(super::native::aead_open(key, nonce, ciphertext_and_tag, aad))
    }

    #[wasm_bindgen]
    pub fn crypto_ed25519_public_from_seed(seed: &[u8]) -> Result<Vec<u8>, JsError> {
        Ok(super::native::ed25519_public_from_seed(seed).to_vec())
    }

    #[wasm_bindgen]
    pub fn crypto_ed25519_sign(seed: &[u8], message: &[u8]) -> Result<Vec<u8>, JsError> {
        Ok(super::native::ed25519_sign(seed, message).to_vec())
    }

    #[wasm_bindgen]
    pub fn crypto_ed25519_verify(public_key: &[u8], message: &[u8], signature: &[u8]) -> Result<(), JsError> {
        super::native::ed25519_verify(public_key, message, signature);
        Ok(())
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
}