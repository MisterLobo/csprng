/**
 * TKT-277e — origin classification (ADR-027 amendment D8).
 *
 * Deterministic: env overridden per test and restored; no network, no clock.
 * Covers operator / tenant / unknown (fail-closed) classification, cookie
 * namespace isolation, and the trusted-env override.
 */
import {
  ADMIN_ORIGIN_HEADER,
  classifyOrigin,
  cookieNameForOrigin,
  OPERATOR_COOKIE_PREFIX,
  TENANT_COOKIE_PREFIX,
} from './origin';

const KEYS = [
  'ADMIN_ORIGIN',
  'ADMIN_OPERATOR_HOSTS',
  'ADMIN_TENANT_HOSTS',
] as const;

describe('classifyOrigin (TKT-277e, D8)', () => {
  const saved: Partial<Record<(typeof KEYS)[number], string | undefined>> = {};

  beforeEach(() => {
    for (const k of KEYS) {
      saved[k] = process.env[k];
      delete process.env[k];
    }
  });

  afterEach(() => {
    for (const k of KEYS) {
      if (saved[k] === undefined) delete process.env[k];
      else process.env[k] = saved[k];
    }
  });

  it('classifies the recommendation-note operator host as operator', () => {
    expect(classifyOrigin('admin.csprng.io')).toBe('operator');
  });

  it('classifies the recommendation-note tenant host as tenant', () => {
    expect(classifyOrigin('tenant.csprng.io')).toBe('tenant');
  });

  it('strips ports before matching', () => {
    expect(classifyOrigin('admin.csprng.io:443')).toBe('operator');
    expect(classifyOrigin('tenant.csprng.io:3000')).toBe('tenant');
  });

  it('honours env-configured host lists over the recommendation defaults', () => {
    process.env['ADMIN_OPERATOR_HOSTS'] = 'ops.example.test';
    process.env['ADMIN_TENANT_HOSTS'] = 'founders.example.test';
    expect(classifyOrigin('ops.example.test')).toBe('operator');
    expect(classifyOrigin('founders.example.test')).toBe('tenant');
    // Recommendation defaults no longer apply once overridden.
    expect(classifyOrigin('admin.csprng.io')).toBeNull();
  });

  it('classifies localhost / loopback / in-cluster hosts as tenant (dev default)', () => {
    expect(classifyOrigin('localhost')).toBe('tenant');
    expect(classifyOrigin('localhost:3000')).toBe('tenant');
    expect(classifyOrigin('127.0.0.1')).toBe('tenant');
    expect(classifyOrigin('studio.local')).toBe('tenant');
    expect(classifyOrigin('admin.svc.cluster.local')).toBe('tenant');
  });

  it('fails closed on unknown origins: null, never operator', () => {
    expect(classifyOrigin('evil.example.test')).toBeNull();
    expect(classifyOrigin(null)).toBeNull();
    expect(classifyOrigin('')).toBeNull();
    expect(classifyOrigin('   ')).toBeNull();
    // Narrower-surface default (tenant) is the middleware's fail-closed
    // choice for a null classification — never the cross-tenant operator.
    expect(classifyOrigin('evil.example.test') ?? 'tenant').toBe('tenant');
    expect(classifyOrigin('evil.example.test') ?? 'tenant').not.toBe(
      'operator',
    );
  });

  it('the trusted env override wins over the Host header (TKT-277f edge)', () => {
    process.env['ADMIN_ORIGIN'] = 'operator';
    expect(classifyOrigin('tenant.csprng.io')).toBe('operator');
    process.env['ADMIN_ORIGIN'] = 'tenant';
    expect(classifyOrigin('admin.csprng.io')).toBe('tenant');
  });

  it('ignores an unrecognised ADMIN_ORIGIN value', () => {
    process.env['ADMIN_ORIGIN'] = 'banana';
    expect(classifyOrigin('tenant.csprng.io')).toBe('tenant');
  });
});

describe('per-origin cookie namespaces (tenant-scope isolation)', () => {
  it('operator and tenant cookie names never collide', () => {
    expect(cookieNameForOrigin('operator', 'session')).toBe(
      `${OPERATOR_COOKIE_PREFIX}session`,
    );
    expect(cookieNameForOrigin('tenant', 'session')).toBe(
      `${TENANT_COOKIE_PREFIX}session`,
    );
    expect(cookieNameForOrigin('operator', 'session')).not.toBe(
      cookieNameForOrigin('tenant', 'session'),
    );
  });

  it('the two namespaces are distinct prefixes', () => {
    expect(OPERATOR_COOKIE_PREFIX).not.toBe(TENANT_COOKIE_PREFIX);
    expect(TENANT_COOKIE_PREFIX).toContain('tenant');
    expect(OPERATOR_COOKIE_PREFIX).toContain('admin');
  });

  it('exposes the middleware header name pages read', () => {
    expect(ADMIN_ORIGIN_HEADER).toBe('x-admin-origin');
  });
});
