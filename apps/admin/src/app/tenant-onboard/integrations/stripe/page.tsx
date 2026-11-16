'use client';

/**
 * Tenant-admin onboard Stripe integration (TKT-316b Slice B).
 * Config UI only: secrets are masked and never leave component state;
 * no backend is wired in this slice and no button performs a network
 * call. Stripe is the only adopted payment provider (ADR-008); live
 * mode/provider cutover belongs to TKT-156c, not this page.
 */

import { useRef, useState } from 'react';
import { useStore } from 'zustand';

import { createStripeUiStore } from '@/lib/stores/integrations-stripe';

import { opsBase } from '@/lib/tenant-journey/api';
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

const STUB_NOTICE =
  'Not connected — backend wiring is out of scope for this slice (TKT-316b)';

/**
 * Masked secret input. The JSX attribute stays a literal `type="password"`;
 * the reveal toggle flips the DOM input's type (and only that) imperatively.
 * Any re-render of this subtree would re-apply the JSX attribute, so toggle
 * feedback (button label, aria-pressed) is updated imperatively too — the
 * value never leaves component state and nothing is logged or sent.
 */
function MaskedSecret({
  id,
  label,
  value,
  help,
}: {
  id: string;
  label: string;
  value: string;
  help: string;
}) {
  const inputRef = useRef<HTMLInputElement>(null);
  return (
    <div className={wzField}>
      <label className={wzLabel} htmlFor={id}>
        {label}
      </label>
      <div className="flex gap-2">
        <input
          ref={inputRef}
          id={id}
          className={wzInput}
          type="password"
          autoComplete="off"
          readOnly
          value={value}
        />
        <button
          type="button"
          className={`${wzBtnSecondary} min-h-[44px] cursor-pointer rounded-btn border-0 px-4 text-sm font-semibold`}
          aria-pressed="false"
          onClick={(event) => {
            const input = inputRef.current;
            if (!input) return;
            const show = input.type === 'password';
            input.type = show ? 'text' : 'password';
            event.currentTarget.textContent = show ? 'Hide' : 'Reveal';
            event.currentTarget.setAttribute('aria-pressed', String(show));
          }}
        >
          Reveal
        </button>
      </div>
      <p className={wzHelp}>{help}</p>
    </div>
  );
}

export default function TenantOnboardStripePage() {
  const [notice, setNotice] = useState(STUB_NOTICE);
  // Bounded ephemeral UI state (ADR-034 D1): instance-scoped store — the
  // payout/settlement selectors die with the component and carry no
  // server value; the masked-secret reveal toggles stay DOM-imperative
  // (React 19 re-applies constant JSX `type` attributes on re-render).
  const storeRef = useRef(createStripeUiStore());
  const s_ = useStore(storeRef.current, (st) => st);
  const payout = s_.payout;
  const settlement = s_.settlement;
  const setPayout = s_.setPayout;
  const setSettlement = s_.setSettlement;

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Stripe — payments</h1>
          <p className={wzHeaderSub}>
            Config UI only. Mode is test and pre-configured (not editable);
            every secret below is masked.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {notice}.
          </div>

          <div className={wzField}>
            <label className={wzLabel} htmlFor="stripe-mode">
              Mode
            </label>
            <input
              id="stripe-mode"
              className={wzInput}
              type="text"
              readOnly
              autoComplete="off"
              aria-readonly="true"
              value="Test (testmode) — pre-configured by the platform"
            />
            <p className={wzHelp}>
              Not editable here. Live mode requires the TKT-156c cutover, not
              this page.
            </p>
          </div>

          <MaskedSecret
            id="stripe-connected-account"
            label="Connected account"
            value="acct_••••••••••••acme"
            help="Stripe Connected account id, masked. Supplied at connect time; never rendered in full."
          />
          <MaskedSecret
            id="stripe-publishable-key"
            label="Publishable key"
            value="pk_test_••••••••••••"
            help="Masked; never rendered in full. Key-provisioning surface is undecided — this page shows masked state only."
          />
          <MaskedSecret
            id="stripe-secret-key"
            label="Secret key"
            value="sk_test_••••••••••••"
            help="Masked. At cutover, live keys rotate into the platform secret store (TKT-156c) — never plaintext here."
          />

          <div className={wzField}>
            <label className={wzLabel} htmlFor="stripe-webhook-endpoint">
              Webhook endpoint
            </label>
            <input
              id="stripe-webhook-endpoint"
              className={wzInput}
              type="text"
              readOnly
              autoComplete="off"
              aria-readonly="true"
              value={`${opsBase()}/v1/stripe/webhook`}
            />
            <p className={wzHelp}>
              Display-only. Signature-verified webhook with persistent event.id
              dedup (verify → dedup → assert → transition). Path reserved by
              TKT-156b; not verified or configured from this page.
            </p>
          </div>

          <MaskedSecret
            id="stripe-signing-secret"
            label="Webhook signing secret"
            value="whsec_••••••••••••"
            help="Masked; enables timestamp-tolerance signature verification."
          />

          {/* TKT-371 — inert restricted-key block + authorized-scope
              checkboxes (ADR-041f D6 + ADR-041g reviewed 2026-11-16), in
              the pinned order. Nothing here collects, transmits or
              saves anything. */}
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            Restricted key arrives with the ADR-041f/41g build lanes — deferred
            2026-11-16 by user ruling. Nothing on this page collects, transmits
            or saves anything.
          </div>

          <div className={wzField} data-testid="restricted-key-block">
            <label className={wzLabel} htmlFor="stripe-restricted-key">
              Restricted key — Stripe restricted access key
            </label>
            <input
              id="stripe-restricted-key"
              className={wzInput}
              type="password"
              autoComplete="off"
              disabled
              readOnly
              value="rk_test_••••••••••••"
            />
            <p className={wzHelp}>
              Inert placeholder — the restricted key arrives with the
              ADR-041f/41g build lanes.
            </p>
          </div>

          <div className={wzField} data-testid="authorized-scope-checkboxes">
            <span className={wzLabel}>Authorized scopes (inert)</span>
            <div className="mt-2 flex flex-col gap-2">
              <label
                className="flex items-start gap-2 text-sm text-slate-800 dark:text-slate-100"
                htmlFor="scope-identity"
              >
                <input
                  id="scope-identity"
                  type="checkbox"
                  disabled
                  aria-disabled="true"
                />
                <span>
                  I authorize CSPRNG to perform Identity checks on behalf of
                  this account
                </span>
              </label>
              <label
                className="flex items-start gap-2 text-sm text-slate-800 dark:text-slate-100"
                htmlFor="scope-catalogue-artefacts"
              >
                <input
                  id="scope-catalogue-artefacts"
                  type="checkbox"
                  disabled
                  aria-disabled="true"
                />
                <span>
                  I authorize CSPRNG to create and manage catalogue artefacts in
                  Stripe on behalf of this account
                </span>
              </label>
            </div>
            <p className={wzHelp}>
              Inert placeholders — they gate nothing and commit nothing. Scope
              set pinned by ADR-041f D6 (restricted-key operation-kind
              allowlist) and ADR-041g `reviewed` 2026-11-16 (the platform never
              runs Identity; yes/no verdict tag only).
            </p>
          </div>

          <div className={wzField}>
            <span className={wzLabel}>Deposit &amp; capture</span>
            <div className={`${wzAlert} ${wzAlertInfo}`} role="note">
              Deposit is captured manually (PaymentIntent capture_method:
              manual) per ADR-008 — PENDING → HELD on charge.succeeded; HELD →
              CONFIRMED within the confirmation window, else full refund.
            </div>
          </div>

          <div className={wzField}>
            <label className={wzLabel} htmlFor="stripe-payout">
              Payout
            </label>
            <select
              id="stripe-payout"
              className={wzInput}
              value={payout}
              onChange={(event) =>
                setPayout(event.target.value as typeof payout)
              }
            >
              <option value="transfer">
                Transfer/Payout to connected account
              </option>
              <option value="platform-balance">
                Platform-balance settlement
              </option>
            </select>
            <p className={wzHelp}>
              Payouts via Transfer/Payout; disputes hold payout. Values are kept
              in this session only.
            </p>
          </div>
          <div className={wzField}>
            <label className={wzLabel} htmlFor="stripe-settlement">
              Settlement
            </label>
            <select
              id="stripe-settlement"
              className={wzInput}
              value={settlement}
              onChange={(event) =>
                setSettlement(event.target.value as typeof settlement)
              }
            >
              <option value="connected-account">
                Settle to connected account (default)
              </option>
              <option value="platform">Platform-balance settlement</option>
            </select>
            <p className={wzHelp}>
              Settlement beyond the Transfer/Payout default is undecided —
              nothing is persisted or sent from this page.
            </p>
          </div>

          <div className={wzField}>
            <span className={wzLabel}>Status &amp; actions</span>
            <p className={wzHelp}>
              Status: not connected (static mock state — stub).
            </p>
            <div className={wzBtnGroup}>
              <button
                type="button"
                className={`${wzBtn} ${wzBtnPrimary} ${wzBtnGroupBtn}`}
                onClick={() => setNotice(STUB_NOTICE)}
              >
                Connect Stripe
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
                Send test webhook
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
