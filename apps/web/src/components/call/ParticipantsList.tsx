'use client';

import styles from './ParticipantsList.module.css';

export interface Participant {
  id: string;
  name: string;
  isHost?: boolean;
  muted?: boolean;
  speaking?: boolean;
}

export interface ParticipantsListProps {
  participants: Participant[];
  showHeading?: boolean;
}

function tileLabel(p: Participant): string {
  let label = p.name;
  if (p.isHost) label += ', Host';
  if (p.muted) label += ', muted';
  if (p.speaking) label += ', speaking';
  return label;
}

export default function ParticipantsList({
  participants,
  showHeading = true,
}: ParticipantsListProps) {
  return (
    <section className={styles.section} aria-label="Participants">
      {showHeading ? (
        <h2 className={styles.heading}>People ({participants.length})</h2>
      ) : null}
      <ul role="list" aria-label="Participant tiles" className={styles.grid}>
        {participants.map((p) => (
          <li
            key={p.id}
            role="listitem"
            aria-label={tileLabel(p)}
            className={p.speaking ? styles.tileSpeaking : styles.tile}
          >
            <h2 className={styles.name}>{p.name}</h2>
            <span className={styles.flags}>
              {p.isHost ? <span className={styles.hostBadge}>Host</span> : null}
              {p.muted ? (
                <span className={styles.muteDot} title="Muted">
                  <span aria-hidden="true">🔇</span>
                </span>
              ) : null}
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}
