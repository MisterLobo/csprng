'use client';

/**
 * Admin-role / first-admin invite accept (ADR-027 D2/D5, TKT-277e AC3).
 *
 * NEW page — it does not exist in `apps/web` (the `c.provider` accept
 * stays on the marketplace surface). Served from the tenant origin
 * (non-blocking detail #2): the tenant-scoped session is created
 * server-side at accept, same-origin, so the cookie lands on the origin
 * that owns it (D8 accept-to-session transition).
 *
 * Role branches: the issuable invite roles (`c.provider`, `b2.org_admin`,
 * `b2.org_member` — `IssuableInviteRoles`, TenantJourneyDtos.cs). The token
 * is the capability (D6(e)): no session is required to load or accept;
 * every failure renders the one generic denial.
 */

import { Suspense, useEffect, useMemo, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import {
  GENERIC_ACCEPT_DENIAL,
  acceptAdminInvite,
  getAdminInviteContext,
  produceRegistrationRecord,
  type AdminInviteRole,
} from '@/lib/admin-accept/api';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzBody,
  wzBtn,
  wzBtnGroup,
  wzBtnGroupBtn,
  wzBtnPrimary,
  wzBtnSecondary,
  wzContainer,
  wzField,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzInput,
  wzLabel,
  wzPage,
} from '@/app/onboarding/wizard-ui';

const ROLE_LABEL: Record<AdminInviteRole, string> = {
  'b2.org_admin': 'an organization administrator',
  'b2.org_member': 'an organization member',
  'c.provider': 'a service provider',
};

function AcceptInner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const token = searchParams.get('token') ?? '';
  const [role, setRole] = useState<AdminInviteRole | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [email, setEmail] = useState('');
  const emailValid = useMemo(
    () => /^\S+@\S+\.\S+$/.test(email.trim()),
    [email],
  );
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  // The password step renders only after the token context loaded and
  // the email input is well-formed (verify-before-register).
  const emailVerified = useMemo(
    () => !loading && !error && role !== null && emailValid,
    [loading, error, role, emailValid],
  );
  // Local-only validation (TKT-277k): minimum 8 characters + confirm
  // equality. No server policy exists in this slice — OPAQUE never sees
  // one — so this client rule is the whole rule; it blocks submit with
  // no network call. The plaintext is never transmitted.
  const passwordValid = useMemo(() => password.length >= 8, [password]);
  const confirmMatches = useMemo(
    () => password !== '' && password === confirmPassword,
    [password, confirmPassword],
  );
  const passwordStepValid = useMemo(
    () => passwordValid && confirmMatches,
    [passwordValid, confirmMatches],
  );

  useEffect(() => {
    let active = true;
    async function load() {
      if (!token) {
        setError(GENERIC_ACCEPT_DENIAL);
        setLoading(false);
        return;
      }
      setLoading(true);
      setError(null);
      try {
        const ctx = await getAdminInviteContext(token);
        if (!active) return;
        setRole(ctx.role);
      } catch {
        if (!active) return;
        setError(GENERIC_ACCEPT_DENIAL);
      } finally {
        if (active) setLoading(false);
      }
    }
    load();
    return () => {
      active = false;
    };
  }, [token]);

  async function onAccept() {
    if (!emailVerified || !passwordStepValid) return;
    setSubmitting(true);
    setError(null);
    try {
      const record = await produceRegistrationRecord(email, password, token);
      const result = await acceptAdminInvite(token, email, record);
      // Fail closed (TKT-330): a missing/blank tenant_slug must never
      // become a `slug=undefined` push — render the generic denial.
      const slug = result.tenant_slug?.trim() ?? '';
      if (!slug) {
        setError(GENERIC_ACCEPT_DENIAL);
        return;
      }
      // The tenant-scoped session now exists (set same-origin by ops).
      // Organization administrators land at the payment credentialing
      // step (TKT-316g — the page is a stub until SetupIntent is wired;
      // placeholder surface only); all other roles land at tenant
      // settings.
      if (role === 'b2.org_admin') {
        router.push(`/tenant-onboard/payment?slug=${encodeURIComponent(slug)}`);
      } else {
        router.push(`/settings/tenant?slug=${encodeURIComponent(slug)}`);
      }
    } catch {
      setError(GENERIC_ACCEPT_DENIAL);
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Accept invitation</h1>
          <p className={wzHeaderSub}>
            {loading
              ? 'Loading invite details…'
              : error
                ? 'This invite cannot be accepted.'
                : `You've been invited as ${role ? ROLE_LABEL[role] : 'an organization member'}.`}
          </p>
        </div>
        <div className={wzBody}>
          {error ? (
            <div className={`${wzAlert} ${wzAlertError}`} role="alert">
              {error}
            </div>
          ) : loading ? (
            <div
              className={`${wzAlert} ${wzAlertInfo}`}
              role="status"
              aria-live="polite"
            >
              Checking your invite…
            </div>
          ) : (
            <>
              <div className={wzField}>
                <label className={wzLabel} htmlFor="accept-email">
                  Email
                </label>
                <input
                  id="accept-email"
                  className={wzInput}
                  type="email"
                  autoComplete="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  disabled={submitting}
                />
              </div>
              {emailVerified ? (
                <>
                  <div className={wzField}>
                    <label className={wzLabel} htmlFor="accept-password">
                      Password
                    </label>
                    <input
                      id="accept-password"
                      className={wzInput}
                      type="password"
                      autoComplete="new-password"
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                      disabled={submitting}
                    />
                  </div>
                  <div className={wzField}>
                    <label
                      className={wzLabel}
                      htmlFor="accept-password-confirm"
                    >
                      Confirm password
                    </label>
                    <input
                      id="accept-password-confirm"
                      className={wzInput}
                      type="password"
                      autoComplete="new-password"
                      value={confirmPassword}
                      onChange={(e) => setConfirmPassword(e.target.value)}
                      disabled={submitting}
                    />
                  </div>
                </>
              ) : null}
              <div className={wzBtnGroup}>
                <button
                  type="button"
                  className={`${wzBtn} ${wzBtnPrimary} ${wzBtnGroupBtn}`}
                  onClick={onAccept}
                  disabled={
                    submitting || !token || !emailVerified || !passwordStepValid
                  }
                >
                  {submitting ? 'Accepting…' : 'Accept invitation'}
                </button>
                <button
                  type="button"
                  className={`${wzBtn} ${wzBtnSecondary} ${wzBtnGroupBtn}`}
                  onClick={() => router.push('/')}
                  disabled={submitting}
                >
                  Not now
                </button>
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
}

export default function AcceptInvitePage() {
  return (
    <Suspense
      fallback={
        <div className={wzPage}>
          <div className={wzContainer}>
            <div className={wzHeader}>
              <h1 className={wzHeaderTitle}>Accept invitation</h1>
              <p className={wzHeaderSub}>Loading invite details…</p>
            </div>
          </div>
        </div>
      }
    >
      <AcceptInner />
    </Suspense>
  );
}
