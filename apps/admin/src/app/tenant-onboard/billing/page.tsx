'use client';

/**
 * Tenant-admin onboard billing (TKT-316a Slice A). Plan selection
 * only; a plan change is effective next cycle.
 */

import { Suspense, useCallback, useEffect, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import { tenantJourneyApi, type TenantDetail } from '@/lib/tenant-journey/api';
import { handleTenantJourneyError } from '@/lib/session-error';
import { PLAN_OPTIONS, type PlanValue } from '@/lib/tenant-journey/validation';
import { PRECONFIGURED_READONLY } from '@/lib/preconfigured';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzAlertSuccess,
  wzBody,
  wzBtn,
  wzBtnPrimary,
  wzContainer,
  wzField,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzHelp,
  wzInput,
  wzLabel,
  wzPage,
} from '@/app/onboarding/wizard-ui';

const STUB_NOTICE =
  'SaaS wiring stub — no subscription is created and nothing is sent anywhere. TKT-316m wires the attach/swap seam.';

function BillingInner() {
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams.get('slug') ?? '';
  const [tenant, setTenant] = useState<TenantDetail | null>(null);
  const [plan, setPlan] = useState<PlanValue>('Pro');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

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
      if ((PLAN_OPTIONS as readonly string[]).includes(detail.plan)) {
        setPlan(detail.plan as PlanValue);
      }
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

  async function onSave() {
    if (!tenant) return;
    setSaving(true);
    setError(null);
    setSaved(false);
    try {
      const updated = await tenantJourneyApi.patchTenant(slug, { plan });
      setTenant(updated);
      setSaved(true);
    } catch (err) {
      const handled = handleTenantJourneyError(err, router);
      if (handled.outcome === 'redirect') return;
      setError(handled.message);
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Billing</h1>
          <p className={wzHeaderSub}>
            {tenant
              ? `${tenant.name} · ${tenant.slug} · status: ${tenant.status}`
              : 'Confirm or change your plan.'}
          </p>
        </div>
        <div className={wzBody}>
          {error ? (
            <div className={`${wzAlert} ${wzAlertError}`} role="alert">
              {error}
            </div>
          ) : null}
          {saved ? (
            <div className={`${wzAlert} ${wzAlertSuccess}`} role="status">
              Plan saved. Changes are effective next cycle.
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
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void onSave();
              }}
            >
              <div className={wzField}>
                <label className={wzLabel} htmlFor="billing-plan">
                  Plan
                </label>
                <select
                  id="billing-plan"
                  className={wzInput}
                  value={plan}
                  onChange={(e) => setPlan(e.target.value as PlanValue)}
                  disabled={PRECONFIGURED_READONLY}
                >
                  {PLAN_OPTIONS.map((option) => (
                    <option key={option} value={option}>
                      {option}
                    </option>
                  ))}
                </select>
                <p className={wzHelp}>Plan changes are effective next cycle.</p>
              </div>
              <p>Pre-configured by your administrator — read-only for now.</p>
              <button
                type="submit"
                className={`${wzBtn} ${wzBtnPrimary}`}
                disabled={PRECONFIGURED_READONLY || saving}
              >
                {saving ? 'Saving…' : 'Save plan'}
              </button>
            </form>
          ) : null}
          {tenant ? (
            <div className={wzField}>
              <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
                {STUB_NOTICE}
              </div>
              <button
                type="button"
                className={`${wzBtn} ${wzBtnPrimary}`}
                disabled
                aria-disabled
                title="The SaaS attach/swap seam is not wired (TKT-316m)."
              >
                Wire SaaS billing (stub)
              </button>
              <p className={wzHelp}>
                Button becomes live when the attach/swap seam lands at the
                consuming slice&rsquo;s dispatch — no subscription is created
                and no credential is ever handled on this page.
              </p>
            </div>
          ) : null}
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
