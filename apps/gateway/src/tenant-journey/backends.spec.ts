import { ConsoleLogger, HttpException, INestApplication } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { status } from '@grpc/grpc-js';
import type { ClientGrpc } from '@nestjs/microservices';
import { AddressInfo } from 'net';
import { createServer } from 'node:net';
import { extractBearerToken } from './jwt-hook';
import {
  JourneyBackendError,
  TenantJourneyGrpcBackend,
  metadataForJourney,
} from './backends';
import { TenantJourneyController } from './tenant-journey.controller';
import {
  FORWARD_DEADLINE_MS,
  TENANT_JOURNEY_BACKEND,
  TenantJourneyService,
  type ForwardContext,
  type TenantJourneyBackend,
} from './tenant-journey.service';
import { TenantJourneyModule } from './tenant-journey.module';

/**
 * Tenant-journey bootstrap-forward gateway slice tests (TKT-080).
 *
 * Pins the gateway half of the bootstrap credential: the presented bearer
 * is forwarded as downstream gRPC metadata with no local verification, the
 * value is never logged (presence only), a missing bearer forwards
 * as-absent (no invented 4xx — Core denies generically), and downstream
 * denials keep the TKT-070 Phase 3 cause-chain discipline (distinct cause,
 * generic upstream body). No mock-success backends: the real module (Slice C
 * registers the grpc adapter) dialling an unreachable endpoint still fails
 * 503 `upstream_unavailable` even when a bearer is present.
 */

const VALID_TENANT = {
  name: 'Acme',
  slug: 'acme',
  admin_email: 'admin@acme.example',
};

const CREATED = {
  id: '11111111-1111-4111-8111-111111111111',
  slug: 'acme',
  name: 'Acme',
  status: 'wizard_in_progress',
};

function forwardContext(bearerToken: string | undefined): ForwardContext {
  return {
    requestId: 'req-bootstrap-1',
    caller: extractBearerToken(
      bearerToken === undefined ? undefined : `Bearer ${bearerToken}`,
    ),
    idempotencyKey: undefined,
    deadlineMs: FORWARD_DEADLINE_MS,
  };
}

async function startApp(
  withBackend: TenantJourneyBackend | null,
  useRealModule = false,
): Promise<{ app: INestApplication; baseUrl: string }> {
  const builder = Test.createTestingModule(
    useRealModule
      ? { imports: [TenantJourneyModule] }
      : withBackend
        ? {
            controllers: [TenantJourneyController],
            providers: [
              TenantJourneyService,
              { provide: TENANT_JOURNEY_BACKEND, useValue: withBackend },
            ],
          }
        : { imports: [TenantJourneyModule] },
  );
  builder.setLogger(new ConsoleLogger({ json: false, colors: false }));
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

/** Capture every ConsoleLogger line emitted inside `fn`. */
async function captureLogs(fn: () => Promise<void>): Promise<string[]> {
  const lines: string[] = [];
  const collect = (...args: unknown[]) =>
    lines.push(args.map((a) => String(a)).join(' '));
  const spies = (['log', 'warn', 'error'] as const).map((m) =>
    jest.spyOn(ConsoleLogger.prototype, m).mockImplementation(((
      ...a: unknown[]
    ) => {
      collect(...a);
    }) as never),
  );
  try {
    await fn();
  } finally {
    for (const spy of spies) {
      spy.mockRestore();
    }
  }
  return lines;
}

describe('TenantJourney bootstrap forward (TKT-080)', () => {
  let stubApp: INestApplication;
  let stubUrl: string;
  let seen: Array<{ method: string; ctx: ForwardContext }>;
  let denyingApp: INestApplication;
  let denyingUrl: string;
  let bareApp: INestApplication;
  let bareUrl: string;

  beforeAll(async () => {
    seen = [];
    const capturing: TenantJourneyBackend = {
      invoke: <T>(method: string, _payload: unknown, ctx: ForwardContext) => {
        seen.push({ method, ctx });
        return Promise.resolve({ ...CREATED } as unknown as T);
      },
    };
    const denying: TenantJourneyBackend = {
      invoke: <T>() =>
        Promise.reject(
          new JourneyBackendError(
            status.UNAUTHENTICATED,
            'CreateTenant: invalid_or_expired',
          ),
        ) as Promise<T>,
    };
    ({ app: stubApp, baseUrl: stubUrl } = await startApp(capturing));
    ({ app: denyingApp, baseUrl: denyingUrl } = await startApp(denying));
    // Slice C: the real module registers the grpc adapter, so boot it
    // against a closed endpoint — the no-mock-success pin stays
    // deterministic however the ambient network looks.
    const sentinel = createServer();
    const closedPort = await new Promise<number>((resolve) => {
      sentinel.listen(0, '127.0.0.1', () =>
        resolve((sentinel.address() as AddressInfo).port),
      );
    });
    await new Promise<void>((resolve) => sentinel.close(() => resolve()));
    const prev = process.env.TENANT_JOURNEY_GRPC_URL;
    process.env.TENANT_JOURNEY_GRPC_URL = `127.0.0.1:${closedPort}`;
    try {
      ({ app: bareApp, baseUrl: bareUrl } = await startApp(null, true));
    } finally {
      if (prev === undefined) {
        delete process.env.TENANT_JOURNEY_GRPC_URL;
      } else {
        process.env.TENANT_JOURNEY_GRPC_URL = prev;
      }
    }
  });

  afterAll(async () => {
    await stubApp.close();
    await denyingApp.close();
    await bareApp.close();
  });

  describe('metadata carries the bearer (no local verification)', () => {
    it('forward-present: metadata carries the presented token verbatim', () => {
      const metadata = metadataForJourney({
        requestId: 'req-1',
        bearerToken: 'sentinel-bootstrap-token',
        idempotencyKey: undefined,
        deadlineMs: FORWARD_DEADLINE_MS,
      });
      expect(metadata.get('authorization')).toEqual([
        'Bearer sentinel-bootstrap-token',
      ]);
      expect(metadata.get('x-request-id')).toEqual(['req-1']);
    });

    it('forward-absent: no authorization header is injected', () => {
      const metadata = metadataForJourney({
        requestId: 'req-2',
        bearerToken: undefined,
        idempotencyKey: undefined,
        deadlineMs: FORWARD_DEADLINE_MS,
      });
      expect(metadata.get('authorization')).toEqual([]);
      expect(metadata.get('x-request-id')).toEqual(['req-2']);
    });

    it('opaque values pass through untouched (extract-only, never verified)', () => {
      const metadata = metadataForJourney({
        requestId: 'req-3',
        bearerToken: 'not-a-jwt!!!',
        idempotencyKey: undefined,
        deadlineMs: FORWARD_DEADLINE_MS,
      });
      expect(metadata.get('authorization')).toEqual(['Bearer not-a-jwt!!!']);
    });

    it('base64 edge framing decodes to the raw JWT string (TKT-080 bytes discipline)', () => {
      const jwt =
        'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0In0.abc';
      const framed = Buffer.from(jwt, 'utf8').toString('base64');
      const metadata = metadataForJourney({
        requestId: 'req-b64',
        bearerToken: framed,
        idempotencyKey: undefined,
        deadlineMs: FORWARD_DEADLINE_MS,
      });
      expect(metadata.get('authorization')).toEqual([`Bearer ${jwt}`]);
    });

    it('URL-safe base64 without padding decodes too', () => {
      const jwt = 'header.payload.sig';
      const framed = Buffer.from(jwt, 'utf8')
        .toString('base64')
        .replace(/\+/g, '-')
        .replace(/\//g, '_')
        .replace(/=+$/, '');
      const metadata = metadataForJourney({
        requestId: 'req-b64u',
        bearerToken: framed,
        idempotencyKey: undefined,
        deadlineMs: FORWARD_DEADLINE_MS,
      });
      expect(metadata.get('authorization')).toEqual([`Bearer ${jwt}`]);
    });

    it('unknown journey methods fail closed (no silent misroute)', () => {
      // Dispatch under test never reaches the transport: stub the client.
      const backend = new TenantJourneyGrpcBackend({
        getService: () => {
          throw new Error('transport must not be reached');
        },
        getClientByServiceName: () => ({ close: () => undefined }),
      } as unknown as ClientGrpc);
      try {
        expect(() => backend.invoke('Nope', {}, forwardContext('tok'))).toThrow(
          JourneyBackendError,
        );
      } finally {
        backend.onModuleDestroy();
      }
    });
  });

  describe('bearer propagation through the forward seam', () => {
    it('POST /api/v1/tenants with a bearer forwards the token to the backend', async () => {
      const before = seen.length;
      const { status: code } = await postJson(
        `${stubUrl}/api/v1/tenants`,
        VALID_TENANT,
        { authorization: 'Bearer bootstrap-token-abc' },
      );
      expect(code).toBe(201);
      expect(seen.length).toBe(before + 1);
      const last = seen[seen.length - 1];
      expect(last?.method).toBe('CreateTenant');
      expect(last?.ctx.caller.bearerToken).toBe('bootstrap-token-abc');
      expect(last?.ctx.caller.hasCredentials).toBe(true);
    });

    it('POST /api/v1/tenants without a bearer forwards as-absent (no invented 4xx)', async () => {
      const before = seen.length;
      const { status: code } = await postJson(
        `${stubUrl}/api/v1/tenants`,
        VALID_TENANT,
      );
      expect(code).toBe(201);
      expect(seen.length).toBe(before + 1);
      const last = seen[seen.length - 1];
      expect(last?.ctx.caller.bearerToken).toBeUndefined();
      expect(last?.ctx.caller.hasCredentials).toBe(false);
    });

    it('backend denial surfaces generically (Core denies, gateway does not invent)', async () => {
      const { status: code, body } = await postJson(
        `${denyingUrl}/api/v1/tenants`,
        VALID_TENANT,
      );
      expect(code).toBe(401);
      expect(body['code']).toBe('invalid_or_expired');
      expect(typeof body['request_id']).toBe('string');
    });
  });

  describe('never log the value; reuse-vs-revoked stays distinct downstream', () => {
    it('sentinel token value appears in no log line (presence only)', async () => {
      const sentinel = 'bootstrap-sentinel-7q2m9f3k';
      const lines = await captureLogs(async () => {
        await postJson(`${stubUrl}/api/v1/tenants`, VALID_TENANT, {
          authorization: `Bearer ${sentinel}`,
        });
        await postJson(`${denyingUrl}/api/v1/tenants`, VALID_TENANT, {
          authorization: `Bearer ${sentinel}`,
        });
      });
      expect(lines.length).toBeGreaterThan(0);
      for (const line of lines) {
        expect(line).not.toContain(sentinel);
      }
      expect(lines.some((line) => line.includes('auth=bearer'))).toBe(true);
    });

    it('reuse-vs-revoked: distinct causes, identical generic bodies', async () => {
      const reuseModule = await Test.createTestingModule({
        providers: [
          TenantJourneyService,
          {
            provide: TENANT_JOURNEY_BACKEND,
            useValue: {
              invoke: () =>
                Promise.reject(
                  new JourneyBackendError(
                    status.UNAUTHENTICATED,
                    'Complete: token_reused',
                  ),
                ),
            } satisfies TenantJourneyBackend,
          },
        ],
      }).compile();
      const revokedModule = await Test.createTestingModule({
        providers: [
          TenantJourneyService,
          {
            provide: TENANT_JOURNEY_BACKEND,
            useValue: {
              invoke: () =>
                Promise.reject(
                  new JourneyBackendError(
                    status.UNAUTHENTICATED,
                    'Complete: token_revoked',
                  ),
                ),
            } satisfies TenantJourneyBackend,
          },
        ],
      }).compile();
      const reuseService = reuseModule.get(TenantJourneyService);
      const revokedService = revokedModule.get(TenantJourneyService);
      const ctx = forwardContext('bootstrap-token-abc');

      const reuseErr = await reuseService.completeTenant('acme', ctx).then(
        () => null,
        (err: unknown) => err as HttpException,
      );
      const revokedErr = await revokedService.completeTenant('acme', ctx).then(
        () => null,
        (err: unknown) => err as HttpException,
      );
      expect(reuseErr).toBeInstanceOf(HttpException);
      expect(revokedErr).toBeInstanceOf(HttpException);
      const reuseCause = (reuseErr?.cause ??
        null) as JourneyBackendError | null;
      const revokedCause = (revokedErr?.cause ??
        null) as JourneyBackendError | null;
      expect(reuseCause?.detail).toContain('token_reused');
      expect(revokedCause?.detail).toContain('token_revoked');
      expect(reuseCause?.detail).not.toBe(revokedCause?.detail);

      // Generic upstream: identical HTTP bodies for both denials.
      expect(reuseErr?.getResponse()).toEqual(revokedErr?.getResponse());
      expect((reuseErr?.getResponse() as Record<string, unknown>)['code']).toBe(
        'invalid_or_expired',
      );

      await reuseModule.close();
      await revokedModule.close();
    });
  });

  describe('no mock success (real module, unreachable backend)', () => {
    it('POST /api/v1/tenants with a bearer still fails 503 upstream_unavailable', async () => {
      const { status: code, body } = await postJson(
        `${bareUrl}/api/v1/tenants`,
        VALID_TENANT,
        { authorization: 'Bearer bootstrap-token-abc' },
      );
      expect(code).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });
  });
});
