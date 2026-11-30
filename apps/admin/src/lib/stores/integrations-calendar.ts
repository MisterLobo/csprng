/**
 * Feature-local bounded store (ADR-034 D1): bounded ephemeral UI state for
 * the calendar affordance — the three Add-to-Calendar toggles — created per
 * component instance and dying with it; it holds NO tenant field, NO token,
 * NO server response, and is never persisted or transmitted (D6). The page
 * persists nothing regardless; this store gives the affordance one owner and
 * one reset point instead of a spread of component-local useStates.
 */
import { createStore } from 'zustand';

export type CalendarAddKey = 'googleAdd' | 'appleAdd' | 'outlookAdd';

export interface CalendarUiState {
  googleAdd: boolean;
  appleAdd: boolean;
  outlookAdd: boolean;
  toggle: (key: CalendarAddKey) => void;
  reset: () => void;
}

export const createCalendarUiStore = () =>
  createStore<CalendarUiState>((set) => ({
    googleAdd: true,
    appleAdd: true,
    outlookAdd: false,
    toggle: (key) => set((s) => ({ ...s, [key]: !s[key] })),
    reset: () => set({ googleAdd: true, appleAdd: true, outlookAdd: false }),
  }));
