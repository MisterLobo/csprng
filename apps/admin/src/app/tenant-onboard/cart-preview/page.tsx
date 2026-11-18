'use client';

/**
 * Tenant-admin onboard — Cart preview (TKT-371).
 *
 * Inert invoice & cart preview. The plan name only is read from the
 * tenant record (`getTenant`); the add-ons catalog is the static
 * corpus-pinned candidates from the Add-ons step, rendered disabled.
 * No amounts render anywhere; nothing is collected, transmitted or
 * saved; there is no checkout, mint or write path here.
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
  wzLabel,
  wzPage,
  wzHelp,
} from '@/app/onboarding/wizard-ui';
import { usePassportRefresh } from '@/lib/use-passport-refresh';

const PINNED_BANNER =
  'Invoice preview is inert — instruments are provisioned with the entitlement-enforcement build. No amounts render here.';

const CATALOG = [
  {
    key: 'recording_storage_expansion',
    name: 'Recording-storage expansion',
    note: 'Cumulative GB at rest; opt-in add-on (ADR-012b).',
  },
  {
    key: 'catalog_attestation',
    name: 'Enterprise catalog-integrity attestation (catalog_attestation)',
    note: 'Opt-in, badged, platform-verified, tenant-pays (ADR-012 D7.2/D-21).',
  },
  {
    key: 'analytics_dashboard',
    name: 'Analytics dashboard (analytics_dashboard)',
    note: 'Not built (ADR-012 D-14).',
  },
  {
    key: 'enterprise_admission_flags',
    name: 'Enterprise admission flags',
    note: 'priority_support (D-15) · dedicated_support (D-16) · sso_sla (D-10) · custom_integrations — not built; sales-led on dispatch.',
  },
] as const;

function CartPreviewInner() {
  usePassportRefresh('cart-preview');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams?.get('slug')?.trim() ?? '';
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
          <h1 className={wzHeaderTitle}>Cart preview</h1>
          <p className={wzHeaderSub}>
            Invoice and cart preview for{' '}
            {slug ? <code>{slug}</code> : 'your tenant'} — inert.
          </p>
        </div>
        <div className={wzBody}>
          {error ? (
            <div className={`${wzAlert} ${wzAlertError}`} role="alert">
              {error}
            </div>
          ) : null}
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {PINNED_BANNER}
          </div>
          {loading ? (
            <div
              className={`${wzAlert} ${wzAlertInfo}`}
              role="status"
              aria-live="polite"
            >
              Loading your plan…
            </div>
          ) : tenant ? (
            <div className={wzField}>
              <span className={wzLabel}>Plan</span>
              <p>{tenant.plan}</p>
            </div>
          ) : null}

          <div className={wzField} data-testid="addon-catalog">
            <span className={wzLabel}>Add-ons (static, disabled)</span>
            <ul className="mt-2 list-disc pl-5 text-sm text-slate-800 dark:text-slate-100">
              {CATALOG.map((candidate) => (
                <li key={candidate.key} className="mb-3">
                  <button
                    type="button"
                    disabled
                    aria-disabled="true"
                    className="cursor-not-allowed text-left"
                  >
                    <strong>{candidate.name}</strong>
                    <span className="block font-normal text-slate-500 dark:text-slate-400">
                      {candidate.note}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
            <p className={wzHelp}>
              Static preview only — no line can be added, changed or purchased
              here.
            </p>
          </div>

          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              data-testid="continue-step"
              onClick={() =>
                router.push(
                  `/tenant-onboard/identity?slug=${encodeURIComponent(slug)}`,
                )
              }
            >
              Continue to Identity
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardCartPreviewPage() {
  return (
    <Suspense fallback={null}>
      <CartPreviewInner />
    </Suspense>
  );
}
