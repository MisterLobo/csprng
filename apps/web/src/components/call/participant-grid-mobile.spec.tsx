/**
 * Mobile tile split contract (TKT-207al).
 *
 * At <=768px the grid shows ONE full-width tile, TWO equal side-by-side
 * tiles, and an equal grid for three or more. jsdom has no layout engine, so
 * the proof is the rendered Tailwind utility contract plus the count hooks —
 * never a pixel measurement. The stream is a fabricated plain object,
 * exactly as in the existing grid spec; this file never assigns `srcObject`.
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

describe('participant grid mobile split (TKT-207al)', () => {
  it('renders equal utilities at 1/2/3 participants and keeps the hooks (MOBILE_GRID_EQUAL_SPLIT)', () => {
    // ONE: full-width tile.
    const one = render(
      <ParticipantGrid participants={[participant('local', 'You')]} />,
    );
    const oneContainer = one.container.querySelector('ul') as HTMLElement;
    expect(oneContainer.getAttribute('aria-label')).toBe('Participants');
    expect(oneContainer.getAttribute('data-participant-count')).toBe('1');
    const oneTiles = oneContainer.querySelectorAll('[data-participant-id]');
    expect(oneTiles).toHaveLength(1);
    expect(classesOf(oneContainer)).toEqual(
      expect.arrayContaining(CONTAINER_UTILITIES),
    );
    for (const tile of Array.from(oneTiles)) {
      expect(classesOf(tile)).toEqual(expect.arrayContaining(TILE_UTILITIES));
    }

    // TWO: equal split, no fabricated peer.
    const two = render(
      <ParticipantGrid
        participants={[
          participant('local', 'You'),
          participant('peer-1', 'Peer One'),
        ]}
      />,
    );
    const twoContainer = two.container.querySelector('ul') as HTMLElement;
    expect(twoContainer.getAttribute('aria-label')).toBe('Participants');
    expect(twoContainer.getAttribute('data-participant-count')).toBe('2');
    const twoTiles = twoContainer.querySelectorAll('[data-participant-id]');
    expect(twoTiles).toHaveLength(2);
    expect(classesOf(twoContainer)).toEqual(
      expect.arrayContaining(CONTAINER_UTILITIES),
    );
    for (const tile of Array.from(twoTiles)) {
      expect(classesOf(tile)).toEqual(expect.arrayContaining(TILE_UTILITIES));
    }

    // THREE OR MORE: equal grid, no fabricated peer.
    const three = render(
      <ParticipantGrid
        participants={[
          participant('local', 'You'),
          participant('peer-1', 'Peer One'),
          participant('peer-2', 'Peer Two'),
        ]}
      />,
    );
    const threeContainer = three.container.querySelector('ul') as HTMLElement;
    expect(threeContainer.getAttribute('aria-label')).toBe('Participants');
    expect(threeContainer.getAttribute('data-participant-count')).toBe('3');
    const threeTiles = threeContainer.querySelectorAll('[data-participant-id]');
    expect(threeTiles).toHaveLength(3);
    expect(classesOf(threeContainer)).toEqual(
      expect.arrayContaining(CONTAINER_UTILITIES),
    );
    for (const tile of Array.from(threeTiles)) {
      expect(classesOf(tile)).toEqual(expect.arrayContaining(TILE_UTILITIES));
    }

    console.log('MOBILE_GRID_EQUAL_SPLIT=1');
  });
});
