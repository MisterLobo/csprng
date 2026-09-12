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
  if (value.length % 4 !== 0 || !BASE64_RE.test(value)) {
    return null;
  }
  const decoded = Buffer.from(value, 'base64');
  if (decoded.length === 0 || decoded.length > MAX_FIELD_BYTES) {
    return null;
  }
  return decoded;
}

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

/** Build an `AuthErrorEnvelope` failure body. */
export function toAuthEnvelope(
  code: string,
  message: string,
  requestId: string,
): AuthErrorEnvelope {
  return { code, message, request_id: requestId };
}
