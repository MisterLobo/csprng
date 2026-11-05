/**
 * Admin-surface origin classification (ADR-027 amendment D8, TKT-277e).
 *
 * One Next.js deployment (`apps/admin`) is served from two origins within
 * the admin surface, each with its own auth perimeter and its own session
 * store / cookie namespace:
 *
 * - **operator origin** — operator staff; allowlist-authorized,
 *   cross-tenant (ADR-025 §1). Cookie namespace: `csprng_admin_op_*`.
 * - **tenant origin** — tenant founders / tenant-admins; tenant-scope
 *   authorized (ADR-025). Cookie namespace: `csprng_admin_tenant_*`.
 *
 * Origin detection (application layer, non-blocking detail #1): the
 * request's `Host` header — preferring `x-forwarded-host` when the edge
 * supplies it — is classified against env-configured host lists. The
 * default values are the ADR-027 recommendation notes (`admin.csprng.io` /
 * `tenant.csprng.io`), which are NOT pinned: pinning is a deployment
 * decision owned by TKT-277f (host routing / edge wiring), and the edge may
 * override classification with a trusted `x-admin-origin` header instead.
 * Localhost development classifies as the tenant origin unless
 * `ADMIN_ORIGIN` overrides it, so the wizard is reachable in dev without
 * host rewriting.
 */

export type AdminOrigin = 'operator' | 'tenant';

/** Request header the middleware sets; pages read it via `getAdminOrigin`. */
export const ADMIN_ORIGIN_HEADER = 'x-admin-origin';

/** Per-origin cookie namespaces (D6(c) session/cookie requirements). */
export const OPERATOR_COOKIE_PREFIX = 'csprng_admin_op_';
export const TENANT_COOKIE_PREFIX = 'csprng_admin_tenant_';

export function cookieNameForOrigin(
  origin: AdminOrigin,
  suffix: string,
): string {
  const prefix =
    origin === 'operator' ? OPERATOR_COOKIE_PREFIX : TENANT_COOKIE_PREFIX;
  return `${prefix}${suffix}`;
}

/**
 * Recommendation-note defaults (ADR-027 D3/D8). NOT pinned values — the
 * deployment overrides via `ADMIN_OPERATOR_HOSTS` / `ADMIN_TENANT_HOSTS`
 * (comma-separated) once TKT-277f pins the hosts.
 */
const DEFAULT_OPERATOR_HOSTS = ['admin.csprng.io'];
const DEFAULT_TENANT_HOSTS = ['tenant.csprng.io'];

function hostList(envName: string, fallback: string[]): string[] {
  const raw = process.env[envName];
  if (!raw || raw.trim().length === 0) return fallback;
  return raw
    .split(',')
    .map((h) => h.trim().toLowerCase())
    .filter((h) => h.length > 0);
}

function stripPort(host: string): string {
  return host.split(':')[0]?.toLowerCase() ?? '';
}

/** Classify a raw Host / x-forwarded-host value into an origin. */
export function classifyOrigin(rawHost: string | null): AdminOrigin | null {
  // Trusted edge override (set by the host-routing edge, TKT-277f).
  const forced = process.env['ADMIN_ORIGIN'];
  if (forced === 'operator' || forced === 'tenant') return forced;
  if (!rawHost) return null;
  const host = stripPort(rawHost);
  if (host.length === 0) return null;
  if (hostList('ADMIN_OPERATOR_HOSTS', DEFAULT_OPERATOR_HOSTS).includes(host)) {
    return 'operator';
  }
  if (hostList('ADMIN_TENANT_HOSTS', DEFAULT_TENANT_HOSTS).includes(host)) {
    return 'tenant';
  }
  // Localhost / loopback / in-cluster dev: the tenant surface is the
  // default dev venue (wizard first); operators set ADMIN_ORIGIN=operator.
  if (
    host === 'localhost' ||
    host === '127.0.0.1' ||
    host === '[::1]' ||
    host === '::1' ||
    host.endsWith('.local') ||
    host.endsWith('.svc.cluster.local')
  ) {
    return 'tenant';
  }
  return null;
}
