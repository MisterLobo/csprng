/**
 * Wizard draft state (TKT-049 Slice D).
 *
 * Tab-scoped draft so T1→T4 navigation survives reloads without putting
 * tenant identity in the URL beyond the `{slug}` lookup key. Canonical
 * identity stays `tenants.id` server-side; the slug here is a lookup key
 * only (Step 1 contract freeze). Cleared on completion/abandonment.
 */

const STORAGE_KEY = 'csprng.wizard';

export interface WizardDraft {
  slug: string;
  tenantId?: string;
  name?: string;
  adminEmail?: string;
  plan?: string;
  /** Stable Idempotency-Key per (slug, operation) for replay-safe retries. */
  idempotencyKeys?: Record<string, string>;
  /** TKT-316z — the team step's forward/skip act records completion; the
   *  contract step renders only when this is true (never pre-team). */
  teamStepConfirmed?: boolean;
}

function storage(): Storage | null {
  try {
    if (typeof window !== 'undefined' && window.sessionStorage) {
      return window.sessionStorage;
    }
  } catch {
    // SSR / blocked storage — callers treat as absent.
  }
  return null;
}

export function loadWizardDraft(): WizardDraft | null {
  const raw = storage()?.getItem(STORAGE_KEY);
  if (!raw) return null;
  try {
    const parsed = JSON.parse(raw) as WizardDraft;
    if (typeof parsed.slug === 'string' && parsed.slug.length > 0)
      return parsed;
  } catch {
    // Corrupt draft — treat as absent.
  }
  return null;
}

export function saveWizardDraft(draft: WizardDraft): void {
  storage()?.setItem(STORAGE_KEY, JSON.stringify(draft));
}

export function clearWizardDraft(): void {
  storage()?.removeItem(STORAGE_KEY);
}

function newKey(): string {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) {
    return crypto.randomUUID();
  }
  return `${Date.now()}-${Math.floor(Math.random() * 1e9)}`;
}

/**
 * Return the stable idempotency key for a wizard mutation, minting and
 * persisting it on first use so re-clicks replay instead of duplicating
 * (T4 double-submit guard; contract replays return the original body).
 */
export function stableIdempotencyKey(slug: string, operation: string): string {
  const draft = loadWizardDraft();
  const keys = draft?.idempotencyKeys ?? {};
  const existing = draft?.slug === slug ? keys[operation] : undefined;
  if (existing) return existing;
  const fresh = newKey();
  saveWizardDraft({
    slug,
    tenantId: draft?.slug === slug ? draft?.tenantId : undefined,
    name: draft?.slug === slug ? draft?.name : undefined,
    adminEmail: draft?.slug === slug ? draft?.adminEmail : undefined,
    plan: draft?.slug === slug ? draft?.plan : undefined,
    idempotencyKeys:
      draft?.slug === slug
        ? { ...keys, [operation]: fresh }
        : { [operation]: fresh },
  });
  return fresh;
}
