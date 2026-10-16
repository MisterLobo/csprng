'use client';

import { useEffect, useRef, useState } from 'react';
import styles from './QualityBadge.module.css';

export type QualityLevel = 'Excellent' | 'Good' | 'Fair' | 'Poor';

export interface QualityStats {
  /** Packet-loss percent from the transport stats report. */
  lossPercent: number;
  /** Round-trip time in milliseconds. */
  rttMs: number;
  /** Jitter in milliseconds; above 100ms demotes one level. */
  jitterMs: number;
}

export interface QualityBadgeProps {
  /** Latest stats reading; the badge keeps a rolling 5s window internally. */
  stats?: QualityStats | null;
  /** Explicit override (pre-join, tests); skips the window mapping. */
  level?: QualityLevel;
  /** Downgrade hint copy shown at Poor (SP4). */
  downgradeHint?: string;
}

export const DOWNGRADE_HINT =
  'Your connection is weak — turning off your camera may help.';

const WINDOW_MS = 5000;
const ANNOUNCE_MIN_MS = 10000;
const ORDER: QualityLevel[] = ['Excellent', 'Good', 'Fair', 'Poor'];

/** Fixed SP6 mapping: loss/RTT thresholds, jitter demotes one level. */
export function mapQualityLevel(
  lossPercent: number,
  rttMs: number,
  jitterMs: number,
): QualityLevel {
  let level: QualityLevel = 'Excellent';
  if (lossPercent >= 5 || rttMs >= 400) level = 'Poor';
  else if (lossPercent >= 2 || rttMs >= 250) level = 'Fair';
  else if (lossPercent >= 0.5 || rttMs >= 120) level = 'Good';
  if (jitterMs > 100) {
    const idx = Math.min(ORDER.length - 1, ORDER.indexOf(level) + 1);
    level = ORDER[idx] as QualityLevel;
  }
  return level;
}

const LIT_BARS: Record<QualityLevel, number> = {
  Excellent: 4,
  Good: 3,
  Fair: 2,
  Poor: 1,
};

interface Reading {
  at: number;
  stats: QualityStats;
}

export default function QualityBadge({
  stats = null,
  level: levelOverride,
  downgradeHint = DOWNGRADE_HINT,
}: QualityBadgeProps) {
  const windowRef = useRef<Reading[]>([]);
  const lastAnnouncedRef = useRef<number>(0);
  const [level, setLevel] = useState<QualityLevel>(
    levelOverride ?? 'Excellent',
  );
  const [announced, setAnnounced] = useState<QualityLevel | null>(null);

  useEffect(() => {
    if (levelOverride) {
      setLevel(levelOverride);
      return;
    }
    if (!stats) return;
    const now = Date.now();
    windowRef.current = [
      ...windowRef.current.filter((r) => now - r.at <= WINDOW_MS),
      { at: now, stats },
    ];
    const worst = windowRef.current.reduce(
      (acc, r) => ({
        lossPercent: Math.max(acc.lossPercent, r.stats.lossPercent),
        rttMs: Math.max(acc.rttMs, r.stats.rttMs),
        jitterMs: Math.max(acc.jitterMs, r.stats.jitterMs),
      }),
      { lossPercent: 0, rttMs: 0, jitterMs: 0 },
    );
    const next = mapQualityLevel(
      worst.lossPercent,
      worst.rttMs,
      worst.jitterMs,
    );
    setLevel((prev) => {
      if (prev !== next && now - lastAnnouncedRef.current >= ANNOUNCE_MIN_MS) {
        lastAnnouncedRef.current = now;
        setAnnounced(next);
      }
      return next;
    });
  }, [stats, levelOverride]);

  const lit = LIT_BARS[level];

  return (
    <span
      className={level === 'Poor' ? styles.badgePoor : styles.badge}
      title={level === 'Poor' ? downgradeHint : undefined}
    >
      <span className={styles.bars} aria-hidden="true">
        {[0, 1, 2, 3].map((i) => (
          <span key={i} className={i < lit ? styles.barLit : styles.bar} />
        ))}
      </span>
      <span className={styles.word}>{level}</span>
      <span className={styles.visuallyHidden} role="status" aria-live="polite">
        {announced ? `Connection: ${announced}` : ''}
      </span>
      {stats ? (
        <details className={styles.details}>
          <summary className={styles.summary}>Stats</summary>
          <span>
            loss {stats.lossPercent.toFixed(1)}% · rtt {Math.round(stats.rttMs)}
            ms · jitter {Math.round(stats.jitterMs)}ms
          </span>
        </details>
      ) : null}
    </span>
  );
}
