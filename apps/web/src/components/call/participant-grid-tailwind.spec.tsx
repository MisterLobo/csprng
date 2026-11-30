/**
 * Live Tailwind grid contract (TKT-207al, AC12/AC14/AC18/AC19).
 *
 * Renders `ParticipantGrid` directly and asserts the count hooks, the
 * three responsive band utilities, and the 3+ filmstrip structure. jsdom has
 * no layout engine: this is a rendered-class and hook contract, never a
 * pixel, screenshot or venue assertion. The stream is a fabricated plain
 * object; this file never calls getUserMedia and never assigns `srcObject`.
 */

import { render } from '@testing-library/react';
import ParticipantGrid, { type ParticipantTile } from './ParticipantGrid';

const CONTAINER_UTILITIES = [
  'flex',
  'w-full',
  'min-w-0',
  'gap-4',
  'p-0',
  'm-0',
  'list-none',
  // No-scrollbar ruling (TKT-207al): the grid shrinks inside its cell
  // instead of forcing the room page taller.
  'h-full',
  'min-h-0',
  'overflow-hidden',
];

/** <640px stacks, 640–1023px is a two-column grid, ≥1024px is one row. */
const BAND_UTILITIES = [
  'flex-col',
  'sm:grid',
  'sm:grid-cols-2',
  'lg:flex',
  'lg:flex-row',
];

/** The full tile: equal split in 1–2 mode and the large primary tile at 3+. */
const TILE_UTILITIES = [
  'relative',
  'flex',
  'min-w-0',
  'flex-1',
  'basis-0',
  '[&>div]:h-full',
  '[&>div]:w-full',
];

/** A fixed-width, non-growing peer thumbnail in the 3+ strip. */
const THUMB_UTILITIES = [
  'relative',
  'flex',
  'w-40',
  'shrink-0',
  'aspect-video',
  'min-w-0',
  '[&>div]:h-full',
  '[&>div]:w-full',
];

/** The rendered class attribute split into individual utility tokens. */
function classesOf(element: Element): string[] {
  return element.className.split(/\s+/).filter(Boolean);
}

/** jsdom has no `MediaStream` constructor. */
function makeFakeStream(): MediaStream {
  return {
    getTracks: () => [{ stop: () => undefined }],
  } as unknown as MediaStream;
}

function participant(id: string, name: string): ParticipantTile {
  return { id, name, stream: makeFakeStream() };
}

/** The first entry is always the local/"You" primary participant. */
function people(count: number): ParticipantTile[] {
  return [
    participant('local', 'You'),
    participant('peer-1', 'Peer One'),
    participant('peer-2', 'Peer Two'),
    participant('peer-3', 'Peer Three'),
  ].slice(0, count);
}

describe('participant grid Tailwind utilities (TKT-207al)', () => {
  it('keeps the count hooks and renders both utility contracts at 1/2/3', () => {
    for (const count of [1, 2, 3]) {
      const participants = people(count);

      const view = render(<ParticipantGrid participants={participants} />);
      const container = view.container.querySelector('ul') as HTMLElement;

      expect(container.getAttribute('aria-label')).toBe('Participants');
      expect(container.getAttribute('data-participant-count')).toBe(
        String(count),
      );

      const tiles = container.querySelectorAll('[data-participant-id]');
      expect(tiles).toHaveLength(count);

      expect(classesOf(container)).toEqual(
        expect.arrayContaining(CONTAINER_UTILITIES),
      );

      // The primary (first / "You") tile keeps the full tile contract in
      // every layout — flat at 1/2 and large-under-the-strip at 3+.
      const primary = container.querySelector(
        '[data-participant-id="local"]',
      ) as HTMLElement;
      expect(primary).toBeTruthy();
      expect(classesOf(primary)).toEqual(
        expect.arrayContaining(TILE_UTILITIES),
      );

      // At 1–2 every tile is a flat equal-split tile: the exact class
      // contract AC11 greps in the source file is rendered on each one.
      if (count <= 2) {
        for (const tile of Array.from(tiles)) {
          expect(classesOf(tile)).toEqual(
            expect.arrayContaining(TILE_UTILITIES),
          );
        }
      }
    }

    console.log('LIVE_GRID_TAILWIND_OK=1');
  });

  it('carries all three responsive band utilities at 1/2/3', () => {
    for (const count of [1, 2, 3]) {
      const view = render(<ParticipantGrid participants={people(count)} />);
      const container = view.container.querySelector('ul') as HTMLElement;

      // Replaces the withdrawn single-breakpoint `flex-col`/`md:flex-row`
      // assertion with the three-band contract. Classes only — jsdom cannot
      // measure a breakpoint.
      expect(classesOf(container)).toEqual(
        expect.arrayContaining(BAND_UTILITIES),
      );
      expect(container.getAttribute('aria-label')).toBe('Participants');
      expect(container.getAttribute('data-participant-count')).toBe(
        String(count),
      );
      expect(container.querySelectorAll('[data-participant-id]')).toHaveLength(
        count,
      );
    }

    console.log('RESPONSIVE_BREAKPOINTS_OK=1');
    console.log('MOBILE_STACK_OK=1');
  });

  it('renders a horizontal peer strip above one large primary tile at 3+', () => {
    for (const count of [3, 4]) {
      const participants = people(count);
      const view = render(<ParticipantGrid participants={participants} />);
      const container = view.container.querySelector('ul') as HTMLElement;

      expect(container.getAttribute('aria-label')).toBe('Participants');
      expect(container.getAttribute('data-participant-count')).toBe(
        String(count),
      );

      const filmstrip = container.querySelector(
        '[data-role="filmstrip"]',
      ) as HTMLElement;
      expect(filmstrip).toBeTruthy();
      expect(classesOf(filmstrip)).toEqual(
        expect.arrayContaining(['overflow-x-auto', 'min-w-0', 'shrink-0']),
      );

      // One non-growing thumbnail per NON-primary participant.
      const thumbnails = filmstrip.querySelectorAll('[data-participant-id]');
      expect(thumbnails).toHaveLength(count - 1);
      for (const thumb of Array.from(thumbnails)) {
        expect(classesOf(thumb)).toEqual(
          expect.arrayContaining(THUMB_UTILITIES),
        );
        expect(classesOf(thumb)).not.toEqual(
          expect.arrayContaining(['flex-1']),
        );
      }

      // The dominant tile is the first/local/"You" participant — no
      // active-speaker detection, no fabricated peer.
      const primary = container.querySelector(
        '[data-participant-id="local"]',
      ) as HTMLElement;
      expect(primary).toBeTruthy();
      expect(classesOf(primary)).toEqual(
        expect.arrayContaining(TILE_UTILITIES),
      );

      // The strip precedes the primary tile in document order.
      expect(
        filmstrip.compareDocumentPosition(primary) &
          Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy();

      // Exactly one element per participant, no duplicate or invented id.
      const allTiles = container.querySelectorAll('[data-participant-id]');
      expect(allTiles).toHaveLength(count);
      const ids = Array.from(allTiles).map((tile) =>
        tile.getAttribute('data-participant-id'),
      );
      expect(new Set(ids).size).toBe(count);
      expect(ids).toEqual(
        expect.arrayContaining(participants.map((p) => p.id)),
      );
    }

    // The flat 1/2 cases keep the same one-tile-per-participant count.
    for (const count of [1, 2]) {
      const view = render(<ParticipantGrid participants={people(count)} />);
      const container = view.container.querySelector('ul') as HTMLElement;
      expect(container.querySelectorAll('[data-participant-id]')).toHaveLength(
        count,
      );
    }

    console.log('FILMSTRIP_THREE_PLUS_OK=1');
  });
});
