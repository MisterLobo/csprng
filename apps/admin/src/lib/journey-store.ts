/**
 * Journey store (TKT-371) — ONE journey-scoped zustand store covering the
 * whole first-admin onboard walk (`welcome → … → complete → dashboard`).
 *
 * Memory-only by ruling (user 2026-11-16): dies on refresh; this module
 * carries no Web Storage reference of any kind; no store enhancer of
 * any kind — plain `create()` only; nothing is written anywhere
 * except this module-scoped in-memory store.
 *
 * Hydration (`hydrateFromTenant`) runs from `getTenant` at each mount. The
 * server wins on conflict for exactly six pinned cells — name, slug, plan,
 * timezone, currency, website — and for nothing else: `industry` (an org
 * draft) seeds only when the draft is untouched/empty, and every other
 * slice (team invite draft, add-ons toggles, consent booleans, restated
 * settings cells, identity display marker) is never overwritten by
 * hydration. No state here ever reaches the wire with a server-unverifiable
 * value; the client reconciles only the six pinned cells.
 *
 * `resetWorkspace()` empties every slice. It is called on `complete` (the
 * walk's terminus) and by specs in `beforeEach` — the next walk starts
 * clean.
 */
import { create } from 'zustand';

import type { TenantDetail } from '@/lib/tenant-journey/api';

export interface PlanSlice {
  /** Server-truth cells (read-only). Hydrated from getTenant; never set by the UI. */
  slug: string | null;
  plan: string | null;
}

export interface OrgSlice {
  name: string;
  industry: string;
  timezone: string;
  currency: string;
  website: string;
}

export interface TeamSlice {
  pendingInviteEmail: string;
  pendingInviteRole: string;
}

export interface AddonsSlice {
  recordingStorageExpansion: boolean;
  catalogAttestation: boolean;
  analyticsDashboard: boolean;
  prioritySupport: boolean;
  dedicatedSupport: boolean;
  ssoSla: boolean;
  customIntegrations: boolean;
}

export type AddonKey = keyof AddonsSlice;
export type ConsentArtefact = 'recording' | 'transcript';

export interface MarketTierReadout {
  /** Mock tier chip label — no price figures anywhere (pin-bound rule). */
  name: 'Free' | 'Basic' | 'Starter' | 'Family';
}

export interface MarketSlice {
  /** Enterprise tier readouts — static, display-only, no amounts. */
  tierReadouts: readonly MarketTierReadout[];
}

export interface ConsentSlice {
  recording: boolean;
  transcript: boolean;
}

export interface SettingsSlice {
  timezone: string;
  currency: string;
  website: string;
}

export interface IdentitySlice {
  /** Display-only marker — no verdict, no upload, no KYC read (ADR-041g reviewed). */
  readonly displayOnly: true;
}

export interface JourneyState {
  plan: PlanSlice;
  org: OrgSlice;
  team: TeamSlice;
  addons: AddonsSlice;
  market: MarketSlice;
  consent: ConsentSlice;
  settings: SettingsSlice;
  identity: IdentitySlice;
  /**
   * Reconcile getTenant truths. Server truth wins on conflict for the six
   * pinned cells only (name/slug/plan/timezone/currency/website). `industry`
   * seeds only while the draft is empty; every other slice is untouched.
   */
  hydrateFromTenant: (tenant: TenantDetail) => void;
  setOrgDraft: (patch: Partial<OrgSlice>) => void;
  setTeamDraft: (patch: Partial<TeamSlice>) => void;
  toggleAddon: (key: AddonKey) => void;
  toggleConsent: (artefact: ConsentArtefact) => void;
  setSettingsDraft: (patch: Partial<SettingsSlice>) => void;
  /** Empty every slice — the walk starts clean. Called on `complete`. */
  resetWorkspace: () => void;
}

const MARKET_TIER_READOUTS: readonly MarketTierReadout[] = [
  { name: 'Free' },
  { name: 'Basic' },
  { name: 'Starter' },
  { name: 'Family' },
];

function freshSlices() {
  return {
    plan: { slug: null, plan: null } as PlanSlice,
    org: {
      name: '',
      industry: '',
      timezone: '',
      currency: '',
      website: '',
    } as OrgSlice,
    team: {
      pendingInviteEmail: '',
      pendingInviteRole: 'b2.org_member',
    } as TeamSlice,
    addons: {
      recordingStorageExpansion: false,
      catalogAttestation: false,
      analyticsDashboard: false,
      prioritySupport: false,
      dedicatedSupport: false,
      ssoSla: false,
      customIntegrations: false,
    } as AddonsSlice,
    market: { tierReadouts: MARKET_TIER_READOUTS } as MarketSlice,
    consent: { recording: false, transcript: false } as ConsentSlice,
    settings: { timezone: '', currency: '', website: '' } as SettingsSlice,
    identity: { displayOnly: true as const },
  };
}

export const useJourneyStore = create<JourneyState>()((set) => ({
  ...freshSlices(),

  hydrateFromTenant: (tenant) =>
    set((state) => ({
      plan: { slug: tenant.slug, plan: tenant.plan },
      org: {
        ...state.org,
        // The six pinned server-truth cells — server always wins.
        name: tenant.name,
        timezone: tenant.timezone ?? '',
        currency: tenant.currency ?? '',
        website: tenant.website ?? '',
        // Draft-only cell: seeds from the server while untouched; a local
        // draft survives remounts (server-truth rule does not apply here).
        industry:
          state.org.industry === ''
            ? (tenant.industry ?? '')
            : state.org.industry,
      },
      settings: {
        timezone: tenant.timezone ?? '',
        currency: tenant.currency ?? '',
        website: tenant.website ?? '',
      },
    })),

  setOrgDraft: (patch) => set((state) => ({ org: { ...state.org, ...patch } })),

  setTeamDraft: (patch) =>
    set((state) => ({ team: { ...state.team, ...patch } })),

  toggleAddon: (key) =>
    set((state) => ({
      addons: { ...state.addons, [key]: !state.addons[key] },
    })),

  toggleConsent: (artefact) =>
    set((state) => ({
      consent: { ...state.consent, [artefact]: !state.consent[artefact] },
    })),

  setSettingsDraft: (patch) =>
    set((state) => ({ settings: { ...state.settings, ...patch } })),

  resetWorkspace: () => set(() => freshSlices()),
}));
