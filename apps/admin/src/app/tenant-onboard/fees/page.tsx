'use client';

/**
 * Tenant-admin onboard — booking-fee settings (TKT-316e Slice E).
 *
 * Stub-only until TKT-316f: the page fetches nothing, transmits nothing,
 * and persists nothing. The booking-fee policy (feeApplication × feeKind
 * × feeValue) lives in an instance-scoped, feature-local zustand store
 * (ADR-034 D1/D6) that dies with the page. Save is inert by construction —
 * there is no network seam in this slice. TKT-316f wires the live fee
 * config through the frozen client and the PATCH /v1/tenants/{slug}
 * contract; the flip is one focused edit in this file.
 */

import { Suspense } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';

import { FEE_STUB_NOTICE, useFinanceUiStore } from './store';
import {
  wzAlert,
  wzAlertInfo,
  wzBody,
  wzBtn,
  wzBtnGroup,
  wzBtnPrimary,
  wzBtnSecondary,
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
import { usePassportRefresh } from '@/lib/use-passport-refresh';

function FeesInner() {
  usePassportRefresh('fees');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams?.get('slug')?.trim() ?? '';
  const state = useFinanceUiStore();

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Booking fees</h1>
          <p className={wzHeaderSub}>
            Booking-fee policy for {slug ? <code>{slug}</code> : 'your tenant'}{' '}
            — TKT-316e stub; configuration arrives with TKT-316f.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {FEE_STUB_NOTICE}
          </div>

          <div className={wzField}>
            <span className={wzLabel} id="fee-application-label">
              Fee application
            </span>
            <div
              role="radiogroup"
              aria-labelledby="fee-application-label"
              className="flex flex-col gap-2"
            >
              <label className="flex items-start gap-3 text-sm text-slate-800 dark:text-slate-100">
                <input
                  type="radio"
                  name="fee-application"
                  value="commission"
                  checked={state.application === 'commission'}
                  onChange={() => state.setApplication('commission')}
                />
                <span>
                  <strong>Commission</strong> — deducted from your payout (like
                  Stripe app fees)
                </span>
              </label>
              <label className="flex items-start gap-3 text-sm text-slate-800 dark:text-slate-100">
                <input
                  type="radio"
                  name="fee-application"
                  value="surcharge"
                  checked={state.application === 'surcharge'}
                  onChange={() => state.setApplication('surcharge')}
                />
                <span>
                  <strong>Surcharge</strong> — added to the booker&apos;s price
                  on top of the session fee
                </span>
              </label>
            </div>
          </div>

          <div className={wzField}>
            <span className={wzLabel} id="fee-kind-label">
              Fee value kind
            </span>
            <div
              role="radiogroup"
              aria-labelledby="fee-kind-label"
              className="flex flex-col gap-2"
            >
              <label className="flex items-start gap-3 text-sm text-slate-800 dark:text-slate-100">
                <input
                  type="radio"
                  name="fee-kind"
                  value="percent"
                  checked={state.kind === 'percent'}
                  onChange={() => state.setKind('percent')}
                />
                <span>Percentage of the booking deposit</span>
              </label>
              <label className="flex items-start gap-3 text-sm text-slate-800 dark:text-slate-100">
                <input
                  type="radio"
                  name="fee-kind"
                  value="fixed"
                  checked={state.kind === 'fixed'}
                  onChange={() => state.setKind('fixed')}
                />
                <span>Fixed amount in the tenant&apos;s currency</span>
              </label>
            </div>
          </div>

          <div className={wzField}>
            <label className={wzLabel} htmlFor="fee-value">
              Fee value
            </label>
            <input
              id="fee-value"
              className={wzInput}
              type="number"
              min={0}
              max={state.kind === 'percent' ? 100 : 999_999_999.99}
              step={state.kind === 'percent' ? 0.5 : 0.01}
              value={state.value}
              onChange={(e) =>
                state.setValue(
                  e.target.value === '' ? 0 : Number(e.target.value),
                )
              }
            />
            <p className={wzHelp}>
              {state.kind === 'percent'
                ? 'Percentage of the booking deposit; capped at 100.'
                : 'Fixed amount in the tenant’s currency (two decimals).'}
            </p>
          </div>

          <div className={wzField}>
            <div className={wzBtnGroup}>
              <button
                type="button"
                className={`${wzBtn} ${wzBtnPrimary}`}
                disabled
                aria-disabled="true"
                title="TKT-316f wires this to the live fee config — not wired yet."
              >
                Save booking fees (stub)
              </button>
              <button
                type="button"
                className={`${wzBtn} ${wzBtnSecondary}`}
                onClick={state.reset}
              >
                Restore defaults
              </button>
            </div>
            <p className={wzHelp}>{FEE_STUB_NOTICE}</p>
          </div>

          {/* TKT-371 — forward affordance; the stub save above stays untouched. */}
          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              data-testid="continue-step"
              onClick={() =>
                router.push(
                  `/tenant-onboard/market-catalog?slug=${encodeURIComponent(slug)}`,
                )
              }
            >
              Continue to Market catalog
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardFeesPage() {
  return (
    <Suspense fallback={null}>
      <FeesInner />
    </Suspense>
  );
}
