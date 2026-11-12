/**
 * Booking-fee bounded store (ADR-034 D1): four mutually-coupled values —
 * application mode, value kind, numeric value, notice string. Instance-scoped,
 * dies with the component, holds NO tenant data, NO token, NO server response,
 * nothing persisted (D6). The page fetches nothing regardless.
 */
import { createStore } from 'zustand';

export type FeeApplication = 'commission' | 'surcharge';
export type FeeKind = 'percent' | 'fixed';

export interface FeesUiState {
  application: FeeApplication;
  kind: FeeKind;
  value: number;
  notice: string;
  setApplication: (v: FeeApplication) => void;
  setKind: (v: FeeKind) => void;
  setValue: (v: number) => void;
  setNotice: (v: string) => void;
  reset: () => void;
}

export const createFeesUiStore = () =>
  createStore<FeesUiState>((set) => ({
    application: 'commission',
    kind: 'percent',
    value: 0,
    notice: '',
    setApplication: (v) => set({ application: v }),
    setKind: (v) => set({ kind: v }),
    setValue: (v) => set({ value: Math.max(0, v) }),
    setNotice: (v) => set({ notice: v }),
    reset: () => set({ application: 'commission', kind: 'percent', value: 0 }),
  }));
