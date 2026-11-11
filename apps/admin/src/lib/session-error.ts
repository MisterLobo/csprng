/**
 * TKT-350 — tenant-journey 401 recovery (ADR-041 D6).
 *
 * Single shared decision point for the 7 tenant-admin page `catch`
 * sites (`settings/tenant` and `tenant-onboard/{welcome,organization,
 * team,billing,settings,complete}`): a caught error whose status is
 * verifiably 401 navigates to `/accept/invite` — the admin surface's
 * unauthenticated entry point — instead of rendering a dead-end
 * denial banner. Every other outcome renders the page's existing
 * alert verbatim (the `render` outcome carries the original message).
 *
 * Callers do not branch on `status` themselves; the outcome is a
 * decision, not a signal. The helper performs the navigation on the
 * 401 branch — there is no branch that navigates other than 401.
 */
import { JourneyApiError } from '@/lib/tenant-journey/api';

export type TenantJourneyErrorOutcome =
  | { outcome: 'redirect' }
  | { outcome: 'render'; message: string };

/** Minimal structural shape of the App Router instance pages hold. */
export interface RouterPusher {
  push(href: string): void;
}

const UNAUTHENTICATED = 401;
const FALLBACK_MESSAGE = 'Unable to complete the request.';
const ACCEPT_INVITE_HREF = '/accept/invite';

/**
 * Verifiable numeric status of a caught error, or null when absent /
 * not finite. `JourneyApiError` always carries one; any other error
 * must carry a numeric `status` field to be believed — an error with
 * no verifiable status is treated as absent (500 semantics: render,
 * never redirect).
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

export function handleTenantJourneyError(
  err: unknown,
  router: RouterPusher,
): TenantJourneyErrorOutcome {
  // Missing/absent status is 500 semantics: render, never redirect.
  const status = verifiableStatus(err) ?? 500;
  if (status === UNAUTHENTICATED) {
    router.push(ACCEPT_INVITE_HREF);
    return { outcome: 'redirect' };
  }
  return { outcome: 'render', message: originalMessage(err) };
}
