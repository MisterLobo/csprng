'use client';

/**
 * Tenant-admin onboard complete (TKT-316a Slice A). Derived summary
 * of confirmed, overridden, and outstanding items; nothing is
 * persisted from this page.
 */

import { Suspense, useCallback, useEffect, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import {
  tenantJourneyApi,
  type TenantDetail,
  type TenantStatus,
  type TenantStatusResponse,
} from '@/lib/tenant-journey/api';
import { handleTenantJourneyError } from '@/lib/session-error';
import { useJourneyStore } from '@/lib/journey-store';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzBody,
  wzBtn,
  wzBtnPrimary,
  wzChecklist,
  wzChecklistItem,
  wzContainer,
  wzField,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzLabel,
  wzPage,
} from '@/app/onboarding/wizard-ui';
import { usePassportRefresh } from '@/lib/use-passport-refresh';

/**
 * TKT-316o — the one generic denial for a failed /complete rotation.
 * Rendered verbatim on any non-401 failure; completion is never claimed
 * falsely. A verified 401 fails closed to /accept/invite via the shared
 * session-error decision point.
 */
const GENERIC_COMPLETE_FAILURE =
  'Unable to complete onboarding right now. Please try again.';

/**
 * TKT-382 — truthful display labels for every persisted tenant status. The raw
 * wire token is never shown alone: a widened (payment/pending) status must
 * render as a labeled state, not a raw diagnostic that could be mistaken for a
 * completion claim. Display mapping only — no new status vocabulary, and no
 * fabricated payment timestamp (the TenantDetail wire carries none).
 */
const STATUS_LABELS: Record<TenantStatus, string> = {
  wizard_in_progress: 'Setup in progress',
  provisioning: 'Provisioning',
  active: 'Active',
  provisioning_failed: 'Provisioning failed',
  pending: 'Pending',
  pending_accept: 'Invite sent — awaiting first admin',
  waiting_for_payment: 'Waiting for payment',
  past_due: 'Past due',
  payment_failed: 'Payment failed',
  suspended: 'Suspended',
  deleted: 'Deleted',
  abandoned: 'Abandoned',
};

function statusLabel(status: TenantStatus): string {
  return STATUS_LABELS[status] ?? status;
}

/** Payment-related widened states that still need money on this tenant. */
function needsPayment(status: TenantStatus): boolean {
  return (
    status === 'waiting_for_payment' ||
    status === 'past_due' ||
    status === 'payment_failed'
  );
}

function CompleteInner() {
  usePassportRefresh('complete');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams.get('slug') ?? '';
  const [tenant, setTenant] = useState<TenantDetail | null>(null);
  const [status, setStatus] = useState<TenantStatusResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  // TKT-316o — the CTA drives the server-authoritative /complete rotation
  // seam (D3 lane: passport destroyed, permanent b2.org_admin carrier
  // persisted). Pending-gated so a double-click cannot double-fire.
  const [completing, setCompleting] = useState(false);

  const load = useCallback(async () => {
    if (!slug) {
      setError(
        'Missing tenant slug. Open this page from provisioning status or the tenant settings page.',
      );
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const [detail, currentStatus] = await Promise.all([
        tenantJourneyApi.getTenant(slug),
        tenantJourneyApi.getStatus(slug),
      ]);
      setTenant(detail);
      setStatus(currentStatus);
      // TKT-371 — the walk terminus: slice reset on complete (the pinned
      // contract). Memory-only store; the next walk starts clean.
      useJourneyStore.getState().resetWorkspace();
    } catch (err) {
      const handled = handleTenantJourneyError(err, router);
      if (handled.outcome === 'redirect') return;
      setError(handled.message);
    } finally {
      setLoading(false);
    }
  }, [slug, router]);

  useEffect(() => {
    void load();
  }, [load]);

  const outstanding: string[] = [];
  if (tenant) {
    if (!tenant.industry) outstanding.push('Industry');
    if (!tenant.timezone) outstanding.push('Timezone');
    if (!tenant.currency) outstanding.push('Currency');
    if (!tenant.website) outstanding.push('Website');
  }

  // TKT-316o — the /complete rotation seam. The server executes passport
  // destruction + the permanent b2.org_admin rotation (D3) and remains
  // authoritative for the outcome: on success this pushes /dashboard; on
  // ANY failure the page renders the generic denial state — completion is
  // never claimed falsely. A verified 401 fails closed to /accept/invite
  // per the shared session-error decision point.
  async function onComplete() {
    if (completing || !slug) return;
    setCompleting(true);
    setError(null);
    try {
      await tenantJourneyApi.completeTenant(slug);
      router.push('/dashboard');
    } catch (err) {
      const handled = handleTenantJourneyError(err, router);
      if (handled.outcome === 'redirect') return;
      setError(GENERIC_COMPLETE_FAILURE);
      setCompleting(false);
    }
  }

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Complete</h1>
          <p className={wzHeaderSub}>
            {tenant
              ? `${tenant.name} · ${tenant.slug} · status: ${statusLabel(tenant.status)}`
              : 'Your onboarding summary.'}
          </p>
        </div>
        <div className={wzBody}>
          {error ? (
            <div className={`${wzAlert} ${wzAlertError}`} role="alert">
              {error}
            </div>
          ) : null}
          {/* TKT-371 AC18 — pinned ADR-041f defer banner, verbatim. */}
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            Market catalog authoring arrives with the ADR-041f build lane —
            deferred 2026-11-16 by user ruling. Nothing on this page provisions,
            persists or mints anything today.
          </div>
          {loading ? (
            <div
              className={`${wzAlert} ${wzAlertInfo}`}
              role="status"
              aria-live="polite"
            >
              Loading your summary…
            </div>
          ) : tenant ? (
            <>
              <div className={wzField}>
                <span className={wzLabel}>Confirmed</span>
                <ul className={wzChecklist}>
                  <li className={wzChecklistItem}>
                    Organization: {tenant.name}
                  </li>
                  <li className={wzChecklistItem}>Plan: {tenant.plan}</li>
                  <li className={wzChecklistItem}>
                    Status:{' '}
                    {status
                      ? statusLabel(status.status)
                      : statusLabel(tenant.status)}
                  </li>
                </ul>
              </div>
              <div className={wzField}>
                <span className={wzLabel}>Outstanding</span>
                {outstanding.length === 0 ? (
                  <p>Nothing outstanding.</p>
                ) : (
                  <ul className={wzChecklist}>
                    {outstanding.map((item) => (
                      <li key={item} className={wzChecklistItem}>
                        {item} —{' '}
                        <a
                          href={`/settings/tenant?slug=${encodeURIComponent(slug)}`}
                        >
                          add it in tenant settings
                        </a>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            </>
          ) : null}
          {/* TKT-382 — reachable widened payment states render a truthful
              labeled state plus the payment affordance. No paid-at timestamp
              is shown: the TenantDetail wire carries no such field. */}
          {status && needsPayment(status.status) ? (
            <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
              Payment is still required for this tenant —{' '}
              {statusLabel(status.status).toLowerCase()}.{' '}
              <a
                href={`/tenant-onboard/payment?slug=${encodeURIComponent(slug)}`}
              >
                Add or update a payment method
              </a>
              .
            </div>
          ) : null}
          {/* TKT-371 AC18 — terminus CTA (TKT-316o: wires the D3 rotation seam). */}
          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              data-testid="continue-step"
              onClick={() => {
                void onComplete();
              }}
              disabled={completing}
            >
              {completing ? 'Completing…' : 'Continue to Dashboard'}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardCompletePage() {
  return (
    <Suspense fallback={null}>
      <CompleteInner />
    </Suspense>
  );
}
