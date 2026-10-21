/**
 * Provider-card spec (TKT-290a) — the behaviour-preserving extraction.
 *
 * Offline only — no network, no model, no WASM parser. The card's DOM
 * contract is what this file pins: the `provider-cards` list with its
 * `aria-label`, the `provider-card` item, the `provider-name` and
 * `provider-availability` divs, and the explicit empty state. The
 * extraction is a MOVE, so every assertion here is an assertion the
 * page spec already made against the page's own markup.
 *
 * Plain DOM assertions only — the workspace ships no jest-dom matchers.
 */
import { render, screen } from '@testing-library/react';

import {
  EMPTY_STATE_MESSAGE,
  ProviderCards,
  toProviderCards,
  type ProviderCard,
} from './provider-card';

const CARDS: ProviderCard[] = [
  { name: 'Maya Rodriguez', availability: 'Next available: Today' },
  { name: 'James Chen', availability: 'Next available: Tomorrow' },
];

describe('ProviderCards (C2 card contract, TKT-290a extraction)', () => {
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
    ).toEqual(['Next available: Today', 'Next available: Tomorrow']);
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
});

describe('toProviderCards (the card parser, TKT-290a extraction)', () => {
  it('adopts well-formed entries from either response shape', () => {
    expect(toProviderCards({ providers: CARDS })).toEqual(CARDS);
    expect(toProviderCards(CARDS)).toEqual(CARDS);
  });

  it('falls back to "Availability unknown" when the availability is absent or blank', () => {
    const cards = toProviderCards({
      providers: [
        { name: 'Maya Rodriguez' },
        { name: 'James Chen', availability: '   ' },
        { name: 'Sarah Park', availability: 'Next available: Today' },
      ],
    });

    expect(cards).toEqual([
      { name: 'Maya Rodriguez', availability: 'Availability unknown' },
      { name: 'James Chen', availability: 'Availability unknown' },
      { name: 'Sarah Park', availability: 'Next available: Today' },
    ]);
  });

  it('drops malformed entries and keeps the well-formed ones', () => {
    const cards = toProviderCards({
      providers: [
        null,
        'not an object',
        { name: '' },
        { name: 42 },
        { availability: 'Next available: Today' },
        { name: 'Maya Rodriguez', availability: 'Next available: Today' },
      ],
    });

    expect(cards).toEqual([
      { name: 'Maya Rodriguez', availability: 'Next available: Today' },
    ]);
  });

  it('returns an empty list for a shape it cannot unwrap', () => {
    expect(toProviderCards(null)).toEqual([]);
    expect(toProviderCards(undefined)).toEqual([]);
    expect(toProviderCards({})).toEqual([]);
    expect(toProviderCards({ providers: 'not a list' })).toEqual([]);
  });
});
