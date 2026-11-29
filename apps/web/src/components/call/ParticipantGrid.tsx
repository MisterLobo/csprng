'use client';

/**
 * The pure, count-aware participant tile grid (TKT-207n).
 *
 * The grid owns ONE thing: the participant LIST it is given and the
 * count→layout rule that follows from it. It renders exactly one tile per
 * participant — never a fabricated peer, never a second frame for the same
 * participant — and it composes the surface the way a real call screen
 * does: ONE participant owns the full stage, TWO OR MORE put one
 * participant on the stage and the rest in fixed-width tiles.
 *
 * The grid owns NO overlay markup: a caller that needs a per-tile overlay
 * (the session page's reconnecting scrim) supplies it through the
 * `renderOverlay` seam, and the tile wrapper is `position: relative` so
 * the overlay positions against the tile it covers.
 *
 * The layout is expressed as Tailwind utilities on the `<ul>` and `<li>` —
 * equal, gap-aware flex shares at every width, never per-page CSS.
 */

import type { ReactNode } from 'react';
import VideoTile from './VideoTile';

/**
 * One participant, as the grid renders it.
 *
 * `isLocal` is VESTIGIAL: the type accepts it and the grid NEVER reads it.
 * Locality is decided by the participant ID alone, so a stale or missing
 * flag cannot make a participant render as the wrong variant.
 */
export type ParticipantTile = {
  id: string;
  name: string;
  stream?: MediaStream | null;
  isLocal?: boolean;
  speaking?: boolean;
  muted?: boolean;
  isHost?: boolean;
  quality?: 'good' | 'poor' | null;
  videoOff?: boolean;
};

/**
 * The INJECTED mock participant (TKT-207n) — one entry of the
 * mock-conformance world's participant list.
 *
 * Declared HERE, in the participant-vocabulary module, and not in a page:
 * the session page's live path must carry no mock-room descriptor (the
 * `remoteName:` marker), so the mock world's shape has its home in the
 * component both surfaces share.
 */
export type MockParticipant = {
  id: string;
  name: string;
  stream: MediaStream | null;
};

/**
 * The INJECTED mock room (TKT-207n) — the mock room's display title and
 * the display name of its remote participant. It carries NO workflow
 * context: neither the live path nor the mock path shows one.
 */
export type MockRoom = {
  title: string;
  remoteName: string;
};

export interface ParticipantGridProps {
  /** The participants to render, in order. The FIRST one owns the stage. */
  participants: ParticipantTile[];
  /** Per-tile overlay seam; the grid renders whatever it returns, nothing else. */
  renderOverlay?: (id: string) => ReactNode;
}

export default function ParticipantGrid({
  participants,
  renderOverlay,
}: ParticipantGridProps) {
  // Equal split at EVERY width (TKT-207al). `flex-1 basis-0` gives each tile
  // a zero flex base, so `flex-grow` divides the width left after the
  // `gap-4` into equal shares; no tile wraps, stacks or takes a fixed rail.
  // The child-fill variants force the VideoTile root div to fill its cell —
  // without an explicit width/height it shrink-wraps to aspect-ratio ×
  // min-height and leaves the rest of the cell blank.
  return (
    <ul
      aria-label="Participants"
      data-participant-count={participants.length}
      className="flex w-full min-w-0 gap-4 p-0 m-0 list-none flex-col md:flex-row h-full min-h-0 overflow-hidden"
    >
      {participants.map((participant) => {
        // Locality is decided by the ID, and by nothing else.
        const isLocal = participant.id === 'local';
        return (
          <li
            key={participant.id}
            data-participant-id={participant.id}
            className="relative flex min-w-0 flex-1 basis-0 min-h-0 [&>div]:h-full [&>div]:w-full"
          >
            <VideoTile
              name={participant.name}
              variant={isLocal ? 'local' : 'remote'}
              stream={participant.stream}
              videoOff={participant.videoOff}
              muted={participant.muted}
              speaking={participant.speaking}
              isHost={participant.isHost}
              quality={participant.quality}
            />
            {renderOverlay?.(participant.id)}
          </li>
        );
      })}
    </ul>
  );
}
