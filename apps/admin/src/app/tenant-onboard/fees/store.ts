/**
 * Feature-local bounded store (ADR-034 D1/D6): the booking-fee stub's four
 * mutually-coupled values — fee application, fee kind, fee value, and the
 * stub notice string — instance-scoped to the page and dying with it.
 * Holds NO tenant data, NO token, NO server response; nothing persisted,
 * nothing sent over the network (D6). TKT-316f flips the page to the live
 * fee config; until then this store is the only owner of the values.
 */
import { useState } from 'react';
import { createStore as newUiStore, useStore } from 'zustand';

/** Closed option sets (ADR-012f D4) — no bare literals at call sites. */
export const FEE_APPLICATIONS = ['commission', 'surcharge'] as const;
export type FeeApplication = (typeof FEE_APPLICATIONS)[number];
export const FEE_KINDS = ['fixed', 'percent'] as const;
export type FeeKind = (typeof FEE_KINDS)[number];

/** Pinned stub notice — verbatim; names TKT-316f as the live-wire ticket. */
export const FEE_STUB_NOTICE =
  'Not persisted — TKT-316f wires this to the live fee config (this page is the stub).';

/** Human-unit input bounds; the wire carries integer minor units. */
const MAX_PERCENT_VALUE = 100;
const MAX_FIXED_VALUE = 999_999_999.99;
const MAX_FIXED_MINOR = 99_999_999_999;
const MAX_PERCENT_MINOR = 10_000;

/** Human-major units -> exact integer minor units at the wire seam (ADR-012f). */
export function toFeeMinorUnits(value: number, kind: FeeKind): number {
  const minor = Math.round(value * 100);
  if (!Number.isSafeInteger(minor) || minor < 0) {
    throw new RangeError('fee minor units must be a non-negative safe integer');
  }
  const bound = kind === 'percent' ? MAX_PERCENT_MINOR : MAX_FIXED_MINOR;
  if (minor > bound) {
    throw new RangeError(`fee minor units must be at most ${bound}`);
  }
  return minor;
}

/** Integer minor units -> display text. Percent is NEVER currency-formatted. */
export function toFeeDisplay(minor: number, kind: FeeKind): string {
  if (!Number.isSafeInteger(minor) || minor < 0) {
    throw new RangeError('fee minor units must be a non-negative safe integer');
  }
  const major = (minor / 100).toFixed(2);
  return kind === 'percent' ? `${major}%` : `$${major}`;
}

export interface FinanceUiState {
  application: FeeApplication;
  kind: FeeKind;
  value: number;
  notice: string;
  setApplication: (value: FeeApplication) => void;
  setKind: (value: FeeKind) => void;
  setValue: (value: number) => void;
  reset: () => void;
}

function normalizeFeeValue(value: number, kind: FeeKind): number {
  if (!Number.isFinite(value)) return 0;
  if (kind === 'percent') {
    return Math.min(MAX_PERCENT_VALUE, Math.max(0, value));
  }
  const clamped = Math.min(MAX_FIXED_VALUE, Math.max(0, value));
  return Math.round(clamped * 100) / 100;
}

export const createFinanceUiStore = () =>
  newUiStore<FinanceUiState>((set) => ({
    application: 'commission',
    kind: 'percent',
    value: 0,
    notice: FEE_STUB_NOTICE,
    setApplication: (value) => set({ application: value }),
    setKind: (value) =>
      set((state) => ({
        kind: value,
        value: normalizeFeeValue(state.value, value),
      })),
    setValue: (value) =>
      set((state) => ({ value: normalizeFeeValue(value, state.kind) })),
    reset: () => set({ application: 'commission', kind: 'percent', value: 0 }),
  }));

/** Instance-scoped hook — one store per page instance, never module-level. */
export function useFinanceUiStore() {
  const [store] = useState(() => createFinanceUiStore());
  return useStore(store, (state) => state);
}
