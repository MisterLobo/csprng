import { createStore } from 'zustand';

/**
 * Global zustand store for the provider-join wizard (TKT-331i).
 *
 * Replaces the wizard's custom `useReducer` (`wizardReducer` in
 * `provider-join-wizard-component.tsx`): the state shape and every named
 * transition (token capture, stage advance/gate checks, intake submit,
 * OPAQUE password ceremony outcomes, profile/availability gates) live
 * here as store methods. Behaviour is 1:1 with the reducer it replaces —
 * each method mirrors one reducer case, including the `token` stage guard
 * on `tokenAdvanced`.
 *
 * State-ownership rule (TKT-331i zustand finish): this store owns ONLY
 * client/internal wizard state — stage, redemption token, form values,
 * ceremony flags, client-side errors. It holds NO server data:
 * - the intake GET response is TanStack Query state
 *   (`useQuery(['provider-join', 'intake'])` in the wizard component);
 * - the intake submit POST and the enroll/accept ceremony responses are
 *   TanStack Query mutations (`useMutation` in the wizard component);
 * - profile GET/PUT and availability GET/CRUD are TanStack Query state
 *   in the shared `ProfileForm` / `AvailabilityForm` components.
 * The former `intake: IntakeResponse | null` field (and the
 * `intakeLoaded` / `submitMissing(intake, …)` actions that cached server
 * responses in the store) were removed for that reason.
 *
 * Stage machine: intake -> token -> password -> profile -> availability.
 * The `token` stage is a pure transition (captured token advances to
 * password); it has no UI of its own.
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

export interface ProviderJoinWizardActions {
  /** `?token=` caller entry: capture the token, strip it, enter `token`. */
  captureCallerToken: (token: string) => void;
  /** Post-login return: a cached JWT means ceremony + login completed. */
  cachedTokenFound: () => void;
  /** Pure `token` -> `password` transition (guarded on the `token` stage). */
  tokenAdvanced: () => void;
  markOpaqueReady: () => void;
  /** Intake GET failure (server error surfaced as client errors). */
  intakeLoadFailed: (errors: string[]) => void;
  emailChanged: (email: string) => void;
  valuesChanged: (values: Record<string, string>) => void;
  passwordChanged: (password: string) => void;
  submitStarted: () => void;
  /** Submit validation / submission error (client-side error list). */
  submitFailed: (errors: string[]) => void;
  tokenReceived: (token: string) => void;
  intakeSubmitted: () => void;
  submitFinished: () => void;
  passwordStarted: () => void;
  passwordSucceeded: () => void;
  passwordFailed: (errors: string[]) => void;
  profileSaved: () => void;
  continueToAvailability: () => void;
  /** Restore the initial state (per-mount freshness, as the reducer had). */
  resetWizard: () => void;
}

export type ProviderJoinWizardStoreState = WizardState &
  ProviderJoinWizardActions;

export const initialWizardState: WizardState = {
  stage: 'intake',
  redemptionToken: null,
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

// Global (module-level) in-memory store for the wizard's step state,
// following the `crk-store` pattern. The wizard component resets it on
// mount so each mount starts from the initial state, exactly as a fresh
// `useReducer` did.
export const providerJoinWizardStore =
  createStore<ProviderJoinWizardStoreState>((set, get) => ({
    ...initialWizardState,

    captureCallerToken: (token) =>
      set({ redemptionToken: token, stage: 'token' }),
    cachedTokenFound: () => set({ stage: 'profile' }),
    tokenAdvanced: () => {
      if (get().stage === 'token') {
        set({ stage: 'password' });
      }
    },
    markOpaqueReady: () => set({ opaqueReady: true }),
    intakeLoadFailed: (errors) => set({ errors }),
    emailChanged: (email) => set({ email }),
    valuesChanged: (values) => set({ values }),
    passwordChanged: (password) => set({ password }),
    submitStarted: () => set({ loading: true, errors: [] }),
    tokenReceived: (token) => set({ redemptionToken: token, stage: 'token' }),
    intakeSubmitted: () => set({ submitted: true }),
    submitFailed: (errors) => set({ errors }),
    submitFinished: () => set({ loading: false }),
    passwordStarted: () => set({ settingPassword: true, errors: [] }),
    passwordSucceeded: () => set({ settingPassword: false, stage: 'profile' }),
    passwordFailed: (errors) => set({ settingPassword: false, errors }),
    profileSaved: () => set({ profileDone: true }),
    continueToAvailability: () => set({ stage: 'availability' }),
    resetWizard: () => set({ ...initialWizardState }),
  }));
