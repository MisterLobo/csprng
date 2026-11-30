import { NextRequest, NextResponse } from 'next/server';

import { gatewayBase } from '@/lib/auth/api';

/**
 * Same-origin BFF revoke route (TKT-416d / ADR-017b D5).
 *
 * The browser calls ONLY this route. The route reads the server-issued
 * HttpOnly `csprng_auth_token` cookie and forwards the revoke to Core
 * through the existing Gateway proxy (`POST /api/v1/auth/revoke`). The
 * Gateway forwards and never initiates revocation; Core is the sole
 * writer. Browser code never calls the Gateway-only `authRevoke` client
 * or `/api/v1/auth/revoke` directly.
 *
 * Responses are generic: no account, token, credential or upstream
 * detail is reflected back, so sign-out cannot enumerate anything.
 */

const SESSION_COOKIE = 'csprng_auth_token';
const MAX_TOKEN_LENGTH = 8192;
const REVOKE_UPSTREAM_PATH = '/api/v1/auth/revoke';

const ORIGIN_NOT_ALLOWED = {
  code: 'origin_not_allowed',
  message: 'Origin not allowed.',
};

const UPSTREAM_UNAVAILABLE = {
  code: 'upstream_unavailable',
  message: 'Sign-out service is temporarily unavailable.',
};

const UPSTREAM_ERROR = {
  code: 'upstream_error',
  message: 'Sign-out could not be completed.',
};

const METHOD_NOT_ALLOWED = {
  code: 'method_not_allowed',
  message: 'Method not allowed.',
};

/** Inline same-origin comparison; a missing or unparseable Origin fails closed. */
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

/** Forward the revoke through the Gateway proxy, with a generic answer. */
export async function POST(request: NextRequest) {
  if (!sameOrigin(request)) {
    return NextResponse.json(ORIGIN_NOT_ALLOWED, { status: 403 });
  }

  const token = request.cookies.get(SESSION_COOKIE)?.value ?? '';
  if (token.length === 0 || token.length > MAX_TOKEN_LENGTH) {
    // No credential to revoke: a generic ack, never an enumeration.
    return NextResponse.json({ revoked: false });
  }

  let upstream: Response;
  try {
    upstream = await fetch(`${gatewayBase()}${REVOKE_UPSTREAM_PATH}`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${token}`,
        'Idempotency-Key': crypto.randomUUID(),
      },
      body: JSON.stringify({ token }),
    });
  } catch {
    return NextResponse.json(UPSTREAM_UNAVAILABLE, { status: 503 });
  }

  if (!upstream.ok) {
    return NextResponse.json(UPSTREAM_ERROR, { status: 502 });
  }
  // Echo only a generic ack; upstream detail never crosses this boundary.
  return NextResponse.json({ revoked: true });
}
