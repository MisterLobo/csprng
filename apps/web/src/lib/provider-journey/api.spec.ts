/**
 * Provider-journey client spec (TKT-293c).
 *
 * Offline only: the global `fetch` is stubbed, so the proxy is never
 * reached. What is asserted is the client's transport contract: the
 * same-origin proxy base (not `/api/v1`), a per-call `x-request-id`
 * header, the five `NOT_YET_SERVED` deferral markers, and the 17-contract
 * count.
 */
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { baseUrl, providerApi, submitIntakeEvidence } from './api';

const apiSource = readFileSync(join(__dirname, 'api.ts'), 'utf8');

interface CapturedCall {
  url: string;
  method: string;
  headers: Record<string, string>;
  body: string | undefined;
}

const capturedCalls: CapturedCall[] = [];

const mockFetch = jest.fn(
  async (input: RequestInfo | URL, init?: RequestInit) => {
    capturedCalls.push({
      url: String(input),
      method: init?.method ?? 'GET',
      headers: { ...((init?.headers ?? {}) as Record<string, string>) },
      body: typeof init?.body === 'string' ? init.body : undefined,
    });
    return {
      ok: true as const,
      status: 200,
      json: async () => ({}) as Record<string, unknown>,
    } as unknown as Response;
  },
);

const originalFetch = global.fetch;

beforeEach(() => {
  capturedCalls.length = 0;
  mockFetch.mockReset();
  mockFetch.mockImplementation(
    async (input: RequestInfo | URL, init?: RequestInit) => {
      capturedCalls.push({
        url: String(input),
        method: init?.method ?? 'GET',
        headers: { ...((init?.headers ?? {}) as Record<string, string>) },
        body: typeof init?.body === 'string' ? init.body : undefined,
      });
      return {
        ok: true as const,
        status: 200,
        json: async () => ({}) as Record<string, unknown>,
      } as unknown as Response;
    },
  );
  global.fetch = mockFetch as unknown as typeof fetch;
  delete process.env['NEXT_PUBLIC_GATEWAY_URL'];
});

afterAll(() => {
  global.fetch = originalFetch;
});

describe('provider-journey client (TKT-293c)', () => {
  it('TestClientUsesSameOriginProxy — the base URL is the proxy, not /api/v1', async () => {
    expect(baseUrl()).toBe('/api/provider-journey');

    await providerApi.getSettings();

    expect(capturedCalls).toHaveLength(1);
    expect(capturedCalls[0].url).toBe(
      '/api/provider-journey/provider/settings',
    );
    expect(capturedCalls[0].url).not.toContain('/api/v1');
  });

  it('TestClientSendsRequestId — a per-call x-request-id header is sent', async () => {
    await providerApi.getSettings();
    await providerApi.listAvailability();

    expect(capturedCalls).toHaveLength(2);
    const first = capturedCalls[0].headers['x-request-id'];
    const second = capturedCalls[1].headers['x-request-id'];
    expect(typeof first).toBe('string');
    expect(first.length).toBeGreaterThan(0);
    expect(typeof second).toBe('string');
    expect(second.length).toBeGreaterThan(0);
    expect(second).not.toBe(first);
  });

  it('TestProfileCallsSendBearer — getProfile/saveProfile attach Authorization: Bearer', async () => {
    const profile = {
      display_name: 'Maya',
      bio: 'Hello bio',
      avatar_url: '',
      service_types: [],
      timezone: 'America/Los_Angeles',
    };

    await providerApi.getProfile('core-jwt-1');
    await providerApi.saveProfile(profile, 'core-jwt-1');

    expect(capturedCalls).toHaveLength(2);
    expect(capturedCalls[0].url).toBe('/api/provider-journey/provider/profile');
    expect(capturedCalls[0].method).toBe('GET');
    expect(capturedCalls[0].headers['Authorization']).toBe('Bearer core-jwt-1');
    expect(capturedCalls[1].url).toBe('/api/provider-journey/provider/profile');
    expect(capturedCalls[1].method).toBe('PUT');
    expect(capturedCalls[1].headers['Authorization']).toBe('Bearer core-jwt-1');
    expect(capturedCalls[1].body).toBe(JSON.stringify(profile));
  });

  it('TestAvailabilityCallsSendBearer — list + block/override CRUD attach Authorization: ***', async () => {
    const block = {
      name: 'Mon AM',
      day_of_week: 0,
      start_local: '09:00',
      end_local: '17:00',
      timezone: 'America/New_York',
      buffer_minutes: 0,
      is_active: true,
    };
    const override = {
      start_date: '2026-11-01',
      end_date: '2026-11-02',
      timezone: 'America/New_York',
      is_blocking: true,
    };

    await providerApi.listAvailability('core-jwt-1');
    await providerApi.createBlock(block, 'core-jwt-1', 'idem-1');
    await providerApi.updateBlock('b1', block, 'core-jwt-1', 'idem-2');
    await providerApi.deleteBlock('b1', 'core-jwt-1', 'idem-3');
    await providerApi.createOverride(override, 'core-jwt-1', 'idem-4');
    await providerApi.updateOverride('o1', override, 'core-jwt-1', 'idem-5');
    await providerApi.deleteOverride('o1', 'core-jwt-1', 'idem-6');

    expect(capturedCalls).toHaveLength(7);
    for (const call of capturedCalls) {
      expect(call.headers['Authorization']).toBe('Bearer core-jwt-1');
    }
    expect(capturedCalls[0].url).toBe(
      '/api/provider-journey/provider/availability',
    );
    expect(capturedCalls[0].method).toBe('GET');
    expect(capturedCalls[1].method).toBe('POST');
    expect(capturedCalls[2].method).toBe('PATCH');
    expect(capturedCalls[3].method).toBe('DELETE');
    expect(capturedCalls[4].method).toBe('POST');
    expect(capturedCalls[5].method).toBe('PATCH');
    expect(capturedCalls[6].method).toBe('DELETE');
    // Idempotency keys survive the bearer insertion (not swallowed by it).
    expect(capturedCalls[1].headers['Idempotency-Key']).toBe('idem-1');
    expect(capturedCalls[4].headers['Idempotency-Key']).toBe('idem-4');
  });

  it('TestAcceptInviteSendsBearer — acceptInvite attaches Authorization: ***', async () => {
    await providerApi.acceptInvite('tok-1', 'cmVjb3Jk', 'core-jwt-1');

    expect(capturedCalls).toHaveLength(1);
    expect(capturedCalls[0].url).toBe(
      '/api/provider-journey/invitations/tok-1/accept',
    );
    expect(capturedCalls[0].method).toBe('POST');
    expect(capturedCalls[0].headers['Authorization']).toBe('Bearer core-jwt-1');
    expect(capturedCalls[0].body).toBe(JSON.stringify({ record: 'cmVjb3Jk' }));
  });

  it('TestFiveDeferredContractsAreServed — zero NOT_YET_SERVED markers, the five wave-2 methods present with no marker in context', () => {
    const markers = apiSource
      .split('\n')
      .filter((line) => /NOT_YET_SERVED/.test(line));
    expect(markers.length).toBe(0);
    const lines = apiSource.split('\n');
    for (const method of [
      'getInviteContext',
      'acceptInvite',
      'declineInvite',
      'getProfile',
      'saveProfile',
      'fetchIntakeRequirements',
      'submitIntakeEvidence',
    ]) {
      expect(apiSource).toContain(method);
      const idx = lines.findIndex((line) => line.includes(method));
      expect(idx).toBeGreaterThanOrEqual(0);
      const context = lines.slice(Math.max(0, idx - 3), idx + 1).join('\n');
      expect(context).not.toContain('NOT_YET_SERVED');
    }
  });

  it('TestClientHasSeventeenContracts — the call-site count is 17', () => {
    const callSites = apiSource
      .split('\n')
      .filter((line) => /return (await )?request/.test(line));
    expect(callSites.length).toBe(17);
  });

  it('TestClientSubmitIntakeEvidenceSendsEmailAndEvidence — submitIntakeEvidence posts {email, evidence} only, no vertical/industry/triple keys', async () => {
    const evidence = { license: 'LIC-1' };
    const email = 'applicant@example.com';
    await submitIntakeEvidence({ email, evidence });

    expect(capturedCalls).toHaveLength(1);
    expect(capturedCalls[0].url).toBe(
      '/api/provider-journey/providers/join/evidence',
    );
    expect(capturedCalls[0].method).toBe('POST');
    expect(capturedCalls[0].body).toBe(JSON.stringify({ email, evidence }));
    const parsed = JSON.parse(capturedCalls[0].body ?? '{}') as Record<
      string,
      unknown
    >;
    expect(Object.keys(parsed)).toEqual(['email', 'evidence']);
    for (const forbidden of [
      'licenseNumber',
      'certificationBody',
      'expiryDate',
      'vertical',
      'industry',
    ]) {
      expect(capturedCalls[0].body).not.toContain(forbidden);
    }
  });

  it('TestIntakeMarkerRemovedOthersKept — wave-2 markers removed, intake Served assertions kept', () => {
    const markers = apiSource
      .split('\n')
      .filter((line) => /NOT_YET_SERVED/.test(line));
    expect(markers.length).toBe(0);

    const lines = apiSource.split('\n');
    const fetchIdx = lines.findIndex((line) =>
      /export async function fetchIntakeRequirements/.test(line),
    );
    const submitIdx = lines.findIndex((line) =>
      /export async function submitIntakeEvidence/.test(line),
    );
    expect(fetchIdx).toBeGreaterThanOrEqual(0);
    expect(submitIdx).toBeGreaterThanOrEqual(0);
    const fetchContext = lines
      .slice(Math.max(0, fetchIdx - 3), fetchIdx + 1)
      .join('\n');
    const submitContext = lines
      .slice(Math.max(0, submitIdx - 3), submitIdx + 1)
      .join('\n');
    expect(fetchContext).not.toContain('NOT_YET_SERVED');
    expect(fetchContext).toContain('Served — TKT-293i');
    expect(submitContext).not.toContain('NOT_YET_SERVED');
    // The five wave-2 methods are served (no marker in context).
    for (const method of [
      'getInviteContext',
      'acceptInvite',
      'declineInvite',
      'getProfile',
      'saveProfile',
    ]) {
      const idx = lines.findIndex((line) => line.includes(method));
      expect(idx).toBeGreaterThanOrEqual(0);
      const context = lines.slice(Math.max(0, idx - 3), idx + 1).join('\n');
      expect(context).not.toContain('NOT_YET_SERVED');
    }
  });
});
