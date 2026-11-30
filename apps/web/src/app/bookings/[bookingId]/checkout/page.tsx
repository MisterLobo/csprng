'use client';

/**
 * TKT-307c — consumer checkout for a PENDING booking (ADR-008, Stripe-only).
 *
 * This is a REAL card-collection surface, not a placeholder. The SetupIntent
 * client secret comes from the C-side seam (`@/lib/booking/checkout`), the
 * Stripe Payment Element is the ONLY card-collection surface (our code authors
 * zero card inputs), and the in-page confirm chain mirrors the FA-lane
 * `/tenant-onboard/payment` flow exactly:
 *   elements.submit() → stripe.createConfirmationToken({elements})
 *   → stripe.confirmSetup({clientSecret, confirmParams:{confirmation_token,
 *     return_url}, redirect:'if_required'}) → mask-only `pm_` ref → save seam.
 *
 * No PAN, verification code or client secret is read, logged or persisted here;
 * amount is display-only and is rendered from the server-computed figure the
 * seam returns (never invented). This step sets up a payment method only —
 * TKT-188f owns the already-authorized charge; this page never PATCHes status.
 */
import {
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { useParams } from 'next/navigation';
import Link from 'next/link';
import {
  Elements,
  PaymentElement,
  useElements,
  useStripe,
} from '@stripe/react-stripe-js';
import { loadStripe } from '@stripe/stripe-js';
import {
  createCheckoutSetupIntent,
  getCheckoutContext,
  hasCheckoutContext,
  saveCheckoutPaymentMethod,
  type CheckoutAmount,
  type CheckoutContext,
} from '@/lib/booking/checkout';
import { mintIdempotencyKey } from '@/lib/booking/idempotency';

/** The browser holds no credential: the same-origin BFF attaches the cookie. */
const BROWSER_BEARER = '';

const GENERIC_LOAD_FAILURE =
  'Payment details are not available right now. Please try again.';
const GENERIC_KEY_FAILURE =
  'Payment entry is not available right now. Please try again later.';
const GENERIC_CARD_FAILURE =
  'Your payment details could not be confirmed. Check them and try again — nothing was charged.';
const GENERIC_SAVE_FAILURE =
  'We could not save your payment method right now. Nothing was charged — please try again.';

type Phase = 'loading' | 'ready' | 'done' | 'error';

function asRecord(value: unknown): Record<string, unknown> | null {
  return value !== null && typeof value === 'object'
    ? (value as Record<string, unknown>)
    : null;
}

/** Mask-only extraction: accept a `pm_…` id, reject everything else. */
function paymentMethodRef(value: unknown): string | null {
  const pm = asRecord(value)?.payment_method;
  if (!pm) return null;
  const id = typeof pm === 'string' ? pm : asRecord(pm)?.id;
  return typeof id === 'string' && id.startsWith('pm_') ? id : null;
}

/**
 * Already-confirmed SetupIntent success is recognized ONLY with every pinned
 * class member present; anything else stays fail-closed (the HEAD refusal).
 */
function idempotentSuccess(error: unknown): string | null {
  const err = asRecord(error);
  if (!err || err.code !== 'setup_intent_unexpected_state') return null;
  const echo = asRecord(err.setup_intent);
  if (!echo || echo.status !== 'succeeded') return null;
  return paymentMethodRef(echo);
}

/** Display-only formatting of a server-computed amount; no fee math here. */
function formatAmount(amount: CheckoutAmount): string {
  try {
    return new Intl.NumberFormat(undefined, {
      style: 'currency',
      currency: amount.currency.toUpperCase(),
    }).format(amount.amount / 100);
  } catch {
    return 'Amount shown at confirmation';
  }
}

function formatSlotRange(context: CheckoutContext): string | null {
  if (!context.slotStartUtc || !context.slotEndUtc) return null;
  try {
    const fmt = (utc: string) =>
      new Intl.DateTimeFormat('en-US', {
        dateStyle: 'medium',
        timeStyle: 'short',
      }).format(new Date(utc));
    return `${fmt(context.slotStartUtc)} – ${fmt(context.slotEndUtc)}`;
  } catch {
    return null;
  }
}

interface SaveFormProps {
  bookingId: string;
  clientSecret: string;
  idempotencyKey: string;
  onSaved: () => void;
  onError: (message: string) => void;
}

function SaveForm({
  bookingId,
  clientSecret,
  idempotencyKey,
  onSaved,
  onError,
}: SaveFormProps) {
  const stripe = useStripe();
  const elements = useElements();
  const [saving, setSaving] = useState(false);

  async function onSubmit(event: React.SyntheticEvent) {
    event.preventDefault();
    if (!stripe || !elements || saving) return;
    setSaving(true);
    onError('');

    const { error: submitError } = await elements.submit();
    if (submitError) {
      onError(GENERIC_CARD_FAILURE);
      setSaving(false);
      return;
    }

    const { confirmationToken, error: tokenError } =
      await stripe.createConfirmationToken({ elements });
    if (tokenError || !confirmationToken) {
      onError(GENERIC_CARD_FAILURE);
      setSaving(false);
      return;
    }

    const { setupIntent, error } = await stripe.confirmSetup({
      clientSecret,
      confirmParams: {
        confirmation_token: confirmationToken.id,
        return_url: `${window.location.origin}/bookings/${encodeURIComponent(bookingId)}/checkout`,
      },
      redirect: 'if_required',
    });

    const pmRef = error
      ? idempotentSuccess(error)
      : paymentMethodRef(setupIntent);
    if (!pmRef) {
      onError(GENERIC_CARD_FAILURE);
      setSaving(false);
      return;
    }

    try {
      await saveCheckoutPaymentMethod(
        BROWSER_BEARER,
        bookingId,
        pmRef,
        idempotencyKey,
      );
      onSaved();
    } catch {
      onError(GENERIC_SAVE_FAILURE);
      setSaving(false);
    }
  }

  return (
    <form
      onSubmit={(event) => {
        void onSubmit(event);
      }}
    >
      <div data-testid="payment-element" className="my-4">
        {/* Payment Element owns the PAN boundary — no authored inputs here. */}
        <PaymentElement />
      </div>
      <p className="mb-4 text-sm text-text-muted dark:text-slate-400">
        Payment details are handled by Stripe and never touch our servers.
        Nothing is charged at this step.
      </p>
      <button
        type="submit"
        disabled={!stripe || !elements || saving}
        className="rounded-[8px] bg-primary px-5 py-2.5 text-sm font-medium text-white transition-colors duration-150 hover:bg-primary-hover disabled:opacity-60"
      >
        {saving ? 'Saving…' : 'Save payment method'}
      </button>
    </form>
  );
}

function CheckoutInner() {
  const params = useParams();
  const rawBookingId = params?.bookingId;
  const bookingId = typeof rawBookingId === 'string' ? rawBookingId : '';

  const publishableKey = process.env.NEXT_PUBLIC_STRIPE_PUBLISHABLE_KEY;
  const stripePromise = useMemo(
    () =>
      publishableKey && publishableKey.trim().length > 0
        ? loadStripe(publishableKey)
        : null,
    [publishableKey],
  );

  const [phase, setPhase] = useState<Phase>('loading');
  const [error, setError] = useState<string | null>(null);
  const [clientSecret, setClientSecret] = useState<string | null>(null);
  const [context, setContext] = useState<CheckoutContext | null>(null);
  const [amount, setAmount] = useState<CheckoutAmount | null>(null);
  // One stable idempotency key per save intent, minted once at intent creation.
  const saveKeyRef = useRef<string | null>(null);

  const load = useCallback(async () => {
    if (!bookingId) {
      setError(GENERIC_LOAD_FAILURE);
      setPhase('error');
      return;
    }
    if (!publishableKey || publishableKey.trim().length === 0) {
      setError(GENERIC_KEY_FAILURE);
      setPhase('error');
      return;
    }

    setPhase('loading');
    setError(null);
    try {
      const key = mintIdempotencyKey();
      saveKeyRef.current = key;
      const setup = await createCheckoutSetupIntent(
        BROWSER_BEARER,
        bookingId,
        key,
      );
      setClientSecret(setup.clientSecret);

      let resolvedAmount = setup.amount;
      let resolvedContext = setup.context;
      if (!resolvedAmount || !hasCheckoutContext(resolvedContext)) {
        const fallback = await getCheckoutContext(BROWSER_BEARER, bookingId);
        if (fallback) {
          resolvedContext = resolvedContext ?? fallback;
          resolvedAmount = resolvedAmount ?? fallback.amount;
        }
      }
      setContext(resolvedContext);
      setAmount(resolvedAmount);
      setPhase('ready');
    } catch {
      setError(GENERIC_LOAD_FAILURE);
      setPhase('error');
    }
  }, [bookingId, publishableKey]);

  useEffect(() => {
    void load();
  }, [load]);

  const onSaved = useCallback(() => setPhase('done'), []);
  const onSaveError = useCallback(
    (message: string) => setError(message || null),
    [],
  );
  const slotRange = context ? formatSlotRange(context) : null;

  return (
    <main className="bg-bg font-sans text-text leading-relaxed antialiased dark:bg-slate-950 dark:text-slate-100">
      <div className="mx-auto max-w-[640px] px-6 py-6">
        <header className="mb-6">
          <Link
            href="/bookings"
            className="mb-2 inline-block text-sm text-primary no-underline dark:text-violet-300"
          >
            ← Bookings
          </Link>
          <h1 className="text-display-lg font-bold">Complete your payment</h1>
        </header>

        {phase === 'loading' ? (
          <div
            role="status"
            aria-live="polite"
            className="rounded-[12px] border border-border bg-surface p-4 text-sm text-text-muted dark:border-slate-800 dark:bg-slate-900 dark:text-slate-400"
          >
            Loading payment details…
          </div>
        ) : null}

        {error ? (
          <div
            role="alert"
            className="mb-4 rounded-[12px] border border-border bg-surface p-4 dark:border-slate-800 dark:bg-slate-900"
          >
            <p className="text-sm font-medium">{error}</p>
            <button
              type="button"
              onClick={() => {
                void load();
              }}
              className="mt-2 rounded-btn bg-primary px-3 py-1 text-xs font-medium text-white"
            >
              Try again
            </button>
          </div>
        ) : null}

        {phase === 'done' ? (
          <div
            role="status"
            className="rounded-[12px] border border-border bg-surface p-4 text-sm dark:border-slate-800 dark:bg-slate-900"
          >
            <p className="font-medium">
              Payment method saved. Your booking is being updated.
            </p>
            <Link
              href="/bookings"
              className="mt-2 inline-block text-sm text-primary no-underline dark:text-violet-300"
            >
              Back to bookings
            </Link>
          </div>
        ) : null}

        {phase === 'ready' && !stripePromise ? (
          <div role="alert" className="text-sm text-red-600">
            {GENERIC_KEY_FAILURE}
          </div>
        ) : null}

        {phase === 'ready' && stripePromise && clientSecret ? (
          <section className="rounded-[12px] border border-border bg-surface p-4 dark:border-slate-800 dark:bg-slate-900">
            {hasCheckoutContext(context) ? (
              <div className="mb-4" aria-label="Payment context">
                {context?.providerDisplayName ? (
                  <p className="text-base font-semibold">
                    {context.providerDisplayName}
                  </p>
                ) : null}
                {context?.serviceLabel ? (
                  <p className="text-sm text-text-secondary dark:text-slate-400">
                    {context.serviceLabel}
                  </p>
                ) : null}
                {slotRange ? (
                  <p className="text-sm text-text-muted dark:text-slate-400">
                    {slotRange}
                  </p>
                ) : null}
              </div>
            ) : null}

            <p
              data-testid="checkout-amount"
              className="mb-4 text-lg font-semibold"
            >
              Amount:{' '}
              {amount ? formatAmount(amount) : 'Amount shown at confirmation'}
            </p>

            <Elements stripe={stripePromise} options={{ clientSecret }}>
              <SaveForm
                bookingId={bookingId}
                clientSecret={clientSecret}
                idempotencyKey={saveKeyRef.current ?? ''}
                onSaved={onSaved}
                onError={onSaveError}
              />
            </Elements>
          </section>
        ) : null}
      </div>
    </main>
  );
}

export default function CheckoutPage() {
  return (
    <Suspense
      fallback={
        <div role="status" aria-live="polite" className="p-6 text-sm">
          Loading payment details…
        </div>
      }
    >
      <CheckoutInner />
    </Suspense>
  );
}
