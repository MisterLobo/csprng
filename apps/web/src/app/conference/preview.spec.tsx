/**
 * Conference lobby camera-preview playback contract (TKT-207m, 2026-10-21).
 *
 * Venue-free: the page is driven through its existing `deps` seam and the
 * browser media surface is stubbed, because jsdom 26.1.0 has NO
 * `MediaStream`, NO `navigator.mediaDevices`, and NO `srcObject` IDL
 * property, and its `HTMLMediaElement.play` is NOT implemented (it logs
 * "Not implemented" and returns `undefined`). So the stream is a FABRICATED
 * plain object, `getUserMedia` is stubbed, the stream is attached by
 * property assignment, and `play` is stubbed to return a RESOLVED PROMISE —
 * the production code chains `.catch()` on the returned promise, and a spy
 * that merely records the call (returning `undefined`) would leave that
 * `.catch()` on `undefined` and throw.
 *
 * The bar proves the ATTACHMENT CONTRACT — the element is configured to
 * autoplay, the stream is attached, and playback is started EXACTLY ONCE on
 * the attach and NEVER without a stream. It does NOT prove pixels: jsdom
 * paints nothing.
 */

import { render, screen, waitFor } from '@testing-library/react';
import ConferenceRoomPage, { type ConferenceRoomDeps } from './[roomId]/page';

/**
 * Hermetic deps: this surface never joins, so every seam that would reach a
 * server throws loudly instead of touching the network.
 */
const deps: ConferenceRoomDeps = {
  signalingConnector: () => {
    throw new Error('stub: the preview spec never opens a signaling socket');
  },
  deviceFactory: () => {
    throw new Error('stub: the preview spec never loads a device');
  },
  backendLoader: async () => {
    throw new Error('stub: the preview spec never loads a crypto backend');
  },
  sessionId: 'preview-spec-1',
};

/**
 * The fabricated stream. jsdom has no `MediaStream` constructor, and the
 * page calls `stream.getTracks()` on its cancelled path — so `getTracks` is
 * required, not optional.
 */
function makeFakeStream(): MediaStream {
  return {
    getTracks: () => [{ stop: () => undefined }],
  } as unknown as MediaStream;
}

/** A video element whose `srcObject` the page assigns by property. */
type PreviewElement = HTMLVideoElement & { srcObject: unknown };

function previewElement(): PreviewElement {
  return screen.getByLabelText('Camera preview') as PreviewElement;
}

/**
 * Install the `navigator.mediaDevices` seam jsdom lacks. The page probes
 * `navigator.mediaDevices?.getUserMedia`, so a missing seam would take the
 * "no devices" branch and never attach a stream at all.
 */
function installMediaDevices(getUserMedia: () => Promise<MediaStream>): void {
  Object.defineProperty(navigator, 'mediaDevices', {
    configurable: true,
    writable: true,
    value: { getUserMedia },
  });
}

let playSpy: jest.SpyInstance;

beforeEach(() => {
  // The stub MUST return a promise: the production code chains `.catch()`
  // on the result of `play()`, and jsdom's own `play()` returns `undefined`.
  playSpy = jest
    .spyOn(HTMLMediaElement.prototype, 'play')
    .mockResolvedValue(undefined);
});

afterEach(() => {
  playSpy.mockRestore();
  playSpy = undefined as unknown as jest.SpyInstance;
  Reflect.deleteProperty(navigator, 'mediaDevices');
});

describe('conference lobby camera preview (TKT-207m)', () => {
  it('starts playback when the camera stream attaches (PREVIEW_AUTOPLAY_ATTACHED)', async () => {
    const stream = makeFakeStream();
    installMediaDevices(async () => stream);

    render(<ConferenceRoomPage deps={deps} />);

    const preview = previewElement();

    // The page's own attach site assigns the stream.
    await waitFor(() => {
      expect(preview.srcObject).toBe(stream);
    });

    // The element is configured to autoplay (jsdom DOES reflect `autoplay`
    // as a boolean IDL property).
    expect(preview.autoplay).toBe(true);
    // The stream is attached.
    expect(preview.srcObject).toBe(stream);
    // Playback was started EXACTLY ONCE — the CALL COUNT, never a bare
    // "was called": a count of 1 is what kills a double-play mutant.
    expect(playSpy).toHaveBeenCalledTimes(1);

    console.log('PREVIEW_AUTOPLAY_ATTACHED');
  });

  it('never starts playback when the camera is denied (PREVIEW_NO_PLAY_WITHOUT_STREAM)', async () => {
    installMediaDevices(async () => {
      throw new Error('stub: camera denied');
    });

    render(<ConferenceRoomPage deps={deps} />);

    // The denied branch landed — the permission prompt is up.
    await waitFor(() => {
      expect(screen.getByText('Camera and mic are blocked')).toBeTruthy();
    });

    // No stream was attached (jsdom has no `srcObject` IDL property, so an
    // untouched element reads `undefined`).
    expect(previewElement().srcObject ?? null).toBeNull();
    // ... so playback was NEVER started: the count is exactly 0.
    expect(playSpy).toHaveBeenCalledTimes(0);

    console.log('PREVIEW_NO_PLAY_WITHOUT_STREAM');
  });
});
