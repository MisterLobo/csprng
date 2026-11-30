'use client';

import QualityBadge, { type QualityLevel } from './QualityBadge';
import styles from './CallTopBar.module.css';

export interface CallTopBarProps {
  /** Room or conference title (visible topbar title renders as a paragraph; routes own the visually-hidden h1). */
  title: string;
  /** Transport connected maps to the Live badge. */
  live?: boolean;
  /** Monospace HH:MM:SS call duration. */
  duration?: string;
  /** Recording indicator on/off. */
  recording?: boolean;
  /** Connection-quality level for the embedded badge. */
  quality?: QualityLevel;
  /** Multiparty headcount; rendered as "N participants". */
  participantCount?: number;
  /** Workflow context line under the title (1-1 surface). */
  workflowContext?: string;
  /** Show the Share-invite affordance (conference surface). */
  showInvite?: boolean;
  onBack: () => void;
  onSettings: () => void;
  onMore: () => void;
  onShareInvite?: () => void;
  /** Whether the global navigation bar is currently visible (session room only). */
  navVisible?: boolean;
  /** When provided, renders the show/hide navigation toggle (session room only). */
  onToggleNav?: () => void;
}

export default function CallTopBar({
  title,
  live = false,
  duration,
  recording = false,
  quality = 'Excellent',
  participantCount,
  workflowContext,
  showInvite = false,
  onBack,
  onSettings,
  onMore,
  onShareInvite,
  navVisible,
  onToggleNav,
}: CallTopBarProps) {
  return (
    <header className={styles.topbar}>
      <button
        type="button"
        className={styles.backButton}
        aria-label="Back"
        onClick={onBack}
      >
        <span aria-hidden="true">←</span>
      </button>
      <div className={styles.titleBlock}>
        <p className={styles.title}>{title}</p>
        {workflowContext ? (
          <p className={styles.workflow}>{workflowContext}</p>
        ) : null}
      </div>
      {live ? <span className={styles.liveBadge}>Live</span> : null}
      {typeof participantCount === 'number' ? (
        <span className={styles.participants}>
          {participantCount} participants
        </span>
      ) : null}
      {duration ? (
        <span className={styles.duration} aria-label={`Duration ${duration}`}>
          {duration}
        </span>
      ) : null}
      {recording ? (
        <span className={styles.recIndicator} role="status">
          <span className={styles.recDot} aria-hidden="true" />
          Rec
        </span>
      ) : null}
      <QualityBadge level={quality} />
      {onToggleNav ? (
        <button
          type="button"
          className={styles.inviteButton}
          aria-label={navVisible ? 'Hide navigation' : 'Show navigation'}
          onClick={onToggleNav}
        >
          {navVisible ? 'Hide navigation' : 'Show navigation'}
        </button>
      ) : null}
      {showInvite ? (
        <button
          type="button"
          className={styles.inviteButton}
          aria-label="Share invite"
          onClick={onShareInvite}
        >
          Share invite
        </button>
      ) : null}
      <button
        type="button"
        className={styles.iconButton}
        aria-label="Settings"
        onClick={onSettings}
      >
        <span aria-hidden="true">⚙</span>
      </button>
      <button
        type="button"
        className={styles.iconButton}
        aria-label="More"
        onClick={onMore}
      >
        <span aria-hidden="true">⋯</span>
      </button>
    </header>
  );
}
