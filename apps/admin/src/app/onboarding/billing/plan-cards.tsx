'use client';

/**
 * TKT-316z — plan-class cards for the billing rail (presentational).
 *
 * Exactly three classes render — Pro, Scale, Enterprise — with
 * Enterprise admitting at two cadences (monthly/annual). Every price
 * cell is fed only from `verdict='verified'` plan_prices rows; a
 * missing verified row renders the honest "not yet reconciled"
 * state. Never a hardcoded amount, never Starter/Free, never a Stripe
 * artefact (R18/R19).
 */

import { clsx } from 'clsx';
import {
  PLAN_CLASS_OPTIONS,
  formatMinor,
  planKeyForClass,
  priceFor,
  type EnterpriseCadence,
  type PlanClass,
  type PlanPriceRow,
} from './plan-catalog';
import {
  wzPlanCard,
  wzPlanCards,
  wzPlanName,
  wzPlanPeriod,
  wzPlanPrice,
} from '../wizard-ui';

export interface PlanCardsProps {
  /** The rows the renderer is allowed to see (page passes them through). */
  readonly rows: readonly PlanPriceRow[];
  /** Selected class. */
  readonly planClass: PlanClass;
  /** Enterprise cadence — ignored by Pro/Scale. */
  readonly cadence: EnterpriseCadence;
  /** Select a class (and, for Enterprise, its default cadence). */
  readonly onSelectClass: (planClass: PlanClass) => void;
  /** Select the Enterprise cadence. */
  readonly onSelectCadence: (cadence: EnterpriseCadence) => void;
}

function PriceCell({ row }: { readonly row: PlanPriceRow | null }) {
  if (!row || row.unit_amount_minor == null) {
    return (
      <>
        <div className={wzPlanPrice}>Not yet reconciled</div>
        <div className={wzPlanPeriod}>
          prices appear once the catalogue reconciles
        </div>
      </>
    );
  }
  const interval = row.interval === 'month' ? 'month' : 'year';
  return (
    <>
      <div
        className={wzPlanPrice}
        data-unit-amount-minor={String(row.unit_amount_minor)}
        data-currency={row.currency ?? undefined}
        data-interval={interval}
      >
        {formatMinor(row.unit_amount_minor, row.currency ?? 'usd')}
      </div>
      <div className={wzPlanPeriod}>per {interval}</div>
    </>
  );
}

export function PlanCards({
  rows,
  planClass,
  cadence,
  onSelectClass,
  onSelectCadence,
}: PlanCardsProps) {
  return (
    <div className={wzPlanCards} role="group" aria-label="Billing plans">
      {PLAN_CLASS_OPTIONS.map((option) => {
        const key = planKeyForClass(option, cadence);
        const row = priceFor(rows, key);
        const selected = planClass === option;
        return (
          <div key={option} className={wzPlanCard(selected)}>
            <button
              type="button"
              className="block w-full text-left"
              aria-pressed={selected}
              data-plan-key={key}
              onClick={() => onSelectClass(option)}
            >
              <div className={wzPlanName}>{option}</div>
              <PriceCell row={row} />
            </button>
            {option === 'Enterprise' ? (
              <div
                role="group"
                aria-label="Enterprise cadence"
                className="mt-3 flex gap-2"
              >
                {(['monthly', 'annual'] as const).map((optionCadence) => {
                  const active = cadence === optionCadence;
                  return (
                    <button
                      key={optionCadence}
                      type="button"
                      aria-pressed={active}
                      data-cadence={optionCadence}
                      className={clsx(
                        'rounded-md border px-3 py-1 text-xs font-medium transition-colors',
                        active
                          ? 'border-brand bg-brand/10 text-brand'
                          : 'border-slate-200 text-slate-600 hover:border-brand hover:text-brand',
                      )}
                      onClick={() => {
                        onSelectClass('Enterprise');
                        onSelectCadence(optionCadence);
                      }}
                    >
                      {optionCadence === 'monthly' ? 'Monthly' : 'Annual'}
                    </button>
                  );
                })}
              </div>
            ) : null}
          </div>
        );
      })}
    </div>
  );
}
