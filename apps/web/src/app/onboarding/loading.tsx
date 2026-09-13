import styles from './wizard.module.css';
import { WizardShell } from './WizardShell';

export default function OnboardingLoading() {
  return (
    <WizardShell
      activeStep={1}
      title="Configure Your Organization"
      subtitle="Set up your platform org details"
    >
      <div
        className={`${styles.alert} ${styles.alertInfo}`}
        role="status"
        aria-live="polite"
      >
        Loading…
      </div>
    </WizardShell>
  );
}
