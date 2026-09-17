import { Controller, INestApplication } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { Metadata, status } from '@grpc/grpc-js';
import { createServer } from 'node:net';
import { AddressInfo } from 'node:net';
import {
  GATEWAY_GRPC_PACKAGES,
  gatewayGrpcClientOptions,
} from '../grpc/grpc-options';
import {
  TenantJourneyServiceControllerMethods,
  TenantStatus,
  type CompleteResponse,
  type CreateInvitationResponse,
  type CreateTenantRequest,
  type CreateTenantResponse,
  type GetStatusResponse,
  type GetTenantResponse,
  type ListInvitationsResponse,
  type PatchTenantResponse,
  type RetryResponse,
  type SlugAvailableRequest,
  type SlugAvailableResponse,
  type TenantJourneyServiceController,
} from '../proto/csprng/tenant/v1/tenant';
import { TenantJourneyGrpcBackend } from './backends';
import { TenantJourneyModule } from './tenant-journey.module';
import {
  TENANT_JOURNEY_BACKEND,
  type TenantJourneyBackend,
} from './tenant-journey.service';

/**
 * Tenant-journey Slice C registration tests (TKT-049).
 *
 * Pins that the real `TenantJourneyModule` resolves the
 * `TenantJourneyGrpcBackend` adapter under `TENANT_JOURNEY_BACKEND` and
 * forwards live wizard traffic to Core:
 * - adapter resolves + forwards (fake in-process Core returns 200/201 —
 *   bodies come from the backend, never mocked in the gateway);
 * - bootstrap bearer metadata reaches the fake Core on a wizard route
 *   (present → verbatim, absent → as-absent), and a missing
 *   `Idempotency-Key` travels as-absent (wire `''`);
 * - unreachable endpoint fails closed 503 `upstream_unavailable`
 *   (no mock success);
 * - boundary validators still fire before any forward (slug/role/plan).
 */

const VALID_TENANT = {
  name: 'Acme',
  slug: 'acme',
  admin_email: 'admin@acme.example',
};

interface SeenCreate {
  authorization: string[];
  requestId: string[];
  idempotencyKey: string;
  slug: string;
}

/** Unused RPCs fail loudly if ever reached (never silent mock success). */
function unusedRpc(method: string): never {
  throw Object.assign(new Error(`${method}: unused`), {
    code: status.UNIMPLEMENTED,
  });
}

/** Reserve an ephemeral port, then release it — the result is usable for bind. */
async function freePort(): Promise<number> {
  const sentinel = createServer();
  const port = await new Promise<number>((resolve) => {
    sentinel.listen(0, '127.0.0.1', () =>
      resolve((sentinel.address() as AddressInfo).port),
    );
  });
  await new Promise<void>((resolve) => sentinel.close(() => resolve()));
  return port;
}

async function startFakeCore(): Promise<{
  app: INestApplication;
  port: number;
  seenCreates: SeenCreate[];
  slugAvailableCalls: () => number;
}> {
  const seenCreates: SeenCreate[] = [];
  let slugCalls = 0;

  /**
   * Fake Core speaking the real wire contract (NestJS microservice):
   * captures downstream metadata + request fields so the tests pin what the
   * gateway actually puts on the wire. Defined here to close over the
   * capture arrays — no DI plumbing for spec-only state.
   */
  @Controller()
  @TenantJourneyServiceControllerMethods()
  class FakeCoreController implements TenantJourneyServiceController {
    slugAvailable(request: SlugAvailableRequest): SlugAvailableResponse {
      slugCalls += 1;
      return {
        slug: request.slug,
        available: true,
        reservedUntil: undefined,
        reservationTtl: '24h',
      };
    }

    createTenant(
      request: CreateTenantRequest,
      metadata?: Metadata,
    ): CreateTenantResponse {
      seenCreates.push({
        authorization: (metadata?.get('authorization') ?? []).map(String),
        requestId: (metadata?.get('x-request-id') ?? []).map(String),
        idempotencyKey: request.idempotencyKey,
        slug: request.slug,
      });
      return {
        id: '11111111-1111-4111-8111-111111111111',
        slug: request.slug,
        name: request.name,
        status: TenantStatus.TENANT_STATUS_WIZARD_IN_PROGRESS,
      };
    }

    getTenant(): GetTenantResponse {
      return unusedRpc('GetTenant');
    }

    patchTenant(): PatchTenantResponse {
      return unusedRpc('PatchTenant');
    }

    getStatus(): GetStatusResponse {
      return unusedRpc('GetStatus');
    }

    complete(): CompleteResponse {
      return unusedRpc('Complete');
    }

    retry(): RetryResponse {
      return unusedRpc('Retry');
    }

    createInvitation(): CreateInvitationResponse {
      return unusedRpc('CreateInvitation');
    }

    listInvitations(): ListInvitationsResponse {
      return unusedRpc('ListInvitations');
    }
  }

  const moduleRef = await Test.createTestingModule({
    controllers: [FakeCoreController],
  }).compile();
  const app = moduleRef.createNestApplication();
  await app.init();
  const port = await freePort();
  app.connectMicroservice(
    gatewayGrpcClientOptions(
      GATEWAY_GRPC_PACKAGES.tenantJourney,
      ['csprng', 'tenant', 'v1', 'tenant.proto'],
      `127.0.0.1:${port}`,
    ),
  );
  await app.startAllMicroservices();
  return { app, port, seenCreates, slugAvailableCalls: () => slugCalls };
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

async function bootRealModule(
  target: string,
): Promise<{ app: INestApplication; baseUrl: string }> {
  const prev = process.env.TENANT_JOURNEY_GRPC_URL;
  process.env.TENANT_JOURNEY_GRPC_URL = target;
  try {
    const moduleRef = await Test.createTestingModule({
      imports: [TenantJourneyModule],
    }).compile();
    const app = moduleRef.createNestApplication();
    // Mirror main.ts: journey routes live under the global `api` prefix.
    app.setGlobalPrefix('api', { exclude: ['healthz', 'readyz', 'metrics'] });
    await app.listen(0);
    const address = app.getHttpServer().address() as AddressInfo;
    return { app, baseUrl: `http://127.0.0.1:${address.port}` };
  } finally {
    if (prev === undefined) {
      delete process.env.TENANT_JOURNEY_GRPC_URL;
    } else {
      process.env.TENANT_JOURNEY_GRPC_URL = prev;
    }
  }
}

/** Reserve an ephemeral port, then release it — the result is closed. */
async function closedEndpoint(): Promise<string> {
  return `127.0.0.1:${await freePort()}`;
}

describe('TenantJourney Slice C registration (TKT-049)', () => {
  let core: Awaited<ReturnType<typeof startFakeCore>> | null = null;
  let liveApp: INestApplication | null = null;
  let liveUrl = '';
  let deadApp: INestApplication | null = null;
  let deadUrl = '';

  beforeAll(async () => {
    core = await startFakeCore();
    ({ app: liveApp, baseUrl: liveUrl } = await bootRealModule(
      `127.0.0.1:${core.port}`,
    ));
    ({ app: deadApp, baseUrl: deadUrl } = await bootRealModule(
      await closedEndpoint(),
    ));
  }, 30000);

  afterAll(async () => {
    await liveApp?.close();
    await deadApp?.close();
    await core?.app.close();
  });

  describe('registration (adapter resolves + forwards)', () => {
    it('real module resolves the grpc adapter under TENANT_JOURNEY_BACKEND', async () => {
      expect(liveApp).not.toBeNull();
      const backend = liveApp?.get<TenantJourneyBackend>(
        TENANT_JOURNEY_BACKEND,
      );
      expect(backend).toBeInstanceOf(TenantJourneyGrpcBackend);
    });

    it('GET slug availability forwards to Core (200 body from the backend)', async () => {
      const before = core?.slugAvailableCalls() ?? 0;
      const { status: code, body } = await fetchJson(
        `${liveUrl}/api/v1/slugs/acme/available`,
      );
      expect(code).toBe(200);
      expect(body['slug']).toBe('acme');
      expect(body['available']).toBe(true);
      expect(body['reservation_ttl']).toBe('24h');
      expect((core?.slugAvailableCalls() ?? 0) - before).toBe(1);
    });
  });

  describe('bootstrap bearer forwarding through the registered adapter', () => {
    it('POST /api/v1/tenants carries the bearer as downstream metadata', async () => {
      const before = core?.seenCreates.length ?? 0;
      const { status: code, body } = await postJson(
        `${liveUrl}/api/v1/tenants`,
        VALID_TENANT,
        {
          authorization: 'Bearer bootstrap-token-slicec',
          'idempotency-key': 'key-slicec-1',
        },
      );
      expect(code).toBe(201);
      expect(body['slug']).toBe('acme');
      expect(core?.seenCreates.length).toBe(before + 1);
      const last = core?.seenCreates[(core?.seenCreates.length ?? 1) - 1];
      expect(last?.authorization).toEqual(['Bearer bootstrap-token-slicec']);
      expect(last?.requestId.length).toBe(1);
      expect(last?.idempotencyKey).toBe('key-slicec-1');
    });

    it('missing bearer + missing Idempotency-Key forward as-absent', async () => {
      const before = core?.seenCreates.length ?? 0;
      const { status: code } = await postJson(
        `${liveUrl}/api/v1/tenants`,
        VALID_TENANT,
      );
      expect(code).toBe(201);
      expect(core?.seenCreates.length).toBe(before + 1);
      const last = core?.seenCreates[(core?.seenCreates.length ?? 1) - 1];
      expect(last?.authorization).toEqual([]);
      // Adapter sends wire '' when the edge header is absent (Core sees
      // as-absent); the gateway invents no 4xx for it.
      expect(last?.idempotencyKey).toBe('');
    });
  });

  describe('unreachable backend fails closed (no mock success)', () => {
    it('POST /api/v1/tenants → 503 upstream_unavailable', async () => {
      const { status: code, body } = await postJson(
        `${deadUrl}/api/v1/tenants`,
        VALID_TENANT,
      );
      expect(code).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
      expect(typeof body['request_id']).toBe('string');
    });

    it('GET slug availability → 503 upstream_unavailable', async () => {
      const { status: code, body } = await fetchJson(
        `${deadUrl}/api/v1/slugs/acme/available`,
      );
      expect(code).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });
  });

  describe('boundary validators still fire before any forward', () => {
    it('bad slug → 400 invalid_slug without touching Core', async () => {
      const before = core?.slugAvailableCalls() ?? 0;
      const { status: code, body } = await fetchJson(
        `${liveUrl}/api/v1/slugs/INVALID_SLUG/available`,
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('invalid_slug');
      expect(core?.slugAvailableCalls()).toBe(before);
    });

    it('PATCH slug body → 409 slug_locked', async () => {
      const res = await fetch(`${liveUrl}/api/v1/tenants/acme`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ slug: 'new-slug' }),
      });
      expect(res.status).toBe(409);
      const body = (await res.json()) as Record<string, unknown>;
      expect(body['code']).toBe('slug_locked');
    });

    it('non-issuable invite role → 400 invalid_role', async () => {
      const { status: code, body } = await postJson(
        `${liveUrl}/api/v1/tenants/acme/invitations`,
        { email: 'dev@acme.example', role: 'b1.platform_admin' },
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('invalid_role');
    });

    it('unknown plan → 422 validation_failed', async () => {
      const res = await fetch(`${liveUrl}/api/v1/tenants/acme`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ plan: 'Gold' }),
      });
      expect(res.status).toBe(422);
      const body = (await res.json()) as Record<string, unknown>;
      expect(body['code']).toBe('validation_failed');
    });
  });
});
