/**
 * TKT-277e — wizard draft state (tab-scoped sessionStorage draft +
 * stable idempotency keys, TKT-049 Slice D).
 *
 * Deterministic: jsdom sessionStorage is per-test isolated; no network.
 */
import {
  clearWizardDraft,
  loadWizardDraft,
  saveWizardDraft,
  stableIdempotencyKey,
} from './wizard-state';

describe('wizard draft', () => {
  beforeEach(() => {
    clearWizardDraft();
  });

  afterEach(() => {
    clearWizardDraft();
  });

  it('round-trips a draft through session storage', () => {
    saveWizardDraft({ slug: 'acme', name: 'Acme', plan: 'Pro' });
    expect(loadWizardDraft()).toEqual({
      slug: 'acme',
      name: 'Acme',
      plan: 'Pro',
    });
  });

  it('rejects a draft with no slug (fail-closed to absent)', () => {
    window.sessionStorage.setItem(
      'csprng.wizard',
      JSON.stringify({ name: 'No slug' }),
    );
    expect(loadWizardDraft()).toBeNull();
  });

  it('treats a corrupt draft as absent instead of throwing', () => {
    window.sessionStorage.setItem('csprng.wizard', 'not-json{');
    expect(() => loadWizardDraft()).not.toThrow();
    expect(loadWizardDraft()).toBeNull();
  });

  it('clearing removes the draft', () => {
    saveWizardDraft({ slug: 'acme' });
    clearWizardDraft();
    expect(loadWizardDraft()).toBeNull();
  });
});

describe('stableIdempotencyKey (T4 double-submit guard)', () => {
  beforeEach(() => {
    clearWizardDraft();
  });

  afterEach(() => {
    clearWizardDraft();
  });

  it('returns the same key for repeated calls with the same (slug, operation)', () => {
    const first = stableIdempotencyKey('acme', 'createTenant');
    const second = stableIdempotencyKey('acme', 'createTenant');
    expect(second).toBe(first);
    expect(first.length).toBeGreaterThan(0);
  });

  it('mints distinct keys per operation', () => {
    const a = stableIdempotencyKey('acme', 'createTenant');
    const b = stableIdempotencyKey('acme', 'completeTenant');
    expect(b).not.toBe(a);
  });

  it('does not carry one tenant draft into another tenant slug', () => {
    const acmeKey = stableIdempotencyKey('acme', 'createTenant');
    const globexKey = stableIdempotencyKey('globex', 'createTenant');
    expect(globexKey).not.toBe(acmeKey);
    expect(loadWizardDraft()?.slug).toBe('globex');
  });
});
