'use client';

import { useEffect, useReducer } from 'react';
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
} from '@/lib/opaque-client';
import { getCachedToken, setCachedToken } from '@/lib/token-store';
import { ProfileForm } from '../profile/profile-form';
import { AvailabilityForm } from '../availability/availability-form';

/**
 * Provider-join wizard component (TKT-331i wizard amendment, refactor).
 *
 * One component owns the wizard's internal step state as an explicit
 * named state machine (`useReducer`): intake -> token -> password ->
 * profile -> availability. Each stage renders through a named pure
 * sub-component (IntakeStage, TokenStage, PasswordStage, ProfileStage,
 * AvailabilityStage); there is no stage if-chain.
 *
 * User rulings preserved 1:1 (no functional change):
 * - password is an inline OPAQUE ceremony, no new page;
 * - the redemption token rides the SubmitEvidence response;
 * - the Core JWT is minted inline (OPAQUE login seam) before accept;
 * - availability is the final stage;
 * - the link page is a pure caller pushing `/provider/join?token=`;
 * - the token is stripped from the URL after capture.
 */

export const WIZARD_STAGES = [
  'intake',
  'token',
  'password',
  'profile',
  'availability',
] as const;

export type WizardStage = (typeof WIZARD_STAGES)[number];

export interface WizardState {
  stage: WizardStage;
  redemptionToken: string | null;
  intake: IntakeResponse | null;
  values: Record<string, string>;
  email: string;
  loading: boolean;
  errors: string[];
  submitted: boolean;
  opaqueReady: boolean;
  password: string;
  settingPassword: boolean;
  profileDone: boolean;
}

export type WizardAction =
  | { type: 'CALLER_TOKEN_CAPTURED'; token: string }
  | { type: 'CACHED_TOKEN_FOUND' }
  | { type: 'TOKEN_ADVANCED' }
  | { type: 'OPAQUE_READY' }
  | { type: 'INTAKE_LOADED'; intake: IntakeResponse }
  | { type: 'INTAKE_LOAD_FAILED'; errors: string[] }
  | { type: 'EMAIL_CHANGED'; email: string }
  | { type: 'VALUES_CHANGED'; values: Record<string, string> }
  | { type: 'PASSWORD_CHANGED'; password: string }
  | { type: 'SUBMIT_STARTED' }
  | { type: 'SUBMIT_MISSING'; intake: IntakeResponse; errors: string[] }
  | { type: 'TOKEN_RECEIVED'; token: string }
  | { type: 'INTAKE_SUBMITTED' }
  | { type: 'SUBMIT_FAILED'; errors: string[] }
  | { type: 'SUBMIT_FINISHED' }
  | { type: 'PASSWORD_STARTED' }
  | { type: 'PASSWORD_SUCCEEDED' }
  | { type: 'PASSWORD_FAILED'; errors: string[] }
  | { type: 'PROFILE_SAVED' }
  | { type: 'CONTINUE_TO_AVAILABILITY' };

export const initialWizardState: WizardState = {
  stage: 'intake',
  redemptionToken: null,
  intake: null,
  values: {},
  email: '',
  loading: false,
  errors: [],
  submitted: false,
  opaqueReady: false,
  password: '',
  settingPassword: false,
  profileDone: false,
};

export function wizardReducer(
  state: WizardState,
  action: WizardAction,
): WizardState {
  switch (action.type) {
    case 'CALLER_TOKEN_CAPTURED':
      return { ...state, redemptionToken: action.token, stage: 'token' };
    case 'TOKEN_RECEIVED':
      return { ...state, redemptionToken: action.token, stage: 'token' };
    case 'TOKEN_ADVANCED':
      return state.stage === 'token' ? { ...state, stage: 'password' } : state;
    case 'CACHED_TOKEN_FOUND':
      return { ...state, stage: 'profile' };
    case 'OPAQUE_READY':
      return { ...state, opaqueReady: true };
    case 'INTAKE_LOADED':
      return { ...state, intake: action.intake };
    case 'INTAKE_LOAD_FAILED':
      return { ...state, errors: action.errors };
    case 'EMAIL_CHANGED':
      return { ...state, email: action.email };
    case 'VALUES_CHANGED':
      return { ...state, values: action.values };
    case 'PASSWORD_CHANGED':
      return { ...state, password: action.password };
    case 'SUBMIT_STARTED':
      return { ...state, loading: true, errors: [] };
    case 'SUBMIT_MISSING':
      return { ...state, intake: action.intake, errors: action.errors };
    case 'INTAKE_SUBMITTED':
      return { ...state, submitted: true };
    case 'SUBMIT_FAILED':
      return { ...state, errors: action.errors };
    case 'SUBMIT_FINISHED':
      return { ...state, loading: false };
    case 'PASSWORD_STARTED':
      return { ...state, settingPassword: true, errors: [] };
    case 'PASSWORD_SUCCEEDED':
      return { ...state, settingPassword: false, stage: 'profile' };
    case 'PASSWORD_FAILED':
      return { ...state, settingPassword: false, errors: action.errors };
    case 'PROFILE_SAVED':
      return { ...state, profileDone: true };
    case 'CONTINUE_TO_AVAILABILITY':
      return { ...state, stage: 'availability' };
    default:
      return state;
  }
}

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
  const [state, dispatch] = useReducer(wizardReducer, initialWizardState);
  const {
    stage,
    redemptionToken,
    intake,
    values,
    email,
    loading,
    errors,
    submitted,
    opaqueReady,
    password,
    settingPassword,
    profileDone,
  } = state;
  const missing = intake?.missing ?? [];

  // Caller entry: an emailed `?token=` link lands here (or via the
  // accept page redirect). Capture it into state and strip it from the
  // address bar immediately (ADR-040 URL posture — never lingers in
  // history), then advance to the password stage.
  useEffect(() => {
    const token = searchParams.get('token');
    if (token) {
      dispatch({ type: 'CALLER_TOKEN_CAPTURED', token });
      window.history.replaceState(null, '', window.location.pathname);
    }
  }, []);

  // Post-login return: a cached JWT means the ceremony + unified login
  // completed — resume at the profile stage.
  useEffect(() => {
    if (getCachedToken()) {
      dispatch({ type: 'CACHED_TOKEN_FOUND' });
    }
  }, []);

  // Token stage is a pure transition: token captured -> password.
  useEffect(() => {
    if (stage === 'token') {
      dispatch({ type: 'TOKEN_ADVANCED' });
    }
  }, [stage]);

  useEffect(() => {
    initOpaque()
      .then(() => dispatch({ type: 'OPAQUE_READY' }))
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
        if (!cancelled) dispatch({ type: 'INTAKE_LOADED', intake: res });
      } catch (e) {
        if (!cancelled) {
          dispatch({
            type: 'INTAKE_LOAD_FAILED',
            errors: [
              e instanceof JourneyApiError ? e.message : 'Unknown error',
            ],
          });
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  const handleSubmit = async (
    submitEmail: string,
    evidence: Record<string, string>,
  ) => {
    dispatch({ type: 'SUBMIT_STARTED' });
    try {
      const res = await submitIntakeEvidence({
        email: submitEmail,
        evidence,
      });
      if (res.missing && res.missing.length > 0) {
        dispatch({
          type: 'SUBMIT_MISSING',
          intake: res,
          errors: res.missing.map((key) => `Missing required evidence: ${key}`),
        });
        return;
      }
      // Auto-release (user ruling, TKT-331 parent): the minted
      // redemption token rides the same response; it advances the
      // wizard to the password stage in-page (no route change).
      if (res.redemption_token) {
        dispatch({ type: 'TOKEN_RECEIVED', token: res.redemption_token });
        return;
      }
      // General path (pending_review): no token, no redemption — the
      // submission is complete for now; the wizard stops here.
      dispatch({ type: 'INTAKE_SUBMITTED' });
    } catch (e) {
      dispatch({
        type: 'SUBMIT_FAILED',
        errors: [e instanceof JourneyApiError ? e.message : 'Unknown error'],
      });
    } finally {
      dispatch({ type: 'SUBMIT_FINISHED' });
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
    dispatch({ type: 'PASSWORD_STARTED' });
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
        'independent',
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
        'independent',
      );

      // Session/JWT handoff (TKT-331i amendment): the enroll finish
      // mints no JWT (`bootstrap_credential` only), so mint the Core
      // JWT through the existing OPAQUE login seam — the same call
      // order the unified login page uses — before `acceptInvite`.
      // No new mint path is invented; the bootstrap credential is
      // never treated as a JWT.
      const { clientLoginState, startLoginRequest } =
        startOpaqueLogin(password);

      const loginStartResult = await authApi.authLoginStart(
        email.trim(),
        startLoginRequest,
      );

      const loginFinishResult = finishOpaqueLogin(
        clientLoginState,
        loginStartResult.credential_response,
        password,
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

      await providerApi.acceptInvite(
        redemptionToken,
        finishResult.registrationRecord,
        tokenResult.token,
      );

      dispatch({ type: 'PASSWORD_SUCCEEDED' });
    } catch (err) {
      dispatch({
        type: 'PASSWORD_FAILED',
        errors: [
          err instanceof JourneyApiError
            ? err.message
            : err instanceof Error
              ? err.message
              : 'Unable to set password.',
        ],
      });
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
          onEmailChange={(v) => dispatch({ type: 'EMAIL_CHANGED', email: v })}
          onValuesChange={(v) =>
            dispatch({ type: 'VALUES_CHANGED', values: v })
          }
          onValidationError={(errs) =>
            dispatch({ type: 'SUBMIT_FAILED', errors: errs })
          }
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
          onEmailChange={(v) => dispatch({ type: 'EMAIL_CHANGED', email: v })}
          onPasswordChange={(v) =>
            dispatch({ type: 'PASSWORD_CHANGED', password: v })
          }
          onSubmit={handleSetPassword}
        />
      );
    case 'profile':
      return (
        <ProfileStage
          profileDone={profileDone}
          onSaved={() => dispatch({ type: 'PROFILE_SAVED' })}
          onContinue={() => dispatch({ type: 'CONTINUE_TO_AVAILABILITY' })}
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
