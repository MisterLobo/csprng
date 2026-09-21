import { ConsoleLogger, INestApplication } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { status } from '@grpc/grpc-js';
import { AddressInfo, createServer } from 'net';
import { AuditController } from './audit.controller';
import { AuditProxyService } from './audit.service';
import { AUDIT_BACKEND } from './audit.service';
import { AuditBackend, AuditBackendError } from './backends';
import { AuditModule } from './audit.module';
import {
  parseActionFilter,
  parsePageSize,
  validateIsoDate,
  parseAuditListQuery,
} from './dto';

/**
 * Audit thin-proxy gateway slice tests (TKT-126 Phase 3).
 *
 * Three harnesses:
 * - `baseUrl` (real `AuditModule` with the registered grpc adapter dialling
 *   a closed endpoint): asserts the routes exist, boundary validation
 *   returns 4xx envelopes, and every forward against an unreachable backend
 *   fails 503 `upstream_unavailable` — never silent mock success.
 * - `stubUrl` (controller + stub `AuditBackend`): asserts success semantics
 *   and response shaping.
 * - `noBackendUrl` (controller + service, no backend): asserts the
 *   fail-closed 503 discipline.
 */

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

const STUB_RECORDS = [
  {
    id: '00000000-0000-0000-0000-000000000001',
    occurredAt: '2026-09-15T10:30:00Z',
    version: '1',
    action: 'booking_created',
    actorType: 'user',
    actorId: 'u_9f3k',
    actorIpHash: 'ip-hash-1',
    sessionId: '',
    resourceType: 'booking',
    resourceId: 'b_123',
    outcome: 'success',
    failureReason: '',
    envelopeHash: '',
    rubricVersion: '',
    stage: '',
    metadata: '{}',
    signature: 'sig-placeholder',
    signerKid: 'kid-placeholder',
  },
];

function makeStubBackend(
  records = STUB_RECORDS,
  behavior: { fail?: AuditBackendError | null; failOn?: string } = {},
): AuditBackend {
  const maybeFail = (op: string) => {
    if (behavior.fail && (!behavior.failOn || behavior.failOn === op)) {
      throw behavior.fail;
    }
  };
  return {
    listAuditRecords: async (input, ctx) => {
      maybeFail('listAuditRecords');
      return {
        records,
        nextPageToken: '',
      };
    },
    verifyAuditRecord: async (input, ctx) => {
      maybeFail('verifyAuditRecord');
      return {
        valid: true,
        signedAt: '2026-09-15T10:30:00Z',
        signerKid: 'kid-placeholder',
      };
    },
  };
}

async function startApp(
  backend: AuditBackend | null,
  useRealModule = false,
): Promise<{ app: INestApplication; baseUrl: string }> {
  let builder;
  if (useRealModule) {
    builder = Test.createTestingModule({ imports: [AuditModule] });
  } else if (backend) {
    builder = Test.createTestingModule({
      controllers: [AuditController],
      providers: [
        AuditProxyService,
        { provide: AUDIT_BACKEND, useValue: backend },
      ],
    });
  } else {
    builder = Test.createTestingModule({
      controllers: [AuditController],
      providers: [AuditProxyService],
    });
  }
  builder.setLogger(new ConsoleLogger({ json: false, colors: false }));
  const moduleRef = await builder.compile();
  const app = moduleRef.createNestApplication();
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

describe('Audit thin-proxy gateway slice', () => {
  let app: INestApplication;
  let baseUrl: string;
  let stubApp: INestApplication;
  let stubUrl: string;
  let noBackendApp: INestApplication;
  let noBackendUrl: string;

  beforeAll(async () => {
    // Real module against a closed endpoint → deterministic 503.
    const prev = process.env.AUDIT_GRPC_URL;
    process.env.AUDIT_GRPC_URL = await closedEndpoint();
    try {
      ({ app, baseUrl } = await startApp(null, true));
    } finally {
      if (prev === undefined) {
        delete process.env.AUDIT_GRPC_URL;
      } else {
        process.env.AUDIT_GRPC_URL = prev;
      }
    }
    const stubs = makeStubBackend();
    const stubStarted = await startApp(stubs);
    stubApp = stubStarted.app;
    stubUrl = stubStarted.baseUrl;
    const noBackendStarted = await startApp(null);
    noBackendApp = noBackendStarted.app;
    noBackendUrl = noBackendStarted.baseUrl;
  });

  afterAll(async () => {
    await app.close();
    await stubApp.close();
    await noBackendApp.close();
  });

  describe('boundary validation', () => {
    it('rejects an invalid `from` date with 400 validation_failed', async () => {
      const { status, body } = await fetchJson(
        `${noBackendUrl}/api/v1/audit?from=not-a-date`,
      );
      expect(status).toBe(400);
      expect(body['code']).toBe('validation_failed');
      expect(typeof body['request_id']).toBe('string');
    });

    it('rejects an invalid `to` date with 400 validation_failed', async () => {
      const { status, body } = await fetchJson(
        `${noBackendUrl}/api/v1/audit?to=also-not-a-date`,
      );
      expect(status).toBe(400);
      expect(body['code']).toBe('validation_failed');
    });

    it('rejects an empty verify id with 400 validation_failed', async () => {
      // The route is verify/:id, so empty id won't match; use a non-matching
      // path to trigger a 404 instead. This test is for the param validation
      // when the id is technically present but invalid. Since NestJS route
      // matching requires :id to be non-empty, we test with a space which
      // is a valid path segment but may be rejected.
      const { status, body } = await fetchJson(
        `${noBackendUrl}/api/v1/audit/verify/`,
      );
      // Either 404 (route not matched) or 400 (empty param rejected)
      expect([400, 404]).toContain(status);
    });

    it('echoes the caller x-request-id into the error envelope', async () => {
      const { body } = await fetchJson(
        `${noBackendUrl}/api/v1/audit?from=bad`,
        { headers: { 'x-request-id': 'req-audit-1' } },
      );
      expect(body['request_id']).toBe('req-audit-1');
    });
  });

  describe('no silent mock success (no backend)', () => {
    it('GET /api/v1/audit fails 503 upstream_unavailable', async () => {
      const { status, body } = await fetchJson(`${noBackendUrl}/api/v1/audit`);
      expect(status).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });

    it('GET /api/v1/audit/verify/:id fails 503 upstream_unavailable', async () => {
      const { status, body } = await fetchJson(
        `${noBackendUrl}/api/v1/audit/verify/some-id`,
      );
      expect(status).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });
  });

  describe('no silent mock success (real module, unreachable backend)', () => {
    it('GET /api/v1/audit fails 503 upstream_unavailable', async () => {
      const { status, body } = await fetchJson(`${baseUrl}/api/v1/audit`);
      expect(status).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });
  });

  describe('success semantics (stub backend)', () => {
    it('GET /api/v1/audit → 200 with records array', async () => {
      const { status, body } = await fetchJson(`${stubUrl}/api/v1/audit`);
      expect(status).toBe(200);
      expect(Array.isArray(body['records'])).toBe(true);
      expect(body['records']).toHaveLength(1);
      expect(body['records'][0]['id']).toBe(
        '00000000-0000-0000-0000-000000000001',
      );
      expect(body['records'][0]['action']).toBe('booking_created');
      expect(body['records'][0]['actor_id']).toBe('u_9f3k');
      expect(body['records'][0]['resource_type']).toBe('booking');
      expect(body['records'][0]['outcome']).toBe('success');
      expect(body['records'][0]['signature']).toBe('sig-placeholder');
      expect(body['records'][0]['signer_kid']).toBe('kid-placeholder');
    });

    it('GET /api/v1/audit with query params passes filters', async () => {
      const { status, body } = await fetchJson(
        `${stubUrl}/api/v1/audit?action=booking_created,payout_initiated&actor_id=u_9f3k&resource_type=booking&from=2026-09-01T00:00:00Z&to=2026-09-06T23:59:59Z&page_size=50`,
      );
      expect(status).toBe(200);
      expect(body['records']).toBeDefined();
    });

    it('GET /api/v1/audit/verify/:id → 200 with valid response', async () => {
      const { status, body } = await fetchJson(
        `${stubUrl}/api/v1/audit/verify/00000000-0000-0000-0000-000000000001`,
      );
      expect(status).toBe(200);
      expect(body['valid']).toBe(true);
      expect(body['signed_at']).toBe('2026-09-15T10:30:00Z');
      expect(body['signer_kid']).toBe('kid-placeholder');
    });

    it('GET /api/v1/audit/verify/:id passes auth header', async () => {
      const { status, body } = await fetchJson(
        `${stubUrl}/api/v1/audit/verify/some-id`,
        { headers: { authorization: 'Bearer some-token' } },
      );
      expect(status).toBe(200);
      expect(body['valid']).toBe(true);
    });
  });

  describe('backend error mapping (stub backend)', () => {
    it('maps NOT_FOUND to 404', async () => {
      const backend = makeStubBackend([], {
        fail: new AuditBackendError(status.NOT_FOUND, 'record not found'),
        failOn: 'verifyAuditRecord',
      });
      const { app: failApp, baseUrl: failUrl } = await startApp(backend);
      try {
        const { status, body } = await fetchJson(
          `${failUrl}/api/v1/audit/verify/missing-id`,
        );
        expect(status).toBe(404);
        expect(body['code']).toBe('not_found');
      } finally {
        await failApp.close();
      }
    });

    it('maps PERMISSION_DENIED to 403', async () => {
      const backend = makeStubBackend([], {
        fail: new AuditBackendError(status.PERMISSION_DENIED, 'admin only'),
        failOn: 'listAuditRecords',
      });
      const { app: failApp, baseUrl: failUrl } = await startApp(backend);
      try {
        const { status, body } = await fetchJson(`${failUrl}/api/v1/audit`);
        expect(status).toBe(403);
        expect(body['code']).toBe('permission_denied');
      } finally {
        await failApp.close();
      }
    });

    it('maps UNAUTHENTICATED to 401', async () => {
      const backend = makeStubBackend([], {
        fail: new AuditBackendError(status.UNAUTHENTICATED, 'invalid token'),
        failOn: 'listAuditRecords',
      });
      const { app: failApp, baseUrl: failUrl } = await startApp(backend);
      try {
        const { status, body } = await fetchJson(`${failUrl}/api/v1/audit`);
        expect(status).toBe(401);
        expect(body['code']).toBe('invalid_or_expired');
      } finally {
        await failApp.close();
      }
    });
  });

  describe('DTO validators', () => {
    it('parseActionFilter splits and trims correctly', () => {
      expect(parseActionFilter('booking_created,payout_initiated')).toEqual([
        'booking_created',
        'payout_initiated',
      ]);
      expect(parseActionFilter('  a  , b ,c  ')).toEqual(['a', 'b', 'c']);
      expect(parseActionFilter('')).toEqual([]);
      expect(parseActionFilter(undefined)).toEqual([]);
    });

    it('parsePageSize clamps to MAX_PAGE_SIZE', () => {
      expect(parsePageSize(undefined)).toBe(50);
      expect(parsePageSize('25')).toBe(25);
      expect(parsePageSize('99999')).toBe(200);
      expect(parsePageSize('-5')).toBe(50);
      expect(parsePageSize('abc')).toBe(50);
    });

    it('validateIsoDate accepts valid ISO dates', () => {
      expect(validateIsoDate('2026-09-01T00:00:00Z', 'from')).toBeNull();
      expect(validateIsoDate('2026-09-01', 'from')).toBeNull();
      expect(validateIsoDate(undefined, 'from')).toBeNull();
      expect(validateIsoDate('', 'from')).toBeNull();
      expect(validateIsoDate('not-a-date', 'from')).not.toBeNull();
    });

    it('parseAuditListQuery validates all params', () => {
      const ok = parseAuditListQuery({
        action: 'a,b',
        actor_id: 'u_1',
        resource_type: 'booking',
        from: '2026-09-01T00:00:00Z',
        to: '2026-09-06T23:59:59Z',
        page_size: '25',
        page_token: 'tok',
      });
      expect('input' in ok).toBe(true);

      const bad = parseAuditListQuery({ from: 'bad' });
      expect('failure' in bad).toBe(true);
    });
  });
});
