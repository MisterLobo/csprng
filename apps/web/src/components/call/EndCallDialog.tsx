'use client';

import { useEffect, useId, useRef } from 'react';
import styles from './EndCallDialog.module.css';

export type EndConfirmReason = 'recording' | 'sharing';

export interface EndCallDialogProps {
  open: boolean;
  /** Confirm ONLY when recording or sharing (I7); null renders nothing. */
  reason: EndConfirmReason | null;
  onConfirm: () => void;
  onCancel: () => void;
}

/** I7 gate: immediate leave except when recording or sharing. */
export function shouldConfirmEndCall({
  recording,
  sharing,
}: {
  recording: boolean;
  sharing: boolean;
}): EndConfirmReason | null {
  if (recording) return 'recording';
  if (sharing) return 'sharing';
  return null;
}

const COPY: Record<EndConfirmReason, string> = {
  recording: 'Stop recording and end the call for everyone?',
  sharing: 'Stop sharing and end the call for everyone?',
};

export default function EndCallDialog({
  open,
  reason,
  onConfirm,
  onCancel,
}: EndCallDialogProps) {
  const titleId = useId();
  const dialogRef = useRef<HTMLDivElement | null>(null);
  const confirmRef = useRef<HTMLButtonElement | null>(null);
  const cancelRef = useRef<HTMLButtonElement | null>(null);

  useEffect(() => {
    if (!open || reason === null) return;
    const previouslyFocused = document.activeElement as HTMLElement | null;
    confirmRef.current?.focus();

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        onCancel();
        return;
      }
      if (e.key !== 'Tab') return;
      const focusables = [cancelRef.current, confirmRef.current].filter(
        (el): el is HTMLButtonElement => el !== null,
      );
      if (focusables.length === 0) return;
      const first = focusables[0] as HTMLButtonElement;
      const last = focusables[focusables.length - 1] as HTMLButtonElement;
      if (e.shiftKey && document.activeElement === first) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && document.activeElement === last) {
        e.preventDefault();
        first.focus();
      }
    };

    document.addEventListener('keydown', onKeyDown, true);
    return () => {
      document.removeEventListener('keydown', onKeyDown, true);
      previouslyFocused?.focus();
    };
  }, [open, reason, onCancel]);

  if (!open || reason === null) return null;

  return (
    <div className={styles.scrim}>
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        className={styles.dialog}
      >
        <h2 id={titleId} className={styles.title}>
          {COPY[reason]}
        </h2>
        <div className={styles.actions}>
          <button
            type="button"
            ref={cancelRef}
            className={styles.secondary}
            onClick={onCancel}
          >
            Cancel
          </button>
          <button
            type="button"
            ref={confirmRef}
            className={styles.danger}
            onClick={onConfirm}
          >
            End call
          </button>
        </div>
      </div>
    </div>
  );
}
