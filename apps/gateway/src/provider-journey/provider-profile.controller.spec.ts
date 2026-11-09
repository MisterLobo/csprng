import { INestApplication } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { AddressInfo } from 'node:net';
import { ProviderProfileController } from './provider-profile.controller';
import {
  FORWARD_DEADLINE_MS,
  PROVIDER_JOURNEY_BACKEND,
  ProviderJourneyService,
  type ProviderJourneyBackend,
  type ProviderJourneyCallContext,
} from './provider-journey.service';
import type { ProviderProfile } from './dto';

/**
 * Provider-profile forwarder specs (TKT-331j wave-2 transport).
 *
 * Exactly two cases (AC5 pins the count): GET and PUT forward the
 * ProviderProfile field set unchanged — no field added, none
 * dropped (avatar_url <-> Avatar is the one rename, applied at
 * Core). The bearer travels as call context; no tenant/provider id
 * is ever supplied by the gateway.
 */

const PROFILE: ProviderProfile = {
  display_name: 'Dr. Ada',
  bio: 'Math tutor',
  avatar_url: 'https://cdn.example/a.png',
  service_types: ['SAT Prep', 'Math'],
  timezone: 'America/New_York',
};

interface RecordedCall {
  method: string;
  payload: unknown;
  ctx: ProviderJourneyCallContext;
}

async function startApp(
  backend: ProviderJourneyBackend,
): Promise<{ app: INestApplication; baseUrl: string }> {
  const builder = Test.createTestingModule({
    controllers: [ProviderProfileController],
    providers: [
      ProviderJourneyService,
      { provide: PROVIDER_JOURNEY_BACKEND, useValue: backend },
    ],
  });
  const moduleRef = await builder.compile();
  const app = moduleRef.createNestApplication();
  app.setGlobalPrefix('api');
  await app.listen(0);
  const address = app.getHttpServer().address() as AddressInfo;
  return { app, baseUrl: `http://127.0.0.1:${address.port}` };
}

async function fetchJson(
  url: string,
  init?: RequestInit,
): Promise<{ status: number; body: Record<string, unknown> }> {
  const res = await fetch(url, init);
  const body = (await res.json()) as Record<string, unknown>;
  return { status: res.status, body };
}

describe('provider profile forwarder (TKT-331j)', () => {
  it('GET forwards the profile field set unchanged', async () => {
    const calls: RecordedCall[] = [];
    const backend: ProviderJourneyBackend = {
      invoke: <T>(
        method: string,
        payload: unknown,
        ctx: ProviderJourneyCallContext,
      ): Promise<T> => {
        calls.push({ method, payload, ctx });
        return Promise.resolve(PROFILE as unknown as T);
      },
    };
    const { app, baseUrl } = await startApp(backend);
    try {
      const { status, body } = await fetchJson(
        `${baseUrl}/api/v1/provider/profile`,
        { headers: { authorization: 'Bearer test-bearer' } },
      );
      expect(status).toBe(200);
      expect(body).toEqual(PROFILE);
      expect(Object.keys(body).sort()).toEqual(
        [
          'avatar_url',
          'bio',
          'display_name',
          'service_types',
          'timezone',
        ].sort(),
      );
      expect(calls).toHaveLength(1);
      expect(calls[0].method).toBe('GetProviderProfile');
      expect(calls[0].ctx.bearerToken).toBe('test-bearer');
      expect(calls[0].ctx.deadlineMs).toBe(FORWARD_DEADLINE_MS);
    } finally {
      await app.close();
    }
  });

  it('PUT forwards the profile field set unchanged', async () => {
    const calls: RecordedCall[] = [];
    const backend: ProviderJourneyBackend = {
      invoke: <T>(
        method: string,
        payload: unknown,
        ctx: ProviderJourneyCallContext,
      ): Promise<T> => {
        calls.push({ method, payload, ctx });
        return Promise.resolve(payload as unknown as T);
      },
    };
    const { app, baseUrl } = await startApp(backend);
    try {
      const { status, body } = await fetchJson(
        `${baseUrl}/api/v1/provider/profile`,
        {
          method: 'PUT',
          headers: {
            'Content-Type': 'application/json',
            authorization: 'Bearer test-bearer',
          },
          body: JSON.stringify(PROFILE),
        },
      );
      expect(status).toBe(200);
      expect(body).toEqual(PROFILE);
      expect(calls).toHaveLength(1);
      expect(calls[0].method).toBe('SaveProviderProfile');
      expect(calls[0].payload).toEqual(PROFILE);
      expect(calls[0].ctx.bearerToken).toBe('test-bearer');
    } finally {
      await app.close();
    }
  });
});
