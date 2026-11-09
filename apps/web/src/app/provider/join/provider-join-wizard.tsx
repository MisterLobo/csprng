'use client';

import { useEffect, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import {
  JourneyApiError,
  fetchIntakeRequirements,
  providerApi,
  submitIntakeEvidence,
  type IntakeResponse,
} from '@/lib/provider-journey/api';
import { authApi } from '@/lib/auth/api';
import {
  initOpaque,
  startOpaqueRegistration,
  finishOpaqueRegistration,
} from '@/lib/opaque-client';
import { getCachedToken } from '@/lib/token-store';
import { ProfileForm } from '../profile/profile-form';
import { AvailabilityForm } from '../availability/availability-form';

/**
 * Provider-join wizard (TKT-331i wizard amendment).
 *
 * One flow on `/provider/join` replacing the separate link-page route +
 * profile redirect: intake → token → password → profile → availability.
 * Journey state
 * lives in component state inside this single page; the minted Core JWT
 * is the GLOBAL state, consumed from the existing in-memory token store
 * (`@/lib/token-store` — `getCachedToken`/`setCachedToken`). No new state
 * container is built (user ruling).
 *
 * Stage derivation (no token → intake only; token → password; ceremony
 * success → profile enabled):
 * - `intake`: no redemption token in state and no cached JWT.
 * - `password`: a redemption token arrived (SubmitEvidence response or a
 *   `?token=` caller entry) — set the password inline via the OPAQUE
 *   enroll ceremony under the accept flow (ADR-040 D7 Step 3; no
 *   dedicated register page — unified login, Step 4).
 * - `profile`: `getCachedToken()` is non-null. The enroll ceremony does
 *   NOT mint a JWT (`EnrollFinishResponse` carries only a
 *   `bootstrap_credential`), so after the ceremony + `acceptInvite` this
 *   stage is reached only after the unified `/auth/login` page mints the
 *   JWT and sets the cached token — the wizard hands off there with
 *   `?redirect=/provider/join` and resumes at this stage on return.
 *   Saving the profile marks this stage done (`ProfileForm`'s `onSaved`)
 *   and enables the continue affordance.
 * - `availability`: profile stage done in this session AND
 *   `getCachedToken()` non-null. Renders the same `AvailabilityForm`
 *   the `/provider/availability` route renders; the availability page
 *   itself stays a caller that redirects unauthenticated visits into
 *   this wizard (mirrors the profile route).
 *
 * A submission with no redemption token (general `pending_review` path)
 * is a terminal "submitted" state: there is no token to redeem, so the
 * wizard stops at intake rather than pushing to a profile route it
 * cannot authenticate against.
 */
type WizardStage = 'intake' | 'password' | 'profile' | 'availability';

export function ProviderJoinWizard() {
  const router = useRouter();
  const searchParams = useSearchParams();

  const [stage, setStage] = useState<WizardStage>('intake');
  const [redemptionToken, setRedemptionToken] = useState<string | null>(null);
  const [intake, setIntake] = useState<IntakeResponse | null>(null);
  const [values, setValues] = useState<Record<string, string>>({});
  const [email, setEmail] = useState('');
  const [loading, setLoading] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);
  const [submitted, setSubmitted] = useState(false);
  const [opaqueReady, setOpaqueReady] = useState(false);
  const [password, setPassword] = useState('');
  const [settingPassword, setSettingPassword] = useState(false);
  // Profile stage done: set only by a successful profile save in this
  // session (ProfileForm's onSaved). Together with a non-null cached
  // token it gates the availability stage.
  const [profileDone, setProfileDone] = useState(false);

  // Caller entry: an emailed `?token=` link lands here (or via the
  // accept page redirect). Capture it into state and strip it from the
  // address bar immediately (ADR-040 URL posture — never lingers in
  // history), then advance to the password stage.
  useEffect(() => {
    const token = searchParams.get('token');
    if (token) {
      setRedemptionToken(token);
      setStage('password');
      window.history.replaceState(null, '', window.location.pathname);
    }
  }, []);

  // Post-login return: a cached JWT means the ceremony + unified login
  // completed — resume at the profile stage.
  useEffect(() => {
    if (getCachedToken()) {
      setStage('profile');
    }
  }, []);

  useEffect(() => {
    initOpaque()
      .then(() => setOpaqueReady(true))
      .catch(() => {
        // OPAQUE init failure is non-fatal; the password button stays
        // disabled and the error surfaces on submit.
      });
  }, []);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const res = await fetchIntakeRequirements();
        if (!cancelled) setIntake(res);
      } catch (e) {
        if (!cancelled) {
          setErrors([
            e instanceof JourneyApiError ? e.message : 'Unknown error',
          ]);
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  const requirements = intake?.requirements ?? [];
  const missing = intake?.missing ?? [];

  const handleSubmit = async (
    submitEmail: string,
    evidence: Record<string, string>,
  ) => {
    setLoading(true);
    setErrors([]);
    try {
      const res = await submitIntakeEvidence({
        email: submitEmail,
        evidence,
      });
      if (res.missing && res.missing.length > 0) {
        setIntake(res);
        setErrors(
          res.missing.map((key) => `Missing required evidence: ${key}`),
        );
        return;
      }
      // Auto-release (user ruling, TKT-331 parent): the minted
      // redemption token rides the same response; it advances the
      // wizard to the password stage in-page (no route change).
      if (res.redemption_token) {
        setRedemptionToken(res.redemption_token);
        setStage('password');
        return;
      }
      // General path (pending_review): no token, no redemption — the
      // submission is complete for now; the wizard stops here.
      setSubmitted(true);
    } catch (e) {
      setErrors([e instanceof JourneyApiError ? e.message : 'Unknown error']);
    } finally {
      setLoading(false);
    }
  };

  // Password stage: the OPAQUE enroll ceremony under the accept flow,
  // mirroring `/auth/register`'s call order (start → enrollStart →
  // finish → enrollFinish), then `acceptInvite`. A ceremony failure
  // aborts before `acceptInvite` is called. On success the wizard hands
  // off to the unified login page (ADR-040 D7 Step 4 — no second login
  // surface); the login page mints the JWT and sets the cached token,
  // and the `?redirect=` return resumes the wizard at the profile stage.
  const handleSetPassword = async (
    e: React.SyntheticEvent<HTMLFormElement>,
  ) => {
    e.preventDefault();
    setSettingPassword(true);
    setErrors([]);
    try {
      if (!opaqueReady) {
        throw new Error('Authentication module is still loading.');
      }
      if (!email.trim()) {
        throw new Error('Email is required.');
      }
      if (!password) {
        throw new Error('Password is required.');
      }
      if (!redemptionToken) {
        throw new Error('Redemption token is missing.');
      }

      const { clientRegistrationState, registrationRequest } =
        startOpaqueRegistration(password);

      const startResult = await authApi.authEnrollStart(
        email.trim(),
        registrationRequest,
      );

      const finishResult = finishOpaqueRegistration(
        clientRegistrationState,
        startResult.registration_response,
        password,
      );
      if (!finishResult) {
        throw new Error('Failed to complete registration.');
      }

      await authApi.authEnrollFinish(
        email.trim(),
        finishResult.registrationRecord,
      );

      await providerApi.acceptInvite(redemptionToken);

      router.push('/auth/login?redirect=/provider/join');
    } catch (err) {
      setErrors([
        err instanceof JourneyApiError
          ? err.message
          : err instanceof Error
            ? err.message
            : 'Unable to set password.',
      ]);
    } finally {
      setSettingPassword(false);
    }
  };

  if (stage === 'availability') {
    // Gating: this stage is reached only via the profile stage's
    // continue affordance, which requires profileDone + a cached token.
    return <AvailabilityForm />;
  }

  if (stage === 'profile') {
    return (
      <>
        <ProfileForm onSaved={() => setProfileDone(true)} />
        {profileDone && getCachedToken() ? (
          <div className="mx-auto max-w-2xl px-6 pb-6">
            <button
              type="button"
              onClick={() => setStage('availability')}
              className="rounded border px-4 py-2 hover:bg-primary/10 focus-visible:outline focus-visible:ring-2 focus-visible:ring-primary"
            >
              Continue to availability
            </button>
          </div>
        ) : null}
      </>
    );
  }

  if (stage === 'password') {
    return (
      <section className="space-y-4 max-w-md mx-auto p-4">
        <h2 className="text-xl font-semibold">Set your password</h2>
        <p className="text-sm text-muted-foreground">
          Your submission was accepted. Set a password to finish joining — it
          never leaves your device (OPAQUE PAKE).
        </p>
        <form onSubmit={handleSetPassword} className="space-y-4" noValidate>
          <label className="block text-sm font-medium">
            Email
            <input
              type="email"
              name="email"
              required
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              className="mt-1 block w-full rounded border px-3 py-2"
            />
          </label>
          <label className="block text-sm font-medium">
            Password
            <input
              type="password"
              name="password"
              required
              autoComplete="new-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="mt-1 block w-full rounded border px-3 py-2"
            />
          </label>
          <div>
            <button
              type="submit"
              disabled={settingPassword || !opaqueReady}
              className="rounded border px-4 py-2 hover:bg-primary/10 focus-visible:outline focus-visible:ring-2 focus-visible:ring-primary"
            >
              {settingPassword ? 'Setting password' : 'Set password'}
            </button>
          </div>
        </form>
        {errors.length > 0 ? (
          <div role="alert" className="text-sm text-red-600">
            {errors.join(', ')}
          </div>
        ) : null}
      </section>
    );
  }

  // Intake stage.
  return (
    <section className="space-y-4 max-w-md mx-auto p-4">
      <h2 className="text-xl font-semibold">Self‑join intake</h2>
      {submitted ? (
        <div role="status" className="text-sm text-green-600">
          Submitted. Your submission is pending review.
        </div>
      ) : (
        <>
          <p className="text-sm text-muted-foreground">
            No invite token is required. Provide the evidence requested by the
            platform. After submission you will be routed to the provider
            profile page.
          </p>

          <form
            noValidate
            onSubmit={(e) => {
              e.preventDefault();
              const evidence: Record<string, string> = {};
              for (const req of requirements) {
                const val = (values[req.key] ?? '').trim();
                if (!val) {
                  setErrors(['All fields are required.']);
                  return;
                }
                evidence[req.key] = val;
              }
              handleSubmit(email, evidence);
            }}
            className="space-y-4"
          >
            {intake && intake.attached ? (
              <div className="space-y-2">
                <label
                  htmlFor="evidence-email"
                  className="block text-sm font-medium"
                >
                  Email
                  <input
                    id="evidence-email"
                    type="email"
                    name="email"
                    required
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                    className="mt-1 block w-full rounded border px-3 py-2"
                  />
                </label>
              </div>
            ) : null}

            {intake && requirements.length > 0 ? (
              <fieldset className="space-y-2">
                <legend className="text-sm font-medium">
                  Evidence requested
                </legend>
                {requirements.map((req) => (
                  <div key={req.key} className="space-y-2">
                    <label
                      htmlFor={`evidence-${req.key}`}
                      className="block text-sm font-medium"
                    >
                      {req.label}
                      <input
                        id={`evidence-${req.key}`}
                        type={req.expires ? 'date' : 'text'}
                        name={req.key}
                        required
                        value={values[req.key] ?? ''}
                        onChange={(e) =>
                          setValues((prev) => ({
                            ...prev,
                            [req.key]: e.target.value,
                          }))
                        }
                        className="mt-1 block w-full rounded border px-3 py-2"
                      />
                    </label>
                  </div>
                ))}
              </fieldset>
            ) : null}

            {intake && requirements.length === 0 && intake.attached ? (
              <p className="text-sm text-muted-foreground">
                No documents are required. You can confirm your details without
                additional evidence.
              </p>
            ) : null}

            {intake && requirements.length === 0 && !intake.attached ? (
              <p className="text-sm text-muted-foreground">
                The marketplace&rsquo;s requirements are asked once the provider
                joins a marketplace. You can continue now; we will ask for any
                required evidence at attach, not now.
              </p>
            ) : null}

            <div>
              <button
                type="submit"
                disabled={loading}
                className="rounded border px-4 py-2 hover:bg-primary/10 focus-visible:outline focus-visible:ring-2 focus-visible:ring-primary"
              >
                {loading ? 'Submitting' : 'Submit'}
              </button>
            </div>
          </form>
        </>
      )}

      {loading ? (
        <p
          role="status"
          aria-live="polite"
          className="text-sm text-muted-foreground"
        >
          Submitting evidence
        </p>
      ) : null}

      {missing.length > 0 ? (
        <div role="alert" className="text-sm text-red-600">
          {missing.join(', ')}
        </div>
      ) : null}

      {errors.length > 0 ? (
        <div role="alert" className="text-sm text-red-600">
          {errors.join(', ')}
        </div>
      ) : null}
    </section>
  );
}
