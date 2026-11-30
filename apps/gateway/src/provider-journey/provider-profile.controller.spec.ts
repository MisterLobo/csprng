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
 * Provider-profile forwarder specs (TKT-331j wave-2 transport; extended
 * by TKT-293k for the session price).
 *
 * GET and PUT forward the ProviderProfile field set unchanged — no field
 * added, none dropped (avatar_url <-> Avatar is the one rename, applied
 * at Core). The bearer travels as call context; no tenant/provider id is
 * ever supplied by the gateway. TKT-293k SUPERSEDES TKT-331j AC5's
 * "exactly two cases" count pin: additional cases below cover the
 * session-price translation and gateway-side integer/range refusal
 * (TKT-331j is done; its ticked evidence stands at its landing SHA).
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

  // ---- TKT-293k: session-price wire contract (AC9) ----

  it('GET returns the stored minor value and null for unset', async () => {
    const priced = { ...PROFILE, session_price_minor: 12345 };
    const backend: ProviderJourneyBackend = {
      invoke: <T>(): Promise<T> => Promise.resolve(priced as unknown as T),
    };
    const { app, baseUrl } = await startApp(backend);
    try {
      const { status, body } = await fetchJson(
        `${baseUrl}/api/v1/provider/profile`,
        { headers: { authorization: 'Bearer test-bearer' } },
      );
      expect(status).toBe(200);
      expect(body.session_price_minor).toBe(12345);

      const unsetBackend: ProviderJourneyBackend = {
        invoke: <T>(): Promise<T> =>
          Promise.resolve({
            ...PROFILE,
            session_price_minor: null,
          } as unknown as T),
      };
      const unsetApp = await startApp(unsetBackend);
      try {
        const unset = await fetchJson(
          `${unsetApp.baseUrl}/api/v1/provider/profile`,
          { headers: { authorization: 'Bearer test-bearer' } },
        );
        expect(unset.status).toBe(200);
        expect(unset.body.session_price_minor).toBeNull();
      } finally {
        await unsetApp.app.close();
      }
    } finally {
      await app.close();
    }
  });

  it('PUT forwards a present price field-for-field and no id', async () => {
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
          body: JSON.stringify({ ...PROFILE, session_price_minor: 12345 }),
        },
      );
      expect(status).toBe(200);
      expect(body.session_price_minor).toBe(12345);
      expect(calls).toHaveLength(1);
      expect(calls[0].method).toBe('SaveProviderProfile');
      expect(calls[0].payload).toEqual({
        ...PROFILE,
        session_price_minor: 12345,
      });
      expect(calls[0].payload).not.toHaveProperty('provider_id');
      expect(calls[0].payload).not.toHaveProperty('tenant_id');
    } finally {
      await app.close();
    }
  });

  it('PUT translates a null price to the clear flag with no price key', async () => {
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
      const { status } = await fetchJson(`${baseUrl}/api/v1/provider/profile`, {
        method: 'PUT',
        headers: {
          'Content-Type': 'application/json',
          authorization: 'Bearer test-bearer',
        },
        body: JSON.stringify({ ...PROFILE, session_price_minor: null }),
      });
      expect(status).toBe(200);
      expect(calls).toHaveLength(1);
      const payload = calls[0].payload as Record<string, unknown>;
      expect(payload['unset_session_price']).toBe(true);
      expect(payload).not.toHaveProperty('session_price_minor');
    } finally {
      await app.close();
    }
  });

  it.each([
    ['overflow 2^32', 4294967296],
    ['above int32 max', 2147483648],
    ['non-integer float', 123.5],
    ['string-typed price', '123'],
    ['negative price', -1],
  ])('PUT refuses %s with 400 and NO upstream call', async (_label, bad) => {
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
          body: JSON.stringify({ ...PROFILE, session_price_minor: bad }),
        },
      );
      expect(status).toBe(400);
      expect(body.code).toBe('invalid_argument');
      expect(typeof body.message).toBe('string');
      expect(typeof body.request_id).toBe('string');
      expect(calls).toHaveLength(0);
    } finally {
      await app.close();
    }
  });
});
