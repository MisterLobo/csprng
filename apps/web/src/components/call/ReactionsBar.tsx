'use client';

import styles from './ReactionsBar.module.css';

export interface ReactionOption {
  emoji: string;
  name: string;
}

export interface ReactionsBarProps {
  reactions?: ReactionOption[];
  onReact?: (emoji: string) => void;
  handRaised?: boolean;
  onToggleHand?: () => void;
  disabled?: boolean;
}

const DEFAULT_REACTIONS: ReactionOption[] = [
  { emoji: '👍', name: 'thumbs up' },
  { emoji: '❤️', name: 'heart' },
  { emoji: '👏', name: 'clap' },
  { emoji: '😂', name: 'laugh' },
  { emoji: '🎉', name: 'celebrate' },
];

export default function ReactionsBar({
  reactions = DEFAULT_REACTIONS,
  onReact,
  handRaised = false,
  onToggleHand,
  disabled = false,
}: ReactionsBarProps) {
  return (
    <div className={styles.bar} role="toolbar" aria-label="Reactions">
      {reactions.map((r) => (
        <button
          key={r.emoji}
          type="button"
          className={styles.reaction}
          aria-label={`React with ${r.name}`}
          disabled={disabled}
          onClick={() => onReact?.(r.emoji)}
        >
          <span aria-hidden="true">{r.emoji}</span>
        </button>
      ))}
      {onToggleHand ? (
        <button
          type="button"
          className={handRaised ? styles.handActive : styles.hand}
          aria-label="Raise hand"
          aria-pressed={handRaised}
          disabled={disabled}
          onClick={onToggleHand}
        >
          <span aria-hidden="true">✋</span>
        </button>
      ) : null}
    </div>
  );
}
