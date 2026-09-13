'use client';

import Link from 'next/link';
import styles from './wizard.module.css';
import { WizardShell } from './WizardShell';

export default function OnboardingError({
  error,
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  return (
    <WizardShell
      activeStep={1}
      title="Configure Your Organization"
      subtitle="Set up your platform org details"
    >
      <div className={`${styles.alert} ${styles.alertError}`} role="alert">
        Something went wrong loading this step. No data was changed.
        {error.digest ? ` (ref ${error.digest})` : ''}
      </div>
      <div className={styles.btnGroup}>
        <button
          type="button"
          className={`${styles.btn} ${styles.btnPrimary}`}
          onClick={reset}
        >
          Try again
        </button>
        <Link
          className={`${styles.btn} ${styles.btnSecondary}`}
          href="/onboarding/organization"
        >
          Back to step 1
        </Link>
      </div>
    </WizardShell>
  );
}
