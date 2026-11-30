import { createStore } from 'zustand';

export interface WorkspaceSwitcherMenuState {
  open: boolean;
  setOpen: (open: boolean) => void;
  toggle: () => void;
}

// Feature-local, instance-scoped store: menu open/close only. No tenant data,
// tokens, or server responses are stored here (TKT-168).
export function createWorkspaceSwitcherMenuStore() {
  return createStore<WorkspaceSwitcherMenuState>((set) => ({
    open: false,
    setOpen: (open) => set({ open }),
    toggle: () => set((state) => ({ open: !state.open })),
  }));
}
