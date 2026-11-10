/**
 * C-side post-join ceremony + wrapped-key store (TKT-125l).
 *
 * The client-side birth of the CRK key hierarchy and the write of its
 * wrapped bundle to `POST /api/v1/auth/wrapped-keys` (`kind: 'store'`).
 * The ceremony itself is C-side browser-only and Signal-blind: the
 * enroll-finish response truthfully carries `tenant_id: ''` (no tenant
 * exists yet), so registration finishes by stage-and-stop and this module
 * runs later, once login has yielded the bound Core JWT.
 *
 * It is invoked ONCE from the first authenticated surface — the dashboard
 * (`app/dashboard/page.tsx`), the login-success target every enrollee
 * reaches — and it is best-effort BY CONSTRUCTION: EVERY failure (no
 * staged export key, no bearer/subject, the read, the ceremony, the store,
 * the network) is caught and deferred. A failure never blocks or breaks
 * rendering, and the login flow continues; the re-ceremony is a later
 * path. A green write must also not be misread as a green key flow —
 * the store write itself is best-effort: the ceremony runs on a live
 * surface the user is already using, so a deferred write re-runs later
 * rather than blocking login.
 *
 * The provider long-term keypair leg (TKT-343) is INDEPENDENT of the
 * consumer bundle's birth branch: the two bundles are separate stores
 * (`tenant.users` vs `providers`) with independent read-before-write
 * semantics, so a sealed consumer row must not gate the provider write.
 * On a sealed row the CRK is recovered by unwrapping the stored bundle
 * with the staged export key — the same construction the login page uses
 * — so the provider leg still runs.
 *
 * Key-material discipline: nothing here is persisted. The export key
 * lives in the handoff module's in-memory staging only, and the plaintext
 * keys the ceremony returns are dropped on the floor (this module has no
 * use for them) — only the opaque base64 blobs travel onward.
 */

import { authApi, JourneyApiError, type WrappedKeysResponse } from './api';
import { mapWrappedKeysToLoginUnwrapBlobs } from './login-blobs';
import { loadCryptoBackend } from '../crk/wasm-crypto';
import {
  base64ToBytes,
  bytesToBase64,
  loginUnwrap,
  runPostEnrollmentCeremony,
} from '../crk/ceremony';
import { provisionProviderKeys } from '../crk/provision-provider-keys';
import {
  isWrappedBlobHandoff,
  stageCrkHandoff,
  takeEnrollmentExportKey,
  takeStagedCrkHandoff,
} from '../crk/handoff';

/** What the C-side post-join surface supplies to the ceremony + store. */
export interface PostJoinCeremonyInput {
  /**
   * The Core JWT from login (the login page caches it, TKT-070). Bearer
   * on the read-before-write AND on the store — both legs authenticate on
   * the same credential the store cross-checks (TKT-125k JWT leg).
   */
  token: string;
  /**
   * `LoginFinishResponse.subject` — the tenant users-row id the JWT
   * carries (minted at login, cross-checked equal to the JWT subject by
   * the landed store leg). The store's `user_id`, never a literal.
   */
  subject: string;
  /**
   * The tenant id echoed by login (present on both `LoginFinishResponse`
   * and `ValidateResponse`). Used ONLY as the ceremony AAD/kid hint —
   * authority for tenant scoping is the JWT's tenant claim server-side
   * (`BoundTenantID`), never this value.
   */
  tenantId: string;
  /**
   * Provider leg (TKT-343): when true, the helper ALSO provisions the
   * provider long-term keypair via the landed `provisionProviderKeys`
   * (TKT-051o) — generate the X25519 keypair, wrap the private half
   * under the provider KEK, and store the four blobs on the caller's
   * `providers` row (TKT-051r's writer). The wizard is the only caller
   * that sets this: it is the only surface where the ceremony-returned
   * CRK is in scope. Absent/false (register, dashboard) keeps the
   * consumer-only behaviour byte-identical to before. The provider leg
   * runs AFTER the consumer bundle leg — the store on the birth path, the
   * unwrap on the sealed path — and inside the same catch-and-defer, so a
   * provider-leg failure never un-stores the consumer bundle and never
   * surfaces.
   *
   * The leg is NOT gated by the consumer read-before-write: a sealed
   * consumer row recovers the CRK by unwrapping (see the module note
   * above), so the provider bundle is provisioned on both bundle states.
   */
  provisionProviderKeys?: boolean;
}

/**
 * True when the row already carries wrapped blobs: the birth already ran
 * on an earlier surface, so this call only unwraps (TKT-125i's path) and
 * MUST NOT re-birth — a second birth would overwrite a stored wrap with a
 * fresh random hierarchy, orphaning the keys the user already has. The
 * gateway encodes an absent column as `''` (Buffer → base64 of length 0).
 *
 * Exported as the module's public test seam (TKT-125q AC2): the
 * read-before-write semantics for every bundle state are pinned in
 * `post-join-ceremony.spec.ts`. No behavior change — same two-value
 * predicate over `wrapped_crk` + `wrapped_rootkek`.
 *
 * TKT-125r: the identity positions (`wrapped_kek_identity` + nonce) stay
 * OUTSIDE this gate DELIBERATELY. A row sealed before this ticket carries
 * them empty while crk + rootkek are sealed — gating on them would re-birth
 * a sealed-but-legless row and orphan the user's keys (AC5d).
 *
 * TKT-125u: the own-data positions (`wrapped_own_data_key` + nonce +
 * `own_data_kek_salt`) stay outside for the SAME reason, and the ruling is
 * recorded in the ticket's decision log (2026-10-12, Plan step 6 / AC10).
 * A birth writes crk + rootkek + the identity wrap + the own-data bundle
 * together from ONE `runCrkCeremony` frame, so a row sealed on crk+rootkek
 * but NULL on the own-data columns is a row sealed BEFORE this ticket, not
 * a row whose birth never ran. Reading it as "not stored" would re-birth
 * it — replacing the user's whole random hierarchy and orphaning every key
 * they hold. The own-data leg is not re-derivable in place either: the KEK
 * is HKDF over the CRK with the row's salt, and a re-birth draws a NEW CRK
 * and a NEW salt, so a fresh wrap cannot open anything sealed under the old
 * one. The truthful state is "sealed, own-data leg absent", which this gate
 * must read as STORED; a later re-ceremony slice fills the leg, this gate
 * never triggers it.
 */
export function hasStoredBlobs(blobs: WrappedKeysResponse): boolean {
  const crk = blobs?.wrapped_crk;
  const rootKek = blobs?.wrapped_rootkek;
  return (
    typeof crk === 'string' &&
    crk.length > 0 &&
    typeof rootKek === 'string' &&
    rootKek.length > 0
  );
}

/**
 * True when a read-before-write fetch failure is Core affirmatively
 * reporting ABSENCE (TKT-254 made the miss an honest 404
 * `keys_not_found`), as opposed to an unknown state. Only this shape
 * proceeds to birth — every other failure is rethrown to the defer below.
 */
function isKeysNotFound(err: unknown): boolean {
  return (
    err instanceof JourneyApiError &&
    (err.status === 404 || err.code === 'keys_not_found')
  );
}

/**
 * Run the ceremony with the login-echoed context and store the wrapped
 * bundle, once, after login yields the bound JWT.
 *
 * WHY here and not on the register page: at enroll-finish the bootstrap
 * credential is UNBOUND, the response carries `tenant_id: ''` (truthful —
 * no tenant exists yet), and no tenant `users` row exists — the ceremony
 * throws on the empty context, a store on an unbound credential reads as
 * the generic denial, and the writer is UPDATE-only so a missing row
 * denies (TKT-125k RISK-1). After login the JWT is bound, the users row
 * exists, and the login response subject is the verified row address.
 *
 * EVERY failure is deferred, never surfaced: the login/dashboard flow
 * continues regardless of this write.
 */
export async function runPostJoinCeremonyAndStore(
  input: PostJoinCeremonyInput,
): Promise<void> {
  try {
    // (1) The export key + enroll `sub`, staged at registration finish
    // (in-memory only, never persisted). Absent — a reload between
    // registration and login, or a second visit — → nothing to birth.
    const stagedExportKey = takeEnrollmentExportKey();
    if (!stagedExportKey) return;

    // (2) Bearer + `user_id` are both required. `user_id` comes from the
    // login response subject — server-assigned, never a literal, never
    // derivable client-side (a v5 over the anchor id + tenant scope). No
    // subject (a failed login/mint) → defer.
    if (!input.token || !input.subject) return;

    // (3) Read-before-write: already-sealed row → no birth, the unwrap
    // path (TKT-125i) owns it. A 404 `keys_not_found` is Core affirmatively
    // reporting ABSENCE (TKT-255) — the birth trigger, treated as empty
    // below. Any OTHER read failure is an UNKNOWN state — rethrown to the
    // defer below rather than birthing into it.
    let existing: WrappedKeysResponse | null = null;
    try {
      existing = await authApi.fetchWrappedKeys(input.token);
    } catch (err) {
      if (!isKeysNotFound(err)) throw err;
    }

    const sealed = existing;
    const sealedConsumerRow = !!sealed && hasStoredBlobs(sealed);

    // A sealed consumer row with NO provider leg needs nothing at all: no
    // birth, no unwrap, no backend load — the pre-fix short-circuit,
    // byte-identical for every consumer caller (register, dashboard). The
    // provider leg is the only reason to touch a sealed row.
    if (sealedConsumerRow && !input.provisionProviderKeys) return;

    const backend = await loadCryptoBackend();

    // (4) The CRK the provider leg consumes, resolved on BOTH bundle
    // states so the leg at (6) is independent of the consumer birth
    // branch. Declared OUTSIDE the branch: a sealed row recovers it by
    // unwrapping the stored bundle; an absent row gets it from the birth
    // ceremony. `undefined` means "no CRK in scope" (a sealed row whose
    // unwrap failed) and the leg is skipped.
    let providerCrk: Uint8Array | undefined;

    if (sealedConsumerRow) {
      // (5a) Sealed row: the birth already ran on an earlier surface, so
      // the consumer bundle is NOT re-birthed — the read-before-write
      // semantics above are unchanged. The provider leg STILL runs: recover
      // the CRK by unwrapping the stored bundle with the staged export
      // key, the same construction the login page uses (`loginUnwrap` over
      // the verbatim wire blobs). A consumer caller (flag off) never needs
      // the CRK, so the unwrap is skipped entirely. An unwrap failure (a
      // row sealed before TKT-125r carries no identity wrap; a mismatched
      // export key) is caught by the shared defer — the provider leg
      // degrades exactly like every other leg.
      if (input.provisionProviderKeys) {
        const unwrapped = await loginUnwrap(
          backend,
          { tenantId: input.tenantId, sub: stagedExportKey.sub },
          {
            exportKey: stagedExportKey.exportKey,
            rootKekWrapSalt: base64ToBytes(sealed.rootkek_wrap_salt),
            // The provider salt rides only when the row already carries
            // provider material — an empty value means "not served", so it
            // is omitted rather than decoded into zero bytes.
            providerKekSalt: sealed.kek_salt
              ? base64ToBytes(sealed.kek_salt)
              : undefined,
            fetchWrappedBlobs: (ctx) =>
              Promise.resolve(mapWrappedKeysToLoginUnwrapBlobs(sealed, ctx)),
          },
        );
        providerCrk = unwrapped.crk;
      }
    } else {
      // (5b) Birth path — the read-before-write found no sealed bundle.
      // Fresh 32 B CSPRNG rootKEK (the per-birth genesis secret,
      // TKT-125s) plus a fresh 32 B CSPRNG salt per tenant (non-secret).
      // One `random32` draw per value, never a reused draw: the SAME salt
      // value must reach the ceremony and the store — a different salt
      // produces a `wrapped_rootkek` blob that cannot unwrap.
      const rootKek = backend.random32();
      const rootKekWrapSalt = backend.random32();

      const ceremonyResult = await runPostEnrollmentCeremony(
        backend,
        stagedExportKey.exportKey,
        rootKek,
        { tenantId: input.tenantId, sub: stagedExportKey.sub },
        rootKekWrapSalt,
      );
      providerCrk = ceremonyResult.keys.crk;

      // The ceremony staged the handoff WITHOUT the salt (ceremony.ts is
      // another lane's file). Compose the salt in and re-stage so
      // `takeStagedCrkHandoff()` carries it to the store.
      const handoff = takeStagedCrkHandoff();
      if (handoff) {
        stageCrkHandoff({
          ...handoff,
          rootKekWrapSalt: bytesToBase64(rootKekWrapSalt),
        });

        // Re-read the re-staged handoff so the POST carries the
        // ceremony's blobs and the salt it actually consumed.
        const salted = takeStagedCrkHandoff();
        // `wrappedCrk` is a union: a produced blob, or a `PendingPinHandoff`
        // marker for a wrap whose AAD purpose token is still UNPINNED. A
        // pending-pin slot carries no bytes — there is nothing storable, so
        // the write is skipped rather than fabricated. A missing handoff or
        // salt is the same skip: the consumer store is best-effort, and the
        // provider leg at (6) still runs from the ceremony CRK already in
        // hand — the consumer bundle's outcome never gates the provider leg.
        if (
          salted?.rootKekWrapSalt &&
          isWrappedBlobHandoff(salted.wrappedCrk)
        ) {
          await authApi.storeWrappedKeys(
            {
              user_id: input.subject,
              wrapped_crk: salted.wrappedCrk.ctB64,
              wrapped_crk_nonce: salted.wrappedCrk.nonceB64,
              // TKT-125r: the ceremony's OWN KEK_identity wrap (row 5) — the
              // handoff produces it at birth, so the store body now carries its
              // ct + nonce VERBATIM alongside positions 1-5, never in place of
              // them. Sent on every birth; absent only on a pre-ticket client,
              // where the gateway's optional-store ruling skips the column.
              wrapped_kek_identity: salted.wrappedKekIdentity.ctB64,
              wrapped_kek_identity_nonce: salted.wrappedKekIdentity.nonceB64,
              wrapped_rootkek: salted.wrappedRootKek.ctB64,
              wrapped_rootkek_nonce: salted.wrappedRootKek.nonceB64,
              rootkek_wrap_salt: salted.rootKekWrapSalt,
              // TKT-125u: the own-data bundle (positions 9-11) — the birth
              // handoff's OWN wrap, its nonce, and the non-secret salt the
              // derivation consumed, all VERBATIM, never in place of positions
              // 1-5 or the identity pair. Sent on every birth; absent only on a
              // pre-ticket handoff, where the gateway's optional-store ruling
              // skips the columns. The plaintext own-data KEK never appears in
              // this body — it is dropped inside `runOwnDataLeg` at derivation
              // time (AC8).
              ...(salted.wrappedOwnDataKey && salted.ownDataKEKSaltB64
                ? {
                    wrapped_own_data_key: salted.wrappedOwnDataKey.ctB64,
                    wrapped_own_data_key_nonce:
                      salted.wrappedOwnDataKey.nonceB64,
                    own_data_kek_salt: salted.ownDataKEKSaltB64,
                  }
                : {}),
            },
            input.token,
          );
        }
      }
    }

    // (6) Provider leg (TKT-343): provision the provider long-term
    // keypair from the CRK resolved at (5) — the ceremony's on the birth
    // path, the unwrap's on the sealed path. Runs AFTER the consumer
    // bundle leg, so a failure here (no provider row, store down, no
    // cached bearer) is caught by the same defer below and never
    // un-stores the consumer bundle. `sub` is the staged enroll sub the
    // ceremony consumed (the wrap AAD must match the login-unwrap ctx),
    // never the users-row subject. Idempotent: the server (TKT-051r)
    // refuses differing material with no overwrite, so a re-run never
    // replaces an already-provisioned keypair.
    if (input.provisionProviderKeys && providerCrk) {
      await provisionProviderKeys(
        backend,
        providerCrk,
        input.tenantId,
        stagedExportKey.sub,
      );
    }
  } catch {
    // Deferred: the store write is best-effort — the ceremony runs on a
    // surface the user is already using. The dashboard renders either way;
    // the user can still log in and re-run later.
  }
}
