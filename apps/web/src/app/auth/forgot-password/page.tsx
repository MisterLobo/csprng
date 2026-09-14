'use client';
import styles from './forgot-password.module.css';

export default function AuthForgotPasswordPage() {
  return (
    <div className={styles.container} role="main">
      <div className={styles.card}>
        <div className={styles.header}>
          <h1>Forgot Password</h1>
          <p>We&apos;ll help you recover access</p>
        </div>
        <div className={styles.formBody}>
          <p className={styles.genericMessage}>
            If an account exists for the provided email, instructions will be
            sent.
          </p>
          <form
            aria-label="Forgot password form"
            onSubmit={(e) => e.preventDefault()}
          >
            <div className={styles.formGroup}>
              <label htmlFor="email">Email</label>
              <input
                type="email"
                id="email"
                name="email"
                placeholder="alex@example.com"
                autoComplete="email"
                aria-required="true"
              />
            </div>
            <button
              type="submit"
              className={`${styles.btn} ${styles.btnPrimary}`}
              aria-label="Send recovery instructions"
            >
              Send Instructions
            </button>
          </form>
          <div className={styles.registerPrompt}>
            <a href="/auth/login">Back to sign in</a>
          </div>
        </div>
      </div>
    </div>
  );
}
