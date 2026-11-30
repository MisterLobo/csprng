import { Logger } from '@nestjs/common';
import { generateKeyPairSync } from 'node:crypto';
import * as jwt from 'jsonwebtoken';
import { AuthMiddleware } from './auth.middleware';

/**
 * TKT-310 — gateway acceptance of bootstrap-minted RS256 JWTs.
 *
 * Infra-free via the committed fake-Valkey seam: `jest.mock('ioredis')`
 * returns a default `FakeRedis` whose constructor ignores its arguments
 * and which implements exactly `get` + `disconnect`, backed by the
 * `mockValkey` map the spec seeds per test (`core:pubkey-bootstrap` /
 * `core:pubkey` → SPKI PEM, or the key absent). The middleware reads
 * `CSPRNG_MINT_TRANSIT` / `JWT_SECRET` at call time, so the spec flips
 * them per test without touching the mock.
 */
const mockValkey = new Map<string, string>();

jest.mock('ioredis', () => {
  return {
    __esModule: true,
    default: class FakeRedis {
      constructor(_url: string, _opts: unknown) {
        // Intentionally ignored: the fake is backed by `mockValkey`.
        void _url;
        void _opts;
      }

      async get(key: string): Promise<string | null> {
        return mockValkey.get(key) ?? null;
      }

      disconnect(): void {
        // No-op: nothing to release in the fake.
        void 0;
      }
    },
  };
});

const BOOTSTRAP_KID = 'bootstrap-phase1-hs256';
const CORE_KID = 'phase1-hs256';
const BOOTSTRAP_AUDIENCE = 'csprng-bootstrap';
const BOOTSTRAP_PURPOSE = 'tenant-bootstrap';
const HS256_SECRET = 'tkt310-test-hs256-secret';

interface KeyMaterial {
  privatePem: string;
  publicPem: string;
}

function makeRsaKeyPair(): KeyMaterial {
  const { privateKey, publicKey } = generateKeyPairSync('rsa', {
    modulusLength: 2048,
  });
  return {
    privatePem: privateKey.export({ format: 'pem', type: 'pkcs8' }).toString(),
    publicPem: publicKey.export({ format: 'pem', type: 'spki' }).toString(),
  };
}

let bootstrapKeys: KeyMaterial;
let coreKeys: KeyMaterial;
let otherKeys: KeyMaterial;

beforeAll(() => {
  bootstrapKeys = makeRsaKeyPair();
  coreKeys = makeRsaKeyPair();
  otherKeys = makeRsaKeyPair();
});

function signBootstrap(privatePem: string): string {
  return jwt.sign(
    {
      sub: 'founder-bootstrap-subject',
      purpose: BOOTSTRAP_PURPOSE,
      jti: 'tkt310-bootstrap-jti',
    },
    privatePem,
    {
      algorithm: 'RS256',
      keyid: BOOTSTRAP_KID,
      audience: BOOTSTRAP_AUDIENCE,
      expiresIn: '5m',
    },
  );
}

function signCore(privatePem: string): string {
  return jwt.sign({ sub: 'core-consumer-subject' }, privatePem, {
    algorithm: 'RS256',
    keyid: CORE_KID,
    expiresIn: '5m',
  });
}

interface RunResult {
  next: jest.Mock;
  statusCode: number;
  body: Record<string, unknown>;
}

function runMiddleware(init: {
  method: string;
  path: string;
  token?: string;
}): Promise<RunResult> {
  return new Promise((resolve) => {
    let finished = false;
    const finish = (statusCode: number, body: Record<string, unknown>) => {
      if (finished) return;
      finished = true;
      resolve({ next, statusCode, body });
    };
    const next = jest.fn(() => finish(0, {}));
    let statusCode = 0;
    const res = {
      status: (code: number) => {
        statusCode = code;
        return {
          json: (payload: Record<string, unknown>) => {
            finish(statusCode, payload);
            return undefined;
          },
        };
      },
    };
    const headers: Record<string, string> = {
      'x-request-id': 'tkt310-test-request',
    };
    if (init.token !== undefined) {
      headers.authorization = `Bearer ${init.token}`;
    }
    const req = { method: init.method, path: init.path, headers };
    new AuthMiddleware().use(req as never, res as never, next as never);
  });
}

function armTransit(): void {
  process.env.CSPRNG_MINT_TRANSIT = '1';
  process.env.REDIS_URL = 'redis://fake-valkey';
  delete process.env.VALKEY_URL;
  delete process.env.VALKEY_TLS_CA;
  process.env.JWT_SECRET = HS256_SECRET;
}

function disarmTransit(): void {
  delete process.env.CSPRNG_MINT_TRANSIT;
  process.env.REDIS_URL = 'redis://fake-valkey';
  delete process.env.VALKEY_URL;
  delete process.env.VALKEY_TLS_CA;
  process.env.JWT_SECRET = HS256_SECRET;
}

const ENV_KEYS = [
  'CSPRNG_MINT_TRANSIT',
  'REDIS_URL',
  'VALKEY_URL',
  'VALKEY_TLS_CA',
  'JWT_SECRET',
] as const;

let savedEnv: Record<string, string | undefined>;

beforeEach(() => {
  mockValkey.clear();
  savedEnv = {};
  for (const key of ENV_KEYS) {
    savedEnv[key] = process.env[key];
  }
});

afterEach(() => {
  for (const key of ENV_KEYS) {
    if (savedEnv[key] === undefined) {
      delete process.env[key];
    } else {
      process.env[key] = savedEnv[key];
    }
  }
});

describe('TKT-310 gateway bootstrap acceptance', () => {
  it('accepts bootstrap token on POST /v1/tenants', async () => {
    armTransit();
    mockValkey.set('core:pubkey-bootstrap', bootstrapKeys.publicPem);
    const token = signBootstrap(bootstrapKeys.privatePem);

    const result = await runMiddleware({
      method: 'POST',
      path: '/api/v1/tenants',
      token,
    });

    expect(result.next).toHaveBeenCalled();
    expect(result.statusCode).toBe(0);
  });

  it('accepts bootstrap token on PATCH /v1/tenants/:slug', async () => {
    armTransit();
    mockValkey.set('core:pubkey-bootstrap', bootstrapKeys.publicPem);
    const token = signBootstrap(bootstrapKeys.privatePem);

    const result = await runMiddleware({
      method: 'PATCH',
      path: '/api/v1/tenants/acme',
      token,
    });

    expect(result.next).toHaveBeenCalled();
    expect(result.statusCode).toBe(0);
  });

  it('accepts bootstrap token on GET /v1/tenants/:slug/status', async () => {
    armTransit();
    mockValkey.set('core:pubkey-bootstrap', bootstrapKeys.publicPem);
    const token = signBootstrap(bootstrapKeys.privatePem);

    const result = await runMiddleware({
      method: 'GET',
      path: '/api/v1/tenants/acme/status',
      token,
    });

    expect(result.next).toHaveBeenCalled();
    expect(result.statusCode).toBe(0);
  });

  it('accepts bootstrap token on GET /v1/tenants/:slug', async () => {
    armTransit();
    mockValkey.set('core:pubkey-bootstrap', bootstrapKeys.publicPem);
    const token = signBootstrap(bootstrapKeys.privatePem);

    const result = await runMiddleware({
      method: 'GET',
      path: '/api/v1/tenants/acme',
      token,
    });

    expect(result.next).toHaveBeenCalled();
    expect(result.statusCode).toBe(0);
  });

  it('accepts bootstrap token on GET /v1/tenants/:slug/invitations', async () => {
    armTransit();
    mockValkey.set('core:pubkey-bootstrap', bootstrapKeys.publicPem);
    const token = signBootstrap(bootstrapKeys.privatePem);

    const result = await runMiddleware({
      method: 'GET',
      path: '/api/v1/tenants/acme/invitations',
      token,
    });

    expect(result.next).toHaveBeenCalled();
    expect(result.statusCode).toBe(0);
  });

  it('denies bootstrap token on GET /v1/slugs/:slug/available', async () => {
    armTransit();
    mockValkey.set('core:pubkey-bootstrap', bootstrapKeys.publicPem);
    const token = signBootstrap(bootstrapKeys.privatePem);

    const result = await runMiddleware({
      method: 'GET',
      path: '/api/v1/slugs/acme/available',
      token,
    });

    expect(result.next).not.toHaveBeenCalled();
    expect(result.statusCode).toBe(401);
    expect(result.body['code']).toBe('invalid_or_expired');
  });

  it('denies bootstrap token on non-wizard route', async () => {
    armTransit();
    mockValkey.set('core:pubkey-bootstrap', bootstrapKeys.publicPem);
    const token = signBootstrap(bootstrapKeys.privatePem);

    const result = await runMiddleware({
      method: 'POST',
      path: '/api/v1/bookings',
      token,
    });

    expect(result.next).not.toHaveBeenCalled();
    expect(result.statusCode).toBe(401);
    expect(result.body['code']).toBe('invalid_or_expired');
  });

  it('still accepts Core token on its route', async () => {
    armTransit();
    mockValkey.set('core:pubkey', coreKeys.publicPem);
    const token = signCore(coreKeys.privatePem);

    const result = await runMiddleware({
      method: 'POST',
      path: '/api/v1/bookings',
      token,
    });

    expect(result.next).toHaveBeenCalled();
    expect(result.statusCode).toBe(0);
  });

  it('still accepts Core HS256 token when unarmed', async () => {
    disarmTransit();
    const token = jwt.sign({ sub: 'core-hs256-subject' }, HS256_SECRET, {
      algorithm: 'HS256',
      keyid: CORE_KID,
      expiresIn: '5m',
    });

    const result = await runMiddleware({
      method: 'POST',
      path: '/api/v1/bookings',
      token,
    });

    expect(result.next).toHaveBeenCalled();
    expect(result.statusCode).toBe(0);
  });

  it('denies bootstrap token signed by the wrong key', async () => {
    armTransit();
    mockValkey.set('core:pubkey-bootstrap', bootstrapKeys.publicPem);
    const token = signBootstrap(otherKeys.privatePem);

    const result = await runMiddleware({
      method: 'POST',
      path: '/api/v1/tenants',
      token,
    });

    expect(result.next).not.toHaveBeenCalled();
    expect(result.statusCode).toBe(401);
    expect(result.body['code']).toBe('invalid_or_expired');
  });

  it('denies HS256 bootstrap token when unarmed', async () => {
    disarmTransit();
    const token = jwt.sign(
      {
        sub: 'founder-bootstrap-subject',
        purpose: BOOTSTRAP_PURPOSE,
        jti: 'tkt310-hs256-bootstrap-jti',
      },
      HS256_SECRET,
      {
        algorithm: 'HS256',
        keyid: BOOTSTRAP_KID,
        audience: BOOTSTRAP_AUDIENCE,
        expiresIn: '5m',
      },
    );

    const result = await runMiddleware({
      method: 'POST',
      path: '/api/v1/tenants',
      token,
    });

    expect(result.next).not.toHaveBeenCalled();
    expect(result.statusCode).toBe(401);
    expect(result.body['code']).toBe('invalid_or_expired');
  });

  it('denies when core:pubkey-bootstrap is missing', async () => {
    armTransit();
    mockValkey.set('core:pubkey', coreKeys.publicPem);
    const token = signBootstrap(bootstrapKeys.privatePem);

    const result = await runMiddleware({
      method: 'POST',
      path: '/api/v1/tenants',
      token,
    });

    expect(result.next).not.toHaveBeenCalled();
    expect(result.statusCode).toBe(401);
    expect(result.body['code']).toBe('invalid_or_expired');
  });

  it('never logs the token', async () => {
    armTransit();
    mockValkey.set('core:pubkey-bootstrap', bootstrapKeys.publicPem);
    const acceptedToken = signBootstrap(bootstrapKeys.privatePem);
    const deniedToken = signBootstrap(otherKeys.privatePem);
    const sentinel = 'tkt310-sentinel-token-never-logged';

    const captured: string[] = [];
    const collect = (...args: unknown[]) => {
      captured.push(args.map((a) => String(a)).join(' '));
    };
    const spies = (['log', 'warn', 'error'] as const).map((m) =>
      jest.spyOn(Logger.prototype, m).mockImplementation(((...a: unknown[]) => {
        collect(...a);
      }) as never),
    );
    try {
      await runMiddleware({
        method: 'POST',
        path: '/api/v1/tenants',
        token: `${acceptedToken}.${sentinel}`,
      });
      await runMiddleware({
        method: 'POST',
        path: '/api/v1/bookings',
        token: deniedToken,
      });
      await runMiddleware({
        method: 'POST',
        path: '/api/v1/tenants',
        token: acceptedToken,
      });
    } finally {
      for (const spy of spies) {
        spy.mockRestore();
      }
    }

    for (const line of captured) {
      expect(line).not.toContain(sentinel);
      expect(line).not.toContain(acceptedToken);
      expect(line).not.toContain(deniedToken);
    }
  });
});

describe('TKT-293i gateway evidence-path public exemption', () => {
  it('allows cookieless GET on /api/v1/providers/join/evidence', async () => {
    const result = await runMiddleware({
      method: 'GET',
      path: '/api/v1/providers/join/evidence',
    });

    expect(result.next).toHaveBeenCalled();
    expect(result.statusCode).toBe(0);
  });

  it('allows cookieless POST on /api/v1/providers/join/evidence', async () => {
    const result = await runMiddleware({
      method: 'POST',
      path: '/api/v1/providers/join/evidence',
    });

    expect(result.next).toHaveBeenCalled();
    expect(result.statusCode).toBe(0);
  });

  it('still 401s a cookieless call on a non-exempt path', async () => {
    armTransit();

    const result = await runMiddleware({
      method: 'GET',
      path: '/api/v1/provider/settings',
    });

    expect(result.next).not.toHaveBeenCalled();
    expect(result.statusCode).toBe(401);
    expect(result.body['code']).toBe('invalid_or_expired');
  });
});
