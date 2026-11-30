'use client';

/**
 * Consent receipts — design-only stub (TKT-316d Slice D).
 *
 * Renders the receipt shape and the unimplemented grant/revoke controls so the
 * consent flow is visible end-to-end; nothing here is wired to the consent
 * service. Buttons are disabled; the receipts list is mocked filler.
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

const STUB_NOTICE =
  'Consent stub — grant/revoke is not implemented. The receipt shape is shown with mock entries; revocation timing is unsettled in the corpus.';

const MOCK_RECEIPTS = [
  {
    artifact: 'recording',
    scope: 'single-artifact',
    granted: '2026-11-02 14:31',
    status: 'active',
  },
  {
    artifact: 'transcript',
    scope: 'single-artifact',
    granted: '2026-11-02 14:31',
    status: 'active',
  },
];

function ConsentInner() {
  usePassportRefresh('consent');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams?.get('slug')?.trim() ?? 'ggwp';

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Consent receipts</h1>
          <p className={wzHeaderSub}>
            Artifact-level consent receipts for <code>{slug}</code>. Stub page —
            nothing happens when you press the controls.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {STUB_NOTICE}
          </div>

          <div className={wzField}>
            <span className={wzLabel}>Receipts (mock)</span>
            <ul className="list-disc pl-5 text-sm text-slate-800 dark:text-slate-100">
              {MOCK_RECEIPTS.map((r) => (
                <li key={`${r.artifact}-${r.granted}`} className="mb-2">
                  <strong>{r.artifact}</strong> — {r.scope} · granted{' '}
                  {r.granted} · {r.status}
                  <div className={wzHelp}>
                    No artifact-level receipt is persisted yet.
                  </div>
                </li>
              ))}
            </ul>
          </div>

          <div className={wzField}>
            <span className={wzLabel}>Grant / revoke</span>
            <p className={wzHelp}>
              Revocation is explicitly deferred in the corpus (tenancy-data §8,
              ADR-001); this page renders the shape — nothing is consented
              through this surface until the ruling lands.
            </p>
            <div className="mt-2 flex gap-3">
              <button type="button" className={wzBtn} disabled aria-disabled>
                Grant consent (stub)
              </button>
              <button type="button" className={wzBtn} disabled aria-disabled>
                Revoke consent (stub)
              </button>
            </div>
            <p className={wzHelp}>
              Buttons are disabled: this page promises no behavior.
            </p>
          </div>

          {/* TKT-371 — forward affordance; disabled controls above stay untouched. */}
          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              data-testid="continue-step"
              onClick={() =>
                router.push(
                  `/tenant-onboard/settings?slug=${encodeURIComponent(slug)}`,
                )
              }
            >
              Continue to Settings
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardConsentPage() {
  return (
    <Suspense fallback={null}>
      <ConsentInner />
    </Suspense>
  );
}
