'use client';

import Link from 'next/link';
import { clsx } from 'clsx';
import { WizardShell } from './WizardShell';
import {
  wzAlert,
  wzAlertError,
  wzBtn,
  wzBtnGroup,
  wzBtnPrimary,
  wzBtnSecondary,
} from './wizard-ui';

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
      <div className={clsx(wzAlert, wzAlertError)} role="alert">
        Something went wrong loading this step. No data was changed.
        {error.digest ? ` (ref ${error.digest})` : ''}
      </div>
      <div className={wzBtnGroup}>
        <button
          type="button"
          className={clsx(wzBtn, wzBtnPrimary, 'flex-1')}
          onClick={reset}
        >
          Try again
        </button>
        <Link
          className={clsx(
            wzBtn,
            wzBtnSecondary,
            'block flex-1 text-center no-underline',
          )}
          href="/onboarding/organization"
        >
          Back to step 1
        </Link>
      </div>
    </WizardShell>
  );
}
