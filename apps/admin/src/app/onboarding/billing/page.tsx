'use client';

import { Suspense, useEffect, useState } from 'react';
import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import { JourneyApiError } from '@/lib/tenant-journey/api';
import { tenantJourneyApi } from '@/lib/bootstrap-tenant-journey/api';
import { loadPlanPrices } from '@/lib/plan-prices/source';
import {
  classForPlanKey,
  planKeyForClass,
  type EnterpriseCadence,
  type PlanClass,
  type PlanPriceRow,
} from './plan-catalog';
import { PlanCards } from './plan-cards';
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
} from '../wizard-ui';

function BillingStepInner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const slug = searchParams.get('slug') ?? loadWizardDraft()?.slug ?? '';

  const [planClass, setPlanClass] = useState<PlanClass>('Pro');
  const [cadence, setCadence] = useState<EnterpriseCadence>('monthly');
  const [rows, setRows] = useState<PlanPriceRow[]>([]);
  const [loadFailed, setLoadFailed] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const planKey = planKeyForClass(planClass, cadence);

  // Prefill the saved selection from the API (no mock data).
  useEffect(() => {
    if (!slug) {
      setLoading(false);
      return;
    }
    let cancelled = false;
    (async () => {
      try {
        const tenant = await tenantJourneyApi.getTenant(slug);
        if (!cancelled) {
          const mapped = classForPlanKey(tenant.plan);
          if (mapped) {
            setPlanClass(mapped.planClass);
            setCadence(mapped.cadence);
          }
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

  // Read the verified catalogue rows (R18/R19). The read is the load
  // seam — at this cut it yields zero rows and the rail renders the
  // honest "not yet reconciled" state; never a Stripe egress, never a
  // hardcoded price.
  useEffect(() => {
    let cancelled = false;
    loadPlanPrices()
      .then((loaded) => {
        if (!cancelled) setRows(loaded);
      })
      .catch(() => {
        if (!cancelled) setLoadFailed(true);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  async function onContinue() {
    setError(null);
    setSaving(true);
    try {
      await tenantJourneyApi.patchTenant(slug, { plan: planKey });
      const draft = loadWizardDraft();
      saveWizardDraft({
        slug,
        tenantId: draft?.slug === slug ? draft?.tenantId : undefined,
        plan: planKey,
      });
      router.push(`/onboarding/contract?slug=${encodeURIComponent(slug)}`);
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
        subtitle="Pick the class that fits — pricing shows once the catalogue reconciles"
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

  return (
    <WizardShell
      activeStep={3}
      title="Choose Your Plan"
      subtitle="Pick the class that fits — pricing shows once the catalogue reconciles"
    >
      {error ? (
        <div className={clsx(wzAlert, wzAlertError)} role="alert">
          {error}
        </div>
      ) : null}

      {loadFailed ? (
        <div className={clsx(wzAlert, wzAlertInfo)} role="status">
          The catalogue could not load — the plan cards render below with prices
          pending verification. Nothing is cached or inferred.
        </div>
      ) : null}

      {loading ? (
        <div className={wzHelp} role="status" aria-live="polite">
          Loading your current plan…
        </div>
      ) : null}

      <PlanCards
        rows={rows}
        planClass={planClass}
        cadence={cadence}
        onSelectClass={setPlanClass}
        onSelectCadence={setCadence}
      />

      <div className={clsx(wzAlert, wzAlertInfo)} role="note">
        No charge today — your {planClass} selection is saved only. Payment
        capture runs at activation, through the ordinary subscription lane.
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
          {saving ? 'Saving…' : 'Continue to Contract →'}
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
