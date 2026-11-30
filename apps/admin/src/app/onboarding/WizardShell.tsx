import { clsx } from 'clsx';
import type { ReactNode } from 'react';
import Link from 'next/link';
import {
  wzAuthLink,
  wzAuthRow,
  wzBody,
  wzContainer,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzPage,
  wzStep,
  wzStepLabel,
  wzStepLabelActive,
  wzStepNum,
  wzStepNumActive,
  wzSteps,
} from './wizard-ui';

const STEPS = [
  'Organization',
  'Team',
  'Billing',
  'Contract',
  'Complete',
] as const;

export interface WizardShellProps {
  /** 1-based active step (T1–T5). Contract is step 4; Complete is step 5. */
  activeStep: 1 | 2 | 3 | 4 | 5;
  title: string;
  subtitle: string;
  children: ReactNode;
}

/**
 * Shared wizard chrome (TKT-044 mockup header + step indicator).
 * Copy preserves the TKT-046 two-phase expectation: the header describes
 * org configuration only — no provisioning internals leak into T1–T3.
 * Nav links point at the admin surface's own pages (TKT-277e): the
 * marketplace auth pages live on `apps/web` and do not exist on this
 * origin, so the web wizard's `/auth/*` links are replaced with the
 * admin-surface equivalents (tenant settings, provisioning status).
 */
export function WizardShell({
  activeStep,
  title,
  subtitle,
  children,
}: WizardShellProps) {
  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>{title}</h1>
          <p className={wzHeaderSub}>{subtitle}</p>
        </div>
        <nav aria-label="Onboarding progress" className={wzAuthRow}>
          <Link className={wzAuthLink} href="/settings">
            Tenant settings
          </Link>
          <Link className={wzAuthLink} href="/provisioning">
            Provisioning status
          </Link>
        </nav>
        <ol className={wzSteps} aria-label="Setup steps">
          {STEPS.map((label, index) => {
            const step = (index + 1) as 1 | 2 | 3 | 4 | 5;
            const isDone = step < activeStep;
            const isActive = step === activeStep;
            return (
              <li
                key={label}
                className={wzStep}
                aria-current={isActive ? 'step' : undefined}
              >
                <span
                  className={clsx(
                    wzStepNum,
                    (isDone || isActive) && wzStepNumActive,
                  )}
                  aria-hidden="true"
                >
                  {isDone ? '✓' : step}
                </span>
                <div
                  className={clsx(wzStepLabel, isActive && wzStepLabelActive)}
                >
                  {label}
                </div>
              </li>
            );
          })}
        </ol>
        <div className={wzBody}>{children}</div>
      </div>
    </div>
  );
}
