'use client';

/**
 * Provider-join wizard entry (TKT-331i). The wizard itself is the
 * dedicated `ProviderJoinWizardComponent`
 * (`provider-join-wizard-component.tsx`), which owns the stage state
 * machine (intake -> token -> password -> profile -> availability)
 * in the zustand store `providerJoinWizardStore`
 * (`lib/stores/provider-join-wizard.ts`) and renders each stage
 * through a named pure sub-component. This module stays the import
 * surface for `/provider/join` (`page.tsx`) and existing specs.
 */
export { ProviderJoinWizardComponent as ProviderJoinWizard } from './provider-join-wizard-component';
export {
  ProviderJoinWizardComponent,
  IntakeStage,
  TokenStage,
  PasswordStage,
  ProfileStage,
  AvailabilityStage,
} from './provider-join-wizard-component';
export {
  providerJoinWizardStore,
  initialWizardState,
  WIZARD_STAGES,
  type WizardStage,
  type WizardState,
  type ProviderJoinWizardActions,
  type ProviderJoinWizardStoreState,
} from '@/lib/stores/provider-join-wizard';
