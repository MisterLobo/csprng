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
  const assertion = decodeBase64Field(
    (body as Record<string, unknown>)['assertion'],
  );
  if (!assertion) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'assertion must be base64 bytes',
      },
    };
  }
  return { assertion };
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
