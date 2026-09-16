import { NextResponse } from 'next/server';
import type { NextRequest } from 'next/server';

/**
 * Protected route proxy with real JWT validation (TKT-070).
 *
 * Next.js 16 `proxy` file convention (renamed from `middleware`).
 * Checks for `csprng_auth_token` cookie on protected routes
 * (`/dashboard`, `/dashboard/*`). If present, validates the JWT
 * by calling `POST /api/v1/auth/validate` against the Gateway.
 * If validation fails or no cookie exists, redirects to `/auth/login`.
 */

const protectedPaths = ['/dashboard', '/dashboard/*'];

function isProtectedRoute(pathname: string): boolean {
  return protectedPaths.some((p) => {
    if (p.endsWith('/*')) {
      const prefix = p.slice(0, -2);
      return pathname === prefix || pathname.startsWith(prefix + '/');
    }
    return pathname === p;
  });
}

async function validateToken(token: string): Promise<boolean> {
  const gatewayBase = process.env['NEXT_PUBLIC_GATEWAY_URL'] ?? '';
  try {
    const res = await fetch(`${gatewayBase}/api/v1/auth/validate`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${token}`,
        'Idempotency-Key': crypto.randomUUID(),
      },
      body: JSON.stringify({ assertion: token }),
    });
    return res.ok;
  } catch {
    return false;
  }
}

export async function proxy(request: NextRequest) {
  const pathname = request.nextUrl.pathname;

  if (!isProtectedRoute(pathname)) {
    return NextResponse.next();
  }

  const authCookie = request.cookies.get('csprng_auth_token');

  if (!authCookie) {
    const url = request.nextUrl.clone();
    url.pathname = '/auth/login';
    url.searchParams.set('redirect', pathname);
    return NextResponse.redirect(url);
  }

  const token = authCookie.value;

  // Validate the JWT against the Gateway
  try {
    const isValid = await validateToken(token);
    if (!isValid) {
      const url = request.nextUrl.clone();
      url.pathname = '/auth/login';
      url.searchParams.set('reason', 'unauthorized');
      return NextResponse.redirect(url);
    }
  } catch {
    const url = request.nextUrl.clone();
    url.pathname = '/auth/login';
    url.searchParams.set('reason', 'unavailable');
    return NextResponse.redirect(url);
  }

  return NextResponse.next();
}

export const config = {
  matcher: ['/dashboard', '/dashboard/:path*'],
};
