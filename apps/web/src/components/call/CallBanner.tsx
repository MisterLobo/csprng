'use client';

import styles from './CallBanner.module.css';

export type CallBannerVariant =
  | 'reconnecting'
  | 'join-failed'
  | 'connection-lost'
  | 'ticket-invalid'
  | 'room-full'
  | 'ended';

export interface BannerAction {
  label: string;
  onClick: () => void;
}

export interface CallBannerProps {
  variant: CallBannerVariant;
  /** Ended-state title; renders "{title} — Call ended". */
  title?: string;
  /** Optional detail row under the headline. */
  detail?: string;
  primary?: BannerAction;
  secondary?: BannerAction;
}

const COPY: Record<
  CallBannerVariant,
  { headline: (title?: string) => string }
> = {
  reconnecting: {
    headline: () => "Reconnecting… you'll rejoin automatically",
  },
  'join-failed': {
    headline: () =>
      "Couldn't join the call. Check your connection and try again.",
  },
  'connection-lost': {
    headline: () => 'Connection lost. Rejoin to continue.',
  },
  'ticket-invalid': {
    headline: () => 'This invite link is invalid or expired.',
  },
  'room-full': {
    headline: () => 'This call has ended.',
  },
  ended: {
    headline: (title) =>
      title ? `${title} — Call ended` : 'This call has ended.',
  },
};

export default function CallBanner({
  variant,
  title,
  detail,
  primary,
  secondary,
}: CallBannerProps) {
  const tone =
    variant === 'reconnecting'
      ? styles.warning
      : variant === 'ended'
        ? styles.neutral
        : styles.error;
  const role = variant === 'reconnecting' ? 'status' : 'alert';

  return (
    <div className={`${styles.banner} ${tone}`} role={role}>
      <p className={styles.headline}>{COPY[variant].headline(title)}</p>
      {detail ? <p className={styles.detail}>{detail}</p> : null}
      {primary || secondary ? (
        <div className={styles.actions}>
          {primary ? (
            <button
              type="button"
              className={styles.primary}
              onClick={primary.onClick}
            >
              {primary.label}
            </button>
          ) : null}
          {secondary ? (
            <button
              type="button"
              className={styles.secondary}
              onClick={secondary.onClick}
            >
              {secondary.label}
            </button>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
