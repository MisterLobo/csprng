//! L1 client-side crypto (TKT-125 Phases 1–4; `crypto` feature only).
//!
//! Exposes exactly what TKT-125 Flows 2–4 need — no more:
//!
//! * CSPRNG random-32B ([`crypto_random_32`]) — booking `dh_salt`, key material
//! * X25519 keygen, private → public ([`crypto_x25519_public_from_private`]) —
//!   provider long-term + per-booking ephemeral keypairs
//! * X25519 DH agree ([`crypto_x25519_agree`]) — both Flow-2/Flow-3 directions
//! * HKDF-SHA256, salt/IKM/info → 32B ([`crypto_hkdf_sha256`]) — booking-key
//!   derivation (raw DH bytes are NEVER used directly as an AES key, ADR-026:112)
//! * AES-256-GCM seal/open, key/nonce/plaintext/AAD
//!   ([`crypto_aead_seal`]/[`crypto_aead_open`]) — PII + key-wrap blobs
//! * Ed25519 seed→pub, sign, strict-verify ([`crypto_ed25519_public_from_seed`],
//!   [`crypto_ed25519_sign`], [`crypto_ed25519_verify`]) — TKT-248a
//!   per-session DH-auth keys (ADR-033 Revised D1 steps 2/4/5; deterministic
//!   RFC 8032, so the single-RNG discipline is untouched)
//!
//! # Primitive split (why two crates — TKT-125 deviation row, 2026-09-26)
//!
//! * `ring` 0.17: CSPRNG (`SystemRandom`), HKDF-SHA256, AES-256-GCM. `ring`
//!   is the SOLE randomness source (single-RNG discipline).
//! * `x25519-dalek` 2.0.1 (`static_secrets`): stored-key RFC 7748 X25519.
//!   `ring` exposes X25519 ONLY via `agreement::EphemeralPrivateKey`
//!   (generate-from-RNG, one-shot `agree_ephemeral`): there is no private-key
//!   import (`EphemeralPrivateKey::bytes` is `#[cfg(test)]` inside ring,
//!   i.e. unavailable downstream) and downstream crates cannot inject key
//!   bytes through the RNG either (`rand::SecureRandom` requires ring's
//!   `pub(crate) sealed` trait). TKT-125 fundamentally stores private keys
//!   (provider long-term `wrapped_privkey`, per-booking
//!   `ephemeral_consumer_wrapped_privkey`, priv→pub derivation), so pure
//!   `ring` cannot implement Flows 2–4. `x25519-dalek` is the standard,
//!   audited, purpose-built RFC 7748 implementation (BSD-3-Clause, GREEN, no
//!   waiver); clamping and the Montgomery ladder stay inside it. No novel
//!   constructions, no hand-rolled field arithmetic.
//!
//! # Value pins (TKT-181 — cited, not re-decided)
//!
//! * KDF `HKDF-SHA256` (RFC 5869), all derivations output 256-bit (`L=32`)
//!   — TKT-181 P1.
//! * AEAD `AES-256-GCM` (FIPS 197 + SP 800-38D), 256-bit key, 96-bit nonce,
//!   128-bit tag — TKT-181 P1.
//! * DH `X25519` (RFC 7748 §6), 32-byte raw output, never a key directly —
//!   TKT-181 P1.
//! * CSPRNG sizes per §6 (256-bit keys, 32B salts, 96-bit wrap nonces) —
//!   TKT-181 P1; browser/WASM randomness is `crypto.getRandomValues` via
//!   ring's `wasm32_unknown_unknown_js` feature.
//! * HKDF `info` / AEAD AAD encodings follow the `LP`-prefix rule + label
//!   registry (TKT-181 P2/P3, incl. the `csprng-booking-key-v1` booking row).
//!   This module takes RAW `info`/`aad` bytes — `LP`-encoding is the
//!   caller's (TS-side) construction, asserted by later slices, not here.
//!
//! # Error discipline (mirrors [`crate::parser`])
//!
//! Pure logic returns `Result<T, String>` (native-safe AND wasm-safe, hence
//! unit-testable with `cargo test`). `JsError` appears ONLY at the
//! `#[wasm_bindgen]` boundary, mapped from the `String` errors.
//! Decrypt/unwrap failures are GENERIC (one constant message per function —
//! wrong-key vs corrupt vs missing are indistinguishable, TKT-125:249
//! item 2). No `.expect()`/`.unwrap()` on runtime paths.
//!
//! # WASM surface (mirrors `wasm-parser.ts` consumption shape)
//!
//! `&[u8]` ↔ `Uint8Array` in, `Vec<u8>` ↔ `Uint8Array` out — the same
//! `load_from_bytes`-style boundary the parser uses. Key-rotation-era note:
//! nonces are caller-managed (`LessSafeKey`): TKT-181 pins a fresh 96-bit
//! CSPRNG nonce per wrap, stored non-secret alongside the blob; reuse of a
//! (key, nonce) pair destroys GCM security, so callers MUST use
//! [`crypto_random_32`] (truncated to 12B) or equivalent fresh randomness.

use wasm_bindgen::prelude::*;

/// X25519 / HKDF-output / salt length: 32 bytes (TKT-181 P1: 256-bit keys,
/// 32B salts, `L=32` derivations).
pub const CRYPTO_KEY_LEN: usize = 32;
/// AES-256-GCM nonce length: 12 bytes / 96 bits (TKT-181 P1).
pub const CRYPTO_NONCE_LEN: usize = 12;
/// AES-256-GCM tag length: 16 bytes / 128 bits (TKT-181 P1).
pub const CRYPTO_TAG_LEN: usize = 16;
/// Ed25519 seed length: 32 bytes (RFC 8032 §5.1.5 private key; TKT-248a
/// per-session DH-auth seed from `HKDF-SHA256(ikm = CRK, salt = session_id,
/// info = "csprng-dh-auth-v1")`).
pub const ED25519_SEED_LEN: usize = 32;
/// Ed25519 public key length: 32 bytes (RFC 8032 §5.1.5).
pub const ED25519_PUBLIC_LEN: usize = 32;
/// Ed25519 signature length: 64 bytes (RFC 8032 §5.1.6).
pub const ED25519_SIG_LEN: usize = 64;

/// Single generic failure for seal (caller-bug class: bad key/nonce length,
/// RNG failure). One message — nothing to distinguish.
const SEAL_ERR: &str = "crypto: aead seal failed";
/// Single generic failure for open (wrong key, corrupt ciphertext/tag,
/// wrong nonce, wrong AAD, bad lengths — ALL identical, no oracle;
/// TKT-125:249 item 2 + TKT-181 committing row mitigations).
const OPEN_ERR: &str = "crypto: aead open failed";

/// Single generic failure for Ed25519 verify (bad lengths, bad point,
/// bad signature — ALL identical, no oracle; same discipline as OPEN_ERR.
/// TKT-248a TOFU pin path, Revised D1 step 5).
const ED_VERIFY_ERR: &str = "crypto: ed25519 verify failed";

// ---------------------------------------------------------------------------
// Pure inner functions (native-testable; `String` errors, no JS boundary)
// ---------------------------------------------------------------------------

/// Fill 32 bytes from the OS CSPRNG (`ring::rand::SystemRandom` — on
/// wasm32-unknown-unknown routed through JS `crypto.getRandomValues` via
/// ring's `wasm32_unknown_unknown_js` feature; TKT-181 P1 CSPRNG row).
pub fn random_32_inner() -> Result<[u8; 32], String> {
    use ring::rand::SecureRandom;
    let rng = ring::rand::SystemRandom::new();
    let mut out = [0u8; CRYPTO_KEY_LEN];
    rng.fill(&mut out)
        .map_err(|_| "crypto: random generation failed".to_string())?;
    Ok(out)
}

fn static_secret_from(privkey: &[u8]) -> Result<x25519_dalek::StaticSecret, String> {
    let arr: [u8; CRYPTO_KEY_LEN] = privkey
        .try_into()
        .map_err(|_| "crypto: x25519 private key must be 32 bytes".to_string())?;
    Ok(x25519_dalek::StaticSecret::from(arr))
}

/// X25519 private → public (RFC 7748 §6; clamping inside `x25519-dalek`).
/// Used for provider long-term + per-booking ephemeral pubkey derivation.
pub fn x25519_public_from_private_inner(privkey: &[u8]) -> Result<[u8; 32], String> {
    let secret = static_secret_from(privkey)?;
    Ok(*x25519_dalek::PublicKey::from(&secret).as_bytes())
}

/// X25519 DH agree: `shared = X25519(my_priv, peer_pub)` (RFC 7748 §6).
/// Both Flow-2 (ephemeral-consumer × provider-LT) and Flow-3 (provider-LT ×
/// ephemeral-consumer) directions. The raw 32B output is NEVER a key —
/// callers MUST run it through [`hkdf_sha256_32_inner`] (ADR-026:112).
/// Rejects non-contributory (all-zero) outputs per the RFC 7748 §6.1 note.
pub fn x25519_agree_inner(my_privkey: &[u8], peer_pubkey: &[u8]) -> Result<[u8; 32], String> {
    let secret = static_secret_from(my_privkey)?;
    let peer_arr: [u8; CRYPTO_KEY_LEN] = peer_pubkey
        .try_into()
        .map_err(|_| "crypto: x25519 public key must be 32 bytes".to_string())?;
    let shared = secret.diffie_hellman(&x25519_dalek::PublicKey::from(peer_arr));
    if !shared.was_contributory() {
        return Err("crypto: x25519 non-contributory shared secret".to_string());
    }
    Ok(shared.to_bytes())
}

/// HKDF-SHA256 (RFC 5869), salt/IKM/`info` → 32B (`L=32`, TKT-181 P1/P3).
/// `info` is the caller's `LP`-encoded registry tuple (TKT-181 P2/P3) passed
/// through verbatim — this module does NO label construction.
pub fn hkdf_sha256_32_inner(salt: &[u8], ikm: &[u8], info: &[u8]) -> Result<[u8; 32], String> {
    struct Len32;
    impl ring::hkdf::KeyType for Len32 {
        fn len(&self) -> usize {
            CRYPTO_KEY_LEN
        }
    }
    let salt = ring::hkdf::Salt::new(ring::hkdf::HKDF_SHA256, salt);
    let prk = salt.extract(ikm);
    let info_parts = [info];
    let okm = prk
        .expand(&info_parts, Len32)
        .map_err(|_| "crypto: hkdf expand failed".to_string())?;
    let mut out = [0u8; CRYPTO_KEY_LEN];
    okm.fill(&mut out)
        .map_err(|_| "crypto: hkdf expand failed".to_string())?;
    Ok(out)
}

fn signing_key_from_seed(seed: &[u8]) -> Result<ed25519_dalek::SigningKey, String> {
    let arr: [u8; ED25519_SEED_LEN] = seed
        .try_into()
        .map_err(|_| "crypto: ed25519 seed must be 32 bytes".to_string())?;
    Ok(ed25519_dalek::SigningKey::from_bytes(&arr))
}

/// Ed25519 public key from 32B seed (RFC 8032 §5.1.5 key generation;
/// deterministic — the per-session DH-auth keypair re-derives byte-identical
/// from the same CRK + session_id, which is what R1/AC7 reconnect asserts).
pub fn ed25519_public_from_seed_inner(seed: &[u8]) -> Result<[u8; 32], String> {
    Ok(signing_key_from_seed(seed)?.verifying_key().to_bytes())
}

/// Ed25519 sign (RFC 8032 §5.1.6; deterministic — no RNG involved, so the
/// single-RNG discipline is untouched). The `SigningKey` zeroizes on drop
/// (`zeroize` default-on per the TKT-248a license row, serving Revised D9);
/// no key bytes escape except through the returned 64B signature.
pub fn ed25519_sign_inner(seed: &[u8], message: &[u8]) -> Result<[u8; 64], String> {
    use ed25519_dalek::Signer;
    let key = signing_key_from_seed(seed)?;
    Ok(key.sign(message).to_bytes())
}

/// Ed25519 strict verify (RFC 8032 §5.1.7 via `verify_strict` — rejects
/// small-order/malleable-S signatures, which is what the TKT-248a TOFU pin
/// path needs). EVERY failure (bad lengths, bad point, bad signature)
/// returns the same generic [`ED_VERIFY_ERR`] — no oracle.
pub fn ed25519_verify_inner(
    public_key: &[u8],
    message: &[u8],
    signature: &[u8],
) -> Result<(), String> {
    let pub_arr: [u8; ED25519_PUBLIC_LEN] = public_key
        .try_into()
        .map_err(|_| ED_VERIFY_ERR.to_string())?;
    let sig_arr: [u8; ED25519_SIG_LEN] = signature
        .try_into()
        .map_err(|_| ED_VERIFY_ERR.to_string())?;
    let vk =
        ed25519_dalek::VerifyingKey::from_bytes(&pub_arr).map_err(|_| ED_VERIFY_ERR.to_string())?;
    let sig = ed25519_dalek::Signature::from_bytes(&sig_arr);
    vk.verify_strict(message, &sig)
        .map_err(|_| ED_VERIFY_ERR.to_string())
}

/// AES-256-GCM seal (TKT-181 P1): `key(32B) + nonce(12B) + plaintext + aad →`
/// `ciphertext || tag(16B)`. Nonce uniqueness per key is the CALLER's contract
/// (fresh 96-bit CSPRNG per wrap, TKT-181 P3 rows).
pub fn aead_seal_inner(
    key: &[u8],
    nonce: &[u8],
    plaintext: &[u8],
    aad: &[u8],
) -> Result<Vec<u8>, String> {
    use ring::aead::{AES_256_GCM, Aad, LessSafeKey, Nonce, UnboundKey};
    let unbound = UnboundKey::new(&AES_256_GCM, key).map_err(|_| SEAL_ERR.to_string())?;
    let key = LessSafeKey::new(unbound);
    let nonce = Nonce::try_assume_unique_for_key(nonce).map_err(|_| SEAL_ERR.to_string())?;
    let mut buf = plaintext.to_vec();
    key.seal_in_place_append_tag(nonce, Aad::from(aad), &mut buf)
        .map_err(|_| SEAL_ERR.to_string())?;
    Ok(buf)
}

/// AES-256-GCM open: `key + nonce + (ciphertext || tag) + aad → plaintext`.
/// EVERY failure (wrong key, flipped bit, wrong nonce/AAD, bad lengths)
/// returns the same generic [`OPEN_ERR`] — no oracle (TKT-125:249 item 2).
pub fn aead_open_inner(
    key: &[u8],
    nonce: &[u8],
    ciphertext_and_tag: &[u8],
    aad: &[u8],
) -> Result<Vec<u8>, String> {
    use ring::aead::{AES_256_GCM, Aad, LessSafeKey, Nonce, UnboundKey};
    let unbound = UnboundKey::new(&AES_256_GCM, key).map_err(|_| OPEN_ERR.to_string())?;
    let key = LessSafeKey::new(unbound);
    let nonce = Nonce::try_assume_unique_for_key(nonce).map_err(|_| OPEN_ERR.to_string())?;
    let mut buf = ciphertext_and_tag.to_vec();
    let plaintext = key
        .open_in_place(nonce, Aad::from(aad), &mut buf)
        .map_err(|_| OPEN_ERR.to_string())?;
    Ok(plaintext.to_vec())
}

// ---------------------------------------------------------------------------
// wasm-bindgen boundary (Uint8Array I/O, mirroring the parser's
// `load_from_bytes` shape; `JsError` ONLY here)
// ---------------------------------------------------------------------------

/// CSPRNG random-32B → `Uint8Array(32)`.
#[wasm_bindgen]
pub fn crypto_random_32() -> Result<Vec<u8>, JsError> {
    random_32_inner()
        .map(|b| b.to_vec())
        .map_err(|e| JsError::new(&e))
}

/// X25519 private → public: `Uint8Array(32) → Uint8Array(32)`.
#[wasm_bindgen]
pub fn crypto_x25519_public_from_private(privkey: &[u8]) -> Result<Vec<u8>, JsError> {
    x25519_public_from_private_inner(privkey)
        .map(|b| b.to_vec())
        .map_err(|e| JsError::new(&e))
}

/// X25519 DH agree: `(Uint8Array(32), Uint8Array(32)) → Uint8Array(32)`
/// raw shared bytes (HKDF before use — enforced by caller construction).
#[wasm_bindgen]
pub fn crypto_x25519_agree(my_privkey: &[u8], peer_pubkey: &[u8]) -> Result<Vec<u8>, JsError> {
    x25519_agree_inner(my_privkey, peer_pubkey)
        .map(|b| b.to_vec())
        .map_err(|e| JsError::new(&e))
}

/// Ed25519 public key from seed: `Uint8Array(32) → Uint8Array(32)`
/// (TKT-248a per-session DH-auth verify key, Revised D1 step 2).
#[wasm_bindgen]
pub fn crypto_ed25519_public_from_seed(seed: &[u8]) -> Result<Vec<u8>, JsError> {
    ed25519_public_from_seed_inner(seed)
        .map(|b| b.to_vec())
        .map_err(|e| JsError::new(&e))
}

/// Ed25519 sign: `(seed32, message) → Uint8Array(64)` (deterministic
/// RFC 8032 — signs the DH-exchange payload, Revised D1 step 4).
#[wasm_bindgen]
pub fn crypto_ed25519_sign(seed: &[u8], message: &[u8]) -> Result<Vec<u8>, JsError> {
    ed25519_sign_inner(seed, message)
        .map(|b| b.to_vec())
        .map_err(|e| JsError::new(&e))
}

/// Ed25519 strict verify: `(pubkey32, message, sig64) → undefined`
/// (throws a generic error on ANY failure — callers must not distinguish
/// wrong-key vs corrupt vs malformed on the TOFU pin path, Revised D1
/// step 5).
#[wasm_bindgen]
pub fn crypto_ed25519_verify(
    public_key: &[u8],
    message: &[u8],
    signature: &[u8],
) -> Result<(), JsError> {
    ed25519_verify_inner(public_key, message, signature).map_err(|e| JsError::new(&e))
}

/// HKDF-SHA256 → 32B: `(salt, ikm, info) → Uint8Array(32)`.
#[wasm_bindgen]
pub fn crypto_hkdf_sha256(salt: &[u8], ikm: &[u8], info: &[u8]) -> Result<Vec<u8>, JsError> {
    hkdf_sha256_32_inner(salt, ikm, info)
        .map(|b| b.to_vec())
        .map_err(|e| JsError::new(&e))
}

/// AES-256-GCM seal: `(key, nonce, plaintext, aad) → (ciphertext || tag)`.
#[wasm_bindgen]
pub fn crypto_aead_seal(
    key: &[u8],
    nonce: &[u8],
    plaintext: &[u8],
    aad: &[u8],
) -> Result<Vec<u8>, JsError> {
    aead_seal_inner(key, nonce, plaintext, aad).map_err(|e| JsError::new(&e))
}

/// AES-256-GCM open: `(key, nonce, ciphertext_and_tag, aad) → plaintext`.
/// Tamper/wrong-key/wrong-AAD → generic error, never oracle-distinguishing.
#[wasm_bindgen]
pub fn crypto_aead_open(
    key: &[u8],
    nonce: &[u8],
    ciphertext_and_tag: &[u8],
    aad: &[u8],
) -> Result<Vec<u8>, JsError> {
    aead_open_inner(key, nonce, ciphertext_and_tag, aad).map_err(|e| JsError::new(&e))
}

// ---------------------------------------------------------------------------
// Unit tests (RFC vectors + round-trip/tamper; run under the crypto feature:
// `cargo test -p parser --no-default-features --features crypto`)
// ---------------------------------------------------------------------------

#[cfg(test)]
mod tests {
    use super::*;

    fn hex(s: &str) -> Vec<u8> {
        let s: String = s.chars().filter(|c| !c.is_whitespace()).collect();
        (0..s.len())
            .step_by(2)
            .map(|i| u8::from_str_radix(&s[i..i + 2], 16).unwrap())
            .collect()
    }

    fn hex32(s: &str) -> [u8; 32] {
        hex(s).try_into().unwrap()
    }

    /// RFC 7748 §6.1 vectors (Alice/Bob): priv→pub both sides + DH both
    /// directions byte-equal to the expected shared secret. Vector bytes
    /// transcribed from https://www.rfc-editor.org/rfc/rfc7748.txt §6.1
    /// (an earlier draft of this test hand-typed truncated values and the
    /// test caught it — vectors are never trusted without a green run).
    #[test]
    fn rfc7748_section6_1_vectors() {
        let alice_priv = hex32("77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a");
        let alice_pub = hex32("8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a");
        let bob_priv = hex32("5dab087e624a8a4b79e17f8b83800ee66f3bb1292618b6fd1c2f8b27ff88e0eb");
        let bob_pub = hex32("de9edb7d7b7dc1b4d35b61c2ece435373f8343c85b78674dadfc7e146f882b4f");
        let shared = hex32("4a5d9d5ba4ce2de1728e3bf480350f25e07e21c947d19e3376f09b3c1e161742");

        assert_eq!(
            x25519_public_from_private_inner(&alice_priv).unwrap(),
            alice_pub
        );
        assert_eq!(
            x25519_public_from_private_inner(&bob_priv).unwrap(),
            bob_pub
        );
        // DH both directions byte-equal (TKT-125 unit gate).
        let ab = x25519_agree_inner(&alice_priv, &bob_pub).unwrap();
        let ba = x25519_agree_inner(&bob_priv, &alice_pub).unwrap();
        assert_eq!(ab, ba);
        assert_eq!(ab, shared);
    }

    /// RFC 5869 Appendix A Test Case 1 (TC1 anchor, also TKT-181 P4):
    /// IKM `0b`×22, salt `0001…0c`, info `f0…f9`. TC1 pins `L=42`; every L1
    /// derivation uses `L=32` (TKT-181 P1), and HKDF-Expand output is
    /// prefix-consistent, so our 32B output MUST equal the first 32 bytes of
    /// the TC1 OKM `3cb25f25…ecc4c5bf…`.
    #[test]
    fn rfc5869_tc1_prefix32() {
        let ikm = vec![0x0bu8; 22];
        let salt = hex("000102030405060708090a0b0c");
        let info = hex("f0f1f2f3f4f5f6f7f8f9");
        let full_okm_42 = hex(
            "3cb25f25faacd57a90434f64d0362f2a2d2d0a90cf1a5a4c5db02d56ecc4c5bf34007208d5b887185865",
        );
        let out = hkdf_sha256_32_inner(&salt, &ikm, &info).unwrap();
        assert_eq!(out, full_okm_42[..32]);
    }

    /// Cross-purpose confusion negative (TKT-181 P4 N1 class): same IKM+salt,
    /// distinct `info` labels MUST yield distinct keys — equal keys across
    /// labels fail the gate.
    #[test]
    fn hkdf_info_binds_purpose() {
        let ikm = vec![0x0bu8; 32];
        let salt = hex("000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f");
        let a = hkdf_sha256_32_inner(&salt, &ikm, b"csprng-srk-kek-v1").unwrap();
        let b = hkdf_sha256_32_inner(&salt, &ikm, b"csprng-user-kek-v1").unwrap();
        assert_ne!(a, b);
    }

    /// AES-256-GCM round-trip (TKT-181 P4 A1/W1 shape: key/nonce/AAD fixed
    /// constants, never production keys).
    #[test]
    fn aead_round_trip() {
        let key: Vec<u8> = (0u8..32).collect();
        let nonce: Vec<u8> = (0xa0u8..0xacu8).collect();
        let aad = b"test-aad-v1";
        let pt = b"recording-plaintext-test-v1";
        let ct = aead_seal_inner(&key, &nonce, pt, aad).unwrap();
        assert_eq!(ct.len(), pt.len() + CRYPTO_TAG_LEN);
        assert_eq!(aead_open_inner(&key, &nonce, &ct, aad).unwrap(), pt);
    }

    /// Tamper matrix: EVERY failure returns the identical generic message —
    /// no oracle distinguishing wrong-key vs corrupt vs missing (TKT-125:249
    /// item 2). Flipped-ciphertext, flipped-tag, truncated, wrong key, wrong
    /// nonce, wrong AAD, bad key/nonce lengths.
    #[test]
    fn aead_tamper_rejected_generically() {
        let key: Vec<u8> = (0u8..32).collect();
        let nonce: Vec<u8> = (0xa0u8..0xacu8).collect();
        let aad = b"test-aad-v1";
        let pt = b"tamper-me-plaintext";
        let ct = aead_seal_inner(&key, &nonce, pt, aad).unwrap();

        type TamperCase = (&'static str, Vec<u8>, Vec<u8>, Vec<u8>, Vec<u8>);
        let mut cases: Vec<TamperCase> = vec![];
        let mut flip_ct = ct.clone();
        flip_ct[0] ^= 1;
        cases.push(("flip-ct", key.clone(), nonce.clone(), flip_ct, aad.to_vec()));
        let mut flip_tag = ct.clone();
        let last = flip_tag.len() - 1;
        flip_tag[last] ^= 1;
        cases.push((
            "flip-tag",
            key.clone(),
            nonce.clone(),
            flip_tag,
            aad.to_vec(),
        ));
        cases.push((
            "truncate",
            key.clone(),
            nonce.clone(),
            ct[..ct.len() - 1].to_vec(),
            aad.to_vec(),
        ));
        let mut wrong_key = key.clone();
        wrong_key[0] ^= 1;
        cases.push((
            "wrong-key",
            wrong_key,
            nonce.clone(),
            ct.clone(),
            aad.to_vec(),
        ));
        let mut wrong_nonce = nonce.clone();
        wrong_nonce[0] ^= 1;
        cases.push((
            "wrong-nonce",
            key.clone(),
            wrong_nonce,
            ct.clone(),
            aad.to_vec(),
        ));
        cases.push((
            "wrong-aad",
            key.clone(),
            nonce.clone(),
            ct.clone(),
            b"other-aad".to_vec(),
        ));
        cases.push((
            "short-key",
            vec![0u8; 16],
            nonce.clone(),
            ct.clone(),
            aad.to_vec(),
        ));
        cases.push((
            "short-nonce",
            key.clone(),
            vec![0u8; 8],
            ct.clone(),
            aad.to_vec(),
        ));

        for (name, k, n, c, a) in &cases {
            let err = aead_open_inner(k, n, c, a).unwrap_err();
            assert_eq!(
                &err, OPEN_ERR,
                "case {name} leaked a distinguishing message"
            );
        }

        // Seal-side length misuse is a caller bug, still generic.
        assert_eq!(
            aead_seal_inner(&[0u8; 16], &nonce, pt, aad).unwrap_err(),
            SEAL_ERR
        );
        assert_eq!(
            aead_seal_inner(&key, &[0u8; 8], pt, aad).unwrap_err(),
            SEAL_ERR
        );
    }

    /// CSPRNG: 32B outputs, two samples differ (probabilistic, 2^-256
    /// collision — a failure here means the RNG is broken, not flaky).
    #[test]
    fn random_32_shape_and_freshness() {
        let a = random_32_inner().unwrap();
        let b = random_32_inner().unwrap();
        assert_eq!(a.len(), 32);
        assert_ne!(a, b);
    }

    /// Keygen round-trip from fresh randomness: pub derivable, DH both
    /// directions equal. Length guards reject short/long keys.
    #[test]
    fn x25519_round_trip_and_guards() {
        let a_priv = random_32_inner().unwrap();
        let b_priv = random_32_inner().unwrap();
        let a_pub = x25519_public_from_private_inner(&a_priv).unwrap();
        let b_pub = x25519_public_from_private_inner(&b_priv).unwrap();
        assert_eq!(
            x25519_agree_inner(&a_priv, &b_pub).unwrap(),
            x25519_agree_inner(&b_priv, &a_pub).unwrap()
        );
        assert!(x25519_public_from_private_inner(&[0u8; 31]).is_err());
        assert!(x25519_public_from_private_inner(&[0u8; 33]).is_err());
        assert!(x25519_agree_inner(&a_priv, &[0u8; 31]).is_err());
    }

    /// RFC 7748 §6.1 all-zero note: DH against the identity point is
    /// non-contributory and MUST fail (never a usable shared secret).
    #[test]
    fn x25519_identity_peer_rejected() {
        let priv_ = hex32("77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a");
        assert!(x25519_agree_inner(&priv_, &[0u8; 32]).is_err());
    }

    /// RFC 8032 §7.1 TEST 1 + TEST 2 (Ed25519, transcribed from
    /// https://www.rfc-editor.org/rfc/rfc8032.txt §7.1): seed→pub,
    /// sign byte-equality, and verify acceptance. These vectors pin the
    /// TKT-248a DH-auth primitive (AC1/AC4 sign against it).
    #[test]
    fn rfc8032_ed25519_test1_test2() {
        // TEST 1 (empty message).
        let seed1 = hex32("9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60");
        let pub1 = hex32("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a");
        let sig1 = hex(
            "e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e06522490155\
             5fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b",
        );
        // TEST 2 (1-byte message 0x72).
        let seed2 = hex32("4ccd089b28ff96da9db6c346ec114e0f5b8a319f35aba624da8cf6ed4fb8a6fb");
        let pub2 = hex32("3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c");
        let sig2 = hex(
            "92a009a9f0d4cab8720e820b5f642540a2b27b5416503f8fb3762223ebdb69da\
             085ac1e43e15996e458f3613d0f11d8c387b2eaeb4302aeeb00d291612bb0c00",
        );

        assert_eq!(ed25519_public_from_seed_inner(&seed1).unwrap(), pub1);
        assert_eq!(ed25519_public_from_seed_inner(&seed2).unwrap(), pub2);
        assert_eq!(ed25519_sign_inner(&seed1, b"").unwrap(), sig1[..]);
        assert_eq!(ed25519_sign_inner(&seed2, &[0x72]).unwrap(), sig2[..]);
        ed25519_verify_inner(&pub1, b"", &sig1).unwrap();
        ed25519_verify_inner(&pub2, &[0x72], &sig2).unwrap();
    }

    /// Ed25519 determinism (RFC 8032 §5.1.6 — no per-signature randomness):
    /// the same seed + message signs byte-identical twice. This is what
    /// makes R1 reconnect re-derivation well-defined.
    #[test]
    fn ed25519_sign_is_deterministic() {
        let seed = hex32("9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60");
        let msg = b"dh-auth payload fixture";
        assert_eq!(
            ed25519_sign_inner(&seed, msg).unwrap(),
            ed25519_sign_inner(&seed, msg).unwrap()
        );
    }

    /// Ed25519 tamper matrix: EVERY verify failure returns the identical
    /// generic message — no oracle distinguishing wrong-key vs corrupt vs
    /// malformed (same discipline as the AEAD tamper test above).
    #[test]
    fn ed25519_tamper_rejected_generically() {
        let seed = hex32("4ccd089b28ff96da9db6c346ec114e0f5b8a319f35aba624da8cf6ed4fb8a6fb");
        let pub_ = ed25519_public_from_seed_inner(&seed).unwrap();
        let msg = [0x72u8];
        let sig = ed25519_sign_inner(&seed, &msg).unwrap();

        let mut flip_sig = sig;
        flip_sig[0] ^= 1;
        let mut wrong_pub = pub_;
        wrong_pub[0] ^= 1;
        let cases: Vec<(&str, Vec<u8>, Vec<u8>, Vec<u8>)> = vec![
            ("flip-sig", pub_.to_vec(), msg.to_vec(), flip_sig.to_vec()),
            ("wrong-pub", wrong_pub.to_vec(), msg.to_vec(), sig.to_vec()),
            ("wrong-msg", pub_.to_vec(), b"other".to_vec(), sig.to_vec()),
            (
                "cross-key",
                hex32("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a").to_vec(),
                msg.to_vec(),
                sig.to_vec(),
            ),
            ("short-sig", pub_.to_vec(), msg.to_vec(), sig[..63].to_vec()),
            ("short-pub", vec![0u8; 31], msg.to_vec(), sig.to_vec()),
            ("all-zero-pub", vec![0u8; 32], msg.to_vec(), sig.to_vec()),
        ];
        for (name, p, m, s) in &cases {
            let err = ed25519_verify_inner(p, m, s).unwrap_err();
            assert_eq!(
                &err, ED_VERIFY_ERR,
                "case {name} leaked a distinguishing message"
            );
        }

        // Seed length misuse is a caller bug, still length-guarded.
        assert!(ed25519_public_from_seed_inner(&[0u8; 31]).is_err());
        assert!(ed25519_sign_inner(&[0u8; 33], &msg).is_err());
    }
}
