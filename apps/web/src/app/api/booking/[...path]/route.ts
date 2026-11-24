import { NextRequest, NextResponse } from 'next/server';

import { gatewayBase } from '@/lib/auth/api';

/**
 * Reload-safe booking-create proxy (TKT-400).
 *
 * The booking create page used to call the gateway directly with a bearer
 * read from an in-memory token cache. That cache survives navigation but
 * NOT a hard refresh, so a refreshed page sent all four of its calls
 * without a credential and the gateway's fail-closed 401 landed on the
 * page's error state — a signed-in user could not create a booking after
 * reloading.
 *
 * This handler is the fix. It reads the durable HttpOnly session cookie
 * server-side, attaches it as the single upstream bearer, and forwards to
 * the gateway at `gatewayBase() + '/api/v1' + <client path> + <query>`.
 * The browser holds no credential for these calls and sends no bearer of
 * its own; no browser header is spread upstream and the gateway derives
 * the consumer identity from the verified bearer itself.
 *
 * Only the upstream's STATUS and BODY are forwarded. The cookie value is
 * never returned to the browser, never written to a response header, and
 * nothing is logged. A POST forwards its raw body bytes verbatim together
 * with the idempotency value under the header name this controller reads.
 */

/** The durable session cookie — server-side only. */
const SESSION_COOKIE = 'csprng_auth_token';

/** Generic error envelope shape, local to this route (TKT-290a pattern). */
interface ErrorEnvelope {
  code: string;
  message: string;
}

/** No session cookie: fail closed without calling the gateway. */
const UNAUTHENTICATED: ErrorEnvelope = {
  code: 'unauthenticated',
  message: 'Session expired or invalid. Please sign in again.',
};

/** The gateway could not be reached at all. */
const UPSTREAM_UNAVAILABLE: ErrorEnvelope = {
  code: 'upstream_unavailable',
  message: 'Booking service is temporarily unavailable.',
};

/** The gateway answered, but not with something this endpoint can relay. */
const UPSTREAM_ERROR: ErrorEnvelope = {
  code: 'upstream_error',
  message: 'Booking service returned an unexpected response.',
};

/** Parse an upstream body as JSON; `undefined` when it is not JSON. */
function parseJsonBody(raw: string): unknown {
  try {
    return JSON.parse(raw) as unknown;
  } catch {
    return undefined;
  }
}

interface RouteContext {
  params: Promise<{ path: string[] }>;
}

/** Shared forwarding handler behind both method exports. */
async function forward(
  request: NextRequest,
  context: RouteContext,
  method: 'GET' | 'POST',
): Promise<NextResponse> {
  const token = request.cookies.get(SESSION_COOKIE)?.value ?? '';
  if (token.length === 0) {
    return NextResponse.json(UNAUTHENTICATED, { status: 401 });
  }

  const { path } = await context.params;
  const clientPath = `/${path.join('/')}`;

  // ONE header object with ONE bearer literal (D2). Nothing from the
  // browser's own headers is copied here: the gateway re-stamps identity
  // from the verified bearer, so a browser-supplied identity is never read.
  const headers: Record<string, string> = {
    Authorization: `Bearer ${token}`,
  };

  let body: string | undefined;
  if (method === 'POST') {
    headers['Content-Type'] = 'application/json';
    const idempotencyKey = request.headers.get('idempotency-key') ?? '';
    if (idempotencyKey.length > 0) {
      headers['idempotency-key'] = idempotencyKey;
    }
    // Forward the raw bytes; the gateway validates the envelope bytes.
    body = await request.text().catch(() => '');
  }

  let upstream: Response;
  try {
    upstream = await fetch(
      `${gatewayBase()}/api/v1${clientPath}${request.nextUrl.search}`,
      { method, headers, body },
    );
  } catch {
    return NextResponse.json(UPSTREAM_UNAVAILABLE, { status: 503 });
  }

  const raw = await upstream.text().catch(() => '');
  const parsed = parseJsonBody(raw);

  // A failed upstream is relayed with its own status and body. None of
  // its own headers are copied to the browser.
  if (!upstream.ok) {
    if (parsed === undefined) {
      return new NextResponse(raw, {
        status: upstream.status,
        headers: { 'Content-Type': 'text/plain; charset=utf-8' },
      });
    }
    return NextResponse.json(parsed, { status: upstream.status });
  }

  // A 2xx whose body is not JSON (an ingress HTML error page, say) is
  // never relayed as a success — it is an upstream error.
  if (parsed === undefined) {
    return NextResponse.json(UPSTREAM_ERROR, { status: 502 });
  }

  return NextResponse.json(parsed, { status: upstream.status });
}

export async function GET(request: NextRequest, context: RouteContext) {
  return forward(request, context, 'GET');
}

export async function POST(request: NextRequest, context: RouteContext) {
  return forward(request, context, 'POST');
}
