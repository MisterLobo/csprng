'use client';

import { useEffect, useRef } from 'react';
import styles from './VideoTile.module.css';

export type TileVariant = 'remote' | 'local';
export type TileQuality = 'good' | 'poor';

export interface VideoTileProps {
  /** Participant display name; drives the avatar fallback and name badge. */
  name: string;
  variant: TileVariant;
  /** Live media; attached to the video element. Null renders the avatar fallback. */
  stream?: MediaStream | null;
  /** Camera off forces the avatar fallback even when a stream is attached. */
  videoOff?: boolean;
  /** Per-tile mute dot. */
  muted?: boolean;
  /** Active-speaker ring cue. */
  speaking?: boolean;
  isHost?: boolean;
  /** Per-tile signal overlay class (good/poor). */
  quality?: TileQuality | null;
}

function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return '?';
  if (parts.length === 1) return (parts[0] as string).slice(0, 2).toUpperCase();
  return (
    (parts[0] as string).charAt(0) +
    (parts[parts.length - 1] as string).charAt(0)
  ).toUpperCase();
}

export default function VideoTile({
  name,
  variant,
  stream = null,
  videoOff = false,
  muted = false,
  speaking = false,
  isHost = false,
  quality = null,
}: VideoTileProps) {
  const videoRef = useRef<HTMLVideoElement | null>(null);

  const hasLiveVideo =
    stream
      ?.getTracks?.()
      .some(
        (track) =>
          track.kind === 'video' &&
          track.enabled !== false &&
          track.readyState !== 'ended',
      ) ?? false;
  // A live, enabled video track always wins — a stale `videoOff` must never
  // hide a real remote camera. `videoOff` is only a secondary override for
  // the LOCAL tile, and only when no live video track exists.
  const localCameraOff = variant === 'local' && videoOff && !hasLiveVideo;
  const showVideo = stream !== null && hasLiveVideo && !localCameraOff;

  // The <video> mounts only when `showVideo` flips true, which can happen
  // WITHOUT a change to `stream` identity (a track turns live/enabled late).
  // Re-run on that gate so the late-mounted element still gets `srcObject`
  // plus an explicit play() kick — autoPlay alone can be refused by browsers.
  useEffect(() => {
    const el = videoRef.current;
    if (el !== null && stream !== null && hasLiveVideo) {
      el.srcObject = stream;
      void Promise.resolve(el.play()).catch(() => undefined);
    }
  }, [stream, hasLiveVideo, showVideo]);

  const label = variant === 'local' ? 'Local video' : `${name} video`;
  const tileClass = [
    styles.tile,
    variant === 'local' ? styles.local : styles.remote,
    speaking ? styles.speaking : '',
  ]
    .filter(Boolean)
    .join(' ');

  return (
    <div className={tileClass} data-speaking={speaking ? 'true' : 'false'}>
      {showVideo ? (
        <video
          ref={videoRef}
          className={styles.video}
          aria-label={label}
          muted={variant === 'local' ? true : undefined}
          playsInline
          autoPlay
        />
      ) : (
        <div className={styles.avatarFallback} role="img" aria-label={label}>
          <span className={styles.avatarCircle} aria-hidden="true">
            {initials(name)}
          </span>
        </div>
      )}
      <div className={styles.badgeRow}>
        <span className={styles.nameBadge}>{name}</span>
        {isHost ? <span className={styles.hostBadge}>Host</span> : null}
        {muted ? (
          <span className={styles.muteDot} title="Muted">
            <span aria-hidden="true">🔇</span>
            <span className={styles.visuallyHidden}>Muted</span>
          </span>
        ) : null}
        {quality ? (
          <span
            className={
              quality === 'good' ? styles.qualityGood : styles.qualityPoor
            }
          >
            <span aria-hidden="true">{quality === 'good' ? '▂▄▆' : '▂'}</span>
            <span className={styles.visuallyHidden}>Signal {quality}</span>
          </span>
        ) : null}
      </div>
    </div>
  );
}
