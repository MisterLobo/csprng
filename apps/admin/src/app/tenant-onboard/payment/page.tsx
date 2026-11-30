'use client';

/**
 * First-admin payment gate (TKT-316g, re-cut 2026-11-15; ADR-041 D9/D11/D12,
 * ADR-012a D6). The tenant onboarding cannot start until money resolves, so
 * this is the one page in the family with a true back-end mutation.
 *
 * Window (three gates — page edge here, ops edge, core RPCs): this surface
 * renders only while the tenant org phase is incomplete — the tenant record's
 * `status` is the stage signal HEAD pages already snapshot via `getTenant`
 * (ADR-004a D3 — masked `status` is the stage signal; ADR-041 D9). Out of
 * that window the page redirects to /settings/tenant and renders no payment
 * chrome. The role half of the window is enforced at the ops edge and the
 * core RPCs (fail-closed); this surface never mints or reads a role/claim
 * hint of any shape, never a label, never a query-param parameter.
 *
 * Flow on save (one caller, one stable idempotency key per save intent,
 * minted at intent creation and threaded through every call of the attempt —
 * never per click, never per retry):
 *   1. browser confirms the SetupIntent via the in-page Payment Element
 *      (`redirect: 'if_required'` — no hosted checkout, never redirect:'always');
 *   2. on confirm, `POST …/payment/save-method` with the pm reference;
 *   3. on the backend save acknowledgement, immediately
 *      `PATCH /v1/tenants/{slug}` (`patchTenant(slug, { plan })`) as the
 *      activation confirm, with the plan cell read back from the tenant
 *      record — never client-supplied;
 *   4. PATCH success → /tenant-onboard/organization?slug=<encoded>.
 *      PATCH refusal (any 4xx/503) → visible generic failure, journey not
 *      advanced, page remains resumable, success never fabricated.
 *
 * No PAN ever reaches this code: the Payment Element owns the PAN boundary.
 * Neither `client_secret` nor the pm reference is logged anywhere in this
 * lane. `payment_method_present` is the only projection read back.
 */

import {
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import {
  Elements,
  PaymentElement,
  useElements,
  useStripe,
} from '@stripe/react-stripe-js';
import { loadStripe } from '@stripe/stripe-js';
import { useStore } from 'zustand';
import { tenantJourneyApi, type TenantDetail } from '@/lib/tenant-journey/api';
import { handleTenantJourneyError } from '@/lib/session-error';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzAlertSuccess,
  wzBody,
  wzBtn,
  wzBtnPrimary,
  wzBtnSecondary,
  wzContainer,
  wzField,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzHelp,
  wzPage,
} from '@/app/onboarding/wizard-ui';
import { createPaymentUiStore } from './store';
import { usePassportRefresh } from '@/lib/use-passport-refresh';

/** Stage window at the page edge — the tenant record's masked status cell. */
const IN_WINDOW_STAGES: ReadonlySet<string> = new Set([
  'wizard_in_progress',
  'provisioning',
  'active',
  'pending_accept',
  'waiting_for_payment',
]);

const GENERIC_LOAD_FAILURE =
  'Card entry is not available right now. Please try again, or resume this step later.';
const GENERIC_CARD_FAILURE =
  'Your card could not be confirmed. Check the details and try again — nothing was charged.';
const GENERIC_SAVE_FAILURE =
  'We could not save your card right now. Nothing was confirmed — please try again, or resume this step later.';
const GENERIC_CONFIRM_FAILURE =
  'We could not confirm your plan right now. Your card details were received, but the plan is not confirmed yet. Please try again — or resume this step later.';

function mintIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) {
    return crypto.randomUUID();
  }
  return `${Date.now()}-${Math.floor(Math.random() * 1e9)}`;
}

/** Mask-only extraction of the pm reference from a confirmed SetupIntent. */
function paymentMethodRef(
  setupIntent:
    | { payment_method?: string | { id?: string } | null }
    | null
    | undefined,
): string | null {
  const pm = setupIntent?.payment_method;
  if (!pm) return null;
  const id = typeof pm === 'string' ? pm : pm.id;
  if (typeof id === 'string' && id.startsWith('pm_')) return id;
  return null;
}

/**
 * Already-confirmed class: a re-confirm of a succeeded SetupIntent resolves
 * `{ error: { code: 'setup_intent_unexpected_state', setup_intent: { status:
 * 'succeeded', payment_method } } }`. Recognized ONLY when every pinned class
 * member is present; anything else stays the HEAD refusal, fail-closed.
 */
function idempotentSuccess(
  error:
    | {
        code?: string;
        setup_intent?: {
          status?: string;
          payment_method?: string | { id?: string } | null;
        } | null;
      }
    | null
    | undefined,
): string | null {
  if (!error) return null;
  if (error.code !== 'setup_intent_unexpected_state') return null;
  const echo = error.setup_intent;
  if (!echo || echo.status !== 'succeeded') return null;
  return paymentMethodRef(echo);
}

interface SaveFormProps {
  slug: string;
  tenant: TenantDetail;
  saveKey: string;
  clientSecret: string;
  router: { push(href: string): void };
  onSaved: () => void;
  onPresent: (present: boolean) => void;
  onError: (message: string) => void;
}

function SaveForm({
  slug,
  tenant,
  saveKey,
  clientSecret,
  router,
  onSaved,
  onPresent,
  onError,
}: SaveFormProps) {
  const stripe = useStripe();
  const elements = useElements();
  const [saving, setSaving] = useState(false);

  async function onSave(event: React.SyntheticEvent) {
    event.preventDefault();
    if (!stripe || !elements || saving) return;
    setSaving(true);
    onError('');
    // (i-b) Validate the element state — fail-closed on error.
    const { error: submitError } = await elements.submit();
    if (submitError) {
      onError(GENERIC_CARD_FAILURE);
      setSaving(false);
      return;
    }
    // (i-c) Mint a ConfirmationToken to confirm with server-side semantics.
    const { confirmationToken, error: tokenError } =
      await stripe.createConfirmationToken({ elements });
    if (tokenError || !confirmationToken) {
      onError(GENERIC_CARD_FAILURE);
      setSaving(false);
      return;
    }
    // (i-d) PRE-confirm Customer-details seam (ADR-027b D15/D16, Deferred
    // row 7): update the founder-minted Customer with the billing name +
    // email from the LIVE token BEFORE confirmSetup consumes the single-
    // use token. Client-side confirmSetup stays authoritative for 3DS.
    // The token ref is opaque (not PII) and is never logged or echoed.
    try {
      await tenantJourneyApi.updateCustomerDetails(slug, confirmationToken.id, {
        idempotencyKey: saveKey,
      });
    } catch (err) {
      const handled = handleTenantJourneyError(err, router);
      if (handled.outcome === 'redirect') return;
      onError(GENERIC_SAVE_FAILURE);
      setSaving(false);
      return;
    }
    // (ii) Confirm the SetupIntent in-page — never redirect:'always'.
    // The confirm carries the token, not the Elements instance (mutually
    // exclusive); return_url is pinned to this page's own hand-off.
    const { setupIntent, error } = await stripe.confirmSetup({
      clientSecret,
      confirmParams: {
        confirmation_token: confirmationToken.id,
        return_url: `${window.location.origin}/tenant-onboard/organization?slug=${encodeURIComponent(slug)}`,
      },
      redirect: 'if_required',
    });
    // Already-confirmed class completes the chain; anything else is the
    // HEAD refusal, fail-closed.
    const pm = error ? idempotentSuccess(error) : paymentMethodRef(setupIntent);
    if (!pm) {
      onError(GENERIC_CARD_FAILURE);
      setSaving(false);
      return;
    }
    // (iii) Persist the pm reference (mask-only thereafter).
    try {
      await tenantJourneyApi.savePaymentMethod(slug, pm, {
        idempotencyKey: saveKey,
      });
      onPresent(true);
    } catch (err) {
      const handled = handleTenantJourneyError(err, router);
      if (handled.outcome === 'redirect') return;
      onError(GENERIC_SAVE_FAILURE);
      setSaving(false);
      return;
    }
    // (iv) Activation confirm — immediately after the save path returns.
    // Seam refusal: visible failure, no advance, journey stays resumable.
    try {
      await tenantJourneyApi.patchTenant(
        slug,
        { plan: tenant.plan },
        { idempotencyKey: saveKey },
      );
    } catch (err) {
      const handled = handleTenantJourneyError(err, router);
      if (handled.outcome === 'redirect') return;
      onError(GENERIC_CONFIRM_FAILURE);
      setSaving(false);
      return;
    }
    onSaved();
    router.push(
      `/tenant-onboard/organization?slug=${encodeURIComponent(slug)}`,
    );
  }

  return (
    <form
      onSubmit={(event) => {
        void onSave(event);
      }}
    >
      <div className={wzField}>
        {/* Pinned mount target: the Payment Element renders inside this div. */}
        <div id="card-element" data-testid="payment-element">
          <PaymentElement options={{ layout: 'tabs' }} />
        </div>
      </div>
      <p className={wzHelp}>
        Card details attach to your tenant&rsquo;s billing profile through
        Stripe. Your card details never touch our servers, and the first charge
        runs against the plan your administrator already pinned.
      </p>
      <button
        type="submit"
        className={`${wzBtn} ${wzBtnPrimary}`}
        disabled={!stripe || !elements || saving}
      >
        {saving ? 'Processing…' : 'Save card and start your plan'}
      </button>
    </form>
  );
}

function PaymentInner() {
  usePassportRefresh('payment');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams?.get('slug')?.trim() ?? '';

  // Instance-scoped store for the mask-only projection (ADR-034 D1).
  const [store] = useState(() => createPaymentUiStore());
  const paymentMethodPresent = useStore(
    store,
    (state) => state.paymentMethodPresent,
  );

  const [tenant, setTenant] = useState<TenantDetail | null>(null);
  const [clientSecret, setClientSecret] = useState<string | null>(null);
  const [phase, setPhase] = useState<
    'loading' | 'ready' | 'done' | 'error' | 'out-of-window'
  >('loading');
  const [error, setError] = useState<string | null>(null);
  // One stable idempotency key per save intent, minted at intent creation.
  const saveKeyRef = useRef<string | null>(null);

  const publishableKey =
    typeof process !== 'undefined'
      ? process.env.NEXT_PUBLIC_STRIPE_PUBLISHABLE_KEY
      : undefined;
  const stripePromise = useMemo(
    () =>
      publishableKey && publishableKey.trim().length > 0
        ? loadStripe(publishableKey)
        : null,
    [publishableKey],
  );

  const load = useCallback(async () => {
    if (!slug) {
      setError(
        'Missing tenant slug. Open this page from provisioning status or the tenant settings page.',
      );
      setPhase('error');
      return;
    }
    setPhase('loading');
    setError(null);
    try {
      const detail = await tenantJourneyApi.getTenant(slug);
      if (!IN_WINDOW_STAGES.has(detail.status)) {
        setPhase('out-of-window');
        router.push(`/settings/tenant?slug=${encodeURIComponent(slug)}`);
        return;
      }
      // Journey mount gate: a tenant with an ACTIVE (paid) subscription skips
      // the payment step — replace, never push, no mint, no card chrome.
      // Presence alone is NOT the paid discriminant: the ADR-027b SaaS shell
      // mints an unactivated subscription (default_incomplete) with an unpaid
      // first invoice, so subscription_present is true while payment is still
      // owed. The wire carries no subscription status; the tenant's
      // `waiting_for_payment` status is the client-available signal that the
      // shell still needs to be paid, so such a tenant keeps the Elements
      // form. A payment method on file without a subscription is the
      // attach/swap recovery path.
      if (
        detail.subscription_present === true &&
        detail.status !== 'waiting_for_payment'
      ) {
        router.replace(
          `/tenant-onboard/organization?slug=${encodeURIComponent(slug)}`,
        );
        return;
      }
      setTenant(detail);
      store
        .getState()
        .setPaymentMethodPresent(
          typeof detail.payment_method_present === 'boolean'
            ? detail.payment_method_present
            : null,
        );
      // Mint the one stable key for this save intent at intent creation.
      const key = mintIdempotencyKey();
      saveKeyRef.current = key;
      const setupIntent = await tenantJourneyApi.createPaymentSetupIntent(
        slug,
        { idempotencyKey: key },
      );
      setClientSecret(setupIntent.client_secret);
      setPhase('ready');
    } catch (err) {
      const handled = handleTenantJourneyError(err, router);
      if (handled.outcome === 'redirect') return;
      setError(GENERIC_LOAD_FAILURE);
      setPhase('error');
    }
  }, [slug, router, store]);

  useEffect(() => {
    void load();
  }, [load]);

  const onResumeLater = useCallback(() => {
    router.push(`/settings/tenant?slug=${encodeURIComponent(slug)}`);
  }, [router, slug]);

  const onSaveError = useCallback((message: string) => {
    setError(message || null);
  }, []);

  const onSaved = useCallback(() => {
    setPhase('done');
  }, []);

  const onPresent = useCallback(
    (present: boolean) => {
      store.getState().setPaymentMethodPresent(present);
    },
    [store],
  );

  if (phase === 'out-of-window') {
    return (
      <div className={wzPage}>
        <div className={wzContainer}>
          <div className={wzBody}>
            <div data-testid="out-of-window">
              <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
                This step is not available for this tenant right now.
              </div>
            </div>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Add a payment method</h1>
          <p className={wzHeaderSub}>
            {tenant
              ? `${tenant.name} · ${tenant.slug} · plan: ${tenant.plan}`
              : 'Save a card to start your tenant onboarding.'}
          </p>
        </div>
        <div className={wzBody}>
          {error ? (
            <div className={`${wzAlert} ${wzAlertError}`} role="alert">
              {error}
            </div>
          ) : null}
          {phase === 'done' ? (
            <div className={`${wzAlert} ${wzAlertSuccess}`} role="status">
              Card saved. Taking you to your organization…
            </div>
          ) : null}
          {phase === 'loading' ? (
            <div
              className={`${wzAlert} ${wzAlertInfo}`}
              role="status"
              aria-live="polite"
            >
              Loading your billing profile…
            </div>
          ) : null}
          {phase === 'error' ? (
            <div className={wzField}>
              <button
                type="button"
                className={`${wzBtn} ${wzBtnSecondary}`}
                onClick={() => {
                  void load();
                }}
              >
                Try again
              </button>
            </div>
          ) : null}
          {paymentMethodPresent === true && phase !== 'done' ? (
            <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
              A payment method is already on file for this tenant. Saving again
              replaces it.
            </div>
          ) : null}
          {tenant && clientSecret && stripePromise ? (
            <Elements stripe={stripePromise} options={{ clientSecret }}>
              <SaveForm
                slug={slug}
                tenant={tenant}
                saveKey={saveKeyRef.current ?? ''}
                clientSecret={clientSecret}
                router={router}
                onSaved={onSaved}
                onPresent={onPresent}
                onError={onSaveError}
              />
            </Elements>
          ) : null}
          {tenant && clientSecret && !stripePromise ? (
            <div className={`${wzAlert} ${wzAlertError}`} role="alert">
              Card entry is not available right now. Please try again later, or
              resume this step later.
            </div>
          ) : null}
          {phase === 'ready' || phase === 'error' ? (
            <div className={wzField}>
              <button
                type="button"
                className={`${wzBtn} ${wzBtnSecondary}`}
                onClick={onResumeLater}
              >
                Resume later
              </button>
            </div>
          ) : null}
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
