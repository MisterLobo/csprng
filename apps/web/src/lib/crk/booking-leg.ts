/**
 * Booking-leg DHKE crypto (TKT-125b, 2026-10-06).
 *
 * The booking leg, end-to-end, against pins that already exist — this module
 * INHERITS every value it uses and INVENTS none:
 *
 * - X25519 (RFC 7748 §6, `docs/adr/ADR-026-recording-key-hierarchy.md:211`),
 *   HKDF-SHA256 L=32 (`:209`), AES-256-GCM with a 96-bit nonce and a 128-bit
 *   tag (`:210`), and the CSPRNG (`:214`) all come from the crypto-only WASM
 *   module through {@link CryptoBackend}. There is NO curve arithmetic, no
 *   HKDF, and no AEAD in TypeScript in this file — every byte of crypto is
 *   produced by the module that ships.
 * - `booking_key` is ADR-026:217 registry row 4 verbatim:
 *   `HKDF-SHA256`, IKM = the raw 32 B X25519 DH output, salt = a 32 B CSPRNG
 *   `dh_salt` per booking (non-secret), output 32 B. The `info` tuple is
 *   built by the EXISTING {@link buildBookingKeyInfo}
 *   (`ceremony.ts:325-339`) — the pub sort and the five `lp()` fields under
 *   `LP(x) = u32be(len(x)) || x` (ADR-026:216). **No second length-prefix
 *   encoder exists in this file, by construction**: a parallel encoder is
 *   the one way the consumer side and the provider side can silently
 *   diverge, and then every decryption fails with a generic error that reads
 *   like corruption.
 * - The raw DH output is the HKDF **IKM**, never a key (ADR-026:112). The
 *   only way to obtain a {@link BookingKey} is through
 *   {@link deriveBookingKeyConsumerSide} / {@link deriveBookingKeyProviderSide},
 *   so raw DH bytes cannot be handed to the seal path structurally, and the
 *   module enforces that at runtime with a private provenance registry
 *   ({@link assertDerivedBookingKey}).
 * - The AEAD AAD for `ciphertext_ephemeral` is the SAME pinned row-4 tuple
 *   (`buildBookingKeyInfo`), reusing the one encoder. No booking-leg AAD
 *   token is pinned anywhere, and minting one would be exactly the
 *   unpinned-label class that row 5/row 6's tokens exist to avoid — see the
 *   ticket's decision log.
 *
 * **NOT in this file, deliberately:**
 * - The provider long-term PRIVKEY is generated and its pubkey derived, and
 *   the privkey IS wrapped under the derived provider KEK (registry row 7,
 *   TKT-125d — parent decision log line 254, ACCEPTED). The wrap is
 *   implemented in {@link wrapProviderLongTermPrivkey} and delegates to
 *   `provider-kek.ts` for the derivation and AEAD.
 * - `ciphertext_lt` IS produced here (Phase 1 of TKT-051p) via
 *   `sealOwnDataCiphertext`, using the row-8 own-data key; it is also
 *   carried through the flow as the recovery copy TKT-146 R1 protects.
 * - There is no verify-provider-pubkey-before-DH step. The mechanism is an
 *   undecided security choice (the parent's Flow-3 step 2 says "security
 *   reviews"); shipping it without one is a NAMED gap, not an oversight.
 * - No transport, no persistence, no endpoint, and no JS fallback.
 */

/* ------------------------------------------------------------------ */
/* Pins re-exported so a caller cannot construct them from elsewhere    */
/* ------------------------------------------------------------------ */

import type { CryptoBackend } from './wasm-crypto';
import {
  bytesToBase64,
  buildBookingKeyInfo,
  buildWrapKid,
  concatBytes,
  freshNonce12,
  lp,
  utf8Bytes,
} from './ceremony';
import { deriveProviderKek, wrapProviderPrivkey } from './provider-kek';

/**
 * AEAD + handoff identifiers. `AES-256-GCM` is the ADR-026:210 final and the
 * same constant the CRK handoff contract uses, restated here so a booking
 * envelope is self-describing without importing the identity-leg module's
 * semantics into it.
 */
export const BOOKING_CIPHERTEXT_ALG = 'AES-256-GCM' as const;
export const BOOKING_CIPHERTEXT_VERSION = 1 as const;

/* ------------------------------------------------------------------ */
/* Shape guards — generic errors, never an echo of any value            */
/* ------------------------------------------------------------------ */

/** X25519 scalars, publics, the `dh_salt`, and every HKDF/AEAD key: 32 B. */
const X25519_BYTES = 32;
/** AES-256-GCM nonce: 96 bits (ADR-026:116, ADR-026:210). */
const AEAD_NONCE_BYTES = 12;

/**
 * Shape guard: the value is bytes at all.
 *
 * **Every failure message in this file is generic** — it names the FIELD,
 * never the value, and never distinguishes wrong-key from corrupt from
 * missing. That is the no-oracle property this module exists for, and it is
 * why no guard here reports a length, an offset, or a comparison result.
 */
function assertBytes(name: string, v: unknown): asserts v is Uint8Array {
  if (!(v instanceof Uint8Array)) {
    throw new Error(`booking: invalid ${name}`);
  }
}

/**
 * Shape guard: bytes of EXACTLY `len`.
 *
 * The expected length is a PARAMETER, never an assumed one. A single
 * "assert this is 32 B" helper was previously applied to three values that
 * are not keys and are not 32 B — a 12 B AEAD nonce, and an AEAD *ciphertext*
 * whose length is `plaintext + 16` by construction (ADR-026:210). Every valid
 * non-empty payload was therefore rejected, and the guard directly above the
 * correct 12-byte nonce check contradicted it. Sizes now live at the call
 * site with a named constant, so a wrong expectation is visible where the
 * value is produced rather than hidden inside a helper's default.
 */
function assertBytesLen(
  name: string,
  v: unknown,
  len: number,
): asserts v is Uint8Array {
  assertBytes(name, v);
  if (v.length !== len) {
    throw new Error(`booking: invalid ${name}`);
  }
}

/**
 * Guard the shared DH context BEFORE any agreement happens.
 *
 * ORDER matters here, and it is load-bearing: a malformed `dh_salt` used to
 * reach `x25519Agree` first, which then failed with `booking: agreement
 * failed` — a message that reads like a key problem while the actual fault is
 * a shape problem. Checking the context up front makes a bad salt surface as
 * a bad salt. The message is still generic (the field name only), so nothing
 * about *which* check failed in a way that separates attack classes leaks.
 */
function assertBookingKeyContext(ctx: BookingKeyContext): void {
  assertBytesLen('dhSalt', ctx.dhSalt, X25519_BYTES);
  assertBytesLen(
    'consumerEphemeralPubkey',
    ctx.consumerEphemeralPubkey,
    X25519_BYTES,
  );
  assertBytesLen(
    'providerLongtermPubkey',
    ctx.providerLongtermPubkey,
    X25519_BYTES,
  );
  if (typeof ctx.bookingId !== 'string' || ctx.bookingId.length === 0) {
    throw new Error('booking: invalid bookingId');
  }
}

/* ------------------------------------------------------------------ */
/* 1. Keypair lifecycle (both roles, one construction)                 */
/* ------------------------------------------------------------------ */

/**
 * An X25519 keypair whose public half was **derived by the WASM module from
 * the private half it holds**, never computed anywhere else. The private
 * half never leaves this module's caller by accident: {@link Keypair.privkey}
 * is documented as caller-held-in-memory-only, exactly as `CrkCeremonyResult.keys`
 * is in `ceremony.ts:522-530`.
 */
export interface Keypair {
  /** 32 B CSPRNG private scalar. Client-held, in memory only, never sent. */
  readonly privkey: Uint8Array;
  /** 32 B public key, DERIVED by `crypto_x25519_public_from_private`. */
  readonly pubkey: Uint8Array;
}

/**
 * Mint an X25519 keypair: private half from the WASM CSPRNG
 * (`crypto.getRandomValues` via ring `SystemRandom`, ADR-026:214), public
 * half DERIVED by the module (`crypto_x25519_public_from_private`, the
 * RFC 7748 §6 clamped base-multiply).
 *
 * Called twice per provider lifetime (`generateProviderLongTermKeypair`) and
 * once per booking (`generateEphemeralConsumerKeypair`); the roles differ in
 * their lifecycle, never in how a key is generated.
 */
export function mintX25519Keypair(backend: CryptoBackend): Keypair {
  const privkey = backend.random32();
  assertBytesLen('privkey', privkey, X25519_BYTES);
  let pubkey: Uint8Array;
  try {
    pubkey = backend.x25519PublicFromPrivate(privkey);
  } catch {
    // One generic failure. Never echo the key, and never hand back a
    // half-derived pair that a caller might treat as usable.
    throw new Error('booking: keypair generation failed');
  }
  assertBytesLen('pubkey', pubkey, X25519_BYTES);
  return { privkey, pubkey };
}

/** Provider long-term keypair: one per provider, held across bookings. */
export function generateProviderLongTermKeypair(
  backend: CryptoBackend,
): Keypair {
  return mintX25519Keypair(backend);
}

/**
 * Per-booking ephemeral consumer keypair. Fresh per booking by construction:
 * this function mints, it never caches, and the ephemeral handle refuses any
 * later derivation once it has been marked destroyed.
 */
export function generateEphemeralConsumerKeypair(
  backend: CryptoBackend,
): Keypair {
  return mintX25519Keypair(backend);
}

/**
 * Fresh 32 B `dh_salt` for one booking (registry row 4: "32 B CSPRNG per
 * booking, non-secret", stored in `bookings.dh_salt`). Drawn per booking, so
 * two bookings never share a salt even if their DH inputs repeated.
 */
export function freshDhSalt(backend: CryptoBackend): Uint8Array {
  const salt = backend.random32();
  assertBytesLen('dhSalt', salt, X25519_BYTES);
  return salt;
}

/* ------------------------------------------------------------------ */
/* 2. Provider long-term privkey WRAP — registry row 7 (TKT-125d)       */
/* ------------------------------------------------------------------ */

/**
 * Wrap the provider long-term privkey under the derived provider KEK
 * (registry row 7, TKT-125d — parent decision log line 254, ACCEPTED).
 *
 * The provider KEK is derived via `HKDF-SHA256(IKM = CRK, salt = kekSalt,
 * info = LP("csprng-provider-kek-v1") || LP(tenant) || LP(sub), L=32)` and
 * the privkey is wrapped via `AES-256-GCM` with a fresh 96-bit CSPRNG nonce
 * and the pinned AAD. The `kekSalt` is a 32 B CSPRNG per provider (drawn
 * by {@link freshKekSalt}), and the nonce is returned as a first-class value.
 *
 * The `crk` is the client root key (32 B, in-memory only). The `kekSalt` is
 * non-secret and is stored in `tenant_{id}.providers.kek_salt` (TKT-141
 * follow-on). The returned nonce is stored in
 * `tenant_{id}.providers.wrapped_privkey_nonce` (same TKT-141 follow-on).
 */
export function wrapProviderLongTermPrivkey(
  backend: CryptoBackend,
  crk: Uint8Array,
  kekSalt: Uint8Array,
  privkey: Uint8Array,
  tenantId: string,
  sub: string,
): { ct: Uint8Array; nonce: Uint8Array; wrapKid: string } {
  const providerKek = deriveProviderKek(backend, crk, kekSalt, tenantId, sub);
  return wrapProviderPrivkey(backend, providerKek, privkey, tenantId, sub);
}

/* ------------------------------------------------------------------ */
/* 3. booking_key derivation — both DH directions, one encoder          */
/* ------------------------------------------------------------------ */

/**
 * A derived booking key. **Not constructible from outside this module**: the
 * only producers are {@link deriveBookingKeyConsumerSide} and
 * {@link deriveBookingKeyProviderSide}, and {@link assertDerivedBookingKey}
 * refuses anything absent from the private provenance registry. That is what
 * makes ADR-026:112 ("Raw DH output is NEVER used directly as an AES key")
 * a structural property here rather than a comment: a caller cannot reach the
 * seal path with 32 raw DH bytes.
 */
export interface BookingKey {
  readonly bytes: Uint8Array;
}

/**
 * Provenance registry for derived booking keys. A `WeakSet` keyed on the key
 * object: entries die with the key, so nothing about the key is retained, and
 * membership cannot be forged because nothing outside this module adds to it.
 */
const derivedBookingKeys = new WeakSet<object>();

function registerBookingKey(bytes: Uint8Array): BookingKey {
  assertBytesLen('bookingKey', bytes, X25519_BYTES);
  const key: BookingKey = { bytes };
  derivedBookingKeys.add(key);
  return key;
}

/** Fail closed unless the value came from one of the two derive functions. */
export function assertDerivedBookingKey(k: unknown): asserts k is BookingKey {
  if (
    typeof k !== 'object' ||
    k === null ||
    !(k as BookingKey).bytes ||
    !derivedBookingKeys.has(k as object)
  ) {
    // Deliberately generic and value-free: this is the raw-DH-as-key guard,
    // and an error naming what the caller passed would leak it.
    throw new Error('booking: key is not a derived booking key');
  }
}

/** Inputs both sides share. `dhSalt` is non-secret; the DH output is not. */
export interface BookingKeyContext {
  /** Registry row 4's first `lp()` field. Never a slug or a human name. */
  readonly bookingId: string;
  /** 32 B CSPRNG per booking (`bookings.dh_salt`, registry row 4). */
  readonly dhSalt: Uint8Array;
  /** 32 B per-booking ephemeral consumer public key. */
  readonly consumerEphemeralPubkey: Uint8Array;
  /** 32 B provider long-term public key. */
  readonly providerLongtermPubkey: Uint8Array;
}

/**
 * The HKDF step, on its own, over a supplied raw DH output used as the IKM.
 *
 * Both {@link deriveBookingKeyConsumerSide} and
 * {@link deriveBookingKeyProviderSide} do their own DH and then land here, so
 * the two directions cannot diverge in `info` bytes, in salt handling, or in
 * what is passed as the IKM.
 *
 * Exported so the pinned vector B1 can be RE-PROVE'd through THIS module's
 * derivation code at the pinned inputs, rather than through a direct call to
 * `ceremony.ts`'s builder: an AC that says "the booking leg derives through
 * the same function" can only be checked by driving the booking leg's own
 * code. It takes the DH output as an **IKM** and returns a
 * {@link BookingKey}; it never accepts a key, and nothing it returns can be
 * forged as one (see {@link assertDerivedBookingKey}).
 */
export function deriveBookingKeyFromIkm(
  backend: CryptoBackend,
  ctx: BookingKeyContext,
  rawDhOutput: Uint8Array,
): BookingKey {
  assertBookingKeyContext(ctx);
  // The raw DH output is the IKM. 32 B by X25519 construction, and it is the
  // one value here that must never be a key (ADR-026:112) — so it is guarded
  // by shape and then used only as IKM.
  assertBytesLen('sharedSecret', rawDhOutput, X25519_BYTES);
  // The pinned encoder, called with the two publics in a fixed argument
  // order — it sorts them itself (`sortPubs`, ADR-026:216), so the consumer
  // and provider sides produce identical `info` bytes without either side
  // having to sort. That is the whole point of routing through it.
  const info = buildBookingKeyInfo(
    ctx.bookingId,
    ctx.consumerEphemeralPubkey,
    ctx.providerLongtermPubkey,
  );
  let out: Uint8Array;
  try {
    // IKM = the RAW DH bytes. Never the other way round (ADR-026:112).
    out = backend.hkdfSha256(ctx.dhSalt, rawDhOutput, info);
  } catch {
    throw new Error('booking: derivation failed');
  }
  return registerBookingKey(out);
}

/**
 * Flow 2, consumer side: `DH(ephemeral_consumer_priv, provider_longterm_pub)`
 * → IKM. `ephemeral` must be an ACTIVE handle (see
 * {@link BookingEphemeralKey}); a destroyed one is refused here.
 */
export function deriveBookingKeyConsumerSide(
  backend: CryptoBackend,
  ctx: BookingKeyContext,
  ephemeral: BookingEphemeralKey,
): BookingKey {
  // Refuses a DESTROYED ephemeral before any DH happens, and hands back the
  // private half through the one accessor that gates on the same guard.
  const privkey = ephemeral.privateHalfForDerivation();
  // ORDER: the context is shape-checked BEFORE the agreement. A malformed
  // `dh_salt` (or public) must surface as `booking: invalid dhSalt`, not as a
  // downstream `booking: agreement failed` — the latter reads like a key
  // problem while the fault is a shape problem, and it hides which of the two
  // actually went wrong from anyone debugging the shape.
  assertBookingKeyContext(ctx);
  if (!sameBytes(ephemeral.pubkey, ctx.consumerEphemeralPubkey)) {
    throw new Error('booking: ephemeral pubkey mismatch');
  }
  let dh: Uint8Array;
  try {
    dh = backend.x25519Agree(privkey, ctx.providerLongtermPubkey);
  } catch {
    // Covers the non-contributory peer-public rejection at
    // `crypto.rs:125` (`was_contributory()`). Generic, no oracle.
    throw new Error('booking: agreement failed');
  }
  return deriveBookingKeyFromIkm(backend, ctx, dh);
}

/**
 * Flow 3, provider side: `DH(provider_longterm_priv, ephemeral_consumer_pub)`
 * → IKM, then the SAME HKDF tuple. Both sides must reach byte-equal
 * `booking_key` or nothing downstream can open the ciphertext.
 *
 * **Named gap, not an oversight:** there is no verify-provider-pubkey-before-
 * DH step here. The mechanism is an undecided security choice the parent
 * parked (its Flow-3 step 2 says "security reviews"; its 2026-09-26 row
 * weighs a `sign_kid`-mirror against the stated MITM limit). Choosing it in
 * an implementation slice would be a protocol-authentication decision made
 * without its reviewer, so the omission is recorded in the ticket's Risks and
 * decision log instead of being hidden in code.
 */
export function deriveBookingKeyProviderSide(
  backend: CryptoBackend,
  ctx: BookingKeyContext,
  providerLongterm: Keypair,
): BookingKey {
  // Same ORDER as the consumer side: shape first, then agreement.
  assertBookingKeyContext(ctx);
  if (!sameBytes(providerLongterm.pubkey, ctx.providerLongtermPubkey)) {
    throw new Error('booking: provider pubkey mismatch');
  }
  let dh: Uint8Array;
  try {
    dh = backend.x25519Agree(
      providerLongterm.privkey,
      ctx.consumerEphemeralPubkey,
    );
  } catch {
    throw new Error('booking: agreement failed');
  }
  return deriveBookingKeyFromIkm(backend, ctx, dh);
}

/**
 * Constant-time-ish byte equality over two 32 B values.
 *
 * This is a COMPARISON, not a crypto operation and not a fallback path: it
 * accumulates XOR differences instead of returning early, so a mismatch
 * position does not leak through timing. No curve arithmetic, no HKDF, and
 * no AEAD happens here or anywhere else in this file — every such byte is
 * produced by the WASM module behind `CryptoBackend`.
 */
function sameBytes(a: Uint8Array, b: Uint8Array): boolean {
  if (
    !(a instanceof Uint8Array) ||
    !(b instanceof Uint8Array) ||
    a.length !== b.length
  ) {
    return false;
  }
  let diff = 0;
  for (let i = 0; i < a.length; i++) diff |= (a[i] ?? 0) ^ (b[i] ?? 0);
  return diff === 0;
}

/* ------------------------------------------------------------------ */
/* 4. ciphertext_ephemeral — AES-256-GCM, fresh 96-bit nonce per wrap   */
/* ------------------------------------------------------------------ */

/** One AEAD ciphertext plus its nonce, which is a FIRST-CLASS value. */
export interface BookingCiphertext {
  /** `ciphertext || tag(16B)` straight from `crypto_aead_seal`. */
  readonly ct: Uint8Array;
  /** 12 B CSPRNG nonce drawn for THIS wrap and returned to the caller. */
  readonly nonce: Uint8Array;
}

/**
 * AAD for the booking-leg content AEAD: the registry row 4 `info` tuple,
 * i.e. `LP(booking_id) || LP(pub_sorted[0]) || LP(pub_sorted[1]) ||
 * LP("csprng-booking-key-v1") || LP("v1")`.
 *
 * It binds `booking_id`, both participant publics, the purpose and the
 * version — the booking analogue of ADR-026:70's "AAD binds `kid` /
 * `purpose` / `version` / `session_id` + `artifact_id` (recording's analogue
 * of `booking_id`)" — using the ONE pinned encoder. No second AAD token is
 * invented: row 5's `identity-crk-wrap` names the `KEK_identity` wrap and
 * row 6's `wrapped-crk` names the CRK wrap; reusing either here would alias
 * two constructions under one purpose, the confusion class those distinct
 * tokens exist to prevent.
 */
export function buildBookingCiphertextAad(ctx: BookingKeyContext): Uint8Array {
  return buildBookingKeyInfo(
    ctx.bookingId,
    ctx.consumerEphemeralPubkey,
    ctx.providerLongtermPubkey,
  );
}

/**
 * Seal PII under `booking_key` → `ciphertext_ephemeral`.
 *
 * The nonce is a fresh 96-bit CSPRNG draw for THIS wrap, returned to the
 * caller as a first-class value (ADR-026:281: the `<column>_nonce` column is
 * the normative location and any envelope copy is a derived cache, column
 * wins on conflict, mismatch aborts generically). It is never derived from a
 * counter, a timestamp, the plaintext, or any other stable input, and never
 * reused under the same key (ADR-026:116 — a nonce repeat is a hard abort,
 * never a warning, because it leaks the GHASH authentication key for the
 * whole set).
 */
export function sealCiphertextEphemeral(
  backend: CryptoBackend,
  key: BookingKey,
  plaintext: Uint8Array,
  ctx: BookingKeyContext,
): BookingCiphertext {
  assertDerivedBookingKey(key);
  const aad = buildBookingCiphertextAad(ctx);
  const nonce = freshNonce12(backend);
  try {
    return { ct: backend.aeadSeal(key.bytes, nonce, plaintext, aad), nonce };
  } catch {
    throw new Error('booking: seal failed');
  }
}

/**
 * Open `ciphertext_ephemeral`. EVERY failure — wrong key, flipped
 * ciphertext, flipped tag, wrong nonce, wrong AAD, bad lengths — returns the
 * SAME generic message, so nothing distinguishes wrong-key from
 * corrupt-from-missing. The module already collapses them
 * (`crypto.rs:82`, threaded through `:182-188`); this wrapper keeps that
 * property true at the booking-leg boundary too and adds no branch of its
 * own that could re-open an oracle.
 */
export function openCiphertextEphemeral(
  backend: CryptoBackend,
  key: BookingKey,
  blob: BookingCiphertext,
  ctx: BookingKeyContext,
): Uint8Array {
  assertDerivedBookingKey(key);
  // The nonce is 12 B (ADR-026:116) and the ciphertext is `plaintext + 16` B
  // (ADR-026:210) — neither is a 32 B key, and neither may be guarded as one.
  //
  // These shape checks deliberately DO NOT throw their own message. The
  // `assertDerivedBookingKey` guard above is the one exception and keeps its
  // own message because it is a *programming* error (a caller handing over
  // bytes that never came from a derive), not an attack signal; every
  // INPUT-side failure below collapses into `booking: open failed`, which is
  // the whole point of this function. A wrong-length nonce must be
  // indistinguishable from a wrong key or a corrupt ciphertext — verifying
  // against the real WASM boundary shows it returns one identical message for
  // all of them, so the shape check here is belt-and-braces, never a new
  // distinguishable branch.
  let out: Uint8Array;
  try {
    if (!(blob.nonce instanceof Uint8Array)) {
      throw new Error('nonce shape');
    }
    if (!(blob.ct instanceof Uint8Array)) {
      throw new Error('ct shape');
    }
    const aad = buildBookingCiphertextAad(ctx);
    out = backend.aeadOpen(key.bytes, blob.nonce, blob.ct, aad);
  } catch {
    // ONE message for every mode: wrong key, corrupt ct, corrupt tag, wrong
    // nonce, wrong AAD, missing/short/odd-length nonce, missing ciphertext.
    throw new Error('booking: open failed');
  }
  if (!(out instanceof Uint8Array)) {
    throw new Error('booking: open failed');
  }
  return out;
}

/* ------------------------------------------------------------------ */
/* 5. The booking record + ciphertext_lt RETENTION                     */
/* ------------------------------------------------------------------ */

/**
 * What a booking row carries after the booking leg runs. `ciphertextLt` is
 * here as the RECOVERY copy and is copied through by reference, byte for
 * byte: this slice produces `ciphertext_ephemeral` and never produces,
 * re-derives, or drops `ciphertext_lt` (whose own-data key is registry row 8,
 * also UNPINNED). TKT-146 R1 denies full-row delete precisely to protect it.
 */
export interface BookingRecord {
  readonly bookingId: string;
  readonly ciphertextEphemeral: Uint8Array;
  readonly ciphertextEphemeralNonce: Uint8Array;
  /** RETAINED, never deleted by this slice. Opaque to this module. */
  readonly ciphertextLt: Uint8Array;
  /** 12 B nonce belonging to `ciphertextLt`, carried with it. */
  readonly ciphertextLtNonce: Uint8Array;
  /** 32 B non-secret salt (registry row 4). */
  readonly dhSalt: Uint8Array;
  /** 32 B per-booking ephemeral consumer public key. */
  readonly ephemeralConsumerPubkey: Uint8Array;
}

/**
 * The OPAQUE handoff shape. Every field is ciphertext, a nonce, a salt, or a
 * public key. There is no field a server could use to reach a plaintext, a
 * private key, or a shared secret — which is the machine-checkable form of
 * "the server never sees plaintext PII / private keys / shared secrets".
 * No transport is wired: `TKT-125a` owns the columns.
 */
export interface BookingHandoff {
  readonly alg: typeof BOOKING_CIPHERTEXT_ALG;
  readonly version: typeof BOOKING_CIPHERTEXT_VERSION;
  readonly bookingId: string;
  readonly ciphertextEphemeralB64: string;
  readonly ciphertextEphemeralNonceB64: string;
  readonly ciphertextLtB64: string;
  readonly ciphertextLtNonceB64: string;
  readonly dhSaltB64: string;
  readonly ephemeralConsumerPubkeyB64: string;
  readonly ephemeralConsumerWrappedPrivkeyB64?: string;
  readonly ephemeralConsumerWrappedPrivkeyNonceB64?: string;
}

export interface SealBookingPiiInput {
  readonly ctx: BookingKeyContext;
  /** Plaintext PII, in memory only. Never a handoff field. */
  readonly piiPlaintext: Uint8Array;
  /** The already-produced long-term ciphertext, carried through untouched. */
  readonly ciphertextLt: Uint8Array;
  readonly ciphertextLtNonce: Uint8Array;
}

/** Everything the consumer side produced for one booking. */
export interface SealBookingPiiResult {
  readonly record: BookingRecord;
  /** Client-held ephemeral handle; the caller drives its lifecycle. */
  readonly ephemeral: BookingEphemeralKey;
  /** Derived key, held for the session. Never handed to anything. */
  readonly bookingKey: BookingKey;
}

/**
 * Flow 2 end to end: fresh ephemeral keypair, fresh `dh_salt`, two-directional
 * DH, the row-4 HKDF, one AES-256-GCM wrap of the PII, `ciphertext_lt`
 * retained verbatim.
 *
 * The plaintext parameter is consumed into the AEAD and is never echoed back
 * on the result — the returned record and handoff carry ciphertext only.
 */
export function sealBookingPiiForProvider(
  backend: CryptoBackend,
  input: SealBookingPiiInput,
): SealBookingPiiResult {
  const { ctx } = input;
  // `ciphertext_lt` is an AEAD CIPHERTEXT carried through untouched — its
  // length is its own plaintext + 16 B tag (ADR-026:210), so it is NOT 32 B
  // in general and was never guardable as a key. Only "it is bytes, and it is
  // not empty" is checkable here: this slice does not own row 8's key, so it
  // cannot know the plaintext length behind someone else's ciphertext.
  assertBytes('ciphertextLt', input.ciphertextLt);
  if (input.ciphertextLt.length === 0) {
    throw new Error('booking: invalid ciphertextLt');
  }
  // The lt nonce is a 12 B AES-256-GCM nonce (ADR-026:116), exactly like the
  // ephemeral one. Previously guarded as 32 B by one line and as 12 B by the
  // next — the pair could never both be satisfied.
  assertBytesLen(
    'ciphertextLtNonce',
    input.ciphertextLtNonce,
    AEAD_NONCE_BYTES,
  );
  const ephemeral = BookingEphemeralKey.mint(backend, ctx.bookingId);
  const salt = freshDhSalt(backend);
  const bookingKey = deriveBookingKeyConsumerSide(
    backend,
    {
      ...ctx,
      dhSalt: salt,
      consumerEphemeralPubkey: ephemeral.pubkey,
    },
    ephemeral,
  );
  const { ct, nonce } = sealCiphertextEphemeral(
    backend,
    bookingKey,
    input.piiPlaintext,
    { ...ctx, dhSalt: salt, consumerEphemeralPubkey: ephemeral.pubkey },
  );
  return {
    record: {
      bookingId: ctx.bookingId,
      ciphertextEphemeral: ct,
      ciphertextEphemeralNonce: nonce,
      // Retained, byte for byte, by reference. Nothing here rewrites it.
      ciphertextLt: input.ciphertextLt,
      ciphertextLtNonce: input.ciphertextLtNonce,
      dhSalt: salt,
      ephemeralConsumerPubkey: ephemeral.pubkey,
    },
    ephemeral,
    bookingKey,
  };
}

/**
 * Flow 3, provider side: `DH(provider_longterm_priv, ephemeral_pub)` → the
 * SAME row-4 HKDF tuple → open `ciphertext_ephemeral`. Byte-equality with the
 * consumer side is the property; `sealBookingPiiForProvider`'s
 * `dhSalt` + AAD are what make it hold.
 */
export function openBookingPiiForProvider(
  backend: CryptoBackend,
  providerLongterm: Keypair,
  record: BookingRecord,
): Uint8Array {
  const ctx: BookingKeyContext = {
    bookingId: record.bookingId,
    dhSalt: record.dhSalt,
    consumerEphemeralPubkey: record.ephemeralConsumerPubkey,
    providerLongtermPubkey: providerLongterm.pubkey,
  };
  const bookingKey = deriveBookingKeyProviderSide(
    backend,
    ctx,
    providerLongterm,
  );
  return openCiphertextEphemeral(
    backend,
    bookingKey,
    { ct: record.ciphertextEphemeral, nonce: record.ciphertextEphemeralNonce },
    ctx,
  );
}

export const EPHEMERAL_CONSUMER_WRAPPED_PRIVKEY_PURPOSE =
  'ephemeral-consumer-privkey-wrap' as const;

export function buildEphemeralConsumerWrappedPrivkeyAad(
  tenantId: string,
  sub: string,
  bookingId: string,
): Uint8Array {
  const wrapKid = buildWrapKid(
    tenantId,
    EPHEMERAL_CONSUMER_WRAPPED_PRIVKEY_PURPOSE,
  );
  return concatBytes([
    lp(wrapKid),
    lp(EPHEMERAL_CONSUMER_WRAPPED_PRIVKEY_PURPOSE),
    lp('v1'),
    lp(tenantId),
    lp(sub),
    lp(bookingId),
  ]);
}

export function wrapEphemeralConsumerPrivkey(
  backend: CryptoBackend,
  input: {
    ownDataKey: Uint8Array;
    ephemeralPrivkey: Uint8Array;
    tenantId: string;
    sub: string;
    bookingId: string;
  },
): { ct: Uint8Array; nonce: Uint8Array } {
  assertBytesLen('ownDataKey', input.ownDataKey, X25519_BYTES);
  assertBytesLen('ephemeralPrivkey', input.ephemeralPrivkey, X25519_BYTES);
  const aad = buildEphemeralConsumerWrappedPrivkeyAad(
    input.tenantId,
    input.sub,
    input.bookingId,
  );
  const nonce = freshNonce12(backend);
  try {
    return {
      ct: backend.aeadSeal(
        input.ownDataKey,
        nonce,
        input.ephemeralPrivkey,
        aad,
      ),
      nonce,
    };
  } catch {
    throw new Error('booking: seal failed');
  }
}

export function unwrapEphemeralConsumerPrivkey(
  backend: CryptoBackend,
  input: {
    ownDataKey: Uint8Array;
    ct: Uint8Array;
    nonce: Uint8Array;
    tenantId: string;
    sub: string;
    bookingId: string;
  },
): Uint8Array {
  assertBytesLen('ownDataKey', input.ownDataKey, X25519_BYTES);
  const aad = buildEphemeralConsumerWrappedPrivkeyAad(
    input.tenantId,
    input.sub,
    input.bookingId,
  );
  try {
    return backend.aeadOpen(input.ownDataKey, input.nonce, input.ct, aad);
  } catch {
    throw new Error('booking: open failed');
  }
}

/**
 * Project a record onto the opaque handoff contract. Field-by-field, so the
 * absence of any secret is structural: there is no branch that could add one,
 * and no generic spread that could carry one in from a caller.
 */
export function toBookingHandoff(
  record: BookingRecord,
  wrapped?: { ct: Uint8Array; nonce: Uint8Array },
): BookingHandoff {
  return {
    alg: BOOKING_CIPHERTEXT_ALG,
    version: BOOKING_CIPHERTEXT_VERSION,
    bookingId: record.bookingId,
    ciphertextEphemeralB64: bytesToBase64(record.ciphertextEphemeral),
    ciphertextEphemeralNonceB64: bytesToBase64(record.ciphertextEphemeralNonce),
    ciphertextLtB64: bytesToBase64(record.ciphertextLt),
    ciphertextLtNonceB64: bytesToBase64(record.ciphertextLtNonce),
    dhSaltB64: bytesToBase64(record.dhSalt),
    ephemeralConsumerPubkeyB64: bytesToBase64(record.ephemeralConsumerPubkey),
    ephemeralConsumerWrappedPrivkeyB64: wrapped
      ? bytesToBase64(wrapped.ct)
      : undefined,
    ephemeralConsumerWrappedPrivkeyNonceB64: wrapped
      ? bytesToBase64(wrapped.nonce)
      : undefined,
  };
}

/* ------------------------------------------------------------------ */
/* 6. Cancel → ephemeral DESTRUCTION MARKING                            */
/* ------------------------------------------------------------------ */

/**
 * Lifecycle state of a per-booking ephemeral key.
 *
 * - `active` — may be used for a derivation.
 * - `destroyed` — the booking was cancelled and the material is spent. Any
 *   further derivation over it is REFUSED.
 *
 * **`destroyed` is a LIFECYCLE MARKER, not a browser zeroization.** A browser
 * cannot reliably zeroize key bytes: the GC may have copied them and a
 * `Uint8Array.fill(0)` is not a wipe primitive. What IS delivered is the part
 * that matters — no future derivation can reuse this material — plus a
 * best-effort overwrite of the bytes this handle holds, recorded honestly as
 * best-effort. Claiming zeroization would be a false security claim, which is
 * worse than a bounded one.
 */
export type EphemeralStatus = 'active' | 'destroyed';

export class BookingEphemeralKey {
  /** 32 B public key. NOT secret — it is a handoff field. */
  readonly pubkey: Uint8Array;
  readonly bookingId: string;
  /** Client-held in memory only. Never on the handoff, never logged. */
  privkey: Uint8Array;
  status: EphemeralStatus = 'active';
  /**
   * TRUE when the in-memory bytes were overwritten on destroy. Disclosed as
   * best-effort for the reason above; a consumer of this class must not
   * report it as zeroization.
   */
  inMemoryBytesOverwritten = false;

  private constructor(
    privkey: Uint8Array,
    pubkey: Uint8Array,
    bookingId: string,
  ) {
    this.privkey = privkey;
    this.pubkey = pubkey;
    this.bookingId = bookingId;
  }

  /** Mint a fresh per-booking ephemeral keypair. Never cached, never reused. */
  static mint(backend: CryptoBackend, bookingId: string): BookingEphemeralKey {
    if (typeof bookingId !== 'string' || bookingId.length === 0) {
      throw new Error('booking: invalid bookingId');
    }
    const kp = generateEphemeralConsumerKeypair(backend);
    return new BookingEphemeralKey(kp.privkey, kp.pubkey, bookingId);
  }

  /**
   * Mark this ephemeral material destroyed after a booking cancel, then
   * best-effort overwrite the private bytes this handle holds.
   *
   * Idempotent: cancelling twice is not an error, and a second call does not
   * resurrect the material.
   */
  markDestroyed(): void {
    if (this.status === 'destroyed') return;
    this.status = 'destroyed';
    if (this.privkey instanceof Uint8Array) {
      this.privkey.fill(0);
      this.inMemoryBytesOverwritten = true;
    }
  }

  /** The private half, for the ONE call that needs it: the booking DH. */
  privateHalfForDerivation(): Uint8Array {
    assertEphemeralUsable(this);
    return this.privkey;
  }
}

/** Refuse a destroyed (or malformed) ephemeral before any DH happens. */
export function assertEphemeralUsable(k: BookingEphemeralKey): void {
  if (!(k instanceof BookingEphemeralKey) || k.status !== 'active') {
    throw new Error('booking: ephemeral key is not usable');
  }
}

/* ------------------------------------------------------------------ */
/* Exported so a caller can prove the retained copy is the same bytes */
/* ------------------------------------------------------------------ */

/** `ciphertext_lt` after the booking leg — retained, never dropped. */
export function retainedCiphertextLt(record: BookingRecord): Uint8Array {
  return record.ciphertextLt;
}

/** Bytes a caller can pre-seed `ciphertext_lt` with in tests (never keys). */
export function utf8(s: string): Uint8Array {
  return utf8Bytes(s);
}

/** Concatenation helper shared with the ceremony module (no new encoder). */
export { concatBytes };

/* ------------------------------------------------------------------ */
/* TKT-051p Phase 1 — own-data leg: seal ciphertext_lt                 */
/* ------------------------------------------------------------------ */

export interface OwnDataCiphertext {
  readonly ct: Uint8Array;
  readonly nonce: Uint8Array;
}

function resolveOwnDataAadArgs(
  a: unknown,
  b?: unknown,
  c?: unknown,
): { tenantId: string; sub: string; bookingId: string } {
  if (typeof a === 'string') {
    if (typeof b !== 'string' || typeof c !== 'string' || !a || !b || !c) {
      throw new Error('crk: invalid AAD args');
    }
    return { tenantId: a, sub: b, bookingId: c };
  }
  const o = a as Record<string, unknown>;
  const tenantId = (o?.tenantId ?? o?.tenant) as unknown;
  const sub = o?.sub as unknown;
  const bookingId = (o?.bookingId ?? o?.booking) as unknown;
  if (
    typeof tenantId !== 'string' ||
    !tenantId ||
    typeof sub !== 'string' ||
    !sub ||
    typeof bookingId !== 'string' ||
    !bookingId
  ) {
    throw new Error('crk: invalid AAD args');
  }
  return { tenantId, sub, bookingId };
}

export function buildOwnDataCiphertextAad(
  tenantOrObj: unknown,
  sub?: unknown,
  bookingId?: unknown,
): Uint8Array {
  const {
    tenantId,
    sub: s,
    bookingId: b,
  } = resolveOwnDataAadArgs(tenantOrObj, sub, bookingId);
  return concatBytes([
    lp('booking-ciphertext-lt'),
    lp('v1'),
    lp(tenantId),
    lp(s),
    lp(b),
  ]);
}

export const buildCiphertextLtAad = buildOwnDataCiphertextAad;
export const buildOwnDataAad = buildOwnDataCiphertextAad;

export function sealOwnDataCiphertext(
  backend: CryptoBackend,
  input: {
    ownDataKey: Uint8Array;
    piiPlaintext: Uint8Array;
    tenantId: string;
    sub: string;
    bookingId: string;
  },
): OwnDataCiphertext {
  assertBytesLen('ownDataKey', input.ownDataKey, X25519_BYTES);
  assertBytes('piiPlaintext', input.piiPlaintext);
  if (typeof input.tenantId !== 'string' || input.tenantId.length === 0) {
    throw new Error('booking: invalid tenantId');
  }
  if (typeof input.sub !== 'string' || input.sub.length === 0) {
    throw new Error('booking: invalid sub');
  }
  if (typeof input.bookingId !== 'string' || input.bookingId.length === 0) {
    throw new Error('booking: invalid bookingId');
  }
  const aad = buildOwnDataCiphertextAad(
    input.tenantId,
    input.sub,
    input.bookingId,
  );
  const nonce = freshNonce12(backend);
  try {
    return {
      ct: backend.aeadSeal(input.ownDataKey, nonce, input.piiPlaintext, aad),
      nonce,
    };
  } catch {
    throw new Error('booking: seal failed');
  }
}
