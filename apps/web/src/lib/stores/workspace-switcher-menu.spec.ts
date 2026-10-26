import { createWorkspaceSwitcherMenuStore } from '@/lib/stores/workspace-switcher-menu';

describe('WorkspaceSwitcher menu store (TKT-168)', () => {
  it('starts closed and toggles', () => {
    const store = createWorkspaceSwitcherMenuStore();
    expect(store.getState().open).toBe(false);
    store.getState().toggle();
    expect(store.getState().open).toBe(true);
    store.getState().setOpen(false);
    expect(store.getState().open).toBe(false);
  });

  it('is instance-scoped (separate stores do not leak)', () => {
    const a = createWorkspaceSwitcherMenuStore();
    const b = createWorkspaceSwitcherMenuStore();
    a.getState().setOpen(true);
    expect(b.getState().open).toBe(false);
  });

  it('holds only menu state (no tenant/token fields)', () => {
    const store = createWorkspaceSwitcherMenuStore();
    const keys = Object.keys(store.getState());
    expect(keys.sort()).toEqual(['open', 'setOpen', 'toggle'].sort());
  });
});
