// Module-level in-memory store for CRK ceremony material.
// Populated by the login ceremony; read by the booking page.
// Degrades to Phase-0 when empty.

export interface CrkStoreEntry {
  crk: Uint8Array;
  ephemeralHandle: Uint8Array;
  tenantId: string;
  sub: string;
}

let store: CrkStoreEntry | null = null;

export function getCrkStore(): CrkStoreEntry | null {
  return store;
}

export function setCrkStore(entry: CrkStoreEntry | null): void {
  store = entry;
}

export function clearCrkStore(): void {
  store = null;
}
