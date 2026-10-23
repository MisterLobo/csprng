/**
 * C2 provider cards — the TKT-051b card contract.
 *
 * Extracted from `page-pipeline-demo.tsx` (TKT-290a) as a MOVE, not a
 * rewrite. The rendered markup, the `data-testid` attributes
 * (`provider-cards`, `provider-card`, `provider-name`,
 * `provider-availability`), the `aria-label` and the `EMPTY_STATE_MESSAGE`
 * are all byte-identical to what the page rendered before the extraction.
 *
 * TKT-290c — the card renders the provider's BOOKABLE availability. The
 * gateway sends `{state, slot_count, slots[]}` on every card (TKT-290b),
 * so the parser reads that object instead of a pre-rendered string, and
 * the card renders exactly one of three pinned lines:
 *
 *   `available`   → `Next available: ` + the next slot's absolute date-time
 *   `unavailable` → `No open slots in the search window`
 *   `unknown`     → `Availability unknown`
 *
 * `unavailable` is a VERIFIED NEGATIVE (availability was read and
 * nothing is free); `unknown` is an ABSENCE OF EVIDENCE (it could not
 * be read). They are different facts and never share a rendering.
 *
 * The parse is fail-safe in ONE direction: a missing or malformed
 * availability, a `state` outside the three known values, an
 * `available` state with no slot, and a `start_utc` that does not parse
 * all read as `unknown` — never a crash, never an `Invalid Date`. The
 * card is NEVER dropped for a broken availability: the NAME is the only
 * guard that drops a card.
 *
 * The DOM contract does not change — only the text inside
 * `provider-availability` changes. The slot list itself is not rendered.
 */

/**
 * One bookable slot on a provider card — instants only. Never a hold id,
 * a block name, a reason, or a booking status.
 */
export interface ProviderSlot {
  readonly start_utc: string;
  readonly end_utc: string;
}

/**
 * The card's bookable-availability state.
 *
 * - `available` — at least one bookable slot exists in the window.
 * - `unavailable` — availability WAS read and there is NO bookable slot.
 * - `unknown` — availability could NOT be read.
 *
 * The first two are verified facts and the third is an absence of
 * evidence; they must never be conflated.
 */
export type ProviderAvailabilityState = 'available' | 'unavailable' | 'unknown';

/** Bookable availability for one provider, inside the search window. */
export interface ProviderAvailability {
  /** The state — see {@link ProviderAvailabilityState}. */
  readonly state: ProviderAvailabilityState;
  /** Total bookable slots in the window, BEFORE the wire cap. */
  readonly slot_count: number;
  /** The bookable slots, earliest first, at most 5. */
  readonly slots: readonly ProviderSlot[];
}

/**
 * C2 provider card — TKT-051b card contract: the provider's name and its
 * bookable availability.
 */
export interface ProviderCard {
  readonly name: string;
  readonly availability: ProviderAvailability;
  readonly provider_id: string;
}

/** Explicit empty state — a both-down page is never blank. */
export const EMPTY_STATE_MESSAGE =
  'No providers are available right now. Please try again shortly.';

/** The pinned line for a verified negative — availability was read, nothing is free. */
export const UNAVAILABLE_LINE = 'No open slots in the search window';

/** The pinned line for an absence of evidence — the string already shipped. */
export const UNKNOWN_LINE = 'Availability unknown';

/** The pinned prefix for a verified booking opportunity. */
export const NEXT_AVAILABLE_PREFIX = 'Next available: ';

/** Unwrap the provider list from either response shape (stub adapter). */
function extractList(raw: unknown): unknown[] {
  if (Array.isArray(raw)) return raw;
  if (typeof raw === 'object' && raw !== null) {
    const providers = (raw as { providers?: unknown }).providers;
    if (Array.isArray(providers)) return providers;
  }
  return [];
}

/** The fail-safe availability — availability could not be read. */
function unknownAvailability(): ProviderAvailability {
  return { state: 'unknown', slot_count: 0, slots: [] };
}

/**
 * Read the slot list — `null` when the list is malformed.
 *
 * A slot is well-formed when both of its instants are STRINGS. Whether an
 * instant is a valid date is a RENDERING concern, not a parse concern: an
 * unparseable `start_utc` must stay `slots[0]`, so the renderer can refuse
 * to render it rather than silently rendering the slot behind it.
 */
function toSlots(raw: unknown): readonly ProviderSlot[] | null {
  if (!Array.isArray(raw)) return null;
  const slots: ProviderSlot[] = [];
  for (const item of raw) {
    if (typeof item !== 'object' || item === null || Array.isArray(item)) {
      return null;
    }
    const start = (item as { start_utc?: unknown }).start_utc;
    const end = (item as { end_utc?: unknown }).end_utc;
    if (typeof start !== 'string' || typeof end !== 'string') return null;
    slots.push({ start_utc: start, end_utc: end });
  }
  return slots;
}

/**
 * Read the gateway's availability object — fail-safe in ONE direction.
 *
 * A missing or malformed object, a `state` outside the three known
 * values, and a slot list that is not a list of well-formed slots all read
 * as `unknown`: an absence of evidence, never a crash and never a card
 * that is dropped.
 */
export function toAvailability(raw: unknown): ProviderAvailability {
  if (typeof raw !== 'object' || raw === null || Array.isArray(raw)) {
    return unknownAvailability();
  }
  const state = (raw as { state?: unknown }).state;
  if (state !== 'available' && state !== 'unavailable' && state !== 'unknown') {
    return unknownAvailability();
  }
  const slots = toSlots((raw as { slots?: unknown }).slots);
  if (slots === null) return unknownAvailability();
  const rawCount = (raw as { slot_count?: unknown }).slot_count;
  const slot_count =
    typeof rawCount === 'number' && Number.isInteger(rawCount) && rawCount >= 0
      ? rawCount
      : slots.length;
  // A state of `available` with NO slot is a contradiction: the wire
  // claims a booking opportunity it did not back with an instant. It
  // reads as `unknown`, never as a next-slot line with nothing behind it.
  if (state === 'available' && slots.length === 0) {
    return { state: 'unknown', slot_count, slots };
  }
  return { state, slot_count, slots };
}

/**
 * Adopt only well-formed entries; malformed entries are dropped, never rendered.
 *
 * The NAME is the only guard that drops a card — an empty or non-string
 * name means the entry is not a card. A broken AVAILABILITY never drops
 * one: it reads as `unknown` and the card still renders, because hiding a
 * provider over a cosmetic defect is the opposite of the intent.
 */
export function toProviderCards(raw: unknown): ProviderCard[] {
  const cards: ProviderCard[] = [];
  for (const entry of extractList(raw)) {
    if (typeof entry !== 'object' || entry === null) continue;
    const name = (entry as { name?: unknown }).name;
    if (typeof name !== 'string' || name.trim() === '') continue;
    const providerId =
      typeof (entry as { provider_id?: unknown }).provider_id === 'string' &&
      (entry as { provider_id: string }).provider_id.trim() !== ''
        ? (entry as { provider_id: string }).provider_id
        : '';
    cards.push({
      name,
      availability: toAvailability(
        (entry as { availability?: unknown }).availability,
      ),
      provider_id: providerId,
    });
  }
  return cards;
}

/**
 * The card's availability line — the pinned copy.
 *
 * The absolute instant is rendered with the browser's OWN locale and
 * timezone: `Intl` is the platform, no date library is added, and the
 * user's locale is the one that is right.
 *
 * The rendering never crashes: an `available` state with no slot and a
 * `start_utc` that does not parse both read as `unknown` — never as a
 * next-slot line with nothing behind it, and never as `Invalid Date`.
 */
export function availabilityLine(availability: ProviderAvailability): string {
  if (availability.state === 'available') {
    const next = availability.slots[0];
    if (next === undefined) return UNKNOWN_LINE;
    const instant = Date.parse(next.start_utc);
    if (Number.isNaN(instant)) return UNKNOWN_LINE;
    return `${NEXT_AVAILABLE_PREFIX}${formatInstant(instant)}`;
  }
  if (availability.state === 'unavailable') return UNAVAILABLE_LINE;
  return UNKNOWN_LINE;
}

/** The absolute instant, in the browser's own locale and timezone. */
function formatInstant(instant: number): string {
  return new Intl.DateTimeFormat(undefined, {
    dateStyle: 'medium',
    timeStyle: 'short',
  }).format(new Date(instant));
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
            {availabilityLine(card.availability)}
          </div>
          {card.provider_id !== '' && (
            <a
              data-testid="provider-book"
              href={`/booking?provider_id=${encodeURIComponent(card.provider_id)}`}
            >
              Book
            </a>
          )}
        </li>
      ))}
    </ul>
  );
}
