'use client';

import styles from './PermissionPrompt.module.css';

export type PermissionReason = 'denied' | 'no-devices' | 'media-failed';

export interface PermissionPromptProps {
  reason: PermissionReason;
  /** Allow-and-retry guidance (re-requests permission). */
  onRetry?: () => void;
  /** Watch-and-listen path without a camera. */
  onContinueWithoutCamera?: () => void;
  retryLabel?: string;
  continueLabel?: string;
}

const COPY: Record<PermissionReason, { title: string; body: string }> = {
  denied: {
    title: 'Camera and mic are blocked',
    body: 'Camera and mic are blocked. Allow access to join with audio and video.',
  },
  'no-devices': {
    title: 'No camera or microphone found',
    body: 'No camera or microphone found. You can still join to watch and listen.',
  },
  'media-failed': {
    title: 'Camera or mic unavailable',
    body: 'Camera or mic unavailable. Check your device settings, then try again — or continue without a camera.',
  },
};

export default function PermissionPrompt({
  reason,
  onRetry,
  onContinueWithoutCamera,
  retryLabel = 'Try again',
  continueLabel = 'Continue without camera',
}: PermissionPromptProps) {
  const copy = COPY[reason];

  return (
    <div className={styles.prompt} role="alert">
      <h2 className={styles.title}>{copy.title}</h2>
      <p className={styles.body}>{copy.body}</p>
      {reason === 'denied' ? (
        <p className={styles.hint}>
          Open the browser site settings for this page, set Camera and
          Microphone to Allow, then try again.
        </p>
      ) : null}
      <div className={styles.actions}>
        {onRetry ? (
          <button type="button" className={styles.primary} onClick={onRetry}>
            {retryLabel}
          </button>
        ) : null}
        {onContinueWithoutCamera ? (
          <button
            type="button"
            className={styles.secondary}
            onClick={onContinueWithoutCamera}
          >
            {continueLabel}
          </button>
        ) : null}
      </div>
    </div>
  );
}
