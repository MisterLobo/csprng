import { NextRequest, NextResponse } from 'next/server';

import { gatewayBase } from '@/lib/auth/api';

/**
 * Reload-safe bookings-list proxy (TKT-399).
 *
 * The bookings page used to call the gateway directly with a bearer read
 * from the TKT-070 in-memory token cache. That cache
 * survives navigation but NOT a hard refresh, so a refreshed page sent
 * the call without a credential and the gateway's fail-closed 401 landed
 * on the page's error state — a signed-in user could not read bookings
 * after reloading.
 *
 * This handler is the fix. It reads the durable `csprng_auth_token`
 * session cookie **server-side** (the cookie is `HttpOnly`, so JavaScript
 * can never see it), attaches it as the single upstream bearer, and
 * forwards to the gateway. The browser holds no credential for this call
 * and sends no bearer of its own.
 *
 * Only `cursor` and `page_size` are passed through. The upstream request
 * carries exactly one header — the bearer — and the browser's own cookie
 * header is NOT forwarded upstream: it would ship a second copy of the
 * same credential to the gateway origin for no gain.
 *
 * Only the upstream's STATUS and BODY are forwarded. None of the
 * upstream's response headers are copied to the browser, the cookie
 * value is never echoed in the body or a browser-readable header, and
 * nothing is logged. This is a GET with no body and no state-changing
 * effect, so it carries no CSRF surface of its own.
 */

/** The durable session cookie — `HttpOnly`, server-side only. */
const SESSION_COOKIE = 'csprng_auth_token';

/** The gateway's bookings-list endpoint. */
const BOOKINGS_UPSTREAM_PATH = '/api/v1/bookings';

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
  message: 'Bookings service is temporarily unavailable.',
};

/** The gateway answered, but not with something this endpoint can relay. */
const UPSTREAM_ERROR: ErrorEnvelope = {
  code: 'upstream_error',
  message: 'Bookings service returned an unexpected response.',
};

/** Parse an upstream body as JSON; `undefined` when it is not JSON. */
function parseJsonBody(raw: string): unknown {
  try {
    return JSON.parse(raw) as unknown;
  } catch {
    return undefined;
  }
}

/**
 * Forward the page's bookings-list GET to the gateway with the session
 * bearer attached. The request carries no body.
 */
export async function GET(request: NextRequest) {
  const token = request.cookies.get(SESSION_COOKIE)?.value ?? '';
  if (token.length === 0) {
    return NextResponse.json(UNAUTHENTICATED, { status: 401 });
  }

  const params = new URLSearchParams();
  const cursor = request.nextUrl.searchParams.get('cursor');
  if (cursor !== null) params.set('cursor', cursor);
  const pageSize = request.nextUrl.searchParams.get('page_size');
  if (pageSize !== null) params.set('page_size', pageSize);

  let upstream: Response;
  try {
    upstream = await fetch(
      `${gatewayBase()}${BOOKINGS_UPSTREAM_PATH}?${params.toString()}`,
      {
        method: 'GET',
        headers: {
          Authorization: `Bearer ${token}`,
        },
      },
    );
  } catch {
    return NextResponse.json(UPSTREAM_UNAVAILABLE, { status: 503 });
  }

  const raw = await upstream.text().catch(() => '');
  const parsed = parseJsonBody(raw);

  // A failed upstream is relayed with its own status and body.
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
