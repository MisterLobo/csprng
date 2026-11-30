/**
 * The participant grid contract (TKT-207n).
 *
 * The grid is the ONE component that owns the tile surface: it renders
 * exactly one tile per participant, exposes the machine-checkable hooks
 * (`data-participant-count` on the container, `data-participant-id` on
 * each tile), and turns a participant WITHOUT a stream into the VideoTile
 * avatar fallback — never into a `<video>` element.
 *
 * Venue-free: the grid is a pure component, so the suite renders it
 * directly. jsdom 26.1.0 has NO `MediaStream` constructor and NO
 * `srcObject` IDL property, so the stream handed to the grid is a
 * FABRICATED plain object; the ATTACH is the production `VideoTile`'s own
 * effect, and this spec never assigns `srcObject` itself.
 */

import { render, screen } from '@testing-library/react';
import ParticipantGrid, { type ParticipantTile } from './ParticipantGrid';

/** The fabricated stream: jsdom has no `MediaStream` constructor. */
function makeFakeStream(): MediaStream {
  return {
    getTracks: () => [{ stop: () => undefined }],
  } as unknown as MediaStream;
}

describe('participant grid (TKT-207n)', () => {
  it('renders one tile for one participant and exposes the count (GRID_ONE_PARTICIPANT)', () => {
    const participants: ParticipantTile[] = [
      { id: 'local', name: 'You', stream: makeFakeStream() },
    ];

    render(<ParticipantGrid participants={participants} />);

    const container = screen.getByLabelText('Participants');
    expect(container.getAttribute('aria-label')).toBe('Participants');
    expect(container.getAttribute('data-participant-count')).toBe('1');
    // The TILE COUNT, not the count hook: `data-participant-count` alone
    // cannot tell one rendered tile from a count of one.
    expect(container.querySelectorAll('[data-participant-id]')).toHaveLength(1);

    console.log('GRID_ONE_PARTICIPANT');
  });

  it('renders one tile per participant for two participants (GRID_TWO_PARTICIPANTS)', () => {
    const participants: ParticipantTile[] = [
      { id: 'local', name: 'You', stream: makeFakeStream() },
      { id: 'peer-1', name: 'Peer One', stream: makeFakeStream() },
    ];

    render(<ParticipantGrid participants={participants} />);

    const container = screen.getByLabelText('Participants');
    expect(container.getAttribute('data-participant-count')).toBe('2');
    expect(container.querySelectorAll('[data-participant-id]')).toHaveLength(2);

    console.log('GRID_TWO_PARTICIPANTS');
  });

  it('renders no video element for a participant without a stream (GRID_NULL_STREAM_NO_VIDEO)', () => {
    const participants: ParticipantTile[] = [
      { id: 'local', name: 'You', stream: null },
    ];

    render(<ParticipantGrid participants={participants} />);

    const container = screen.getByLabelText('Participants');
    expect(container.querySelectorAll('[data-participant-id]')).toHaveLength(1);
    // A null-stream participant is NOT a video frame: the avatar fallback
    // replaces the video element entirely.
    expect(container.querySelector('video')).toBeNull();
    expect(document.querySelector('video')).toBeNull();

    console.log('GRID_NULL_STREAM_NO_VIDEO');
  });
});
