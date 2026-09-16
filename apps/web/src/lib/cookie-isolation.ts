'use client';

/**
 * Cookie isolation helper for multi-tenant same-user login (TKT-070 B).
 *
 * When subdomain routing lands (A: gateway Host header -> DeriveTenancy),
 * each tenant subdomain (slug.brand.com) must have isolated cookies so
 * the same global identity (stable sub) can maintain independent sessions
 * per tenant (Tenant A tab vs Tenant B tab, separate cookies, no conflict).
 *
 * SCOPE NOTE (TKT-112): this helper is for genuinely CLIENT-READABLE demo
 * cookies only (e.g. `csprng_tenant_*` workspace hints). It MUST NOT be used
 * for the `csprng_auth_token` session cookie: `document.cookie` can never
 * carry `HttpOnly` (Chromium silently drops the whole write), so the
 * session cookie is issued server-side via `POST /api/auth/session`
 * (and cleared via `DELETE /api/auth/session`). Likewise,
 * `clearTenantCookie` below cannot clear `HttpOnly` server cookies.
 *
 * Localhost safety: `Domain` is omitted (host-only cookie) when the host
 * is localhost/loopback/single-label or when the requested domain does not
 * match the current host — Chromium rejects `Domain=localhost` and any
 * mismatched `Domain`, dropping the cookie. `Secure` is dropped on
 * plain-http for the same reason (a `Secure` cookie is never sent back
 * over http). Host-only cookies remain per-subdomain isolated in prod.
 */
function isLocalhostHost(host: string): boolean {
  return (
    host === 'localhost' ||
    host === '127.0.0.1' ||
    host === '::1' ||
    host === '[::1]' ||
    (!host.includes('.') && !host.includes(':'))
  );
}

/**
 * Resolve the `Domain` attribute: only emit it when the current host is the
 * requested domain or a subdomain of it (and not localhost). Otherwise
 * return undefined so the cookie is host-only and actually lands.
 */
function domainFor(
  requestedDomain: string | undefined,
  currentHost: string,
): string | undefined {
  if (!currentHost || isLocalhostHost(currentHost)) return undefined;
  const candidate =
    requestedDomain ?? (currentHost.includes('.') ? currentHost : undefined);
  if (!candidate) return undefined;
  if (currentHost === candidate || currentHost.endsWith(`.${candidate}`)) {
    return candidate;
  }
  return undefined;
}

/** `Secure` only over https — a `Secure` cookie set on plain-http never lands. */
function secureFor(explicit: boolean | undefined): boolean {
  if (typeof window !== 'undefined' && window.location.protocol !== 'https:') {
    return false;
  }
  return explicit !== false;
}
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
  // Domain isolation: only emit Domain when it matches the current host;
  // otherwise fall back to a host-only cookie so the write is not rejected.
  const domain = domainFor(options?.domain, currentHost);
  const cookieStr = [
    `${name}=${encodeURIComponent(value)}`,
    `Path=${options?.path ?? '/'}`,
    domain ? `Domain=${domain}` : '',
    `Max-Age=${options?.maxAge ?? 3600}`,
    secureFor(options?.secure) ? 'Secure' : '',
    `SameSite=${options?.sameSite ?? 'Lax'}`,
    // NOTE: no `HttpOnly` here — `document.cookie` cannot set it and
    // Chromium silently drops the entire cookie when it is present
    // (TKT-112). Session cookies go through POST /api/auth/session.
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
  // Client-side clear for client-readable cookies only — it cannot clear
  // `HttpOnly` server cookies (use DELETE /api/auth/session for those).
  const currentHost =
    typeof window !== 'undefined' ? window.location.hostname : '';
  const domainPart = domainFor(domain, currentHost);
  const parts = [
    `${name}=`,
    `Path=${path ?? '/'}`,
    domainPart ? `Domain=${domainPart}` : '',
    'Max-Age=0',
    secureFor(true) ? 'Secure' : '',
    'SameSite=Lax',
  ].filter(Boolean);
  document.cookie = parts.join('; ');
}
