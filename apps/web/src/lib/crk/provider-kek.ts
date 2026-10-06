/**
 * Provider KEK derivation + provider privkey wrap (TKT-125d, 2026-10-07).
 *
 * Consumes the registry row 7 pin (parent decision log line 254, ACCEPTED by
 * security + user sign-off). The pin values are:
 *
 * - Label: `csprng-provider-kek-v1`
 * - Purpose: `provider-privkey-wrap`
 * - wrap_kid: `tenant/{tid}/kek/provider-privkey-wrap/v1`
 * - Derivation: `HKDF-SHA256(IKM = CRK, salt = provider_kek_salt, info =
 *   LP(label) || LP(tenant) || LP(sub), L=32)`
 * - Wrap: `AES-256-GCM(wrapping_key, provider_privkey, nonce = fresh 96-bit
 *   CSPRNG, AAD = LP(wrap_kid) || LP("provider-privkey-wrap") || LP("v1") ||
 *   LP(tenant) || LP(sub))`
 *
 * The salt is a 32 B CSPRNG per provider, non-secret, stored in
 * `tenant_{id}.providers.kek_salt` (TKT-141 follow-on — this slice defines
 * the shape but does not migrate the column). The nonce is a fresh 96-bit
 * CSPRNG per wrap, stored in `tenant_{id}.providers.wrapped_privkey_nonce`
 * (same TKT-141 follow-on).
 *
 * Every crypto call goes through the `CryptoBackend` interface — there is NO
 * JS reimplementation of HKDF or GCM. The derivation uses the EXISTING `lp()`
 * encoder from `ceremony.ts` (no second implementation).
 */

import type { CryptoBackend } from './wasm-crypto';
import {
  buildProviderKekInfo,
  buildProviderWrapAad,
  freshNonce12,
  LABEL_PROVIDER_KEK,
  PROVIDER_WRAP_PURPOSE,
} from './ceremony';

/** Shape guard: bytes of exactly 32 B (generic error, never echoes value). */
function assertKey32(name: string, key: Uint8Array): void {
  if (!(key instanceof Uint8Array) || key.length !== 32) {
    throw new Error(`provider-kek: invalid ${name}`);
  }
}

/* ------------------------------------------------------------------ */
/* Provider KEK derivation                                             */
/* ------------------------------------------------------------------ */

/**
 * Derive the provider KEK from the CRK via HKDF-SHA256.
 *
 * `HKDF-SHA256(IKM = CRK, salt = kekSalt, info = LP("csprng-provider-kek-v1")
 * || LP(tenant) || LP(sub), L=32)`.
 *
 * The salt is a 32 B CSPRNG per provider (non-secret). The CRK is the IKM
 * and is never used directly as a wrapping key (domain separation via HKDF
 * with the pinned label/tenant/sub info).
 */
export function deriveProviderKek(
  backend: CryptoBackend,
  crk: Uint8Array,
  kekSalt: Uint8Array,
  tenantId: string,
  sub: string,
): Uint8Array {
  assertKey32('crk', crk);
  assertKey32('kekSalt', kekSalt);
  const info = buildProviderKekInfo(tenantId, sub);
  let out: Uint8Array;
  try {
    out = backend.hkdfSha256(kekSalt, crk, info);
  } catch {
    throw new Error('provider-kek: derivation failed');
  }
  assertKey32('providerKek', out);
  return out;
}

/* ------------------------------------------------------------------ */
/* Provider privkey wrap                                               */
/* ------------------------------------------------------------------ */

/**
 * Wrap the provider long-term privkey under the derived provider KEK.
 *
 * `AES-256-GCM(providerKek, providerPrivkey, nonce = fresh 96-bit CSPRNG,
 * AAD = LP(wrap_kid) || LP("provider-privkey-wrap") || LP("v1") ||
 * LP(tenant) || LP(sub))` with `wrap_kid =
 * tenant/{tid}/kek/provider-privkey-wrap/v1`.
 *
 * Returns the ciphertext (|| tag) and the fresh nonce. The nonce is a
 * first-class value — it is stored alongside the ciphertext and is never
 * derived from a counter, timestamp, or the plaintext.
 */
export function wrapProviderPrivkey(
  backend: CryptoBackend,
  providerKek: Uint8Array,
  providerPrivkey: Uint8Array,
  tenantId: string,
  sub: string,
): { ct: Uint8Array; nonce: Uint8Array; wrapKid: string } {
  assertKey32('providerKek', providerKek);
  assertKey32('providerPrivkey', providerPrivkey);
  const { wrapKid, aad } = buildProviderWrapAad(tenantId, sub);
  const nonce = freshNonce12(backend);
  let ct: Uint8Array;
  try {
    ct = backend.aeadSeal(providerKek, nonce, providerPrivkey, aad);
  } catch {
    throw new Error('provider-kek: wrap failed');
  }
  return { ct, nonce, wrapKid };
}

/**
 * Unwrap the provider long-term privkey. EVERY failure (wrong key, corrupt
 * ciphertext/tag, wrong nonce, wrong AAD) returns the SAME generic message —
 * no oracle.
 */
export function unwrapProviderPrivkey(
  backend: CryptoBackend,
  providerKek: Uint8Array,
  ct: Uint8Array,
  nonce: Uint8Array,
  tenantId: string,
  sub: string,
): Uint8Array {
  assertKey32('providerKek', providerKek);
  const { aad } = buildProviderWrapAad(tenantId, sub);
  let out: Uint8Array;
  try {
    out = backend.aeadOpen(providerKek, nonce, ct, aad);
  } catch {
    throw new Error('provider-kek: unwrap failed');
  }
  assertKey32('providerPrivkey', out);
  return out;
}

/* ------------------------------------------------------------------ */
/* Fresh kek_salt (32 B CSPRNG per provider, non-secret)               */
/* ------------------------------------------------------------------ */

/**
 * Fresh 32 B `kek_salt` for one provider (registry row 7: "32 B CSPRNG per
 * provider, non-secret", stored in `tenant_{id}.providers.kek_salt`).
 * Drawn per provider, so two providers never share a salt.
 */
export function freshKekSalt(backend: CryptoBackend): Uint8Array {
  const salt = backend.random32();
  assertKey32('kekSalt', salt);
  return salt;
}

/* ------------------------------------------------------------------ */
/* Re-exports for convenience                                           */
/* ------------------------------------------------------------------ */

export { LABEL_PROVIDER_KEK, PROVIDER_WRAP_PURPOSE };
export { buildProviderKekInfo, buildProviderWrapAad };
