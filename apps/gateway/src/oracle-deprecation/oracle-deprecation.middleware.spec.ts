import {
  Controller,
  Logger,
  MiddlewareConsumer,
  Module,
  NestModule,
  Post,
  RequestMethod,
  type INestApplication,
} from '@nestjs/common';
import { Test } from '@nestjs/testing';
import type { NextFunction, Request, Response } from 'express';
import { createServer, type AddressInfo } from 'node:net';
import { AppModule } from '../app/app.module';
import {
  ORACLE_DEPRECATED_CODE,
  ORACLE_DEPRECATION_MESSAGE,
  ORACLE_DEPRECATION_ROUTE,
  ORACLE_DEPRECATION_TOKEN,
  ORACLE_RETIRED_ENV,
  OracleDeprecationMiddleware,
} from './oracle-deprecation.middleware';

/**
 * Oracle deprecation responder tests (TKT-277i).
 *
 * The responder is the oracle's LIFECYCLE instrument: it warns on every
 * request the oracle receives, and once the retirement switch is ON it
 * answers 410 with the frozen envelope instead of serving.
 *
 * The 410 case is exercised over a REAL HTTP round trip through a Nest
 * application that registers the middleware exactly as the gateway's app
 * module does, so the registration seam is covered by the same test that
 * covers the response shape.
 */

const UUID_RE =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** A stand-in for the oracle: it records every request that reached it. */
@Controller('v1/tenants')
class OracleStubController {
  static hits = 0;

  @Post()
  create(): { served: boolean } {
    OracleStubController.hits += 1;
    return { served: true };
  }
}

/**
 * The same registration the gateway's app module uses: the responder is
 * registered for every request, and decides for itself which requests are
 * oracle requests.
 */
@Module({})
class OracleDeprecationTestModule implements NestModule {
  configure(consumer: MiddlewareConsumer): void {
    consumer.apply(OracleDeprecationMiddleware).forRoutes({
      path: ORACLE_DEPRECATION_ROUTE,
      method: RequestMethod.ALL,
    });
  }
}

interface FakeRequestInit {
  method?: string;
  path: string;
  headers?: Record<string, string | string[]>;
  body?: unknown;
}

/** A minimal request carrying only what the responder is allowed to read. */
function fakeRequest(init: FakeRequestInit): Request {
  return {
    method: init.method ?? 'GET',
    originalUrl: init.path,
    url: init.path,
    headers: init.headers ?? {},
    body: init.body,
  } as unknown as Request;
}

interface FakeResponse {
  res: Response;
  status: jest.Mock;
  json: jest.Mock;
}

/** A minimal response that records the status and the body. */
function fakeResponse(): FakeResponse {
  const status = jest.fn();
  const json = jest.fn();
  const res = { status, json } as unknown as Response;
  status.mockReturnValue(res);
  json.mockReturnValue(res);
  return { res, status, json };
}

interface RunResult {
  warnings: string[];
  next: jest.Mock;
  status: jest.Mock;
  json: jest.Mock;
}

/**
 * Run `fn` and capture every warning the responder emitted.
 *
 * The spy is on `Logger.prototype.warn` — the method the responder's own
 * `Logger` instance calls — rather than on the console backend: booting a
 * Nest testing application swaps the backend for a `TestingLogger`, whose
 * `warn` shadows the console one.
 */
async function captureWarnings(
  fn: () => void | Promise<void>,
): Promise<string[]> {
  const warnings: string[] = [];
  const warnSpy = jest.spyOn(Logger.prototype, 'warn').mockImplementation(((
    message: unknown,
  ) => {
    warnings.push(String(message));
  }) as never);
  try {
    await fn();
  } finally {
    warnSpy.mockRestore();
  }
  return warnings;
}

/** Run the responder once and capture every warning it emitted. */
async function run(init: FakeRequestInit): Promise<RunResult> {
  const next = jest.fn() as unknown as NextFunction;
  const nextSpy = next as unknown as jest.Mock;
  const { res, status, json } = fakeResponse();
  const warnings = await captureWarnings(() => {
    new OracleDeprecationMiddleware().use(fakeRequest(init), res, next);
  });
  return { warnings, next: nextSpy, status, json };
}

/** Boot a Nest application that registers the responder as the gateway does. */
async function bootApp(): Promise<{
  app: INestApplication;
  baseUrl: string;
}> {
  const moduleRef = await Test.createTestingModule({
    imports: [OracleDeprecationTestModule],
    controllers: [OracleStubController],
  }).compile();
  const app = moduleRef.createNestApplication();
  // Mirror the gateway's global prefix.
  app.setGlobalPrefix('api', { exclude: ['healthz', 'readyz', 'metrics'] });
  await app.listen(0);
  const address = app.getHttpServer().address() as AddressInfo;
  return { app, baseUrl: `http://127.0.0.1:${address.port}` };
}

/** Reserve an ephemeral port, then release it — the result is a closed port. */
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

/**
 * Boot the REAL app module — the one the gateway actually serves from — so
 * the registration under test is the registration in production, not a
 * stand-in for it.
 */
async function bootRealApp(): Promise<{
  app: INestApplication;
  baseUrl: string;
}> {
  const moduleRef = await Test.createTestingModule({
    imports: [AppModule],
  }).compile();
  const app = moduleRef.createNestApplication();
  // Mirror the gateway's global prefix.
  app.setGlobalPrefix('api', { exclude: ['healthz', 'readyz', 'metrics'] });
  await app.listen(0);
  const address = app.getHttpServer().address() as AddressInfo;
  return { app, baseUrl: `http://127.0.0.1:${address.port}` };
}

describe('Oracle deprecation responder (TKT-277i)', () => {
  const originalSwitch = process.env[ORACLE_RETIRED_ENV];

  beforeEach(() => {
    // The switch is read from `process.env` per request. The delete makes the
    // "unset" state explicit for the sandbox's per-file environment copy.
    delete process.env[ORACLE_RETIRED_ENV];
    OracleStubController.hits = 0;
  });

  afterEach(() => {
    if (originalSwitch === undefined) {
      delete process.env[ORACLE_RETIRED_ENV];
    } else {
      process.env[ORACLE_RETIRED_ENV] = originalSwitch;
    }
    jest.restoreAllMocks();
  });

  it('warns with ORACLE_DEPRECATION on every oracle request', async () => {
    const cases: FakeRequestInit[] = [
      { method: 'POST', path: '/api/v1/tenants' },
      { method: 'GET', path: '/api/v1/tenants/acme' },
      { method: 'PATCH', path: '/api/v1/tenants/acme' },
      { method: 'GET', path: '/api/v1/tenants/acme/status' },
      { method: 'POST', path: '/api/v1/tenants/acme/complete' },
      { method: 'POST', path: '/api/v1/tenants/acme/retry' },
      { method: 'GET', path: '/api/v1/tenants/acme/invitations' },
      { method: 'POST', path: '/api/v1/tenants/acme/invitations' },
      { method: 'GET', path: '/api/v1/slugs/acme/available' },
    ];

    for (const testCase of cases) {
      const { warnings, next, status, json } = await run(testCase);
      expect(warnings).toHaveLength(1);
      // The pinned shape: token, then space-separated key=value pairs in
      // order — method, path, request id, retirement state.
      const pairs = warnings[0].split(' ');
      expect(pairs).toHaveLength(5);
      expect(pairs[0]).toBe(ORACLE_DEPRECATION_TOKEN);
      expect(pairs[1]).toBe(`method=${testCase.method}`);
      expect(pairs[2]).toBe(`path=${testCase.path}`);
      expect(pairs[3]).toMatch(/^request_id=[0-9a-f-]{36}$/);
      expect(pairs[4]).toBe('retired=false');
      // Still serving: the request is forwarded, unanswered.
      expect(next).toHaveBeenCalledTimes(1);
      expect(status).not.toHaveBeenCalled();
      expect(json).not.toHaveBeenCalled();
    }

    // The request id is the `x-request-id` header when it is present and
    // non-empty — resolved exactly as the oracle resolves it.
    const withHeader = await run({
      method: 'GET',
      path: '/api/v1/tenants/acme',
      headers: { 'x-request-id': '  req-oracle-1  ' },
    });
    expect(withHeader.warnings[0].split(' ')).toEqual([
      ORACLE_DEPRECATION_TOKEN,
      'method=GET',
      'path=/api/v1/tenants/acme',
      'request_id=req-oracle-1',
      'retired=false',
    ]);

    // An empty header falls back to a fresh UUID.
    const withEmptyHeader = await run({
      method: 'GET',
      path: '/api/v1/tenants/acme',
      headers: { 'x-request-id': '   ' },
    });
    const generated = withEmptyHeader.warnings[0]
      .split(' ')[3]
      .replace('request_id=', '');
    expect(generated).toMatch(UUID_RE);
  });

  it('defaults the retirement switch OFF when CSPRNG_ORACLE_RETIRED is unset', async () => {
    expect(process.env[ORACLE_RETIRED_ENV]).toBeUndefined();

    const unset = await run({ method: 'GET', path: '/api/v1/tenants/acme' });
    expect(unset.warnings[0].endsWith('retired=false')).toBe(true);
    expect(unset.next).toHaveBeenCalledTimes(1);
    expect(unset.status).not.toHaveBeenCalled();
    expect(unset.json).not.toHaveBeenCalled();

    // Anything that is not `1` or `true` is OFF too.
    for (const value of ['', '0', 'false', 'no', 'yes', '11', 'trueish']) {
      process.env[ORACLE_RETIRED_ENV] = value;
      const off = await run({ method: 'GET', path: '/api/v1/tenants/acme' });
      expect(off.warnings[0].endsWith('retired=false')).toBe(true);
      expect(off.next).toHaveBeenCalledTimes(1);
      expect(off.status).not.toHaveBeenCalled();
    }

    // The switch is read PER REQUEST: flipping it takes effect on the very
    // next request, with no rebuild and no re-instantiation.
    process.env[ORACLE_RETIRED_ENV] = '1';
    const flipped = await run({ method: 'GET', path: '/api/v1/tenants/acme' });
    expect(flipped.warnings[0].endsWith('retired=true')).toBe(true);
    expect(flipped.status).toHaveBeenCalledWith(410);
    expect(flipped.next).not.toHaveBeenCalled();
  });

  it('answers 410 with the frozen ErrorEnvelope shape and the oracle_deprecated code', async () => {
    const { app, baseUrl } = await bootApp();
    try {
      process.env[ORACLE_RETIRED_ENV] = '1';

      let res!: Awaited<ReturnType<typeof fetch>>;
      const warnings = await captureWarnings(async () => {
        res = await fetch(`${baseUrl}/api/v1/tenants`, {
          method: 'POST',
          headers: {
            'Content-Type': 'application/json',
            'x-request-id': 'req-retired-1',
          },
          body: JSON.stringify({ name: 'Acme', slug: 'acme' }),
        });
      });

      expect(res.status).toBe(410);
      const body = (await res.json()) as Record<string, unknown>;
      // EXACTLY the frozen envelope shape — three fields, no more.
      expect(Object.keys(body).sort()).toEqual([
        'code',
        'message',
        'request_id',
      ]);
      expect(body['code']).toBe(ORACLE_DEPRECATED_CODE);
      expect(body['code']).toBe('oracle_deprecated');
      expect(body['message']).toBe(ORACLE_DEPRECATION_MESSAGE);
      expect(body['request_id']).toBe('req-retired-1');
      // The oracle is NOT reached once it is retired.
      expect(OracleStubController.hits).toBe(0);

      // The warning carries the very same request id as the answer.
      const oracleLines = warnings.filter((line) =>
        line.includes(ORACLE_DEPRECATION_TOKEN),
      );
      expect(oracleLines).toHaveLength(1);
      expect(oracleLines[0].split(' ')).toEqual([
        ORACLE_DEPRECATION_TOKEN,
        'method=POST',
        'path=/api/v1/tenants',
        'request_id=req-retired-1',
        'retired=true',
      ]);

      // The switch's other ON spellings retire the oracle as well.
      for (const value of ['true', 'TRUE', ' true ', '1']) {
        process.env[ORACLE_RETIRED_ENV] = value;
        const again = await fetch(`${baseUrl}/api/v1/tenants`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ name: 'Acme', slug: 'acme' }),
        });
        expect(again.status).toBe(410);
      }
      expect(OracleStubController.hits).toBe(0);
    } finally {
      await app.close();
    }
  });

  it('does not warn on v1/auth, v1/discovery or v1/audit routes', async () => {
    // The switch is ON: a non-oracle route must still be served untouched.
    process.env[ORACLE_RETIRED_ENV] = '1';

    const paths = [
      '/api/v1/auth/login',
      '/api/v1/auth/enroll',
      '/api/v1/auth/public-info',
      '/api/v1/discovery/providers',
      '/api/v1/discovery/ranked',
      '/api/v1/audit',
      '/api/v1/audit/verify/abc',
      '/healthz',
      // A near miss: `tenantsfoo` is not the oracle's `tenants` segment.
      '/api/v1/tenantsfoo',
    ];

    for (const path of paths) {
      const { warnings, next, status, json } = await run({
        method: 'GET',
        path,
      });
      expect(warnings).toEqual([]);
      expect(next).toHaveBeenCalledTimes(1);
      expect(status).not.toHaveBeenCalled();
      expect(json).not.toHaveBeenCalled();
    }
  });

  it('never logs the Authorization header or a request body', async () => {
    const secrets = [
      'super-secret-bearer-token',
      'super-secret-idempotency-key',
      'super-secret-password',
      'super-secret-cookie',
    ];

    const result = await run({
      method: 'POST',
      path: '/api/v1/tenants',
      headers: {
        authorization: 'Bearer super-secret-bearer-token',
        'idempotency-key': 'super-secret-idempotency-key',
        cookie: 'session=super-secret-cookie',
        'x-request-id': 'req-safe-1',
      },
      body: { password: 'super-secret-password' },
    });

    expect(result.warnings).toHaveLength(1);
    for (const secret of secrets) {
      expect(result.warnings[0]).not.toContain(secret);
    }
    // The line carries the four pinned fields and nothing else.
    expect(result.warnings[0].split(' ')).toEqual([
      ORACLE_DEPRECATION_TOKEN,
      'method=POST',
      'path=/api/v1/tenants',
      'request_id=req-safe-1',
      'retired=false',
    ]);

    // The retired answer carries no credential either.
    process.env[ORACLE_RETIRED_ENV] = '1';
    const retired = await run({
      method: 'POST',
      path: '/api/v1/tenants',
      headers: {
        authorization: 'Bearer super-secret-bearer-token',
        'idempotency-key': 'super-secret-idempotency-key',
      },
      body: { password: 'super-secret-password' },
    });
    expect(retired.warnings[0]).not.toContain('super-secret-bearer-token');
    const body = retired.json.mock.calls[0][0] as Record<string, unknown>;
    expect(JSON.stringify(body)).not.toContain('super-secret');
    expect(Object.keys(body).sort()).toEqual(['code', 'message', 'request_id']);
  });

  it('never logs a query string and still matches a query-carrying oracle request', async () => {
    // The URL is the input channel most likely to carry a token, and
    // `requestPath` feeds BOTH the log line's `path=` field and the route
    // match. The strip is therefore the single boundary that keeps a
    // `?token=…` out of both, and it needs a regression guard of its own.
    const secret = 'super-secret-query-token';

    const collection = await run({
      method: 'POST',
      path: `/api/v1/tenants?token=${secret}&x=1`,
    });

    // The route match still works with a query string present: the oracle
    // request is still matched and still warned on.
    expect(collection.warnings).toHaveLength(1);
    const pairs = collection.warnings[0].split(' ');
    expect(pairs).toHaveLength(5);
    expect(pairs[0]).toBe(ORACLE_DEPRECATION_TOKEN);
    expect(pairs[1]).toBe('method=POST');
    // The path field is the pathname ONLY — the query string is stripped.
    expect(pairs[2]).toBe('path=/api/v1/tenants');
    expect(pairs[3]).toMatch(/^request_id=[0-9a-f-]{36}$/);
    expect(pairs[4]).toBe('retired=false');

    // Neither the query string nor the secret appears anywhere in the line.
    expect(collection.warnings[0]).not.toContain('?');
    expect(collection.warnings[0]).not.toContain(secret);
    expect(collection.warnings[0]).not.toContain('token=');
    expect(collection.warnings[0]).not.toContain('x=1');

    // Still serving: the request is forwarded, unanswered.
    expect(collection.next).toHaveBeenCalledTimes(1);
    expect(collection.status).not.toHaveBeenCalled();
    expect(collection.json).not.toHaveBeenCalled();

    // A sub-route carrying a query string is matched too, and its secret
    // does not reach the line either.
    const subRoute = await run({
      method: 'GET',
      path: `/api/v1/tenants/acme/status?token=${secret}`,
    });
    expect(subRoute.warnings).toHaveLength(1);
    expect(subRoute.warnings[0].split(' ')[2]).toBe(
      'path=/api/v1/tenants/acme/status',
    );
    expect(subRoute.warnings[0]).not.toContain(secret);
    expect(subRoute.warnings[0]).not.toContain('?');

    // The retired answer carries no credential either.
    process.env[ORACLE_RETIRED_ENV] = '1';
    const retired = await run({
      method: 'POST',
      path: `/api/v1/tenants?token=${secret}`,
    });
    expect(retired.warnings[0]).not.toContain(secret);
    const body = retired.json.mock.calls[0][0] as Record<string, unknown>;
    expect(JSON.stringify(body)).not.toContain(secret);
    expect(body['code']).toBe(ORACLE_DEPRECATED_CODE);
    expect(Object.keys(body).sort()).toEqual(['code', 'message', 'request_id']);
  });

  it('warns on and retires every oracle sub-route through the real app-module registration', async () => {
    // The REAL app module — the registration the gateway actually serves
    // from. A direct `use()` call cannot prove the registration's breadth;
    // only a request through it can. A narrowing that still matched the
    // collection route would leave the sub-routes un-warned and, at flip
    // time, still serving while the collection route 410s — a PARTIAL
    // retirement.
    const previousGrpcUrl = process.env.TENANT_JOURNEY_GRPC_URL;
    // A closed endpoint keeps the oracle's own answer fast and deterministic.
    process.env.TENANT_JOURNEY_GRPC_URL = await closedEndpoint();

    const { app, baseUrl } = await bootRealApp();
    try {
      const routes = [
        { method: 'POST', path: '/api/v1/tenants' },
        { method: 'GET', path: '/api/v1/tenants/acme' },
        { method: 'PATCH', path: '/api/v1/tenants/acme' },
        { method: 'GET', path: '/api/v1/tenants/acme/status' },
        { method: 'POST', path: '/api/v1/tenants/acme/complete' },
        { method: 'POST', path: '/api/v1/tenants/acme/retry' },
        { method: 'GET', path: '/api/v1/tenants/acme/invitations' },
        { method: 'POST', path: '/api/v1/tenants/acme/invitations' },
        { method: 'GET', path: '/api/v1/slugs/acme/available' },
      ];

      // Phase 1 — the switch is OFF: every oracle route is warned on, and
      // the request is forwarded to the oracle (the responder does not
      // answer it).
      for (const route of routes) {
        let status = 0;
        const warnings = await captureWarnings(async () => {
          const res = await fetch(`${baseUrl}${route.path}`, {
            method: route.method,
            headers: { 'Content-Type': 'application/json' },
            body: route.method === 'GET' ? undefined : JSON.stringify({}),
          });
          status = res.status;
          await res.text();
        });
        const oracleWarnings = warnings.filter((line) =>
          line.includes(ORACLE_DEPRECATION_TOKEN),
        );
        expect(oracleWarnings).toHaveLength(1);
        expect(oracleWarnings[0].split(' ')[2]).toBe(`path=${route.path}`);
        expect(oracleWarnings[0].split(' ')[4]).toBe('retired=false');
        // Not short-circuited: the oracle answered, not the responder.
        expect(status).not.toBe(410);
      }

      // Phase 2 — the switch is ON: every oracle route is answered 410 by
      // the responder and is NEVER forwarded to the oracle.
      process.env[ORACLE_RETIRED_ENV] = '1';
      for (const route of routes) {
        let res!: Awaited<ReturnType<typeof fetch>>;
        const warnings = await captureWarnings(async () => {
          res = await fetch(`${baseUrl}${route.path}`, {
            method: route.method,
            headers: { 'Content-Type': 'application/json' },
            body: route.method === 'GET' ? undefined : JSON.stringify({}),
          });
        });
        expect(res.status).toBe(410);
        const body = (await res.json()) as Record<string, unknown>;
        expect(body['code']).toBe(ORACLE_DEPRECATED_CODE);
        expect(body['code']).toBe('oracle_deprecated');
        expect(body['message']).toBe(ORACLE_DEPRECATION_MESSAGE);
        expect(Object.keys(body).sort()).toEqual([
          'code',
          'message',
          'request_id',
        ]);
        const oracleWarnings = warnings.filter((line) =>
          line.includes(ORACLE_DEPRECATION_TOKEN),
        );
        expect(oracleWarnings).toHaveLength(1);
        expect(oracleWarnings[0].split(' ')[4]).toBe('retired=true');
      }
    } finally {
      await app.close();
      if (previousGrpcUrl === undefined) {
        delete process.env.TENANT_JOURNEY_GRPC_URL;
      } else {
        process.env.TENANT_JOURNEY_GRPC_URL = previousGrpcUrl;
      }
    }
  });
});
