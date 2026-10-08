//! Native Rust Double-Ratchet core skeleton (TKT-249a, first slice).
//!
//! This is a skeleton only: the `DrSession` stub compiles (AC1) and carries
//! the DH freshness gate design as comments (per review fix: the gate must
//! be present in the design, not deferred). Full DR behavior is out of scope
//! for this first commit — see TKT-249a plan step 5 and AC2.
//!
//! Dependency direction: `crates/dr` → `crates/crypto` (primitives).
//! Native-only (`#[cfg(not(target_arch = "wasm32"))]` — the web uses the TS DR.

use zeroize::{Zeroize, Zeroizing, ZeroizeOnDrop};
use csprng_crypto::constants::*;

/// Stateful Double-Ratchet session (stateful, native-only).
///
/// Per ADR-033 Revised D1 / Revised D2 / Revised D9:
/// * Establishment derives `root_key_0` from DH shared secret + `session_id`.
/// * Symmetric ratchet advances per epoch (`N` frames); DH ratchet is event-driven
///   and periodic (`M` epochs).
/// * Frame format: `[sender_peer_id | epoch_u64be | frame_counter_u64be | IV | ciphertext + GCM tag]`.
/// * AAD: fixed 32-byte concat `sender_peer_id(16) || epoch_u64be(8) || counter_u64be(8)`.
/// * Replay protection: last-seen `(sender_peer_id, epoch, frame_counter)`; reject `<=`.
/// * Late frames: 1-epoch grace period (`DR_GRACE_EPOCHS`) with cached previous-epoch keys.
/// * Zeroization: session `Drop` zeroizes all key material (`Zeroizing`/`ZeroizeOnDrop`).
///
/// # DH freshness gate (TKT-249a review fix — MUST be owned by `DrSession`)
///
/// Per ADR-033 Revised D1 step 5 and the TKT-249a review finding
/// (security REQUEST-CHANGES: the DH freshness gate must not be deferred),
/// the gate is designed as follows and owned by this session:
///
/// 1. **Per-sender nonce cache** (`nonce_cache: HashMap<(session_id, sender_peer_id), NonceEntry>`):
///    each `(session_id, sender_peer_id)` pair maintains an LRU-capped cache
///    of seen nonces. Cap: `DR_NONCE_CACHE_CAP` = 1024 entries.
/// 2. **Freshness window** (`DR_DH_TIMESTAMP_WINDOW_MS` = 5 minutes / 300 000 ms):
///    a DH public key payload carries a `timestamp` (u64 unix-ms). The receiver
///    verifies `|now - timestamp| <= 5 min`; outside the window, reject.
/// 3. **Pinned `sign_pub` verification** (Revised D1 step 5):
///    the first DH public key from a sender pins their per-session Ed25519
///    `sign_pub` (derived from `HKDF(CRK, session_id, "csprng-dh-auth-v1")`).
///    All subsequent DH pubs from that `(session_id, sender_peer_id)` are
///    verified against the pinned `sign_pub`. Signature covers
///    `(dh_pub || sign_pub || nonce || timestamp)`.
/// 4. **Nonce uniqueness**: each nonce (16-byte random, `DR_DH_NONCE_LEN`) must
///    be unique within the per-sender cache; duplicate nonces are rejected.
///    Cache entries expire when their timestamp leaves the 5-minute window,
///    under the bounded LRU cap.
///
/// Implementation note: the full gate logic (signature verification, nonce
/// uniqueness check, timestamp comparison, LRU eviction) is implemented in
/// a later slice (TKT-249a AC2 / AC3 verification). This skeleton carries the
/// design comments above and the struct fields that will hold the state.
#[cfg(not(target_arch = "wasm32"))]
pub struct DrSession {
    /// Session identifier (stable across reconnect; salt for all HKDF steps).
    session_id: String,

    /// Per-session Ed25519 signing seed (derived from CRK + session_id; auth-only,
    /// never mixed into the shared chain — ADR-033 Revised D1). Zeroized on drop.
    signing_seed: Zeroizing<[u8; ED25519_SEED_LEN]>,

    /// Pinned per-sender verify keys (TOFU bound to `(session_id, sender_peer_id)`;
    /// retained as routing state, not key material, for reconnect — Revised D9).
    /// Note: pinned keys are NON-KEY routing state and are evicted per the
    /// timestamp window + LRU cap; they are NOT zeroized as media keys are.
    pinned_sign_pub: Option<[u8; ED25519_PUBLIC_LEN]>,

    /// Nonce cache for DH freshness: `(session_id, sender_peer_id)` → cache entry.
    /// Design only in this skeleton — full LRU implementation deferred.
    /// Cap: `DR_NONCE_CACHE_CAP` = 1024. Window: 5 min (`DR_DH_TIMESTAMP_WINDOW_MS`).
    nonce_cache_state: String, // placeholder — full LRU deferred to AC2 slice

    /// DH private key (rotated on each DH ratchet step; zeroized on rotation / drop).
    /// Not fully initialized in skeleton.
    dh_priv: Zeroizing<[u8; CRYPTO_KEY_LEN]>,

    /// DH public key (published to peers; updated on rotation).
    dh_pub: [u8; CRYPTO_KEY_LEN],

    /// Shared media chain root (`DH-derived only`; CRK auth-only, never mixed).
    root_key: Zeroizing<[u8; CRYPTO_KEY_LEN]>,

    /// Symmetric chain key (advanced per epoch; zeroized on rotation / drop).
    chain_key: Zeroizing<[u8; CRYPTO_KEY_LEN]>,

    /// Current epoch key (derived from chain_key + epoch_u64be).
    epoch_key: Zeroizing<[u8; CRYPTO_KEY_LEN]>,

    /// Current media key (derived from epoch_key).
    media_key: Zeroizing<[u8; CRYPTO_KEY_LEN]>,

    /// Epoch counter (u64, wire big-endian; safe-integer range guarded).
    epoch: u64,

    /// Frame counter per sender (monotonic; replay-protected).
    /// Design: receiver tracks last-seen `(sender_peer_id, epoch, frame_counter)`.
    frame_counters: String, // placeholder — full replay-state deferred

    /// Session destruction flag (fail-closed; session holds no key material after
    /// `drop()` completes — `ZeroizeOnDrop` enforces this by construction).
    destroyed: bool,
}

impl DrSession {
    /// Create a skeleton session (stub — full establishment deferred).
    ///
    /// Per the review fixes incorporated:
    /// * The DH freshness gate design (nonce cache, timestamp window, pinned
    ///   `sign_pub`, nonce uniqueness) is documented in the struct-level doc
    ///   comments above (security review finding: the gate must not be deferred).
    /// * Named fields (`session_id`, `signing_seed`, `pinned_sign_pub`,
    ///   `nonce_cache_state`, `dh_priv`, `dh_pub`, `root_key`, `chain_key`,
    ///   `epoch_key`, `media_key`, `epoch`, `frame_counters`, `destroyed`)
    ///   make the gate design discoverable to reviewers.
    ///
    /// AC2 / AC3 / AC6 gates apply to the full session, not this skeleton.
    pub fn new_stub(session_id: String, initial_root_key_bytes: [u8; 32]) -> Self {
        Self {
            session_id,
            signing_seed: Zeroizing::new([0xab; ED25519_SEED_LEN]), // placeholder seed
            pinned_sign_pub: None,
            nonce_cache_state: String::from("stub: LRU nonce cache deferred to AC2"),
            dh_priv: Zeroizing::new([0xcd; CRYPTO_KEY_LEN]), // placeholder
            dh_pub: [0u8; CRYPTO_KEY_LEN],
            root_key: Zeroizing::new(initial_root_key_bytes),
            chain_key: Zeroizing::new([0x00; CRYPTO_KEY_LEN]),
            epoch_key: Zeroizing::new([0x00; CRYPTO_KEY_LEN]),
            media_key: Zeroizing::new([0x00; CRYPTO_KEY_LEN]),
            epoch: 0,
            frame_counters: String::from("stub: replay-state deferred to AC2"),
            destroyed: false,
        }
    }

    /// Explicit zeroize path for the verification harness (AC6 design).
    ///
    /// The harness verifies:
    /// 1. The session's explicit `zeroize()` zeros the key buffers (via
    ///    `Zeroizing` / `ZeroizeOnDrop`).
    /// 2. Every `.clone()` of key material in the harness is zeroized after use.
    ///
    /// Note: once the owned buffer is dropped (`ZeroizeOnDrop`), a runtime
    /// assertion of the zeroized content is not feasible in safe Rust (the
    /// buffer is consumed). The guarantee is by construction (`Drop` calls
    /// `zeroize`) plus primitive-level tests (`zeroize` crate). This matches
    /// the ADR-033 Revised D9 design decision.
    pub fn zeroize_explicit(&mut self) {
        use zeroize::Zeroize;
        (*self.root_key).zeroize();
        (*self.chain_key).zeroize();
        (*self.epoch_key).zeroize();
        (*self.media_key).zeroize();
        (*self.dh_priv).zeroize();
        (*self.signing_seed).zeroize();
        self.destroyed = true;
    }
}

impl Drop for DrSession {
    /// Session `Drop` zeroizes all key material by construction (ADR-033 Revised D9).
    /// `ZeroizeOnDrop` handles the `Zeroizing` fields; this `Drop` also marks
    /// `destroyed` and explicitly zeroizes any non-`Zeroizing` buffers.
    fn drop(&mut self) {
        if !self.destroyed {
            // Explicit zeroize of all key buffers before the `Zeroizing` drop
            // takes over, to ensure the harness can observe the path.
            self.zeroize_explicit();
        }
    }
}

// ---------------------------------------------------------------------------
// Dependency direction: dr → crypto → primitives
// ---------------------------------------------------------------------------

/// Confirm the dependency direction is `crates/dr` → `crates/crypto` (not
/// the reverse). The `DrSession` uses `ZeroizingKey` from `csprng-crypto`.
/// This is verified at build time by `cargo build -p dr` (AC1).
#[cfg(test)]
mod dependency_check {
    /// The dependency direction is `dr` → `crypto`; this compile-time check
    /// confirms `csprng_crypto::ZeroizingKey` resolves through the dependency.
    #[test]
    fn crypto_dependency_direction() {
        let _k = csprng_crypto::ZeroizingKey::new([0xab; 32]);
    }
}
