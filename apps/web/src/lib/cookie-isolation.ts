'use client';

/**
 * Cookie isolation helper for multi-tenant same-user login (TKT-070 B).
 *
 * When subdomain routing lands (A: gateway Host header -> DeriveTenancy),
 * each tenant subdomain (slug.brand.com) must have isolated cookies so
 * the same global identity (stable sub) can maintain independent sessions
 * per tenant (Tenant A tab vs Tenant B tab, separate cookies, no conflict).
 *
 * This utility sets cookies with Domain restricted to the current host
 * subdomain (e.g., acme-corp.brand.com) rather than the parent domain.
 */
export function setTenantCookie(
  name: string,
  value: string,
  options?: {
    maxAge?: number;
    path?: string;
    secure?: boolean;
    sameSite?: 'Strict' | 'Lax' | 'None';
    domain?: string; // Explicit subdomain isolation: e.g., 'slug.brand.com'
  },
): void {
  const currentHost =
    typeof window !== 'undefined' ? window.location.hostname : '';
  // Domain isolation: cookie applies only to this subdomain (slug.brand.com),
  // not the parent domain. Explicit domain overrides derived host.
  const domainPart = options?.domain
    ? options.domain
    : currentHost.includes('.')
      ? currentHost
      : undefined;
  const cookieStr = [
    `${name}=${encodeURIComponent(value)}`,
    `Path=${options?.path ?? '/'}`,
    `Domain=${domainPart ?? currentHost}`,
    `Max-Age=${options?.maxAge ?? 3600}`,
    options?.secure !== false ? 'Secure' : '',
    `SameSite=${options?.sameSite ?? 'Lax'}`,
    'HttpOnly',
  ]
    .filter(Boolean)
    .join('; ');
  document.cookie = cookieStr;
}

export function clearTenantCookie(
  name: string,
  path?: string,
  domain?: string,
): void {
  const currentHost =
    typeof window !== 'undefined' ? window.location.hostname : '';
  const domainPart = domain
    ? domain
    : currentHost.includes('.')
      ? currentHost
      : undefined;
  document.cookie = `${name}=; Path=${path ?? '/'}; Domain=${domainPart ?? currentHost}; Max-Age=0; Secure; SameSite=Lax; HttpOnly`;
}
