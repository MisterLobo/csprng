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

/** Convert standard base64 (+/=/padding) → base64url (-/_) with no padding,
 *  because the `@serenity-kit/opaque` WASM module uses base64url for all
 *  byte payload inputs (registrationResponse, loginResponse, etc.). */
function toBase64Url(s: string): string {
  return s.replace(/\+/g, '-').replace(/\//g, '_').replace(/=/g, '');
}

/** Convert base64url (-/_) → standard base64 (+/=/padding) so the gateway's
 *  strict `decodeBase64Field` (standard base64 regex) accepts it. */
function toBase64(s: string): string {
  const normalized = s.replace(/-/g, '+').replace(/_/g, '/');
  const padding = (4 - (normalized.length % 4)) % 4;
  if (padding > 0) {
    return normalized + '='.repeat(padding);
  }
  return normalized;
}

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
  return {
    ...result,
    startLoginRequest: toBase64(result.startLoginRequest),
  };
}

/**
 * Finish an OPAQUE login flow.
 * `clientLoginState` from startLogin, `loginResponse` from the Gateway
 * (credential_response), and the user's password.
 * Returns `finishLoginRequest` (base64) to send to the Gateway as
 * `credential_finalization`, plus derived keys.
 */
export function finishOpaqueLogin(
  clientLoginState: string,
  loginResponse: string,
  password: string,
) {
  const result = client.finishLogin({
    clientLoginState,
    loginResponse: toBase64Url(loginResponse),
    password,
  });
  if (!result) throw new Error('Opaque finishLogin failed');
  return {
    ...result,
    finishLoginRequest: toBase64(result.finishLoginRequest),
  };
}

/**
 * Start an OPAQUE registration flow.
 * Returns `clientRegistrationState` and `registrationRequest` (base64 strings).
 */
export function startOpaqueRegistration(password: string) {
  const result = client.startRegistration({ password });
  if (!result) throw new Error('Opaque startRegistration failed');
  return {
    ...result,
    registrationRequest: toBase64(result.registrationRequest),
  };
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
    registrationResponse: toBase64Url(registrationResponse),
    password,
  });
  if (!result) throw new Error('Opaque finishRegistration failed');
  return {
    ...result,
    registrationRecord: toBase64(result.registrationRecord),
  };
}

/** Re-export `server` namespace for server-side OPAQUE operations if needed. */
export { server };
