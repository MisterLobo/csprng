'use client';

import styles from './ControlsBar.module.css';

export type CallSurface = 'session' | 'conference';
export type CallView = 'presentation' | 'gallery';

export interface ControlsBarProps {
  /** Surface word choice: session uses Camera/End, conference uses Video/Leave. */
  surface: CallSurface;
  muted: boolean;
  cameraOff: boolean;
  sharing: boolean;
  recording: boolean;
  transcriptOn: boolean;
  chatOpen?: boolean;
  reactionsActive?: boolean;
  handRaised?: boolean;
  annotateOn?: boolean;
  showAnnotate?: boolean;
  showTranscript?: boolean;
  showWorkflow?: boolean;
  showReactions?: boolean;
  showHandRaise?: boolean;
  showViewToggle?: boolean;
  view?: CallView;
  /** Reconnecting disables Share/Record with an explanatory tooltip. */
  reconnecting?: boolean;
  onToggleMute: () => void;
  onMicChevron?: () => void;
  onToggleCamera: () => void;
  onToggleShare: () => void;
  onWorkflow?: () => void;
  onToggleChat: () => void;
  onToggleRecord: () => void;
  onToggleTranscript?: () => void;
  onToggleAnnotate?: () => void;
  onReactions?: () => void;
  onToggleHand?: () => void;
  onViewChange?: (view: CallView) => void;
  onMore: () => void;
  onSettings?: () => void;
  onEnd: () => void;
}

export default function ControlsBar({
  surface,
  muted,
  cameraOff,
  sharing,
  recording,
  transcriptOn,
  chatOpen = false,
  reactionsActive = false,
  handRaised = false,
  annotateOn = false,
  showAnnotate = false,
  showTranscript = true,
  showWorkflow = true,
  showReactions = true,
  showHandRaise = false,
  showViewToggle = false,
  view = 'gallery',
  reconnecting = false,
  onToggleMute,
  onMicChevron,
  onToggleCamera,
  onToggleShare,
  onWorkflow,
  onToggleChat,
  onToggleRecord,
  onToggleTranscript,
  onToggleAnnotate,
  onReactions,
  onToggleHand,
  onViewChange,
  onMore,
  onSettings,
  onEnd,
}: ControlsBarProps) {
  const cameraLabel = surface === 'session' ? 'Camera' : 'Video';
  const shareLabel = sharing ? 'Stop Share' : 'Share';
  const recordLabel = recording ? 'Stop Rec' : 'Record';
  const endLabel = surface === 'session' ? 'End' : 'Leave';
  const endAriaLabel = surface === 'session' ? 'End call' : 'Leave';
  const unavailableTip = 'Unavailable while reconnecting';

  return (
    <div role="toolbar" aria-label="Call controls" className={styles.bar}>
      <div className={styles.micGroup}>
        <button
          type="button"
          className={muted ? styles.controlOff : styles.control}
          aria-label="Mute"
          aria-pressed={muted}
          onClick={onToggleMute}
        >
          <span aria-hidden="true">{muted ? '🔇' : '🎙'}</span>
          <span className={styles.controlLabel}>Mute</span>
        </button>
        {onMicChevron ? (
          <button
            type="button"
            className={styles.chevron}
            aria-label="Switch microphone"
            onClick={onMicChevron}
          >
            <span aria-hidden="true">▾</span>
          </button>
        ) : null}
      </div>

      <button
        type="button"
        className={cameraOff ? styles.controlOff : styles.control}
        aria-label={cameraLabel}
        aria-pressed={!cameraOff}
        onClick={onToggleCamera}
      >
        <span aria-hidden="true">{cameraOff ? '📷✕' : '📷'}</span>
        <span className={styles.controlLabel}>{cameraLabel}</span>
      </button>

      <button
        type="button"
        className={sharing ? styles.controlActive : styles.control}
        aria-label={shareLabel}
        aria-pressed={sharing}
        disabled={reconnecting && !sharing}
        title={reconnecting && !sharing ? unavailableTip : undefined}
        onClick={onToggleShare}
      >
        <span aria-hidden="true">🖥</span>
        <span className={styles.controlLabel}>{shareLabel}</span>
      </button>

      {showWorkflow ? (
        <button
          type="button"
          className={styles.control}
          aria-label="Workflow"
          onClick={onWorkflow}
        >
          <span aria-hidden="true">▦</span>
          <span className={styles.controlLabel}>Workflow</span>
        </button>
      ) : null}

      <button
        type="button"
        className={chatOpen ? styles.controlActive : styles.control}
        aria-label="Chat"
        aria-pressed={chatOpen}
        onClick={onToggleChat}
      >
        <span aria-hidden="true">💬</span>
        <span className={styles.controlLabel}>Chat</span>
      </button>

      <button
        type="button"
        className={recording ? styles.controlRecording : styles.control}
        aria-label={recordLabel}
        aria-pressed={recording}
        disabled={reconnecting && !recording}
        title={reconnecting && !recording ? unavailableTip : undefined}
        onClick={onToggleRecord}
      >
        <span aria-hidden="true">●</span>
        <span className={styles.controlLabel}>{recordLabel}</span>
      </button>

      {showTranscript ? (
        <button
          type="button"
          className={transcriptOn ? styles.controlActive : styles.control}
          aria-label="Transcript"
          aria-pressed={transcriptOn}
          onClick={onToggleTranscript}
        >
          <span aria-hidden="true">📝</span>
          <span className={styles.controlLabel}>Transcript</span>
        </button>
      ) : null}

      {showAnnotate ? (
        <button
          type="button"
          className={annotateOn ? styles.controlActive : styles.control}
          aria-label="Annotate"
          aria-pressed={annotateOn}
          onClick={onToggleAnnotate}
        >
          <span aria-hidden="true">✏️</span>
          <span className={styles.controlLabel}>Annotate</span>
        </button>
      ) : null}

      {showReactions ? (
        <button
          type="button"
          className={reactionsActive ? styles.controlActive : styles.control}
          aria-label="Reactions"
          aria-pressed={reactionsActive}
          onClick={onReactions}
        >
          <span aria-hidden="true">😊</span>
          <span className={styles.controlLabel}>Reactions</span>
        </button>
      ) : null}

      {showHandRaise ? (
        <button
          type="button"
          className={handRaised ? styles.controlActive : styles.control}
          aria-label="Raise hand"
          aria-pressed={handRaised}
          onClick={onToggleHand}
        >
          <span aria-hidden="true">✋</span>
          <span className={styles.controlLabel}>Raise hand</span>
        </button>
      ) : null}

      {showViewToggle ? (
        <div
          role="radiogroup"
          aria-label="Call view"
          className={styles.viewToggle}
        >
          <button
            type="button"
            role="radio"
            aria-checked={view === 'presentation'}
            aria-label="Presentation"
            className={
              view === 'presentation' ? styles.viewActive : styles.viewOption
            }
            onClick={() => onViewChange?.('presentation')}
          >
            Presentation
          </button>
          <button
            type="button"
            role="radio"
            aria-checked={view === 'gallery'}
            aria-label="Gallery"
            className={
              view === 'gallery' ? styles.viewActive : styles.viewOption
            }
            onClick={() => onViewChange?.('gallery')}
          >
            Gallery
          </button>
        </div>
      ) : null}

      {onSettings ? (
        <button
          type="button"
          className={styles.control}
          aria-label="Settings"
          onClick={onSettings}
        >
          <span aria-hidden="true">⚙</span>
          <span className={styles.controlLabel}>Settings</span>
        </button>
      ) : null}

      <button
        type="button"
        className={styles.control}
        aria-label="More"
        onClick={onMore}
      >
        <span aria-hidden="true">⋯</span>
        <span className={styles.controlLabel}>More</span>
      </button>

      <button
        type="button"
        className={styles.endButton}
        aria-label={endAriaLabel}
        onClick={onEnd}
      >
        <span aria-hidden="true">📞</span>
        <span className={styles.controlLabel}>{endLabel}</span>
      </button>
    </div>
  );
}
