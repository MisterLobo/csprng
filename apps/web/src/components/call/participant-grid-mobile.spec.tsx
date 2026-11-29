/**
 * Mobile tile split contract (TKT-207al).
 *
 * At <=768px the grid shows ONE full-width tile, TWO equal side-by-side
 * tiles, and an equal grid for three or more. jsdom has no layout engine, so
 * the proof is the CSS-module class contract plus CSS-source assertions on
 * the gap-aware flex sizing — never a pixel measurement. The stream is a
 * fabricated plain object, exactly as in the existing grid spec; this file
 * never assigns `srcObject` itself.
 *
 * Venue-free: no browser, no credential, no service start.
 */

import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { render } from '@testing-library/react';
import ParticipantGrid, { type ParticipantTile } from './ParticipantGrid';
import styles from './ParticipantGrid.module.css';

/** The declaration body of the first rule whose selector matches `selector`. */
function ruleBlock(source: string, selector: string): string {
  const start = source.indexOf(selector);
  expect(start).toBeGreaterThanOrEqual(0);
  const open = source.indexOf('{', start);
  const close = source.indexOf('}', open);
  return source.slice(open + 1, close);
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

    // Gap-aware CSS contract: a zero flex basis splits the width LEFT AFTER
    // the base gap, so tiles stay side by side; the gap itself is preserved.
    const cssSource = readFileSync(
      resolve(__dirname, 'ParticipantGrid.module.css'),
      'utf8',
    );
    const mediaStart = cssSource.indexOf('@media (max-width: 768px)');
    expect(mediaStart).toBeGreaterThanOrEqual(0);
    const mobileCss = cssSource.slice(mediaStart);
    expect(cssSource).toContain('gap: 16px');
    expect(mobileCss).not.toContain('flex-direction: column');
    expect(mobileCss).not.toContain('flex: 0 0 auto');

    const twoUp = ruleBlock(mobileCss, '.gridTwo .tile {');
    expect(twoUp).toContain('flex: 1 1 0');
    expect(twoUp).not.toContain('width: 50%');
    expect(twoUp).not.toContain('max-width: 50%');

    const many = ruleBlock(mobileCss, '.gridMany {');
    expect(many).toContain('flex-wrap: nowrap');

    const manyTile = ruleBlock(mobileCss, '.gridMany .tile {');
    expect(manyTile).toContain('flex: 1 1 0');
    expect(manyTile).toContain('min-width: 0');
    expect(cssSource).not.toContain('33.333%');

    // All-width equal-flex contract (TKT-207al by-addition): OUTSIDE the
    // media query, one row of equal, gap-aware tiles with no fixed rail.
    // Same zero-basis mechanism as the mobile block, asserted on the bytes
    // that apply at >768px (including 1440p). jsdom has no layout engine —
    // this is a CSS-source contract, never a pixel claim.
    const wideCss = cssSource.slice(0, mediaStart);
    expect(wideCss).not.toContain('280px');
    expect(wideCss).toContain('gap: 16px');
    expect(ruleBlock(wideCss, '.grid {')).toContain('flex-wrap: nowrap');
    const wideStage = ruleBlock(wideCss, '.stage {');
    expect(wideStage).toContain('flex: 1 1 0');
    expect(wideStage).toContain('min-width: 0');
    const wideSide = ruleBlock(wideCss, '.side {');
    expect(wideSide).toContain('flex: 1 1 0');
    expect(wideSide).toContain('min-width: 0');

    console.log('MOBILE_GRID_EQUAL_SPLIT=1');
  });
});
