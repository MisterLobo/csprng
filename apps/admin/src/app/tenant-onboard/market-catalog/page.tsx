'use client';

/**
 * Tenant-admin onboard — Market catalogue (TKT-316q).
 *
 * The tenant-admin catalogue authoring wizard. Renders the twelve ratified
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
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzHelp,
  wzPage,
} from '@/app/onboarding/wizard-ui';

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

/** USD minor units: integer digits only. Never stripped, never coerced. */
const AMOUNT_PATTERN = /^-?\d+$/;

interface RowState {
  included: boolean;
  interval: MarketCatalogInterval;
  amount: string;
  /** Client-side-only marker: the input does not parse as an integer. */
  invalid: boolean;
}

function initialRows(): Record<MarketCatalogRungKey, RowState> {
  const out = {} as Record<MarketCatalogRungKey, RowState>;
  for (const key of ROW_ORDER) {
    out[key] = {
      included: DEFAULT_INCLUDED.has(key),
      interval: MARKET_CATALOG_INTERVAL_MONTH,
      amount: '',
      invalid: false,
    };
  }
  return out;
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

/** Integer parse of the raw input; `null` when not a plain integer. */
function parseUnitAmountMinor(raw: string): number | null {
  const trimmed = raw.trim();
  if (!AMOUNT_PATTERN.test(trimmed)) return null;
  const value = Number.parseInt(trimmed, 10);
  return Number.isSafeInteger(value) ? value : null;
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
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams?.get('slug')?.trim() ?? '';

  const [tenant, setTenant] = useState<TenantDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [rows, setRows] = useState<Record<MarketCatalogRungKey, RowState>>(() =>
    initialRows(),
  );
  const [freePersona, setFreePersona] = useState<FreePersona>('consumer');
  const [intent, setIntent] = useState<SaveIntent | null>(null);
  const [saving, setSaving] = useState(false);
  const [refusal, setRefusal] = useState<RefusalState | null>(null);
  const [receipt, setReceipt] = useState<{ snapshotId: string } | null>(null);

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
    (count, key) => count + (rows[key].included ? 1 : 0),
    0,
  );

  const updateRow = useCallback(
    (key: MarketCatalogRungKey, patch: Partial<RowState>) => {
      setRows((current) => ({
        ...current,
        [key]: { ...current[key], ...patch },
      }));
    },
    [],
  );

  const onAmountBlur = useCallback(
    (key: MarketCatalogRungKey) => {
      const raw = rows[key].amount;
      // An empty amount is "not yet entered" — blocked at Save time, never here.
      updateRow(key, {
        invalid: raw.trim().length > 0 && parseUnitAmountMinor(raw) === null,
      });
    },
    [rows, updateRow],
  );

  const onSave = useCallback(async () => {
    if (saving) return; // Double-click guard — one POST per click, never two.
    const included = ROW_ORDER.filter((key) => rows[key].included);
    if (included.length === 0) return; // Never fires a server call with zero rows.

    // Wire-shape gate only (integer minor units). Floors are the server's call.
    const invalidKeys = included.filter(
      (key) =>
        key !== 'free' && parseUnitAmountMinor(rows[key].amount) === null,
    );
    if (invalidKeys.length > 0) {
      setRows((current) => {
        const next = { ...current };
        for (const key of invalidKeys)
          next[key] = { ...next[key], invalid: true };
        return next;
      });
      const first = invalidKeys[0];
      document.getElementById(`amount-${first}`)?.focus();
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
            key === 'free' ? MARKET_CATALOG_INTERVAL_MONTH : rows[key].interval,
          unit_amount_minor:
            key === 'free' ? 0 : (parseUnitAmountMinor(rows[key].amount) ?? 0),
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
  }, [saving, rows, intent, slug, router]);

  const onSaveAnother = useCallback(() => {
    setReceipt(null);
    setRefusal(null);
    setRows(initialRows());
    setFreePersona('consumer');
    setIntent(mintSaveIntent()); // Fresh intent: new snapshot_id + idempotency key.
  }, []);

  if (receipt) {
    const id = receipt.snapshotId;
    const masked = `${id.slice(0, 8)}…${id.slice(-4)}`;
    return (
      <div className={wzPage}>
        <div className={CATALOG_CONTAINER}>
          <div className={wzHeader}>
            <h1 className={wzHeaderTitle}>Market catalogue</h1>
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
          <h1 className={wzHeaderTitle}>Market catalogue</h1>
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
              Loading your catalogue…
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
                    aria-label="Market catalogue price ladder — twelve rungs in pinned order"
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
                        const row = rows[key];
                        const isFree = key === 'free';
                        const floorId = `floor-${key}`;
                        const floorMonthly =
                          MARKET_CATALOG_MONTHLY_FLOOR_MINOR_UNITS[key];
                        const floorForInterval =
                          row.interval === MARKET_CATALOG_INTERVAL_YEAR
                            ? MARKET_CATALOG_ANNUAL_FLOOR_MINOR_UNITS[key]
                            : floorMonthly;
                        const parsed = parseUnitAmountMinor(row.amount);
                        const belowFloor =
                          !isFree &&
                          parsed !== null &&
                          parsed < floorForInterval;
                        const failedRung =
                          refusal?.failedRung === key
                            ? refusal.refusalClass
                            : null;
                        const amountDescribedBy = [
                          floorId,
                          belowFloor ? `below-floor-${key}` : null,
                          row.invalid ? `amount-invalid-${key}` : null,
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
                                Include {key}
                              </label>
                              <input
                                className="h-[18px] w-[18px] cursor-pointer accent-brand"
                                type="checkbox"
                                id={`include-${key}`}
                                checked={row.included}
                                onChange={(event) =>
                                  updateRow(key, {
                                    included: event.target.checked,
                                  })
                                }
                              />
                            </td>
                            <td className={cell}>
                              <code className={KEY_CODE}>{key}</code>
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
                                    value={freePersona}
                                    aria-describedby="market-catalog-field-help market-free-marker"
                                    onChange={(event) =>
                                      setFreePersona(
                                        event.target.value as FreePersona,
                                      )
                                    }
                                  >
                                    {FREE_PERSONAS.map((persona) => (
                                      <option key={persona} value={persona}>
                                        {persona}
                                      </option>
                                    ))}
                                  </select>
                                  <span
                                    className={INLINE_MARKER}
                                    id="market-free-marker"
                                  >
                                    Free is refused for guardian and org
                                    server-side — this row will not be saved.
                                  </span>
                                  <span className={LOCK_HINT}>
                                    pinned inline marker — renders when
                                    guardian|org is selected on the Free row
                                    (default: consumer)
                                  </span>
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
                                    value={row.interval}
                                    onChange={(event) =>
                                      updateRow(key, {
                                        interval: event.target
                                          .value as MarketCatalogInterval,
                                      })
                                    }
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
                                  <div className="flex max-w-[140px] items-stretch">
                                    <span
                                      aria-hidden="true"
                                      className="inline-flex items-center rounded-l-lg border border-r-0 border-slate-300 bg-slate-50 px-2.5 text-[13px] font-semibold text-slate-500"
                                    >
                                      $
                                    </span>
                                    <input
                                      className="w-full rounded-l-none rounded-r-lg border border-slate-300 bg-slate-50 px-3 py-2 text-[13px] text-slate-500 disabled:cursor-not-allowed"
                                      type="text"
                                      inputMode="numeric"
                                      id="amount-free"
                                      value="0"
                                      disabled
                                      aria-describedby="floor-free"
                                    />
                                  </div>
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
                                    Amount for {key} — USD minor units
                                  </label>
                                  <div className="flex max-w-[140px] items-stretch">
                                    <span
                                      aria-hidden="true"
                                      className="inline-flex items-center rounded-l-lg border border-r-0 border-slate-300 bg-slate-50 px-2.5 text-[13px] font-semibold text-slate-500"
                                    >
                                      $
                                    </span>
                                    <input
                                      className={`w-full rounded-l-none rounded-r-lg border bg-white px-3 py-2 text-[13px] text-slate-800 ${
                                        belowFloor || row.invalid
                                          ? 'border-2 border-red-500'
                                          : 'border-slate-300'
                                      }`}
                                      type="text"
                                      inputMode="decimal"
                                      id={`amount-${key}`}
                                      value={row.amount}
                                      aria-describedby={amountDescribedBy}
                                      aria-invalid={
                                        row.invalid || belowFloor || undefined
                                      }
                                      onChange={(event) =>
                                        updateRow(key, {
                                          amount: event.target.value,
                                          invalid: false,
                                        })
                                      }
                                      onBlur={() => onAmountBlur(key)}
                                    />
                                  </div>
                                  {row.invalid ? (
                                    <span
                                      className={BELOW_FLOOR_MARKER}
                                      id={`amount-invalid-${key}`}
                                    >
                                      Enter a whole number of cents (minor
                                      units) — e.g. 500 = $5.00.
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
                  <strong>Amounts.</strong> USD, integer minor units (cents):
                  500 = $5.00. Paid rows start empty; Free is locked to 0.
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
                  <strong>Include checkboxes.</strong> Save catalogue snapshot
                  is disabled while 0 rows are included and enabled at ≥1.
                  Excluded rows are not saved.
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
                <button
                  type="button"
                  className={`${wzBtn} ${wzBtnPrimary}`}
                  disabled={includedCount === 0 || saving}
                  onClick={() => {
                    void onSave();
                  }}
                >
                  {saving ? 'Saving…' : 'Save catalogue snapshot'}
                </button>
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
