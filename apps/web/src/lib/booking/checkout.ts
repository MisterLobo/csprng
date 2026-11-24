/**
 * Consumer checkout seam (TKT-307c, ADR-008 Stripe-only).
 *
 * This module is the ONLY card-collection transport the consumer web app uses.
 * The page at `apps/web/src/app/bookings/[bookingId]/checkout/page.tsx`
 * delegates every network step here; the page authors no card inputs and never
 * sees a PAN, a verification code or a client secret in a log.
 *
 * Two running modes sit behind ONE interface ({@link CheckoutAdapter}), chosen
 * at this adapter boundary — never by a branch in the page:
 *   - the real adapter performs same-origin fetches to the C-side BFF
 *     (`/api/booking/bookings/{id}/payment/...`), which attaches the durable
 *     HttpOnly session cookie server-side and forwards to the gateway's
 *     `/api/v1/bookings/{id}/payment/{setup-intent,save-method}` routes;
 *   - {@link createFakeCheckoutAdapter} is a hermetic in-memory adapter for
 *     jest (no fetch, no Stripe call). It refuses to be constructed when the
 *     production marker is set, so dev mode can never serve production.
 *
 * No value is fabricated: the server-computed amount is read from the
 * setup-intent/context response; when it is absent the caller renders honest
 * "amount shown at confirmation" copy. Every refusal surfaces as
 * `JourneyApiError` (shared foundation), never a synthesized success.
 */
import { JourneyApiError, type ErrorEnvelope } from '../tenant-journey/api';
import { mintIdempotencyKey } from './idempotency';

export { JourneyApiError };

/** Server-computed amount in minor units plus its ISO-4217 code. Display-only. */
export interface CheckoutAmount {
  amount: number;
  currency: string;
}

/** Read-only payment context, projected from the server response. */
export interface CheckoutContext {
  providerDisplayName: string | null;
  serviceLabel: string | null;
  slotStartUtc: string | null;
  slotEndUtc: string | null;
  amount: CheckoutAmount | null;
}

/** What the SetupIntent endpoint yields: a client secret plus server data. */
export interface CheckoutSetupIntentResponse {
  clientSecret: string;
  amount: CheckoutAmount | null;
  context: CheckoutContext | null;
}

/** The single port both modes implement. */
export interface CheckoutAdapter {
  createSetupIntent(
    bearer: string,
    bookingId: string,
    idempotencyKey: string,
  ): Promise<CheckoutSetupIntentResponse>;
  saveMethod(
    bearer: string,
    bookingId: string,
    pmRef: string,
    idempotencyKey: string,
  ): Promise<void>;
  getContext(
    bearer: string,
    bookingId: string,
  ): Promise<CheckoutContext | null>;
}

/* ------------------------------------------------------------------ */
/* Wire projection — fail-closed, never invents a figure or a label     */
/* ------------------------------------------------------------------ */

function nonEmptyString(value: unknown): string | null {
  return typeof value === 'string' && value.length > 0 ? value : null;
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return value !== null && typeof value === 'object'
    ? (value as Record<string, unknown>)
    : null;
}

/** Read a server-computed amount from any pinned wire shape; else null. */
function readAmount(value: unknown): CheckoutAmount | null {
  const obj = asRecord(value);
  if (!obj) return null;

  const isCurrency = (v: unknown): v is string =>
    typeof v === 'string' && /^[A-Za-z]{3}$/.test(v);
  const isMinor = (v: unknown): v is number =>
    typeof v === 'number' && Number.isFinite(v);

  // Top-level `{ amount, currency }` (minor units).
  if (isMinor(obj.amount) && isCurrency(obj.currency)) {
    return { amount: obj.amount, currency: obj.currency };
  }
  // Nested `expected_deposit` / `expectedDeposit` objects.
  for (const key of ['expected_deposit', 'expectedDeposit'] as const) {
    const nested = asRecord(obj[key]);
    if (!nested) continue;
    const minor = nested.amount ?? nested.amount_cents ?? nested.amountCents;
    if (isMinor(minor) && isCurrency(nested.currency)) {
      return { amount: minor, currency: nested.currency };
    }
  }
  // Explicit top-level minor-unit field.
  if (
    isMinor(obj.amount_minor ?? obj.amountMinor) &&
    isCurrency(obj.currency)
  ) {
    return {
      amount: (obj.amount_minor ?? obj.amountMinor) as number,
      currency: obj.currency,
    };
  }
  return null;
}

/** Read the payment context; absent fields stay null (no invented values). */
function readContext(value: unknown): CheckoutContext | null {
  const obj = asRecord(value);
  if (!obj) return null;
  const source = asRecord(obj.payment_context) ?? obj;
  return {
    providerDisplayName: nonEmptyString(
      source.provider_display_name ?? source.providerDisplayName,
    ),
    serviceLabel: nonEmptyString(source.service_label ?? source.serviceLabel),
    slotStartUtc: nonEmptyString(source.slot_start_utc ?? source.slotStartUtc),
    slotEndUtc: nonEmptyString(source.slot_end_utc ?? source.slotEndUtc),
    amount: readAmount(source) ?? readAmount(value),
  };
}

/** True when at least one caller-renderable field is present. */
export function hasCheckoutContext(context: CheckoutContext | null): boolean {
  if (!context) return false;
  return (
    context.providerDisplayName !== null ||
    context.serviceLabel !== null ||
    context.slotStartUtc !== null ||
    context.slotEndUtc !== null ||
    context.amount !== null
  );
}

/* ------------------------------------------------------------------ */
/* Real adapter — same-origin BFF transport                             */
/* ------------------------------------------------------------------ */

/** The same-origin catch-all BFF that owns the server-side bearer attach. */
const CHECKOUT_BFF_BASE = '/api/booking';

interface CheckoutRequestOptions {
  method: 'GET' | 'POST';
  body?: Record<string, unknown>;
  idempotencyKey?: string;
}

function invalidResponse(): JourneyApiError {
  return new JourneyApiError(
    'invalid_checkout_response',
    'Payment details are unavailable.',
    502,
  );
}

/**
 * The checkout-local transport mirrors `bookingRequest` in `./api`: one
 * origin, `JourneyApiError` mapping, `Idempotency-Key` on POST, no
 * fabricated success. The browser passes an empty bearer here — the BFF
 * reads the durable cookie and stamps the single upstream credential.
 */
async function checkoutFetch<T>(
  path: string,
  bearer: string,
  opts: CheckoutRequestOptions,
): Promise<T> {
  const headers: Record<string, string> = {};
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json';
  if (opts.method === 'POST') {
    headers['Idempotency-Key'] = opts.idempotencyKey ?? mintIdempotencyKey();
  }
  // Server-side/direct callers may hold a bearer; the browser passes '' so
  // no credential is ever read from JS and no header reaches the wire there.
  if (bearer.length > 0) headers['Authorization'] = `Bearer ${bearer}`;

  let res: Response;
  try {
    res = await fetch(`${CHECKOUT_BFF_BASE}${path}`, {
      method: opts.method,
      headers,
      body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
    });
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err;
    throw new JourneyApiError(
      'gateway_unreachable',
      'Could not reach the server. Check your connection and try again.',
      0,
    );
  }

  let data: unknown = null;
  try {
    data = await res.json();
  } catch {
    data = null;
  }

  if (!res.ok) {
    const envelope = data as Partial<ErrorEnvelope> | null;
    const code =
      typeof envelope?.code === 'string'
        ? envelope.code
        : res.status === 503
          ? 'upstream_unavailable'
          : 'unexpected_error';
    const message =
      typeof envelope?.message === 'string' && envelope.message.length > 0
        ? envelope.message
        : `Request failed (${res.status}). Please try again.`;
    throw new JourneyApiError(
      code,
      message,
      res.status,
      typeof envelope?.request_id === 'string'
        ? envelope.request_id
        : undefined,
    );
  }

  if (data === null || typeof data !== 'object') throw invalidResponse();
  return data as T;
}

/** Mask-only acceptance: `pm_` references only, nothing card-shaped. */
export function isMaskOnlyPaymentMethodRef(ref: unknown): ref is string {
  return typeof ref === 'string' && ref.startsWith('pm_');
}

const realCheckoutAdapter: CheckoutAdapter = {
  async createSetupIntent(bearer, bookingId, idempotencyKey) {
    const raw = await checkoutFetch<Record<string, unknown>>(
      `/bookings/${encodeURIComponent(bookingId)}/payment/setup-intent`,
      bearer,
      { method: 'POST', body: {}, idempotencyKey },
    );
    const secret = raw['client_secret'] ?? raw['clientSecret'];
    if (typeof secret !== 'string' || secret.length === 0) {
      throw invalidResponse();
    }
    return {
      clientSecret: secret,
      amount: readAmount(raw),
      context: readContext(raw),
    };
  },

  async saveMethod(bearer, bookingId, pmRef, idempotencyKey) {
    if (!isMaskOnlyPaymentMethodRef(pmRef)) {
      throw new JourneyApiError(
        'invalid_payment_method_reference',
        'Payment details are unavailable.',
        400,
      );
    }
    await checkoutFetch(
      `/bookings/${encodeURIComponent(bookingId)}/payment/save-method`,
      bearer,
      {
        method: 'POST',
        body: { payment_method_id: pmRef },
        idempotencyKey,
      },
    );
  },

  async getContext(bearer, bookingId) {
    try {
      const raw = await checkoutFetch<Record<string, unknown>>(
        `/bookings/${encodeURIComponent(bookingId)}/payment/context`,
        bearer,
        { method: 'GET' },
      );
      return readContext(raw);
    } catch {
      // The context read is an OPTIONAL fallback: an honest null lets the
      // page render "amount shown at confirmation" instead of a figure.
      return null;
    }
  },
};

/* ------------------------------------------------------------------ */
/* Hermetic fake adapter (jest) — same port, no fetch, no Stripe call   */
/* ------------------------------------------------------------------ */

export interface FakeCheckoutAdapter extends CheckoutAdapter {
  readonly setupIntents: ReadonlyArray<{
    bearer: string;
    bookingId: string;
    idempotencyKey: string;
  }>;
  readonly savedMethods: ReadonlyArray<{
    bearer: string;
    bookingId: string;
    pmRef: string;
    idempotencyKey: string;
  }>;
  readonly contextReads: ReadonlyArray<string>;
}

/**
 * Build the no-infra adapter. It is fail-closed against production: the fake
 * can only be constructed outside a production environment marker. Overrides
 * let a spec inject a refusal without ever touching `global.fetch`.
 */
export function createFakeCheckoutAdapter(
  overrides: Partial<CheckoutAdapter> = {},
): FakeCheckoutAdapter {
  if (process.env.NODE_ENV === 'production') {
    throw new Error('checkout_fake_adapter_production_forbidden');
  }
  const setupIntents: Array<{
    bearer: string;
    bookingId: string;
    idempotencyKey: string;
  }> = [];
  const savedMethods: Array<{
    bearer: string;
    bookingId: string;
    pmRef: string;
    idempotencyKey: string;
  }> = [];
  const contextReads: string[] = [];

  const fakeContext: CheckoutContext = {
    providerDisplayName: 'Demo Provider',
    serviceLabel: 'Demo Service',
    slotStartUtc: '2099-01-01T10:00:00Z',
    slotEndUtc: '2099-01-01T11:00:00Z',
    amount: { amount: 2500, currency: 'usd' },
  };

  const base: CheckoutAdapter = {
    async createSetupIntent(bearer, bookingId, idempotencyKey) {
      setupIntents.push({ bearer, bookingId, idempotencyKey });
      return {
        clientSecret: 'seti_fake_client_secret',
        amount: fakeContext.amount,
        context: fakeContext,
      };
    },
    async saveMethod(bearer, bookingId, pmRef, idempotencyKey) {
      if (!isMaskOnlyPaymentMethodRef(pmRef)) {
        throw new JourneyApiError(
          'invalid_payment_method_reference',
          'Payment details are unavailable.',
          400,
        );
      }
      savedMethods.push({ bearer, bookingId, pmRef, idempotencyKey });
    },
    async getContext(_bearer, bookingId) {
      contextReads.push(bookingId);
      return fakeContext;
    },
  };

  return {
    ...base,
    ...overrides,
    setupIntents,
    savedMethods,
    contextReads,
  };
}

/* ------------------------------------------------------------------ */
/* The seam — one interface, one active adapter, no page-level branch    */
/* ------------------------------------------------------------------ */

let activeAdapter: CheckoutAdapter = realCheckoutAdapter;

/** Swap the seam's adapter (tests install the hermetic fake here). */
export function setCheckoutAdapter(adapter: CheckoutAdapter): void {
  activeAdapter = adapter;
}

/** Restore production transport; always called by specs in `afterEach`. */
export function resetCheckoutAdapter(): void {
  activeAdapter = realCheckoutAdapter;
}

/** Create (or replay) the SetupIntent for a PENDING consumer booking. */
export function createCheckoutSetupIntent(
  bearer: string,
  bookingId: string,
  idempotencyKey: string = mintIdempotencyKey(),
): Promise<CheckoutSetupIntentResponse> {
  return activeAdapter.createSetupIntent(bearer, bookingId, idempotencyKey);
}

/** Persist only the mask-only `pm_` reference after in-page confirmation. */
export function saveCheckoutPaymentMethod(
  bearer: string,
  bookingId: string,
  pmRef: string,
  idempotencyKey: string,
): Promise<void> {
  return activeAdapter.saveMethod(bearer, bookingId, pmRef, idempotencyKey);
}

/** Read-only context/amount fallback. */
export function getCheckoutContext(
  bearer: string,
  bookingId: string,
): Promise<CheckoutContext | null> {
  return activeAdapter.getContext(bearer, bookingId);
}
