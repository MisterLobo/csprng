'use client';

import { useEffect, useMemo, useRef } from 'react';
import styles from './VideoTile.module.css';

/**
 * TKT-207ap diagnostic: Next.js inlines NODE_ENV at build time, so in a
 * production bundle this folds to `false` and the guarded debug calls are
 * dropped with their literals. This tile has no alias/id to print.
 */
const RTC_DEBUG = process.env.NODE_ENV !== 'production';

/** Kind/enabled/state only — never a track id, label or stream id. */
function summarizeTracks(stream: MediaStream | null): string {
  if (stream === null || typeof stream.getTracks !== 'function') return 'none';
  return stream
    .getTracks()
    .map(
      (track) =>
        `${track.kind}:${track.enabled !== false ? 'on' : 'off'}:${track.readyState}:muted=${Boolean(track.muted)}`,
    )
    .join(',');
}

/**
 * Structural view of the optional frame-callback API. jsdom has no such
 * method, so it is read through an optional shape rather than assumed.
 */
interface VideoFrameApi {
  readonly requestVideoFrameCallback?: (
    callback: (
      now: number,
      metadata: { mediaTime?: number; presentedFrames?: number },
    ) => void,
  ) => number;
  readonly cancelVideoFrameCallback?: (handle: number) => void;
}

function frameApi(el: HTMLVideoElement): VideoFrameApi {
  return el as unknown as VideoFrameApi;
}

/** `srcObject` may be a Blob/MediaSource; only a track-bearing stream is one. */
function streamOf(el: HTMLVideoElement): MediaStream | null {
  const src = el.srcObject;
  return src !== null &&
    typeof (src as { getTracks?: unknown }).getTracks === 'function'
    ? (src as MediaStream)
    : null;
}

/** A fixed rejection class token — never the error object or its message. */
function playErrorClass(error: unknown): string {
  if (
    error instanceof Error &&
    (error.name === 'AbortError' || error.name === 'NotAllowedError')
  )
    return error.name;
  return 'other';
}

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
  const localCameraOff = useMemo(
    () => variant === 'local' && videoOff && !hasLiveVideo,
    [variant, videoOff, hasLiveVideo],
  );
  const showVideo = useMemo(
    () => stream !== null && hasLiveVideo && !localCameraOff,
    [stream, hasLiveVideo, localCameraOff],
  );

  // One line per render decision, keyed on the decision inputs so a single
  // rejoin does not repeat identical lines on unrelated rerenders.
  useEffect(() => {
    if (RTC_DEBUG) {
      console.debug(
        '[rtc-diag] tile_render',
        variant,
        showVideo,
        hasLiveVideo,
        stream !== null,
        videoOff,
        summarizeTracks(stream),
      );
    }
  }, [variant, showVideo, hasLiveVideo, stream, videoOff]);

  // The <video> mounts only when `showVideo` flips true, which can happen
  // WITHOUT a change to `stream` identity (a track turns live/enabled late).
  // Re-run on that gate so the late-mounted element still gets `srcObject`
  // plus an explicit play() kick — autoPlay alone can be refused by browsers.
  useEffect(() => {
    const el = videoRef.current;
    if (el !== null && stream !== null && hasLiveVideo) {
      const alreadySame = el.srcObject === stream;
      if (RTC_DEBUG) {
        console.debug(
          '[rtc-diag] tile_attach',
          variant,
          summarizeTracks(stream),
          alreadySame,
          el.readyState,
          el.paused,
          el.muted,
          el.autoplay,
        );
        if (typeof frameApi(el).requestVideoFrameCallback !== 'function') {
          console.debug('[rtc-diag] video_frame_api_unavailable', variant);
        }
      }
      el.srcObject = stream;
      void Promise.resolve(el.play())
        .then(() => {
          if (RTC_DEBUG) {
            console.debug('[rtc-diag] tile_play_ok', variant);
          }
        })
        .catch((error: unknown) => {
          if (RTC_DEBUG) {
            // Fixed class token only — never the error object or its message.
            console.error(
              '[rtc-diag] tile_play_reject',
              variant,
              playErrorClass(error),
            );
          }
        });
    }
  }, [stream, hasLiveVideo, showVideo]);

  // Dev-only playback telemetry from the element itself: loadeddata/canplay/
  // playing prove frames arrive, waiting/stalled show a stuck element, and
  // timeupdate reports progress. Listeners are removed on unmount/re-render.
  useEffect(() => {
    if (!RTC_DEBUG || !showVideo) return;
    const el = videoRef.current;
    if (el === null) return;
    const events = [
      'loadeddata',
      'canplay',
      'playing',
      'waiting',
      'stalled',
      'error',
      'timeupdate',
    ];
    const onVideoEvent: EventListener = (event) => {
      console.debug(
        '[rtc-diag] video_event',
        variant,
        event.type,
        el.readyState,
        el.paused,
        el.videoWidth,
        el.videoHeight,
        el.currentTime,
        el.networkState,
      );
    };
    events.forEach((event) => el.addEventListener(event, onVideoEvent));
    return () => {
      events.forEach((event) => el.removeEventListener(event, onVideoEvent));
    };
  }, [showVideo, variant]);

  // ONE-SHOT first-frame proof. No polling and no re-registration; a pending
  // handle is cancelled on unmount/re-render. The unavailable line is emitted
  // at attach above, so this effect stays silent when the API is absent.
  useEffect(() => {
    if (!RTC_DEBUG || !showVideo) return;
    const el = videoRef.current;
    if (el === null) return;
    const api = frameApi(el);
    if (typeof api.requestVideoFrameCallback !== 'function') return;
    let handle: number | undefined;
    handle = api.requestVideoFrameCallback((_now, metadata) => {
      console.debug(
        '[rtc-diag] video_first_frame',
        variant,
        metadata.mediaTime,
        metadata.presentedFrames,
        summarizeTracks(streamOf(el)),
      );
      handle = undefined;
    });
    return () => {
      if (
        handle !== undefined &&
        typeof api.cancelVideoFrameCallback === 'function'
      ) {
        api.cancelVideoFrameCallback(handle);
      }
    };
  }, [showVideo, variant]);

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
