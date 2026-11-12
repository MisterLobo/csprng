'use client';

/**
 * Tenant-admin booking-fee configuration (TKT-316e Slice E).
 *
 * Stub-only: nothing renders from a real backend or persists anywhere. The
 * frozen tenant-journey client gains its fee fields in TKT-316f; until that
 * lands this page is a bounded, instance-scoped configuration surface with a
 * persistent notice that names the wire ticket. Values are ephemeral UI state
 * (ADR-034 D1) — the page fetches nothing, transmits nothing, and is not a
 * contract of any kind.
 */

import { Suspense, useState } from 'react';
import { useSearchParams } from 'next/navigation';
import { useStore } from 'zustand';

import { createFeesUiStore } from '@/lib/stores/fees';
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
  wzInput,
  wzLabel,
  wzPage,
  wzHelp,
} from '@/app/onboarding/wizard-ui';

const PLACEHOLDER_NOTICE =
  'Booking-fee stub — not persisted. TKT-316f wires this to the live fee config.';

function FeesInner() {
  const searchParams = useSearchParams();
  const slug = searchParams?.get('slug')?.trim() ?? 'ggwp';
  const [store] = useState(() => createFeesUiStore());
  const state = useStore(store, (s) => s);

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Booking fees</h1>
          <p className={wzHeaderSub}>
            Booking-fee policy for <code>{slug}</code>. Nothing on this page is
            persisted; configuration arrives withTKT-316f.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {PLACEHOLDER_NOTICE}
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
                  checked={state.application === 'commission'}
                  onChange={() => state.setApplication('commission')}
                />
                <span>
                  <strong>Commission</strong> — deducted from the tenant payout
                  (Stripe Connect application-fee class).
                </span>
              </label>
              <label className="flex items-start gap-3 text-sm text-slate-800 dark:text-slate-100">
                <input
                  type="radio"
                  name="fee-application"
                  checked={state.application === 'surcharge'}
                  onChange={() => state.setApplication('surcharge')}
                />
                <span>
                  <strong>Surcharge</strong> — added on top of the session
                  price, paid by the booker.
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
              className="flex gap-4"
            >
              <label className="flex items-center gap-2 text-sm text-slate-800 dark:text-slate-100">
                <input
                  type="radio"
                  name="fee-kind"
                  checked={state.kind === 'percent'}
                  onChange={() => state.setKind('percent')}
                />
                Percent of deposit
              </label>
              <label className="flex items-center gap-2 text-sm text-slate-800 dark:text-slate-100">
                <input
                  type="radio"
                  name="fee-kind"
                  checked={state.kind === 'fixed'}
                  onChange={() => state.setKind('fixed')}
                />
                Fixed amount (tenant currency)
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
              step={state.kind === 'percent' ? 0.5 : 0.01}
              value={state.value}
              onChange={(e) => state.setValue(Number(e.target.value))}
            />
            <p className={wzHelp}>
              {state.kind === 'percent'
                ? 'Percentage of the booking deposit; capped at 100.'
                : 'Fixed amount in the tenant’s currency (two decimals).'}
            </p>
          </div>

          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              disabled
              aria-disabled
              title="Fee persistence is not wired yet (TKT-316f)."
            >
              Save booking fees (stub)
            </button>
            <p className={wzHelp}>
              Save is inert until the freeze on this surface relaxes in
              TKT-316f. Nothing you set here survives a reload.
            </p>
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
