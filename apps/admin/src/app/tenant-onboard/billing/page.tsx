'use client';

/**
 * Tenant-admin onboard billing — READ-ONLY (TKT-316g re-cut, ruling 3).
 *
 * The plan was pinned by the operator at /onboarding before any
 * tenant-admin arrived. This page renders that pin as text and offers
 * nothing to select, change, or re-confirm: no select, no radio, no
 * checkbox, no button, no link. This module performs no plan-mutating
 * request of any kind — the single granting path stays with the
 * operator lane, and money moves only at /tenant-onboard/payment.
 */

import { Suspense, useCallback, useEffect, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import { tenantJourneyApi, type TenantDetail } from '@/lib/tenant-journey/api';
import { handleTenantJourneyError } from '@/lib/session-error';
import { useJourneyStore } from '@/lib/journey-store';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzBody,
  wzBtn,
  wzBtnPrimary,
  wzContainer,
  wzField,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzHelp,
  wzLabel,
  wzPage,
} from '@/app/onboarding/wizard-ui';
import { usePassportRefresh } from '@/lib/use-passport-refresh';

const READONLY_NOTICE =
  'Billing is read-only: the plan was pinned by your administrator before your invite was sent. The SaaS billing surface ships with the first-admin payment gate (TKT-316g); no plan can be selected or changed here.';

function BillingInner() {
  usePassportRefresh('billing');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams.get('slug') ?? '';
  const [tenant, setTenant] = useState<TenantDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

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
      const detail = await tenantJourneyApi.getTenant(slug);
      setTenant(detail);
      useJourneyStore.getState().hydrateFromTenant(detail);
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

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Billing</h1>
          <p className={wzHeaderSub}>
            {tenant
              ? `${tenant.name} · ${tenant.slug} · status: ${tenant.status}`
              : 'The operator-pinned plan for this tenant.'}
          </p>
        </div>
        <div className={wzBody}>
          {error ? (
            <div className={`${wzAlert} ${wzAlertError}`} role="alert">
              {error}
            </div>
          ) : null}
          {loading ? (
            <div
              className={`${wzAlert} ${wzAlertInfo}`}
              role="status"
              aria-live="polite"
            >
              Loading your plan…
            </div>
          ) : tenant ? (
            <>
              <div className={wzField}>
                <span className={wzLabel}>Plan</span>
                <p className="m-0 text-lg font-semibold">{tenant.plan}</p>
                <p className={wzHelp}>
                  Pinned by your administrator. This page is read-only — the
                  plan cannot be changed here.
                </p>
              </div>
              <div className={wzField}>
                <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
                  {READONLY_NOTICE}
                </div>
              </div>
            </>
          ) : null}
          {/* TKT-371 — billing is permanently read-only (TKT-316g
              ruling 3); the affordance renders unconditionally — no
              flag import, no flag guard. */}
          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              data-testid="continue-step"
              onClick={() =>
                router.push(
                  `/tenant-onboard/fees?slug=${encodeURIComponent(slug)}`,
                )
              }
            >
              Continue to Fees
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardBillingPage() {
  return (
    <Suspense fallback={null}>
      <BillingInner />
    </Suspense>
  );
}
