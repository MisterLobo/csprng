import { INestApplication } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { status } from '@grpc/grpc-js';
import { AddressInfo } from 'net';
import { BackendError } from '../auth/backends';
import { AuthProxyService } from '../auth/auth.service';
import { ProviderController } from '../provider/provider.controller';
import { ProviderReadService } from '../provider/provider.service';

const PUBKEY = Buffer.from(Array.from({ length: 32 }, (_, i) => i + 1));

interface AuthStub {
  fetchProviderPubkey: jest.Mock;
}

function makeAuthStub(behavior?: { fail?: BackendError }): AuthStub {
  return {
    fetchProviderPubkey: jest.fn(async () => {
      if (behavior?.fail) throw behavior.fail;
      return { pubkey: Buffer.from(PUBKEY) };
    }),
  };
}

async function startApp(authStub: AuthStub): Promise<{
  app: INestApplication;
  baseUrl: string;
}> {
  const moduleRef = await Test.createTestingModule({
    controllers: [ProviderController],
    providers: [
      {
        provide: ProviderReadService,
        useValue: { getPublicProviderProfile: async () => ({}) },
      },
      { provide: AuthProxyService, useValue: authStub },
    ],
  }).compile();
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

describe('TKT-125v provider-pubkey thin proxy', () => {
  it('denies a missing bearer with the generic 401 denial', async () => {
    const authStub = makeAuthStub();
    const { app, baseUrl } = await startApp(authStub);
    try {
      const { status: code, body } = await fetchJson(
        `${baseUrl}/api/v1/providers/prov-1/pubkey`,
      );
      expect(code).toBe(401);
      expect(body['code']).toBe('invalid_or_expired');
      expect(typeof body['request_id']).toBe('string');
      expect(authStub.fetchProviderPubkey).not.toHaveBeenCalled();
    } finally {
      await app.close();
    }
  });

  it('returns the provider pubkey base64-encoded for an authenticated caller', async () => {
    const authStub = makeAuthStub();
    const { app, baseUrl } = await startApp(authStub);
    try {
      const { status: code, body } = await fetchJson(
        `${baseUrl}/api/v1/providers/prov-1/pubkey`,
        { headers: { authorization: 'Bearer test-token' } },
      );
      expect(code).toBe(200);
      expect(body['pubkey']).toBe(PUBKEY.toString('base64'));
      expect(authStub.fetchProviderPubkey).toHaveBeenCalledWith(
        { providerId: 'prov-1' },
        expect.anything(),
      );
    } finally {
      await app.close();
    }
  });

  it('returns a generic miss for an unprovisioned provider', async () => {
    const authStub = makeAuthStub({
      fail: new BackendError(status.NOT_FOUND, 'FetchProviderPubkey: miss'),
    });
    const { app, baseUrl } = await startApp(authStub);
    try {
      const { status: code, body } = await fetchJson(
        `${baseUrl}/api/v1/providers/prov-1/pubkey`,
        { headers: { authorization: 'Bearer test-token' } },
      );
      expect(code).toBe(404);
      expect(body['code']).toBe('provider_not_found');
      expect(typeof body['request_id']).toBe('string');
    } finally {
      await app.close();
    }
  });

  it('maps a Core outage to the generic 503 upstream_unavailable', async () => {
    const authStub = makeAuthStub({
      fail: new BackendError(status.UNAVAILABLE, 'FetchProviderPubkey: down'),
    });
    const { app, baseUrl } = await startApp(authStub);
    try {
      const { status: code, body } = await fetchJson(
        `${baseUrl}/api/v1/providers/prov-1/pubkey`,
        { headers: { authorization: 'Bearer test-token' } },
      );
      expect(code).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
      expect(typeof body['request_id']).toBe('string');
    } finally {
      await app.close();
    }
  });
});
