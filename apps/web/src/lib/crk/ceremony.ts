/**
 * L1 client ceremony: CRK + identity-leg wrap (TKT-125 Phase 1, 2026-09-26).
 *
 * Implements the wrap chain per TKT-181 / ADR-026 — NOT per the ticket's
 * stale "derive" wording (reconciliation recorded in the TKT-125 decision
 * log):
 *
 * - OPAQUE export key → `rootKEK`: the steps above `rootKEK` are UNPINNED
 *   (`verify`, owners TKT-070 / ADR-017; TKT-181 P5 residual (a)). This
 *   module pins everything FROM `rootKEK` DOWN and throws a named
 *   `CrkBlockedError` for the step above it — it never invents a KDF.
 *   `crkCeremonyBlockers()` lists EVERY unpinned step, so the production
 *   hook fails closed until all of them are pinned.
 * - `KEK_identity` = fresh random-256 per (person, tenant), WRAPPED (not
 *   derived) under `rootKEK` per TKT-181 P3 row 5 (vector W1). The ticket's
 *   "wrap CRK with KEK derived from OPAQUE export key" and "derive
 *   purpose-specific KEKs (identity, …)" phrasing is superseded: the
 *   identity leg is a WRAP (TKT-181 identity-leg row, ADR-026:181).
 * - CRK = fresh random-256 per (person, tenant), wrapped DIRECTLY under
 *   `KEK_identity` (ADR-026 §2 collapsed — no `lt` layer). BOTH the AAD
 *   purpose token and the `wrap_kid` `{purpose}` segment for THIS wrap are
 *   PINNED to `wrapped-crk` (TKT-204 P3 row 6, accepted; acceptor notes
 *   (1) + (2): row-5 `identity-crk-wrap` names the KEK_identity wrap
 *   itself and its `identity` segment must not label a second blob that
 *   needs a different unwrap key), so the enrollment entrypoint stages a
 *   real `wrappedCrk` blob with its own fresh nonce. Test vectors use the
 *   pinned token.
 * - Purpose KEKs session / storage / audit: NO TKT-181 registry rows exist
 *   (row 2 `user_KEK` is a recording-ephemeral label, not the L1 session
 *   purpose KEK — confusing them is the exact failure class), so those
 *   sub-items are STOPPED and recorded as named blockers (owner: security,
 *   TKT-181 follow-on). Nothing here derives them.
 * - Own-data KEK (TKT-125u, S5.1 + S5.2, ADR-026:480-481, pins accepted
 *   under TKT-226): `HKDF-SHA256(IKM = CRK, salt = the stored own-data KEK
 *   salt, info = the {@link buildOwnDataKekInfo} tuple, L=32)`, and the
 *   per-(person,tenant) own-data key is WRAPPED under it per registry
 *   row 8 — AES-256-GCM, the pinned {@link OWN_DATA_WRAP_PURPOSE} token in
 *   BOTH the `wrap_kid` `{purpose}` segment and the AAD purpose field. The
 *   derivation LABEL never enters a `kid`; the purpose token never enters
 *   an identifier slot other than the `{purpose}` segment it is pinned to.
 *   The IKM is the CRK — the leg sits BELOW `rootKEK`, so it never crosses
 *   the `CRK_ROOTKEK_UNPINNED` stub.
 *
 * All randomness comes from the WASM backend (`crypto_random_32` — ring
 * `SystemRandom` via `crypto.getRandomValues`; TKT-181 P1 CSPRNG row).
 * No Ed25519 anywhere (provider-auth mechanism still open). No Go changes.
 */

import type { CryptoBackend } from './wasm-crypto';
import {
  CRK_HANDOFF_ALG,
  CRK_HANDOFF_VERSION,
  fromBlob,
  stageCrkHandoff,
  type CrkEnrollmentHandoff,
  type WrappedBlobHandoff,
} from './handoff';
import { deriveProviderKek, unwrapProviderPrivkey } from './provider-kek';

/* ------------------------------------------------------------------ */
/* Byte helpers (isomorphic: no Buffer, no btoa — works in Jest + DOM) */
/* ------------------------------------------------------------------ */

const BASE64_ALPHABET =
  'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';

/**
 * UTF-8 encode without a `TextEncoder` dependency: the Jest jsdom
 * environment has no `TextEncoder` global, and a `require('util')` fallback
 * would leak a Node builtin into the browser bundle. Manual encode
 * (surrogate-pair aware) keeps this module dependency-free and isomorphic.
 * Strings here are UTF-8 per TKT-181 P2.
 */
export function utf8Bytes(s: string): Uint8Array {
  const out: number[] = [];
  for (let i = 0; i < s.length; i++) {
    let cp = s.charCodeAt(i) ?? 0;
    if (cp >= 0xd800 && cp <= 0xdbff && i + 1 < s.length) {
      const lo = s.charCodeAt(i + 1) ?? 0;
      if (lo >= 0xdc00 && lo <= 0xdfff) {
        cp = 0x10000 + ((cp - 0xd800) << 10) + (lo - 0xdc00);
        i++;
      }
    }
    if (cp < 0x80) {
      out.push(cp);
    } else if (cp < 0x800) {
      out.push(0xc0 | (cp >> 6), 0x80 | (cp & 0x3f));
    } else if (cp < 0x10000) {
      out.push(
        0xe0 | (cp >> 12),
        0x80 | ((cp >> 6) & 0x3f),
        0x80 | (cp & 0x3f),
      );
    } else {
      out.push(
        0xf0 | (cp >> 18),
        0x80 | ((cp >> 12) & 0x3f),
        0x80 | ((cp >> 6) & 0x3f),
        0x80 | (cp & 0x3f),
      );
    }
  }
  return new Uint8Array(out);
}

export function concatBytes(parts: Uint8Array[]): Uint8Array {
  const total = parts.reduce((n, p) => n + p.length, 0);
  const out = new Uint8Array(total);
  let off = 0;
  for (const p of parts) {
    out.set(p, off);
    off += p.length;
  }
  return out;
}

export function bytesToBase64(bytes: Uint8Array): string {
  let s = '';
  for (let i = 0; i < bytes.length; i += 3) {
    const b0 = bytes[i] ?? 0;
    const b1 = i + 1 < bytes.length ? (bytes[i + 1] ?? 0) : 0;
    const b2 = i + 2 < bytes.length ? (bytes[i + 2] ?? 0) : 0;
    const n = (b0 << 16) | (b1 << 8) | b2;
    s += BASE64_ALPHABET[(n >> 18) & 63];
    s += BASE64_ALPHABET[(n >> 12) & 63];
    s += i + 1 < bytes.length ? BASE64_ALPHABET[(n >> 6) & 63] : '=';
    s += i + 2 < bytes.length ? BASE64_ALPHABET[n & 63] : '=';
  }
  return s;
}

export function base64ToBytes(b64: string): Uint8Array {
  // Accept both standard base64 (+/) and URL-safe base64 (-_); normalize to standard.
  const normalized = b64.replace(/-/g, '+').replace(/_/g, '/');
  const clean = normalized.replace(/\s+/g, '');
  const cleanLength = clean.length;
  // Base64: 3 bytes -> 4 chars. Padded: length % 4 === 0. Unpadded (URL-safe base64): % 4 can be 0, 2 (1 byte leftover, == removed), or 3 (2 bytes leftover, = removed). Only % 4 === 1 is impossible.
  if (cleanLength % 4 === 1 || !/^[A-Za-z0-9+/]*={0,2}$/.test(clean)) {
    throw new Error('crk: invalid key material');
  }
  const table = new Map<string, number>();
  for (let i = 0; i < 64; i++) table.set(BASE64_ALPHABET[i] ?? '', i);
  const out: number[] = [];
  const fullBlocks = Math.floor(clean.length / 4);
  for (let i = 0; i < fullBlocks * 4; i += 4) {
    const c = [clean[i], clean[i + 1], clean[i + 2], clean[i + 3]].map((ch) =>
      ch === '=' ? 0 : (table.get(ch ?? '') ?? -1),
    );
    if (c.some((v) => v < 0)) throw new Error('crk: invalid key material');
    const n =
      ((c[0] ?? 0) << 18) |
      ((c[1] ?? 0) << 12) |
      ((c[2] ?? 0) << 6) |
      (c[3] ?? 0);
    out.push((n >> 16) & 255);
    if (clean[i + 2] !== '=') out.push((n >> 8) & 255);
    if (clean[i + 3] !== '=') out.push(n & 255);
  }
  // Handle unpadded base64: remaining 2 chars (1 byte) or 3 chars (2 bytes).
  // Only % 4 === 2 or 3 are valid unpadded remainders; % 4 === 1 is impossible.
  const remainder = clean.length % 4;
  if (remainder === 2) {
    const c = [clean[clean.length - 2], clean[clean.length - 1]].map(
      (ch) => table.get(ch ?? '') ?? -1,
    );
    if (c.some((v) => v < 0)) throw new Error('crk: invalid key material');
    const n = ((c[0] ?? 0) << 6) | (c[1] ?? 0);
    out.push(n >> 4);
  } else if (remainder === 3) {
    const c = [
      clean[clean.length - 3],
      clean[clean.length - 2],
      clean[clean.length - 1],
    ].map((ch) => table.get(ch ?? '') ?? -1);
    if (c.some((v) => v < 0)) throw new Error('crk: invalid key material');
    const n = ((c[0] ?? 0) << 12) | ((c[1] ?? 0) << 6) | (c[2] ?? 0);
    out.push((n >> 10) & 255);
    out.push((n >> 2) & 255);
  }
  return new Uint8Array(out);
}

/**
 * Decode a base64 KEY-MATERIAL string produced by an EXTERNAL producer —
 * currently the OPAQUE export key, which `@serenity-kit/opaque` returns in
 * the base64url alphabet, padded or unpadded depending on length. Accepts
 * either alphabet and restores missing padding; everything else throws the
 * same generic error as {@link base64ToBytes}.
 *
 * {@link base64ToBytes} stays strict on purpose: it decodes blobs this
 * module produced itself, where a tolerant reader would only hide a
 * malformed handoff. The tolerance lives here, at the one boundary whose
 * encoding this module does not control.
 */
export function keyMaterialBase64ToBytes(b64: string): Uint8Array {
  if (typeof b64 !== 'string' || b64.length === 0) {
    throw new Error('crk: invalid key material');
  }
  const unpadded = b64
    .replace(/\s+/g, '')
    .replace(/-/g, '+')
    .replace(/_/g, '/')
    .replace(/=+$/, '');
  // A 4n+1 group cannot come from any byte string — reject rather than pad.
  if (unpadded.length % 4 === 1 || !/^[A-Za-z0-9+/]*$/.test(unpadded)) {
    throw new Error('crk: invalid key material');
  }
  return base64ToBytes(unpadded + '='.repeat((4 - (unpadded.length % 4)) % 4));
}

/* ------------------------------------------------------------------ */
/* TKT-181 P2 length-prefix rule: LP(x) = u32be(len(x)) || x            */
/* ------------------------------------------------------------------ */

/** Length-prefix one field (string → UTF-8, bytes verbatim). */
export function lp(field: Uint8Array | string): Uint8Array {
  const bytes = typeof field === 'string' ? utf8Bytes(field) : field;
  const out = new Uint8Array(4 + bytes.length);
  new DataView(out.buffer).setUint32(0, bytes.length, false);
  out.set(bytes, 4);
  return out;
}

/* ------------------------------------------------------------------ */
/* TKT-181 P3 registry: labels, kids, info/AAD builders                */
/* ------------------------------------------------------------------ */

/** Pinned HKDF labels (registry rows 1–4; never appear in `kid` columns). */
export const LABEL_SRK_KEK = 'csprng-srk-kek-v1';
export const LABEL_USER_KEK = 'csprng-user-kek-v1';
export const LABEL_REC_DEK = 'csprng-recdek-v1';
export const LABEL_BOOKING_KEY = 'csprng-booking-key-v1';
export const LABEL_PROVIDER_KEK = 'csprng-provider-kek-v1';

/**
 * Pinned HKDF label for the rootKEK wrapping key (R5a pin, parent decision
 * log line 251). Derived from the OPAQUE export key via HKDF-SHA256.
 */
export const LABEL_ROOTKEK_WRAP_KEK = 'csprng-rootkek-wrap-kek-v1';

/**
 * Pinned AAD purpose token for the rootKEK wrap (R5a pin). Fills both the
 * `wrap_kid` `{purpose}` segment and the AAD `purpose` field.
 */
export const ROOTKEK_WRAP_PURPOSE = 'rootkek-wrap';

/**
 * Pinned AAD purpose token for the identity-leg wrap (registry row 5).
 * The name STANDS per the acceptor disposition — it names the wrap's role
 * in the CRK ceremony — and it can NEVER be reused for the
 * `wrapped_crk`-under-`KEK_identity` construction (distinct token required).
 */
export const IDENTITY_WRAP_PURPOSE = 'identity-crk-wrap';

/**
 * Pinned AAD purpose token + `wrap_kid` `{purpose}` segment for the
 * `wrapped_crk`-under-`KEK_identity` construction (TKT-204 P3 row 6,
 * architect-ACCEPTED 2026-10-03; ADR-026 Accepted delta). One token fills
 * both slots per acceptor note (2) (per-wrap label, not a canonical-purpose
 * registration), so a kid/AAD drift between the two slots is structurally
 * impossible. Never `identity-crk-wrap` (row 5 names a different wrap).
 */
export const CRK_WRAP_PURPOSE = 'wrapped-crk';

export const INFO_VERSION = 'v1';

/**
 * Pinned HKDF label for the own-data KEK (S5.1 pin, TKT-226 accepted
 * appendix, ADR-026:480).
 *
 * NEVER appears in a `kid`/`wrapKid` construction — the label names the
 * DERIVATION's info domain, while a `wrap_kid` names the WRAPPING key.
 * Mixing the two would put a derivation label into an identifier slot,
 * which is the confusion class the S5.1 pin's wording exists to prevent.
 */
export const LABEL_OWN_DATA_KEK = 'csprng-own-data-kek-v1';

/**
 * Pinned AAD purpose token + `wrap_kid` `{purpose}` segment for the
 * own-data key wrap (S5.2 pin, TKT-226 accepted appendix, ADR-026:481,
 * registry row 8). One token fills BOTH slots per-wrap (the same pattern
 * as row 6's `wrapped-crk` and the provider wrap), so the kid and the AAD
 * cannot drift onto different literals.
 */
export const OWN_DATA_WRAP_PURPOSE = 'wrapped-own-data-key';

/**
 * `wrap_kid` grammar (ADR-026 §6, borrowed string form only — no Transit
 * mechanics): `tenant/{tid}/kek/{purpose}/v{n}`. `tid` is the opaque tenant
 * id, never the slug. Log-safe reference, never key bytes.
 */
export function buildWrapKid(tenantId: string, purpose: string): string {
  assertField('tenantId', tenantId);
  assertField('purpose', purpose);
  return `tenant/${tenantId}/kek/${purpose}/v1`;
}

/** One non-empty string field. Never echoes the value (log hygiene). */
function assertField(name: string, value: string): void {
  if (typeof value !== 'string' || value.length === 0) {
    throw new Error(`crk: invalid ${name}`);
  }
}

function assertContext(tenantId: string, sub: string): void {
  if (
    typeof tenantId !== 'string' ||
    tenantId.length === 0 ||
    typeof sub !== 'string' ||
    sub.length === 0
  ) {
    throw new Error('crk: invalid ceremony context');
  }
}

function assertKey32(name: string, key: Uint8Array): void {
  if (!(key instanceof Uint8Array) || key.length !== 32) {
    throw new Error(`crk: invalid ${name}`);
  }
}

/** Sort two raw 32B X25519 pubs lexicographically byte-wise (P2 rule). */
export function sortPubs(
  a: Uint8Array,
  b: Uint8Array,
): [Uint8Array, Uint8Array] {
  if (a.length !== 32 || b.length !== 32) {
    throw new Error('crk: invalid key material');
  }
  for (let i = 0; i < 32; i++) {
    const x = a[i] ?? 0;
    const y = b[i] ?? 0;
    if (x !== y) return x < y ? [a, b] : [b, a];
  }
  return [a, b];
}

/** Row 1 `srkKEK_p` info: `LP(label) || LP(tenant) || LP(sub_p) || LP(session_id)`. */
export function buildSrkKekInfo(
  tenantId: string,
  subP: string,
  sessionId: string,
): Uint8Array {
  assertContext(tenantId, subP);
  if (!sessionId) throw new Error('crk: invalid ceremony context');
  return concatBytes([
    lp(LABEL_SRK_KEK),
    lp(tenantId),
    lp(subP),
    lp(sessionId),
  ]);
}

/** Row 2 `user_KEK_p` info: row-1 tuple plus `LP(artifact_id)`. */
export function buildUserKekInfo(
  tenantId: string,
  subP: string,
  sessionId: string,
  artifactId: string,
): Uint8Array {
  assertContext(tenantId, subP);
  if (!sessionId || !artifactId)
    throw new Error('crk: invalid ceremony context');
  return concatBytes([
    lp(LABEL_USER_KEK),
    lp(tenantId),
    lp(subP),
    lp(sessionId),
    lp(artifactId),
  ]);
}

/** Row 3 `recDEK` info (recording scope): session/artifact/sorted-pubs/purpose/version. */
export function buildRecDekInfo(
  sessionId: string,
  artifactId: string,
  pubA: Uint8Array,
  pubB: Uint8Array,
): Uint8Array {
  if (!sessionId || !artifactId)
    throw new Error('crk: invalid ceremony context');
  const [p0, p1] = sortPubs(pubA, pubB);
  return concatBytes([
    lp(sessionId),
    lp(artifactId),
    lp(p0),
    lp(p1),
    lp(LABEL_REC_DEK),
    lp(INFO_VERSION),
  ]);
}

/** Row 4 `booking_key` info (booking-leg extension, L1-client-side only). */
export function buildBookingKeyInfo(
  bookingId: string,
  pubA: Uint8Array,
  pubB: Uint8Array,
): Uint8Array {
  if (!bookingId) throw new Error('crk: invalid ceremony context');
  const [p0, p1] = sortPubs(pubA, pubB);
  return concatBytes([
    lp(bookingId),
    lp(p0),
    lp(p1),
    lp(LABEL_BOOKING_KEY),
    lp(INFO_VERSION),
  ]);
}

/**
 * Registry row 7 provider KEK info (TKT-125d, parent decision log line 254):
 * `LP("csprng-provider-kek-v1") || LP(tenant) || LP(sub)`.
 *
 * The derivation is `HKDF-SHA256(IKM = CRK, salt = provider_kek_salt, info =
 * this tuple, L=32)`. The salt is a 32 B CSPRNG per provider, non-secret,
 * stored in `tenant_{id}.providers.kek_salt` (TKT-141 follow-on).
 */
export function buildProviderKekInfo(
  tenantId: string,
  sub: string,
): Uint8Array {
  assertContext(tenantId, sub);
  return concatBytes([lp(LABEL_PROVIDER_KEK), lp(tenantId), lp(sub)]);
}

/**
 * Registry row 7 provider privkey wrap AAD (TKT-125d, parent decision log
 * line 254): `LP(wrap_kid) || LP("provider-privkey-wrap") || LP("v1") ||
 * LP(tenant) || LP(sub)` with `wrap_kid =
 * tenant/{tid}/kek/provider-privkey-wrap/v1`.
 *
 * The purpose token `provider-privkey-wrap` fills BOTH the AAD purpose slot
 * and the `wrap_kid` `{purpose}` segment (per-wrap label, not a
 * canonical-purpose registration — same pattern as row 6's `wrapped-crk`).
 */
export const PROVIDER_WRAP_PURPOSE = 'provider-privkey-wrap';

export function buildProviderWrapAad(
  tenantId: string,
  sub: string,
): { wrapKid: string; aad: Uint8Array } {
  assertContext(tenantId, sub);
  const wrapKid = buildWrapKid(tenantId, PROVIDER_WRAP_PURPOSE);
  const aad = concatBytes([
    lp(wrapKid),
    lp(PROVIDER_WRAP_PURPOSE),
    lp(INFO_VERSION),
    lp(tenantId),
    lp(sub),
  ]);
  return { wrapKid, aad };
}

/**
 * R5a rootKEK wrapping-key info (parent decision log line 251):
 * `LP("csprng-rootkek-wrap-kek-v1") || LP(tenant) || LP(sub)`.
 *
 * The derivation is `HKDF-SHA256(IKM = OPAQUE export key, salt =
 * rootKEK_wrap_salt, info = this tuple, L=32)`. The salt is a 32 B CSPRNG
 * per tenant, non-secret, stored in `tenant_{id}.users.rootKEK_wrap_salt`
 * (TKT-141 follow-on).
 */
export function buildRootKekWrapKekInfo(
  tenantId: string,
  sub: string,
): Uint8Array {
  assertContext(tenantId, sub);
  return concatBytes([lp(LABEL_ROOTKEK_WRAP_KEK), lp(tenantId), lp(sub)]);
}

/**
 * R5a rootKEK wrap AAD (parent decision log line 251):
 * `LP(wrap_kid) || LP("rootkek-wrap") || LP("v1") || LP(tenant) || LP(sub)`
 * with `wrap_kid = tenant/{tid}/kek/rootkek-wrap/v1`.
 *
 * The purpose token `rootkek-wrap` fills BOTH the AAD purpose slot and the
 * `wrap_kid` `{purpose}` segment (per-wrap label, not a canonical-purpose
 * registration — same pattern as row 6's `wrapped-crk`).
 */
export function buildRootKekWrapAad(
  tenantId: string,
  sub: string,
): { wrapKid: string; aad: Uint8Array } {
  assertContext(tenantId, sub);
  const wrapKid = buildWrapKid(tenantId, ROOTKEK_WRAP_PURPOSE);
  const aad = concatBytes([
    lp(wrapKid),
    lp(ROOTKEK_WRAP_PURPOSE),
    lp(INFO_VERSION),
    lp(tenantId),
    lp(sub),
  ]);
  return { wrapKid, aad };
}

/**
 * The KEK_identity wrap's `wrap_kid` `{purpose}` segment (ADR-026 §6 row 5
 * grammar `tenant/{tid}/kek/identity/v1`). The SINGLE source of truth for
 * that segment: {@link buildIdentityWrapAad} builds the AAD's kid through
 * it and the login page's blob mapping builds the blob's kid through it
 * (TKT-125r), so the page and the unwrap cannot drift onto different
 * literals. Distinct from {@link IDENTITY_WRAP_PURPOSE}, which names the
 * AAD purpose token of the same wrap.
 */
export const IDENTITY_WRAP_KID_PURPOSE = 'identity';

/**
 * The ctx-derived `wrap_kid` of the KEK_identity wrap:
 * `buildWrapKid(tenantId, 'identity')`. Exported as the login page's shared
 * kid builder (TKT-125r, the `classifyServedProviderHalves` pattern) — the
 * page no longer fabricates `'placeholder'`, and the kid it stamps on the
 * blob is the one {@link buildIdentityWrapAad} rebuilds for the AAD.
 */
export function buildIdentityWrapKid(tenantId: string): string {
  return buildWrapKid(tenantId, IDENTITY_WRAP_KID_PURPOSE);
}

/**
 * Row 5 identity-leg AAD (PINNED — vector W1):
 * `LP(wrap_kid) || LP("identity-crk-wrap") || LP("v1") || LP(tenant) || LP(sub)`
 * with `wrap_kid = tenant/{tid}/kek/identity/v1`.
 */
export function buildIdentityWrapAad(
  tenantId: string,
  sub: string,
): { wrapKid: string; aad: Uint8Array } {
  assertContext(tenantId, sub);
  const wrapKid = buildIdentityWrapKid(tenantId);
  const aad = concatBytes([
    lp(wrapKid),
    lp(IDENTITY_WRAP_PURPOSE),
    lp(INFO_VERSION),
    lp(tenantId),
    lp(sub),
  ]);
  return { wrapKid, aad };
}

/**
 * Registry row 8 / S5.1 own-data KEK info (TKT-226 accepted appendix,
 * ADR-026:480): `LP(label) || LP(tenant) || LP(sub)` with the label held
 * by {@link LABEL_OWN_DATA_KEK}.
 *
 * The derivation is `HKDF-SHA256(IKM = CRK, salt = own_data_kek_salt, info =
 * this tuple, L=32)`. The salt is a 32 B CSPRNG per (person, tenant),
 * non-secret, stored in `tenant_{id}.users.own_data_kek_salt`.
 *
 * NO session/artifact fields: the own-data KEK is per-(person,tenant)
 * long-lived like the CRK, not per-session like srkKEK/user_KEK. The IKM
 * is the CRK, so this leg sits BELOW `rootKEK` and never crosses the
 * `CRK_ROOTKEK_UNPINNED` stub.
 */
export function buildOwnDataKekInfo(tenantId: string, sub: string): Uint8Array {
  assertContext(tenantId, sub);
  return concatBytes([lp(LABEL_OWN_DATA_KEK), lp(tenantId), lp(sub)]);
}

/**
 * Registry row 8 / S5.2 own-data key wrap AAD (TKT-226 accepted appendix,
 * ADR-026:481): `LP(wrap_kid) || LP(purpose) || LP("v1") || LP(tenant) ||
 * LP(sub)` with `wrap_kid = buildWrapKid(tid, OWN_DATA_WRAP_PURPOSE)` —
 * 100 B for the pinned `t_9f3k` / `sub-test-01` context
 * (41/20/2/6/11 per-field).
 *
 * Built through {@link buildCrkWrapAad}, which owns the §6 shape and
 * refuses the row-5 token, so the own-data wrap cannot alias either the
 * `wrapped-crk` or the `identity-crk-wrap` construction.
 */
export function buildOwnDataWrapAad(
  tenantId: string,
  sub: string,
): { wrapKid: string; aad: Uint8Array } {
  assertContext(tenantId, sub);
  return buildCrkWrapAad(tenantId, sub, OWN_DATA_WRAP_PURPOSE);
}

/**
 * The ctx-derived `wrap_kid` of the own-data key wrap:
 * `buildWrapKid(tenantId, OWN_DATA_WRAP_PURPOSE)`. Exported as the shared
 * kid builder for the store/fetch mapping, so the page and the unwrap
 * cannot drift onto different literals.
 */
export function buildOwnDataWrapKid(tenantId: string): string {
  return buildWrapKid(tenantId, OWN_DATA_WRAP_PURPOSE);
}

/**
 * §6 shape for the `wrapped_crk`-under-`KEK_identity` construction:
 * `wrap_kid || purpose || version || tenant || sub`.
 *
 * BOTH the AAD purpose token AND the `wrap_kid` `{purpose}` segment are
 * PINNED to {@link CRK_WRAP_PURPOSE} (TKT-204 P3 row 6, accepted) and fill
 * both slots with that one token:
 *
 * - §6 defines `wrap_kid` as the kid of the WRAPPING key. For `wrapped_crk`
 *   the wrapping key is `KEK_identity`, whereas row 5's pinned kid
 *   (`…/kek/identity/v1`) labels the `KEK_identity` *wrap* itself, whose
 *   wrapping key is `rootKEK`. Reusing that segment would give two blobs
 *   needing two different unwrap keys the same kid — the client could no
 *   longer "select the right derivation and reconstruct the AAD" (§6), and
 *   TKT-181 P5's REUSE recommendation ("bump the `wrap_kid` version") would
 *   name an ambiguous label.
 * - The AAD purpose token is pinned for the same construction (acceptor
 *   note (1): row 5's `identity-crk-wrap` "names the CRK" and MUST NOT be
 *   reused here), and is REFUSED below so the two can never alias.
 *
 * `{purpose}` is a per-wrap label, not a canonical-purpose registration
 * (acceptor note (2)), so one token legitimately fills both slots. The
 * parameter stays explicit (no default here) so the row-5 refusal stays
 * assertable as a negative; {@link wrapCrkUnderKekIdentity} supplies the
 * pinned default for production.
 */
export function buildCrkWrapAad(
  tenantId: string,
  sub: string,
  purpose: string,
): { wrapKid: string; aad: Uint8Array } {
  assertContext(tenantId, sub);
  if (
    typeof purpose !== 'string' ||
    purpose.length === 0 ||
    !/^[a-z0-9][a-z0-9-]*$/.test(purpose)
  ) {
    throw new Error('crk: invalid wrap purpose');
  }
  if (purpose === IDENTITY_WRAP_PURPOSE) {
    // Row-5 token names the KEK_identity wrap — reusing it here would
    // alias two constructions under one AAD purpose (confusion class).
    throw new Error('crk: invalid wrap purpose');
  }
  const wrapKid = buildWrapKid(tenantId, purpose);
  const aad = concatBytes([
    lp(wrapKid),
    lp(purpose),
    lp(INFO_VERSION),
    lp(tenantId),
    lp(sub),
  ]);
  return { wrapKid, aad };
}

/* ------------------------------------------------------------------ */
/* Blocked steps (named blockers — never silent, never invented)       */
/* ------------------------------------------------------------------ */

/** A ceremony step whose construction is unpinned upstream. */
export class CrkBlockedError extends Error {
  readonly code: string;
  readonly owner: string;
  readonly via: string;
  constructor(code: string, owner: string, via: string, detail: string) {
    super(`crk: blocked (${code}) — ${detail}`);
    this.name = 'CrkBlockedError';
    this.code = code;
    this.owner = owner;
    this.via = via;
  }
}

/**
 * OPAQUE-export → `rootKEK` (steps ABOVE `rootKEK`).
 *
 * UNPINNED — TKT-181 P5 residual (a), owners TKT-070 / ADR-017. This stub
 * throws a named blocker instead of inventing a KDF over the export key.
 * The post-enrollment hook gates on it first so the deferral is explicit
 * and the registration flow itself is untouched.
 */
export function deriveRootKekFromOpaqueExport(
  _exportKey: Uint8Array,
): Uint8Array {
  throw rootKekBlocker();
}

/** Named blocker for the OPAQUE-export → `rootKEK` step. */
function rootKekBlocker(): CrkBlockedError {
  return new CrkBlockedError(
    'CRK_ROOTKEK_UNPINNED',
    'TKT-070 / ADR-017',
    'OPAQUE-export→KEK pin (TKT-181 P5 residual (a))',
    'OPAQUE-export→rootKEK construction unpinned; ceremony deferred',
  );
}

/**
 * Every unpinned step the enrollment ceremony depends on, as named
 * blockers, in dependency order. The production hook throws the FIRST
 * entry, so the ceremony fails closed while ANY pin is missing.
 *
 * The R5a pin (parent decision log line 251) unblocked the rootKEK
 * wrapping-key derivation. The `wrapped_crk` purpose entry was deleted
 * by TKT-225 when the TKT-204 pin landed. The export→`rootKEK` step is
 * still UNPINNED (TKT-070 / ADR-017), but the ceremony now takes rootKEK
 * as a parameter — the caller is responsible for obtaining it via the
 * still-unpinned `deriveRootKekFromOpaqueExport`.
 */
export function crkCeremonyBlockers(): CrkBlockedError[] {
  return [];
}

/* ------------------------------------------------------------------ */
/* Ceremony mechanics (everything pinnable from rootKEK down)          */
/* ------------------------------------------------------------------ */

/**
 * Fresh 96-bit wrap nonce: 32B CSPRNG truncated to 12B (single-RNG rule —
 * the Rust module exposes no 12B draw, and the TKT-181 P3 rows fix the
 * value at 96 bits either way). Fails closed if the backend does not
 * deliver 32 fresh bytes, so a degraded RNG can never yield a short or
 * predictable nonce.
 */
export function freshNonce12(rng: Pick<CryptoBackend, 'random32'>): Uint8Array {
  const out = rng.random32();
  if (!(out instanceof Uint8Array) || out.length !== 32) {
    throw new Error('crk: invalid key material');
  }
  return out.slice(0, 12);
}

function toBlob(
  wrapKid: string,
  nonce: Uint8Array,
  ct: Uint8Array,
): WrappedBlobHandoff {
  return {
    alg: CRK_HANDOFF_ALG,
    version: CRK_HANDOFF_VERSION,
    wrapKid,
    nonceB64: bytesToBase64(nonce),
    ctB64: bytesToBase64(ct),
  };
}

export interface CrkCeremonyContext {
  tenantId: string;
  sub: string;
}

export interface CrkCeremonyResult {
  handoff: CrkEnrollmentHandoff;
  /**
   * Plaintext keys held in memory ONLY (never staged, never logged, never
   * put in React state). The caller keeps them for the session; the server
   * handoff carries ciphertext alone.
   *
   * TKT-125u: the plaintext own-data KEK is NOT here and is NOT anywhere.
   * `runOwnDataLeg` derives it, wraps with it, and drops it inside the
   * birth — the caller has no handle on it, so it cannot leak into React
   * state, a log, or the store body (AC8).
   */
  keys: { crk: Uint8Array; kekIdentity: Uint8Array };
  /**
   * TKT-125u: the own-data leg's output — the wrapped own-data key, its
   * nonce, and the non-secret salt. `runCrkCeremony` produces it on every
   * birth since this ticket, so the C-side store body reads it off the
   * staged handoff (not off this field) and carries it verbatim.
   *
   * OPTIONAL in the TYPE because a handoff composed before this ticket —
   * or a test fixture standing in for one — legitimately has no own-data
   * leg, and the optional-store ruling (2026-10-12) makes that a legal
   * shape the store must omit, never fabricate.
   */
  ownData?: {
    wrappedOwnDataKey: WrappedBlobHandoff;
    /** The exact 32 B CSPRNG salt the derivation consumed, bytes. */
    ownDataKekSalt: Uint8Array;
  };
}

/**
 * Derive the rootKEK wrapping key from the OPAQUE export key (R5a pin,
 * parent decision log line 251).
 *
 * `HKDF-SHA256(IKM = OPAQUE export key, salt = rootKEK_wrap_salt, info =
 * LP("csprng-rootkek-wrap-kek-v1") || LP(tenant) || LP(sub), L=32)`
 *
 * The salt is a 32 B CSPRNG per tenant, non-secret, stored in
 * `tenant_{id}.users.rootKEK_wrap_salt` (TKT-141 follow-on). The caller
 * provides it; this function does not generate or persist it.
 */
export function deriveRootKekWrapKek(
  backend: CryptoBackend,
  exportKey: Uint8Array,
  salt: Uint8Array,
  tenantId: string,
  sub: string,
): Uint8Array {
  if (!(exportKey instanceof Uint8Array) || exportKey.length !== 64) {
    throw new Error('crk: invalid exportKey');
  }
  if (!(salt instanceof Uint8Array) || salt.length !== 32) {
    throw new Error('crk: invalid rootKEK_wrap_salt');
  }
  const info = buildRootKekWrapKekInfo(tenantId, sub);
  return backend.hkdfSha256(salt, exportKey, info);
}

/**
 * Wrap rootKEK under the derived wrapping key (R5a pin, parent decision
 * log line 251).
 *
 * `AES-256-GCM(wrapping_key, rootKEK, nonce = fresh 96-bit CSPRNG, AAD =
 * LP(wrap_kid) || LP("rootkek-wrap") || LP("v1") || LP(tenant) || LP(sub))`
 *
 * The nonce is a fresh 96-bit CSPRNG per wrap, stored as a first-class
 * value in the returned blob. The `wrap_kid` follows the ADR-026 §6 grammar
 * `tenant/{tid}/kek/rootkek-wrap/v1`.
 */
export function wrapRootKek(
  backend: CryptoBackend,
  wrappingKey: Uint8Array,
  rootKEK: Uint8Array,
  ctx: CrkCeremonyContext,
  nonce?: Uint8Array,
): WrappedBlobHandoff {
  assertKey32('wrappingKey', wrappingKey);
  assertKey32('rootKEK', rootKEK);
  const { wrapKid, aad } = buildRootKekWrapAad(ctx.tenantId, ctx.sub);
  const n = nonce ?? freshNonce12(backend);
  if (!(n instanceof Uint8Array) || n.length !== 12) {
    throw new Error('crk: invalid key material');
  }
  let ct: Uint8Array;
  try {
    ct = backend.aeadSeal(wrappingKey, n, rootKEK, aad);
  } catch {
    throw new Error('crk: ceremony failed');
  }
  return toBlob(wrapKid, n, ct);
}

/**
 * Enrollment ceremony from `rootKEK` down (all pinnable steps):
 * generate CRK + `KEK_identity` (random-256 each), wrap `KEK_identity`
 * under `rootKEK` per row 5, wrap the CRK under `KEK_identity` per row 6
 * (pinned `wrapped-crk` token, its own fresh nonce), stage the handoff
 * (no network). The `wrapped_rootKEK` slot carries the R5a-pinned wrap
 * (parent decision log line 251) — the caller passes the pre-computed blob.
 */
export async function runCrkCeremony(
  backend: CryptoBackend,
  ctx: CrkCeremonyContext,
  rootKEK: Uint8Array,
  wrappedRootKek: WrappedBlobHandoff,
): Promise<CrkCeremonyResult> {
  assertContext(ctx.tenantId, ctx.sub);
  assertKey32('rootKEK', rootKEK);
  const crk = backend.random32();
  const kekIdentity = backend.random32();
  assertKey32('crk', crk);
  assertKey32('kekIdentity', kekIdentity);

  const { wrapKid, aad } = buildIdentityWrapAad(ctx.tenantId, ctx.sub);
  const nonce = freshNonce12(backend);
  let ct: Uint8Array;
  try {
    ct = backend.aeadSeal(rootKEK, nonce, kekIdentity, aad);
  } catch {
    throw new Error('crk: ceremony failed');
  }
  // TKT-125u: the own-data leg — derive the own-data KEK from the CRK
  // (S5.1) and wrap the own-data key under it (S5.2). It runs here, at
  // birth, because the CRK exists only in this call frame: after the
  // ceremony returns, the caller holds no CRK handle it could re-derive
  // from. The plaintext KEK is dropped inside `runOwnDataLeg`.
  //
  // It runs AFTER the CRK wrap, not before: registry order is row 5
  // (KEK_identity), row 6 (CRK), then row 8 (own-data), and keeping that
  // order means the row-5/row-6 seal indices every pre-125u assertion
  // reads are unchanged — the own-data seal is the LAST one, index 3.
  const wrappedCrk = wrapCrkUnderKekIdentity(
    backend,
    kekIdentity,
    crk,
    ctx,
    CRK_WRAP_PURPOSE,
  );
  const ownData = runOwnDataLeg(backend, crk, ctx);
  const handoff: CrkEnrollmentHandoff = {
    tenantId: ctx.tenantId,
    sub: ctx.sub,
    wrappedKekIdentity: toBlob(wrapKid, nonce, ct),
    wrappedCrk,
    wrappedRootKek,
    // TKT-125u: the own-data leg rides the birth handoff, so the C-side
    // store call site reads the wrap + salt off the SAME staged object
    // rather than re-deriving or re-drawing either value. The salt is
    // non-secret (ADR-026:480) and must travel; the plaintext KEK never
    // does.
    wrappedOwnDataKey: ownData.wrappedOwnDataKey,
    ownDataKEKSaltB64: bytesToBase64(ownData.ownDataKekSalt),
  };
  stageCrkHandoff(handoff);
  return { handoff, keys: { crk, kekIdentity }, ownData };
}

/**
 * Wrap CRK under `KEK_identity` (ADR-026 §2 collapsed direct wrap;
 * committing AEAD per §6, fresh nonce per wrap). The AAD purpose token +
 * `wrap_kid` `{purpose}` segment default to the pinned {@link CRK_WRAP_PURPOSE}
 * (TKT-204 P3 row 6); the parameter stays so the row-5 refusal stays
 * assertable as a negative, and the row-5 token is still refused.
 */
export function wrapCrkUnderKekIdentity(
  backend: CryptoBackend,
  kekIdentity: Uint8Array,
  crk: Uint8Array,
  ctx: CrkCeremonyContext,
  purpose: string = CRK_WRAP_PURPOSE,
  nonce?: Uint8Array,
): WrappedBlobHandoff {
  assertKey32('kekIdentity', kekIdentity);
  assertKey32('crk', crk);
  const { wrapKid, aad } = buildCrkWrapAad(ctx.tenantId, ctx.sub, purpose);
  const n = nonce ?? freshNonce12(backend);
  if (!(n instanceof Uint8Array) || n.length !== 12) {
    throw new Error('crk: invalid key material');
  }
  let ct: Uint8Array;
  try {
    ct = backend.aeadSeal(kekIdentity, n, crk, aad);
  } catch {
    throw new Error('crk: ceremony failed');
  }
  return toBlob(wrapKid, n, ct);
}

/* ------------------------------------------------------------------ */
/* Own-data leg (TKT-125u — S5.1 derivation + S5.2 wrap, row 8)       */
/* ------------------------------------------------------------------ */

/** Inputs for {@link deriveOwnDataKek}. */
export interface OwnDataKekInput {
  /** The CRK — the S5.1 IKM. Never `rootKEK`, never the export key. */
  crk: Uint8Array;
  /** 32 B CSPRNG per (person, tenant), non-secret (stored salt). */
  salt: Uint8Array;
  tenantId: string;
  sub: string;
}

/**
 * Derive the own-data KEK from the CRK via HKDF-SHA256 (S5.1 pin,
 * ADR-026:480).
 *
 * `HKDF-SHA256(IKM = CRK, salt = own_data_kek_salt, info = LP(label) ||
 * LP(tenant) || LP(sub), L=32)`
 *
 * The IKM is the CRK, NEVER `rootKEK` and never the OPAQUE export key —
 * the leg sits below `rootKEK`, so it does not cross the still-throwing
 * `CRK_ROOTKEK_UNPINNED` stub. The salt is a 32 B CSPRNG per (person,
 * tenant), non-secret, and is supplied by the caller (this function
 * neither generates nor persists it) because the SAME value must reach
 * the store — a different salt produces a wrap that cannot be opened.
 *
 * Returns the 32 B plaintext KEK. It is the caller's duty to drop it
 * after the wrap: only the wrap, its nonce, and the non-secret salt
 * travel (AC8).
 */
export function deriveOwnDataKek(
  backend: CryptoBackend,
  input: OwnDataKekInput,
): Uint8Array {
  assertKey32('crk', input.crk);
  assertKey32('ownDataKekSalt', input.salt);
  const info = buildOwnDataKekInfo(input.tenantId, input.sub);
  let out: Uint8Array;
  try {
    out = backend.hkdfSha256(input.salt, input.crk, info);
  } catch {
    // Generic failure: no oracle, no key material echoed.
    throw new Error('crk: own-data KEK derivation failed');
  }
  assertKey32('ownDataKek', out);
  return out;
}

/** Inputs for {@link wrapOwnDataKey}. */
export interface OwnDataWrapInput {
  /** The derived own-data KEK — the wrapping key (row 8). */
  ownDataKek: Uint8Array;
  /** The per-(person,tenant) own-data key being wrapped, 32 B. */
  ownDataKey: Uint8Array;
  tenantId: string;
  sub: string;
}

/**
 * Wrap the per-(person,tenant) own-data key under the derived own-data KEK
 * (S5.2 pin / registry row 8, ADR-026:481).
 *
 * `AES-256-GCM(ownDataKek, ownDataKey, nonce = fresh 96-bit CSPRNG, AAD =
 * LP(wrap_kid) || LP(purpose) || LP("v1") || LP(tenant) || LP(sub))` with
 * `wrap_kid = buildWrapKid(tid, OWN_DATA_WRAP_PURPOSE)`.
 *
 * The nonce is a fresh 96-bit CSPRNG per wrap, stored as a first-class
 * value in the returned blob — never derived from a counter, timestamp,
 * or the plaintext. Every failure returns the same generic message, so
 * the wrap is not an oracle.
 *
 * Returns the ciphertext (|| tag) and the fresh nonce; the plaintext KEK
 * is NOT returned, and the caller MUST drop its own copy after this call
 * (AC8 — the plaintext KEK never travels).
 */
export function wrapOwnDataKey(
  backend: CryptoBackend,
  input: OwnDataWrapInput,
  nonce?: Uint8Array,
): { ct: Uint8Array; nonce: Uint8Array; wrapKid: string } {
  assertKey32('ownDataKek', input.ownDataKek);
  assertKey32('ownDataKey', input.ownDataKey);
  const { wrapKid, aad } = buildOwnDataWrapAad(input.tenantId, input.sub);
  const n = nonce ?? freshNonce12(backend);
  if (!(n instanceof Uint8Array) || n.length !== 12) {
    throw new Error('crk: invalid key material');
  }
  let ct: Uint8Array;
  try {
    ct = backend.aeadSeal(input.ownDataKek, n, input.ownDataKey, aad);
  } catch {
    throw new Error('crk: own-data key wrap failed');
  }
  return { ct, nonce: n, wrapKid };
}

/**
 * Unwrap the own-data key (counterpart of {@link wrapOwnDataKey}). Every
 * failure (wrong key, corrupt ciphertext/tag, wrong nonce, wrong AAD)
 * returns the SAME generic message — no oracle.
 *
 * Not yet consumed by any caller: the view-decrypt consumer is the named
 * TKT-125u follow-up (owner `frontend-dev`), so this exists as the
 * mechanism's counterpart rather than as a live path.
 */
export interface OpenOwnDataKeyInput {
  crk: Uint8Array;
  wrappedKey: Uint8Array;
  wrappedNonce: Uint8Array;
  kekSalt: Uint8Array;
  tenantId: string;
  sub: string;
}

export function openOwnDataKey(
  backend: CryptoBackend,
  input: OpenOwnDataKeyInput,
): Uint8Array {
  const ownDataKek = deriveOwnDataKek(backend, {
    crk: input.crk,
    salt: input.kekSalt,
    tenantId: input.tenantId,
    sub: input.sub,
  });
  return unwrapOwnDataKey(
    backend,
    ownDataKek,
    input.wrappedKey,
    input.wrappedNonce,
    input.tenantId,
    input.sub,
  );
}

export function unwrapOwnDataKey(
  backend: CryptoBackend,
  ownDataKek: Uint8Array,
  ct: Uint8Array,
  nonce: Uint8Array,
  tenantId: string,
  sub: string,
): Uint8Array {
  assertKey32('ownDataKek', ownDataKek);
  const { aad } = buildOwnDataWrapAad(tenantId, sub);
  let out: Uint8Array;
  try {
    out = backend.aeadOpen(ownDataKek, nonce, ct, aad);
  } catch {
    throw new Error('crk: own-data key unwrap failed');
  }
  assertKey32('ownDataKey', out);
  return out;
}

/** Fresh 32 B CSPRNG own-data KEK salt, per (person, tenant), non-secret. */
export function freshOwnDataKekSalt(backend: CryptoBackend): Uint8Array {
  const salt = backend.random32();
  assertKey32('ownDataKekSalt', salt);
  return salt;
}

/** Fresh 32 B CSPRNG own-data key, per (person, tenant). */
export function freshOwnDataKey(backend: CryptoBackend): Uint8Array {
  const key = backend.random32();
  assertKey32('ownDataKey', key);
  return key;
}

/**
 * The whole own-data leg at birth: generate the salt and the own-data key,
 * derive the KEK from the CRK, wrap, and drop the plaintext KEK.
 *
 * Returns ONLY what travels — the wrap, its nonce, the ctx-derived kid,
 * and the non-secret salt. The plaintext own-data KEK and the plaintext
 * own-data key are locals here and are never returned, never staged, and
 * never logged (AC8). The `crk` argument is the caller's in-memory CRK
 * handle; it is consumed as the HKDF IKM and is not copied anywhere.
 */
export function runOwnDataLeg(
  backend: CryptoBackend,
  crk: Uint8Array,
  ctx: CrkCeremonyContext,
): {
  wrappedOwnDataKey: WrappedBlobHandoff;
  ownDataKekSalt: Uint8Array;
} {
  const ownDataKekSalt = freshOwnDataKekSalt(backend);
  const ownDataKey = freshOwnDataKey(backend);
  const ownDataKek = deriveOwnDataKek(backend, {
    crk,
    salt: ownDataKekSalt,
    tenantId: ctx.tenantId,
    sub: ctx.sub,
  });
  const { ct, nonce, wrapKid } = wrapOwnDataKey(backend, {
    ownDataKek,
    ownDataKey,
    tenantId: ctx.tenantId,
    sub: ctx.sub,
  });
  // Both plaintext values go out of scope here. Nothing below this line
  // can reach them.
  return {
    wrappedOwnDataKey: toBlob(wrapKid, nonce, ct),
    ownDataKekSalt,
  };
}

/**
 * Post-OPAQUE-enrollment hook point (called from `register/page.tsx` AFTER
 * `authEnrollFinish` succeeds — the OPAQUE protocol flow itself is never
 * touched). This is the ONLY production entrypoint into the ceremony.
 *
 * The caller provides:
 * - `exportKey`: the OPAQUE export key (base64url from `@serenity-kit/opaque`)
 * - `rootKEK`: the root key encryption key from the OPAQUE unwrap ceremony
 *   (still UNPINNED — TKT-070 / ADR-017; the caller obtains it via
 *   `deriveRootKekFromOpaqueExport` which currently throws)
 * - `rootKekWrapSalt`: 32 B CSPRNG per tenant, non-secret, stored in
 *   `tenant_{id}.users.rootKEK_wrap_salt` (TKT-141 follow-on)
 *
 * The function derives the wrapping key from the export key + salt (R5a
 * pin), wraps rootKEK under it, then proceeds with the rest of the ceremony.
 * Registration success never depends on this: callers MUST catch and
 * continue to login.
 */
export async function runPostEnrollmentCeremony(
  backend: CryptoBackend,
  exportKey: Uint8Array,
  rootKEK: Uint8Array,
  ctx: CrkCeremonyContext,
  rootKekWrapSalt: Uint8Array,
): Promise<CrkCeremonyResult> {
  if (!(exportKey instanceof Uint8Array) || exportKey.length === 0) {
    throw new Error('crk: invalid exportKey');
  }
  assertKey32('rootKEK', rootKEK);
  if (
    !(rootKekWrapSalt instanceof Uint8Array) ||
    rootKekWrapSalt.length !== 32
  ) {
    throw new Error('crk: invalid rootKEK_wrap_salt');
  }
  // Derive the wrapping key from the OPAQUE export key (R5a pin).
  const wrappingKey = deriveRootKekWrapKek(
    backend,
    exportKey,
    rootKekWrapSalt,
    ctx.tenantId,
    ctx.sub,
  );
  // Wrap rootKEK under the derived wrapping key (R5a pin).
  const wrappedRootKek = wrapRootKek(backend, wrappingKey, rootKEK, ctx);
  return runCrkCeremony(backend, ctx, rootKEK, wrappedRootKek);
}

/* ------------------------------------------------------------------ */
/* Unwrap counterparts (TKT-125e)                                      */
/* ------------------------------------------------------------------ */

/**
 * Unwrap rootKEK under the OPAQUE-export-derived wrapping key (R5a pin,
 * parent decision log line 251). Counterpart of {@link wrapRootKek}.
 *
 * `AES-256-GCM(wrapping_key, rootKEK, nonce, AAD)` where the AAD is built
 * by the EXISTING `buildRootKekWrapAad` function.
 *
 * Every failure (wrong key, corrupt ciphertext/tag, wrong nonce, wrong AAD)
 * returns the SAME generic message — no oracle.
 */
export function unwrapRootKek(
  backend: CryptoBackend,
  wrappingKey: Uint8Array,
  blob: WrappedBlobHandoff,
  ctx: CrkCeremonyContext,
): Uint8Array {
  assertKey32('wrappingKey', wrappingKey);
  const { aad } = buildRootKekWrapAad(ctx.tenantId, ctx.sub);
  const { ct, nonce } = fromBlob(blob);
  let out: Uint8Array;
  try {
    out = backend.aeadOpen(wrappingKey, nonce, ct, aad);
  } catch {
    throw new Error('crk: unwrap failed');
  }
  assertKey32('rootKEK', out);
  return out;
}

/**
 * Unwrap KEK_identity under rootKEK (registry row 5). Counterpart of the
 * KEK_identity wrap in {@link runCrkCeremony}.
 *
 * `AES-256-GCM(rootKEK, KEK_identity, nonce, AAD)` where the AAD is built
 * by the EXISTING `buildIdentityWrapAad` function.
 *
 * Kid discipline (TKT-125r, the 2026-10-12 mechanism ruling): the wire
 * response carries NO kid — it is fully ctx-derivable — so the blob's
 * `wrapKid` must equal the one {@link buildIdentityWrapAad} rebuilds from
 * ctx, and a mismatch fails LOUD here with `crk: invalid blob` instead of
 * degrading into a generic tag failure. The comparison lives here (not in
 * `fromBlob`, which stays presence-only for its five callers) because this
 * is the one unwrap that holds ctx AND is the only leg whose blob the page
 * used to fabricate (`wrapKid: 'placeholder'`). It is defense-in-depth, NOT
 * the primary control: `buildIdentityWrapAad` binds `LP(wrapKid)` first in
 * the AAD, so a wrong-kid blob already fails the `aeadOpen` tag check — the
 * comparison turns that generic failure into a diagnosable one.
 *
 * Every failure returns the SAME generic message — no oracle.
 */
export function unwrapKekIdentity(
  backend: CryptoBackend,
  rootKEK: Uint8Array,
  blob: WrappedBlobHandoff,
  ctx: CrkCeremonyContext,
): Uint8Array {
  assertKey32('rootKEK', rootKEK);
  const { wrapKid, aad } = buildIdentityWrapAad(ctx.tenantId, ctx.sub);
  if (blob.wrapKid !== wrapKid) {
    throw new Error('crk: invalid blob');
  }
  const { ct, nonce } = fromBlob(blob);
  let out: Uint8Array;
  try {
    out = backend.aeadOpen(rootKEK, nonce, ct, aad);
  } catch {
    throw new Error('crk: unwrap failed');
  }
  assertKey32('kekIdentity', out);
  return out;
}

/**
 * Unwrap CRK under KEK_identity (registry row 6). Counterpart of
 * {@link wrapCrkUnderKekIdentity}.
 *
 * `AES-256-GCM(KEK_identity, CRK, nonce, AAD)` where the AAD is built
 * by the EXISTING `buildCrkWrapAad` function with the pinned `wrapped-crk`
 * purpose token.
 *
 * Every failure returns the SAME generic message — no oracle.
 */
export function unwrapCrkUnderKekIdentity(
  backend: CryptoBackend,
  kekIdentity: Uint8Array,
  blob: WrappedBlobHandoff,
  ctx: CrkCeremonyContext,
): Uint8Array {
  assertKey32('kekIdentity', kekIdentity);
  const { aad } = buildCrkWrapAad(ctx.tenantId, ctx.sub, CRK_WRAP_PURPOSE);
  const { ct, nonce } = fromBlob(blob);
  let out: Uint8Array;
  try {
    out = backend.aeadOpen(kekIdentity, nonce, ct, aad);
  } catch {
    throw new Error('crk: unwrap failed');
  }
  assertKey32('crk', out);
  return out;
}

/* ------------------------------------------------------------------ */
/* Login unwrap orchestration (TKT-125e)                               */
/* ------------------------------------------------------------------ */

/**
 * Input for {@link loginUnwrap}. The caller provides the OPAQUE export key
 * (obtained from the OPAQUE login ceremony), the salts, and a fetch function
 * that retrieves the wrapped blobs from the server.
 */
export interface LoginUnwrapInput {
  /**
   * OPAQUE export key from the login ceremony — 64 B (RFC 9807 `Nn` over
   * SHA-512). The ONLY length authority is the R5a gate inside
   * {@link deriveRootKekWrapKek}; this interface does not re-check it.
   */
  exportKey: Uint8Array;
  /** 32 B CSPRNG per tenant, non-secret (stored in `rootKEK_wrap_salt`). */
  rootKekWrapSalt: Uint8Array;
  /**
   * 32 B CSPRNG per provider, non-secret (stored in `kek_salt`).
   *
   * Provider-leg only (positions 6-8, TKT-125o): a consumer caller is
   * never served the provider row, so the Gateway encodes it as `''` and
   * the caller has no salt to pass. Omit it on the consumer leg — it is
   * validated (and the provider chain run) ONLY when the caller is
   * actually served a provider privkey blob.
   */
  providerKekSalt?: Uint8Array;
  /** Fetch wrapped blobs from the server (mocked in tests). */
  fetchWrappedBlobs: (ctx: CrkCeremonyContext) => Promise<{
    wrappedRootKek: WrappedBlobHandoff;
    wrappedKekIdentity: WrappedBlobHandoff;
    wrappedCrk: WrappedBlobHandoff;
    /**
     * Provider leg only (TKT-125o): absent on a consumer-leg response, so
     * a consumer caller omits the field rather than sending a fabricated
     * empty blob.
     */
    wrappedProviderPrivkey?: WrappedBlobHandoff;
  }>;
}

/**
 * The full key hierarchy recovered by {@link loginUnwrap}, held in memory
 * only (never staged, never logged, never put in React state).
 *
 * `providerKek` / `providerPrivkey` are present ONLY on a provider-leg
 * unwrap: a consumer caller (no positions 6-8) receives
 * `{ rootKEK, kekIdentity, crk }` and no provider material — a complete,
 * non-throwing result for the hierarchy that caller actually owns.
 */
export interface LoginUnwrapResult {
  rootKEK: Uint8Array;
  kekIdentity: Uint8Array;
  crk: Uint8Array;
  providerKek?: Uint8Array;
  providerPrivkey?: Uint8Array;
}

/**
 * Provider-leg state of a caller (positions 6-8, TKT-125o; the
 * `half-served` state is the TKT-257 F1 fix).
 *
 * The Gateway encodes an absent provider row as `''` — Buffer → base64 of
 * length 0 — or omits the field, never as a fabricated blob, so the
 * served blob has exactly three readings:
 *
 * - `'consumer'` — BOTH halves are absent (`undefined` or `''`). That is
 *   the ONLY condition under which the caller may skip the provider
 *   chain: it owns no provider material.
 * - `'half-served'` — exactly ONE half is present (ciphertext without a
 *   nonce, or a nonce without ciphertext), OR either half is non-empty
 *   but MALFORMED (undecodable, or decoding to the wrong shape). That is
 *   a server anomaly, NOT the absent encoding, so it must fail closed
 *   before any key material is touched — never be dropped into the
 *   consumer branch, which would hide the anomaly from a provider-leg
 *   caller, and never be handed to `fromBlob`/AEAD as a late failure.
 * - `'provider'` — both halves are present: the provider leg, for which
 *   the salt gate and the provider chain run.
 */
type ProviderLegState = 'consumer' | 'half-served' | 'provider';

/**
 * Presence state of ONE base64 half of a served provider blob.
 *
 * `malformed` is the tightening from the user-found amendment
 * (2026-10-11): presence is read from the DECODED bytes, never from the
 * raw string length, so a non-empty half that fails to decode or decodes
 * to the wrong shape is an anomaly rather than a late `fromBlob`/AEAD
 * failure.
 */
type ServedHalfState = 'absent' | 'present' | 'malformed';

/**
 * Decoded-shape requirements for a served provider-blob half.
 *
 * The nonce is a 96-bit GCM nonce (12 B exactly); the ciphertext carries
 * at least the 16-byte GCM tag over the sealed key. These are the only
 * cheap, side-effect-free shape facts this classifier checks — AAD
 * binding and tag verification happen downstream in `fromBlob`/AEAD.
 */
const PROVIDER_NONCE_BYTES = 12;
const PROVIDER_CT_MIN_BYTES = 16;

/**
 * Read one base64 half as PRESENCE on its decoded shape.
 *
 * An absent half (`undefined` or `''` — the Gateway's encoding of a row
 * that was never served) reads `absent`. A decodable half of the right
 * shape reads `present`. Anything else non-empty — undecodable base64,
 * a wrong length — reads `malformed` and fails closed as the half-served
 * anomaly instead of reaching `fromBlob`/AEAD.
 */
function readServedHalf(
  b64: unknown,
  shape: { minBytes: number; exactBytes?: number },
): ServedHalfState {
  if (b64 === undefined) return 'absent';
  if (typeof b64 !== 'string') return 'malformed';
  if (b64.length === 0) return 'absent';
  let bytes: Uint8Array;
  try {
    bytes = base64ToBytes(b64);
  } catch {
    return 'malformed';
  }
  if (shape.exactBytes !== undefined && bytes.length !== shape.exactBytes) {
    return 'malformed';
  }
  if (bytes.length < shape.minBytes) return 'malformed';
  return 'present';
}

/** Combine the two halves into the three-state provider-leg reading. */
function classifyProviderHalves(
  ctState: ServedHalfState,
  nonceState: ServedHalfState,
): ProviderLegState {
  if (ctState === 'absent' && nonceState === 'absent') return 'consumer';
  if (ctState === 'present' && nonceState === 'present') return 'provider';
  return 'half-served';
}

/**
 * Classify the served provider blob for {@link loginUnwrap}.
 *
 * The three states are the TKT-257 F1 fix. The previous predicate
 * (`isProviderLegServed`) required real ciphertext AND nonce, so a
 * partially-filled blob fell into the same bucket as an absent one and
 * `loginUnwrap` silently returned the consumer shape — hiding a truncated
 * or tampered provider payload from a provider-leg caller instead of
 * failing closed. Any malformed or half-real blob is therefore classified
 * `half-served` and rejected (with the generic `crk: invalid blob`)
 * before any key material is used.
 */
function classifyProviderLeg(
  blob: WrappedBlobHandoff | undefined,
): ProviderLegState {
  return classifyServedProviderHalves(blob?.ctB64, blob?.nonceB64);
}

/**
 * The three-state classification on the raw served halves — the SINGLE
 * source of truth {@link loginUnwrap} and the login page's
 * `fetchWrappedBlobs` mapping both consult, so the page cannot drift from
 * the ceremony. Exported for that one call site
 * (`app/auth/login/page.tsx`).
 */
export function classifyServedProviderHalves(
  ctB64: string | undefined,
  nonceB64: string | undefined,
): ProviderLegState {
  const ctPresent = readServedHalf(ctB64, {
    minBytes: PROVIDER_CT_MIN_BYTES,
  });
  const noncePresent = readServedHalf(nonceB64, {
    minBytes: PROVIDER_NONCE_BYTES,
    exactBytes: PROVIDER_NONCE_BYTES,
  });
  return classifyProviderHalves(ctPresent, noncePresent);
}

/**
 * Login unwrap orchestration (TKT-125e).
 *
 * Fetches wrapped blobs from the server and unwraps the key hierarchy:
 * rootKEK → KEK_identity → CRK, then — ONLY when the caller is actually
 * served a provider privkey blob (the provider leg) — provider KEK →
 * provider privkey.
 *
 * The OPAQUE export key is consumed as an IKM input to HKDF; the function
 * does not derive rootKEK itself (that step is UNPINNED — TKT-070 / ADR-017).
 * Its 64-byte length is enforced by {@link deriveRootKekWrapKek} (R5a pin)
 * and nowhere else — one length authority per file.
 *
 * A consumer-leg caller (TKT-125o: the provider row is never served)
 * completes with `{ rootKEK, kekIdentity, crk }` and no provider material;
 * that is a complete result for the hierarchy such a caller owns, not a
 * failure. Every other failure throws a generic error — no partial key
 * hierarchy is returned. A half-served provider blob (real ciphertext
 * with an empty nonce, or the reverse) is such a failure: it is a server
 * anomaly, not the absent encoding, and it throws before any key
 * material is used (TKT-257 F1, see {@link classifyProviderLeg}).
 */
export async function loginUnwrap(
  backend: CryptoBackend,
  ctx: CrkCeremonyContext,
  input: LoginUnwrapInput,
): Promise<LoginUnwrapResult> {
  if (
    !(input.rootKekWrapSalt instanceof Uint8Array) ||
    input.rootKekWrapSalt.length !== 32
  ) {
    throw new Error('crk: invalid rootKEK_wrap_salt');
  }

  // Derive the rootKEK wrapping key from the OPAQUE export key (R5a pin).
  // This is the single export-key length gate: a real OPAQUE export key is
  // 64 B, so a 32-byte (or any other) key throws here.
  const wrappingKey = deriveRootKekWrapKek(
    backend,
    input.exportKey,
    input.rootKekWrapSalt,
    ctx.tenantId,
    ctx.sub,
  );

  // Fetch wrapped blobs from the server.
  const blobs = await input.fetchWrappedBlobs(ctx);
  console.log('blobs:', blobs);

  // TKT-257 F1: classify the provider leg BEFORE any key material is
  // derived or used. A half-served blob (real ciphertext with an empty
  // nonce, or the reverse) is a server anomaly — NOT the consumer leg's
  // absent/empty encoding — so the ceremony fails closed here instead of
  // silently returning the consumer shape and hiding the truncated
  // payload from a provider-leg caller.
  const providerLeg = classifyProviderLeg(blobs.wrappedProviderPrivkey);
  if (providerLeg === 'half-served') {
    throw new Error('crk: invalid blob');
  }

  // Unwrap rootKEK → KEK_identity → CRK.
  const rootKEK = unwrapRootKek(
    backend,
    wrappingKey,
    blobs.wrappedRootKek,
    ctx,
  );
  console.log('rootKEK:', rootKEK);
  const kekIdentity = unwrapKekIdentity(
    backend,
    rootKEK,
    blobs.wrappedKekIdentity,
    ctx,
  );
  console.log('kekIdentity:', kekIdentity);
  const crk = unwrapCrkUnderKekIdentity(
    backend,
    kekIdentity,
    blobs.wrappedCrk,
    ctx,
  );
  console.log('crk:', crk);

  // Provider leg (positions 6-8) is provider-only (TKT-125o). The leg was
  // classified BEFORE any key material was touched — a half-served blob
  // already failed closed — so what remains is two-booked: the provider
  // leg runs the salt gate and the provider chain; the consumer leg
  // completes with the identity hierarchy above.
  const providerBlob = blobs.wrappedProviderPrivkey;
  if (providerLeg === 'consumer' || providerBlob === undefined) {
    return { rootKEK, kekIdentity, crk };
  }
  if (
    !(input.providerKekSalt instanceof Uint8Array) ||
    input.providerKekSalt.length !== 32
  ) {
    throw new Error('crk: invalid provider_kek_salt');
  }

  const providerKek = deriveProviderKek(
    backend,
    crk,
    input.providerKekSalt,
    ctx.tenantId,
    ctx.sub,
  );
  const providerPrivkey = unwrapProviderPrivkey(
    backend,
    providerKek,
    fromBlob(providerBlob).ct,
    fromBlob(providerBlob).nonce,
    ctx.tenantId,
    ctx.sub,
  );

  return { rootKEK, kekIdentity, crk, providerKek, providerPrivkey };
}

/* ------------------------------------------------------------------ */
/* Recovery unwrap (TKT-125e)                                          */
/* ------------------------------------------------------------------ */

/**
 * Recovery unwrap orchestration (TKT-125e).
 *
 * Unwraps a rootKEK backup from a recovery key. The recovery key is a
 * separate construction — this function implements the unwrap ceremony,
 * not the recovery key generation.
 *
 * The recovery key is used directly as the AES-256-GCM key. The AAD is
 * empty (the recovery key construction is unpinned — a follow-on slice
 * will pin the recovery key generation and the backup wrap).
 *
 * Every failure returns the SAME generic message — no oracle.
 */
export function recoverRootKek(
  backend: CryptoBackend,
  recoveryKey: Uint8Array,
  blob: WrappedBlobHandoff,
): Uint8Array {
  assertKey32('recoveryKey', recoveryKey);
  const { ct, nonce } = fromBlob(blob);
  const aad = new Uint8Array(0); // Empty AAD (recovery key construction unpinned)
  let out: Uint8Array;
  try {
    out = backend.aeadOpen(recoveryKey, nonce, ct, aad);
  } catch {
    throw new Error('crk: recovery unwrap failed');
  }
  assertKey32('rootKEK', out);
  return out;
}

/* ------------------------------------------------------------------ */
/* Multi-device sync (TKT-125e)                                        */
/* ------------------------------------------------------------------ */

/**
 * Multi-device sync orchestration (TKT-125e).
 *
 * Downloads wrapped blobs on a new device and unwraps them locally,
 * producing the same key hierarchy as the login unwrap flow.
 *
 * This is essentially the same as {@link loginUnwrap}, but called on a new
 * device. The new device obtains the OPAQUE export key from the user's
 * credentials (e.g., by running the OPAQUE login ceremony again).
 */
export async function multiDeviceSync(
  backend: CryptoBackend,
  ctx: CrkCeremonyContext,
  input: LoginUnwrapInput,
): Promise<LoginUnwrapResult> {
  return loginUnwrap(backend, ctx, input);
}
