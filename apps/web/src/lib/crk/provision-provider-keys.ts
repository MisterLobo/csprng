/**
 * Client provider long-term keypair provisioning (TKT-051o, Plan step 3).
 *
 * The provider client generates the long-term X25519 keypair, draws the
 * provider KEK salt, wraps the private half under the provider KEK (the
 * TKT-125d construction), and posts the four resulting blobs to the gateway
 * store route. The private key never leaves the client: it is consumed only
 * as the wrap input inside this frame and is never logged, never staged,
 * and never put into the store payload.
 *
 * Pinned contract (ticket Implementation details, pass-4 signature):
 *
 * - {@link provisionProviderKeys} takes `backend: CryptoBackend` FIRST
 *   (every callee takes it first), with `crk` second — the same
 *   per-(person, tenant) client root key the identity ceremony holds; this
 *   module never derives a second CRK.
 * - Call order: `generateProviderLongTermKeypair(backend)` →
 *   `freshKekSalt(backend)` →
 *   `wrapProviderLongTermPrivkey(backend, crk, kekSalt, privkey, tenantId,
 *   sub)` with the wrap-return mapping `ct → wrapped_privkey` and
 *   `nonce → wrapped_privkey_nonce` (`wrapKid` is not sent — the store
 *   request has no field for it).
 * - Transport is standard-alphabet base64 via `bytesToBase64`
 *   (`ceremony.ts:118`), the same helper the ceremony uses.
 */

import type { CryptoBackend } from './wasm-crypto';
import {
  generateProviderLongTermKeypair,
  wrapProviderLongTermPrivkey,
} from './booking-leg';
import { freshKekSalt } from './provider-kek';
import { bytesToBase64 } from './ceremony';
import { authApi, type StoreProviderWrappedKeysResponse } from '../auth/api';
import { getCachedToken } from '../token-store';

/** X25519 public key length: a provisioned pubkey is exactly 32 B. */
export const PROVIDER_PUBKEY_BYTES = 32;

/**
 * The one-time check (TKT-051o): a provider counts as provisioned ONLY
 * when `pubkey` is a valid 32 B key. The `providers.pubkey` column
 * defaults to the two bytes `[` and `]` (`'[]'`), so a non-empty check
 * would treat every seeded provider as provisioned — this predicate is
 * an exact-32 B length check, never a non-empty check.
 */
export function isProviderKeyProvisioned(
  pubkey: Uint8Array | null | undefined,
): boolean {
  return (
    pubkey instanceof Uint8Array && pubkey.length === PROVIDER_PUBKEY_BYTES
  );
}

/**
 * Generate, wrap, and store the provider long-term keypair.
 *
 * `backend` is first and `crk` second (pinned, pass-4): the CRK is the
 * per-(person, tenant) key the identity ceremony holds. If the caller is
 * not yet enrolled the call fails closed downstream — this function never
 * mints or derives a CRK on the side.
 *
 * The bearer is the cached Core JWT (the same credential every other
 * authenticated client call uses). Until TKT-051r lands the real write
 * path, the store call receives `Unimplemented`; the helper is testable
 * against a mocked gateway.
 */
export async function provisionProviderKeys(
  backend: CryptoBackend,
  crk: Uint8Array,
  tenantId: string,
  sub: string,
): Promise<StoreProviderWrappedKeysResponse> {
  const { privkey, pubkey } = generateProviderLongTermKeypair(backend);
  const kekSalt = freshKekSalt(backend);
  const { ct, nonce } = wrapProviderLongTermPrivkey(
    backend,
    crk,
    kekSalt,
    privkey,
    tenantId,
    sub,
  );
  // `privkey` goes out of scope at return: it was consumed only as the
  // wrap input above. Nothing below this line can reach it, and the
  // store payload carries the wrap (ct/nonce), the pubkey, and the
  // non-secret salt only.
  return authApi.storeProviderWrappedKeys(
    {
      pubkey: bytesToBase64(pubkey),
      wrapped_privkey: bytesToBase64(ct),
      wrapped_privkey_nonce: bytesToBase64(nonce),
      kek_salt: bytesToBase64(kekSalt),
    },
    getCachedToken(),
  );
}
