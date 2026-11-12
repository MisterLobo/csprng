/**
 * Feature-local bounded store (ADR-034 D1): bounded ephemeral UI state for
 * the stripe payout/settlement selectors — a per-instance pair of select
 * values, created per component instance and dying with it. The three
 * masked-secret reveal toggles are deliberately NOT in this store: they are
 * DOM-imperative (constant `type="password"` re-applied on any re-render by
 * React 19), which is the one reason that class of ephemeral state stays
 * outside this affordance's store. This store holds NO tenant field, NO
 * token, NO secret, NO server response, is never persisted, and never sent
 * over the network (D6); the page persists nothing regardless.
 */
import { createStore } from 'zustand';

export interface StripeUiState {
  payout: 'transfer' | 'platform-balance';
  settlement: 'connected-account' | 'platform';
  setPayout: (value: StripeUiState['payout']) => void;
  setSettlement: (value: StripeUiState['settlement']) => void;
  reset: () => void;
}

export const createStripeUiStore = () =>
  createStore<StripeUiState>((set) => ({
    payout: 'transfer',
    settlement: 'connected-account',
    setPayout: (value) => set({ payout: value }),
    setSettlement: (value) => set({ settlement: value }),
    reset: () => set({ payout: 'transfer', settlement: 'connected-account' }),
  }));
