'use client';

/**
 * First-admin credentialing step (TKT-316g, ADR-041 D11/D12).
 *
 * Stubbed SetupIntent + Payment Element flow: no card details are gathered by
 * this page yet, no subscription is created, and nothing reaches Stripe. The
 * backend for(pm_id capture, getOrCreateStripeCustomer, mask-only
 * payment_method_present readout) is wired in TKT-316g — until it lands,
 * the form renders disabled and the page shows the gate notice verbatim.
 * Only the `b1_first_admin` audience reaches this page from /accept/invite.
 */

import { Suspense } from 'react';
import { useSearchParams } from 'next/navigation';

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

const STUB_NOTICE =
  'Payment credentialing stub — no card is collected and nothing is sent anywhere. TKT-316g wires SetupIntent + Payment Element.';

function PaymentInner() {
  const searchParams = useSearchParams();
  const slug = searchParams?.get('slug')?.trim() ?? 'ggwp';

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Add a payment method</h1>
          <p className={wzHeaderSub}>
            Tenant <code>{slug}</code>. Card details attach to a tenant-owned
            Stripe customer (not exposed server-side), and only the mask-only
            presence flag is read back.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {STUB_NOTICE}
          </div>

          <div className={wzField}>
            <label className={wzLabel} htmlFor="payment-name">
              Name on card (stub field — inert)
            </label>
            <input
              id="payment-name"
              className={wzInput}
              type="text"
              placeholder="Ada Lovelace"
              disabled
            />
            <p className={wzHelp}>
              Field is inert in this slice; Stripe Payment Element mounts here
              instead when TKT-316g wires the SetupIntent.
            </p>
          </div>

          <div className={wzField}>
            <label className={wzLabel} htmlFor="payment-email">
              Billing email (stub field — inert)
            </label>
            <input
              id="payment-email"
              className={wzInput}
              type="email"
              placeholder="billing@example.com"
              disabled
            />
            <p className={wzHelp}>
              The tenant inherits this customer record; the card is never billed
              from this page.
            </p>
          </div>

          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              disabled
              aria-disabled
              title="Payment capture is not wired (TKT-316g)."
            >
              Save card (stub)
            </button>
            <p className={wzHelp}>
              Button will become Stripe Payment Element save once ops/core wire
              the SetupIntent + savePaymentMethod ops.
            </p>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardPaymentPage() {
  return (
    <Suspense fallback={null}>
      <PaymentInner />
    </Suspense>
  );
}
