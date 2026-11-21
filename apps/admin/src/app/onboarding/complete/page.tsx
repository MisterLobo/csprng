'use client';

import { Suspense, useCallback, useEffect, useRef, useState } from 'react';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import {
  JourneyApiError,
  type TenantStatus,
  type TenantStatusResponse,
} from '@/lib/tenant-journey/api';
import { tenantJourneyApi } from '@/lib/bootstrap-tenant-journey/api';
import {
  clearWizardDraft,
  loadWizardDraft,
  stableIdempotencyKey,
} from '@/lib/tenant-journey/wizard-state';
import { WizardShell } from '../WizardShell';
import { clsx } from 'clsx';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzAlertSuccess,
  wzBtn,
  wzBtnGroup,
  wzBtnPrimary,
  wzBtnSecondary,
  wzChecklist,
  wzChecklistItem,
  wzFieldError,
  wzHelp,
  wzProgressActive,
  wzProgressDone,
  wzProgressDot,
  wzProgressFailed,
  wzProgressItem,
  wzProgressList,
  wzSuccessHeader,
  wzSuccessSub,
  wzSuccessTitle,
} from '../wizard-ui';

const POLL_INTERVAL_MS = 3000;

type Phase =
  | 'ready'
  | 'completing'
  | 'polling'
  | 'done'
  | 'pending_accept'
  | 'failed'
  | 'unavailable';

function stepClass(status: string): string {
  const s = status.toLowerCase();
  if (
    s === 'done' ||
    s === 'complete' ||
    s === 'succeeded' ||
    s === 'success'
  ) {
    return clsx(wzProgressDot, wzProgressDone);
  }
  if (s === 'failed' || s === 'error') {
    return clsx(wzProgressDot, wzProgressFailed);
  }
  if (s === 'in_progress' || s === 'running' || s === 'pending') {
    return clsx(wzProgressDot, wzProgressActive);
  }
  return wzProgressDot;
}

function friendlyError(err: unknown): string {
  if (err instanceof JourneyApiError) {
    if (err.isBackendAbsent) {
      return 'The server is unavailable right now (backend not reachable). Progress cannot load — retry in a moment. Nothing shown here is mocked.';
    }
    if (err.code === 'use_retry') {
      return 'A previous setup attempt failed. Use “Retry setup” below to resume — it is safe to retry.';
    }
    if (err.code === 'invalid_or_expired') {
      return 'Your session expired. Sign in again, then retry.';
    }
    return err.message;
  }
  return 'Something went wrong. Please try again.';
}

/**
 * Phase 1 terminal classification (ADR-049 F-TOJ / ADR-011a two-phase model).
 * The pinned Phase 1 terminal is `pending_accept`: the invite has been sent
 * and the first admin has not accepted yet — a SUCCESS, not the legacy
 * "active/done" screen. `active` is kept for legacy/completed journeys so
 * they still render the existing success state. Every terminal read (poll,
 * reload, complete response) goes through here so the two cannot drift.
 */
function phase1Terminal(
  status: TenantStatus,
): 'done' | 'pending_accept' | null {
  if (status === 'pending_accept') return 'pending_accept';
  if (status === 'active') return 'done';
  return null;
}

function CompleteStepInner() {
  const searchParams = useSearchParams();
  const slug = searchParams.get('slug') ?? loadWizardDraft()?.slug ?? '';

  const [phase, setPhase] = useState<Phase>('ready');
  const [status, setStatus] = useState<TenantStatusResponse | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const pollTimer = useRef<ReturnType<typeof setInterval> | null>(null);

  const stopPolling = useCallback(() => {
    if (pollTimer.current) {
      clearInterval(pollTimer.current);
      pollTimer.current = null;
    }
  }, []);

  useEffect(() => stopPolling, [stopPolling]);

  const fetchStatus = useCallback(async () => {
    const res = await tenantJourneyApi.getStatus(slug);
    setStatus(res);
    return res;
  }, [slug]);

  const pollUntilTerminal = useCallback(async () => {
    setPhase('polling');
    // A terminal hit on the FIRST tick must not be followed by scheduling a
    // new interval (stopPolling() can only clear a timer that already exists).
    let stopped = false;
    const halt = () => {
      stopped = true;
      stopPolling();
    };
    const tick = async () => {
      try {
        const res = await fetchStatus();
        const terminal = phase1Terminal(res.status);
        if (terminal) {
          halt();
          setPhase(terminal);
          clearWizardDraft();
        } else if (res.status === 'provisioning_failed') {
          halt();
          setPhase('failed');
          setError(
            'Setup did not finish. Nothing was charged and your data is intact — retry below.',
          );
        } else if (
          res.status === 'provisioning' ||
          res.status === 'wizard_in_progress'
        ) {
          // keep polling — Phase 1 is still in its provisioning window
        } else {
          halt();
          setPhase('done');
        }
      } catch (err) {
        if (err instanceof JourneyApiError && err.isBackendAbsent) {
          halt();
          setPhase('unavailable');
          setError(friendlyError(err));
        } else {
          setError(friendlyError(err));
        }
      }
    };
    await tick();
    if (stopped || pollTimer.current) return;
    pollTimer.current = setInterval(() => void tick(), POLL_INTERVAL_MS);
  }, [fetchStatus, stopPolling]);

  // Re-completion / refresh: a Phase 1 terminal (pending_accept, or legacy
  // active) renders its success state directly — no poll, no blank/404 fallthrough.
  useEffect(() => {
    if (!slug) return;
    let cancelled = false;
    (async () => {
      try {
        const res = await fetchStatus();
        if (cancelled) return;
        const terminal = phase1Terminal(res.status);
        if (terminal) {
          setPhase(terminal);
          clearWizardDraft();
        } else if (res.status === 'provisioning_failed') {
          setPhase('failed');
        } else if (res.status === 'provisioning') {
          void pollUntilTerminal();
        }
      } catch {
        // Stay on the pre-completion screen; errors surface on action.
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [slug, fetchStatus, pollUntilTerminal]);

  async function onComplete() {
    if (busy) return; // double-submit guard (plus stable Idempotency-Key)
    setError(null);
    setBusy(true);
    try {
      const res = await tenantJourneyApi.completeTenant(slug, {
        idempotencyKey: stableIdempotencyKey(slug, 'complete'),
      });
      const terminal = phase1Terminal(res.status);
      if (terminal) {
        setPhase(terminal);
        clearWizardDraft();
      } else {
        await pollUntilTerminal();
      }
    } catch (err) {
      setError(friendlyError(err));
      if (err instanceof JourneyApiError && err.isBackendAbsent) {
        setPhase('unavailable');
      }
    } finally {
      setBusy(false);
    }
  }

  async function onRetry() {
    if (busy) return;
    setError(null);
    setBusy(true);
    try {
      await tenantJourneyApi.retryTenant(slug, {
        idempotencyKey: stableIdempotencyKey(slug, 'retry'),
      });
      await pollUntilTerminal();
    } catch (err) {
      setError(friendlyError(err));
    } finally {
      setBusy(false);
    }
  }

  if (!slug) {
    return (
      <WizardShell
        activeStep={5}
        title="You're All Set!"
        subtitle="Your organization is ready to go"
      >
        <div className={clsx(wzAlert, wzAlertInfo)} role="status">
          No organization selected yet. Complete the earlier steps first.
        </div>
        <Link
          className={clsx(
            wzBtn,
            wzBtnPrimary,
            'block text-center no-underline',
          )}
          href="/onboarding/organization"
        >
          ← Back to Organization
        </Link>
      </WizardShell>
    );
  }

  // One success block for both Phase 1 terminals. `pending_accept` is the
  // pinned terminal (invite sent, first admin not yet accepted, ADR-049 F-TOJ
  // / ADR-011a); legacy `active` keeps its original wording. No duplicate UI.
  const pendingAccept =
    phase === 'pending_accept' || status?.status === 'pending_accept';

  if (
    phase === 'pending_accept' ||
    (phase === 'done' && status?.status === 'active')
  ) {
    return (
      <WizardShell
        activeStep={5}
        title={pendingAccept ? 'Invite Sent' : "You're All Set!"}
        subtitle={
          pendingAccept
            ? 'Waiting for the first administrator to accept'
            : 'Your organization is ready to go'
        }
      >
        <div className={wzSuccessHeader}>
          <h1 className={wzSuccessTitle}>
            {pendingAccept
              ? '🎉 Setup complete — invite sent'
              : '🎉 Setup complete'}
          </h1>
          <p className={wzSuccessSub}>
            {pendingAccept
              ? `${slug} is ready. We emailed the first-admin invite; setup finishes when they accept it.`
              : `${slug} is live and ready to go`}
          </p>
        </div>
        <div className="pt-6">
          <h2 className="mb-3 text-base font-semibold text-slate-800 dark:text-slate-100">
            Quick Start Checklist
          </h2>
          <ul className={wzChecklist}>
            <li className={wzChecklistItem}>
              1 — Invite your team: add providers and admins
            </li>
            <li className={wzChecklistItem}>
              2 — Set up availability: define when providers can take sessions
            </li>
            <li className={wzChecklistItem}>
              3 — Create a booking page: customize your public booking link
            </li>
            <li className={wzChecklistItem}>
              4 — Connect calendar: sync with Google Calendar or Outlook
            </li>
          </ul>
          <div className={wzBtnGroup}>
            <Link
              className={clsx(
                wzBtn,
                wzBtnPrimary,
                'block flex-1 text-center no-underline',
              )}
              href="/dashboard"
            >
              Go to Dashboard →
            </Link>
            <Link
              className={clsx(
                wzBtn,
                wzBtnSecondary,
                'block flex-1 text-center no-underline',
              )}
              href="/docs"
            >
              View Documentation
            </Link>
          </div>
        </div>
      </WizardShell>
    );
  }

  const polling = phase === 'polling' || phase === 'completing';

  return (
    <WizardShell
      activeStep={5}
      title="Complete Setup"
      subtitle="Finish setup and bring your organization live"
    >
      {error ? (
        <div className={clsx(wzAlert, wzAlertError)} role="alert">
          {error}
        </div>
      ) : null}

      {phase === 'ready' ? (
        <div>
          <div className={clsx(wzAlert, wzAlertInfo)} role="note">
            Review complete: organization, team invites, and plan are saved.
            Clicking below finishes setup — this runs once and is safe to retry
            if it fails.
          </div>
          <button
            type="button"
            className={clsx(wzBtn, wzBtnPrimary)}
            disabled={busy}
            onClick={() => void onComplete()}
          >
            {busy ? 'Finishing setup…' : 'Complete Setup →'}
          </button>
        </div>
      ) : null}

      {polling || status ? (
        <div aria-live="polite">
          <h3 className="my-2 mb-2 mt-4 text-sm font-semibold text-slate-800 dark:text-slate-100">
            {phase === 'failed' ? 'Setup progress (failed)' : 'Setup progress'}
          </h3>
          {status?.steps && status.steps.length > 0 ? (
            <ul className={wzProgressList}>
              {status.steps.map((step) => (
                <li key={step.name} className={wzProgressItem}>
                  <span className={stepClass(step.status)} aria-hidden="true">
                    {step.status.toLowerCase() === 'done' ||
                    step.status.toLowerCase() === 'complete' ||
                    step.status.toLowerCase() === 'succeeded'
                      ? '✓'
                      : '•'}
                  </span>
                  <span>
                    <strong>{step.name}</strong> — {step.status}
                    {step.error ? (
                      <div className={wzFieldError}>{step.error}</div>
                    ) : null}
                  </span>
                </li>
              ))}
            </ul>
          ) : (
            <div className={wzHelp} role="status">
              {polling
                ? 'Working… progress updates every few seconds.'
                : 'No progress details yet.'}
            </div>
          )}
          {status ? (
            <div className={wzHelp}>
              Status: <strong>{status.status}</strong>
            </div>
          ) : null}
        </div>
      ) : null}

      {phase === 'failed' ? (
        <div className={wzBtnGroup}>
          <button
            type="button"
            className={clsx(wzBtn, wzBtnPrimary)}
            disabled={busy}
            onClick={() => void onRetry()}
          >
            {busy ? 'Retrying…' : 'Retry setup'}
          </button>
        </div>
      ) : null}

      {phase === 'unavailable' ? (
        <div className={wzBtnGroup}>
          <button
            type="button"
            className={clsx(wzBtn, wzBtnSecondary)}
            disabled={busy}
            onClick={() => void pollUntilTerminal()}
          >
            {busy ? 'Retrying…' : 'Retry loading progress'}
          </button>
        </div>
      ) : null}

      {phase === 'done' ? (
        <div className={clsx(wzAlert, wzAlertSuccess)} role="status">
          Setup finished. <Link href="/dashboard">Go to Dashboard →</Link>
        </div>
      ) : null}
    </WizardShell>
  );
}

export default function CompleteStep() {
  return (
    <Suspense
      fallback={
        <div className={wzHelp} role="status">
          Loading…
        </div>
      }
    >
      <CompleteStepInner />
    </Suspense>
  );
}
