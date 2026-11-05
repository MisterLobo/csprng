/**
 * OPAQUE WASM client wrapper (TKT-277k).
 *
 * Mirrors the web lineage (`apps/web/src/lib/opaque-client.ts`): wraps
 * the `@serenity-kit/opaque` WebAssembly module, same version spec
 * (`^1.1.0`, MIT). The `ready` promise must be awaited before any
 * client function is called. All byte payloads are base64 strings as
 * returned by the WASM module.
 *
 * Only the registration half is needed on the accept surface: the
 * invitee produces the tenant-local `Record` envelope from email +
 * password client-side; the plaintext password never leaves the client.
 */

import { client, ready } from '@serenity-kit/opaque';

/** Initialize the OPAQUE WASM module. Must be called before any other function. */
export async function initOpaque(): Promise<void> {
  await ready;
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
 * from the Gateway enroll challenge, and the user's password.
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
