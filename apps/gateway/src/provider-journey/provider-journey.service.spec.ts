import {
  HttpException,
  HttpStatus,
  INestApplication,
  ConsoleLogger,
} from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { status } from '@grpc/grpc-js';
import { AddressInfo } from 'node:net';
import {
  ProviderJourneyBackendError,
  metadataForProviderJourney,
} from './backends';
import { ProviderJourneyController } from './provider-journey.controller';
import {
  FORWARD_DEADLINE_MS,
  PROVIDER_JOURNEY_BACKEND,
  ProviderJourneyService,
  type ProviderJourneyBackend,
  type ProviderJourneyCallContext,
} from './provider-journey.service';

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
