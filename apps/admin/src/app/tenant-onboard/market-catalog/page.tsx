'use client';

/**
 * Tenant-admin onboard — Market catalogue (TKT-371).
 *
 * Enterprise-gated inert stub. The plan cell is read from the tenant
 * record (`getTenant`) at mount — server-resolved, never client-supplied.
 * Non-Enterprise plan ⇒ honest upsell stub (`market-upsell`) naming the
 * gate; Enterprise plan ⇒ inert readout stub with static mock tier chips
 * (Free / Basic / Starter / Family), no price figures anywhere, and
 * cursor-not-allowed mock controls. No catalogue authoring happens here;
 * nothing is collected, transmitted or saved.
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

const TIER_CHIPS = ['Free', 'Basic', 'Starter', 'Family'] as const;

function MarketCatalogInner() {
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

  const isEnterprise = /^enterprise([-_]|$)/i.test((tenant?.plan ?? '').trim());

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Market catalogue</h1>
          <p className={wzHeaderSub}>
            The tenant-authored catalogue surface for{' '}
            {slug ? <code>{slug}</code> : 'your tenant'} — inert until the
            entitlement-enforcement build lane.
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
            isEnterprise ? (
              <>
                <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
                  Market catalogue is an Enterprise feature — enabled for this
                  tenant. Catalogue authoring arrives with the ADR-041f build
                  lane; nothing on this page collects, transmits or saves
                  anything yet.
                </div>
                <div className={wzField}>
                  <span className={wzLabel}>Catalogue tiers</span>
                  <div className="mt-2 flex flex-wrap gap-2">
                    {TIER_CHIPS.map((chip) => (
                      <button
                        key={chip}
                        type="button"
                        disabled
                        aria-disabled="true"
                        data-testid="market-tier-chip"
                        className="cursor-not-allowed rounded-full border border-slate-300 bg-slate-100 px-4 py-2 text-sm font-semibold text-slate-500 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-400"
                      >
                        {chip}
                      </button>
                    ))}
                  </div>
                  <p className={wzHelp}>
                    Mock tier readout — no price figures anywhere; nothing is
                    selectable until the instrument exists.
                  </p>
                </div>
              </>
            ) : (
              <div className={wzField} data-testid="market-upsell">
                <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
                  Market catalogue is an Enterprise feature — this tenant&apos;s
                  plan is {tenant.plan}. Nothing on this page collects,
                  transmits or saves anything, and no price figures are shown.
                </div>
                <p className={wzHelp}>
                  Talk to your administrator about the Enterprise plan to unlock
                  the catalogue when it ships.
                </p>
              </div>
            )
          ) : null}
          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              data-testid="continue-step"
              onClick={() =>
                router.push(
                  `/tenant-onboard/add-ons?slug=${encodeURIComponent(slug)}`,
                )
              }
            >
              Continue to Add-ons
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardMarketCatalogPage() {
  return (
    <Suspense fallback={null}>
      <MarketCatalogInner />
    </Suspense>
  );
}
