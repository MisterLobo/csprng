/**
 * C2 provider cards — the TKT-051b card contract.
 *
 * Extracted from `page-pipeline-demo.tsx` (TKT-290a) as a MOVE, not a
 * rewrite. The rendered markup, the `data-testid` attributes
 * (`provider-cards`, `provider-card`, `provider-name`,
 * `provider-availability`), the `aria-label`, the `'Availability
 * unknown'` fallback and the `EMPTY_STATE_MESSAGE` are all
 * byte-identical to what the page rendered before the extraction — the
 * page spec's existing DOM assertions keep passing against this
 * component unchanged.
 *
 * Why the extraction exists: the card's rendering is a contract of its
 * own, and it needs a file of its own so the slice that renders the
 * bookable availability (TKT-290c) edits this file — and never
 * `page-pipeline-demo.tsx`, which carries the page's transport wiring.
 */

/** C2 provider card — TKT-051b card contract: name + availability indicator. */
export interface ProviderCard {
  readonly name: string;
  readonly availability: string;
}

/** Explicit empty state — a both-down page is never blank. */
export const EMPTY_STATE_MESSAGE =
  'No providers are available right now. Please try again shortly.';

/** Unwrap the provider list from either response shape (stub adapter). */
function extractList(raw: unknown): unknown[] {
  if (Array.isArray(raw)) return raw;
  if (typeof raw === 'object' && raw !== null) {
    const providers = (raw as { providers?: unknown }).providers;
    if (Array.isArray(providers)) return providers;
  }
  return [];
}

/** Adopt only well-formed entries; malformed entries are dropped, never rendered. */
export function toProviderCards(raw: unknown): ProviderCard[] {
  const cards: ProviderCard[] = [];
  for (const entry of extractList(raw)) {
    if (typeof entry !== 'object' || entry === null) continue;
    const name = (entry as { name?: unknown }).name;
    if (typeof name !== 'string' || name.trim() === '') continue;
    const availability = (entry as { availability?: unknown }).availability;
    cards.push({
      name,
      availability:
        typeof availability === 'string' && availability.trim() !== ''
          ? availability
          : 'Availability unknown',
    });
  }
  return cards;
}

export interface ProviderCardsProps {
  /** The parsed cards to render — an empty list renders the empty state. */
  readonly cards: readonly ProviderCard[];
}

/**
 * The card list: the `<ul>` of provider cards, or the explicit empty
 * state when there is nothing to show. A both-down page is never blank.
 */
export function ProviderCards({ cards }: ProviderCardsProps) {
  if (cards.length === 0) {
    return (
      <p
        data-testid="empty-state"
        role="status"
        className="mt-4 rounded-lg bg-slate-50 px-4 py-3 text-xs text-slate-600 dark:bg-slate-800 dark:text-slate-300"
      >
        {EMPTY_STATE_MESSAGE}
      </p>
    );
  }

  return (
    <ul
      data-testid="provider-cards"
      className="mt-4 grid gap-3 sm:grid-cols-2"
      aria-label="Providers"
    >
      {cards.map((card) => (
        <li
          key={card.name}
          data-testid="provider-card"
          className="rounded-xl border border-slate-200 bg-white px-4 py-3 shadow-sm dark:border-slate-700 dark:bg-slate-900"
        >
          <div
            data-testid="provider-name"
            className="text-sm font-semibold text-slate-800 dark:text-slate-100"
          >
            {card.name}
          </div>
          <div
            data-testid="provider-availability"
            className="mt-1 text-xs text-slate-500 dark:text-slate-400"
          >
            {card.availability}
          </div>
        </li>
      ))}
    </ul>
  );
}
