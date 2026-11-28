import { NextRequest, NextResponse } from 'next/server';

import { gatewayBase } from '@/lib/auth/api';

/**
 * POST-only refresh consumer (TKT-416c / ADR-017b D3, D9).
 *
 * The browser never reads the refresh credential: it lives in the
 * server-issued HttpOnly `csprng_refresh_token` cookie, scoped to
 * `/api/auth`. This route reads that cookie in server code and proxies the
 * credential to the Gateway's `POST /api/v1/auth/refresh`. Core owns the
 * rotation and single-use state; this handler only forwards and writes
 * the returned cookies. No mint or rotation symbol lives here.
 *
 * Cross-site calls are dropped before any upstream traffic: the inbound
 * `Origin` (or `Referer`) must parse and equal this route's own origin.
 * No extra token is required — a browser-readable one would reintroduce
 * the credential surface the HttpOnly cookie exists to remove.
 *
 * Responses echo the upstream status and its non-credential JSON fields.
 * Neither the presented credential nor any returned credential is echoed
 * in a response body, logged, or written to script-readable storage.
 */

const REFRESH_COOKIE = 'csprng_refresh_token';
const SESSION_COOKIE = 'csprng_auth_token';
const MAX_TOKEN_LENGTH = 8192;
const REFRESH_UPSTREAM_PATH = '/api/v1/auth/refresh';

const ORIGIN_NOT_ALLOWED = {
  code: 'origin_not_allowed',
  message: 'Origin not allowed.',
};

const UNAUTHENTICATED = {
  code: 'unauthenticated',
  message: 'Session expired or invalid. Please sign in again.',
};

const UPSTREAM_UNAVAILABLE = {
  code: 'upstream_unavailable',
  message: 'Refresh service is temporarily unavailable.',
};

const UPSTREAM_ERROR = {
  code: 'upstream_error',
  message: 'Refresh could not be completed.',
};

const METHOD_NOT_ALLOWED = {
  code: 'method_not_allowed',
  message: 'Method not allowed.',
};

/** True when the request arrived over TLS (directly or via proxy). */
function isHttps(request: NextRequest): boolean {
  if (request.nextUrl.protocol === 'https:') return true;
  const forwarded = request.headers.get('x-forwarded-proto');
  return forwarded?.split(',')[0]?.trim().toLowerCase() === 'https';
}

/**
 * Inline same-origin comparison against the request's own origin. No
 * shared helper and no environment allowlist: a missing header, an
 * unparseable value or a mismatch is a fail-closed refusal.
 */
function sameOrigin(request: NextRequest): boolean {
  const supplied =
    request.headers.get('origin') ?? request.headers.get('referer');
  if (supplied === null || supplied.length === 0) return false;
  try {
    return new URL(supplied).origin === request.nextUrl.origin;
  } catch {
    return false;
  }
}

/** The generic 405 answer for every method other than POST. */
function methodNotAllowed() {
  return NextResponse.json(METHOD_NOT_ALLOWED, { status: 405 });
}

export async function GET() {
  return methodNotAllowed();
}

export async function PUT() {
  return methodNotAllowed();
}

export async function PATCH() {
  return methodNotAllowed();
}

export async function DELETE() {
  return methodNotAllowed();
}

export async function HEAD() {
  return methodNotAllowed();
}

export async function OPTIONS() {
  return methodNotAllowed();
}

/**
 * Proxy a same-origin refresh. Errors are generic: no account, token or
 * upstream detail is reflected back to the caller.
 */
export async function POST(request: NextRequest) {
  if (!sameOrigin(request)) {
    return NextResponse.json(ORIGIN_NOT_ALLOWED, { status: 403 });
  }

  const credential = request.cookies.get(REFRESH_COOKIE)?.value ?? '';
  if (credential.length === 0 || credential.length > MAX_TOKEN_LENGTH) {
    return NextResponse.json(UNAUTHENTICATED, { status: 401 });
  }

  let upstream: Response;
  try {
    upstream = await fetch(`${gatewayBase()}${REFRESH_UPSTREAM_PATH}`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'Idempotency-Key': crypto.randomUUID(),
      },
      body: JSON.stringify({ token: credential }),
    });
  } catch {
    return NextResponse.json(UPSTREAM_UNAVAILABLE, { status: 503 });
  }

  if (!upstream.ok) {
    if (upstream.status === 503 || upstream.status === 502) {
      return NextResponse.json(UPSTREAM_UNAVAILABLE, { status: 503 });
    }
    if (upstream.status === 401) {
      return NextResponse.json(UNAUTHENTICATED, { status: 401 });
    }
    return NextResponse.json(UPSTREAM_ERROR, { status: 502 });
  }

  let parsed: unknown = null;
  try {
    parsed = await upstream.json();
  } catch {
    return NextResponse.json(UPSTREAM_ERROR, { status: 502 });
  }
  if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
    return NextResponse.json(UPSTREAM_ERROR, { status: 502 });
  }
  const payload = parsed as Record<string, unknown>;

  // Credential fields stay on the server: they become HttpOnly cookies,
  // never response JSON. Every other upstream field is echoed verbatim.
  const responseBody: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(payload)) {
    if (key === 'token' || key === 'refresh_token' || key === 'refreshToken') {
      continue;
    }
    responseBody[key] = value;
  }
  const response = NextResponse.json(responseBody, { status: upstream.status });

  const rotatedAccess = payload['token'];
  if (typeof rotatedAccess === 'string' && rotatedAccess.length > 0) {
    response.cookies.set(SESSION_COOKIE, rotatedAccess, {
      httpOnly: true,
      path: '/',
      sameSite: 'lax',
      secure: isHttps(request),
    });
  }
  const rotatedRefresh = payload['refresh_token'];
  if (typeof rotatedRefresh === 'string' && rotatedRefresh.length > 0) {
    response.cookies.set(REFRESH_COOKIE, rotatedRefresh, {
      httpOnly: true,
      path: '/api/auth',
      sameSite: 'lax',
      secure: isHttps(request),
    });
  }
  return response;
}
