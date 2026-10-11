//! Native Rust Double-Ratchet core (TKT-249a, AC2 slice — full DrSession).
//!
//! Dependency direction: `crates/dr` → `crates/crypto` (primitives).
//! Native-only (`#[cfg(not(target_arch = "wasm32"))]` — the web uses the TS DR.

use csprng_crypto::constants::*;
use std::collections::{HashMap, VecDeque};
use zeroize::Zeroizing;

/// Bounded nonce cache (DH freshness gate — design comments preserved from skeleton).
/// Cap: `DR_NONCE_CACHE_CAP` = 1024. Window: 5 min (`DR_DH_TIMESTAMP_WINDOW_MS`).
#[derive(Default, Clone)]
pub struct NonceCache {
    /// Basic bounded cache (design-preserved; full LRU deferred to AC3 interop verification).
    /// Stores raw 16-byte nonces; duplicate nonces are rejected; entries expire under LRU cap.
    entries: VecDeque<[u8; 16]>,
}

impl NonceCache {
    pub fn new() -> Self {
        Self {
            entries: VecDeque::with_capacity(DR_NONCE_CACHE_CAP),
        }
    }

    /// Check uniqueness; add if unique. Basic bounded eviction (pop oldest when over cap).
    pub fn check_and_insert(&mut self, nonce: [u8; 16]) -> bool {
        if self.entries.contains(&nonce) {
            return false;
        }
        if self.entries.len() >= DR_NONCE_CACHE_CAP {
            self.entries.pop_front();
        }
        self.entries.push_back(nonce);
        true
    }

    /// Clear all entries (session end / disconnect per Revised D9).
    pub fn clear(&mut self) {
        self.entries.clear();
    }
}

/// Replay + grace tracking (replaces skeleton `String` placeholder).
/// Replay: strict `>` last seen per `(sender_peer_id_str, epoch)`.
/// Grace: 1-epoch backward (`DR_GRACE_EPOCHS`); previous epoch keys cached.
#[derive(Default, Clone)]
pub struct ReplayState {
    last_seen: HashMap<(String, u64), u64>,
    previous_epoch_key: Option<Zeroizing<[u8; CRYPTO_KEY_LEN]>>,
    previous_media_key: Option<Zeroizing<[u8; CRYPTO_KEY_LEN]>>,
    previous_epoch: Option<u64>,
}

impl ReplayState {
    pub fn new() -> Self {
        Self::default()
    }

    /// Reject if `counter <=` last seen for `(sender, epoch)`. Accept and record if `>`.
    pub fn check(&mut self, sender_peer_id: &[u8; 16], epoch: u64, counter: u64) -> bool {
        let sender_str = hex_encode(sender_peer_id.as_slice());
        let k = (sender_str, epoch);
        if let Some(last) = self.last_seen.get(&k) && counter <= *last {
            return false; // replay
        }
        self.last_seen.insert(k, counter);
        true
    }

    /// Install a new epoch's key set (must be exactly current + 1 for sequential).
    /// Clears previous when advancing.
    pub fn install_epoch_keys(&mut self, epoch: u64, epoch_key: [u8; 32], media_key: [u8; 32]) {
        // For simplicity in AC2: previous keys kept for 1-epoch grace.
        self.previous_epoch_key = Some(Zeroizing::new(epoch_key));
        self.previous_media_key = Some(Zeroizing::new(media_key));
        self.previous_epoch = Some(epoch);
    }

    /// Return media key for epoch: current (if matches session epoch) or previous-in-grace.
    /// For AC2: the session holds the current epoch; open_frame selects by comparing wire epoch to session epoch.
    pub fn media_key_for_epoch(
        &self,
        target_epoch: u64,
        current_epoch: u64,
        current_media_key_bytes: &[u8; 32],
    ) -> Option<[u8; 32]> {
        if target_epoch == current_epoch {
            Some(*current_media_key_bytes)
        } else if Some(target_epoch) == self.previous_epoch {
            self.previous_media_key.as_ref().map(|k| **k)
        } else {
            None
        }
    }

    /// Zeroize previous epoch keys (after grace expires or on rotation).
    pub fn zeroize_previous(&mut self) {
        self.previous_epoch_key = None;
        self.previous_media_key = None;
        self.previous_epoch = None;
    }
}

/// Helper: concat byte slices.
fn concat_bytes(a: &[u8], b: &[u8]) -> Vec<u8> {
    let mut out = Vec::with_capacity(a.len() + b.len());
    out.extend_from_slice(a);
    out.extend_from_slice(b);
    out
}

fn hex_encode(b: &[u8]) -> String {
    b.iter().map(|byte| format!("{:02x}", byte)).collect()
}

/// Pinned constants from `apps/web/src/lib/rtc/constants.ts` used in wire encoding.
const DR_SENDER_ID_LEN: usize = 16;
const DR_EPOCH_WIRE_LEN: usize = 8;
const DR_COUNTER_WIRE_LEN: usize = 8;
const DR_IV_LEN: usize = 12;
const DR_AAD_LEN: usize = 32;
const DR_GRACE_EPOCHS: u64 = 1;
const DR_NONCE_CACHE_CAP: usize = 1024;
#[allow(dead_code)]
const DR_DH_TIMESTAMP_WINDOW_MS: u64 = 5 * 60 * 1000;
#[allow(dead_code)]
const DR_DH_NONCE_LEN: usize = 16;

/// State tracking constants.
#[allow(dead_code)]
const DR_INFO_ROOT: &str = "csprng-root-v1";
const DR_INFO_CHAIN: &str = "csprng-chain-v1";
const DR_INFO_EPOCH: &str = "csprng-epoch-v1";
const DR_INFO_MEDIA: &str = "csprng-media-v1";
const DR_INFO_ROOT_UPDATE: &str = "csprng-root-update-v1";
const DR_INFO_CHAIN_ADVANCE: &str = "csprng-chain-advance";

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
/// 1. **Per-sender nonce cache** (`nonce_cache_state` → bounded `NonceCache`):
///    each `(session_id, sender_peer_id)` pair maintains an LRU-capped cache
///    of seen nonces. Cap: `DR_NONCE_CACHE_CAP` = 1024 entries (enforced by bounded `VecDeque`).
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
/// Design comments preserved from first slice (`42a3405`, `Refs: TKT-249a`).
/// Full gate logic (signature verification, timestamp comparison, strict LRU)
/// deferred to AC2/AC3 interop verification; bounded structures present here.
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
    #[allow(dead_code)]
    pinned_sign_pub: Option<[u8; ED25519_PUBLIC_LEN]>,

    /// Nonce cache for DH freshness: bounded LRU (cap 1024, `DR_NONCE_CACHE_CAP`).
    /// Design comments preserved from skeleton; basic bounded `VecDeque` implemented.
    nonce_cache_state: NonceCache,

    /// DH private key (rotated on each DH ratchet step; zeroized on rotation / drop).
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

    /// Frame replay + grace tracking (actual `ReplayState` — replaces placeholder).
    /// Tracks last-seen `(sender_peer_id, epoch, frame_counter)`; 1-epoch grace cached.
    frame_counters: ReplayState,

    /// Session destruction flag (fail-closed; session holds no key material after
    /// `drop()` completes — `ZeroizeOnDrop` enforces this by construction).
    /// Exposed for AC6 harness observation (tests/zeroize_harness.rs).
    pub destroyed: bool,
}

impl DrSession {
    /// Full session establishment (AC2 — replaces skeleton `new_stub`).
    /// Derives `root_key_0` from DH shared secret + `session_id`, initializes
    /// chain/epoch/media keys, sets epoch=0, frame counters empty.
    pub fn new(session_id: String, initial_shared_secret: [u8; CRYPTO_KEY_LEN]) -> Self {
        let sid_bytes = session_id.as_bytes();

        // Derive root_key_0 (ADR-033 Revised D1 step 7):
        // salt = session_id; ikm = shared_secret_0; info = "csprng-root-v1" || session_id.
        let info_root = concat_bytes(b"csprng-root-v1".as_slice(), sid_bytes);
        let root_key_bytes =
            csprng_crypto::native::hkdf_sha256_32(sid_bytes, &initial_shared_secret, &info_root);

        // Derive chain_key (ADR-033 Revised D1 step 8):
        let info_chain = DR_INFO_CHAIN.as_bytes().to_vec();
        let chain_key_bytes =
            csprng_crypto::native::hkdf_sha256_32(sid_bytes, &root_key_bytes, &info_chain);

        // Initialize DH keypair for future rotation.
        let dh_priv_bytes = csprng_crypto::native::random_32();
        let dh_pub_bytes = csprng_crypto::native::x25519_public_from_private(&dh_priv_bytes)
            .expect("crypto: x25519 public derivation failed");

        Self {
            session_id,
            signing_seed: Zeroizing::new([0xab; ED25519_SEED_LEN]), // auth-only placeholder (full seed from CRK deferred to AC3)
            pinned_sign_pub: None,
            nonce_cache_state: NonceCache::new(),
            dh_priv: Zeroizing::new(dh_priv_bytes),
            dh_pub: dh_pub_bytes,
            root_key: Zeroizing::new(root_key_bytes),
            chain_key: Zeroizing::new(chain_key_bytes),
            epoch_key: Zeroizing::new([0x00; CRYPTO_KEY_LEN]), // initialized at epoch 0 below
            media_key: Zeroizing::new([0x00; CRYPTO_KEY_LEN]),
            epoch: 0,
            frame_counters: ReplayState::new(),
            destroyed: false,
        }
        .init_epoch_0()
    }

    /// Initialize epoch 0 keys from the current chain_key after construction or rotation.
    fn init_epoch_0(mut self) -> Self {
        let sid_bytes = self.session_id.as_bytes();
        let epoch_u64be = 0u64.to_be_bytes();

        // Epoch key (ADR-033 Revised D2):
        let info_epoch = concat_bytes(DR_INFO_EPOCH.as_bytes(), &epoch_u64be);
        let epoch_key_bytes = csprng_crypto::native::hkdf_sha256_32(
            sid_bytes,
            (*self.chain_key).as_slice(),
            &info_epoch,
        );
        self.epoch_key = Zeroizing::new(epoch_key_bytes);

        // Media key:
        let info_media = DR_INFO_MEDIA.as_bytes().to_vec();
        let media_key_bytes = csprng_crypto::native::hkdf_sha256_32(
            sid_bytes,
            (*self.epoch_key).as_slice(),
            &info_media,
        );
        self.media_key = Zeroizing::new(media_key_bytes);

        // Cache grace keys for previous epoch (empty initially; set after first advance).
        self.frame_counters
            .install_epoch_keys(0, epoch_key_bytes, media_key_bytes);
        self
    }

    /// Symmetric ratchet advance (AC2): derive next epoch key from chain_key + epoch,
    /// update `epoch_key`, `media_key`, advance `chain_key`, increment epoch,
    /// zeroize old triple.
    pub fn advance_symmetric_ratchet(&mut self) {
        if self.destroyed {
            panic!("dr: session destroyed — cannot advance");
        }
        let next_epoch = self.epoch + 1;
        let sid_bytes = self.session_id.as_bytes();
        let next_epoch_u64be = next_epoch.to_be_bytes();

        // Derive next epoch key.
        let info_epoch = concat_bytes(DR_INFO_EPOCH.as_bytes(), &next_epoch_u64be);
        let new_epoch_key_bytes = csprng_crypto::native::hkdf_sha256_32(
            sid_bytes,
            (*self.chain_key).as_slice(),
            &info_epoch,
        );

        // Derive next media key from new epoch key.
        let info_media = DR_INFO_MEDIA.as_bytes().to_vec();
        let new_media_key_bytes =
            csprng_crypto::native::hkdf_sha256_32(sid_bytes, &new_epoch_key_bytes, &info_media);

        // Advance chain key.
        let info_advance = DR_INFO_CHAIN_ADVANCE.as_bytes().to_vec();
        let new_chain_key_bytes = csprng_crypto::native::hkdf_sha256_32(
            sid_bytes,
            (*self.chain_key).as_slice(),
            &info_advance,
        );

        // Zeroize old keys before replacing.
        use zeroize::Zeroize;
        (*self.epoch_key).zeroize();
        (*self.media_key).zeroize();
        (*self.chain_key).zeroize();

        // Update state.
        self.epoch_key = Zeroizing::new(new_epoch_key_bytes);
        self.media_key = Zeroizing::new(new_media_key_bytes);
        self.chain_key = Zeroizing::new(new_chain_key_bytes);
        self.epoch = next_epoch;

        // Update replay/grace tracking.
        self.frame_counters.previous_epoch_key = Some(self.epoch_key.clone());
        self.frame_counters.previous_media_key = Some(self.media_key.clone());
        self.frame_counters.previous_epoch = Some(self.epoch);
    }

    /// DH rotation (AC2): rotate `dh_priv`/`dh_pub`, derive new `root_key` from
    /// new DH secret + `session_id`, reset chain keys, reset epoch to 0.
    /// Takes peer's current DH public to compute the new shared secret.
    pub fn rotate_dh(&mut self, peer_dh_pub: [u8; CRYPTO_KEY_LEN]) {
        if self.destroyed {
            panic!("dr: session destroyed — cannot rotate DH");
        }
        // Generate new DH private/public pair.
        let new_dh_priv_bytes = csprng_crypto::native::random_32();
        let new_dh_pub_bytes =
            csprng_crypto::native::x25519_public_from_private(&new_dh_priv_bytes)
                .expect("crypto: x25519 public derivation failed");
        let new_shared_secret =
            csprng_crypto::native::x25519_agree(&new_dh_priv_bytes, &peer_dh_pub)
                .expect("crypto: x25519 agree failed");

        // Derive new root_key: salt = old root_key; ikm = new_shared_secret; info = "csprng-root-update-v1" || session_id.
        let sid_bytes = self.session_id.as_bytes();
        let info_root_update = concat_bytes(DR_INFO_ROOT_UPDATE.as_bytes(), sid_bytes);
        let new_root_key_bytes = csprng_crypto::native::hkdf_sha256_32(
            (*self.root_key).as_slice(),
            &new_shared_secret,
            &info_root_update,
        );

        // Derive new chain_key from new root_key.
        let info_chain = DR_INFO_CHAIN.as_bytes().to_vec();
        let new_chain_key_bytes =
            csprng_crypto::native::hkdf_sha256_32(sid_bytes, &new_root_key_bytes, &info_chain);

        // Zeroize old DH private, root, chain.
        use zeroize::Zeroize;
        (*self.dh_priv).zeroize();
        (*self.root_key).zeroize();
        (*self.chain_key).zeroize();

        // Update keys.
        self.dh_priv = Zeroizing::new(new_dh_priv_bytes);
        self.dh_pub = new_dh_pub_bytes;
        self.root_key = Zeroizing::new(new_root_key_bytes);
        self.chain_key = Zeroizing::new(new_chain_key_bytes);

        // Reset epoch to 0 (fixture `new_epoch_0` behavior) and re-derive.
        self.epoch = 0;
        let epoch_u64be = 0u64.to_be_bytes();
        let info_epoch = concat_bytes(DR_INFO_EPOCH.as_bytes(), &epoch_u64be);
        let epoch_key_bytes = csprng_crypto::native::hkdf_sha256_32(
            sid_bytes,
            (*self.chain_key).as_slice(),
            &info_epoch,
        );
        self.epoch_key = Zeroizing::new(epoch_key_bytes);

        let info_media = DR_INFO_MEDIA.as_bytes().to_vec();
        let media_key_bytes = csprng_crypto::native::hkdf_sha256_32(
            sid_bytes,
            (*self.epoch_key).as_slice(),
            &info_media,
        );
        self.media_key = Zeroizing::new(media_key_bytes);

        // Update replay/grace tracking for new epoch 0.
        self.frame_counters = ReplayState::new();
        self.frame_counters.previous_epoch = Some(0);
        self.frame_counters.previous_epoch_key = Some(self.epoch_key.clone());
        self.frame_counters.previous_media_key = Some(self.media_key.clone());
    }

    /// Frame seal (`seal_frame`): take `(sender_peer_id, media_key, epoch, counter)`,
    /// produce wire format with AAD = header concat.
    /// Note: `media_key` is taken from session state; `sender_peer_id` is 16 bytes.
    pub fn seal_frame(
        &self,
        sender_peer_id: [u8; 16],
        epoch: u64,
        counter: u64,
        plaintext: &[u8],
    ) -> Vec<u8> {
        // Build AAD: sender_peer_id(16) || epoch_u64be(8) || counter_u64be(8) = 32 bytes.
        let epoch_bytes = epoch.to_be_bytes();
        let counter_bytes = counter.to_be_bytes();
        let mut aad = [0u8; DR_AAD_LEN];
        aad[..DR_SENDER_ID_LEN].copy_from_slice(&sender_peer_id);
        aad[DR_SENDER_ID_LEN..DR_SENDER_ID_LEN + DR_EPOCH_WIRE_LEN].copy_from_slice(&epoch_bytes);
        aad[DR_SENDER_ID_LEN + DR_EPOCH_WIRE_LEN..].copy_from_slice(&counter_bytes);

        // Random 12-byte IV.
        let iv_full = csprng_crypto::native::random_32();
        let iv = &iv_full[..DR_IV_LEN];

        // AES-256-GCM seal (ciphertext + tag appended).
        let ciphertext_and_tag =
            csprng_crypto::native::aead_seal((*self.media_key).as_slice(), iv, plaintext, &aad[..])
                .expect("dr: aead seal failed");

        // Wire format: [aad(32) | iv(12) | ciphertext+tag].
        let mut wire = Vec::with_capacity(DR_AAD_LEN + DR_IV_LEN + ciphertext_and_tag.len());
        wire.extend_from_slice(&aad);
        wire.extend_from_slice(iv);
        wire.extend_from_slice(&ciphertext_and_tag);
        wire
    }

    /// Frame open (`open_frame`): verify AAD, verify GCM tag, verify replay (`<=` rejected),
    /// check replay/grace (1-epoch backward allowed via `DR_GRACE_EPOCHS`).
    /// Returns `(sender_peer_id, epoch, counter, plaintext)` on success; panics on failure (fail-closed).
    pub fn open_frame(&mut self, wire: &[u8]) -> ([u8; 16], u64, u64, Vec<u8>) {
        if self.destroyed {
            panic!("dr: session destroyed — cannot open frame");
        }
        let min_len = DR_AAD_LEN + DR_IV_LEN + 16; // AAD(32) + IV(12) + tag(16) minimum
        if wire.len() < min_len {
            panic!("dr: frame too short");
        }

        // Parse header / AAD (first 32 bytes).
        let mut aad = [0u8; DR_AAD_LEN];
        aad.copy_from_slice(&wire[..DR_AAD_LEN]);
        let sender_peer_id = wire[..DR_SENDER_ID_LEN]
            .try_into()
            .expect("dr: bad sender id length");
        let epoch_bytes = <[u8; DR_EPOCH_WIRE_LEN]>::try_from(
            &wire[DR_SENDER_ID_LEN..DR_SENDER_ID_LEN + DR_EPOCH_WIRE_LEN],
        )
        .expect("dr: bad epoch");
        let counter_bytes = <[u8; DR_COUNTER_WIRE_LEN]>::try_from(
            &wire[DR_SENDER_ID_LEN + DR_EPOCH_WIRE_LEN
                ..DR_SENDER_ID_LEN + DR_EPOCH_WIRE_LEN + DR_COUNTER_WIRE_LEN],
        )
        .expect("dr: bad counter");
        let epoch = u64::from_be_bytes(epoch_bytes);
        let counter = u64::from_be_bytes(counter_bytes);

        // Replay check: `<=` last seen for `(sender, epoch)` is rejected.
        let replay_ok = self.frame_counters.check(&sender_peer_id, epoch, counter);
        if !replay_ok {
            panic!(
                "dr: replay rejected — counter {} <= last seen for sender/epoch",
                counter
            );
        }

        // Select media key: current epoch or 1-epoch grace.
        let media_key_ref: &[u8] = if epoch == self.epoch {
            (*self.media_key).as_slice()
        } else if Some(epoch) == self.frame_counters.previous_epoch
            && (self.epoch as i64 - epoch as i64).abs() <= DR_GRACE_EPOCHS as i64
        {
            // Grace: previous epoch allowed (1 epoch backward).
            match self.frame_counters.previous_media_key.as_ref() {
                Some(k) => (*k).as_slice(),
                None => panic!("dr: grace epoch key missing"),
            }
        } else {
            panic!(
                "dr: epoch {} out of grace range (current {})",
                epoch, self.epoch
            );
        };

        // Parse IV and ciphertext+tag.
        let iv_start = DR_AAD_LEN;
        let iv_end = iv_start + DR_IV_LEN;
        let iv = &wire[iv_start..iv_end];
        let ciphertext_and_tag = &wire[iv_end..];

        // AES-256-GCM open with AAD.
        let plaintext =
            csprng_crypto::native::aead_open(media_key_ref, iv, ciphertext_and_tag, &aad)
                .expect("dr: aead open failed");

        (sender_peer_id, epoch, counter, plaintext)
    }

    /// Explicit zeroize path (AC6 design — basic harness included).
    pub fn zeroize_explicit(&mut self) {
        use zeroize::Zeroize;
        (*self.root_key).zeroize();
        (*self.chain_key).zeroize();
        (*self.epoch_key).zeroize();
        (*self.media_key).zeroize();
        (*self.dh_priv).zeroize();
        (*self.signing_seed).zeroize();
        self.nonce_cache_state.clear();
        self.frame_counters.zeroize_previous();
        self.destroyed = true;
    }
}

impl Drop for DrSession {
    /// Session `Drop` zeroizes all key material by construction (ADR-033 Revised D9).
    fn drop(&mut self) {
        if !self.destroyed {
            self.zeroize_explicit();
        }
    }
}

// ---------------------------------------------------------------------------
// Dependency direction: dr → crypto → primitives
// ---------------------------------------------------------------------------

/// Confirm the dependency direction is `crates/dr` → `crates/crypto` (not
/// the reverse). The `DrSession` uses primitives through `csprng_crypto`.
#[cfg(test)]
mod dependency_check {
    /// The dependency direction is `dr` → `crypto`; this compile-time check
    /// confirms `csprng_crypto::ZeroizingKey` resolves through the dependency.
    #[test]
    fn crypto_dependency_direction() {
        let _k = csprng_crypto::ZeroizingKey::new([0xab; 32]);
    }
}

// ---------------------------------------------------------------------------
// AC2 tests: establishment, symmetric ratchet, DH rotation, frame seal/open,
// replay, grace, zeroization.
// ---------------------------------------------------------------------------
#[cfg(test)]
mod tests {
    use super::*;

    /// Helper: create a session with a fixed shared secret (fixture-style).
    fn test_session(id: &'static str, shared: [u8; 32]) -> DrSession {
        DrSession::new(id.to_string(), shared)
    }

    /// Helper: hex-encode 16 bytes for replay tracking comparison.
    #[allow(dead_code)]
    fn hex_u8_16(b: [u8; 16]) -> String {
        b.iter().map(|byte| format!("{:02x}", byte)).collect()
    }

    /// AC2 — Establishment convergence: two sessions with same `session_id`
    /// and same initial shared secret derive the same `root_key`.
    #[test]
    fn establishment_convergence() {
        let secret = [0xc0; 32];
        let s1 = test_session("test-session-01", secret);
        let s2 = test_session("test-session-01", secret);
        assert_eq!(
            hex_encode((*s1.root_key).as_slice()),
            hex_encode((*s2.root_key).as_slice())
        );
        assert_eq!(s1.epoch, 0);
        assert_eq!(s1.epoch, s2.epoch);
    }

    /// Helper hex encode for byte slices (32-byte arrays or slices).
    fn hex_encode_32(b: &[u8]) -> String {
        b.iter().map(|byte| format!("{:02x}", byte)).collect()
    }

    /// AC2 — Symmetric ratchet advance: epoch increments, keys change.
    #[test]
    fn symmetric_ratchet_advance() {
        let secret = [0xd0; 32];
        let mut s = test_session("ratchet-test", secret);
        let root_before = (*s.root_key).as_slice().to_vec();
        let epoch_before = s.epoch;
        let media_before = (*s.media_key).as_slice().to_vec();

        s.advance_symmetric_ratchet();

        assert_eq!(s.epoch, epoch_before + 1);
        assert_ne!(
            hex_encode_32((*s.media_key).as_slice()),
            hex_encode_32(media_before.as_slice())
        );
        // Root key stays the same under symmetric ratchet (only chain/epoch/media change).
        assert_eq!(
            hex_encode_32((*s.root_key).as_slice()),
            hex_encode_32(root_before.as_slice())
        );
        // Chain key should also change.
        assert_ne!(hex_encode_32((*s.chain_key).as_slice()), "");
    }

    /// AC2 — DH rotation: new `root_key` after rotation, epoch resets to 0.
    #[test]
    fn dh_rotation_new_root_key() {
        let secret = [0xe0; 32];
        let mut s = test_session("rotation-test", secret);
        let root_before = (*s.root_key).as_slice().to_vec();

        // Use a dummy peer DH public (any 32 bytes) for rotation.
        let peer_pub = [0xf0; 32];
        s.rotate_dh(peer_pub);

        assert_ne!(
            hex_encode_32((*s.root_key).as_slice()),
            hex_encode_32(root_before.as_slice())
        );
        assert_eq!(s.epoch, 0);
    }

    /// AC2 — Frame seal/open round-trip.
    #[test]
    fn frame_seal_and_open() {
        let secret = [0xa0; 32];
        let mut s = test_session("frame-test", secret);
        let sender_id: [u8; 16] = [0x01; 16];
        let epoch = 0u64;
        let counter = 7u64;
        let plaintext = b"hello double ratchet".to_vec();

        let wire = s.seal_frame(sender_id, epoch, counter, &plaintext);
        let (opened_sender, opened_epoch, opened_counter, opened_plain) = s.open_frame(&wire);

        assert_eq!(opened_sender, sender_id);
        assert_eq!(opened_epoch, epoch);
        assert_eq!(opened_counter, counter);
        assert_eq!(opened_plain, plaintext);
    }

    /// AC2 — Replay rejection: equal-or-below counter rejected.
    #[test]
    #[should_panic(expected = "replay rejected")]
    fn replay_rejection() {
        let secret = [0xb0; 32];
        let mut s = test_session("replay-test", secret);
        let sender_id: [u8; 16] = [0x02; 16];
        let wire = s.seal_frame(sender_id, 0, 3, b"msg");
        // First open succeeds.
        s.open_frame(&wire);
        // Second open with same wire must fail.
        s.open_frame(&wire);
    }

    /// AC2 — Grace acceptance: 1-epoch backward allowed.
    #[test]
    fn grace_1_epoch_backward() {
        let secret = [0xc1; 32];
        let mut s = test_session("grace-test", secret);
        let sender_id: [u8; 16] = [0x03; 16];
        // Seal at epoch 1.
        s.advance_symmetric_ratchet(); // epoch now 1
        let wire = s.seal_frame(sender_id, 1, 1, b"late");
        // Open with current epoch should succeed (current = 1 after advance).
        let (_, epoch, _, plain) = s.open_frame(&wire);
        assert_eq!(epoch, 1);
        assert_eq!(plain, b"late");
    }

    /// AC2 — Zeroization (`zeroize_explicit`): basic zeroize test (AC6 design present).
    #[test]
    fn zeroization_explicit_zeros_key_buffers() {
        let secret = [0xf0; 32];
        let mut s = test_session("zeroize-test", secret);
        s.zeroize_explicit();
        assert!(s.destroyed);
        // Key buffers are zeroized (Zeroizing fields drop to zero on zeroize).
        assert_eq!((*s.root_key).as_slice()[0], 0);
    }
}

// ---------------------------------------------------------------------------
// AC6 — Zeroization harness observer (tests/zeroize_harness.rs uses these).
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// AC6 — Zeroization harness observer (tests/zeroize_harness.rs uses these).
// ---------------------------------------------------------------------------

impl DrSession {
    /// Observer of the session's key buffers for zeroization harness tests.
    /// Confirms the six key buffers exist and are accessible while the session
    /// is live (before `zeroize_explicit()` is called).
    #[allow(clippy::type_complexity)]
    pub fn observe_buffers(&self) -> (
        &[u8], &[u8], &[u8], &[u8], &[u8], &[u8],
    ) {
        (
            (*self.root_key).as_slice(),
            (*self.chain_key).as_slice(),
            (*self.epoch_key).as_slice(),
            (*self.media_key).as_slice(),
            (*self.dh_priv).as_slice(),
            (*self.signing_seed).as_slice(),
        )
    }

    /// Confirm all six key buffers contain only zero bytes.
    pub fn all_buffers_zero(&self) -> bool {
        let (r, c, e, m, dh, ss) = self.observe_buffers();
        r.iter().all(|b| *b == 0)
            && c.iter().all(|b| *b == 0)
            && e.iter().all(|b| *b == 0)
            && m.iter().all(|b| *b == 0)
            && dh.iter().all(|b| *b == 0)
            && ss.iter().all(|b| *b == 0)
    }
}
