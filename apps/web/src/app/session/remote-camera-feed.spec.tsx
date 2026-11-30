/**
 * TKT-207ap — the remote camera feed at the render gate (hermetic, no venue).
 *
 * The rule under test is deliberately simple: a peer with a real, live,
 * enabled video track gets a <video> carrying that exact stream; a peer with
 * no video track gets the role="img" avatar. A stale `videoOff` flag must not
 * hide a live remote camera, and no blank <video> may ever be painted.
 *
 * jsdom 26 has no `MediaStream` constructor and no `srcObject` IDL property,
 * so the stream is a plain object. The attach is the production `VideoTile`'s
 * own effect — this spec never assigns `srcObject` itself.
 */

import { render, screen } from '@testing-library/react';
import VideoTile from '@/components/call/VideoTile';

interface FakeTrack {
  readonly kind: 'audio' | 'video';
  readonly enabled: boolean;
  readonly readyState: 'live' | 'ended';
  stop(): void;
}

const LIVE_VIDEO_TRACK: FakeTrack = {
  kind: 'video',
  enabled: true,
  readyState: 'live',
  stop: () => undefined,
};

/** The exact object injected into the tile — identity is asserted. */
function liveCameraStream(): MediaStream {
  return { getTracks: () => [LIVE_VIDEO_TRACK] } as unknown as MediaStream;
}

/** A video element whose `srcObject` is observable under jsdom. */
type VideoWithSrcObject = HTMLElement & { srcObject: unknown };

const emittedMarkers: string[] = [];

/**
 * Print one four-space marker, guarded to be emitted EXACTLY once per case.
 * The guard runs before the write (no prior emission) and after it (one now).
 */
function emitMarkerOnce(marker: string): void {
  const line = `    ${marker}=1\n`;
  expect(emittedMarkers.filter((entry) => entry === line)).toHaveLength(0);
  emittedMarkers.push(line);
  process.stdout.write(line);
  expect(emittedMarkers.filter((entry) => entry === line)).toHaveLength(1);
}

// jsdom's HTMLMediaElement.play is "not implemented" and returns undefined;
// stub it so the production effect's `el.play()` is observable and resolves.
const originalPlay = HTMLMediaElement.prototype.play;
let playSpy: jest.Mock;

beforeEach(() => {
  emittedMarkers.length = 0;
  playSpy = jest.fn().mockResolvedValue(undefined);
  HTMLMediaElement.prototype.play =
    playSpy as unknown as typeof HTMLMediaElement.prototype.play;
});

afterEach(() => {
  HTMLMediaElement.prototype.play = originalPlay;
});

describe('remote camera feed render gate (TKT-207ap)', () => {
  it('renders a live remote camera and never an avatar over it (REMOTE_TILE_RENDERS_LIVE_CAMERA)', () => {
    const cameraStream = liveCameraStream();
    const { container } = render(
      <>
        <VideoTile name="Ada Lovelace" variant="remote" stream={cameraStream} />
        <VideoTile name="No Camera" variant="remote" stream={null} />
      </>,
    );

    // (a) The camera-on peer has a <video> carrying the EXACT injected stream,
    // whose tracks contain the live, enabled video track.
    const videoElement = screen.getByLabelText('Ada Lovelace video');
    expect(videoElement.tagName).toBe('VIDEO');
    const video = videoElement as VideoWithSrcObject;
    expect(video.srcObject).toBe(cameraStream);
    const tracks = (
      video.srcObject as { getTracks(): FakeTrack[] }
    ).getTracks();
    expect(tracks).toContain(LIVE_VIDEO_TRACK);
    expect(
      tracks.some(
        (track) =>
          track.kind === 'video' &&
          track.enabled !== false &&
          track.readyState !== 'ended',
      ),
    ).toBe(true);
    // Exactly one video element — no second, fabricated frame.
    expect(container.querySelectorAll('video')).toHaveLength(1);

    // (b) No role="img" avatar in that camera-on tile.
    expect(video.parentElement?.querySelector('[role="img"]')).toBeNull();

    // (c) The no-camera peer renders the avatar and no <video> at all.
    const avatar = screen.getByLabelText('No Camera video');
    expect(avatar.getAttribute('role')).toBe('img');
    expect(avatar.querySelector('video')).toBeNull();
    expect(container.querySelectorAll('[role="img"]')).toHaveLength(1);

    emitMarkerOnce('REMOTE_TILE_RENDERS_LIVE_CAMERA');
  });

  it('a stale videoOff cannot hide a live remote video track (STALE_VIDEO_OFF_DOES_NOT_HIDE_LIVE_TRACK)', () => {
    const cameraStream = liveCameraStream();
    const { container } = render(
      <VideoTile
        name="Stale Flag Peer"
        variant="remote"
        stream={cameraStream}
        videoOff
      />,
    );

    const videoElement = screen.getByLabelText('Stale Flag Peer video');
    expect(videoElement.tagName).toBe('VIDEO');
    const video = videoElement as VideoWithSrcObject;
    expect(video.srcObject).toBe(cameraStream);
    expect(
      (video.srcObject as { getTracks(): FakeTrack[] }).getTracks(),
    ).toContain(LIVE_VIDEO_TRACK);
    expect(container.querySelector('[role="img"]')).toBeNull();
    expect(container.querySelectorAll('video')).toHaveLength(1);

    emitMarkerOnce('STALE_VIDEO_OFF_DOES_NOT_HIDE_LIVE_TRACK');
  });

  it('attaches and plays the SAME stream when a video mounts late (VIDEO_PLAY_ON_ATTACH)', () => {
    // One mutable track behind ONE stable stream object: it starts disabled
    // (avatar), then turns live/enabled in place (video), then dies again.
    const track = {
      kind: 'video' as const,
      enabled: false,
      readyState: 'live' as const,
      stop: () => undefined,
    };
    const sameStream = {
      getTracks: () => [track],
    } as unknown as MediaStream;

    const renderTile = () => (
      <VideoTile name="Alice Remote" variant="remote" stream={sameStream} />
    );
    const { container, rerender } = render(renderTile());

    // (a) Disabled track -> avatar fallback, no <video>, no play() yet.
    const avatar = screen.getByLabelText('Alice Remote video');
    expect(avatar.getAttribute('role')).toBe('img');
    expect(container.querySelectorAll('video')).toHaveLength(0);
    expect(playSpy).toHaveBeenCalledTimes(0);

    // (b) The SAME stream becomes live in place (no object identity change).
    track.enabled = true;
    rerender(renderTile());

    const videoElement = screen.getByLabelText('Alice Remote video');
    expect(videoElement.tagName).toBe('VIDEO');
    expect(container.querySelectorAll('video')).toHaveLength(1);
    const video = videoElement as VideoWithSrcObject;
    expect(video.srcObject).toBe(sameStream);
    expect(playSpy).toHaveBeenCalledTimes(1);

    // (c) A further rerender to no-live state must NOT play again.
    track.enabled = false;
    rerender(renderTile());

    expect(container.querySelectorAll('video')).toHaveLength(0);
    expect(
      screen.getByLabelText('Alice Remote video').getAttribute('role'),
    ).toBe('img');
    expect(playSpy).toHaveBeenCalledTimes(1);

    emitMarkerOnce('VIDEO_PLAY_ON_ATTACH');
  });
});
