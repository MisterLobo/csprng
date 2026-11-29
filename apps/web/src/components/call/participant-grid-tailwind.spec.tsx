/**
 * Live Tailwind grid contract (TKT-207al, AC12).
 *
 * Renders `ParticipantGrid` directly and asserts, at 1/2/3 participants,
 * that the count hooks survive and that every tile carries the equal-split
 * utilities plus the child-fill variants that make the VideoTile root div
 * fill its flex cell. jsdom has no layout engine: this is a rendered-class
 * and hook contract, never a pixel, screenshot or venue assertion. The
 * stream is a fabricated plain object; this file never calls getUserMedia
 * and never assigns `srcObject`.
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

const TILE_UTILITIES = [
  'relative',
  'flex',
  'min-w-0',
  'flex-1',
  'basis-0',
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

describe('participant grid Tailwind utilities (TKT-207al)', () => {
  it('keeps the count hooks and renders both utility contracts at 1/2/3 (LIVE_GRID_TAILWIND_OK)', () => {
    for (const count of [1, 2, 3]) {
      const participants = [
        participant('local', 'You'),
        participant('peer-1', 'Peer One'),
        participant('peer-2', 'Peer Two'),
      ].slice(0, count);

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
      // Mobile-stacking breakpoint (TKT-207al, AC13/AC14): the container
      // stacks below Tailwind's `md:` (48rem / 768px) and restores the equal
      // row at and above it. jsdom asserts the classes, never pixels.
      expect(classesOf(container)).toEqual(
        expect.arrayContaining(['flex-col', 'md:flex-row']),
      );
      for (const tile of Array.from(tiles)) {
        expect(classesOf(tile)).toEqual(expect.arrayContaining(TILE_UTILITIES));
      }
    }

    console.log('LIVE_GRID_TAILWIND_OK=1');
    console.log('MOBILE_STACK_OK=1');
  });
});
