import { NextResponse, type NextRequest } from 'next/server';
import {
  ADMIN_ORIGIN_HEADER,
  classifyOrigin,
  cookieNameForOrigin,
  type AdminOrigin,
} from './lib/origin';

/**
 * Origin-aware middleware (ADR-027 D8, TKT-277e AC4).
 *
 * Applies the right perimeter and cookie namespace per origin:
 *
 * - **Classification**: `Host` (preferring `x-forwarded-host`) →
 *   `classifyOrigin` (env-configured host lists; recommendation-note
 *   defaults, overridable by the edge's trusted `x-admin-origin` header).
 *   Unclassified hosts default to the tenant perimeter (fail-closed toward
 *   the narrower, tenant-scoped surface — never the cross-tenant operator
 *   surface).
 * - **Perimeter**: the operator origin serves only operator work
 *   (`/provisioning`, `/settings`, `/`); tenant-origin-only routes
 *   (`/onboarding/*`, `/accept/*`) redirect to `/provisioning` from the
 *   operator origin. `/settings` and `/provisioning` on the tenant origin
 *   require the tenant-scoped session cookie (created at accept, D8);
 *   absent it, the visitor is sent to the accept entry point. The wizard
 *   (`/onboarding/*`) is deliberately NOT session-gated here: it carries
 *   the limited bootstrap credential (attach-only, enforced by the API),
 *   the same discipline as the web wizard.
 * - **Cookie namespace**: exposes the per-origin session cookie name as
 *   the `x-admin-session-cookie` response header so API-side session
 *   handling uses the right namespace; the session itself is created by
 *   `apps/ops` (server-side, same-origin) — the middleware never mints or
 *   accepts a session identifier from the client (D8 session-fixation
 *   rule).
 * - **Header injection**: `x-admin-origin` lets server components render
 *   origin-appropriate UI without re-deriving the classification.
 */

const TENANT_SESSION_GATED_PATHS = [
  '/provisioning',
  '/settings',
  '/tenant-onboard',
];

function hasPrefix(pathname: string, prefixes: string[]): boolean {
  return prefixes.some((p) => pathname === p || pathname.startsWith(`${p}/`));
}

export function middleware(request: NextRequest) {
  const { pathname } = request.nextUrl;
  const host =
    request.headers.get('x-forwarded-host') ?? request.headers.get('host');
  // A trusted edge (TKT-277f) may assert the origin directly; the
  // application-layer override is env-only here (no client-supplied
  // header trust), so a spoofed x-admin-origin header is ignored.
  const origin: AdminOrigin = classifyOrigin(host) ?? 'tenant';

  const sessionCookie = cookieNameForOrigin(origin, 'session');
  const hasSession = request.cookies.has(sessionCookie);

  // Operator origin: tenant-founder work does not exist here (D8).
  if (origin === 'operator' && pathname.startsWith('/onboarding')) {
    return NextResponse.redirect(new URL('/provisioning', request.url));
  }
  if (origin === 'operator' && pathname.startsWith('/accept')) {
    return NextResponse.redirect(new URL('/provisioning', request.url));
  }

  // Tenant origin: settings/provisioning require the tenant-scoped
  // session created at accept (D8 accept-to-session transition).
  if (
    origin === 'tenant' &&
    !hasSession &&
    hasPrefix(pathname, TENANT_SESSION_GATED_PATHS)
  ) {
    return NextResponse.redirect(new URL('/accept/invite', request.url));
  }

  const response = NextResponse.next();
  response.headers.set(ADMIN_ORIGIN_HEADER, origin);
  response.headers.set('x-admin-session-cookie', sessionCookie);
  return response;
}

export const config = {
  // Run on every route except Next.js internals and static assets.
  matcher: ['/((?!_next/static|_next/image|favicon.ico|.*\\..*).*)'],
};
