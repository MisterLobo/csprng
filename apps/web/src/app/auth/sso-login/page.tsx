'use client';
import styles from '../login/login.module.css';

export default function AuthSSOLoginPage() {
  return (
    <div className={styles.container} role="main">
      <div className={styles.card}>
        <div className={styles.header}>
          <h1>Enterprise Login</h1>
          <p>Sign in with your organization&apos;s identity provider</p>
        </div>
        <div className={styles.formBody}>
          <div className={styles.orgBanner} aria-label="Tenant context">
            <div className={styles.orgName}>Enterprise Tenant</div>
          </div>
          <div className={styles.privacyBanner} role="note">
            You will be redirected to your organization&apos;s identity provider
            for authentication.
          </div>
          <a
            href="#"
            className={`${styles.btn} ${styles.btnPrimary}`}
            aria-label="Continue with Enterprise SSO"
          >
            Continue with Enterprise SSO
          </a>
          <div
            className={styles.oauthDivider}
            role="separator"
            aria-hidden="true"
          >
            <span>or</span>
          </div>
          <a
            href="/auth/login"
            className={`${styles.btn} ${styles.btnSecondary}`}
            aria-label="Use standard login instead"
          >
            Standard Login
          </a>
        </div>
      </div>
    </div>
  );
}
