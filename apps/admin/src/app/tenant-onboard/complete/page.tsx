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

function CompleteInner() {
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

  const outstanding: string[] = [];
  if (tenant) {
    if (!tenant.industry) outstanding.push('Industry');
    if (!tenant.timezone) outstanding.push('Timezone');
    if (!tenant.currency) outstanding.push('Currency');
    if (!tenant.website) outstanding.push('Website');
  }

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Complete</h1>
          <p className={wzHeaderSub}>
            {tenant
              ? `${tenant.name} · ${tenant.slug} · status: ${tenant.status}`
              : 'Your onboarding summary.'}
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
                    Status: {status ? status.status : tenant.status}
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
