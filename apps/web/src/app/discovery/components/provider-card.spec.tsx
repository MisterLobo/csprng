/**
 * Provider-card spec (TKT-290c) — the card's bookable-availability render.
 *
 * Offline only — no network, no model, no WASM parser. The card's DOM
 * contract is what this file pins: the `provider-cards` list with its
 * `aria-label`, the `provider-card` item, the `provider-name` and
 * `provider-availability` divs, and the explicit empty state. On top of
 * that it pins the availability contract itself — the three states, the
 * pinned copy for each, and the ONE fail-safe direction: a broken
 * availability reads as `unknown` and never drops the card.
 *
 * The date-time is LOCALE-DEPENDENT, so no case asserts a fixed string:
 * the expected value is computed with the same `Intl` call the component
 * makes, and the available-state case also asserts the raw RFC 3339
 * instant is absent from the rendered line.
 *
 * Plain DOM assertions only — the workspace ships no jest-dom matchers.
 */
import { render, screen } from '@testing-library/react';

import {
  EMPTY_STATE_MESSAGE,
  ProviderCards,
  availabilityLine,
  toAvailability,
  toProviderCards,
  type ProviderCard,
} from './provider-card';

/**
 * The expected line for the next slot — computed with the SAME `Intl` call
 * the component makes. The rendering is locale- and timezone-dependent, so
 * a hard-coded instant would pass on one machine and fail on another.
 */
function nextAvailableLine(startUtc: string): string {
  return `Next available: ${new Intl.DateTimeFormat(undefined, {
    dateStyle: 'medium',
    timeStyle: 'short',
  }).format(new Date(startUtc))}`;
}

const FIRST_SLOT = {
  start_utc: '2026-10-21T09:00:00Z',
  end_utc: '2026-10-21T10:00:00Z',
};
const SECOND_SLOT = {
  start_utc: '2026-10-22T11:00:00Z',
  end_utc: '2026-10-22T12:00:00Z',
};

/** A verified booking opportunity — the next slot's absolute date-time. */
const AVAILABLE_CARD: ProviderCard = {
  name: 'Maya Rodriguez',
  availability: {
    state: 'available',
    slot_count: 3,
    slots: [FIRST_SLOT, SECOND_SLOT],
  },
  provider_id: '',
};

/** A verified negative — availability was read and nothing is free. */
const UNAVAILABLE_CARD: ProviderCard = {
  name: 'James Chen',
  availability: { state: 'unavailable', slot_count: 0, slots: [] },
  provider_id: '',
};

/** An absence of evidence — availability could not be read. */
const UNKNOWN_CARD: ProviderCard = {
  name: 'Sarah Park',
  availability: { state: 'unknown', slot_count: 0, slots: [] },
  provider_id: '',
};

const CARDS: ProviderCard[] = [AVAILABLE_CARD, UNAVAILABLE_CARD];

describe('ProviderCards (the C2 card contract, TKT-290c availability render)', () => {
  it('renders the card list with its aria-label and one item per card', () => {
    render(<ProviderCards cards={CARDS} />);

    const list = screen.getByTestId('provider-cards');
    expect(list.getAttribute('aria-label')).toBe('Providers');

    const items = screen.queryAllByTestId('provider-card');
    expect(items).toHaveLength(CARDS.length);
    expect(
      screen.queryAllByTestId('provider-name').map((el) => el.textContent),
    ).toEqual(['Maya Rodriguez', 'James Chen']);
    expect(
      screen
        .queryAllByTestId('provider-availability')
        .map((el) => el.textContent),
    ).toEqual([
      nextAvailableLine(FIRST_SLOT.start_utc),
      'No open slots in the search window',
    ]);
    expect(screen.queryByTestId('empty-state')).toBeNull();
  });

  it('renders the explicit empty state — never a blank page', () => {
    render(<ProviderCards cards={[]} />);

    const empty = screen.getByTestId('empty-state');
    expect(empty.getAttribute('role')).toBe('status');
    expect(empty.textContent).toBe(EMPTY_STATE_MESSAGE);
    expect(screen.queryByTestId('provider-cards')).toBeNull();
    expect(screen.queryAllByTestId('provider-card')).toHaveLength(0);
  });

  it('renders an available provider as the next slot absolute date-time', () => {
    render(<ProviderCards cards={[AVAILABLE_CARD]} />);

    const line = screen.getByTestId('provider-availability').textContent;
    expect(line).toBe(nextAvailableLine(FIRST_SLOT.start_utc));
    expect(line).toContain('Next available: ');
    // The absolute instant, not the raw RFC 3339 string.
    expect(line).not.toContain(FIRST_SLOT.start_utc);
  });

  it('renders an unavailable provider as the verified negative', () => {
    render(<ProviderCards cards={[UNAVAILABLE_CARD]} />);

    expect(screen.getByTestId('provider-availability').textContent).toBe(
      'No open slots in the search window',
    );
  });

  it('renders an unknown provider as the absence of evidence', () => {
    render(<ProviderCards cards={[UNKNOWN_CARD]} />);

    expect(screen.getByTestId('provider-availability').textContent).toBe(
      'Availability unknown',
    );
  });
});

describe('toProviderCards (the card parser, TKT-290c availability render)', () => {
  it('adopts well-formed entries from either response shape', () => {
    expect(toProviderCards({ providers: CARDS })).toEqual(CARDS);
    expect(toProviderCards(CARDS)).toEqual(CARDS);
  });

  it('reads the availability object — state, slot_count and slots', () => {
    const cards = toProviderCards({
      providers: [
        {
          name: 'Maya Rodriguez',
          availability: {
            state: 'available',
            slot_count: 40,
            slots: [FIRST_SLOT, SECOND_SLOT],
          },
        },
      ],
    });

    expect(cards).toHaveLength(1);
    expect(cards[0].availability.state).toBe('available');
    // The total is carried even though the wire caps the list.
    expect(cards[0].availability.slot_count).toBe(40);
    expect(cards[0].availability.slots).toEqual([FIRST_SLOT, SECOND_SLOT]);
  });

  it('reads a malformed availability as unknown and never drops the card', () => {
    const cards = toProviderCards({
      providers: [
        // No availability at all.
        { name: 'Maya Rodriguez' },
        // The old pre-rendered string — a shape the wire no longer sends.
        { name: 'James Chen', availability: 'Next available: Today' },
        // A state outside the three known values.
        {
          name: 'Sarah Park',
          availability: { state: 'bookable', slot_count: 1, slots: [] },
        },
        // A slot list that is not a list of well-formed slots.
        {
          name: 'David Williams',
          availability: {
            state: 'available',
            slot_count: 1,
            slots: 'not a list',
          },
        },
        // A slot list whose entries are not slot objects.
        {
          name: 'Elena Rossi',
          availability: {
            state: 'available',
            slot_count: 1,
            slots: ['not an object'],
          },
        },
        // An availability that is not an object at all.
        { name: 'Marcus Lee', availability: ['not', 'an', 'object'] },
        // A slot whose instants are not strings.
        {
          name: 'Nadia Haddad',
          availability: {
            state: 'available',
            slot_count: 1,
            slots: [{ start_utc: 1753141200, end_utc: FIRST_SLOT.end_utc }],
          },
        },
      ],
    });

    // Every card is KEPT — a broken availability never drops one.
    expect(cards.map((card) => card.name)).toEqual([
      'Maya Rodriguez',
      'James Chen',
      'Sarah Park',
      'David Williams',
      'Elena Rossi',
      'Marcus Lee',
      'Nadia Haddad',
    ]);
    for (const card of cards) {
      expect(card.availability.state).toBe('unknown');
    }

    render(<ProviderCards cards={cards} />);
    expect(
      screen
        .queryAllByTestId('provider-availability')
        .map((el) => el.textContent),
    ).toEqual([
      'Availability unknown',
      'Availability unknown',
      'Availability unknown',
      'Availability unknown',
      'Availability unknown',
      'Availability unknown',
      'Availability unknown',
    ]);
  });

  it('falls back to the slot list length when the wire count is not a number', () => {
    // The count is the gateway's total BEFORE the wire cap; a nonsense
    // count must not travel into the parsed type.
    expect(
      toAvailability({
        state: 'available',
        slot_count: 'three',
        slots: [FIRST_SLOT, SECOND_SLOT],
      }).slot_count,
    ).toBe(2);
  });

  it('reads a missing availability as unknown', () => {
    expect(toAvailability(undefined).state).toBe('unknown');
    expect(toAvailability(undefined).slots).toEqual([]);
  });

  it('contradictory state: an available provider with no slots renders unknown', () => {
    const cards = toProviderCards({
      providers: [
        {
          name: 'Maya Rodriguez',
          availability: { state: 'available', slot_count: 0, slots: [] },
        },
      ],
    });

    // The card is kept — only its availability is unreadable.
    expect(cards).toHaveLength(1);
    expect(cards[0].availability.state).toBe('unknown');

    render(<ProviderCards cards={cards} />);
    expect(screen.getByTestId('provider-availability').textContent).toBe(
      'Availability unknown',
    );
  });

  it('refuses a contradictory availability with no slot at all — the renderer guards it too', () => {
    // The parser already normalizes the contradiction; the mapping guards
    // it a second time, so it is total on its own.
    expect(
      availabilityLine({ state: 'available', slot_count: 0, slots: [] }),
    ).toBe('Availability unknown');
  });

  it('renders unknown when the next slot instant does not parse — never Invalid Date', () => {
    const cards = toProviderCards({
      providers: [
        {
          name: 'Maya Rodriguez',
          availability: {
            state: 'available',
            slot_count: 1,
            slots: [{ start_utc: 'not-a-date', end_utc: FIRST_SLOT.end_utc }],
          },
        },
      ],
    });

    render(<ProviderCards cards={cards} />);
    const line = screen.getByTestId('provider-availability').textContent;
    expect(line).toBe('Availability unknown');
    expect(line).not.toContain('Invalid Date');
  });

  it('drops malformed entries and keeps the well-formed ones', () => {
    const cards = toProviderCards({
      providers: [
        null,
        'not an object',
        { name: '' },
        { name: 42 },
        { availability: { state: 'unknown', slot_count: 0, slots: [] } },
        { name: 'Maya Rodriguez', availability: AVAILABLE_CARD.availability },
      ],
    });

    expect(cards).toEqual([AVAILABLE_CARD]);
  });

  it('returns an empty list for a shape it cannot unwrap', () => {
    expect(toProviderCards(null)).toEqual([]);
    expect(toProviderCards(undefined)).toEqual([]);
    expect(toProviderCards({})).toEqual([]);
    expect(toProviderCards({ providers: 'not a list' })).toEqual([]);
  });
});
