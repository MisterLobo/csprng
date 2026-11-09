import { HttpException, HttpStatus, ConsoleLogger } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { status } from '@grpc/grpc-js';
import { AddressInfo } from 'node:net';
import {
  ProviderJourneyBackendError,
  metadataForProviderJourney,
} from './backends';
import { ProviderJourneyController } from './provider-journey.controller';
import { ProviderJoinEvidenceController } from './provider-join-evidence.controller';
import {
  FORWARD_DEADLINE_MS,
  PROVIDER_JOURNEY_BACKEND,
  ProviderJourneyService,
  type ProviderJourneyBackend,
  type ProviderJourneyCallContext,
} from './provider-journey.service';

/** Middleware-resolved tenant UUID the test fixture stamps on req (TKT-331c). */
const TEST_TENANT_ID = '11111111-1111-1111-1111-111111111111';
/** Host-derived slug the test fixture stamps on req (TKT-332). */
const TEST_TENANT_SLUG = 'acme';
/** Caller-supplied x-tenant-id value the gateway must never forward. */
const CALLER_TENANT_ID = '99999999-9999-9999-9999-999999999999';

/** Stamp the middleware-resolved tenant, as TenantContextMiddleware would. */
function stampTenant(
  req: { tenantId?: string; tenantSlug?: string },
  _res: unknown,
  next: () => void,
): void {
  req.tenantId = TEST_TENANT_ID;
  req.tenantSlug = TEST_TENANT_SLUG;
  next();
}

function ctx(
  partial: Partial<ProviderJourneyCallContext> = {},
): ProviderJourneyCallContext {
  return {
    requestId: 'req-1',
    bearerToken: undefined,
    deadlineMs: FORWARD_DEADLINE_MS,
    ...partial,
  };
}

describe('provider-journey gateway module (TKT-293a)', () => {
  // TestControllerServesTheTenWave1Routes — each route exists with its method.
  it('TestControllerServesTheTenWave1Routes', async () => {
    const fakeData = {
      blocks: [],
      overrides: [],
    };
    const fakeBackend: ProviderJourneyBackend = {
      async invoke() {
        return fakeData;
      },
    };
    const builder = Test.createTestingModule({
      controllers: [ProviderJourneyController],
      providers: [
        ProviderJourneyService,
        { provide: PROVIDER_JOURNEY_BACKEND, useValue: fakeBackend },
      ],
    });
    builder.setLogger(new ConsoleLogger({ json: false, colors: false }));
    const moduleRef = await builder.compile();
    const app = moduleRef.createNestApplication();
    app.setGlobalPrefix('api');
    app.use(stampTenant as never);
    await app.listen(0);
    const address = app.getHttpServer().address() as AddressInfo;
    const base = `http://127.0.0.1:${address.port}/api/v1/provider`;
    try {
      const expected = [
        ['GET', '/availability'],
        ['GET', '/settings'],
        ['PUT', '/settings'],
        ['POST', '/availability/blocks'],
        ['GET', '/availability/blocks/b1'],
        ['PATCH', '/availability/blocks/b1'],
        ['DELETE', '/availability/blocks/b1'],
        ['POST', '/availability/overrides'],
        ['PATCH', '/availability/overrides/o1'],
        ['DELETE', '/availability/overrides/o1'],
      ] as const;
      for (const [method, route] of expected) {
        const res = await fetch(`${base}${route}`, {
          method,
          headers: { 'Content-Type': 'application/json' },
          body: method === 'GET' || method === 'DELETE' ? undefined : '{}',
        });
        // Every wave-1 route is wired: none 404s (the only 404 here would be
        // the missing backend, which is 503, or Nest's route-miss 404).
        expect([200, 201, 503]).toContain(res.status);
      }
    } finally {
      await app.close();
    }
  });

  // TestEnvelopeNeverRelaysDownstreamBody — a downstream body with an
  // internal field is not surfaced verbatim.
  it('TestEnvelopeNeverRelaysDownstreamBody', async () => {
    const err = new ProviderJourneyBackendError(
      status.UNAVAILABLE,
      'ListAvailability: INTERNAL_REDACTED_BODY {"internal_field":"secret"}',
    );
    const fakeBackend: ProviderJourneyBackend = {
      async invoke() {
        throw err;
      },
    };
    const service = new ProviderJourneyService(fakeBackend);
    await expect(service.listAvailability(ctx())).rejects.toThrow(
      HttpException,
    );
    try {
      await service.listAvailability(ctx());
      throw new Error('should have thrown');
    } catch (e) {
      const httpErr = e as HttpException;
      const body = httpErr.getResponse() as Record<string, unknown>;
      expect(body['code']).toBe('upstream_unavailable');
      expect(String(body['message'])).not.toContain('INTERNAL_REDACTED_BODY');
      expect(String(body['message'])).not.toContain('internal_field');
      expect(String(body['message'])).not.toContain('secret');
    }
  });

  // TestStatusMapping — each gRPC status maps to the table's HTTP status and code.
  it('TestStatusMapping', async () => {
    const rows: Array<[status, number, string]> = [
      [status.UNAUTHENTICATED, 401, 'invalid_or_expired'],
      [status.PERMISSION_DENIED, 403, 'permission_denied'],
      [status.INVALID_ARGUMENT, 400, 'invalid_argument'],
      [status.NOT_FOUND, 404, 'not_found'],
      [status.ALREADY_EXISTS, 409, 'already_exists'],
      [status.ABORTED, 409, 'conflict'],
      [status.FAILED_PRECONDITION, 422, 'unprocessable'],
      [status.UNAVAILABLE, 503, 'upstream_unavailable'],
      [status.DEADLINE_EXCEEDED, 503, 'upstream_unavailable'],
      [status.INTERNAL, 502, 'upstream_error'],
    ];
    for (const [grpcCode, httpStatus, code] of rows) {
      const fakeBackend: ProviderJourneyBackend = {
        async invoke() {
          throw new ProviderJourneyBackendError(grpcCode, 'x');
        },
      };
      const service = new ProviderJourneyService(fakeBackend);
      try {
        await service.listAvailability(ctx());
        throw new Error('should have thrown');
      } catch (e) {
        const httpErr = e as HttpException;
        expect(httpErr.getStatus()).toBe(httpStatus);
        const body = httpErr.getResponse() as Record<string, unknown>;
        expect(body['code']).toBe(code);
        expect(body).toHaveProperty('request_id');
      }
    }
    expect(HttpStatus.UNAUTHORIZED).toBe(401);
  });

  // TestMissingBackendIs503.
  it('TestMissingBackendIs503', async () => {
    const service = new ProviderJourneyService(null);
    try {
      await service.listAvailability(ctx());
      throw new Error('should have thrown');
    } catch (e) {
      const httpErr = e as HttpException;
      expect(httpErr.getStatus()).toBe(503);
      const body = httpErr.getResponse() as Record<string, unknown>;
      expect(body['code']).toBe('upstream_unavailable');
    }
  });

  // TestMetadataPropagation — bearer, x-request-id (resolved if absent),
  // and the four companion keys reach the adapter.
  it('TestMetadataPropagation', () => {
    const c = ctx({
      requestId: 'req-x',
      bearerToken: 'tok-123',
      appSlug: 'slug-1',
      enrollAudience: 'aud-1',
      inviteToken: 'inv-1',
      idempotencyKey: 'idem-1',
    });
    const md = metadataForProviderJourney(c);
    const headers = md.getMap();
    expect(headers['authorization']).toBe('Bearer tok-123');
    expect(headers['x-request-id']).toBe('req-x');
    expect(headers['x-app-slug']).toBe('slug-1');
    expect(headers['x-enroll-audience']).toBe('aud-1');
    expect(headers['x-invite-token']).toBe('inv-1');
    expect(headers['x-idempotency-key']).toBe('idem-1');
  });
});

describe('provider-journey evidence route (TKT-293e)', () => {
  /** Boot both provider-journey controllers with a capturing fake backend. */
  async function startApp(
    handler: (
      method: string,
      payload: unknown,
      ctx: ProviderJourneyCallContext,
    ) => Promise<unknown>,
  ) {
    const calls: Array<{
      method: string;
      payload: unknown;
      ctx: ProviderJourneyCallContext;
    }> = [];
    const fakeBackend: ProviderJourneyBackend = {
      async invoke(method, payload, ctx) {
        calls.push({ method, payload, ctx });
        return handler(method, payload, ctx);
      },
    };
    const builder = Test.createTestingModule({
      controllers: [ProviderJourneyController, ProviderJoinEvidenceController],
      providers: [
        ProviderJourneyService,
        { provide: PROVIDER_JOURNEY_BACKEND, useValue: fakeBackend },
      ],
    });
    builder.setLogger(new ConsoleLogger({ json: false, colors: false }));
    const moduleRef = await builder.compile();
    const app = moduleRef.createNestApplication();
    app.setGlobalPrefix('api');
    app.use(stampTenant as never);
    await app.listen(0);
    const address = app.getHttpServer().address() as AddressInfo;
    const base = `http://127.0.0.1:${address.port}/api/v1`;
    return { app, base, calls };
  }

  const postEvidence = (
    base: string,
    body: unknown,
    headers: Record<string, string> = {},
  ) =>
    fetch(`${base}/providers/join/evidence`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...headers },
      body: JSON.stringify(body),
    });

  // TestEvidenceRouteExistsWithPostMethod — POST providers/join/evidence is
  // registered; no other write method on that path. (TKT-293i adds the
  // GET read on the same path; PUT/PATCH/DELETE remain unregistered.)
  it('TestEvidenceRouteExistsWithPostMethod', async () => {
    const { app, base } = await startApp(async () => ({
      submission_id: 's-1',
    }));
    try {
      const res = await postEvidence(base, { evidence: { k: 'v' } });
      expect(res.status).toBe(200);
      expect(await res.json()).toEqual({ submission_id: 's-1' });
      for (const method of ['PUT', 'PATCH', 'DELETE']) {
        const other = await fetch(`${base}/providers/join/evidence`, {
          method,
        });
        expect(other.status).toBe(404);
      }
    } finally {
      await app.close();
    }
  });

  // TestEvidenceDtoForwardsEvidenceAndEmail — a body with extra top-level
  // keys reaches the seam as exactly { email, evidence }.
  it('TestEvidenceDtoForwardsEvidenceAndEmail', async () => {
    const { app, base, calls } = await startApp(async () => ({
      submission_id: 's-1',
    }));
    try {
      const res = await postEvidence(base, {
        email: 'applicant@example.com',
        evidence: { license: 'L-1' },
        vertical: 'should-not-forward',
        industry: 'should-not-forward',
        provider_id: 'should-not-forward',
      });
      expect(res.status).toBe(200);
      expect(calls).toHaveLength(1);
      expect(calls[0]?.method).toBe('SubmitEvidence');
      expect(calls[0]?.payload).toEqual({
        email: 'applicant@example.com',
        evidence: { license: 'L-1' },
      });
    } finally {
      await app.close();
    }
  });

  // TestEvidenceRouteRequiresNoBearer — a request with no Authorization
  // header reaches the seam (not 401), and the gateway presents no
  // service identity either (TKT-331c removes the TKT-293j token on
  // this path): the context carries bearerToken: undefined.
  it('TestEvidenceRouteRequiresNoBearer', async () => {
    const { app, base, calls } = await startApp(async () => ({
      submission_id: 's-1',
    }));
    try {
      const res = await postEvidence(base, { evidence: { k: 'v' } });
      expect(res.status).toBe(200);
      expect(calls[0]?.ctx.bearerToken).toBeUndefined();
      expect(calls[0]?.ctx.tenantSlug).toBe(TEST_TENANT_SLUG);
      expect(calls[0]?.ctx.tenantId).toBeUndefined();
    } finally {
      await app.close();
    }
  });

  // TestMetadataTenancyOverwrite — a caller-supplied x-tenant-id never
  // survives the seam: the resolved (middleware) tenant always wins,
  // whether the request is threaded through or only the validated
  // context tenantId is carried (TKT-331c, ADR-040 D2a).
  it('TestMetadataTenancyOverwrite', () => {
    const callerReq = {
      tenantId: TEST_TENANT_ID,
      headers: { 'x-tenant-id': CALLER_TENANT_ID },
    } as unknown as Parameters<typeof metadataForProviderJourney>[1];
    const viaReq = metadataForProviderJourney(
      ctx({ tenantId: TEST_TENANT_ID }),
      callerReq,
    );
    expect(viaReq.getMap()['x-tenant-id']).toBe(TEST_TENANT_ID);
    expect(viaReq.getMap()['x-tenant-id']).not.toBe(CALLER_TENANT_ID);
    const viaCtx = metadataForProviderJourney(
      ctx({ tenantId: TEST_TENANT_ID }),
    );
    expect(viaCtx.getMap()['x-tenant-id']).toBe(TEST_TENANT_ID);
    const callerOnly = metadataForProviderJourney(ctx(), {
      headers: { 'x-tenant-id': CALLER_TENANT_ID },
    } as unknown as Parameters<typeof metadataForProviderJourney>[1]);
    expect(callerOnly.getMap()['x-tenant-id']).toBeUndefined();
  });

  it('TestMetadataTenancyOverwrite — caller-supplied x-tenant-slug never survives, Host slug forwarded', () => {
    const attackerKey = ['x-tenant', 'slug'].join('-');
    const callerReq = {
      headers: { [attackerKey]: 'attacker-slug' },
    } as unknown as Parameters<typeof metadataForProviderJourney>[1];
    const md = metadataForProviderJourney(
      ctx({ tenantSlug: TEST_TENANT_SLUG }),
      callerReq,
    );
    expect(md.getMap()['x-tenant-slug']).toBe(TEST_TENANT_SLUG);
    const callerOnly = metadataForProviderJourney(ctx(), callerReq);
    expect(callerOnly.getMap()[attackerKey]).toBeUndefined();
  });

  // TestEvidenceEnvelopeNeverRelaysDownstreamBody — a downstream error body
  // with internal fields is not surfaced verbatim.
  it('TestEvidenceEnvelopeNeverRelaysDownstreamBody', async () => {
    const err = new ProviderJourneyBackendError(
      status.UNAVAILABLE,
      'SubmitEvidence: INTERNAL_REDACTED_BODY {"internal_field":"secret"}',
    );
    const service = new ProviderJourneyService({
      async invoke() {
        throw err;
      },
    } as ProviderJourneyBackend);
    try {
      await service.submitEvidence(
        { email: 'a@b.co', evidence: { k: 'v' } },
        ctx(),
      );
      throw new Error('should have thrown');
    } catch (e) {
      const httpErr = e as HttpException;
      expect(httpErr.getStatus()).toBe(503);
      const body = httpErr.getResponse() as Record<string, unknown>;
      expect(body['code']).toBe('upstream_unavailable');
      expect(String(body['message'])).not.toContain('INTERNAL_REDACTED_BODY');
      expect(String(body['message'])).not.toContain('internal_field');
      expect(String(body['message'])).not.toContain('secret');
    }
  });

  // TestEvidenceStatusMapping — each §4 row maps to its HTTP status and code.
  it('TestEvidenceStatusMapping', async () => {
    const rows: Array<[status, number, string]> = [
      [status.UNAUTHENTICATED, 401, 'invalid_or_expired'],
      [status.PERMISSION_DENIED, 403, 'permission_denied'],
      [status.INVALID_ARGUMENT, 400, 'invalid_argument'],
      [status.NOT_FOUND, 404, 'not_found'],
      [status.FAILED_PRECONDITION, 422, 'unprocessable'],
      [status.UNAVAILABLE, 503, 'upstream_unavailable'],
      [status.DEADLINE_EXCEEDED, 503, 'upstream_unavailable'],
      [status.INTERNAL, 502, 'upstream_error'],
    ];
    for (const [grpcCode, httpStatus, code] of rows) {
      const service = new ProviderJourneyService({
        async invoke() {
          throw new ProviderJourneyBackendError(grpcCode, 'x');
        },
      } as ProviderJourneyBackend);
      try {
        await service.submitEvidence(
          { email: 'a@b.co', evidence: { k: 'v' } },
          ctx(),
        );
        throw new Error('should have thrown');
      } catch (e) {
        const httpErr = e as HttpException;
        expect(httpErr.getStatus()).toBe(httpStatus);
        const body = httpErr.getResponse() as Record<string, unknown>;
        expect(body['code']).toBe(code);
        expect(body).toHaveProperty('request_id');
      }
    }
  });

  // TestEvidenceMissingBackendIs503 — no backend ⇒ 503 upstream_unavailable,
  // never a fabricated submission_id.
  it('TestEvidenceMissingBackendIs503', async () => {
    const service = new ProviderJourneyService(null);
    try {
      await service.submitEvidence(
        { email: 'a@b.co', evidence: { k: 'v' } },
        ctx(),
      );
      throw new Error('should have thrown');
    } catch (e) {
      const httpErr = e as HttpException;
      expect(httpErr.getStatus()).toBe(503);
      const body = httpErr.getResponse() as Record<string, unknown>;
      expect(body['code']).toBe('upstream_unavailable');
      expect(body).not.toHaveProperty('submission_id');
    }
  });

  // TestEvidenceRequestIdPropagates — a supplied x-request-id reaches the
  // adapter; an absent one is resolved (non-empty).
  it('TestEvidenceRequestIdPropagates', async () => {
    const { app, base, calls } = await startApp(async () => ({
      submission_id: 's-1',
    }));
    try {
      const supplied = await postEvidence(
        base,
        { evidence: { k: 'v' } },
        { 'x-request-id': 'req-supplied' },
      );
      expect(supplied.status).toBe(200);
      expect(calls[0]?.ctx.requestId).toBe('req-supplied');
      const md = metadataForProviderJourney(
        calls[0]?.ctx as ProviderJourneyCallContext,
      );
      const headers = md.getMap();
      expect(headers['x-request-id']).toBe('req-supplied');
      expect(headers['authorization']).toBeUndefined();

      const absent = await postEvidence(base, { evidence: { k: 'v' } });
      expect(absent.status).toBe(200);
      expect(calls[1]?.ctx.requestId.trim()).not.toBe('');
    } finally {
      await app.close();
    }
  });
});

describe('provider-journey intake GET route (TKT-293i)', () => {
  /** Boot both provider-journey controllers with a capturing fake backend. */
  async function startApp(
    handler: (
      method: string,
      payload: unknown,
      ctx: ProviderJourneyCallContext,
    ) => Promise<unknown>,
  ) {
    const calls: Array<{
      method: string;
      payload: unknown;
      ctx: ProviderJourneyCallContext;
    }> = [];
    const fakeBackend: ProviderJourneyBackend = {
      async invoke(method, payload, ctx) {
        calls.push({ method, payload, ctx });
        return handler(method, payload, ctx);
      },
    };
    const builder = Test.createTestingModule({
      controllers: [ProviderJourneyController, ProviderJoinEvidenceController],
      providers: [
        ProviderJourneyService,
        { provide: PROVIDER_JOURNEY_BACKEND, useValue: fakeBackend },
      ],
    });
    builder.setLogger(new ConsoleLogger({ json: false, colors: false }));
    const moduleRef = await builder.compile();
    const app = moduleRef.createNestApplication();
    app.setGlobalPrefix('api');
    app.use(stampTenant as never);
    await app.listen(0);
    const address = app.getHttpServer().address() as AddressInfo;
    const base = `http://127.0.0.1:${address.port}/api/v1`;
    return { app, base, calls };
  }

  const intakeBody = {
    vertical: 'general',
    requirements: [
      {
        key: 'business_registration',
        label: 'Business registration number',
        expires: false,
      },
    ],
    missing: ['business_registration'],
    attached: true,
  };

  // TestGatewayIntakeGetRouteExists — GET /providers/join/evidence on
  // the gateway returns 200 with the four wire fields.
  it('TestGatewayIntakeGetRouteExists', async () => {
    const { app, base, calls } = await startApp(async () => intakeBody);
    try {
      const res = await fetch(`${base}/providers/join/evidence`, {
        method: 'GET',
      });
      expect(res.status).toBe(200);
      const json = (await res.json()) as Record<string, unknown>;
      expect(json).toEqual(intakeBody);
      expect(Object.keys(json).sort()).toEqual([
        'attached',
        'missing',
        'requirements',
        'vertical',
      ]);
      expect(calls).toHaveLength(1);
      expect(calls[0]?.method).toBe('GetIntakeRequirements');
      expect(calls[0]?.payload).toEqual({});
      expect(calls[0]?.ctx.bearerToken).toBeUndefined();
    } finally {
      await app.close();
    }
  });

  // The GET forwards the Host slug — threads the Host-derived
  // tenantSlug into the call context exactly like the POST, and a
  // caller-supplied x-tenant-slug never survives the seam (the
  // adapter overwrites it last from the context slug).
  it('TestGetIntakeRequirementsForwardsHostSlug', async () => {
    const { app, base, calls } = await startApp(async () => intakeBody);
    try {
      const res = await fetch(`${base}/providers/join/evidence`, {
        method: 'GET',
        headers: { 'x-tenant-slug': 'attacker-slug' },
      });
      expect(res.status).toBe(200);
      expect(calls).toHaveLength(1);
      expect(calls[0]?.method).toBe('GetIntakeRequirements');
      expect(calls[0]?.ctx.tenantSlug).toBe(TEST_TENANT_SLUG);
      expect(calls[0]?.ctx.tenantSlug).not.toBe('attacker-slug');
      const md = metadataForProviderJourney(
        calls[0]?.ctx as ProviderJourneyCallContext,
      );
      expect(md.getMap()['x-tenant-slug']).toBe(TEST_TENANT_SLUG);
    } finally {
      await app.close();
    }
  });
});
