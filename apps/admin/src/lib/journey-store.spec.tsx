// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-371 AC19 — journey store spec. Covers: hydration from `getTenant`
 * (server-truth wins on conflict for name/slug/plan/timezone/currency/
 * website); per-slice set/selectors; walk-order behaviour (org draft
 * visible across a re-mount on the walk); add-ons toggles persist across
 * mounts; store is empty at fresh mount (`resetWorkspace()`); memory-only
 * (Web Storage spies + `window.sessionStorage.length === 0` +
 * `window.localStorage.length === 0`); the module carries no
 * sessionStorage/localStorage reference and no middleware.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import OrganizationPage from '@/app/tenant-onboard/organization/page';
import { useJourneyStore } from './journey-store';

const mockRouter = { push: jest.fn() };
let mockSearch = 'slug=demo-org';

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

const TENANT = {
  id: 'tenant-1',
  slug: 'demo-org',
  name: 'Demo Org',
  status: 'provisioning',
  plan: 'Pro',
  industry: 'Education',
  timezone: 'America/New_York',
  currency: 'USD',
  website: 'https://demo.example.test',
  schema_name: 'tenant_demo',
  created_at: '2026-11-05T00:00:00Z',
  updated_at: '2026-11-05T00:00:00Z',
};

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

const realFetch = global.fetch;

function installFetch(
  handler: (url: string) => Response = () => jsonResponse(200, TENANT),
) {
  const fetchMock = jest.fn(async (url: string) => handler(url));
  global.fetch = fetchMock as unknown as typeof fetch;
  return fetchMock;
}

beforeEach(() => {
  useJourneyStore.getState().resetWorkspace();
  mockRouter.push.mockClear();
  mockSearch = 'slug=demo-org';
  installFetch();
});

afterEach(() => {
  global.fetch = realFetch;
  jest.restoreAllMocks();
});

describe('journey store (TKT-371 AC19)', () => {
  it('hydration — server-truth wins on conflict for name/slug/plan/timezone/currency/website', () => {
    const store = useJourneyStore.getState();
    // Prior server state: plan Scale.
    store.hydrateFromTenant({ ...TENANT, plan: 'Scale' });
    // Local drafts against every server-truth cell.
    store.setOrgDraft({
      name: 'Local Draft Name',
      industry: 'Local Industry Draft',
      timezone: 'Local/TZ',
      currency: 'XXX',
      website: 'https://local.example',
    });
    store.setSettingsDraft({
      timezone: 'Local/SettingsTZ',
      currency: 'YYY',
      website: 'https://local-settings.example',
    });

    useJourneyStore.getState().hydrateFromTenant(TENANT);
    const state = useJourneyStore.getState();

    // Server truth won on all six pinned cells — across the slug/plan pair,
    // the org quadruple, and the restated settings triple.
    expect(state.plan).toEqual({ slug: 'demo-org', plan: 'Pro' });
    expect(state.org.name).toBe('Demo Org');
    expect(state.org.timezone).toBe('America/New_York');
    expect(state.org.currency).toBe('USD');
    expect(state.org.website).toBe('https://demo.example.test');
    expect(state.settings).toEqual({
      timezone: 'America/New_York',
      currency: 'USD',
      website: 'https://demo.example.test',
    });
    // industry is a draft cell — a non-empty local draft survives hydration.
    expect(state.org.industry).toBe('Local Industry Draft');
  });

  it('hydration — untouched industry seeds from the server on a fresh store', () => {
    useJourneyStore.getState().hydrateFromTenant(TENANT);
    expect(useJourneyStore.getState().org.industry).toBe('Education');
  });

  it('per-slice set/selectors — team, addons, consent, settings, market, identity', () => {
    const store = useJourneyStore.getState();

    store.setTeamDraft({ pendingInviteEmail: 'a@demo.test' });
    expect(useJourneyStore.getState().team.pendingInviteEmail).toBe(
      'a@demo.test',
    );
    expect(useJourneyStore.getState().team.pendingInviteRole).toBe(
      'b2.org_member',
    );
    useJourneyStore
      .getState()
      .setTeamDraft({ pendingInviteRole: 'b2.org_admin' });
    expect(useJourneyStore.getState().team.pendingInviteRole).toBe(
      'b2.org_admin',
    );

    useJourneyStore.getState().toggleAddon('catalogAttestation');
    expect(useJourneyStore.getState().addons.catalogAttestation).toBe(true);
    useJourneyStore.getState().toggleAddon('catalogAttestation');
    expect(useJourneyStore.getState().addons.catalogAttestation).toBe(false);

    useJourneyStore.getState().toggleConsent('recording');
    expect(useJourneyStore.getState().consent.recording).toBe(true);
    expect(useJourneyStore.getState().consent.transcript).toBe(false);
    useJourneyStore.getState().toggleConsent('transcript');
    expect(useJourneyStore.getState().consent.transcript).toBe(true);

    useJourneyStore.getState().setSettingsDraft({ timezone: 'Europe/Oslo' });
    expect(useJourneyStore.getState().settings.timezone).toBe('Europe/Oslo');

    // market — static Enterprise tier readouts, no amounts anywhere.
    const readouts = useJourneyStore.getState().market.tierReadouts;
    expect(readouts.map((t) => t.name)).toEqual([
      'Free',
      'Basic',
      'Starter',
      'Family',
    ]);
    expect(JSON.stringify(readouts)).not.toMatch(/\$|price|USD/i);

    // identity — display-only marker, no verdict/upload slot exists.
    expect(useJourneyStore.getState().identity).toEqual({ displayOnly: true });
  });

  it('walk-order — org draft survives a page unmount/re-mount on the walk', async () => {
    const first = render(<OrganizationPage />);
    const industry = (await screen.findByLabelText(
      'Industry',
    )) as HTMLInputElement;
    fireEvent.change(industry, { target: { value: 'Robotics' } });
    first.unmount();

    render(<OrganizationPage />);
    const reIndustry = (await screen.findByLabelText(
      'Industry',
    )) as HTMLInputElement;
    expect(reIndustry.value).toBe('Robotics');
    // name is a server-truth cell — server wins even across the re-mount.
    const name = (await screen.findByLabelText(
      'Organization name',
    )) as HTMLInputElement;
    expect(name.value).toBe('Demo Org');
  });

  it('walk-order — add-ons toggles persist across component teardown (module-scoped store)', () => {
    useJourneyStore.getState().toggleAddon('recordingStorageExpansion');
    useJourneyStore.getState().toggleAddon('prioritySupport');
    // A fresh read is a fresh walk point: no reset happened, so the toggles
    // are still on — they die only on refresh (store is memory-only).
    const state = useJourneyStore.getState();
    expect(state.addons.recordingStorageExpansion).toBe(true);
    expect(state.addons.prioritySupport).toBe(true);
    expect(state.addons.analyticsDashboard).toBe(false);
  });

  it('store is empty at fresh mount after resetWorkspace()', () => {
    useJourneyStore.getState().hydrateFromTenant(TENANT);
    useJourneyStore.getState().toggleAddon('ssoSla');
    useJourneyStore.getState().toggleConsent('transcript');
    useJourneyStore
      .getState()
      .setTeamDraft({ pendingInviteEmail: 'x@demo.test' });
    useJourneyStore.getState().resetWorkspace();

    const state = useJourneyStore.getState();
    expect(state.plan).toEqual({ slug: null, plan: null });
    expect(state.org).toEqual({
      name: '',
      industry: '',
      timezone: '',
      currency: '',
      website: '',
    });
    expect(state.team).toEqual({
      pendingInviteEmail: '',
      pendingInviteRole: 'b2.org_member',
    });
    expect(Object.values(state.addons)).toEqual([
      false,
      false,
      false,
      false,
      false,
      false,
      false,
    ]);
    expect(state.consent).toEqual({ recording: false, transcript: false });
    expect(state.settings).toEqual({ timezone: '', currency: '', website: '' });
    expect(state.market.tierReadouts.map((t) => t.name)).toEqual([
      'Free',
      'Basic',
      'Starter',
      'Family',
    ]);
    expect(state.identity).toEqual({ displayOnly: true });
  });

  it('resetWorkspace empties every slice (slice reset on complete)', () => {
    const store = useJourneyStore.getState();
    store.hydrateFromTenant(TENANT);
    store.setOrgDraft({ industry: 'Hardware' });
    store.setTeamDraft({ pendingInviteEmail: 'y@demo.test' });
    store.toggleAddon('customIntegrations');
    store.toggleConsent('recording');
    store.setSettingsDraft({ website: 'https://x.example' });

    useJourneyStore.getState().resetWorkspace();
    const state = useJourneyStore.getState();
    expect(state.org.industry).toBe('');
    expect(state.org.name).toBe('');
    expect(state.team.pendingInviteEmail).toBe('');
    expect(state.addons.customIntegrations).toBe(false);
    expect(state.consent.recording).toBe(false);
    expect(state.settings.website).toBe('');
    expect(state.plan.slug).toBeNull();
  });

  it('memory-only — no Web Storage API is touched; session/local storage stay empty', () => {
    const setSpy = jest.spyOn(Storage.prototype, 'setItem');
    const getSpy = jest.spyOn(Storage.prototype, 'getItem');
    const removeSpy = jest.spyOn(Storage.prototype, 'removeItem');
    const clearSpy = jest.spyOn(Storage.prototype, 'clear');

    useJourneyStore.getState().hydrateFromTenant(TENANT);
    useJourneyStore.getState().toggleAddon('analyticsDashboard');
    useJourneyStore.getState().toggleConsent('recording');
    useJourneyStore.getState().setOrgDraft({ industry: 'Energy' });
    useJourneyStore
      .getState()
      .setTeamDraft({ pendingInviteEmail: 'z@demo.test' });
    useJourneyStore.getState().resetWorkspace();

    expect(setSpy).not.toHaveBeenCalled();
    expect(getSpy).not.toHaveBeenCalled();
    expect(removeSpy).not.toHaveBeenCalled();
    expect(clearSpy).not.toHaveBeenCalled();
    expect(window.sessionStorage.length).toBe(0);
    expect(window.localStorage.length).toBe(0);
  });

  it('the module carries no storage-backed persistence and no middleware', () => {
    const source = readFileSync(join(__dirname, 'journey-store.ts'), 'utf8');
    expect(source).not.toContain(['session', 'Storage'].join(''));
    expect(source).not.toContain(['local', 'Storage'].join(''));
    expect(source).not.toContain('persist');
    expect(source).not.toContain('devtools');
    expect(source).not.toContain('middleware');
  });
});
