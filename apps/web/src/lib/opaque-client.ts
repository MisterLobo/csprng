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
  return client.startLogin({ password });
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
  return client.finishLogin({
    clientLoginState,
    loginResponse,
    password,
  });
}

/**
 * Start an OPAQUE registration flow.
 * Returns `clientRegistrationState` and `registrationRequest` (base64 strings).
 */
export function startOpaqueRegistration(password: string) {
  return client.startRegistration({ password });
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
  return client.finishRegistration({
    clientRegistrationState,
    registrationResponse,
    password,
  });
}

/** Re-export `server` namespace for server-side OPAQUE operations if needed. */
export { server };
