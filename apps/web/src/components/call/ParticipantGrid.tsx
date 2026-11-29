'use client';

/**
 * The pure, count-aware participant tile grid (TKT-207n, TKT-207al).
 *
 * The grid owns ONE thing: the participant LIST it is given and the
 * count→layout rule that follows from it. It renders exactly one tile per
 * participant — never a fabricated peer, never a second frame for the same
 * participant.
 *
 * Layout by count and viewport band (TKT-207al):
 *   - 1–2 participants: one flat `<li>` per participant. The container stacks
 *     below 640px (`flex-col`), becomes a two-column grid at 640–1023px
 *     (`sm:grid sm:grid-cols-2`), and is one equal row at ≥1024px
 *     (`lg:flex lg:flex-row`).
 *   - 3+ participants: a Zoom/Meet-style filmstrip — a horizontal strip of
 *     the NON-primary peers ABOVE one large PRIMARY tile (the first / local
 *     "You" participant). The strip scrolls horizontally INSIDE itself, so
 *     the page never grows; the primary tile fills the remaining height.
 *
 * The grid owns NO overlay markup: a caller that needs a per-tile overlay
 * (the session page's reconnecting scrim) supplies it through the
 * `renderOverlay` seam, and each tile wrapper is `position: relative` so the
 * overlay positions against the tile it covers.
 *
 * The layout is expressed as Tailwind utilities on the container, the filmstrip
 * group and the tiles — never per-page CSS. jsdom has no layout engine, so
 * the proof is a rendered-class and hook contract, never a pixel claim.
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
  /** The participants to render, in order. The FIRST one owns the large tile. */
  participants: ParticipantTile[];
  /** Per-tile overlay seam; the grid renders whatever it returns, nothing else. */
  renderOverlay?: (id: string) => ReactNode;
}

/**
 * The full tile for a flat (1–2) participant or the large primary tile. The
 * zero flex basis divides the width left after `gap-4` into equal shares;
 * the child-fill variants make the VideoTile root fill its cell.
 */
const TILE_CLASS =
  'relative flex min-w-0 flex-1 basis-0 min-h-0 [&>div]:h-full [&>div]:w-full';

/** A fixed-width, NON-growing peer thumbnail in the 3+ filmstrip. */
const THUMB_CLASS =
  'relative flex w-40 shrink-0 aspect-video min-w-0 [&>div]:h-full [&>div]:w-full';

/**
 * The large PRIMARY tile of the 3+ filmstrip. It merges the former wrapper's
 * grow-to-fill layout (`flex min-h-0 flex-1`) with the full tile's child-fill
 * contract, so a single element both fills the height under the strip and
 * lets its VideoTile root fill the cell.
 */
const PRIMARY_CLASS =
  'flex min-h-0 flex-1 relative min-w-0 basis-0 [&>div]:h-full [&>div]:w-full';

/**
 * The ONE tile for a participant. Every layout path calls this, so the
 * VideoTile props and the `renderOverlay?.(id)` seam are identical for a
 * flat tile, a strip thumbnail and the large primary tile. Locality is
 * decided by the ID and by nothing else.
 *
 * `as` picks the wrapper element: flat 1–2 participants are real list items
 * of the outer list; the 3+ strip thumbnails and primary are
 * `<div role="listitem">` elements inside the filmstrip-group item, which
 * cannot hold nested list items.
 */
function renderTile(
  participant: ParticipantTile,
  className: string,
  renderOverlay?: (id: string) => ReactNode,
  as: 'li' | 'div' = 'li',
) {
  const isLocal = participant.id === 'local';
  const content = (
    <>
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
    </>
  );

  if (as === 'div') {
    return (
      <div
        key={participant.id}
        role="listitem"
        data-participant-id={participant.id}
        className={className}
      >
        {content}
      </div>
    );
  }

  return (
    <li
      key={participant.id}
      data-participant-id={participant.id}
      className={className}
    >
      {content}
    </li>
  );
}

export default function ParticipantGrid({
  participants,
  renderOverlay,
}: ParticipantGridProps) {
  const many = participants.length >= 3;
  const primary = participants[0];

  return (
    <ul
      aria-label="Participants"
      data-participant-count={participants.length}
      className="flex w-full min-w-0 gap-4 p-0 m-0 list-none flex-col sm:grid sm:grid-cols-2 lg:flex lg:flex-row h-full min-h-0 overflow-hidden"
    >
      {many && primary ? (
        // One group spans the grid columns (640–1023px) and the flex row
        // (≥1024px); below 640px it is the single stack item.
        <li
          data-role="filmstrip-group"
          className="flex flex-col min-h-0 min-w-0 sm:col-span-2 lg:flex-1"
        >
          {/* Horizontal peer strip: one NON-primary thumbnail per peer.
              `overflow-x-auto` + `min-w-0` keep a growing peer count inside
              this strip, so the page never scrolls. */}
          <div
            data-role="filmstrip"
            role="list"
            className="flex w-full min-w-0 gap-2 overflow-x-auto p-0 m-0 list-none shrink-0"
          >
            {participants
              .slice(1)
              .map((participant) =>
                renderTile(participant, THUMB_CLASS, renderOverlay, 'div'),
              )}
          </div>
          {/* The large PRIMARY tile fills the height left under the strip. */}
          {renderTile(primary, PRIMARY_CLASS, renderOverlay, 'div')}
        </li>
      ) : (
        participants.map((participant) =>
          renderTile(participant, TILE_CLASS, renderOverlay),
        )
      )}
    </ul>
  );
}
