'use client';

/**
 * Tenant-admin onboard — booking-fee settings (TKT-316e shell, TKT-316f live).
 *
 * The booking-fee policy (feeApplication × feeKind × feeValue) lives in an
 * instance-scoped, feature-local zustand store (ADR-034 D1/D6). On mount the
 * page GETs the persisted trio from the tenant record and hydrates the store;
 * Save PATCHes the three canonical fields as integer minor units (ADR-012f)
 * through the frozen client. A refusal, a missing/unsafe value, or an absent
 * backend is a visible generic error — success is never fabricated. The
 * TKT-371 forward affordance is unchanged.
 */

import { Suspense, useCallback, useEffect, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';

import {
  fromFeeMinorUnits,
  isFeeApplication,
  isFeeKind,
  toFeeMinorUnits,
  useFinanceUiStore,
} from './store';
import { tenantJourneyApi } from '@/lib/tenant-journey/api';
import { handleTenantJourneyError } from '@/lib/session-error';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzAlertSuccess,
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

const GENERIC_LOAD_FAILURE =
  'Booking fees could not be loaded right now. Please try again, or resume this step later.';
const GENERIC_SAVE_FAILURE =
  'We could not save your booking fees right now. Nothing was changed — please try again.';
const MISSING_SLUG =
  'Missing tenant slug. Open this page from provisioning status or the tenant settings page.';
const LOADING_NOTICE = 'Loading booking fees…';
const SAVING_NOTICE = 'Saving booking fees…';
const SAVED_NOTICE = 'Booking fees saved.';

type Notice = { kind: 'info' | 'error' | 'success'; text: string } | null;

function FeesInner() {
  usePassportRefresh('fees');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams?.get('slug')?.trim() ?? '';
  const state = useFinanceUiStore();
  const [notice, setNotice] = useState<Notice>(null);
  const [saving, setSaving] = useState(false);

  // Store actions are stable across state changes (vanilla zustand set merges
  // without replacing the action functions), so this does not re-run the load
  // effect after hydration.
  const hydrate = state.hydrate;

  const load = useCallback(async () => {
    if (!slug) {
      setNotice({ kind: 'error', text: MISSING_SLUG });
      return;
    }
    setNotice({ kind: 'info', text: LOADING_NOTICE });
    let detail;
    try {
      detail = await tenantJourneyApi.getTenant(slug);
    } catch (err) {
      const handled = handleTenantJourneyError(err, router);
      if (handled.outcome === 'redirect') return;
      setNotice({ kind: 'error', text: GENERIC_LOAD_FAILURE });
      return;
    }
    // Fail closed: the persisted trio must be present and well-formed.
    if (
      detail.fee_application === undefined ||
      detail.fee_kind === undefined ||
      detail.fee_value === undefined ||
      !isFeeApplication(detail.fee_application) ||
      !isFeeKind(detail.fee_kind)
    ) {
      setNotice({ kind: 'error', text: GENERIC_LOAD_FAILURE });
      return;
    }
    let value: number;
    try {
      value = fromFeeMinorUnits(detail.fee_value, detail.fee_kind);
    } catch {
      setNotice({ kind: 'error', text: GENERIC_LOAD_FAILURE });
      return;
    }
    hydrate({
      application: detail.fee_application,
      kind: detail.fee_kind,
      value,
    });
    setNotice(null);
  }, [slug, router, hydrate]);

  useEffect(() => {
    void load();
  }, [load]);

  async function onSave() {
    if (saving) return;
    setSaving(true);
    setNotice({ kind: 'info', text: SAVING_NOTICE });
    const s = state;
    let feeValue: number;
    try {
      feeValue = toFeeMinorUnits(s.value, s.kind);
    } catch {
      setNotice({ kind: 'error', text: GENERIC_SAVE_FAILURE });
      setSaving(false);
      return;
    }
    try {
      await tenantJourneyApi.patchTenant(slug, {
        fee_application: s.application,
        fee_kind: s.kind,
        fee_value: feeValue,
      });
      setNotice({ kind: 'success', text: SAVED_NOTICE });
    } catch (err) {
      const handled = handleTenantJourneyError(err, router);
      if (handled.outcome === 'redirect') return;
      // Generic only — never echo the server's error text back as an oracle.
      setNotice({ kind: 'error', text: GENERIC_SAVE_FAILURE });
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Booking fees</h1>
          <p className={wzHeaderSub}>
            Booking-fee policy for {slug ? <code>{slug}</code> : 'your tenant'}{' '}
            — changes are saved to your tenant when you click Save.
          </p>
        </div>
        <div className={wzBody}>
          {notice ? (
            <div
              className={`${wzAlert} ${
                notice.kind === 'error'
                  ? wzAlertError
                  : notice.kind === 'success'
                    ? wzAlertSuccess
                    : wzAlertInfo
              }`}
              role="status"
            >
              {notice.text}
            </div>
          ) : null}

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
                onClick={() => {
                  void onSave();
                }}
              >
                Save booking fees
              </button>
              <button
                type="button"
                className={`${wzBtn} ${wzBtnSecondary}`}
                onClick={state.reset}
              >
                Restore defaults
              </button>
            </div>
          </div>

          {/* TKT-371 — forward affordance; kept unchanged by the TKT-316f flip. */}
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
