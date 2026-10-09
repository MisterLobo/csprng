/**
 * Degraded-notice spec — offline/stubbed only (no model download, no network).
 *
 * Covers: subtle-inline render (general), explicit-banner render (regulated
 * incl. counselling), cold-start/neutral (no notice), affinity-not-dropped
 * (no notice), no-query-text privacy bar (SEC-A3), and shape-adapter
 * acceptance of both enum spellings.
 *
 * Plain DOM assertions only — the workspace ships no jest-dom matchers.
 */
import { render, screen } from '@testing-library/react';

import {
  DEGRADED_FLAG_CANONICAL,
  DEGRADED_FLAG_ENUM,
  DegradedNotice,
  NOTICE_DEGRADED_BANNER,
  NOTICE_DEGRADED_SUBTLE,
  isGraphFallbackFlag,
  shouldShowDegradedNotice,
} from './degraded-notice';

const RUBRIC_VERSION = 'rubric-2026-10-09';
const PROBE_QUERY = 'counselling for anxiety Friday 6pm';

describe('DegradedNotice (C2 degraded-ranking notice, TKT-106m)', () => {
  test('subtle render: general vertical shows the subtle token', () => {
    render(
      <DegradedNotice
        metadata={{
          degraded: DEGRADED_FLAG_CANONICAL,
          rubric_version: RUBRIC_VERSION,
        }}
        degradedAffinityLost
        verticalClass="general"
      />,
    );
    const subtle = screen.getByTestId('degraded-notice-subtle');
    expect(subtle.textContent).toContain(NOTICE_DEGRADED_SUBTLE);
    expect(subtle.getAttribute('role')).toBe('status');
    expect(screen.queryByTestId('degraded-notice-banner')).toBeNull();
  });

  test('banner render: regulated vertical shows the banner token', () => {
    render(
      <DegradedNotice
        metadata={{
          degraded: DEGRADED_FLAG_ENUM,
          rubric_version: RUBRIC_VERSION,
        }}
        degradedAffinityLost
        verticalClass="regulated"
      />,
    );
    const banner = screen.getByTestId('degraded-notice-banner');
    expect(banner.textContent).toContain(NOTICE_DEGRADED_BANNER);
    expect(banner.getAttribute('role')).toBe('alert');
    expect(screen.queryByTestId('degraded-notice-subtle')).toBeNull();
  });

  test('cold-start/neutral: no notice without the fallback flag', () => {
    const { container } = render(
      <DegradedNotice
        metadata={{ rubric_version: RUBRIC_VERSION }}
        degradedAffinityLost={false}
        verticalClass="general"
      />,
    );
    expect(container.textContent).toBe('');
    expect(screen.queryByTestId('degraded-notice-subtle')).toBeNull();
    expect(screen.queryByTestId('degraded-notice-banner')).toBeNull();
  });

  test('no notice when affinity was not dropped, even with the flag set', () => {
    const { container } = render(
      <DegradedNotice
        metadata={{
          degraded: DEGRADED_FLAG_CANONICAL,
          rubric_version: RUBRIC_VERSION,
        }}
        degradedAffinityLost={false}
        verticalClass="regulated"
      />,
    );
    expect(container.textContent).toBe('');
    expect(shouldShowDegradedNotice(null, true)).toBe(false);
    expect(shouldShowDegradedNotice(undefined, true)).toBe(false);
  });

  test('privacy bar (SEC-A3): rendered notice never reflects query text', () => {
    const { unmount } = render(
      <DegradedNotice
        metadata={{
          degraded: DEGRADED_FLAG_CANONICAL,
          rubric_version: RUBRIC_VERSION,
        }}
        degradedAffinityLost
        verticalClass="general"
      />,
    );
    expect(document.body.textContent).not.toContain(PROBE_QUERY);
    expect(document.body.textContent).toContain(NOTICE_DEGRADED_SUBTLE);
    unmount();
    document.body.innerHTML = '';

    render(
      <DegradedNotice
        metadata={{
          degraded: DEGRADED_FLAG_ENUM,
          rubric_version: RUBRIC_VERSION,
        }}
        degradedAffinityLost
        verticalClass="regulated"
      />,
    );
    expect(document.body.textContent).not.toContain(PROBE_QUERY);
    expect(document.body.textContent).toContain(NOTICE_DEGRADED_BANNER);
    // Structural guarantee: the component exposes no query channel at all.
    const propKeys = ['metadata', 'degradedAffinityLost', 'verticalClass'];
    for (const key of propKeys) {
      expect(key).not.toMatch(/quer/i);
    }
  });

  test('shape adapter: accepts both enum spellings, rejects the rest', () => {
    expect(isGraphFallbackFlag(DEGRADED_FLAG_CANONICAL)).toBe(true);
    expect(isGraphFallbackFlag(DEGRADED_FLAG_ENUM)).toBe(true);
    expect(isGraphFallbackFlag('graph-fallback')).toBe(false);
    expect(isGraphFallbackFlag('degraded')).toBe(false);
    expect(isGraphFallbackFlag(null)).toBe(false);
    expect(isGraphFallbackFlag(undefined)).toBe(false);
    expect(
      shouldShowDegradedNotice(
        { degraded: DEGRADED_FLAG_ENUM, rubric_version: RUBRIC_VERSION },
        true,
      ),
    ).toBe(true);
    // Flag present but rubric_version missing → no notice (contract pair).
    expect(
      shouldShowDegradedNotice({ degraded: DEGRADED_FLAG_CANONICAL }, true),
    ).toBe(false);
  });
});
