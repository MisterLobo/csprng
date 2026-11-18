'use client';

/**
 * Tenant-admin public-directory opt-in (TKT-316c Slice C).
 *
 * Configuration-only stub: no backend is wired for this page, no public
 * directory surface exists yet, and no tenant listing is ever implied by
 * onboarding completion. The opt-in control is present in its honest OFF
 * state; flipping it only changes component state. Everything shown as a
 * “current value” is pre-configured platform content, not a tenant claim.
 */

import { Suspense, useState } from 'react';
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
  'Not persisted — backend for this page does not exist yet (TKT-316c).';

const PRECONFIGURED_PUBLIC_BUT_INERT =
  'Pre-configured platform listing row — present here to show the shape; nothing toggles real visibility (no backend for this page).';

/**
 * Opt-in switch. `checked` is the caller-supplied INITIAL value (false —
 * the directory default is off); after the first render the control runs
 * on component state, so a flip is acknowledged with the stub notice and
 * discards nothing a backend may later read. Default off on first render
 * is a hard rule (TKT-316c).
 */
function DirectoryOptInSwitch({
  checked: initialChecked = false,
  describedBy,
}: {
  checked?: boolean;
  describedBy?: string;
}) {
  const [on, setOn] = useState(initialChecked);
  const [changed, setChanged] = useState(false);

  return (
    <div>
      <input
        id="directory-optin"
        type="checkbox"
        role="switch"
        checked={on}
        aria-describedby={describedBy}
        onChange={(event) => {
          setOn(event.target.checked);
          setChanged(true);
        }}
      />
      {changed ? <p className={wzHelp}>{STUB_NOTICE}</p> : null}
    </div>
  );
}

function PublicDirectoryInner() {
  usePassportRefresh('public-directory');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams?.get('slug')?.trim() ?? 'ggwp';

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Public directory</h1>
          <p className={wzHeaderSub}>
            Listing visibility for <code>{slug}</code> — off by default. No
            backend is wired for this page; no listing happens until backing
            scaffolding lands.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {STUB_NOTICE}
          </div>

          <div className={wzField}>
            <label className={wzLabel} htmlFor="directory-optin">
              Opt in to the public directory
            </label>
            <span className="flex items-center gap-3">
              <DirectoryOptInSwitch
                checked={false}
                describedBy="directory-optin-help"
              />
              <span className="text-sm text-slate-700 dark:text-slate-200">
                Off — private (default)
              </span>
            </span>
            <p className={wzHelp} id="directory-optin-help">
              Listing is never implied by onboarding completion; opting in is a
              tenant decision. Nothing else on this page persists. Visibility
              semantics are VERIFY — undecided in the corpus.
            </p>
          </div>

          <div className={wzField}>
            <span className={wzLabel}>Pre-consent public data</span>
            <p className={wzHelp}>
              What the directory surfaces when opted in (aggregate data only; no
              PII until mutual consent / confirmed booking):
            </p>
            <ul className="list-disc pl-5 text-sm text-slate-700 dark:text-slate-200">
              <li>aggregate review score and rating count</li>
              <li>
                availability band ("wide availability" — no tax or scheduling
                promises)
              </li>
              <li>blind-indexed industry vertical</li>
            </ul>
            <p className={wzHelp}>{PRECONFIGURED_PUBLIC_BUT_INERT}</p>
          </div>

          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary} cursor-not-allowed`}
              disabled
              aria-disabled
              title="Nothing to save; no backend wired yet."
            >
              Save listing choice (stub)
            </button>
            <p className={wzHelp}>
              Save is inert — the directory opt-in record ships with the
              follow-up scaffolding backing TKT-316c. Blind-index rendering and
              consent mechanics are VERIFY — undecided in the corpus.
            </p>
          </div>

          {/* TKT-371 — forward affordance; the inert stub save above stays untouched. */}
          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              data-testid="continue-step"
              onClick={() =>
                router.push(
                  `/tenant-onboard/integrations?slug=${encodeURIComponent(slug)}`,
                )
              }
            >
              Continue to Integrations
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardPublicDirectoryPage() {
  return (
    <Suspense fallback={null}>
      <PublicDirectoryInner />
    </Suspense>
  );
}
