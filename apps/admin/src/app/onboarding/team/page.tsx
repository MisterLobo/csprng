'use client';

import { Suspense, useCallback, useEffect, useState } from 'react';
import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import { JourneyApiError, type InvitationView } from '@/lib/tenant-journey/api';
import { tenantJourneyApi } from '@/lib/bootstrap-tenant-journey/api';
import {
  INVITE_ROLE_OPTIONS,
  validateInviteForm,
} from '@/lib/tenant-journey/validation';
import {
  loadWizardDraft,
  saveWizardDraft,
  stableIdempotencyKey,
} from '@/lib/tenant-journey/wizard-state';
import { WizardShell } from '../WizardShell';
import { clsx } from 'clsx';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzAlertSuccess,
  wzAvatar,
  wzBtn,
  wzBtnGroup,
  wzBtnGroupBtn,
  wzBtnPrimary,
  wzBtnSecondary,
  wzBtnSm,
  wzFieldError,
  wzHelp,
  wzInviteCard,
  wzInviteCardTitle,
  wzInviteInputWrap,
  wzInviteRow,
  wzInvitedEmail,
  wzInvitedInfo,
  wzInvitedItem,
  wzInvitedList,
  wzInvitedMeta,
  wzInput,
  wzRoleBadge,
  wzSkipAnchor,
  wzSkipLink,
} from '../wizard-ui';

function initials(email: string): string {
  const local = email.split('@')[0] ?? '';
  return (local.slice(0, 2) || '??').toUpperCase();
}

/**
 * TKT-316z — the team step's forward/skip act records completion in the
 * wizard draft; the contract step renders only when the flag is set
 * (never pre-team).
 */
function markTeamConfirmed(slug: string) {
  const draft = loadWizardDraft();
  saveWizardDraft({
    ...(draft ?? { slug }),
    slug,
    teamStepConfirmed: true,
  });
}

function roleLabel(wire: string): string {
  return wire === 'b2.org_admin'
    ? 'Admin'
    : wire === 'c.provider'
      ? 'Provider'
      : wire;
}

function TeamStepInner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const slug = searchParams.get('slug') ?? loadWizardDraft()?.slug ?? '';

  const [invitations, setInvitations] = useState<InvitationView[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [email, setEmail] = useState('');
  const [role, setRole] = useState<string>(
    INVITE_ROLE_OPTIONS[0]?.value ?? 'c.provider',
  );
  const [formError, setFormError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [inviting, setInviting] = useState(false);

  const refresh = useCallback(async () => {
    if (!slug) {
      setLoading(false);
      return;
    }
    setLoading(true);
    setLoadError(null);
    try {
      const res = await tenantJourneyApi.listInvitations(slug);
      setInvitations(res.invitations);
    } catch (err) {
      setLoadError(
        err instanceof JourneyApiError && err.isBackendAbsent
          ? 'The server is unavailable right now (backend not reachable). The pending list cannot load — retry in a moment. No data shown is cached or mocked.'
          : err instanceof JourneyApiError
            ? err.message
            : 'Could not load pending invites. Please try again.',
      );
    } finally {
      setLoading(false);
    }
  }, [slug]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  async function onInvite(event: React.SubmitEvent) {
    event.preventDefault();
    setFormError(null);
    setNotice(null);
    const emailError = validateInviteForm(email);
    if (emailError) {
      setFormError(emailError);
      return;
    }
    setInviting(true);
    try {
      const res = await tenantJourneyApi.createInvitation(
        slug,
        { email: email.trim(), role },
        {
          idempotencyKey: stableIdempotencyKey(
            slug,
            `invite-${email.trim().toLowerCase()}`,
          ),
        },
      );
      setEmail('');
      setNotice(
        `Invite sent to ${res.invitation.email}. They will receive an email/SMS link to accept and join as ${roleLabel(res.invitation.role)}.`,
      );
      await refresh();
    } catch (err) {
      setFormError(
        err instanceof JourneyApiError && err.isBackendAbsent
          ? 'The server is unavailable right now — the invite was not sent. Try again in a moment.'
          : err instanceof JourneyApiError
            ? err.message
            : 'Could not send the invite. Please try again.',
      );
    } finally {
      setInviting(false);
    }
  }

  if (!slug) {
    return (
      <WizardShell
        activeStep={2}
        title="Invite Your Team"
        subtitle="Add admins and providers to get started"
      >
        <div className={clsx(wzAlert, wzAlertInfo)} role="status">
          No organization selected yet. Complete step 1 first so invites attach
          to the right tenant.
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

  return (
    <WizardShell
      activeStep={2}
      title="Invite Your Team"
      subtitle="Add admins and providers to get started"
    >
      {notice ? (
        <div className={clsx(wzAlert, wzAlertSuccess)} role="status">
          {notice}
        </div>
      ) : null}

      <div className={wzInviteCard}>
        <h3 className={wzInviteCardTitle}>Invite by email</h3>
        <form onSubmit={onInvite} noValidate>
          <div className={wzInviteRow}>
            <input
              className={clsx(wzInput, wzInviteInputWrap)}
              type="email"
              autoComplete="email"
              placeholder="provider@company.com"
              aria-label="Invite email address"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              aria-invalid={Boolean(formError)}
              aria-describedby={formError ? 'invite-error' : undefined}
            />
            <select
              className={clsx(wzInput, 'w-auto')}
              aria-label="Invite role"
              value={role}
              onChange={(e) => setRole(e.target.value)}
            >
              {INVITE_ROLE_OPTIONS.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </select>
            <button type="submit" className={wzBtnSm} disabled={inviting}>
              {inviting ? 'Sending…' : 'Invite'}
            </button>
          </div>
          {formError ? (
            <div id="invite-error" className={wzFieldError} role="alert">
              {formError}
            </div>
          ) : null}
        </form>
      </div>

      <h3 className="mb-2 text-sm font-semibold text-slate-800 dark:text-slate-100">
        Pending invites
      </h3>
      {loading ? (
        <div className={wzHelp} role="status" aria-live="polite">
          Loading invites…
        </div>
      ) : loadError ? (
        <div>
          <div className={clsx(wzAlert, wzAlertError)} role="alert">
            {loadError}
          </div>
          <button
            type="button"
            className={clsx(wzBtn, wzBtnSecondary)}
            onClick={() => void refresh()}
          >
            Retry loading invites
          </button>
        </div>
      ) : invitations.length === 0 ? (
        <div className={clsx(wzAlert, wzAlertInfo)} role="status">
          No pending invites yet. Invite a provider or admin above — or skip and
          invite later from settings.
        </div>
      ) : (
        <ul className={wzInvitedList} aria-label="Pending invitations">
          {invitations.map((inv) => (
            <li key={inv.id} className={wzInvitedItem}>
              <div className={wzInvitedInfo}>
                <span className={wzAvatar} aria-hidden="true">
                  {initials(inv.email)}
                </span>
                <div>
                  <div className={wzInvitedEmail}>{inv.email}</div>
                  <div className={wzInvitedMeta}>
                    {inv.status} · expires{' '}
                    {new Date(inv.expires_at).toLocaleDateString()}
                  </div>
                </div>
              </div>
              <span className={wzRoleBadge}>{roleLabel(inv.role)}</span>
            </li>
          ))}
        </ul>
      )}

      <div className={wzSkipLink}>
        <Link
          className={wzSkipAnchor}
          href={`/onboarding/billing?slug=${encodeURIComponent(slug)}`}
          onClick={() => markTeamConfirmed(slug)}
        >
          Skip for now — invite later from settings
        </Link>
      </div>

      <div className={wzBtnGroup}>
        <Link
          className={clsx(
            wzBtn,
            wzBtnGroupBtn,
            wzBtnSecondary,
            'block text-center no-underline',
          )}
          href="/onboarding/organization"
        >
          ← Back
        </Link>
        <button
          type="button"
          className={clsx(wzBtn, wzBtnGroupBtn, wzBtnPrimary)}
          onClick={() => {
            markTeamConfirmed(slug);
            router.push(`/onboarding/billing?slug=${encodeURIComponent(slug)}`);
          }}
        >
          Continue to Billing →
        </button>
      </div>
    </WizardShell>
  );
}

export default function TeamStep() {
  return (
    <Suspense
      fallback={
        <div className={wzHelp} role="status">
          Loading…
        </div>
      }
    >
      <TeamStepInner />
    </Suspense>
  );
}
