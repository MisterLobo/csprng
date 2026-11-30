import { createStore } from 'zustand';

export interface CrkStoreEntry {
  crk: Uint8Array;
  ephemeralHandle: Uint8Array;
  tenantId: string;
  sub: string;
  wrappedKey: Uint8Array;
  wrappedNonce: Uint8Array;
  kekSalt: Uint8Array;
}

export interface CrkStoreState {
  entry: CrkStoreEntry | null;
  setEntry: (entry: CrkStoreEntry | null) => void;
  clear: () => void;
}

// Module-level (global) in-memory store for CRK ceremony material.
// Populated by the login ceremony; read by the booking page.
// Degrades to Phase-0 when empty.
export const crkStore = createStore<CrkStoreState>((set) => ({
  entry: null,
  setEntry: (entry) => set({ entry }),
  clear: () => set({ entry: null }),
}));

export function getCrkStore(): CrkStoreEntry | null {
  return crkStore.getState().entry;
}

export function setCrkStore(entry: CrkStoreEntry | null): void {
  crkStore.getState().setEntry(entry);
}

export function clearCrkStore(): void {
  crkStore.getState().clear();
}
