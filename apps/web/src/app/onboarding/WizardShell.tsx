import type { ReactNode } from 'react';
import Link from 'next/link';
import styles from './wizard.module.css';

const STEPS = ['Organization', 'Team', 'Billing', 'Complete'] as const;

export interface WizardShellProps {
  /** 1-based active step (T1–T4). */
  activeStep: 1 | 2 | 3 | 4;
  title: string;
  subtitle: string;
  children: ReactNode;
}

/**
 * Shared wizard chrome (TKT-044 mockup header + step indicator).
 * Copy preserves the TKT-046 two-phase expectation: the header describes
 * org configuration only — no provisioning internals leak into T1–T3.
 * Auth links point at the real auth pages (TKT-045); they are links, not
 * re-implemented forms.
 */
export function WizardShell({
  activeStep,
  title,
  subtitle,
  children,
}: WizardShellProps) {
  return (
    <div className={styles.page}>
      <div className={styles.container}>
        <div className={styles.header}>
          <h1>{title}</h1>
          <p>{subtitle}</p>
        </div>
        <nav aria-label="Onboarding progress" className={styles.authRow}>
          <Link href="/auth/login">Sign in</Link>
          <Link href="/auth/register">Create account</Link>
        </nav>
        <ol className={styles.steps} aria-label="Setup steps">
          {STEPS.map((label, index) => {
            const step = (index + 1) as 1 | 2 | 3 | 4;
            const state =
              step < activeStep
                ? styles.stepDone
                : step === activeStep
                  ? styles.stepActive
                  : '';
            return (
              <li
                key={label}
                className={`${styles.step} ${state}`}
                aria-current={step === activeStep ? 'step' : undefined}
              >
                <span className={styles.stepNum} aria-hidden="true">
                  {step < activeStep ? '✓' : step}
                </span>
                <div className={styles.stepLabel}>{label}</div>
              </li>
            );
          })}
        </ol>
        <div className={styles.body}>{children}</div>
      </div>
    </div>
  );
}
