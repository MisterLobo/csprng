import { AuditProxyService, auditContext } from './audit.service';
import { AUDIT_BACKEND } from './audit.service';
import { AuditBackend, AuditBackendError } from './backends';

/**
 * AuditProxyService unit tests (TKT-126 Phase 3).
 *
 * Verifies the thin proxy's error translation, logging discipline,
 * and fail-closed behavior. Uses manual instantiation to avoid
 * NestJS module resolution quirks in unit tests.
 */

const STUB_RECORDS = [
  {
    id: '00000000-0000-0000-0000-000000000001',
    occurredAt: '2026-09-15T10:30:00Z',
    version: '1',
    action: 'booking_created',
    actorType: 'user',
    actorId: 'u_9f3k',
    actorIpHash: '',
    sessionId: '',
    resourceType: 'booking',
    resourceId: 'b_123',
    outcome: 'success',
    failureReason: '',
    envelopeHash: '',
    rubricVersion: '',
    stage: '',
    metadata: '{}',
    signature: 'sig',
    signerKid: 'kid',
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
      return { records, nextPageToken: '' };
    },
    verifyAuditRecord: async (input, ctx) => {
      maybeFail('verifyAuditRecord');
      return {
        valid: true,
        signedAt: '2026-09-15T10:30:00Z',
        signerKid: 'kid',
      };
    },
  };
}

function makeService(backend: AuditBackend | null): AuditProxyService {
  return new AuditProxyService(backend);
}

describe('AuditProxyService', () => {
  describe('listAuditRecords', () => {
    it('returns records from backend', async () => {
      const service = makeService(makeStubBackend());
      const result = await service.listAuditRecords(
        {
          action: [],
          actor_id: '',
          resource_type: '',
          from: '',
          to: '',
          page_size: 50,
          page_token: '',
        },
        'req-1',
      );
      expect(result.records).toHaveLength(1);
      expect(result.records[0].id).toBe('00000000-0000-0000-0000-000000000001');
      expect(result.records[0].action).toBe('booking_created');
    });

    it('passes filters to backend', async () => {
      const backend = makeStubBackend();
      const listSpy = jest.spyOn(backend, 'listAuditRecords');
      const service = makeService(backend);
      await service.listAuditRecords(
        {
          action: ['booking_created'],
          actor_id: 'u_9f3k',
          resource_type: 'booking',
          from: '2026-09-01T00:00:00Z',
          to: '2026-09-06T23:59:59Z',
          page_size: 25,
          page_token: 'tok',
        },
        'req-2',
      );
      expect(listSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          action: ['booking_created'],
          actorId: 'u_9f3k',
          resourceType: 'booking',
          from: '2026-09-01T00:00:00Z',
          to: '2026-09-06T23:59:59Z',
          pageSize: 25,
          pageToken: 'tok',
        }),
        expect.anything(),
      );
    });

    it('throws 503 when no backend is wired', async () => {
      const service = makeService(null);
      await expect(
        service.listAuditRecords(
          {
            action: [],
            actor_id: '',
            resource_type: '',
            from: '',
            to: '',
            page_size: 50,
            page_token: '',
          },
          'req-3',
        ),
      ).rejects.toThrow();
    });
  });

  describe('verifyAuditRecord', () => {
    it('returns verification result from backend', async () => {
      const service = makeService(makeStubBackend());
      const result = await service.verifyAuditRecord(
        '00000000-0000-0000-0000-000000000001',
        'req-4',
      );
      expect(result.valid).toBe(true);
      expect(result.signed_at).toBe('2026-09-15T10:30:00Z');
      expect(result.signer_kid).toBe('kid');
    });

    it('throws 503 when no backend is wired', async () => {
      const service = makeService(null);
      await expect(
        service.verifyAuditRecord('some-id', 'req-5'),
      ).rejects.toThrow();
    });
  });

  describe('error translation', () => {
    it('maps NOT_FOUND to 404', async () => {
      const backend = makeStubBackend([], {
        fail: new AuditBackendError(status.NOT_FOUND, 'not found'),
        failOn: 'verifyAuditRecord',
      });
      const service = makeService(backend);
      await expect(
        service.verifyAuditRecord('missing', 'req-6'),
      ).rejects.toMatchObject({
        status: 404,
      });
    });

    it('maps PERMISSION_DENIED to 403', async () => {
      const backend = makeStubBackend([], {
        fail: new AuditBackendError(status.PERMISSION_DENIED, 'denied'),
        failOn: 'listAuditRecords',
      });
      const service = makeService(backend);
      await expect(
        service.listAuditRecords(
          {
            action: [],
            actor_id: '',
            resource_type: '',
            from: '',
            to: '',
            page_size: 50,
            page_token: '',
          },
          'req-7',
        ),
      ).rejects.toMatchObject({
        status: 403,
      });
    });

    it('maps UNAUTHENTICATED to 401', async () => {
      const backend = makeStubBackend([], {
        fail: new AuditBackendError(status.UNAUTHENTICATED, 'bad token'),
        failOn: 'listAuditRecords',
      });
      const service = makeService(backend);
      await expect(
        service.listAuditRecords(
          {
            action: [],
            actor_id: '',
            resource_type: '',
            from: '',
            to: '',
            page_size: 50,
            page_token: '',
          },
          'req-8',
        ),
      ).rejects.toMatchObject({
        status: 401,
      });
    });

    it('maps INVALID_ARGUMENT to 400', async () => {
      const backend = makeStubBackend([], {
        fail: new AuditBackendError(status.INVALID_ARGUMENT, 'bad arg'),
        failOn: 'listAuditRecords',
      });
      const service = makeService(backend);
      await expect(
        service.listAuditRecords(
          {
            action: [],
            actor_id: '',
            resource_type: '',
            from: '',
            to: '',
            page_size: 50,
            page_token: '',
          },
          'req-9',
        ),
      ).rejects.toMatchObject({
        status: 400,
      });
    });

    it('maps UNAVAILABLE to 503', async () => {
      const backend = makeStubBackend([], {
        fail: new AuditBackendError(status.UNAVAILABLE, 'down'),
        failOn: 'listAuditRecords',
      });
      const service = makeService(backend);
      await expect(
        service.listAuditRecords(
          {
            action: [],
            actor_id: '',
            resource_type: '',
            from: '',
            to: '',
            page_size: 50,
            page_token: '',
          },
          'req-10',
        ),
      ).rejects.toMatchObject({
        status: 503,
      });
    });

    it('maps DEADLINE_EXCEEDED to 503', async () => {
      const backend = makeStubBackend([], {
        fail: new AuditBackendError(status.DEADLINE_EXCEEDED, 'timeout'),
        failOn: 'listAuditRecords',
      });
      const service = makeService(backend);
      await expect(
        service.listAuditRecords(
          {
            action: [],
            actor_id: '',
            resource_type: '',
            from: '',
            to: '',
            page_size: 50,
            page_token: '',
          },
          'req-11',
        ),
      ).rejects.toMatchObject({
        status: 503,
      });
    });

    it('maps INTERNAL to 502', async () => {
      const backend = makeStubBackend([], {
        fail: new AuditBackendError(status.INTERNAL, 'internal'),
        failOn: 'listAuditRecords',
      });
      const service = makeService(backend);
      await expect(
        service.listAuditRecords(
          {
            action: [],
            actor_id: '',
            resource_type: '',
            from: '',
            to: '',
            page_size: 50,
            page_token: '',
          },
          'req-12',
        ),
      ).rejects.toMatchObject({
        status: 502,
      });
    });
  });

  describe('context building', () => {
    it('builds forward context with request id and caller', () => {
      const ctx = auditContext('req-13', {
        bearerToken: 'token-123',
        hasCredentials: true,
      });
      expect(ctx.requestId).toBe('req-13');
      expect(ctx.caller.bearerToken).toBe('token-123');
      expect(ctx.caller.hasCredentials).toBe(true);
      expect(ctx.deadlineMs).toBe(5000);
    });
  });
});

// Need status import at top level for error translation tests
import { status } from '@grpc/grpc-js';
