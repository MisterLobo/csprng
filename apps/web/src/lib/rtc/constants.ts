/**
 * Pinned 1-1 Double Ratchet constants (TKT-248a, 2026-10-08).
 *
 * Every `verify`-tagged number in ADR-033 Amendment 1 (Revised D1, D2, D9)
 * that this lane consumes is redeemed here: the value, the unit, and the
 * pointer to the reasoning live in this ticket's decision log (AC5); this
 * file carries the numbers the chain, ratchet, frame, and reconnect modules
 * consume. Suites run small fixture values through the SAME code path via
 * constructor params defaulting to these pins (construction identity is
 * stated in the ticket's Risks, never re-proven per suite).
 */

/** Symmetric ratchet: production frames-per-epoch N (ADR proposes 300). */
export const DR_EPOCH_FRAMES = 300;

/** DH ratchet periodic fallback: production epochs-per-rotation M. */
export const DR_ROTATE_EVERY_EPOCHS = 60;

/** DH-exchange nonce cache: bounded LRU cap (entries past the freshness window expire). */
export const DR_NONCE_CACHE_CAP = 1024;

/** DH-exchange nonce length in bytes (16-byte random per exchange). */
export const DR_DH_NONCE_LEN = 16;

/** DH-exchange timestamp freshness window in milliseconds (±5 minutes). */
export const DR_DH_TIMESTAMP_WINDOW_MS = 5 * 60 * 1000;

/**
 * DH-exchange failure: consecutive failures that terminate the session.
 * Failures 1-4 schedule a retry with `DR_DH_BACKOFF_MS[failure - 1]`; the
 * 5th consecutive failure terminates (fail-closed, no further wait — the
 * ADR schedule's 16 s tail step is the wait we skip by terminating).
 */
export const DR_DH_MAX_FAILURES = 5;

/** Backoff waits actually scheduled before retries 1-4 (milliseconds). */
export const DR_DH_BACKOFF_MS: readonly number[] = [1000, 2000, 4000, 8000];

/** Clamp for any computed DH backoff (defense in depth if MAX is raised). */
export const DR_DH_BACKOFF_MAX_MS = 32000;

/** Frame wire: 16-byte UUIDv4 sender id (raw bytes, no string form). */
export const DR_SENDER_ID_LEN = 16;

/** Frame wire: epoch as 8-byte big-endian u64. */
export const DR_EPOCH_WIRE_LEN = 8;

/** Frame wire: frame counter as 8-byte big-endian u64. */
export const DR_COUNTER_WIRE_LEN = 8;

/** Frame wire: 12-byte random IV for AES-256-GCM. */
export const DR_IV_LEN = 12;

/** Frame AAD: fixed 32-byte concat sender(16) || epoch_u64be(8) || counter_u64be(8). */
export const DR_AAD_LEN = 32;

/** AES-256-GCM tag length in bytes (appended to the ciphertext). */
export const DR_GCM_TAG_LEN = 16;

/** Late-frame grace: previous-epoch keys are cached for exactly 1 epoch. */
export const DR_GRACE_EPOCHS = 1;

/** Ed25519 seed length in bytes (RFC 8032 private key). */
export const DR_ED_SEED_LEN = 32;

/** Ed25519 public key length in bytes. */
export const DR_ED_PUBLIC_LEN = 32;

/** Ed25519 signature length in bytes. */
export const DR_ED_SIG_LEN = 64;

/** HKDF info label: initial root key. */
export const DR_INFO_ROOT = 'csprng-root-v1';

/** HKDF info label: chain key from a root key. */
export const DR_INFO_CHAIN = 'csprng-chain-v1';

/** HKDF info label: epoch key from a chain key (suffixed with epoch_u64be). */
export const DR_INFO_EPOCH = 'csprng-epoch-v1';

/** HKDF info label: media key from an epoch key. */
export const DR_INFO_MEDIA = 'csprng-media-v1';

/** HKDF info label: rotated root key (suffixed with session_id). */
export const DR_INFO_ROOT_UPDATE = 'csprng-root-update-v1';

/** HKDF info label: symmetric chain advance. */
export const DR_INFO_CHAIN_ADVANCE = 'csprng-chain-advance';

/** HKDF info label: per-session Ed25519 signing seed from the CRK. */
export const DR_INFO_DH_AUTH = 'csprng-dh-auth-v1';

/** HKDF info label: small-group root key (suffixed with session_id; R3 parity). */
export const DR_GROUP_INFO_ROOT = 'csprng-group-root-v1';

/** HKDF info label: small-group chain key (R3 parity; mirrors the 1-1 chain row). */
export const DR_GROUP_INFO_CHAIN = 'csprng-group-chain-v1';
