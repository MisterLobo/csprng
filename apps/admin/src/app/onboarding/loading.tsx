import { clsx } from 'clsx';
import { WizardShell } from './WizardShell';
import { wzAlert, wzAlertInfo } from './wizard-ui';

export default function OnboardingLoading() {
  return (
    <WizardShell
      activeStep={1}
      title="Configure Your Organization"
      subtitle="Set up your platform org details"
    >
      <div
        className={clsx(wzAlert, wzAlertInfo)}
        role="status"
        aria-live="polite"
      >
        Loading…
      </div>
    </WizardShell>
  );
}
