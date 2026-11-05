'use client';

/**
 * Provisioning status + retry (ADR-027 D1, TKT-277e AC5). Tenant-lifecycle
 * management on the admin surface, keyed by `?slug=`. Reads the frozen
 * status view (`getTenantStatus`) and retries provisioning
 * (`retryTenant`) against `apps/ops` — the same client the wizard's
 * complete step uses, so status rendering stays consistent with T4.
 */

import { Suspense, useCallback, useEffect, useState } from 'react';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import {
  JourneyApiError,
  tenantJourneyApi,
  type TenantStatusResponse,
} from '@/lib/tenant-journey/api';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzAlertSuccess,
  wzAuthLink,
  wzAuthRow,
  wzBody,
  wzBtn,
  wzBtnPrimary,
  wzContainer,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzPage,
} from '@/app/onboarding/wizard-ui';

function ProvisioningInner() {
  const searchParams = useSearchParams();
  const slug = searchParams.get('slug') ?? '';
  const [status, setStatus] = useState<TenantStatusResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [retrying, setRetrying] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [retried, setRetried] = useState(false);

  const load = useCallback(async () => {
    if (!slug) {
      setError(
        'Missing tenant slug. Open this page from the onboarding wizard.',
      );
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      setStatus(await tenantJourneyApi.getStatus(slug));
    } catch (err) {
      setError(
        err instanceof JourneyApiError
          ? err.message
          : 'Unable to load provisioning status.',
      );
    } finally {
      setLoading(false);
    }
  }, [slug]);

  useEffect(() => {
    void load();
  }, [load]);

  async function onRetry() {
    setRetrying(true);
    setError(null);
    setRetried(false);
    try {
      await tenantJourneyApi.retryTenant(slug);
      setRetried(true);
      await load();
    } catch (err) {
      setError(
        err instanceof JourneyApiError
          ? err.message
          : 'Unable to retry provisioning.',
      );
    } finally {
      setRetrying(false);
    }
  }

  const failed = status?.status === 'provisioning_failed';

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Provisioning</h1>
          <p className={wzHeaderSub}>
            {status
              ? `${status.slug} · status: ${status.status}`
              : 'Live provisioning status for your tenant.'}
          </p>
        </div>
        <nav aria-label="Tenant administration" className={wzAuthRow}>
          <Link className={wzAuthLink} href="/settings">
            Tenant settings
          </Link>
          <Link className={wzAuthLink} href="/onboarding/organization">
            Onboarding wizard
          </Link>
        </nav>
        <div className={wzBody}>
          {error ? (
            <div className={`${wzAlert} ${wzAlertError}`} role="alert">
              {error}
            </div>
          ) : null}
          {retried ? (
            <div className={`${wzAlert} ${wzAlertSuccess}`} role="status">
              Provisioning retry requested.
            </div>
          ) : null}
          {loading ? (
            <div
              className={`${wzAlert} ${wzAlertInfo}`}
              role="status"
              aria-live="polite"
            >
              Loading provisioning status…
            </div>
          ) : status ? (
            <>
              {status.steps && status.steps.length > 0 ? (
                <ul className="m-0 list-none p-0">
                  {status.steps.map((step) => (
                    <li
                      key={step.name}
                      className="flex items-center justify-between gap-3 border-b border-slate-200 py-2.5 dark:border-slate-800"
                    >
                      <span className="text-[13px] font-medium text-slate-900 dark:text-slate-100">
                        {step.name}
                      </span>
                      <span className="text-xs text-slate-400 dark:text-slate-500">
                        {step.status}
                        {step.error ? ` — ${step.error}` : ''}
                      </span>
                    </li>
                  ))}
                </ul>
              ) : (
                <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
                  No provisioning steps reported for this tenant.
                </div>
              )}
              {failed ? (
                <button
                  type="button"
                  className={`${wzBtn} ${wzBtnPrimary} mt-4`}
                  onClick={onRetry}
                  disabled={retrying}
                >
                  {retrying ? 'Retrying…' : 'Retry provisioning'}
                </button>
              ) : null}
            </>
          ) : null}
        </div>
      </div>
    </div>
  );
}

export default function ProvisioningPage() {
  return (
    <Suspense fallback={null}>
      <ProvisioningInner />
    </Suspense>
  );
}
