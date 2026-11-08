import { of } from 'rxjs';
import type { ClientGrpc } from '@nestjs/microservices';
import {
  ServiceIdentityProvider,
  type ServiceIdentityConfig,
} from './service-identity';
import type { AuthServiceClient } from '../proto/csprng/auth/v1/auth';

/**
 * Service-identity acquisition tests (TKT-293j §3, §6): the pinned
 * cache/expiry rule (in-memory cache until `exp` minus
 * `min(30s, 10% TTL)`), fail-closed on mint failure, never a stale
 * retry, unconfigured → no token.
 */

const CONFIG: ServiceIdentityConfig = {
  issuer: 'test-service-issuer',
  subject: 'gateway-subject',
  tenantId: 'tenant-1',
  roles: ['c.provider'],
};

/** Build a fake JWT with the given iat/exp (unsigned — cache math only). */
function fakeJwt(iatSeconds: number, expSeconds: number): string {
  const header = Buffer.from(
    JSON.stringify({ alg: 'HS256', typ: 'JWT' }),
    'utf8',
  ).toString('base64url');
  const payload = Buffer.from(
    JSON.stringify({ sub: 's', iat: iatSeconds, exp: expSeconds }),
    'utf8',
  ).toString('base64url');
  return `${header}.${payload}.sig`;
}

/** Fake mint client counting calls; each call returns the next token. */
function fakeClient(tokens: string[], expiresIn = 3600) {
  let calls = 0;
  const service: Pick<AuthServiceClient, 'mintServiceIdentity'> = {
    mintServiceIdentity: (() => {
      const token = tokens[Math.min(calls, tokens.length - 1)] ?? '';
      calls += 1;
      return of({
        token: Buffer.from(token, 'utf8'),
        tokenType: 'Bearer',
        expiresIn,
        subject: 'gateway-subject',
        tenantId: 'tenant-1',
        roles: ['c.provider'],
        issuer: 'test-service-issuer',
      } as never);
    }) as never,
  };
  const client = {
    getService: () => service,
    close: jest.fn(),
  } as unknown as ClientGrpc;
  return { client, calls: () => calls };
}

describe('ServiceIdentityProvider (TKT-293j §6)', () => {
  it('mints once and serves the cache within the margin', async () => {
    const now = Math.floor(Date.now() / 1000);
    const token = fakeJwt(now - 10, now + 3600);
    const { client, calls } = fakeClient([token]);
    const provider = new ServiceIdentityProvider(client, CONFIG);

    expect(await provider.getToken()).toBe(token);
    expect(await provider.getToken()).toBe(token);
    expect(calls()).toBe(1);
  });

  it('re-mints past exp minus min(30s, 10% TTL) and never serves stale', async () => {
    const now = Math.floor(Date.now() / 1000);
    // TTL 60s → margin min(30, 6) = 6s → cutoff at exp-6. Use a token
    // minted "30s ago" with TTL 60: exp = now+30, cutoff = now+24.
    const stale = fakeJwt(now - 30, now + 30);
    const fresh = fakeJwt(now - 10, now + 3600);
    const { client, calls } = fakeClient([stale, fresh]);
    const provider = new ServiceIdentityProvider(client, CONFIG);

    // First call mints and caches `stale` (still 24s of margin left).
    expect(await provider.getToken()).toBe(stale);
    expect(calls()).toBe(1);

    // Force time past the cutoff: the cached token must be discarded
    // and re-minted, never served.
    const realNow = Date.now;
    Date.now = () => realNow() + 30_000;
    try {
      expect(await provider.getToken()).toBe(fresh);
    } finally {
      Date.now = realNow;
    }
    expect(calls()).toBe(2);
  });

  it('never presents a token already within the safety margin', async () => {
    const now = Math.floor(Date.now() / 1000);
    // TTL 60s, expires 3s from now → inside min(30, 6)=6s margin.
    const nearExpiry = fakeJwt(now - 57, now + 3);
    const { client, calls } = fakeClient([nearExpiry]);
    const provider = new ServiceIdentityProvider(client, CONFIG);

    expect(await provider.getToken()).toBeUndefined();
    expect(calls()).toBe(1);
  });

  it('fails closed on mint failure without retrying in-band', async () => {
    let calls = 0;
    const service = {
      mintServiceIdentity: () => {
        calls += 1;
        throw new Error('unreachable');
      },
    };
    const client = {
      getService: () => service,
      close: jest.fn(),
    } as unknown as ClientGrpc;
    const provider = new ServiceIdentityProvider(client, CONFIG);

    expect(await provider.getToken()).toBeUndefined();
    expect(calls).toBe(1);
    // A later call tries again (no cached stale token was ever served).
    expect(await provider.getToken()).toBeUndefined();
    expect(calls).toBe(2);
  });

  it('fails closed when unconfigured (no identity env)', async () => {
    const { client, calls } = fakeClient(['token']);
    const provider = new ServiceIdentityProvider(client, {
      ...CONFIG,
      issuer: '',
    });
    expect(await provider.getToken()).toBeUndefined();
    expect(calls()).toBe(0);
  });

  it('never caches a token whose expiry cannot be determined', async () => {
    const { client, calls } = fakeClient(['not-a-jwt', 'not-a-jwt'], 0);
    const provider = new ServiceIdentityProvider(client, CONFIG);
    expect(await provider.getToken()).toBe('not-a-jwt');
    expect(await provider.getToken()).toBe('not-a-jwt');
    expect(calls()).toBe(2);
  });
});
