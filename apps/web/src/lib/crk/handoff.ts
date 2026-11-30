/**
 * Server-handoff contract for the L1 client ceremony (TKT-125 Phase 1).
 *
 * DEFINES the opaque payload the client hands the server for
 * `tenant_{id}.users` wrapped-key persistence — it does NOT implement any
 * transport itself. The transport now EXISTS: TKT-125k landed
 * `POST /api/v1/auth/wrapped-keys` (`kind: 'store'`), and this file's
 * `takeStagedCrkHandoff()` is consumed by the C-side post-join call-site
 * (TKT-125l, `lib/auth/post-join-ceremony.ts`) to feed it.
 *
 * Server discipline (normative for the consumer of this contract): the
 * server treats every field below as OPAQUE — BYTEA blobs are stored
 * verbatim, TEXT metadata is stored verbatim, and no server path unwraps,
 * derives from, or otherwise interprets the bytes (ADR-001 non-unwrap rule,
 * ADR-026 §3). The metadata the client needs for a later unwrap
 * (`wrap_kid` / `version` / `alg` / nonce / AAD inputs) travels WITH the
 * blob so the client can reconstruct the unwrap without server assistance.
 *
 * Column mapping (TKT-141 S2 implements; ADR-026 §5 row 1 is normative for
 * placement): `wrapped_crk` + `wrapped_crk_nonce` on the enrollment's
 * `tenant_{id}.users` row, plus `wrap_kid` / `version` provenance columns.
 * The wrapped-`KEK_identity` blob column placement is itself `verify`
 * (owner TKT-141 — the `tenant_{id}.users` substrate does not exist yet),
 * so its handoff slot is specified here but has no column target yet.
 */

/** AEAD identifier pinned by TKT-181 P1 (AES-256-GCM, 256-bit key). */
export const CRK_HANDOFF_ALG = 'AES-256-GCM' as const;

/** Handoff format version (bump on any field-shape change). */
export const CRK_HANDOFF_VERSION = 1 as const;

/**
 * One client-wrapped blob with everything the client needs to unwrap it
 * later. Binary fields are base64 (standard alphabet) over the exact bytes
 * the WASM module produced/consumed — the server stores the decoded BYTEA
 * verbatim and never interprets it.
 */
export interface WrappedBlobHandoff {
  /** AEAD construction, always `AES-256-GCM` (TKT-181 P1). */
  alg: typeof CRK_HANDOFF_ALG;
  /** Handoff format version, currently `1`. */
  version: typeof CRK_HANDOFF_VERSION;
  /**
   * Wrapping-key identifier selecting the unwrap derivation, ADR-026 §6
   * grammar `tenant/{tid}/kek/{purpose}/v{n}` (opaque tenant id, never the
   * slug). Log-safe reference, never key bytes.
   */
  wrapKid: string;
  /** Fresh 96-bit CSPRNG nonce per wrap, non-secret (TKT-181 P3 rows). */
  nonceB64: string;
  /** `ciphertext || tag(16B)` bytes from `crypto_aead_seal`. */
  ctB64: string;
}

/**
 * A wrap the ceremony mechanism supports but whose canonical AAD purpose
 * token is UNPINNED (no TKT-181 registry row). The blob MUST NOT be produced
 * with an invented label — cross-purpose confusion is the exact failure
 * class — so the handoff carries the named blocker instead of bytes.
 */
export interface PendingPinHandoff {
  status: 'pending-pin';
  /** What canonical value is missing (e.g. the AAD purpose token). */
  item: string;
  /** Owner that pins it (never the slice — labels come from the registry). */
  owner: string;
  /** Ticket/appendix that will carry the pin. */
  via: string;
}

/**
 * Full enrollment handoff staged client-side for TKT-141 S2 transport.
 * `tenantId` is the opaque tenant id (never the slug, ADR-026 §6); `sub`
 * is the tenant-local `sub` (never a global id or email, ADR-026:125).
 */
export interface CrkEnrollmentHandoff {
  tenantId: string;
  sub: string;
  /** `KEK_identity` wrapped under `rootKEK` (TKT-181 P3 row 5, pinned). */
  wrappedKekIdentity: WrappedBlobHandoff;
  /**
   * CRK wrapped under `KEK_identity` (ADR-026 §2 collapsed direct wrap).
   * `PendingPinHandoff` until the TKT-181 follow-on pins BOTH the AAD
   * purpose token and this construction's `wrap_kid` `{purpose}` segment —
   * row 5's `identity-crk-wrap` / `…/kek/identity/v1` name the
   * `KEK_identity` *wrap* (wrapping key `rootKEK`), so reusing either for a
   * blob that needs `KEK_identity` to unwrap would alias two keys under one
   * label (ADR-026 §6, acceptor notes (1) + (2)).
   */
  wrappedCrk: WrappedBlobHandoff | PendingPinHandoff;
  /**
   * `rootKEK` wrapped under the OPAQUE-export-derived KEK (R5a pin, parent
   * decision log line 251). The wrapping key is derived from the OPAQUE
   * export key via HKDF-SHA256; the rootKEK itself is obtained from the
   * OPAQUE unwrap ceremony (still UNPINNED — TKT-070 / ADR-017).
   */
  wrappedRootKek: WrappedBlobHandoff;
  /**
   * The exact 32 B CSPRNG salt the ceremony consumed to derive the
   * `rootKEK` wrapping key (base64, non-secret). The ceremony takes it
   * as a caller-supplied parameter and the store POST must carry the
   * SAME value — a different salt produces a `wrapped_rootkek` blob that
   * cannot unwrap (TKT-125l decision log, 2026-10-10).
   *
   * OPTIONAL: `runCrkCeremony` (`ceremony.ts`, another lane's file)
   * stages the handoff WITHOUT it — the call site composes the salt in
   * after the ceremony and re-stages, so `takeStagedCrkHandoff()` carries
   * it to the store. Absent means "the ceremony did not report a salt";
   * a store call on a salt-less handoff refuses rather than guessing.
   */
  rootKekWrapSalt?: string;
  /**
   * TKT-125u: the own-data key wrapped under the own-data KEK (registry
   * row 8 / S5.2, ADR-026:481) — `wrap_kid` `tenant/{tid}/kek/wrapped-own-data-key/v1`.
   *
   * OPTIONAL: `runCrkCeremony` stages it on every birth since TKT-125u, so
   * a handoff produced by the current ceremony always carries it. It is
   * optional because a handoff composed by an older call site (or a test
   * fixture predating this field) legitimately lacks it, and the store
   * body must then omit the position rather than fabricate a blob.
   */
  wrappedOwnDataKey?: WrappedBlobHandoff;
  /**
   * TKT-125u: the exact 32 B CSPRNG salt the own-data KEK derivation
   * consumed (base64, NON-SECRET, ADR-026:480), stored in
   * `own_data_kek_salt`.
   *
   * The derivation is HKDF over the CRK with THIS salt, so the store POST
   * must carry the SAME value the derivation consumed — a different salt
   * produces a `wrapped_own_data_key` that can never be opened. Same
   * discipline as `rootKekWrapSalt` above. OPTIONAL for the same reason.
   */
  ownDataKEKSaltB64?: string;
}

/**
 * Type guard: a produced blob (vs a pending-pin marker, or an absent
 * position).
 *
 * TKT-125u: the parameter accepts `undefined` because the own-data
 * positions are OPTIONAL on the handoff — a row sealed before this ticket
 * legitimately carries none, and the guard must answer `false` for an
 * absent position rather than force every caller to pre-check. Narrowing
 * `undefined` away is the point: after the guard, `v` is a real blob.
 */
export function isWrappedBlobHandoff(
  v: WrappedBlobHandoff | PendingPinHandoff | undefined,
): v is WrappedBlobHandoff {
  return (v as WrappedBlobHandoff | undefined)?.ctB64 !== undefined;
}

/**
 * In-memory staging for the enrollment handoff (client only, never
 * persisted — no localStorage/indexedDB copy; least privilege until
 * TKT-141 S2 defines transport). Survives only for the page lifetime; a
 * reload re-runs the ceremony from the still-enrolled credential.
 */
let stagedHandoff: CrkEnrollmentHandoff | null = null;

/** Stage the handoff after a successful ceremony (no network here). */
export function stageCrkHandoff(handoff: CrkEnrollmentHandoff): void {
  stagedHandoff = handoff;
}

/** Read the staged handoff (consumed by the TKT-125l store call). */
export function takeStagedCrkHandoff(): CrkEnrollmentHandoff | null {
  return stagedHandoff;
}

/** Test-only: clear staged state between cases. */
export function __resetStagedCrkHandoffForTests(): void {
  stagedHandoff = null;
}

/* ------------------------------------------------------------------ */
/* Enrollment export-key staging (TKT-125l)                            */
/* ------------------------------------------------------------------ */

/**
 * The OPAQUE enrollment export key + the enroll-finish echoed `sub`,
 * staged client-side for the C-side post-join call-site.
 *
 * WHY in memory and never persisted: the export key is root-key material
 * (it unwraps `rootKEK`) and exists ONLY at enrollment-finish
 * (`extractEnrollmentExportKey`) — it cannot be re-derived without the
 * password, and the post-join surface holds no password. It follows this
 * file's own never-persisted discipline (`stagedHandoff` above): a full
 * page reload between registration and the post-join call-site loses it,
 * the ceremony cannot re-run, and the store degrades to the documented
 * deferred posture while the flow continues. A `sessionStorage` copy (the
 * TKT-049 precedent exists for the bootstrap credential) is deliberately
 * NOT used here: persisting crown-jewel material would extend the at-rest
 * XSS surface against the never-persisted discipline, and the failure it
 * would fix (a reload mid-flow) is already covered by the deferred path.
 */
export interface StagedEnrollmentExportKey {
  /** OPAQUE export key bytes (base64 at the edge, bytes in memory). */
  exportKey: Uint8Array;
  /**
   * The tenant-local `sub` echoed by enroll-finish — the ceremony AAD
   * input (TKT-125k line 73: "what the client knows; what ceremony AAD
   * needs"). Never a global id or email (ADR-026:125).
   */
  sub: string;
}

let stagedExportKey: StagedEnrollmentExportKey | null = null;

/**
 * Stage the enrollment export key + `sub` after `authEnrollFinish`
 * succeeds (no network here). In-memory only; survives SPA navigation
 * (client-side routing keeps module state), never persisted.
 */
export function stageEnrollmentExportKey(
  exportKey: Uint8Array,
  sub: string,
): void {
  stagedExportKey = { exportKey, sub };
}

/**
 * Read the staged export key + `sub` (consumed by the C-side post-join
 * call-site's ceremony). Returns `null` when nothing was staged (a reload
 * between registration and login, or enroll-finish carried no export key)
 * — the caller treats that as "skip the ceremony + store; the flow
 * continues".
 */
export function takeEnrollmentExportKey(): StagedEnrollmentExportKey | null {
  return stagedExportKey;
}

/** Test-only: clear staged export-key state between cases. */
export function __resetStagedEnrollmentExportKeyForTests(): void {
  stagedExportKey = null;
}

/* ------------------------------------------------------------------ */
/* fromBlob — inverse of the private toBlob in ceremony.ts            */
/* ------------------------------------------------------------------ */

/**
 * Parse a {@link WrappedBlobHandoff} back into `{ ct, nonce, wrapKid }`
 * components. Inverse of the private `toBlob` in `ceremony.ts`.
 *
 * Validates the `alg`, `version`, and `wrapKid` fields. Every failure
 * throws the same generic error — no oracle.
 *
 * The base64 decoding is a local implementation (same algorithm as
 * `base64ToBytes` in `ceremony.ts`) to avoid a circular import: `ceremony.ts`
 * already imports the constants from this module.
 */
export function fromBlob(blob: WrappedBlobHandoff): {
  ct: Uint8Array;
  nonce: Uint8Array;
  wrapKid: string;
} {
  if (blob.alg !== CRK_HANDOFF_ALG) {
    throw new Error('crk: invalid blob');
  }
  if (blob.version !== CRK_HANDOFF_VERSION) {
    throw new Error('crk: invalid blob');
  }
  if (typeof blob.wrapKid !== 'string' || blob.wrapKid.length === 0) {
    throw new Error('crk: invalid blob');
  }
  const nonce = base64Decode(blob.nonceB64);
  const ct = base64Decode(blob.ctB64);
  return { ct, nonce, wrapKid: blob.wrapKid };
}

/** Alias for {@link fromBlob}. */
export const parseWrappedBlob = fromBlob;

/**
 * Local base64 decoder (same algorithm as `base64ToBytes` in `ceremony.ts`).
 * Duplicated here to avoid a circular import.
 */
function base64Decode(b64: string): Uint8Array {
  const clean = b64.replace(/\s+/g, '');
  if (clean.length % 4 !== 0 || !/^[A-Za-z0-9+/]*={0,2}$/.test(clean)) {
    throw new Error('crk: invalid blob');
  }
  const ALPHABET =
    'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';
  const table = new Map<string, number>();
  for (let i = 0; i < 64; i++) table.set(ALPHABET[i] ?? '', i);
  const out: number[] = [];
  for (let i = 0; i < clean.length; i += 4) {
    const c = [clean[i], clean[i + 1], clean[i + 2], clean[i + 3]].map((ch) =>
      ch === '=' ? 0 : (table.get(ch ?? '') ?? -1),
    );
    if (c.some((v) => v < 0)) throw new Error('crk: invalid blob');
    const n =
      ((c[0] ?? 0) << 18) |
      ((c[1] ?? 0) << 12) |
      ((c[2] ?? 0) << 6) |
      (c[3] ?? 0);
    out.push((n >> 16) & 255);
    if (clean[i + 2] !== '=') out.push((n >> 8) & 255);
    if (clean[i + 3] !== '=') out.push(n & 255);
  }
  return new Uint8Array(out);
}
