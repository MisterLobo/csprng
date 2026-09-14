import { NextResponse } from 'next/server';
import type { NextRequest } from 'next/server';

/**
 * Protected route middleware stub for Phase 4 WASM/auth integration (TKT-070).
 *
 * Demonstrates middleware-level auth check without backend wiring.
 * Real enforcement connects to Gateway `/api/v1/auth/validate` (Phase 3) +
 * Core JWT validation (Phase 1/2) — deferred per TKT-070 Phase 4 scope.
 */
export function middleware(request: NextRequest) {
  const protectedPaths = ['/dashboard', '/dashboard/*'];
  const pathname = request.nextUrl.pathname;

  // Stub check: if path is protected, verify a mock session cookie.
  // Real wiring: validate `csprng_auth_token` cookie via cookie-isolation
  // and call Gateway `/api/v1/auth/validate` (no fetch here — UI stub only).
  const isProtected = protectedPaths.some((p) => {
    if (p.endsWith('/*')) {
      const prefix = p.slice(0, -2);
      return pathname === prefix || pathname.startsWith(prefix + '/');
    }
    return pathname === p;
  });

  if (isProtected) {
    const authCookie = request.cookies.get('csprng_auth_token');
    // Mock/demo only: no backend fetch. In production, this cookie
    // holds a Core JWT validated by middleware/gateway.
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
