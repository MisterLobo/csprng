'use client';
import styles from './provider-invite-accept.module.css';

export default function AuthProviderInviteAcceptPage() {
  return (
    <div className={styles.container} role="main">
      <div className={styles.card}>
        <div className={styles.header}>
          <h1>Provider Invite</h1>
          <p>You&apos;ve been invited to join a tenant</p>
        </div>
        <div className={styles.formBody}>
          <div className={styles.orgBanner} aria-label="Organization context">
            <div className={styles.orgName}>Acme Corp</div>
            <span className={styles.orgBadge}>Provider</span>
          </div>
          <div className={styles.privacyBanner} role="note">
            This invite is scoped to this organization. Accepting grants access
            only to this tenant.
          </div>
          <div className={styles.actions}>
            <button
              className={`${styles.btn} ${styles.btnPrimary}`}
              aria-label="Accept provider invite"
              type="button"
            >
              Accept Invite
            </button>
            <button
              className={`${styles.btn} ${styles.btnSecondary}`}
              aria-label="Decline provider invite"
              type="button"
            >
              Decline
            </button>
          </div>
          <div className={styles.registerPrompt}>
            Already have an account? <a href="/auth/login">Sign in</a>
          </div>
        </div>
      </div>
    </div>
  );
}
