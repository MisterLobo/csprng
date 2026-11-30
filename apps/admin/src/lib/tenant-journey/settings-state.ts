/**
 * TKT-351 — tenant settings honest interim (ADR-041 D3/D4 not built at HEAD).
 *
 * Pure decision helper for the `/settings/tenant` load outcome. No React
 * import; the page branches on the returned state.
 *
 * A verified 401 ⇒ `interim` — the same `verifiableStatus` rule
 * `session-error.ts` uses (numeric `status === 401` on the error object, or
 * `instanceof JourneyApiError` with `status === 401`; anything without a
 * numeric, finite status is NOT 401). Any other failure — including a
 * `JourneyApiError` 503 and a bare `Error` — ⇒ `error` with a resolved
 * message. Any success ⇒ `live`.
 *
 * The error branch never navigates and never consults the router. The
 * message resolution is re-implemented locally (helper-local mechanism, see
 * TKT-351 Decision log 2026-11-11) rather than reused from `session-error.ts`
 * so this module stays a self-contained, side-effect-free decision point.
 */
import { JourneyApiError, type TenantDetail } from '@/lib/tenant-journey/api';

export type SettingsLoadOutcome =
  | { ok: true; tenant: TenantDetail }
  | { ok: false; error: unknown };

export type SettingsState =
  | { kind: 'live' }
  | { kind: 'interim' }
  | { kind: 'error'; message: string };

const UNAUTHENTICATED = 401;
const FALLBACK_MESSAGE = 'Unable to complete the request.';

/**
 * Verifiable numeric status of a caught error, or null when absent /
 * not finite. `JourneyApiError` always carries one; any other error
 * must carry a numeric `status` field to be believed — an error with
 * no verifiable status is treated as absent (500 semantics: error,
 * never interim).
 */
function verifiableStatus(err: unknown): number | null {
  if (err instanceof JourneyApiError) {
    return Number.isFinite(err.status) ? err.status : null;
  }
  if (err === null || typeof err !== 'object') {
    return null;
  }
  const status = (err as { status?: unknown }).status;
  return typeof status === 'number' && Number.isFinite(status) ? status : null;
}

function originalMessage(err: unknown): string {
  if (err instanceof Error && err.message) {
    return err.message;
  }
  if (err !== null && typeof err === 'object') {
    const message = (err as { message?: unknown }).message;
    if (typeof message === 'string' && message) {
      return message;
    }
  }
  return FALLBACK_MESSAGE;
}

export function resolveSettingsState(
  outcome: SettingsLoadOutcome,
): SettingsState {
  if (outcome.ok) {
    return { kind: 'live' };
  }
  const status = verifiableStatus(outcome.error);
  if (status === UNAUTHENTICATED) {
    return { kind: 'interim' };
  }
  return { kind: 'error', message: originalMessage(outcome.error) };
}
