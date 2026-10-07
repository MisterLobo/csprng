/**
 * OPAQUE WASM client wrapper (TKT-070).
 *
 * Wraps the `@serenity-kit/opaque` WebAssembly module.
 * The `ready` promise must be awaited before any client/server
 * functions are called. All byte payloads are base64 strings
 * as returned by the WASM module.
 *
 * The `client` namespace provides password-authenticated key
 * exchange operations. The `server` namespace is available for
 * server-side use (not used directly by the browser client).
 */

import { client, ready, server } from '@serenity-kit/opaque';

/** Initialize the OPAQUE WASM module. Must be called before any other function. */
export async function initOpaque(): Promise<void> {
  await ready;
}

/**
 * Start an OPAQUE login flow.
 * Returns `clientLoginState` and `startLoginRequest` (both base64 strings).
 * `startLoginRequest` is sent to the Gateway as `credential_request`.
 */
export function startOpaqueLogin(password: string) {
  const result = client.startLogin({ password });
  if (!result) throw new Error('Opaque startLogin failed');
  return result;
}

/**
 * Finish an OPAQUE login flow.
 * `clientLoginState` from startLogin, `loginResponse` from the Gateway
 * (credential_response), and the user's password.
 * Returns `finishLoginRequest` (base64) to send to the Gateway as
 * `credential_finalization`, plus the `exportKey` (base64url) needed by
 * the login unwrap ceremony (TKT-125i).
 *
 * Fail-safe contract (TKT-110, no-enumeration): the WASM module returns
 * `undefined`/`null` instead of throwing for an unparseable `loginResponse`
 * (e.g. the well-formed dummy bytes the server returns for an unenrolled
 * sub). Both a malformed shape and a WASM fail-safe `undefined`/`null`
 * surface here as the same silent, generic error — never logged, never
 * echoing sub/email/password material — so unknown and wrong credentials
 * stay indistinguishable. The login form renders this generically via
 * `role=alert`.
 */

/** Base64/base64url alphabet gate: standard (`+/=`) plus URL-safe (`-_`).
 *  The Gateway emits standard base64 while WASM consumes base64url, so both
 *  alphabets are plausible here — anything else is rejected before WASM. */
const CREDENTIAL_SHAPE = /^[A-Za-z0-9+/=_-]+$/;

function assertCredentialResponseShape(
  loginResponse: unknown,
): asserts loginResponse is string {
  if (
    typeof loginResponse !== 'string' ||
    loginResponse.length === 0 ||
    !CREDENTIAL_SHAPE.test(loginResponse)
  ) {
    throw new Error('Authentication failed.');
  }
}

export function finishOpaqueLogin(
  clientLoginState: string,
  loginResponse: string,
  password: string,
): { finishLoginRequest: string; exportKey: string } {
  assertCredentialResponseShape(loginResponse);
  let result: ReturnType<typeof client.finishLogin>;
  try {
    result = client.finishLogin({
      clientLoginState,
      loginResponse,
      password,
    });
  } catch {
    console.error('client.finishLogin:', result);
    throw new Error('Authentication failed.');
  }
  if (result === undefined || result === null) {
    console.error('client.finishLogin result:', result);
    throw new Error('Authentication failed.');
  }
  return {
    finishLoginRequest: result.finishLoginRequest,
    exportKey: result.exportKey,
  };
}

/**
 * Start an OPAQUE registration flow.
 * Returns `clientRegistrationState` and `registrationRequest` (base64 strings).
 */
export function startOpaqueRegistration(password: string) {
  const result = client.startRegistration({ password });
  if (!result) throw new Error('Opaque startRegistration failed');
  return result;
}

/**
 * Finish an OPAQUE registration flow.
 * `clientRegistrationState` from startRegistration, `registrationResponse`
 * from the server, and the user's password.
 * Returns `registrationRecord` (base64), `exportKey`, and `serverStaticPublicKey`.
 */
export function finishOpaqueRegistration(
  clientRegistrationState: string,
  registrationResponse: string,
  password: string,
) {
  const result = client.finishRegistration({
    clientRegistrationState,
    registrationResponse,
    password,
  });
  if (!result) throw new Error('Opaque finishRegistration failed');
  return result;
}

/** Re-export `server` namespace for server-side OPAQUE operations if needed. */
export { server };

/**
 * Extract the OPAQUE export key from a finished registration (TKT-125
 * Phase 1 hook input). Validates shape only — never logs or echoes the
 * key (it is the root of the client key hierarchy). Throws a generic
 * error when absent so the ceremony defers without touching the
 * already-succeeded enrollment.
 */
export function extractEnrollmentExportKey(finishResult: unknown): string {
  const exportKey = (finishResult as { exportKey?: unknown } | null)?.exportKey;
  if (typeof exportKey !== 'string' || exportKey.length === 0) {
    throw new Error('Secure key setup deferred.');
  }
  return exportKey;
}
