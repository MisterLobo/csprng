/**
 * Mobile tile contract (TKT-207al, AC5/AC6).
 *
 * jsdom has no layout engine, so the proof is the RENDERED Tailwind utility
 * contract plus the count hooks — never a pixel measurement, a CSS-module
 * import or a viewport assertion. The stream is a fabricated plain object,
 * exactly as in the sibling grid specs; this file never assigns `srcObject`.
 *
 * Venue-free: no browser, no credential, no service start.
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
  'h-full',
  'min-h-0',
  'overflow-hidden',
];

const TILE_UTILITIES = [
  'relative',
  'flex',
  'min-w-0',
  'flex-1',
  'basis-0',
  '[&>div]:h-full',
  '[&>div]:w-full',
];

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

function people(count: number): ParticipantTile[] {
  return [
    participant('local', 'You'),
    participant('peer-1', 'Peer One'),
    participant('peer-2', 'Peer Two'),
    participant('peer-3', 'Peer Three'),
  ].slice(0, count);
}

describe('participant grid mobile split (TKT-207al)', () => {
  it('renders the hook and utility contract at 1/2/3/4 participants', () => {
    for (const count of [1, 2, 3, 4]) {
      const view = render(<ParticipantGrid participants={people(count)} />);
      const container = view.container.querySelector('ul') as HTMLElement;

      // Count hooks (R3) survive the layout rewrite.
      expect(container.getAttribute('aria-label')).toBe('Participants');
      expect(container.getAttribute('data-participant-count')).toBe(
        String(count),
      );
      expect(classesOf(container)).toEqual(
        expect.arrayContaining(CONTAINER_UTILITIES),
      );

      // No fabricated tile (R4): exactly one rendered id per participant.
      const tiles = container.querySelectorAll('[data-participant-id]');
      expect(tiles).toHaveLength(count);
      const ids = Array.from(tiles).map((tile) =>
        tile.getAttribute('data-participant-id'),
      );
      expect(new Set(ids).size).toBe(count);

      // The first / "You" participant is always the full tile: flat at 1–2,
      // the large tile under the strip at 3+.
      const primary = container.querySelector(
        '[data-participant-id="local"]',
      ) as HTMLElement;
      expect(primary).toBeTruthy();
      expect(classesOf(primary)).toEqual(
        expect.arrayContaining(TILE_UTILITIES),
      );

      if (count <= 2) {
        // Flat render: every tile carries the equal-split utilities.
        for (const tile of Array.from(tiles)) {
          expect(classesOf(tile)).toEqual(
            expect.arrayContaining(TILE_UTILITIES),
          );
        }
      } else {
        // 3+: fixed-width, non-growing peer thumbnails in the strip, with
        // the child-fill variants kept on every tile.
        const filmstrip = container.querySelector(
          '[data-role="filmstrip"]',
        ) as HTMLElement;
        expect(filmstrip).toBeTruthy();
        const thumbnails = filmstrip.querySelectorAll('[data-participant-id]');
        expect(thumbnails).toHaveLength(count - 1);
        for (const thumb of Array.from(thumbnails)) {
          expect(classesOf(thumb)).toEqual(
            expect.arrayContaining(THUMB_UTILITIES),
          );
        }
      }
    }

    console.log('MOBILE_GRID_EQUAL_SPLIT=1');
  });
});
