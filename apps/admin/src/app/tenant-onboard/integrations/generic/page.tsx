'use client';

/**
 * Tenant-admin onboard generic integration (TKT-316b Slice B).
 * Pattern examples only (email/SMTP and analytics): no provider is decided
 * for this slot, no provider is selected, nothing is stored or sent. Every
 * undecided item carries a visible VERIFY marker.
 */

import { useState } from 'react';
import {
  wzAlert,
  wzAlertInfo,
  wzBody,
  wzBtn,
  wzBtnGroup,
  wzBtnGroupBtn,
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

const STUB_NOTICE =
  'Not connected — backend wiring is out of scope for this slice (TKT-316b)';

export default function TenantOnboardGenericPage() {
  usePassportRefresh('integrations');
  const [notice, setNotice] = useState(STUB_NOTICE);

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Generic integration — pattern</h1>
          <p className={wzHeaderSub}>
            The reusable pattern for future integrations. No provider is
            selected; nothing is stored.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {notice}.
          </div>

          <div className={wzField}>
            <span className={wzLabel}>Pattern slot</span>
            <p className="text-sm text-slate-800 dark:text-slate-200">
              This page shows the shape every future integration follows.
            </p>
            <p className={wzHelp}>
              VERIFY: no provider is decided for this slot in the corpus — do
              not treat the example fields below as a provider selection.
            </p>
          </div>

          <section className={wzField} aria-label="Pattern example email SMTP">
            <h2 className={wzLabel}>Example A — Email / SMTP (pattern)</h2>
            <div className={wzField}>
              <label className={wzLabel} htmlFor="generic-smtp-host">
                Endpoint / host
              </label>
              <input
                id="generic-smtp-host"
                className={wzInput}
                type="text"
                readOnly
                aria-readonly="true"
                value="smtp.example.invalid"
              />
              <p className={wzHelp}>
                Example only (pattern). VERIFY: real host chosen at connect time
                per tenant.
              </p>
            </div>
            <div className={wzField}>
              <label className={wzLabel} htmlFor="generic-smtp-credential">
                API key / credential
              </label>
              <input
                id="generic-smtp-credential"
                className={wzInput}
                type="password"
                autoComplete="off"
                readOnly
                aria-readonly="true"
                value="••••••••••••"
              />
              <p className={wzHelp}>
                Masked, never plaintext — same rule as Stripe keys.
              </p>
            </div>
            <div className={wzField}>
              <label className={wzLabel} htmlFor="generic-smtp-callback">
                Callback / webhook URL
              </label>
              <input
                id="generic-smtp-callback"
                className={wzInput}
                type="text"
                readOnly
                aria-readonly="true"
                value="https://tenant.example.invalid/webhooks/generic"
              />
              <p className={wzHelp}>
                VERIFY: per-tenant callback path is undecided; the Stripe
                pattern (signature verification + dedup before any state change)
                is the reference, nothing more.
              </p>
            </div>
          </section>

          <section className={wzField} aria-label="Pattern example analytics">
            <h2 className={wzLabel}>Example B — Analytics (pattern)</h2>
            <ul className="m-0 list-none p-0 text-sm text-slate-800 dark:text-slate-200">
              <li className="py-1.5">
                Provider — VERIFY: not decided; no selection is made on this
                page.
              </li>
              <li className="py-1.5">
                Consent model — VERIFY: undecided; no analytics is enabled.
              </li>
              <li className="py-1.5">
                Data-export surface — VERIFY: undecided; nothing is collected or
                exported.
              </li>
            </ul>
            <p className={wzHelp}>
              Second instance of the same pattern. VERIFY: nothing here
              authorises shipping an analytics integration.
            </p>
          </section>

          <div className={wzField}>
            <span className={wzLabel}>Status &amp; actions</span>
            <p className={wzHelp}>
              Status: not connected (static mock state — stub). No provider is
              selected; nothing is stored.
            </p>
            <div className={wzBtnGroup}>
              <button
                type="button"
                className={`${wzBtn} ${wzBtnPrimary} ${wzBtnGroupBtn}`}
                onClick={() => setNotice(STUB_NOTICE)}
              >
                Connect (pattern)
              </button>
              <button
                type="button"
                className={`${wzBtn} ${wzBtnSecondary} ${wzBtnGroupBtn}`}
                onClick={() => setNotice(STUB_NOTICE)}
              >
                Disconnect
              </button>
              <button
                type="button"
                className={`${wzBtn} ${wzBtnSecondary} ${wzBtnGroupBtn}`}
                onClick={() => setNotice(STUB_NOTICE)}
              >
                Send test event
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
