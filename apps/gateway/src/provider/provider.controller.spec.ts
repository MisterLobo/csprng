import { INestApplication } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import type {
  NextFunction,
  Request as ExpressRequest,
  Response,
} from 'express';
import { readFileSync } from 'node:fs';
import { AddressInfo } from 'node:net';
import { of } from 'rxjs';
import { AuthProxyService } from '../auth/auth.service';
import type {
  GetPublicProviderProfileRequest,
  GetPublicProviderProfileResponse,
} from '../proto/csprng/provider/v1/provider';
import type { ProviderReadServiceClient } from './provider-grpc-tokens';
import { ProviderController } from './provider.controller';
import { ProviderReadService } from './provider.service';

/**
 * TKT-396 regression: when no tenant context was resolved from the
 * subdomain (e.g. the dev default host `localhost`), the public provider
 * read must still reach Core with tenant_id ABSENT so Core can apply its
 * dev-only CSPRNG_DEFAULT_APP_SLUG default. It must never 404 locally and
 * never fabricate or accept a client-supplied tenant hint.
 */

const PROVIDER_FIXTURE_ID = '11111111-1111-4111-8111-111111111111';
const TENANT_FIXTURE = '22222222-2222-4222-8222-222222222222';

const PROFILE: GetPublicProviderProfileResponse = {
  providerId: PROVIDER_FIXTURE_ID,
  displayName: 'Dr. Ada',
  serviceTypes: ['Math'],
  avatarUrl: '',
  slotDurationMinutes: 45,
};

interface ReadStub {
  getPublicProviderProfile: jest.Mock;
}

function makeReadStub(): ReadStub {
  return { getPublicProviderProfile: jest.fn(async () => PROFILE) };
}

async function startApp(read: ReadStub): Promise<{
  app: INestApplication;
  baseUrl: string;
}> {
  const moduleRef = await Test.createTestingModule({
    controllers: [ProviderController],
    providers: [
      { provide: ProviderReadService, useValue: read },
      // The public provider read does not use the auth proxy.
      { provide: AuthProxyService, useValue: {} },
    ],
  }).compile();
  const app = moduleRef.createNestApplication();
  // Simulate ONLY the server-side subdomain resolution that sets
  // req.tenantId. Client headers are deliberately not consulted here.
  app.use((req: ExpressRequest, _res: Response, next: NextFunction): void => {
    const resolved = req.headers['x-test-resolved-tenant'];
    if (typeof resolved === 'string' && resolved) {
      (req as unknown as Record<string, unknown>)['tenantId'] = resolved;
    }
    next();
  });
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

describe('public provider read — tenant context (TKT-396)', () => {
  it('no resolved tenant context: forwards with tenant_id absent and does NOT 404', async () => {
    const read = makeReadStub();
    const { app, baseUrl } = await startApp(read);
    try {
      const { status, body } = await fetchJson(
        `${baseUrl}/api/v1/providers/${PROVIDER_FIXTURE_ID}/public`,
      );
      expect(status).toBe(200);
      expect(body['displayName']).toBe('Dr. Ada');
      expect(body['code']).toBeUndefined();
      expect(read.getPublicProviderProfile).toHaveBeenCalledTimes(1);
      const args = read.getPublicProviderProfile.mock.calls[0];
      expect(args[0]).toBe(PROVIDER_FIXTURE_ID);
      expect(args[1]).toBeUndefined(); // no tenant fabricated
      expect(typeof args[2]).toBe('string'); // request id
    } finally {
      await app.close();
    }
  });

  it('resolved tenant context: forwards the tenant unchanged', async () => {
    const read = makeReadStub();
    const { app, baseUrl } = await startApp(read);
    try {
      const { status } = await fetchJson(
        `${baseUrl}/api/v1/providers/${PROVIDER_FIXTURE_ID}/public`,
        { headers: { 'x-test-resolved-tenant': TENANT_FIXTURE } },
      );
      expect(status).toBe(200);
      const args = read.getPublicProviderProfile.mock.calls[0];
      expect(args[1]).toBe(TENANT_FIXTURE);
    } finally {
      await app.close();
    }
  });

  it('never accepts a client-supplied tenant hint', async () => {
    const read = makeReadStub();
    const { app, baseUrl } = await startApp(read);
    try {
      const { status } = await fetchJson(
        `${baseUrl}/api/v1/providers/${PROVIDER_FIXTURE_ID}/public`,
        {
          headers: {
            'x-tenant-id': 'attacker-tenant',
            'x-tenant': 'attacker-tenant',
          },
        },
      );
      expect(status).toBe(200);
      const args = read.getPublicProviderProfile.mock.calls[0];
      expect(args[1]).toBeUndefined();
    } finally {
      await app.close();
    }
  });
});

describe('TKT-155g public read stays @Public (Core anonymous exclusion)', () => {
  it('keeps @Public on GET :providerId/public', () => {
    const source = readFileSync(`${__dirname}/provider.controller.ts`, 'utf8');
    expect(source).toMatch(/@Get\(':providerId\/public'\)\s*@Public\(\)/);
  });

  it('returns the profile for the BFF-style authenticated request', async () => {
    const read = makeReadStub();
    const { app, baseUrl } = await startApp(read);
    try {
      // The web bookingRequest -> /api/booking BFF attaches this single
      // bearer server-side; no browser-side credential is authored here.
      const { status, body } = await fetchJson(
        `${baseUrl}/api/v1/providers/${PROVIDER_FIXTURE_ID}/public`,
        { headers: { authorization: 'Bearer tkt155g-bff-session-token' } },
      );
      expect(status).toBe(200);
      expect(body['displayName']).toBe('Dr. Ada');
      expect(read.getPublicProviderProfile).toHaveBeenCalledTimes(1);
    } finally {
      await app.close();
    }
  });
});

describe('ProviderReadService gRPC wire shape (TKT-396)', () => {
  async function forwardedRequest(
    tenantId: string | undefined,
  ): Promise<GetPublicProviderProfileRequest> {
    let captured!: GetPublicProviderProfileRequest;
    const client = {
      getPublicProviderProfile: jest.fn(
        (req: GetPublicProviderProfileRequest) => {
          captured = req;
          return of(PROFILE);
        },
      ),
    } as unknown as ProviderReadServiceClient;
    const service = new ProviderReadService(client);
    await service.getPublicProviderProfile(
      PROVIDER_FIXTURE_ID,
      tenantId,
      'req-1',
    );
    return captured;
  }

  it('omits tenant_id on the Core request when none was resolved', async () => {
    const req = await forwardedRequest(undefined);
    expect(req.providerId).toBe(PROVIDER_FIXTURE_ID);
    expect(req).not.toHaveProperty('tenantId');
  });

  it('includes tenant_id on the Core request when resolved', async () => {
    const req = await forwardedRequest(TENANT_FIXTURE);
    expect(req.tenantId).toBe(TENANT_FIXTURE);
  });
});
