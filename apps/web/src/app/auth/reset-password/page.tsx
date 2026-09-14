'use client';
import styles from '../login/login.module.css';

export default function AuthResetPasswordPage() {
  return (
    <div className={styles.container} role="main">
      <div className={styles.card}>
        <div className={styles.header}>
          <h1>Reset Password</h1>
          <p>Set a new secure password</p>
        </div>
        <div className={styles.formBody}>
          <form
            aria-label="Reset password form"
            onSubmit={(e) => e.preventDefault()}
          >
            <div className={styles.formGroup}>
              <label htmlFor="newPassword">New password</label>
              <input
                type="password"
                id="newPassword"
                name="newPassword"
                placeholder="Enter new password"
                autoComplete="new-password"
                aria-required="true"
              />
            </div>
            <div className={styles.formGroup}>
              <label htmlFor="confirmPassword">Confirm password</label>
              <input
                type="password"
                id="confirmPassword"
                name="confirmPassword"
                placeholder="Confirm new password"
                autoComplete="new-password"
                aria-required="true"
              />
            </div>
            <button
              type="submit"
              className={`${styles.btn} ${styles.btnPrimary}`}
              aria-label="Reset password with OPAQUE authentication"
            >
              Reset Password
            </button>
          </form>
          <p className={styles.privacyHint} role="contentinfo">
            🔒 Your password is never sent to our servers
          </p>
        </div>
      </div>
    </div>
  );
}
