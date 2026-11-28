/**
 * Mobile tile split contract (TKT-207al).
 *
 * At <=768px the grid shows ONE full-width tile, TWO equal 50/50 tiles, and
 * an equal wrapping grid for three or more. jsdom has no layout engine, so
 * the proof is the CSS-module class contract plus the count/id hooks — never
 * a pixel measurement. The stream is a fabricated plain object, exactly as
 * in the existing grid spec; this file never assigns `srcObject` itself.
 *
 * Venue-free: no browser, no credential, no service start.
 */

import { render } from '@testing-library/react';
import ParticipantGrid, { type ParticipantTile } from './ParticipantGrid';
import styles from './ParticipantGrid.module.css';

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
  it('selects one/two/many classes and keeps the count hooks (MOBILE_GRID_EQUAL_SPLIT)', () => {
    // ONE: full-width tile.
    const one = render(
      <ParticipantGrid participants={[participant('local', 'You')]} />,
    );
    const oneContainer = one.container.querySelector('ul') as HTMLElement;
    expect(oneContainer.getAttribute('aria-label')).toBe('Participants');
    expect(oneContainer.getAttribute('data-participant-count')).toBe('1');
    expect(oneContainer.querySelectorAll('[data-participant-id]')).toHaveLength(
      1,
    );
    expect(oneContainer.className).toContain(styles.gridSingle);

    // TWO: equal split, with the desktop base class preserved.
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
    expect(twoContainer.querySelectorAll('[data-participant-id]')).toHaveLength(
      2,
    );
    expect(twoContainer.className).toContain(styles.gridTwo);
    expect(twoContainer.className).toContain(styles.grid);

    // THREE OR MORE: equal wrapping grid, no fabricated peer.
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
    expect(
      threeContainer.querySelectorAll('[data-participant-id]'),
    ).toHaveLength(3);
    expect(threeContainer.className).toContain(styles.gridMany);
    expect(threeContainer.className).not.toContain(styles.gridTwo);
    expect(threeContainer.className).not.toContain(styles.gridSingle);

    console.log('MOBILE_GRID_EQUAL_SPLIT=1');
  });
});
