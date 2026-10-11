/**
 * Login-page blob mapping (TKT-125r): `WrappedKeysResponse` → the blob
 * bundle `loginUnwrap` consumes.
 *
 * Extracted from `app/auth/login/page.tsx` so the fetch→ceremony boundary
 * is the page's SINGLE source of truth and is unit-testable without
 * rendering the page (AC5a / AC5c / AC6a). The page wires it as its
 * `fetchWrappedBlobs` callback — `loginUnwrap` already passes the ceremony
 * ctx to that callback.
 *
 * Two disciplines this module exists to enforce (both are what the page's
 * old inline `makeBlob('', '')` + `wrapKid: 'placeholder'` fabrication
 * violated):
 *
 * - NO fabricated blobs. Every `ctB64` / `nonceB64` is a VERBATIM wire
 *   value. An absent position — the Gateway encodes a pre-ticket row as
 *   `''` or omits the key entirely — maps to the EMPTY string, and the
 *   unwrap then dies at the AEAD, surfacing as the page's `deferred`
 *   state. It is never filled with placeholder bytes.
 * - NO fabricated kids. Every `wrapKid` is built from the ceremony ctx
 *   through ceremony.ts's shared builders — the SAME builders the
 *   `unwrap*` functions use to rebuild their AADs — so the kid on the blob
 *   and the kid the unwrap derives cannot drift. The identity leg's kid
 *   comes from {@link buildIdentityWrapKid}, the one exported helper
 *   `buildIdentityWrapAad` itself builds through.
 *
 * Kid EQUALITY is enforced inside `unwrapKekIdentity` (the 2026-10-12
 * mechanism ruling), not here and not in `fromBlob` — this module only
 * stamps the ctx-derived kid; the comparison against the served blob's kid
 * is the unwrap's job.
 */

import type { WrappedKeysResponse } from './api';
import {
  buildCrkWrapAad,
  buildIdentityWrapKid,
  buildProviderWrapAad,
  buildRootKekWrapAad,
  classifyServedProviderHalves,
  CRK_WRAP_PURPOSE,
  type CrkCeremonyContext,
} from '../crk/ceremony';
import {
  CRK_HANDOFF_ALG,
  CRK_HANDOFF_VERSION,
  type WrappedBlobHandoff,
} from '../crk/handoff';

/**
 * The blob bundle shape `LoginUnwrapInput.fetchWrappedBlobs` returns.
 * `wrappedProviderPrivkey` is present ONLY on a provider-leg response
 * (positions 6-8); a consumer caller omits it rather than sending a
 * fabricated empty blob (TKT-125o).
 */
export interface LoginUnwrapBlobs {
  wrappedRootKek: WrappedBlobHandoff;
  wrappedKekIdentity: WrappedBlobHandoff;
  wrappedCrk: WrappedBlobHandoff;
  wrappedProviderPrivkey?: WrappedBlobHandoff;
}

/**
 * Map a served `WrappedKeysResponse` onto the login-unwrap blob bundle.
 *
 * Throws `crk: invalid blob` on a half-served provider row (real
 * ciphertext with an empty nonce, or the reverse) — a server anomaly that
 * must fail closed here, exactly as `loginUnwrap`'s own provider-leg
 * classification does, so the page surfaces the ceremony's deferral
 * instead of silently dropping the anomaly into the consumer shape.
 */
export function mapWrappedKeysToLoginUnwrapBlobs(
  wrappedKeys: WrappedKeysResponse,
  ctx: CrkCeremonyContext,
): LoginUnwrapBlobs {
  const { tenantId, sub } = ctx;

  const makeBlob = (
    wrapKid: string,
    ctB64: string | undefined,
    nonceB64: string | undefined,
  ): WrappedBlobHandoff => ({
    alg: CRK_HANDOFF_ALG,
    version: CRK_HANDOFF_VERSION,
    wrapKid,
    // An absent position maps to the Gateway's own absent encoding (`''`)
    // — never to placeholder bytes. The empty blob fails at the unwrap,
    // which is the DEFERRED path AC5c pins.
    nonceB64: nonceB64 ?? '',
    ctB64: ctB64 ?? '',
  });

  const identityBlobs = {
    wrappedRootKek: makeBlob(
      buildRootKekWrapAad(tenantId, sub).wrapKid,
      wrappedKeys.wrapped_rootkek,
      wrappedKeys.wrapped_rootkek_nonce,
    ),
    // TKT-125r: the REAL served identity wrap (positions 12-13). Absent
    // on a row sealed before this ticket — read as deferred below/at the
    // unwrap, never fabricated (the old `makeBlob('', '')`).
    wrappedKekIdentity: makeBlob(
      buildIdentityWrapKid(tenantId),
      wrappedKeys.wrapped_kek_identity,
      wrappedKeys.wrapped_kek_identity_nonce,
    ),
    wrappedCrk: makeBlob(
      buildCrkWrapAad(tenantId, sub, CRK_WRAP_PURPOSE).wrapKid,
      wrappedKeys.wrapped_crk,
      wrappedKeys.wrapped_crk_nonce,
    ),
  };

  // TKT-257 / TKT-125o: positions 6-8 are the provider row and are served
  // on the provider leg ONLY. The Gateway encodes an absent provider row
  // as `''` — never a fabricated blob — so a consumer caller must NOT hand
  // the ceremony provider material the server did not send.
  //
  // TKT-257 F1: mirror ceremony.ts's three-state classification by calling
  // THE SAME predicate — a single source of truth, so the page cannot
  // drift from the ceremony. Presence is read from the DECODED shape
  // (nonce exactly 12 B, ct at least the 16 B GCM tag); anything else
  // non-empty is malformed. A half-served or malformed provider row is a
  // server anomaly — NOT the consumer leg's absent encoding — so it must
  // throw here and surface as the ceremony's deferral, never be silently
  // dropped into the consumer shape (which would hide the anomaly from a
  // provider-leg caller).
  const providerCt = wrappedKeys.wrapped_privkey;
  const providerNonce = wrappedKeys.wrapped_privkey_nonce;
  const providerLeg = classifyServedProviderHalves(providerCt, providerNonce);
  if (providerLeg === 'half-served') {
    throw new Error('crk: invalid blob');
  }
  if (
    providerLeg === 'consumer' ||
    providerCt === undefined ||
    providerNonce === undefined
  ) {
    return identityBlobs;
  }
  return {
    ...identityBlobs,
    wrappedProviderPrivkey: makeBlob(
      buildProviderWrapAad(tenantId, sub).wrapKid,
      providerCt,
      providerNonce,
    ),
  };
}
