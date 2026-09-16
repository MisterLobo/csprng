'use client';

import { Suspense, useEffect, useState } from 'react';
import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import { JourneyApiError, tenantJourneyApi } from '@/lib/tenant-journey/api';
import { getBootstrapCredential } from '@/lib/tenant-journey/bootstrap-credential';
import { PLAN_OPTIONS, type PlanValue } from '@/lib/tenant-journey/validation';
import {
  loadWizardDraft,
  saveWizardDraft,
} from '@/lib/tenant-journey/wizard-state';
import { WizardShell } from '../WizardShell';
import { clsx } from 'clsx';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzBtn,
  wzBtnGroup,
  wzBtnGroupBtn,
  wzBtnPrimary,
  wzBtnSecondary,
  wzHelp,
  wzPlanCard,
  wzPlanCards,
  wzPlanFeature,
  wzPlanFeatures,
  wzPlanName,
  wzPlanPeriod,
  wzPlanPrice,
} from '../wizard-ui';

const PLAN_DETAILS: Record<
  PlanValue,
  { price: string; period: string; features: string[] }
> = {
  Free: {
    price: '$0',
    period: 'forever',
    features: ['Up to 3 providers', 'Basic features', '5GB storage'],
  },
  Pro: {
    price: '$49',
    period: 'per month',
    features: [
      'Up to 15 providers',
      'Premium features',
      '100GB storage',
      'Priority support',
    ],
  },
  Enterprise: {
    price: 'Custom',
    period: 'contact us',
    features: [
      'Unlimited providers',
      'All premium features',
      'Unlimited storage',
      'SSO + SLA',
    ],
  },
};

function BillingStepInner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const slug = searchParams.get('slug') ?? loadWizardDraft()?.slug ?? '';

  const [plan, setPlan] = useState<PlanValue>('Pro');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  // Prefill the saved selection from the API (no mock data).
  useEffect(() => {
    if (!slug) {
      setLoading(false);
      return;
    }
    let cancelled = false;
    (async () => {
      try {
        const tenant = await tenantJourneyApi.getTenant(slug, {
          bearer: getBootstrapCredential(),
        });
        if (
          !cancelled &&
          (PLAN_OPTIONS as readonly string[]).includes(tenant.plan)
        ) {
          setPlan(tenant.plan as PlanValue);
        }
      } catch {
        // Prefill is best-effort; the save path surfaces errors honestly.
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [slug]);

  async function onContinue() {
    setError(null);
    setSaving(true);
    try {
      await tenantJourneyApi.patchTenant(
        slug,
        { plan },
        { bearer: getBootstrapCredential() },
      );
      const draft = loadWizardDraft();
      saveWizardDraft({
        slug,
        tenantId: draft?.slug === slug ? draft?.tenantId : undefined,
        plan,
      });
      router.push(`/onboarding/complete?slug=${encodeURIComponent(slug)}`);
    } catch (err) {
      setError(
        err instanceof JourneyApiError && err.isBackendAbsent
          ? 'The server is unavailable right now (backend not reachable). Your plan choice was not saved — try again in a moment.'
          : err instanceof JourneyApiError
            ? err.message
            : 'Could not save your plan choice. Please try again.',
      );
    } finally {
      setSaving(false);
    }
  }

  if (!slug) {
    return (
      <WizardShell
        activeStep={3}
        title="Choose Your Plan"
        subtitle="Start free, upgrade as you grow"
      >
        <div className={clsx(wzAlert, wzAlertInfo)} role="status">
          No organization selected yet. Complete step 1 first so the plan
          attaches to the right tenant.
        </div>
        <Link
          className={clsx(
            wzBtn,
            wzBtnPrimary,
            'block text-center no-underline',
          )}
          href="/onboarding/organization"
        >
          ← Back to Organization
        </Link>
      </WizardShell>
    );
  }

  const details = PLAN_DETAILS[plan];

  return (
    <WizardShell
      activeStep={3}
      title="Choose Your Plan"
      subtitle="Start free, upgrade as you grow"
    >
      {error ? (
        <div className={clsx(wzAlert, wzAlertError)} role="alert">
          {error}
        </div>
      ) : null}

      {loading ? (
        <div className={wzHelp} role="status" aria-live="polite">
          Loading your current plan…
        </div>
      ) : null}

      <div className={wzPlanCards} role="group" aria-label="Billing plans">
        {(PLAN_OPTIONS as readonly PlanValue[]).map((option) => {
          const info = PLAN_DETAILS[option];
          return (
            <button
              key={option}
              type="button"
              className={wzPlanCard(plan === option)}
              aria-pressed={plan === option}
              onClick={() => setPlan(option)}
            >
              <div className={wzPlanName}>{option}</div>
              <div className={wzPlanPrice}>{info.price}</div>
              <div className={wzPlanPeriod}>{info.period}</div>
              <ul className={wzPlanFeatures}>
                {info.features.map((feature) => (
                  <li key={feature} className={wzPlanFeature}>
                    {feature}
                  </li>
                ))}
              </ul>
            </button>
          );
        })}
      </div>

      <div className={clsx(wzAlert, wzAlertInfo)} role="note">
        No charge today — your {plan} ({details.price} {details.period})
        selection is saved only. Payment capture is out of scope for setup.
      </div>

      <div className={wzBtnGroup}>
        <Link
          className={clsx(
            wzBtn,
            wzBtnGroupBtn,
            wzBtnSecondary,
            'block text-center no-underline',
          )}
          href={`/onboarding/team?slug=${encodeURIComponent(slug)}`}
        >
          ← Back
        </Link>
        <button
          type="button"
          className={clsx(wzBtn, wzBtnGroupBtn, wzBtnPrimary)}
          disabled={saving}
          onClick={() => void onContinue()}
        >
          {saving ? 'Saving…' : 'Continue to Complete →'}
        </button>
      </div>
    </WizardShell>
  );
}

export default function BillingStep() {
  return (
    <Suspense
      fallback={
        <div className={wzHelp} role="status">
          Loading…
        </div>
      }
    >
      <BillingStepInner />
    </Suspense>
  );
}
