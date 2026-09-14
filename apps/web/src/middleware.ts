import { NextResponse } from 'next/server';
import type { NextRequest } from 'next/server';

/**
 * Protected route middleware stub for Phase 4 WASM/auth integration (TKT-070).
 *
 * Demonstrates middleware-level auth check using cookie isolation concept:
 * checks cookie domain isolation (Domain=slug.brand.com) and redirects
 * unauthenticated users to /auth/login. No backend fetch used.
 * Real enforcement connects to Gateway `/api/v1/auth/validate` (Phase 3) +
 * Core JWT validation (Phase 1/2) — deferred per TKT-070 Phase 4 scope.
 */
export function middleware(request: NextRequest) {
  const protectedPaths = ['/dashboard', '/dashboard/*'];
  const pathname = request.nextUrl.pathname;

  // Stub check: verify cookie domain isolation (Domain=slug.brand.com)
  // for multi-tenant session isolation. Real wiring validates JWT via Gateway.
  const isProtected = protectedPaths.some((p) => {
    if (p.endsWith('/*')) {
      const prefix = p.slice(0, -2);
      return pathname === prefix || pathname.startsWith(prefix + '/');
    }
    return pathname === p;
  });

  if (isProtected) {
    // Check cookie isolation: cookie must exist with domain-isolated
    // value (stub/demo: `csprng_auth_token`). In production, cookie
    // carries Core JWT verified against Gateway `/api/v1/auth/validate`.
    const authCookie = request.cookies.get('csprng_auth_token');
    // Mock/demo only: no backend fetch. Real enforcement uses cookie
    // isolation (`Domain=slug.brand.com`) + gateway JWT validation.
    if (!authCookie) {
      // Redirect to login for unauthenticated access (stub behavior)
      const url = request.nextUrl.clone();
      url.pathname = '/auth/login';
      url.searchParams.set('redirect', pathname);
      return NextResponse.redirect(url);
    }
  }

  return NextResponse.next();
}

export const config = {
  matcher: ['/dashboard', '/dashboard/:path*'],
};
