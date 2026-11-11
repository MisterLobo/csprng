'use client';

/**
 * Tenant-admin onboard welcome (TKT-316a Slice A). Read-only starting
 * point: pre-configured fields plus the remaining-steps checklist
 * derived from the provisioning status. No writes; never a guessed
 * tenant when the selection param is missing.
 */

import { Suspense, useCallback, useEffect, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import {
  tenantJourneyApi,
  type TenantDetail,
  type TenantStatusResponse,
} from '@/lib/tenant-journey/api';
import { handleTenantJourneyError } from '@/lib/session-error';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzBody,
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

const STEPS = [
  { href: 'organization', label: 'Organization' },
  { href: 'team', label: 'Team' },
  { href: 'billing', label: 'Billing' },
  { href: 'settings', label: 'Settings' },
  { href: 'complete', label: 'Complete' },
] as const;

function WelcomeInner() {
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams.get('slug') ?? '';
  const [tenant, setTenant] = useState<TenantDetail | null>(null);
  const [status, setStatus] = useState<TenantStatusResponse | null>(null);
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
      const [detail, currentStatus] = await Promise.all([
        tenantJourneyApi.getTenant(slug),
        tenantJourneyApi.getStatus(slug),
      ]);
      setTenant(detail);
      setStatus(currentStatus);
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
          <h1 className={wzHeaderTitle}>Welcome</h1>
          <p className={wzHeaderSub}>
            {tenant
              ? `${tenant.name} · ${tenant.slug} · status: ${tenant.status}`
              : 'Your tenant at a glance.'}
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
              Loading your tenant…
            </div>
          ) : tenant ? (
            <>
              <div className={wzField}>
                <span className={wzLabel}>Tenant slug</span>
                <p>{tenant.slug}</p>
              </div>
              <div className={wzField}>
                <span className={wzLabel}>Organization</span>
                <p>{tenant.name}</p>
              </div>
              <div className={wzField}>
                <span className={wzLabel}>Industry</span>
                <p>{tenant.industry ?? 'Not set'}</p>
              </div>
              <div className={wzField}>
                <span className={wzLabel}>Plan</span>
                <p>{tenant.plan}</p>
              </div>
              <div className={wzField}>
                <span className={wzLabel}>Timezone</span>
                <p>{tenant.timezone ?? 'Not set'}</p>
              </div>
              <div className={wzField}>
                <span className={wzLabel}>Currency</span>
                <p>{tenant.currency ?? 'Not set'}</p>
              </div>
              <div className={wzField}>
                <span className={wzLabel}>Remaining steps</span>
                <ul className={wzChecklist}>
                  {STEPS.map((step) => (
                    <li key={step.href} className={wzChecklistItem}>
                      <a
                        href={`/tenant-onboard/${step.href}?slug=${encodeURIComponent(slug)}`}
                      >
                        {step.label}
                      </a>
                      {status ? ` — ${status.status}` : ''}
                    </li>
                  ))}
                </ul>
              </div>
            </>
          ) : null}
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardWelcomePage() {
  return (
    <Suspense fallback={null}>
      <WelcomeInner />
    </Suspense>
  );
}
