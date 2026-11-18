'use client';

/**
 * Tenant-admin onboard — Add-ons (TKT-371).
 *
 * Static catalog, read-only. The four candidates are corpus-pinned and
 * render read-only: no instruments, no prices, no buying controls. They
 * ship with the entitlement-enforcement build and the ADR-012b
 * storage-expansion lane. Nothing on this page collects, transmits or
 * saves anything.
 */

import { Suspense } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';

import {
  wzAlert,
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
  "Add-ons are pinned in the corpus but none are instruments at HEAD — they ship with the entitlement-enforcement build and the ADR-012b storage-expansion lane. Buying opens when the instrument exists; every price is product's.";

const CATALOG = [
  {
    key: 'recording_storage_expansion',
    name: 'Recording-storage expansion',
    note: "Cumulative GB at rest; opt-in add-on purchasable anytime. Numbers are the product's. (ADR-012b)",
  },
  {
    key: 'catalog_attestation',
    name: 'Enterprise catalog-integrity attestation (catalog_attestation)',
    note: 'Opt-in, badged, platform-verified, tenant-pays; a second charging path; no amount encoded. (ADR-012 D7.2/D-21)',
  },
  {
    key: 'analytics_dashboard',
    name: 'Analytics dashboard (analytics_dashboard)',
    note: 'Not built. (ADR-012 D-14)',
  },
  {
    key: 'enterprise_admission_flags',
    name: 'Enterprise admission flags',
    note: 'priority_support (D-15) · dedicated_support (D-16) · sso_sla (D-10) · custom_integrations — not built; sales-led on dispatch. (ADR-012)',
  },
] as const;

function AddOnsInner() {
  usePassportRefresh('add-ons');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams?.get('slug')?.trim() ?? '';

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Add-ons</h1>
          <p className={wzHeaderSub}>
            Corpus-pinned add-on candidates for{' '}
            {slug ? <code>{slug}</code> : 'your tenant'} — read-only.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {PINNED_BANNER}
          </div>

          <div className={wzField} data-testid="addon-catalog">
            <span className={wzLabel}>Catalog (static, read-only)</span>
            <ul className="mt-2 list-disc pl-5 text-sm text-slate-800 dark:text-slate-100">
              {CATALOG.map((candidate) => (
                <li key={candidate.key} className="mb-3">
                  <strong>{candidate.name}</strong>
                  <div className={wzHelp}>{candidate.note}</div>
                </li>
              ))}
            </ul>
            <p className={wzHelp}>
              No instruments exist at HEAD — nothing here is purchasable, and no
              price figures are shown.
            </p>
          </div>

          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              data-testid="continue-step"
              onClick={() =>
                router.push(
                  `/tenant-onboard/cart-preview?slug=${encodeURIComponent(slug)}`,
                )
              }
            >
              Continue to Cart Preview
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardAddOnsPage() {
  return (
    <Suspense fallback={null}>
      <AddOnsInner />
    </Suspense>
  );
}
