'use client';

import { Suspense, useCallback, useEffect, useState } from 'react';
import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import {
  JourneyApiError,
  tenantJourneyApi,
  type InvitationView,
} from '@/lib/tenant-journey/api';
import { getBootstrapCredential } from '@/lib/tenant-journey/bootstrap-credential';
import {
  INVITE_ROLE_OPTIONS,
  validateInviteForm,
} from '@/lib/tenant-journey/validation';
import {
  loadWizardDraft,
  stableIdempotencyKey,
} from '@/lib/tenant-journey/wizard-state';
import { WizardShell } from '../WizardShell';
import styles from '../wizard.module.css';

function initials(email: string): string {
  const local = email.split('@')[0] ?? '';
  return (local.slice(0, 2) || '??').toUpperCase();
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
      const res = await tenantJourneyApi.listInvitations(slug, {
        bearer: getBootstrapCredential(),
      });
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

  async function onInvite(event: React.FormEvent) {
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
          bearer: getBootstrapCredential(),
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
        <div className={`${styles.alert} ${styles.alertInfo}`} role="status">
          No organization selected yet. Complete step 1 first so invites attach
          to the right tenant.
        </div>
        <Link
          className={`${styles.btn} ${styles.btnPrimary}`}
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
        <div className={`${styles.alert} ${styles.alertSuccess}`} role="status">
          {notice}
        </div>
      ) : null}

      <div className={styles.inviteCard}>
        <h3>Invite by email</h3>
        <form onSubmit={onInvite} noValidate>
          <div className={styles.inviteRow}>
            <input
              className={styles.input}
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
              className={styles.select}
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
            <button type="submit" className={styles.btnSm} disabled={inviting}>
              {inviting ? 'Sending…' : 'Invite'}
            </button>
          </div>
          {formError ? (
            <div id="invite-error" className={styles.fieldError} role="alert">
              {formError}
            </div>
          ) : null}
        </form>
      </div>

      <h3 style={{ fontSize: 14, margin: '0 0 8px' }}>Pending invites</h3>
      {loading ? (
        <div className={styles.help} role="status" aria-live="polite">
          Loading invites…
        </div>
      ) : loadError ? (
        <div>
          <div className={`${styles.alert} ${styles.alertError}`} role="alert">
            {loadError}
          </div>
          <button
            type="button"
            className={`${styles.btn} ${styles.btnSecondary}`}
            onClick={() => void refresh()}
          >
            Retry loading invites
          </button>
        </div>
      ) : invitations.length === 0 ? (
        <div className={`${styles.alert} ${styles.alertInfo}`} role="status">
          No pending invites yet. Invite a provider or admin above — or skip and
          invite later from settings.
        </div>
      ) : (
        <ul className={styles.invitedList} aria-label="Pending invitations">
          {invitations.map((inv) => (
            <li key={inv.id} className={styles.invitedItem}>
              <div className={styles.invitedInfo}>
                <span className={styles.avatar} aria-hidden="true">
                  {initials(inv.email)}
                </span>
                <div>
                  <div className={styles.invitedEmail}>{inv.email}</div>
                  <div className={styles.invitedMeta}>
                    {inv.status} · expires{' '}
                    {new Date(inv.expires_at).toLocaleDateString()}
                  </div>
                </div>
              </div>
              <span className={styles.roleBadge}>{roleLabel(inv.role)}</span>
            </li>
          ))}
        </ul>
      )}

      <div className={styles.skipLink}>
        <Link href={`/onboarding/billing?slug=${encodeURIComponent(slug)}`}>
          Skip for now — invite later from settings
        </Link>
      </div>

      <div className={styles.btnGroup}>
        <Link
          className={`${styles.btn} ${styles.btnSecondary}`}
          href="/onboarding/organization"
        >
          ← Back
        </Link>
        <button
          type="button"
          className={`${styles.btn} ${styles.btnPrimary}`}
          onClick={() =>
            router.push(`/onboarding/billing?slug=${encodeURIComponent(slug)}`)
          }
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
        <div className={styles.help} role="status">
          Loading…
        </div>
      }
    >
      <TeamStepInner />
    </Suspense>
  );
}
