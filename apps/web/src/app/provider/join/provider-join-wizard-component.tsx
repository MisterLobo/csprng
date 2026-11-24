'use client';

import { useEffect } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { useStore } from 'zustand';
import { useSearchParams } from 'next/navigation';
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
  startOpaqueLogin,
  finishOpaqueLogin,
  extractEnrollmentExportKey,
} from '@/lib/opaque-client';
import { base64ToBytes } from '@/lib/crk/ceremony';
import { stageEnrollmentExportKey } from '@/lib/crk/handoff';
import { setBootstrapCredential } from '@/lib/tenant-journey/bootstrap-credential';
import { runPostJoinCeremonyAndStore } from '@/lib/auth/post-join-ceremony';
import { getCachedToken, setCachedToken } from '@/lib/token-store';
import { providerJoinWizardStore } from '@/lib/stores/provider-join-wizard';
import { ProfileForm } from '../profile/profile-form';
import { AvailabilityForm } from '../availability/availability-form';

/**
 * Provider-join wizard component (TKT-331i wizard amendment, refactor).
 *
 * One component owns the wizard's internal step state as an explicit
 * named state machine (zustand store `providerJoinWizardStore` in
 * `lib/stores/provider-join-wizard.ts`): intake -> token -> password ->
 * profile -> availability. Each stage renders through a named pure
 * sub-component (IntakeStage, TokenStage, PasswordStage, ProfileStage,
 * AvailabilityStage); there is no stage if-chain.
 *
 * State ownership (TKT-331i zustand finish): the store owns ONLY
 * client/internal state (stage, token, form values, ceremony flags).
 * TanStack Query owns ALL server state: the intake GET
 * (`useQuery(['provider-join', 'intake'])`), the intake submit POST and
 * the enroll/accept ceremony (`useMutation`), and (in the shared
 * `ProfileForm` / `AvailabilityForm`) the profile and availability
 * reads/writes. The store holds no server response.
 *
 * User rulings preserved 1:1 (no functional change):
 * - password is an inline OPAQUE ceremony, no new page;
 * - the redemption token rides the SubmitEvidence response;
 * - the Core JWT is minted inline (OPAQUE login seam) before accept;
 * - availability is the final stage;
 * - the link page is a pure caller pushing `/provider/join?token=`;
 * - the token is stripped from the URL after capture.
 */

/** Plant the session cookie server-side (HttpOnly requires Set-Cookie). */
async function establishServerSession(
  token: string,
  maxAge: number,
): Promise<void> {
  const res = await fetch('/api/auth/session', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ token, maxAge }),
  });
  if (!res.ok) {
    throw new Error('Session could not be established.');
  }
}

/* ------------------------- Pure stage sub-components ------------------------ */

interface IntakeStageProps {
  intake: IntakeResponse | null;
  values: Record<string, string>;
  email: string;
  loading: boolean;
  submitted: boolean;
  missing: string[];
  errors: string[];
  onEmailChange: (email: string) => void;
  onValuesChange: (values: Record<string, string>) => void;
  onValidationError: (errors: string[]) => void;
  onSubmit: (email: string, evidence: Record<string, string>) => void;
}

export function IntakeStage({
  intake,
  values,
  email,
  loading,
  submitted,
  missing,
  errors,
  onEmailChange,
  onValuesChange,
  onValidationError,
  onSubmit,
}: IntakeStageProps) {
  const requirements = intake?.requirements ?? [];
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
                  onValidationError(['All fields are required.']);
                  return;
                }
                evidence[req.key] = val;
              }
              onSubmit(email, evidence);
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
                    onChange={(e) => onEmailChange(e.target.value)}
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
                          onValuesChange({
                            ...values,
                            [req.key]: e.target.value,
                          })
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

/**
 * Token stage: a redemption token has been captured (SubmitEvidence
 * response or a `?token=` caller entry) and stripped from the URL.
 * It has no UI of its own — the parent advances token -> password.
 */
export function TokenStage() {
  return null;
}

interface PasswordStageProps {
  email: string;
  password: string;
  opaqueReady: boolean;
  settingPassword: boolean;
  errors: string[];
  onEmailChange: (email: string) => void;
  onPasswordChange: (password: string) => void;
  onSubmit: (e: React.SyntheticEvent<HTMLFormElement>) => void;
}

export function PasswordStage({
  email,
  password,
  opaqueReady,
  settingPassword,
  errors,
  onEmailChange,
  onPasswordChange,
  onSubmit,
}: PasswordStageProps) {
  return (
    <section className="space-y-4 max-w-md mx-auto p-4">
      <h2 className="text-xl font-semibold">Set your password</h2>
      <p className="text-sm text-muted-foreground">
        Your submission was accepted. Set a password to finish joining — it
        never leaves your device (OPAQUE PAKE).
      </p>
      <form onSubmit={onSubmit} className="space-y-4" noValidate>
        <label className="block text-sm font-medium">
          Email
          <input
            type="email"
            name="email"
            required
            value={email}
            onChange={(e) => onEmailChange(e.target.value)}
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
            onChange={(e) => onPasswordChange(e.target.value)}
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

interface ProfileStageProps {
  profileDone: boolean;
  onSaved: () => void;
  onContinue: () => void;
}

export function ProfileStage({
  profileDone,
  onSaved,
  onContinue,
}: ProfileStageProps) {
  return (
    <>
      <ProfileForm onSaved={onSaved} />
      {profileDone && getCachedToken() ? (
        <div className="mx-auto max-w-2xl px-6 pb-6">
          <button
            type="button"
            onClick={onContinue}
            className="rounded border px-4 py-2 hover:bg-primary/10 focus-visible:outline focus-visible:ring-2 focus-visible:ring-primary"
          >
            Continue to availability
          </button>
        </div>
      ) : null}
    </>
  );
}

export function AvailabilityStage() {
  return <AvailabilityForm />;
}

/* ------------------------------ Wizard component ---------------------------- */

export function ProviderJoinWizardComponent() {
  const searchParams = useSearchParams();
  // Global zustand store (see lib/stores/provider-join-wizard.ts): each
  // action method mirrors one former `wizardReducer` case 1:1, including
  // the `token` stage guard on `tokenAdvanced`. Reset per mount so each
  // mount starts from the initial state, exactly as a fresh `useReducer`
  // did.
  // Server-state mutation (TanStack Query): the intake evidence submit
  // POST. Its response (`missing` / `redemption_token`) is read from the
  // mutation result — never cached in the store.
  const submitMutation = useMutation({
    mutationFn: (vars: { email: string; evidence: Record<string, string> }) =>
      submitIntakeEvidence(vars),
  });

  // Server-state mutation (TanStack Query): the OPAQUE enroll -> login
  // mint -> accept ceremony. The OPAQUE crypto between the network legs
  // stays inside the mutation function; only the outcome (success /
  // failure) reaches the store's client flags.
  const ceremonyMutation = useMutation({
    mutationFn: async (vars: {
      email: string;
      password: string;
      redemptionToken: string;
    }) => {
      const {
        email: ceremonyEmail,
        password: ceremonyPassword,
        redemptionToken: token,
      } = vars;
      const { clientRegistrationState, registrationRequest } =
        startOpaqueRegistration(ceremonyPassword);

      // TKT-335: no audience is sent — the principal role is derived
      // server-side from the tenant-local membership row Core writes;
      // a client-presented audience hint is never trusted.
      // TKT-396: echo the captured capability on BOTH enroll legs so Core
      // can verify it and reuse the auto-release user id. `token` is the
      // in-memory redemption token (SubmitEvidence response or `?token=`,
      // stripped from the URL); it is never logged or persisted anew.
      const startResult = await authApi.authEnrollStart(
        ceremonyEmail,
        registrationRequest,
        token,
      );

      const finishResult = finishOpaqueRegistration(
        clientRegistrationState,
        startResult.registration_response,
        ceremonyPassword,
      );
      if (!finishResult) {
        throw new Error('Failed to complete registration.');
      }

      const enrollFinish = await authApi.authEnrollFinish(
        ceremonyEmail,
        finishResult.registrationRecord,
        token,
      );

      // TKT-331p: stage the post-accept wrapped-keys provisioning inputs
      // (mirrors the register page, `app/auth/register/page.tsx`): the
      // bootstrap credential via the existing TKT-049 `sessionStorage`
      // helper (tab-scoped, never logged), and the OPAQUE export key +
      // the enroll-finish echoed `sub` in the handoff module's in-memory
      // staging (NEVER persisted — `lib/crk/handoff.ts`). The export key
      // exists ONLY at finish and cannot be re-derived without the
      // password, so this is the only point it can be staged; the store
      // itself runs after `acceptInvite`, once the tenant users row
      // exists. Staging is best-effort: registration success never
      // depends on it, so any failure here is swallowed and the wizard
      // proceeds with the deferred posture.
      try {
        if (enrollFinish.bootstrap_credential) {
          setBootstrapCredential(enrollFinish.bootstrap_credential);
        }
        const exportKeyB64 = extractEnrollmentExportKey(finishResult);
        // OPAQUE payloads are base64 (standard or URL-safe alphabet).
        const exportKey = base64ToBytes(
          exportKeyB64.replace(/-/g, '+').replace(/_/g, '/'),
        );
        stageEnrollmentExportKey(exportKey, enrollFinish.sub);
      } catch {
        // Staging failed — the post-accept call-site finds nothing staged
        // and skips the ceremony + store. The wizard still advances.
      }

      const { clientLoginState, startLoginRequest } =
        startOpaqueLogin(ceremonyPassword);

      const loginStartResult = await authApi.authLoginStart(
        ceremonyEmail,
        startLoginRequest,
      );

      const loginFinishResult = finishOpaqueLogin(
        clientLoginState,
        loginStartResult.credential_response,
        ceremonyPassword,
      );
      if (!loginFinishResult) {
        throw new Error('Failed to finalize OPAQUE login.');
      }

      const tokenResult = await authApi.authLoginFinish(
        loginStartResult.attempt_id,
        loginFinishResult.finishLoginRequest,
      );

      setCachedToken(tokenResult.token);
      await establishServerSession(tokenResult.token, tokenResult.expires_in);

      const acceptResult = await providerApi.acceptInvite(
        token,
        finishResult.registrationRecord,
        tokenResult.token,
      );

      // TKT-331p: provision the wrapped-keys bundle under the TKT-125l
      // stage-and-stop contract, once `acceptInvite` has bound the
      // anchor and the tenant users row exists. Fire-and-forget by
      // construction (mirrors the dashboard invocation): the helper
      // swallows every failure internally, so the un-awaited call can
      // neither delay nor break the wizard's advance to the profile
      // stage. `tenantId` is the AAD/kid hint only; authority is the
      // JWT's tenant claim server-side.
      // TKT-343: `provisionProviderKeys: true` additionally provisions
      // the provider long-term keypair (TKT-051o/051r) from the
      // ceremony CRK inside the same helper — the only call-site where
      // the CRK is in scope. Without it the `providers` row keeps NULL
      // `wrapped_privkey_nonce` / `kek_salt`.
      void runPostJoinCeremonyAndStore({
        token: tokenResult.token,
        subject: tokenResult.subject,
        tenantId: tokenResult.tenant_id,
        provisionProviderKeys: true,
      });

      return acceptResult;
    },
  });

  const {
    stage,
    redemptionToken,
    values,
    email,
    loading,
    errors,
    submitted,
    opaqueReady,
    password,
    settingPassword,
    profileDone,
    captureCallerToken,
    cachedTokenFound,
    tokenAdvanced,
    markOpaqueReady,
    intakeLoadFailed,
    emailChanged,
    valuesChanged,
    passwordChanged,
    submitStarted,
    tokenReceived,
    intakeSubmitted,
    submitFailed,
    submitFinished,
    passwordStarted,
    passwordSucceeded,
    passwordFailed,
    profileSaved,
    continueToAvailability,
    resetWizard,
  } = useStore(providerJoinWizardStore);

  // Server state (TanStack Query, not the store): the intake requirement
  // list. `submitted`/`missing` derive from the submit mutation below.
  const intakeQuery = useQuery({
    queryKey: ['provider-join', 'intake'],
    queryFn: fetchIntakeRequirements,
  });
  const intake = intakeQuery.data ?? null;
  // Before any submit: the GET intake response's missing list. After a
  // submit: the POST response's (reducer semantics: SUBMIT_MISSING
  // overwrote the stored intake with the submit response).
  const missing = submitMutation.data
    ? (submitMutation.data.missing ?? [])
    : (intake?.missing ?? []);

  // Surface an intake GET failure through the store's client error list.
  useEffect(() => {
    if (intakeQuery.isError) {
      intakeLoadFailed([
        intakeQuery.error instanceof JourneyApiError
          ? intakeQuery.error.message
          : 'Unknown error',
      ]);
    }
  }, [intakeQuery.isError]);

  // Per-mount freshness: reset the global store before any other effect.
  useEffect(() => {
    resetWizard();
  }, []);

  // Caller entry: an emailed `?token=` link lands here (or via the
  // accept page redirect). Capture it into state and strip it from the
  // address bar immediately (ADR-040 URL posture — never lingers in
  // history), then advance to the password stage.
  useEffect(() => {
    const token = searchParams.get('token');
    if (token) {
      captureCallerToken(token);
      window.history.replaceState(null, '', window.location.pathname);
    }
  }, []);

  // Post-login return: a cached JWT means the ceremony + unified login
  // completed — resume at the profile stage.
  useEffect(() => {
    if (getCachedToken()) {
      cachedTokenFound();
    }
  }, []);

  // Token stage is a pure transition: token captured -> password.
  useEffect(() => {
    if (stage === 'token') {
      tokenAdvanced();
    }
  }, [stage]);

  useEffect(() => {
    initOpaque()
      .then(() => markOpaqueReady())
      .catch(() => {
        // OPAQUE init failure is non-fatal; the password button stays
        // disabled and the error surfaces on submit.
      });
  }, []);

  const handleSubmit = async (
    submitEmail: string,
    evidence: Record<string, string>,
  ) => {
    submitStarted();
    try {
      const res = await submitMutation.mutateAsync({
        email: submitEmail,
        evidence,
      });
      if (res.missing && res.missing.length > 0) {
        submitFailed(
          res.missing.map((key) => `Missing required evidence: ${key}`),
        );
        return;
      }
      // Auto-release (user ruling, TKT-331 parent): the minted
      // redemption token rides the same response; it advances the
      // wizard to the password stage in-page (no route change).
      if (res.redemption_token) {
        tokenReceived(res.redemption_token);
        return;
      }
      // General path (pending_review): no token, no redemption — the
      // submission is complete for now; the wizard stops here.
      intakeSubmitted();
    } catch (e) {
      submitFailed([
        e instanceof JourneyApiError ? e.message : 'Unknown error',
      ]);
    } finally {
      submitFinished();
    }
  };

  // Password stage: the OPAQUE enroll ceremony under the accept flow,
  // mirroring `/auth/register`'s call order (start → enrollStart →
  // finish → enrollFinish), then the session/JWT mint via the existing
  // OPAQUE login seam (startOpaqueLogin → authLoginStart →
  // finishOpaqueLogin → authLoginFinish, mirroring the unified
  // `/auth/login` page), then `acceptInvite`. A ceremony failure
  // aborts before `acceptInvite` is called. `EnrollFinishResponse`
  // carries only a `bootstrap_credential` and mints no JWT, so the
  // mint is performed here — reusing the login page's call order
  // rather than inventing a new mint path — and the JWT is cached
  // (`setCachedToken`) before `acceptInvite`, which is therefore
  // authenticated as established. On success the wizard advances
  // in-page to the profile stage (`getCachedToken()` non-null).
  const handleSetPassword = async (
    e: React.SyntheticEvent<HTMLFormElement>,
  ) => {
    e.preventDefault();
    passwordStarted();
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

      await ceremonyMutation.mutateAsync({
        email: email.trim(),
        password,
        redemptionToken,
      });

      passwordSucceeded();
    } catch (err) {
      passwordFailed([
        err instanceof JourneyApiError
          ? err.message
          : err instanceof Error
            ? err.message
            : 'Unable to set password.',
      ]);
    }
  };

  // Named stage rendering — one sub-component per stage, dispatched by
  // the state machine's stage value.
  switch (stage) {
    case 'intake':
      return (
        <IntakeStage
          intake={intake}
          values={values}
          email={email}
          loading={loading}
          submitted={submitted}
          missing={missing}
          errors={errors}
          onEmailChange={(v) => emailChanged(v)}
          onValuesChange={(v) => valuesChanged(v)}
          onValidationError={(errs) => submitFailed(errs)}
          onSubmit={handleSubmit}
        />
      );
    case 'token':
      return <TokenStage />;
    case 'password':
      return (
        <PasswordStage
          email={email}
          password={password}
          opaqueReady={opaqueReady}
          settingPassword={settingPassword}
          errors={errors}
          onEmailChange={(v) => emailChanged(v)}
          onPasswordChange={(v) => passwordChanged(v)}
          onSubmit={handleSetPassword}
        />
      );
    case 'profile':
      return (
        <ProfileStage
          profileDone={profileDone}
          onSaved={() => profileSaved()}
          onContinue={() => continueToAvailability()}
        />
      );
    case 'availability':
      // Gating: this stage is reached only via the profile stage's
      // continue affordance, which requires profileDone + a cached token.
      return <AvailabilityStage />;
    default:
      return null;
  }
}
