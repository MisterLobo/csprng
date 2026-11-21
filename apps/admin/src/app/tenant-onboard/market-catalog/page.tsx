'use client';

/**
 * Tenant-admin onboard — Market catalog (TKT-316q).
 *
 * The tenant-admin catalog authoring wizard. Renders the twelve ratified
 * rungs in pinned packet order (free → consumer-* → provider-* → guardian-* →
 * org-*): per row an include checkbox, key, derived static cohort chip (the
 * Free row carries the only enabled persona select, default `consumer`),
 * interval select (Free row locked to `month`), an amount input in USD minor
 * units (Free row locked to 0) and a non-authoritative floor hint computed
 * from the landed compiled-constants sibling (`@/lib/market-catalog-constants`,
 * verbatim from `apps/core/internal/cataloginfo/floor.go`). The binding floor
 * check runs server-side on commit — the client never revalidates in lieu of
 * the server and never claims a below-floor attempt as saved.
 *
 * Amount inputs read USD dollars (`type="text"`, `inputMode="decimal"`): the
 * onChange filter `/^\d*\.?\d{0,2}$/` refuses free text, minus signs and
 * stray symbols outright, and clipboard paste flows through the same filter.
 * On blur the display normalizes to exactly two decimals ("44" → "44.00",
 * ".5" → "0.50"). An empty value is "not yet entered" — legal here, blocked
 * at Save with the inline note. The `[0, 2147483647]` minor-units bound is
 * enforced by the react-hook-form `validate` rule (`useForm({ mode:
 * 'onBlur' })`) and re-checked at Save; on submit the dollar string is
 * converted to integer minor units by string math (never float arithmetic).
 * react-hook-form is the only validation library (never a second one).
 *
 * One POST per Save click: `saveMarketCatalog(slug, batch, idempotencyKey)`
 * under the tenant-admin session cookie (never an `Authorization` header).
 * One save intent = one `snapshot_id` + one idempotency key, both minted with
 * `crypto.randomUUID()` at intent creation, reused verbatim across every POST
 * in the intent, never logged, never re-minted except by an explicit
 * "Save another". A zero-included save never fires a request.
 *
 * Two outcomes replace/normalise the table: an accepted save replaces the
 * ladder with a mask-only receipt (snapshot_id first-8…last-4, nothing else);
 * a refusal keeps the ladder rendered, raises ONE role="alert" hero note with
 * the server's verbatim refusal class, marks the `failed_rung` row (422
 * per-item classes only), moves focus to the hero note and scrolls the
 * failed row into view. Nothing else is ever rendered from the response —
 * no artefact id, no Stripe id, no masked glyph other than the receipt.
 */

import { Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import { Controller, useForm } from 'react-hook-form';
import {
  tenantJourneyApi,
  JourneyApiError,
  type TenantDetail,
} from '@/lib/tenant-journey/api';
import { handleTenantJourneyError } from '@/lib/session-error';
import { useJourneyStore } from '@/lib/journey-store';
import {
  MARKET_CATALOG_ANNUAL_FLOOR_MINOR_UNITS,
  MARKET_CATALOG_CURRENCY_USD,
  MARKET_CATALOG_INTERVAL_MONTH,
  MARKET_CATALOG_INTERVAL_YEAR,
  MARKET_CATALOG_MONTHLY_FLOOR_MINOR_UNITS,
  type MarketCatalogRungKey,
} from '@/lib/market-catalog-constants';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzBody,
  wzBtn,
  wzBtnPrimary,
  wzBtnSecondary,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzHelp,
  wzPage,
} from '@/app/onboarding/wizard-ui';
import { usePassportRefresh } from '@/lib/use-passport-refresh';

/** Pinned packet order — never derived, never sorted at render time. */
const ROW_ORDER = [
  'free',
  'consumer-basic',
  'consumer-pro',
  'consumer-premium',
  'provider-basic',
  'provider-pro',
  'provider-premium',
  'guardian-solo',
  'guardian-family',
  'org-starter',
  'org-team',
  'org-scale',
] as const satisfies readonly MarketCatalogRungKey[];

/**
 * Canonical human-facing rung labels, verbatim from the ratified TKT-316n
 * product packet — product-row tables at
 * `docs/tickets/TKT-316n-market-catalogue-stripe-mint-lane.md:170-180` and
 * `:207-211`. DISPLAY ONLY: the opaque rung key stays on the wire and in
 * `ROW_ORDER` (Stripe Product keeps the key); never a tenant-editable name.
 * Typed exhaustively over `MarketCatalogRungKey` — a missed key is a compile
 * error.
 */
const MARKET_CATALOG_RUNG_DISPLAY_NAME: Record<MarketCatalogRungKey, string> = {
  free: 'Free',
  'consumer-basic': 'Basic',
  'consumer-pro': 'Pro',
  'consumer-premium': 'Premium',
  'provider-basic': 'Basic',
  'provider-pro': 'Pro',
  'provider-premium': 'Premium',
  'guardian-solo': 'Solo',
  'guardian-family': 'Family',
  'org-starter': 'Starter',
  'org-team': 'Team',
  'org-scale': 'Scale',
};

type MarketCatalogInterval =
  | typeof MARKET_CATALOG_INTERVAL_MONTH
  | typeof MARKET_CATALOG_INTERVAL_YEAR;

type FreePersona = 'consumer' | 'universal' | 'guardian' | 'org';

const FREE_PERSONAS: readonly FreePersona[] = [
  'consumer',
  'universal',
  'guardian',
  'org',
];

/** The rows pre-included on first render (ruled mock composition). */
const DEFAULT_INCLUDED: ReadonlySet<string> = new Set([
  'free',
  'consumer-basic',
  'provider-pro',
  'org-starter',
]);

/** Closed integer bound for `unit_amount_minor` — INTEGER upper range. */
const AMOUNT_MINOR_MAX = 2147483647;

/**
 * Dollar-draft grammar: digits, at most one `.`, at most two decimals.
 * This is the WHOLE admitted alphabet — no minus, no exponents, no symbols.
 */
const DOLLAR_DRAFT = /^\d*\.?\d{0,2}$/;

/**
 * Character filter enforced in onChange: refuses everything outside the
 * dollar-draft alphabet, caps decimals at two, keeps only the first `.`.
 * One pass over the raw string — paste lands here too.
 */
function filterDollarDraft(raw: string): string {
  let out = '';
  let dotSeen = false;
  let decimals = 0;
  for (const ch of raw) {
    if (ch >= '0' && ch <= '9') {
      if (!dotSeen) {
        out += ch;
        continue;
      }
      if (decimals < 2) {
        out += ch;
        decimals += 1;
      }
      // A third decimal is refused — never silently rounded mid-typing.
      continue;
    }
    if (ch === '.' && !dotSeen) {
      dotSeen = true;
      out += '.';
    }
    // Anything else (letters, minus, symbols) is refused outright.
  }
  return out;
}

/**
 * Display normalization on blur — the input renders exactly two decimals.
 * String math only; `''` stays `''` ("not yet entered"). Anything the filter
 * could not admit is returned verbatim (never silently rewritten).
 */
function normalizeDollarDraft(raw: string): string {
  const trimmed = raw.trim();
  if (trimmed === '') return '';
  const match = /^(\d*)(?:\.(\d{0,2}))?$/.exec(trimmed);
  if (!match) return raw;
  const intClean = (match[1] ?? '').replace(/^0+/, '') || '0';
  const fracClean = (match[2] ?? '').padEnd(2, '0');
  return `${intClean}.${fracClean}`;
}

/**
 * The single dollars→minor-units converter (string math, never float
 * artifacts): "44" → 4400, "44.5" → 4450, ".5" → 50, "0.50" → 50.
 * Returns `null` for empty, unparseable, non-safe or out-of-bound input —
 * callers fail closed (never NaN on the wire).
 */
function parseDollarToMinor(raw: string): number | null {
  const trimmed = raw.trim();
  if (!DOLLAR_DRAFT.test(trimmed) || trimmed === '') return null;
  const match = /^(\d*)(?:\.(\d{0,2}))?$/.exec(trimmed);
  if (!match) return null;
  const intClean = (match[1] ?? '').replace(/^0+/, '') || '0';
  const fracClean = (match[2] ?? '').padEnd(2, '0');
  const whole = Number.parseInt(intClean, 10);
  const frac = Number.parseInt(fracClean, 10);
  const minor = whole * 100 + frac;
  if (!Number.isSafeInteger(minor) || minor > AMOUNT_MINOR_MAX) return null;
  return minor;
}

interface RowFormValues {
  amount: string;
  interval: MarketCatalogInterval;
  inclusive: boolean;
}

interface MarketCatalogFormValues {
  rows: Record<MarketCatalogRungKey, RowFormValues>;
  persona: FreePersona;
}

function initialFormValues(): MarketCatalogFormValues {
  const rows = {} as Record<MarketCatalogRungKey, RowFormValues>;
  for (const key of ROW_ORDER) {
    rows[key] = {
      amount: '',
      interval: MARKET_CATALOG_INTERVAL_MONTH,
      inclusive: DEFAULT_INCLUDED.has(key),
    };
  }
  return { rows, persona: 'consumer' };
}

interface SaveIntent {
  snapshotId: string;
  idempotencyKey: string;
}

/**
 * RFC4122-v4 minter, feature-detected in order:
 * (a) `crypto.randomUUID` when a function (secure contexts);
 * (b) `crypto.getRandomValues` (universally available, not secure-context-gated);
 * (c) else fail closed — throws. Never Math.random on this money path.
 */
function mintUuidV4(): string {
  const c = globalThis.crypto;
  if (typeof c?.randomUUID === 'function') return c.randomUUID();
  if (typeof c?.getRandomValues === 'function') {
    const bytes = new Uint8Array(16);
    c.getRandomValues(bytes);
    bytes[6] = (bytes[6] & 0x0f) | 0x40;
    bytes[8] = (bytes[8] & 0x3f) | 0x80;
    const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0'));
    return `${hex.slice(0, 4).join('')}-${hex.slice(4, 6).join('')}-${hex.slice(6, 8).join('')}-${hex.slice(8, 10).join('')}-${hex.slice(10, 16).join('')}`;
  }
  throw new Error(
    'crypto unavailable: cannot mint identity for the save intent',
  );
}

function mintSaveIntent(): SaveIntent {
  return {
    snapshotId: mintUuidV4(),
    idempotencyKey: mintUuidV4(),
  };
}

/** `floor $X.XX/mo · $Y.YY/yr` — verbatim hint format, minor units → dollars. */
function floorHint(key: MarketCatalogRungKey): string {
  const monthly = MARKET_CATALOG_MONTHLY_FLOOR_MINOR_UNITS[key];
  const annual = MARKET_CATALOG_ANNUAL_FLOOR_MINOR_UNITS[key];
  return `floor $${(monthly / 100).toFixed(2)}/mo · $${(annual / 100).toFixed(2)}/yr`;
}

/**
 * react-hook-form `validate` rule for an amount field. Empty is "not yet
 * entered" — legal here (never blocked at blur); the Save-time gate blocks it
 * with the inline note. Excluded rows are never saved, so they never block
 * the submit either. The `[0, 2147483647]` minor-units bound and the
 * dollar-draft grammar are enforced here; the floor is the server's call,
 * never re-checked.
 */
function amountValidate(
  key: MarketCatalogRungKey,
): (value: string, values: MarketCatalogFormValues) => true | string {
  return (value, values) => {
    if (!values.rows[key].inclusive) return true;
    const trimmed = value.trim();
    if (trimmed === '') return true;
    if (parseDollarToMinor(trimmed) === null) {
      return 'Enter an amount in USD, up to two decimals — e.g. 5.00 = $5.00.';
    }
    return true;
  };
}

/** Derived static cohort chip from the rung key prefix — never a select. */
function cohortChip(key: MarketCatalogRungKey): {
  label: string;
  className: string;
} {
  const base =
    'inline-block rounded-full px-2.5 py-1 text-[11px] font-bold whitespace-nowrap';
  if (key.startsWith('consumer-')) {
    return {
      label: 'Consumer',
      className: `${base} bg-violet-50 text-brand-dark`,
    };
  }
  if (key.startsWith('provider-')) {
    return {
      label: 'Provider',
      className: `${base} bg-emerald-50 text-emerald-600`,
    };
  }
  if (key.startsWith('guardian-')) {
    return {
      label: 'Guardian',
      className: `${base} bg-amber-50 text-amber-800`,
    };
  }
  return { label: 'Org', className: `${base} bg-slate-100 text-slate-700` };
}

interface RefusalState {
  refusalClass: string;
  failedRung?: string;
}

/** Byte-exact hero copy: `Not saved — {class}. {Row: rung. }Fix and save…` */
function refusalHeroText(refusalClass: string, failedRung?: string): string {
  const rowPart = failedRung ? `Row: ${failedRung}. ` : '';
  return `Not saved — ${refusalClass}. ${rowPart}Fix and save again — nothing was changed.`;
}

const KEY_CODE =
  'font-mono text-xs rounded bg-slate-100 px-1.5 py-0.5 text-slate-800 whitespace-nowrap';
const CELL = 'border-b border-slate-100 px-3 py-2.5 align-top text-slate-700';
const SELECT =
  'w-full max-w-[150px] rounded-lg border border-slate-300 bg-white px-3 py-2 text-[13px] text-slate-800 disabled:cursor-not-allowed disabled:bg-slate-50 disabled:text-slate-500';
const LOCK_HINT = 'mt-1 block text-[11px] text-slate-500';
const INLINE_MARKER =
  'mt-1.5 block max-w-[280px] rounded-lg border-l-4 border-amber-400 bg-amber-50 px-2 py-1.5 text-[12px] leading-snug text-amber-900';
const BELOW_FLOOR_MARKER =
  'mt-1.5 block max-w-[280px] rounded-lg border-l-4 border-red-500 bg-red-50 px-2 py-1.5 text-[12px] leading-snug text-red-800';
const FAILED_MARKER =
  'ml-2 inline-block rounded border border-red-500 bg-white px-1.5 py-0.5 font-mono text-[11px] font-bold text-red-800 whitespace-nowrap';

/**
 * Module-local mirror of `wzContainer` (TKT-316q layout defect): byte-identical
 * except the width cap — `max-w-[600px]` → `max-w-[1100px]` — so the 980px
 * ladder fits its shell at desktop widths. The shared wizard-ui module is
 * deliberately untouched; this page keeps its own shell.
 */
const CATALOG_CONTAINER =
  'w-full max-w-[1100px] overflow-hidden rounded-xl bg-white shadow-card dark:bg-slate-900 dark:shadow-slate-950/40 max-sm:min-h-screen max-sm:rounded-none max-sm:shadow-none';

function MarketCatalogInner() {
  usePassportRefresh('market-catalog');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams?.get('slug')?.trim() ?? '';

  const [tenant, setTenant] = useState<TenantDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [intent, setIntent] = useState<SaveIntent | null>(null);
  const [saving, setSaving] = useState(false);
  const [refusal, setRefusal] = useState<RefusalState | null>(null);
  const [receipt, setReceipt] = useState<{ snapshotId: string } | null>(null);

  const {
    register,
    control,
    handleSubmit,
    watch,
    reset,
    getValues,
    setError: setFieldError,
    formState: { errors },
  } = useForm<MarketCatalogFormValues>({
    mode: 'onBlur',
    reValidateMode: 'onBlur',
    defaultValues: initialFormValues(),
  });
  const rowValues = watch('rows');
  const freePersona = watch('persona');
  const personaRefused = freePersona === 'guardian' || freePersona === 'org';

  const heroRef = useRef<HTMLDivElement | null>(null);
  const rowRefs = useRef(new Map<string, HTMLTableRowElement>());

  const load = useCallback(async () => {
    if (!slug) {
      setError(
        'Missing tenant slug. Open this page from provisioning status or the tenant settings page.',
      );
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const detail = await tenantJourneyApi.getTenant(slug);
      setTenant(detail);
      useJourneyStore.getState().hydrateFromTenant(detail);
      // Mint the one save intent at intent creation — reused verbatim across
      // every POST in the intent; never minted during render.
      setIntent((current) => current ?? mintSaveIntent());
    } catch (err) {
      const handled = handleTenantJourneyError(err, router);
      if (handled.outcome === 'redirect') return;
      setError(handled.message);
    } finally {
      setLoading(false);
    }
  }, [slug, router]);

  useEffect(() => {
    void load();
  }, [load]);

  // Focus the refusal hero note and bring the failed row into view.
  useEffect(() => {
    if (!refusal) return;
    heroRef.current?.focus();
    if (refusal.failedRung) {
      // jsdom lacks scrollIntoView; browsers carry it. Feature-detect.
      rowRefs.current
        .get(refusal.failedRung)
        ?.scrollIntoView?.({ block: 'nearest' });
    }
  }, [refusal]);

  const setRowRef = useCallback(
    (key: string) => (el: HTMLTableRowElement | null) => {
      if (el) rowRefs.current.set(key, el);
      else rowRefs.current.delete(key);
    },
    [],
  );

  const includedCount = ROW_ORDER.reduce(
    (count, key) => count + (rowValues[key].inclusive ? 1 : 0),
    0,
  );

  const onSave = useCallback(
    async (values: MarketCatalogFormValues) => {
      if (saving) return; // Double-click guard — one POST per click, never two.
      const included = ROW_ORDER.filter((key) => values.rows[key].inclusive);
      if (included.length === 0) return; // Never fires a server call with zero rows.

      // Empty/unparseable paid rows — "not yet entered" — blocked at Save
      // here, with the inline note. Floors are the server's call, never
      // re-checked.
      const invalidKeys = included.filter(
        (key) =>
          key !== 'free' &&
          parseDollarToMinor(values.rows[key].amount) === null,
      );
      if (invalidKeys.length > 0) {
        for (const key of invalidKeys) {
          setFieldError(`rows.${key}.amount`, {
            type: 'validate',
            message:
              'Enter an amount in USD, up to two decimals — e.g. 5.00 = $5.00.',
          });
        }
        document.getElementById(`amount-${invalidKeys[0]}`)?.focus();
        return;
      }

      const activeIntent = intent ?? mintSaveIntent();
      if (!intent) setIntent(activeIntent);

      setSaving(true);
      setRefusal(null);
      try {
        const batch = {
          snapshot_id: activeIntent.snapshotId,
          items: included.map((key) => ({
            rung_key: key,
            interval:
              key === 'free'
                ? MARKET_CATALOG_INTERVAL_MONTH
                : values.rows[key].interval,
            unit_amount_minor:
              key === 'free'
                ? 0
                : (parseDollarToMinor(values.rows[key].amount) ?? 0),
            currency: MARKET_CATALOG_CURRENCY_USD,
          })),
        };
        const res = await tenantJourneyApi.saveMarketCatalog(
          slug,
          batch,
          activeIntent.idempotencyKey,
        );
        if (res.accepted) {
          setReceipt({ snapshotId: res.snapshot_id });
          return;
        }
        setRefusal({
          refusalClass: res.refusal_class ?? 'transport',
          ...(res.failed_rung ? { failedRung: res.failed_rung } : {}),
        });
      } catch (err) {
        const handled = handleTenantJourneyError(err, router);
        if (handled.outcome === 'redirect') return;
        setRefusal({
          refusalClass: err instanceof JourneyApiError ? err.code : 'transport',
          ...(err instanceof JourneyApiError && err.failed_rung
            ? { failedRung: err.failed_rung }
            : {}),
        });
      } finally {
        setSaving(false);
      }
    },
    [saving, intent, slug, router, setFieldError],
  );

  // Out-of-range/garbage amounts never reach the wire; move focus to the
  // first offending row instead (the inline note renders from formState).
  const onInvalid = useCallback((submitErrors: typeof errors) => {
    const first = ROW_ORDER.find(
      (key) => key !== 'free' && submitErrors.rows?.[key]?.amount,
    );
    if (first) document.getElementById(`amount-${first}`)?.focus();
  }, []);

  const onSkipCatalogStep = useCallback(() => {
    router.push(`/tenant-onboard/add-ons?slug=${encodeURIComponent(slug)}`);
  }, [router, slug]);

  const onSaveAnother = useCallback(() => {
    setReceipt(null);
    setRefusal(null);
    reset(initialFormValues());
    setIntent(mintSaveIntent()); // Fresh intent: new snapshot_id + idempotency key.
  }, [reset]);

  // One gate for the Save button: a zero-included save never even reaches
  // validation (and never fires a request); otherwise RHF validates and
  // routes to onSave (valid) or onInvalid.
  const onSaveClick = useCallback(() => {
    const current = getValues('rows');
    const hasIncluded = ROW_ORDER.some((key) => current[key].inclusive);
    if (!hasIncluded || saving) return;
    void handleSubmit(onSave, onInvalid)();
  }, [getValues, saving, handleSubmit, onSave, onInvalid]);

  if (receipt) {
    const id = receipt.snapshotId;
    const masked = `${id.slice(0, 8)}…${id.slice(-4)}`;
    return (
      <div className={wzPage}>
        <div className={CATALOG_CONTAINER}>
          <div className={wzHeader}>
            <h1 className={wzHeaderTitle}>Market catalog</h1>
          </div>
          <div className={wzBody}>
            <div
              className="rounded-[14px] border border-slate-200 border-l-4 border-l-emerald-500 bg-white px-6 py-6 text-[14px] text-slate-800"
              role="status"
            >
              <p className="m-0 text-[15px]">
                Snapshot saved —{' '}
                <code className="font-mono text-[13px]">{masked}</code>.
                Overrides are pending mint; nothing is sellable yet.
              </p>
              <button
                type="button"
                className="mt-4 text-[13px] font-semibold text-brand underline underline-offset-2"
                onClick={onSaveAnother}
              >
                Save another
              </button>
            </div>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className={wzPage}>
      <div className={CATALOG_CONTAINER}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Market catalog</h1>
          <p className={wzHeaderSub}>
            {tenant ? (
              <>
                <code>{tenant.name}</code> · <code>{slug}</code>
                {' — '}
              </>
            ) : null}
            author the price ladder. Floors shown are minimums; the server
            enforces them. Nothing bills until you save.
          </p>
        </div>
        <div className={wzBody}>
          {error ? (
            <div className={`${wzAlert} ${wzAlertError}`} role="alert">
              {error}
            </div>
          ) : null}
          {loading ? (
            <div
              className={`${wzAlert} ${wzAlertInfo}`}
              role="status"
              aria-live="polite"
            >
              Loading your catalog…
            </div>
          ) : null}
          {tenant ? (
            <>
              {refusal ? (
                <div
                  ref={heroRef}
                  id="market-catalog-refusal-hero"
                  className={`${wzAlert} ${wzAlertError}`}
                  role="alert"
                  tabIndex={-1}
                >
                  {refusalHeroText(refusal.refusalClass, refusal.failedRung)}
                </div>
              ) : null}

              <fieldset className="rounded-[14px] border border-slate-200 p-4">
                <legend
                  id="market-ladder-legend"
                  className="px-2 text-[13px] font-bold text-slate-800"
                >
                  Price ladder — twelve rungs, pinned packet order (free →
                  consumer → provider → guardian → org)
                </legend>
                <div className="overflow-x-auto">
                  <table
                    className="w-full min-w-[980px] border-collapse text-[13px]"
                    aria-label="Market catalog price ladder — twelve rungs in pinned order"
                  >
                    <thead>
                      <tr>
                        <th
                          scope="col"
                          className="border-b-2 border-slate-200 px-3 py-2.5 text-left font-semibold text-slate-500 whitespace-nowrap"
                        >
                          Include
                        </th>
                        <th
                          scope="col"
                          className="border-b-2 border-slate-200 px-3 py-2.5 text-left font-semibold text-slate-500 whitespace-nowrap"
                        >
                          Key
                        </th>
                        <th
                          scope="col"
                          className="border-b-2 border-slate-200 px-3 py-2.5 text-left font-semibold text-slate-500 whitespace-nowrap"
                        >
                          Persona
                        </th>
                        <th
                          scope="col"
                          className="border-b-2 border-slate-200 px-3 py-2.5 text-left font-semibold text-slate-500 whitespace-nowrap"
                        >
                          Interval
                        </th>
                        <th
                          scope="col"
                          className="border-b-2 border-slate-200 px-3 py-2.5 text-left font-semibold text-slate-500 whitespace-nowrap"
                        >
                          Amount
                        </th>
                        <th
                          scope="col"
                          className="border-b-2 border-slate-200 px-3 py-2.5 text-left font-semibold text-slate-500 whitespace-nowrap"
                        >
                          Floor hint
                        </th>
                      </tr>
                    </thead>
                    <tbody>
                      {ROW_ORDER.map((key) => {
                        const row = rowValues[key];
                        const isFree = key === 'free';
                        const floorId = `floor-${key}`;
                        const floorMonthly =
                          MARKET_CATALOG_MONTHLY_FLOOR_MINOR_UNITS[key];
                        const floorForInterval =
                          row.interval === MARKET_CATALOG_INTERVAL_YEAR
                            ? MARKET_CATALOG_ANNUAL_FLOOR_MINOR_UNITS[key]
                            : floorMonthly;
                        const parsed = parseDollarToMinor(row.amount);
                        const belowFloor =
                          !isFree &&
                          parsed !== null &&
                          parsed < floorForInterval;
                        const amountError = errors.rows?.[key]?.amount;
                        const rowInvalid = amountError != null;
                        const failedRung =
                          refusal?.failedRung === key
                            ? refusal.refusalClass
                            : null;
                        const amountDescribedBy = [
                          floorId,
                          belowFloor ? `below-floor-${key}` : null,
                          rowInvalid ? `amount-invalid-${key}` : null,
                        ]
                          .filter(Boolean)
                          .join(' ');
                        const cell = isFree
                          ? `${CELL} border-t-2 border-brand bg-slate-50`
                          : CELL;
                        return (
                          <tr
                            key={key}
                            ref={setRowRef(key)}
                            className={isFree ? 'bg-slate-50' : undefined}
                          >
                            <td className={cell}>
                              <label
                                className="sr-only"
                                htmlFor={`include-${key}`}
                              >
                                Include {MARKET_CATALOG_RUNG_DISPLAY_NAME[key]}{' '}
                                ({key})
                              </label>
                              <input
                                className="h-[18px] w-[18px] cursor-pointer accent-brand"
                                type="checkbox"
                                id={`include-${key}`}
                                {...register(`rows.${key}.inclusive`)}
                              />
                            </td>
                            <td className={cell}>
                              <span
                                className="block font-semibold text-slate-900"
                                title={key}
                              >
                                {MARKET_CATALOG_RUNG_DISPLAY_NAME[key]}
                              </span>
                              <code
                                className={`${KEY_CODE} mt-0.5 inline-block`}
                              >
                                {key}
                              </code>
                              {failedRung ? (
                                <span className={FAILED_MARKER}>
                                  {failedRung}
                                </span>
                              ) : null}
                            </td>
                            <td className={cell}>
                              {isFree ? (
                                <>
                                  <label
                                    className="sr-only"
                                    htmlFor="persona-free"
                                  >
                                    Persona for free (only row with an enabled
                                    select)
                                  </label>
                                  <select
                                    className={SELECT}
                                    id="persona-free"
                                    aria-describedby={
                                      personaRefused
                                        ? 'market-catalog-field-help market-free-marker'
                                        : 'market-catalog-field-help'
                                    }
                                    {...register('persona')}
                                  >
                                    {FREE_PERSONAS.map((persona) => (
                                      <option key={persona} value={persona}>
                                        {persona}
                                      </option>
                                    ))}
                                  </select>
                                  {personaRefused ? (
                                    <span
                                      className={INLINE_MARKER}
                                      id="market-free-marker"
                                    >
                                      Free is refused for guardian and org
                                      server-side — this row will not be saved.
                                    </span>
                                  ) : null}
                                </>
                              ) : (
                                (() => {
                                  const chip = cohortChip(key);
                                  return (
                                    <span className={chip.className}>
                                      {chip.label}
                                    </span>
                                  );
                                })()
                              )}
                            </td>
                            <td className={cell}>
                              {isFree ? (
                                <>
                                  <label
                                    className="sr-only"
                                    htmlFor="interval-free"
                                  >
                                    Interval for free — locked to month
                                  </label>
                                  <select
                                    className={SELECT}
                                    id="interval-free"
                                    disabled
                                    aria-describedby="interval-free-lock"
                                    value={MARKET_CATALOG_INTERVAL_MONTH}
                                    onChange={() => undefined}
                                  >
                                    <option
                                      value={MARKET_CATALOG_INTERVAL_MONTH}
                                    >
                                      month
                                    </option>
                                  </select>
                                  <span
                                    className={LOCK_HINT}
                                    id="interval-free-lock"
                                  >
                                    <span aria-hidden="true">🔒</span> locked to
                                    month — Free is always monthly
                                  </span>
                                </>
                              ) : (
                                <>
                                  <label
                                    className="sr-only"
                                    htmlFor={`interval-${key}`}
                                  >
                                    Interval for {key}
                                  </label>
                                  <select
                                    className={SELECT}
                                    id={`interval-${key}`}
                                    {...register(`rows.${key}.interval`)}
                                  >
                                    <option
                                      value={MARKET_CATALOG_INTERVAL_MONTH}
                                    >
                                      month
                                    </option>
                                    <option
                                      value={MARKET_CATALOG_INTERVAL_YEAR}
                                    >
                                      year
                                    </option>
                                  </select>
                                </>
                              )}
                            </td>
                            <td className={cell}>
                              {isFree ? (
                                <>
                                  <label
                                    className="sr-only"
                                    htmlFor="amount-free"
                                  >
                                    Amount for free — disabled, always zero
                                  </label>
                                  <input
                                    className="w-full max-w-[140px] rounded-lg border border-slate-300 bg-slate-50 px-3 py-2 text-[13px] text-slate-500 disabled:cursor-not-allowed"
                                    type="text"
                                    inputMode="decimal"
                                    id="amount-free"
                                    value="0"
                                    disabled
                                    aria-describedby="floor-free"
                                    readOnly
                                  />
                                  <span className={LOCK_HINT}>
                                    locked to 0 — Free costs nothing
                                  </span>
                                </>
                              ) : (
                                <>
                                  <label
                                    className="sr-only"
                                    htmlFor={`amount-${key}`}
                                  >
                                    Amount for {key} — USD dollars
                                  </label>
                                  <Controller
                                    control={control}
                                    name={`rows.${key}.amount`}
                                    rules={{
                                      validate: amountValidate(key),
                                    }}
                                    render={({ field }) => (
                                      <input
                                        {...field}
                                        className={`w-full max-w-[140px] rounded-lg border bg-white px-3 py-2 text-[13px] text-slate-800 ${
                                          belowFloor || rowInvalid
                                            ? 'border-2 border-red-500'
                                            : 'border-slate-300'
                                        }`}
                                        type="text"
                                        inputMode="decimal"
                                        id={`amount-${key}`}
                                        aria-describedby={amountDescribedBy}
                                        aria-invalid={
                                          rowInvalid || belowFloor || undefined
                                        }
                                        onChange={(event) =>
                                          field.onChange(
                                            filterDollarDraft(
                                              event.target.value,
                                            ),
                                          )
                                        }
                                        onBlur={() => {
                                          field.onBlur();
                                          const current = field.value.trim();
                                          if (current === '') return;
                                          const normalized =
                                            normalizeDollarDraft(current);
                                          if (normalized !== field.value) {
                                            field.onChange(normalized);
                                          }
                                        }}
                                      />
                                    )}
                                  />
                                  {rowInvalid ? (
                                    <span
                                      className={BELOW_FLOOR_MARKER}
                                      id={`amount-invalid-${key}`}
                                    >
                                      Enter an amount in USD, up to two decimals
                                      — e.g. 5.00 = $5.00.
                                    </span>
                                  ) : null}
                                  {belowFloor && parsed !== null ? (
                                    <span
                                      className={BELOW_FLOOR_MARKER}
                                      id={`below-floor-${key}`}
                                    >
                                      <span className="mr-1 inline-block rounded border border-red-500 bg-white px-1 py-0.5 font-mono text-[11px] font-bold text-red-800">
                                        floor_escalation
                                      </span>
                                      {parsed} is below the floor for this
                                      interval — the server will refuse this row
                                      on save (UX hint; the server enforces on
                                      commit).
                                    </span>
                                  ) : null}
                                </>
                              )}
                            </td>
                            <td className={cell}>
                              <code
                                className="font-mono text-xs text-slate-700 whitespace-nowrap"
                                id={floorId}
                              >
                                {floorHint(key)}
                              </code>
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              </fieldset>

              <div
                id="market-catalog-field-help"
                className={`${wzAlert} ${wzAlertInfo} mt-4`}
                role="note"
                aria-label="Field help"
              >
                <p className="m-0 mb-2 font-semibold">
                  Field help — how this ladder works
                </p>
                <p className="m-0 mb-1.5">
                  Floor hints are minimums, not prices — the server enforces
                  them on save; the client never revalidates in lieu of the
                  server. Annual floor = exactly 10× monthly (pinned integer
                  rule). Nothing bills until you save.
                </p>
                <p className="m-0 mb-1.5">
                  <strong>Amounts.</strong> USD dollars — two decimals max: 5.00
                  = $5.00 (sent to the server as 500 minor units). Paid rows
                  start empty; Free is locked to 0.
                </p>
                <p className="m-0 mb-1.5">
                  <strong>Free refusal rule.</strong> Free is refused for
                  guardian and org personas server-side — selecting guardian or
                  org on the Free row will not be saved. (Persona values:
                  consumer | universal | guardian | org; default consumer.)
                </p>
                <p className="m-0 mb-1.5">
                  <strong>Persona column.</strong> Paid rows render a derived
                  static cohort chip computed from the rung key — never a
                  select. Only the Free row carries an enabled persona select.
                </p>
                <p className="m-0 mb-1.5">
                  <strong>Include checkboxes.</strong> Save catalog snapshot is
                  disabled while 0 rows are included and enabled at ≥1. Excluded
                  rows are not saved.
                </p>
                <p className="m-0">
                  <strong>Markers before save.</strong> A below-floor amount
                  issues a visible floor_escalation marker on that row before
                  submit — a UX hint only; enforcement happens at the server on
                  commit.
                </p>
              </div>

              <div className="mt-5 flex flex-wrap items-center justify-between gap-4">
                <span className="text-[13px] font-semibold tabular-nums text-slate-700">
                  {includedCount} of 12 rows included
                </span>
                <div className="flex flex-wrap items-center gap-3">
                  <button
                    type="button"
                    className={`${wzBtn} ${wzBtnSecondary}`}
                    onClick={onSkipCatalogStep}
                  >
                    Skip — continue to Add-ons
                  </button>
                  <button
                    type="button"
                    className={`${wzBtn} ${wzBtnPrimary}`}
                    disabled={includedCount === 0 || saving}
                    onClick={onSaveClick}
                  >
                    {saving ? 'Saving…' : 'Save catalog snapshot'}
                  </button>
                </div>
              </div>
              {includedCount === 0 ? (
                <p className={wzHelp}>No rows included — nothing to save.</p>
              ) : null}
            </>
          ) : null}
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardMarketCatalogPage() {
  return (
    <Suspense fallback={null}>
      <MarketCatalogInner />
    </Suspense>
  );
}
