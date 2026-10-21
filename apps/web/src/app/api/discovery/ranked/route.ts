import { NextRequest, NextResponse } from 'next/server';

import { gatewayBase } from '@/lib/auth/api';

/**
 * Refresh-safe ranked-discovery proxy (TKT-290a).
 *
 * The landing page's ranked POST used to ride the browser's own
 * `Authorization: Bearer <Core JWT>` header, read from the TKT-070
 * in-memory token cache (`@/lib/token-store`). That cache survives
 * navigation but NOT a hard refresh, so a refreshed page sent the call
 * header-less, the gateway's fail-closed 401 landed on the page's
 * fallback, and a logged-in user could not search again until they
 * navigated instead of refreshing.
 *
 * This handler is the fix. It reads the durable `csprng_auth_token`
 * cookie **server-side** — the cookie is `HttpOnly`, so JavaScript can
 * never see it — attaches the bearer, and forwards to the gateway. The
 * browser never holds the JWT and never sends an `Authorization` header
 * for this call.
 *
 * The cookie's attributes are untouched (`HttpOnly`, `Path=/`,
 * `SameSite=Lax`); a Lax cookie is not sent on a cross-site POST, so
 * this endpoint is not a cross-site CSRF surface.
 *
 * The upstream request carries EXACTLY two headers — `Content-Type` and
 * `Authorization`. The browser's own `Cookie` header is NOT forwarded
 * upstream: it would ship a second copy of the same credential to the
 * gateway origin for no gain.
 *
 * Only the upstream's STATUS and BODY are forwarded. None of the
 * upstream's response headers are copied to the browser, and the cookie
 * value is never echoed in the body, never written to a browser-readable
 * header, and never logged.
 */

/** The durable session cookie — `HttpOnly`, server-side only. */
const SESSION_COOKIE = 'csprng_auth_token';

/** The gateway's ranked-discovery endpoint. */
const RANKED_UPSTREAM_PATH = '/api/v1/discovery/ranked';

/**
 * The gateway's generic error envelope shape (`{code, message}`) — the
 * same shape a discovery error already takes on this path, so the
 * browser sees one error shape for one failure regardless of which
 * layer produced it.
 */
interface ErrorEnvelope {
  code: string;
  message: string;
}

/** No session cookie: the proxy fails closed without calling the gateway. */
const UNAUTHENTICATED: ErrorEnvelope = {
  code: 'unauthenticated',
  message: 'Session expired or invalid. Please sign in again.',
};

/** The gateway could not be reached at all. */
const UPSTREAM_UNAVAILABLE: ErrorEnvelope = {
  code: 'upstream_unavailable',
  message: 'Discovery service is temporarily unavailable.',
};

/** The gateway answered, but not with something this endpoint can relay. */
const UPSTREAM_ERROR: ErrorEnvelope = {
  code: 'upstream_error',
  message: 'Discovery service returned an unexpected response.',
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
 * Forward the page's ranked POST to the gateway with the session bearer
 * attached. The body is relayed verbatim (ADR-035 Option G — the page
 * posts only `{structuredEnvelope, modelVersion}`).
 */
export async function POST(request: NextRequest) {
  const token = request.cookies.get(SESSION_COOKIE)?.value ?? '';
  if (token.length === 0) {
    return NextResponse.json(UNAUTHENTICATED, { status: 401 });
  }

  const body = await request.text().catch(() => '');

  let upstream: Response;
  try {
    upstream = await fetch(`${gatewayBase()}${RANKED_UPSTREAM_PATH}`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${token}`,
      },
      body,
    });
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
