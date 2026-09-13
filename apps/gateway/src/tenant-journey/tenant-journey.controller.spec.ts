import { INestApplication } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { AddressInfo } from 'net';
import { createServer } from 'node:net';
import {
  validateCreateInvitation,
  validateCreateTenant,
  validatePatchTenant,
  validateSlugParam,
} from './dto';
import { extractBearerToken as extractBearer } from './jwt-hook';
import { TenantJourneyController } from './tenant-journey.controller';
import {
  TENANT_JOURNEY_BACKEND,
  TenantJourneyService,
  type TenantJourneyBackend,
} from './tenant-journey.service';
import { TenantJourneyModule } from './tenant-journey.module';

/**
 * Tenant-journey gateway slice tests (TKT-049).
 *
 * Two harnesses:
 * - `baseUrl` (real `TenantJourneyModule` with the registered grpc adapter
 *   dialling a closed endpoint, Slice C): asserts the frozen routes exist,
 *   boundary validation returns the frozen 4xx envelopes, and every forward
 *   against an unreachable backend fails 503 `upstream_unavailable` — never
 *   silent mock success. The closed endpoint keeps the fail-closed pin
 *   deterministic (no ambient `localhost:50051` dependence).
 * - `stubUrl` (controller + stub `TenantJourneyBackend`): asserts the frozen
 *   success semantics (POST create/invite → 201, POST complete/retry → 202,
 *   reads → 200) once a backend is provided.
 */

const VALID_TENANT = {
  name: 'Acme',
  slug: 'acme',
  admin_email: 'admin@acme.example',
};

async function startApp(
  withBackend: TenantJourneyBackend | null,
): Promise<{ app: INestApplication; baseUrl: string }> {
  const builder = Test.createTestingModule(
    withBackend
      ? {
          controllers: [TenantJourneyController],
          providers: [
            TenantJourneyService,
            { provide: TENANT_JOURNEY_BACKEND, useValue: withBackend },
          ],
        }
      : { imports: [TenantJourneyModule] },
  );
  const moduleRef = await builder.compile();
  const app = moduleRef.createNestApplication();
  // Mirror main.ts: journey routes live under the global `api` prefix.
  app.setGlobalPrefix('api', { exclude: ['healthz', 'readyz', 'metrics'] });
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

function postJson(
  url: string,
  payload: unknown,
  headers: Record<string, string> = {},
) {
  return fetchJson(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...headers },
    body: JSON.stringify(payload),
  });
}

/** Reserve an ephemeral port, then release it — the result is closed. */
async function closedEndpoint(): Promise<string> {
  const sentinel = createServer();
  const port = await new Promise<number>((resolve) => {
    sentinel.listen(0, '127.0.0.1', () =>
      resolve((sentinel.address() as AddressInfo).port),
    );
  });
  await new Promise<void>((resolve) => sentinel.close(() => resolve()));
  return `127.0.0.1:${port}`;
}

describe('TenantJourney gateway slice', () => {
  let app: INestApplication;
  let baseUrl: string;
  let stubApp: INestApplication;
  let stubUrl: string;

  const stubBackend: TenantJourneyBackend = {
    invoke: <T>(method: string, payload: unknown): Promise<T> =>
      Promise.resolve({ method, payload } as unknown as T),
  };

  beforeAll(async () => {
    // Slice C: the real module now registers the grpc adapter, so boot it
    // against a closed endpoint — forwards fail closed 503 deterministically
    // however the ambient network looks.
    const prev = process.env.TENANT_JOURNEY_GRPC_URL;
    process.env.TENANT_JOURNEY_GRPC_URL = await closedEndpoint();
    try {
      ({ app, baseUrl } = await startApp(null));
    } finally {
      if (prev === undefined) {
        delete process.env.TENANT_JOURNEY_GRPC_URL;
      } else {
        process.env.TENANT_JOURNEY_GRPC_URL = prev;
      }
    }
    const started = await startApp(stubBackend);
    stubApp = started.app;
    stubUrl = started.baseUrl;
  });

  afterAll(async () => {
    await app.close();
    await stubApp.close();
  });

  describe('boundary validation (unreachable backend)', () => {
    it('GET /api/v1/slugs/:slug/available rejects a bad slug with 400 invalid_slug', async () => {
      const { status, body } = await fetchJson(
        `${baseUrl}/api/v1/slugs/INVALID_SLUG/available`,
      );
      expect(status).toBe(400);
      expect(body['code']).toBe('invalid_slug');
      expect(typeof body['request_id']).toBe('string');
    });

    it('POST /api/v1/tenants rejects an invalid slug with 400 invalid_slug', async () => {
      const { status, body } = await postJson(`${baseUrl}/api/v1/tenants`, {
        ...VALID_TENANT,
        slug: '1-bad',
      });
      expect(status).toBe(400);
      expect(body['code']).toBe('invalid_slug');
    });

    it('POST /api/v1/tenants rejects a bad admin_email with 400 validation_failed', async () => {
      const { status, body } = await postJson(`${baseUrl}/api/v1/tenants`, {
        ...VALID_TENANT,
        admin_email: 'not-an-email',
      });
      expect(status).toBe(400);
      expect(body['code']).toBe('validation_failed');
    });

    it('PATCH rejects a slug change with 409 slug_locked (subdomain lock)', async () => {
      const res = await fetch(`${baseUrl}/api/v1/tenants/acme`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ slug: 'new-slug' }),
      });
      expect(res.status).toBe(409);
      const body = (await res.json()) as Record<string, unknown>;
      expect(body['code']).toBe('slug_locked');
    });

    it('PATCH rejects an unknown plan with 422 validation_failed', async () => {
      const res = await fetch(`${baseUrl}/api/v1/tenants/acme`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ plan: 'Gold' }),
      });
      expect(res.status).toBe(422);
      const body = (await res.json()) as Record<string, unknown>;
      expect(body['code']).toBe('validation_failed');
    });

    it('POST invitations rejects b1.platform_admin with 400 invalid_role', async () => {
      const { status, body } = await postJson(
        `${baseUrl}/api/v1/tenants/acme/invitations`,
        { email: 'dev@acme.example', role: 'b1.platform_admin' },
      );
      expect(status).toBe(400);
      expect(body['code']).toBe('invalid_role');
    });

    it('POST invitations rejects a bad email with 422 validation_failed', async () => {
      const { status, body } = await postJson(
        `${baseUrl}/api/v1/tenants/acme/invitations`,
        { email: 'nope', role: 'c.provider' },
      );
      expect(status).toBe(422);
      expect(body['code']).toBe('validation_failed');
    });

    it('echoes the caller x-request-id into the error envelope', async () => {
      const { body } = await fetchJson(
        `${baseUrl}/api/v1/slugs/BAD/available`,
        { headers: { 'x-request-id': 'req-123' } },
      );
      expect(body['request_id']).toBe('req-123');
    });
  });

  describe('no silent mock success (unreachable backend)', () => {
    it('GET slug availability fails 503 upstream_unavailable, not a fabricated body', async () => {
      const { status, body } = await fetchJson(
        `${baseUrl}/api/v1/slugs/acme/available`,
      );
      expect(status).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });

    it('POST tenants (valid body) fails 503 upstream_unavailable', async () => {
      const { status, body } = await postJson(
        `${baseUrl}/api/v1/tenants`,
        VALID_TENANT,
      );
      expect(status).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });

    it('POST complete fails 503 upstream_unavailable', async () => {
      const { status, body } = await postJson(
        `${baseUrl}/api/v1/tenants/acme/complete`,
        {},
      );
      expect(status).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });
  });

  describe('frozen success semantics (stub backend)', () => {
    it('POST /api/v1/tenants → 201', async () => {
      const { status } = await postJson(
        `${stubUrl}/api/v1/tenants`,
        VALID_TENANT,
      );
      expect(status).toBe(201);
    });

    it('GET /api/v1/tenants/:slug → 200', async () => {
      const { status } = await fetchJson(`${stubUrl}/api/v1/tenants/acme`);
      expect(status).toBe(200);
    });

    it('PATCH /api/v1/tenants/:slug → 200', async () => {
      const res = await fetch(`${stubUrl}/api/v1/tenants/acme`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ plan: 'Pro' }),
      });
      expect(res.status).toBe(200);
    });

    it('GET /api/v1/tenants/:slug/status → 200', async () => {
      const { status } = await fetchJson(
        `${stubUrl}/api/v1/tenants/acme/status`,
      );
      expect(status).toBe(200);
    });

    it('POST /api/v1/tenants/:slug/complete → 202', async () => {
      const { status } = await postJson(
        `${stubUrl}/api/v1/tenants/acme/complete`,
        {},
      );
      expect(status).toBe(202);
    });

    it('POST /api/v1/tenants/:slug/retry → 202', async () => {
      const { status } = await postJson(
        `${stubUrl}/api/v1/tenants/acme/retry`,
        {},
      );
      expect(status).toBe(202);
    });

    it('POST /api/v1/tenants/:slug/invitations → 201', async () => {
      const { status } = await postJson(
        `${stubUrl}/api/v1/tenants/acme/invitations`,
        { email: 'dev@acme.example', role: 'c.provider' },
      );
      expect(status).toBe(201);
    });

    it('GET /api/v1/tenants/:slug/invitations → 200', async () => {
      const { status } = await fetchJson(
        `${stubUrl}/api/v1/tenants/acme/invitations`,
      );
      expect(status).toBe(200);
    });

    it('GET /api/v1/slugs/:slug/available → 200', async () => {
      const { status } = await fetchJson(
        `${stubUrl}/api/v1/slugs/acme/available`,
      );
      expect(status).toBe(200);
    });
  });

  describe('DTO validators', () => {
    it('accepts frozen slug shapes and rejects the rest', () => {
      expect(validateSlugParam('a')).toBeNull();
      expect(validateSlugParam('acme-corp')).toBeNull();
      expect(validateSlugParam('x'.repeat(63))).toBeNull();
      expect(validateSlugParam('')).not.toBeNull();
      expect(validateSlugParam('Acme')).not.toBeNull();
      expect(validateSlugParam('1abc')).not.toBeNull();
      expect(validateSlugParam('x'.repeat(64))).not.toBeNull();
      expect(validateSlugParam('-abc')).not.toBeNull();
    });

    it('validates create-tenant bodies', () => {
      expect(validateCreateTenant(VALID_TENANT)).toBeNull();
      expect(validateCreateTenant(null)?.code).toBe('validation_failed');
      expect(validateCreateTenant({ ...VALID_TENANT, name: '' })?.code).toBe(
        'validation_failed',
      );
      expect(
        validateCreateTenant({ ...VALID_TENANT, website: 'ftp://x' })?.code,
      ).toBe('validation_failed');
    });

    it('validates patch bodies incl. the slug lock', () => {
      expect(validatePatchTenant({ plan: 'Free' })).toBeNull();
      expect(validatePatchTenant({})?.code).toBe('validation_failed');
      expect(validatePatchTenant({ slug: 'x' })?.code).toBe('slug_locked');
      expect(validatePatchTenant({ nope: 1 })?.code).toBe('validation_failed');
    });

    it('validates invitation bodies incl. role gating', () => {
      expect(
        validateCreateInvitation({ email: 'a@b.co', role: 'b2.org_admin' }),
      ).toBeNull();
      expect(
        validateCreateInvitation({ email: 'a@b.co', role: 'b1.platform_admin' })
          ?.code,
      ).toBe('invalid_role');
      expect(
        validateCreateInvitation({ email: 'bad', role: 'c.provider' })?.code,
      ).toBe('validation_failed');
    });

    it('extracts bearer tokens without trusting them', () => {
      expect(extractBearer(undefined).hasCredentials).toBe(false);
      const ctx = extractBearer('Bearer abc123');
      expect(ctx.hasCredentials).toBe(true);
      expect(ctx.bearerToken).toBe('abc123');
      expect(extractBearer('Basic abc').hasCredentials).toBe(false);
    });
  });
});
