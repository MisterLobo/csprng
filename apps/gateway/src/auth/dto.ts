/**
 * Auth edge DTOs (TKT-070 Phase 3, Gateway thin proxy).
 *
 * Boundary-only validation + bytes/base64 edge framing. Per the Phase 2
 * bytes-vs-base64 decision, every PAKE/assertion/JWT byte string crosses the
 * RPC legs as raw `bytes`; the HTTP edge carries the same bytes as strict
 * base64 (Serenity base64s at the JS boundary, the Gateway decodes at its
 * edge, Signal never sees base64 text). Responses re-encode bytes as base64
 * so the byte payloads the backends returned are preserved verbatim.
 *
 * Nothing here logs, caches, or interprets credential material — decode
 * failures are boundary 400s with generic envelopes.
 */

/** Generic error envelope (mirrors the TKT-049 `ErrorEnvelope` shape). */
export interface AuthErrorEnvelope {
  code: string;
  message: string;
  request_id: string;
}

/** Boundary validation failure (generic code + message, no backend detail). */
export interface ValidationFailure {
  code: string;
  message: string;
}

/** Max decoded byte length accepted for any single base64 field (abuse bound). */
export const MAX_FIELD_BYTES = 16 * 1024;

/** `StartLoginResponse.attempt_id` is a 16-byte one-shot id (opaque.proto). */
export const ATTEMPT_ID_BYTES = 16;

/** Max `sub` length in bytes (opaque.proto: 1–256 bytes). */
export const MAX_SUB_BYTES = 256;

/** Normalize base64url (URL-safe alphabet, optional padding) to standard
 *  base64 with padding so the strict regex and `Buffer.from('base64')`
 *  both work. Mirrors the gateway edge-decode discipline (standard or
 *  URL-safe input accepted; raw bytes forwarded verbatim). */
function normalizeBase64(value: string): string {
  let normalized = value.replace(/-/g, '+').replace(/_/g, '/');
  const padding = (4 - (normalized.length % 4)) % 4;
  if (padding > 0) {
    normalized += '='.repeat(padding);
  }
  return normalized;
}

const BASE64_RE =
  /^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/;

/**
 * Raw JWT-compact framing (TKT-256): three base64url segments joined by
 * dots. Dots are outside the strict base64 alphabet, so the two framings
 * are disjoint — accepting this shape cannot weaken the base64 path.
 */
const JWT_COMPACT_RE = /^[A-Za-z0-9-_]+\.[A-Za-z0-9-_]+\.[A-Za-z0-9-_]+$/;

/**
 * Strict base64 decode: rejects non-string input, bad alphabet, bad padding,
 * and empty payloads. Returns `null` (never throws) so callers map to 400.
 */
export function decodeBase64Field(value: unknown): Buffer | null {
  if (typeof value !== 'string' || value.length === 0) {
    return null;
  }
  const normalized = normalizeBase64(value);
  if (normalized.length % 4 !== 0 || !BASE64_RE.test(normalized)) {
    return null;
  }
  const decoded = Buffer.from(normalized, 'base64');
  if (decoded.length === 0 || decoded.length > MAX_FIELD_BYTES) {
    return null;
  }
  return decoded;
}

/** Max `invite_token` capability length in chars (opaque, never interpreted). */
export const MAX_INVITE_TOKEN_CHARS = 4096;

/** Validate a `sub` identifier (opaque, 1–256 bytes). */
export function validateSub(value: unknown): ValidationFailure | null {
  if (typeof value !== 'string' || value.length === 0) {
    return { code: 'validation_failed', message: 'sub is required' };
  }
  if (Buffer.byteLength(value, 'utf8') > MAX_SUB_BYTES) {
    return { code: 'validation_failed', message: 'sub is too long' };
  }
  return null;
}

/**
 * Extract the optional `invite_token` join capability (TKT-070 registration
 * model: capability-not-identifier). The Gateway never interprets it — it is
 * forwarded opaquely as downstream gRPC metadata and validated server-side
 * downstream. Boundary check only: when present it must be a non-empty
 * string (anything else is a 400); absence is proxied as absence (the
 * downstream decides whether the join requires it).
 */
export function parseInviteToken(
  record: Record<string, unknown>,
): { inviteToken?: string } | { failure: ValidationFailure } {
  const raw = record['invite_token'];
  if (raw === undefined) {
    return {};
  }
  if (
    typeof raw !== 'string' ||
    raw.length === 0 ||
    raw.length > MAX_INVITE_TOKEN_CHARS
  ) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'invite_token must be a non-empty string',
      },
    };
  }
  return { inviteToken: raw };
}

/**
 * Reject the forbidden `role` field in any registration body (registration-
 * model no-`role`-field invariant: roles are derived server-side from form
 * identity plus the invite token, never read from client input). Rejection
 * (not stripping) is fail-closed: a client that sends `role` learns the
 * field is never honored. Pinned by test.
 */
export function rejectRoleField(
  record: Record<string, unknown>,
): ValidationFailure | null {
  if (record['role'] !== undefined) {
    return {
      code: 'validation_failed',
      message: 'role is not accepted on enrollment',
    };
  }
  return null;
}

/** Login step 1 (PAKE start): `{ sub, credential_request }`. */
export interface LoginStartInput {
  kind: 'start';
  sub: string;
  credentialRequest: Buffer;
}

/** Login step 2 (PAKE finish + Core exchange): `{ attempt_id, credential_finalization }`. */
export interface LoginFinishInput {
  kind: 'finish';
  attemptId: Buffer;
  credentialFinalization: Buffer;
}

export type LoginInput = LoginStartInput | LoginFinishInput;

/**
 * Parse `POST /api/v1/auth/login`. The single endpoint multiplexes the two
 * Signal PAKE steps: a body carrying `sub` starts the login (Signal
 * `StartLogin`); a body carrying `attempt_id` finishes it (Signal
 * `FinishLogin` → assertion → Core `ExchangeAssertion`). The Gateway holds
 * no PAKE state between the two calls — the one-shot `attempt_id` is the
 * only correlator and it lives in Signal.
 */
export function parseLoginBody(
  body: unknown,
): { input: LoginInput } | { failure: ValidationFailure } {
  if (typeof body !== 'object' || body === null) {
    return {
      failure: { code: 'validation_failed', message: 'request body required' },
    };
  }
  const record = body as Record<string, unknown>;
  if (record['sub'] !== undefined) {
    const subFailure = validateSub(record['sub']);
    if (subFailure) {
      return { failure: subFailure };
    }
    const credentialRequest = decodeBase64Field(record['credential_request']);
    if (!credentialRequest) {
      return {
        failure: {
          code: 'validation_failed',
          message: 'credential_request must be base64 bytes',
        },
      };
    }
    return {
      input: {
        kind: 'start',
        sub: record['sub'] as string,
        credentialRequest,
      },
    };
  }
  if (record['attempt_id'] !== undefined) {
    const attemptId = decodeBase64Field(record['attempt_id']);
    if (!attemptId || attemptId.length !== ATTEMPT_ID_BYTES) {
      return {
        failure: {
          code: 'validation_failed',
          message: 'attempt_id must be 16 base64 bytes',
        },
      };
    }
    const credentialFinalization = decodeBase64Field(
      record['credential_finalization'],
    );
    if (!credentialFinalization) {
      return {
        failure: {
          code: 'validation_failed',
          message: 'credential_finalization must be base64 bytes',
        },
      };
    }
    return {
      input: { kind: 'finish', attemptId, credentialFinalization },
    };
  }
  return {
    failure: {
      code: 'validation_failed',
      message: 'body must carry sub or attempt_id',
    },
  };
}

/** `POST /api/v1/auth/validate`: `{ assertion }` (Signal assertion bytes). */
export function parseValidateBody(
  body: unknown,
): { assertion: Buffer } | { failure: ValidationFailure } {
  if (typeof body !== 'object' || body === null) {
    return {
      failure: { code: 'validation_failed', message: 'request body required' },
    };
  }
  const raw = (body as Record<string, unknown>)['assertion'];
  const assertion = decodeBase64Field(raw);
  if (assertion) {
    return { assertion };
  }
  // TKT-256 dual framing: accept raw JWT-compact alongside strict base64.
  // The deployed edge token carries dots intact, which strict base64
  // rejects — so the validate leg 400s before Core is ever called while
  // the header-carried fetch leg (dots survive verbatim) validates fine.
  // Validate-scoped ONLY: `decodeBase64Field` stays strict for every other
  // leg (login/refresh/enroll/wrapped-keys/revoke) whose base64-strictness
  // is load-bearing. The raw framing is forwarded as its UTF-8 bytes;
  // Core alone validates the JWT (signature, issuer, audience, expiry).
  if (typeof raw === 'string' && JWT_COMPACT_RE.test(raw)) {
    const framed = Buffer.from(raw, 'utf8');
    if (framed.length > 0 && framed.length <= MAX_FIELD_BYTES) {
      return { assertion: framed };
    }
  }
  return {
    failure: {
      code: 'validation_failed',
      message: 'assertion must be base64 bytes',
    },
  };
}

/** `POST /api/v1/auth/refresh`: `{ token }` (presented Core JWT bytes). */
export function parseRefreshBody(
  body: unknown,
): { token: Buffer } | { failure: ValidationFailure } {
  if (typeof body !== 'object' || body === null) {
    return {
      failure: { code: 'validation_failed', message: 'request body required' },
    };
  }
  const token = decodeBase64Field((body as Record<string, unknown>)['token']);
  if (!token) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'token must be base64 bytes',
      },
    };
  }
  return { token };
}

/** Enrollment step 1 (PAKE registration start): `{ sub, registration_request }`. */
export interface EnrollStartInput {
  kind: 'start';
  sub: string;
  registrationRequest: Buffer;
  inviteToken?: string;
}

/** Enrollment step 2 (PAKE registration finish): `{ sub, registration_upload }`. */
export interface EnrollFinishInput {
  kind: 'finish';
  sub: string;
  registrationUpload: Buffer;
  inviteToken?: string;
}

export type EnrollInput = EnrollStartInput | EnrollFinishInput;

/**
 * Parse `POST /api/v1/auth/enroll`. The single endpoint multiplexes the two
 * Signal PAKE enrollment steps (same pattern as `/login`): a body carrying
 * `registration_request` starts enrollment (Signal `StartRegistration`); a
 * body carrying `registration_upload` finishes it (Signal
 * `FinishRegistration`). Both legs carry `sub` (the proto binds `sub` on
 * both registration RPCs, unlike login where only the start carries it), so
 * the PAKE field — not `sub` presence — is the discriminator. The Gateway
 * holds no enrollment state between the calls.
 *
 * Registration-model compliance: any `role` field is rejected (never
 * stripped-and-honored, never ignored silently); `sub` is 1–256 bytes; the
 * optional `invite_token` capability passes through opaquely. Rate limiting
 * is OPEN config per ADR-017 (no gateway limiter implemented here).
 */
export function parseEnrollBody(
  body: unknown,
): { input: EnrollInput } | { failure: ValidationFailure } {
  if (typeof body !== 'object' || body === null) {
    return {
      failure: { code: 'validation_failed', message: 'request body required' },
    };
  }
  const record = body as Record<string, unknown>;
  const roleFailure = rejectRoleField(record);
  if (roleFailure) {
    return { failure: roleFailure };
  }
  const hasRequest = record['registration_request'] !== undefined;
  const hasUpload = record['registration_upload'] !== undefined;
  if (hasRequest && hasUpload) {
    return {
      failure: {
        code: 'validation_failed',
        message:
          'body must carry registration_request or registration_upload, not both',
      },
    };
  }
  const subFailure = validateSub(record['sub']);
  if (subFailure) {
    return { failure: subFailure };
  }
  const sub = record['sub'] as string;
  const invite = parseInviteToken(record);
  if ('failure' in invite) {
    return { failure: invite.failure };
  }
  if (hasRequest) {
    const registrationRequest = decodeBase64Field(
      record['registration_request'],
    );
    if (!registrationRequest) {
      return {
        failure: {
          code: 'validation_failed',
          message: 'registration_request must be base64 bytes',
        },
      };
    }
    return {
      input: { kind: 'start', sub, registrationRequest, ...invite },
    };
  }
  if (hasUpload) {
    const registrationUpload = decodeBase64Field(record['registration_upload']);
    if (!registrationUpload) {
      return {
        failure: {
          code: 'validation_failed',
          message: 'registration_upload must be base64 bytes',
        },
      };
    }
    return {
      input: { kind: 'finish', sub, registrationUpload, ...invite },
    };
  }
  return {
    failure: {
      code: 'validation_failed',
      message: 'body must carry registration_request or registration_upload',
    },
  };
}

/**
 * Parse `POST /api/v1/auth/revoke`: `{ token }` (presented Core JWT bytes,
 * forwarded to Core `RevokeToken`; idempotent ack returned verbatim).
 */
export function parseRevokeBody(
  body: unknown,
): { token: Buffer } | { failure: ValidationFailure } {
  if (typeof body !== 'object' || body === null) {
    return {
      failure: { code: 'validation_failed', message: 'request body required' },
    };
  }
  const token = decodeBase64Field((body as Record<string, unknown>)['token']);
  if (!token) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'token must be base64 bytes',
      },
    };
  }
  return { token };
}

/** Build an `AuthErrorEnvelope` failure body. */
export function toAuthEnvelope(
  code: string,
  message: string,
  requestId: string,
): AuthErrorEnvelope {
  return { code, message, request_id: requestId };
}

/**
 * TKT-125g wrapped-keys edge DTOs: `POST /api/v1/auth/wrapped-keys`.
 *
 * The request carries NO key material and NO identity fields — the caller
 * authenticates with its Core JWT as the bearer token (forwarded as
 * downstream gRPC metadata; Core resolves the tenant from the JWT claims).
 * The body is therefore a boundary placeholder: it must be a JSON object
 * (Nest always parses one for POST), anything else is a 400. Unknown
 * fields are ignored, matching the other parsers' posture.
 *
 * The response carries the eleven opaque wrapped blobs as standard base64
 * (the `publicInfo` precedent — raw bytes on the RPC legs, base64 text at
 * the HTTP edge, payloads verbatim). The Gateway never decodes, unwraps,
 * or interprets these bytes; `toWrappedKeysResponse` only re-encodes.
 */

/** `POST /api/v1/auth/wrapped-keys` fetch leg: empty (identity is the bearer). */
export interface WrappedKeysFetchRequest {
  kind: 'fetch';
}

/**
 * TKT-125k `POST /api/v1/auth/wrapped-keys` store leg: the row id inside
 * the credential-bound tenant plus the five opaque sealed positions, and
 * (TKT-125r) the two OPTIONAL identity-wrap positions.
 * No tenancy field — the tenant comes from the caller's bootstrap
 * credential binding server-side, never from the body.
 *
 * TKT-125r: `wrappedKekIdentity` / `wrappedKekIdentityNonce` are absent
 * on a pre-ticket client, which posts only the five above. Absence is a
 * LEGAL body shape (never a 400): the empty-position denial stays scoped
 * to positions 1-5, so the parser maps an absent OR empty identity field
 * to undefined rather than failing, and Core's COALESCE writer skips the
 * column. An empty value therefore reads exactly like an absent one —
 * "do not write" — which is the non-clobbering direction: neither can
 * overwrite a sealed identity wrap with an empty blob.
 *
 * TKT-125u: `wrappedOwnDataKey` / `wrappedOwnDataKeyNonce` /
 * `ownDataKekSalt` are the own-data bundle, absent on a pre-ticket
 * client. Absence is a legal body shape for the identical reason, but
 * the write semantics differ from 7-8: Core writes the three under ONE
 * presence predicate, so a PARTIAL body (one or two of the three) is a
 * shape failure in Core, not a 400 here. The parser therefore maps each
 * of the three independently — absent or empty to undefined, never to a
 * fabricated value and never to a validation failure — and the shape
 * judgement belongs to the writer that can see the stored row.
 */
export interface WrappedKeysStoreRequest {
  kind: 'store';
  userId: string;
  wrappedCrk: Buffer;
  wrappedCrkNonce: Buffer;
  wrappedRootkek: Buffer;
  wrappedRootkekNonce: Buffer;
  rootkekWrapSalt: Buffer;
  wrappedKekIdentity?: Buffer;
  wrappedKekIdentityNonce?: Buffer;
  wrappedOwnDataKey?: Buffer;
  wrappedOwnDataKeyNonce?: Buffer;
  ownDataKekSalt?: Buffer;
}

/** `POST /api/v1/auth/wrapped-keys` request: fetch or store leg. */
export type WrappedKeysRequest =
  | WrappedKeysFetchRequest
  | WrappedKeysStoreRequest;

/** UUID shape (boundary-only; Core re-validates with `uuid.Parse`). */
const UUID_RE =
  /^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/;

/**
 * Parse `POST /api/v1/auth/wrapped-keys`. Boundary check only: the body
 * must be an object; without a `kind` it is the fetch leg (TKT-125g
 * back-compat — identity is the bearer token, not the body);
 * `kind: 'store'` carries the row id plus the five opaque blobs as
 * base64 (edge keys mirror the fetch response keys, lowercase
 * snake_case per the gateway edge convention). Anything else is a 400.
 */
export function parseWrappedKeysBody(
  body: unknown,
): { input: WrappedKeysRequest } | { failure: ValidationFailure } {
  if (typeof body !== 'object' || body === null || Array.isArray(body)) {
    return {
      failure: { code: 'validation_failed', message: 'request body required' },
    };
  }
  const record = body as Record<string, unknown>;
  const kind = record['kind'];
  if (kind === undefined || kind === 'fetch') {
    return { input: { kind: 'fetch' } };
  }
  if (kind !== 'store') {
    return {
      failure: {
        code: 'validation_failed',
        message: "kind must be 'fetch' or 'store'",
      },
    };
  }
  const userId = record['user_id'];
  if (
    typeof userId !== 'string' ||
    userId.length === 0 ||
    !UUID_RE.test(userId)
  ) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'user_id must be a UUID',
      },
    };
  }
  const wrappedCrk = decodeBase64Field(record['wrapped_crk']);
  const wrappedCrkNonce = decodeBase64Field(record['wrapped_crk_nonce']);
  const wrappedRootkek = decodeBase64Field(record['wrapped_rootkek']);
  const wrappedRootkekNonce = decodeBase64Field(
    record['wrapped_rootkek_nonce'],
  );
  const rootkekWrapSalt = decodeBase64Field(record['rootkek_wrap_salt']);
  if (
    !wrappedCrk ||
    !wrappedCrkNonce ||
    !wrappedRootkek ||
    !wrappedRootkekNonce ||
    !rootkekWrapSalt
  ) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'wrapped key blobs must be base64 bytes',
      },
    };
  }
  // TKT-125r positions 7-8 are OPTIONAL (2026-10-12 store ruling): an
  // absent field is a pre-ticket client's legal shape, and an empty
  // string decodes to null for exactly the same "do not write" reason.
  // Neither is a failure, and neither enters the denial above — the
  // denial stays scoped to positions 1-5 so a five-position store from
  // an older client is never refused. An empty value is deliberately
  // treated as absent, not as a clobber attempt: COALESCE in Core keeps
  // the stored value either way, and no 400 is owed for a body that
  // simply predates the field.
  const wrappedKekIdentity = decodeBase64Field(record['wrapped_kek_identity']);
  const wrappedKekIdentityNonce = decodeBase64Field(
    record['wrapped_kek_identity_nonce'],
  );
  // TKT-125u positions 9-11 are OPTIONAL on the identical reasoning to
  // 7-8: absent is a pre-ticket client's legal shape, and an empty
  // string decodes to null for the same "do not write" reason. They are
  // NOT added to the denial above (still scoped to 1-5) and they are NOT
  // rejected as a partial bundle here — the three travel independently
  // to Core, which owns the one-presence-predicate shape judgement
  // because only Core can see the stored row a mixed write would tear.
  const wrappedOwnDataKey = decodeBase64Field(record['wrapped_own_data_key']);
  const wrappedOwnDataKeyNonce = decodeBase64Field(
    record['wrapped_own_data_key_nonce'],
  );
  const ownDataKekSalt = decodeBase64Field(record['own_data_kek_salt']);
  return {
    input: {
      kind: 'store',
      userId,
      wrappedCrk,
      wrappedCrkNonce,
      wrappedRootkek,
      wrappedRootkekNonce,
      rootkekWrapSalt,
      ...(wrappedKekIdentity ? { wrappedKekIdentity } : {}),
      ...(wrappedKekIdentityNonce ? { wrappedKekIdentityNonce } : {}),
      ...(wrappedOwnDataKey ? { wrappedOwnDataKey } : {}),
      ...(wrappedOwnDataKeyNonce ? { wrappedOwnDataKeyNonce } : {}),
      ...(ownDataKekSalt ? { ownDataKekSalt } : {}),
    },
  };
}

/**
 * `POST /api/v1/auth/wrapped-keys` response: the eight opaque wrapped
 * blobs as base64 strings (lowercase snake_case keys per the gateway edge
 * convention — `token_type`, `attempt_id`, `registration_response`).
 */
/**
 * TKT-125g/TKT-125o: the eleven opaque wrapped blobs the Gateway forwards
 * for one caller. Positions 1-5 (identity row) are unconditional — Core's
 * completeness gate guarantees them. Positions 6-8 (provider row) are
 * served on the provider leg only, so a consumer-leg response carries them
 * empty. Positions 9-11 (TKT-125o own-data bundle, identity row) ride both
 * legs but sit outside the gate, so they are empty until the own-data key
 * is wrapped. Positions 12-13 (TKT-125r `KEK_identity` wrap, identity row)
 * ride both legs and sit outside the gate for the same reason, so they are
 * empty on EVERY row sealed before the field existed — which is every
 * pre-ticket user. An absent position is encoded as `''` (Buffer → base64
 * of length 0) — the same "absent column" encoding the client already
 * reads, never a fabricated blob. The Gateway never decodes, unwraps, or
 * interprets these bytes; `toWrappedKeysResponse` only re-encodes.
 */
export interface WrappedKeysResponse {
  wrapped_crk: string;
  wrapped_crk_nonce: string;
  wrapped_rootkek: string;
  wrapped_rootkek_nonce: string;
  rootkek_wrap_salt: string;
  wrapped_privkey: string;
  wrapped_privkey_nonce: string;
  kek_salt: string;
  wrapped_own_data_key: string;
  wrapped_own_data_key_nonce: string;
  own_data_kek_salt: string;
  wrapped_kek_identity: string;
  wrapped_kek_identity_nonce: string;
}

/**
 * Frame the thirteen opaque blobs for the HTTP edge (Buffer → base64, one
 * field each, order-stable). Pure re-encoding: no unwrap, no derive, no
 * interpretation, and the bytes are never logged here. An absent optional
 * position (empty on the leg that does not serve it, or not yet wrapped)
 * encodes as `''`, which is exactly how the client already reads an
 * absent column — never an error, never a fabricated blob.
 */
export function toWrappedKeysResponse(blobs: {
  wrappedCrk: Buffer;
  wrappedCrkNonce: Buffer;
  wrappedRootkek: Buffer;
  wrappedRootkekNonce: Buffer;
  rootkekWrapSalt: Buffer;
  wrappedPrivkey?: Buffer;
  wrappedPrivkeyNonce?: Buffer;
  kekSalt?: Buffer;
  wrappedOwnDataKey?: Buffer;
  wrappedOwnDataKeyNonce?: Buffer;
  ownDataKekSalt?: Buffer;
  wrappedKekIdentity?: Buffer;
  wrappedKekIdentityNonce?: Buffer;
}): WrappedKeysResponse {
  const b64 = (value?: Buffer): string =>
    value && value.length > 0 ? value.toString('base64') : '';
  return {
    wrapped_crk: blobs.wrappedCrk.toString('base64'),
    wrapped_crk_nonce: blobs.wrappedCrkNonce.toString('base64'),
    wrapped_rootkek: blobs.wrappedRootkek.toString('base64'),
    wrapped_rootkek_nonce: blobs.wrappedRootkekNonce.toString('base64'),
    rootkek_wrap_salt: blobs.rootkekWrapSalt.toString('base64'),
    wrapped_privkey: b64(blobs.wrappedPrivkey),
    wrapped_privkey_nonce: b64(blobs.wrappedPrivkeyNonce),
    kek_salt: b64(blobs.kekSalt),
    wrapped_own_data_key: b64(blobs.wrappedOwnDataKey),
    wrapped_own_data_key_nonce: b64(blobs.wrappedOwnDataKeyNonce),
    own_data_kek_salt: b64(blobs.ownDataKekSalt),
    wrapped_kek_identity: b64(blobs.wrappedKekIdentity),
    wrapped_kek_identity_nonce: b64(blobs.wrappedKekIdentityNonce),
  };
}

/**
 * TKT-051o provider keypair store: `POST /api/v1/auth/provider-wrapped-keys`.
 *
 * The edge body is lowercase snake_case, no `kind`, no provider id,
 * no `user_id`: `{ pubkey, wrapped_privkey, wrapped_privkey_nonce,
 * kek_salt }` — all four required, base64-decoded via
 * `decodeBase64Field`, any missing/empty/undecodable value is a 400.
 * The response carries stored lengths only (no key bytes echoed):
 * `{ pubkey_len, wrapped_privkey_len, wrapped_privkey_nonce_len,
 * kek_salt_len }`. Identity is the bearer (Core resolves the row
 * from the claim); the blobs are opaque (never unwrapped/derived/
 * logged), forwarded verbatim as raw proto `bytes` on the Core leg.
 */
export interface ProviderWrappedKeysStoreRequest {
  pubkey: Buffer;
  wrappedPrivkey: Buffer;
  wrappedPrivkeyNonce: Buffer;
  kekSalt: Buffer;
}

export function parseProviderWrappedKeysBody(
  body: unknown,
): { input: ProviderWrappedKeysStoreRequest } | { failure: ValidationFailure } {
  if (typeof body !== 'object' || body === null || Array.isArray(body)) {
    return {
      failure: { code: 'validation_failed', message: 'request body required' },
    };
  }
  const record = body as Record<string, unknown>;
  const pubkey = decodeBase64Field(record['pubkey']);
  const wrappedPrivkey = decodeBase64Field(record['wrapped_privkey']);
  const wrappedPrivkeyNonce = decodeBase64Field(
    record['wrapped_privkey_nonce'],
  );
  const kekSalt = decodeBase64Field(record['kek_salt']);
  if (!pubkey || !wrappedPrivkey || !wrappedPrivkeyNonce || !kekSalt) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'provider wrapped key blobs must be base64 bytes',
      },
    };
  }
  return {
    input: { pubkey, wrappedPrivkey, wrappedPrivkeyNonce, kekSalt },
  };
}

/** `POST /api/v1/auth/provider-wrapped-keys` response: stored lengths only. */
export interface ProviderWrappedKeysStoreResponse {
  pubkey_len: number;
  wrapped_privkey_len: number;
  wrapped_privkey_nonce_len: number;
  kek_salt_len: number;
}

/**
 * TKT-125n identity edge DTO: `POST /api/v1/auth/identity`.
 *
 * The request carries NO identity fields and NO tenancy — identity is
 * the bearer credential (forwarded as downstream gRPC metadata; Core
 * resolves the tenant from its binding). The body is therefore a
 * boundary placeholder that must be empty: an absent body or any
 * non-empty value is a 400. The response carries the single opaque
 * users-row UUID as `user_id` (edge key per the snake_case
 * convention); the Gateway never derives, unwraps, or interprets it.
 */

/** `POST /api/v1/auth/identity` request: empty (identity is the bearer). */
export interface IdentityRequest {
  kind: 'identity';
}

/**
 * TKT-207x join-ticket edge DTO: `POST /api/v1/auth/join-ticket`.
 *
 * The request carries `{ room_id, peer_id }` only — never a `tenant_id`
 * (the tenant arrives as `x-tenant-id` gRPC metadata, never in the body).
 * Both fields are opaque wire strings (room join target / fresh per-mint
 * peer handle); the Gateway never interprets them, only forwards them
 * verbatim to Core `IssueSessionTicket`. Boundary check only: object body,
 * both fields non-empty strings. Anything else is a 400.
 *
 * The response carries exactly the RPC's two fields as
 * `{ ticket, expires_at }` — echoing the bearer never happens here;
 * the bearer travels on the non-cookie `Authorization: Bearer ***`
 * header (row-4 pinned encoding) and is forwarded as gRPC metadata only.
 */

export interface JoinTicketRequest {
  roomId: string;
  peerId: string;
}

export function parseJoinTicketBody(
  body: unknown,
): { input: JoinTicketRequest } | { failure: ValidationFailure } {
  if (typeof body !== 'object' || body === null || Array.isArray(body)) {
    return {
      failure: { code: 'validation_failed', message: 'request body required' },
    };
  }
  const record = body as Record<string, unknown>;
  const roomId = record['room_id'];
  const peerId = record['peer_id'];
  if (typeof roomId !== 'string' || roomId.length === 0) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'room_id must be a non-empty string',
      },
    };
  }
  if (typeof peerId !== 'string' || peerId.length === 0) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'peer_id must be a non-empty string',
      },
    };
  }
  return { input: { roomId, peerId } };
}

/**
 * Parse `POST /api/v1/auth/identity`. Boundary check only: the body
 * must be an empty object (Nest always parses one for POST with a JSON
 * payload). Absent (undefined/null), non-object, array, and non-empty
 * bodies are all 400 `validation_failed` — identity rides the bearer,
 * never the body.
 */
export function parseIdentityBody(
  body: unknown,
): { input: IdentityRequest } | { failure: ValidationFailure } {
  if (typeof body !== 'object' || body === null || Array.isArray(body)) {
    return {
      failure: { code: 'validation_failed', message: 'request body required' },
    };
  }
  if (Object.keys(body as Record<string, unknown>).length > 0) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'request body must be empty',
      },
    };
  }
  return { input: { kind: 'identity' } };
}
