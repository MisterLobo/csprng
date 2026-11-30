'use client';

/**
 * Tenant-admin onboard team (TKT-316a Slice A). Lists and creates
 * invitations only. The existing-member roster has no API yet, so
 * this page says so plainly instead of inventing members.
 */

import { Suspense, useCallback, useEffect, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import {
  tenantJourneyApi,
  type InvitationView,
} from '@/lib/tenant-journey/api';
import { handleTenantJourneyError } from '@/lib/session-error';
import { useJourneyStore } from '@/lib/journey-store';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzAlertSuccess,
  wzBody,
  wzBtn,
  wzBtnPrimary,
  wzBtnSecondary,
  wzContainer,
  wzField,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzInput,
  wzInvitedEmail,
  wzInvitedItem,
  wzInvitedList,
  wzInvitedMeta,
  wzLabel,
  wzPage,
} from '@/app/onboarding/wizard-ui';
import { usePassportRefresh } from '@/lib/use-passport-refresh';

const ROLE_OPTIONS = [
  { label: 'Member', value: 'b2.org_member' },
  { label: 'Admin', value: 'b2.org_admin' },
] as const;

function TeamInner() {
  usePassportRefresh('team');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams.get('slug') ?? '';
  const [invitations, setInvitations] = useState<InvitationView[]>([]);
  // Journey-scoped live form state (TKT-371): the pending invite draft
  // lives in the shared memory-only store.
  const teamDraft = useJourneyStore((s) => s.team);
  const setTeamDraft = useJourneyStore((s) => s.setTeamDraft);
  const email = teamDraft.pendingInviteEmail;
  const role = teamDraft.pendingInviteRole;
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

  const load = useCallback(async () => {
    if (!slug) {
      setError(
        'Missing tenant slug. Open this page from provisioning status or the tenant settings page.',
      );
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const out = await tenantJourneyApi.listInvitations(slug);
      setInvitations(out.invitations);
    } catch (err) {
      const handled = handleTenantJourneyError(err, router);
      if (handled.outcome === 'redirect') return;
      setError(handled.message);
    } finally {
      setLoading(false);
    }
  }, [slug, router]);

  useEffect(() => {
    void load();
  }, [load]);

  async function onInvite() {
    setSaving(true);
    setError(null);
    setSaved(false);
    try {
      const out = await tenantJourneyApi.createInvitation(slug, {
        email,
        role,
      });
      setInvitations((prev) => [...prev, out.invitation]);
      setTeamDraft({ pendingInviteEmail: '' });
      setSaved(true);
    } catch (err) {
      const handled = handleTenantJourneyError(err, router);
      if (handled.outcome === 'redirect') return;
      setError(handled.message);
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Team</h1>
          <p className={wzHeaderSub}>Invite people to your organization.</p>
        </div>
        <div className={wzBody}>
          {error ? (
            <div className={`${wzAlert} ${wzAlertError}`} role="alert">
              {error}
            </div>
          ) : null}
          {saved ? (
            <div className={`${wzAlert} ${wzAlertSuccess}`} role="status">
              Invitation sent.
            </div>
          ) : null}
          {loading ? (
            <div
              className={`${wzAlert} ${wzAlertInfo}`}
              role="status"
              aria-live="polite"
            >
              Loading invitations…
            </div>
          ) : (
            <>
              <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
                Member roster unavailable: existing members beyond invitations
                are not exposed by any API yet, so only invitations are shown
                here.
              </div>
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  void onInvite();
                }}
              >
                <div className={wzField}>
                  <label className={wzLabel} htmlFor="team-email">
                    Invitee email
                  </label>
                  <input
                    id="team-email"
                    className={wzInput}
                    type="email"
                    value={email}
                    onChange={(e) =>
                      setTeamDraft({ pendingInviteEmail: e.target.value })
                    }
                    required
                  />
                </div>
                <div className={wzField}>
                  <label className={wzLabel} htmlFor="team-role">
                    Role
                  </label>
                  <select
                    id="team-role"
                    className={wzInput}
                    value={role}
                    onChange={(e) =>
                      setTeamDraft({ pendingInviteRole: e.target.value })
                    }
                  >
                    {ROLE_OPTIONS.map((option) => (
                      <option key={option.value} value={option.value}>
                        {option.label}
                      </option>
                    ))}
                  </select>
                </div>
                <button
                  type="submit"
                  className={`${wzBtn} ${wzBtnPrimary}`}
                  disabled={saving}
                >
                  {saving ? 'Sending…' : 'Send invitation'}
                </button>
              </form>
              {/* TKT-371 — skippable walk affordance: inert, separate from
                  the invitation form; wzBtnSecondary by pin. */}
              <div className={wzField}>
                <button
                  type="button"
                  className={`${wzBtn} ${wzBtnSecondary}`}
                  data-testid="continue-step"
                  onClick={() =>
                    router.push(
                      `/tenant-onboard/billing?slug=${encodeURIComponent(slug)}`,
                    )
                  }
                >
                  Continue to Billing
                </button>
              </div>
              <ul className={wzInvitedList}>
                {invitations.map((invitation) => (
                  <li key={invitation.id} className={wzInvitedItem}>
                    <span className={wzInvitedEmail}>{invitation.email}</span>
                    <span className={wzInvitedMeta}>
                      {invitation.role} · {invitation.status}
                    </span>
                  </li>
                ))}
              </ul>
            </>
          )}
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardTeamPage() {
  return (
    <Suspense fallback={null}>
      <TeamInner />
    </Suspense>
  );
}
