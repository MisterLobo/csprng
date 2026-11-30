import { NextRequest, NextResponse } from 'next/server';

import { gatewayBase } from '@/lib/auth/api';

/**
 * App-side join-ticket mint proxy (TKT-207y, ADR-022b Deferred row 12).
 *
 * The browser holds no bearer reliably — the web app's token cache is
 * in-memory (`apps/web/src/lib/token-store.ts`) and is lost on a hard
 * refresh — so this handler bridges the durable `csprng_auth_token`
 * session cookie to the gateway mint route server-side, following the
 * TKT-290a cookie→bearer precedent's shape
 * (`apps/web/src/app/api/discovery/providers/route.ts`).
 *
 * Unlike that precedent, this route is a STATE-CHANGING POST issuing the
 * room-admission credential, so it carries its own CSRF boundary and
 * takes NOTHING of the precedent's GET exemption:
 *  - Inbound: the request `Origin` must name one of the web app's own
 *    origin(s) — missing or non-allowlisted is dropped BEFORE any
 *    upstream call — and `Content-Type` must be `application/json`,
 *    which a cross-origin page can only produce after a successful
 *    CORS preflight.
 *  - Outbound: the server-to-server fetch sets an explicit
 *    `Origin: <web-app-origin>` header, which the gateway mint route's
 *    own fail-closed allowlist (TKT-207x) admits. A server-side fetch
 *    sends no `Origin` of its own, so without this the gateway's
 *    "missing Origin is dropped" rule could never be satisfied.
 *
 * The session cookie is read in server code only. The bearer is attached
 * to the upstream gateway call server-side; the browser never holds it
 * and never sends an `Authorization` header for this call. The cookie
 * value is never written to any response header, log, or body.
 *
 * Fail-closed: any upstream refusal (non-2xx, unreachable, malformed
 * body) errors with no ticket returned — the browser is not admitted.
 */

/** The durable session cookie — `HttpOnly`, server-side only. */
const SESSION_COOKIE = 'csprng_auth_token';

/** The gateway's join-ticket mint endpoint (TKT-207x). */
const JOIN_TICKET_UPSTREAM_PATH = '/api/v1/auth/join-ticket';

/**
 * The web app's own origin(s), parsed from the same `CORS_ORIGIN` source
 * the gateway parses (`apps/gateway/src/main.ts:40-44`, reused by the
 * TKT-207x mint route) — comma-separated, default `http://localhost:3000`.
 * Read at call time so the deployed environment's value governs.
 */
function allowedOrigins(): string[] {
  return (process.env['CORS_ORIGIN'] ?? 'http://localhost:3000')
    .split(',')
    .map((o) => o.trim())
    .filter((o) => o.length > 0);
}

/** The web app's own origin, named explicitly on the outbound fetch. */
function webAppOrigin(): string {
  return allowedOrigins()[0] ?? 'http://localhost:3000';
}

/** The gateway's generic error envelope shape (`{code, message}`). */
interface ErrorEnvelope {
  code: string;
  message: string;
}

/** No session cookie: the proxy fails closed without calling the gateway. */
const UNAUTHENTICATED: ErrorEnvelope = {
  code: 'unauthenticated',
  message: 'Session expired or invalid. Please sign in again.',
};

/** The inbound Origin is missing or not the web app's own origin. */
const ORIGIN_NOT_ALLOWED: ErrorEnvelope = {
  code: 'origin_not_allowed',
  message: 'Origin not allowed',
};

/** The inbound Content-Type is not `application/json`. */
const CONTENT_TYPE_NOT_ALLOWED: ErrorEnvelope = {
  code: 'content_type_not_allowed',
  message: 'Content-Type must be application/json',
};

/** The request body is not `{room_id, peer_id}`. */
const INVALID_REQUEST: ErrorEnvelope = {
  code: 'invalid_request',
  message: 'room_id and peer_id are required',
};

/** The gateway could not be reached at all. */
const UPSTREAM_UNAVAILABLE: ErrorEnvelope = {
  code: 'upstream_unavailable',
  message: 'Join ticket service is temporarily unavailable.',
};

/** The gateway answered, but not with a usable ticket. */
const UPSTREAM_ERROR: ErrorEnvelope = {
  code: 'upstream_error',
  message: 'Join ticket service returned an unexpected response.',
};

/** Parse an upstream body as JSON; `undefined` when it is not JSON. */
function parseJsonBody(raw: string): unknown {
  try {
    return JSON.parse(raw) as unknown;
  } catch {
    return undefined;
  }
}

/** True for a plain JSON object (not an array, not null). */
function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

/**
 * Mint a join ticket through the gateway, bridging the session cookie to
 * the bearer server-side. The upstream refusal path errors with no ticket.
 */
export async function POST(request: NextRequest) {
  // This hop's CSRF boundary, checked before any upstream call.
  const origin = request.headers.get('origin');
  if (origin === null || !allowedOrigins().includes(origin)) {
    return NextResponse.json(ORIGIN_NOT_ALLOWED, { status: 403 });
  }
  const contentType = request.headers
    .get('content-type')
    ?.split(';')[0]
    .trim()
    .toLowerCase();
  if (contentType !== 'application/json') {
    return NextResponse.json(CONTENT_TYPE_NOT_ALLOWED, { status: 415 });
  }

  const token = request.cookies.get(SESSION_COOKIE)?.value ?? '';
  if (token.length === 0) {
    return NextResponse.json(UNAUTHENTICATED, { status: 401 });
  }

  const rawBody = await request.text().catch(() => '');
  const parsedBody = parseJsonBody(rawBody);
  const roomId = isPlainObject(parsedBody) ? parsedBody['room_id'] : undefined;
  const peerId = isPlainObject(parsedBody) ? parsedBody['peer_id'] : undefined;
  if (
    typeof roomId !== 'string' ||
    roomId.length === 0 ||
    typeof peerId !== 'string' ||
    peerId.length === 0
  ) {
    return NextResponse.json(INVALID_REQUEST, { status: 400 });
  }

  let upstream: Response;
  try {
    upstream = await fetch(`${gatewayBase()}${JOIN_TICKET_UPSTREAM_PATH}`, {
      method: 'POST',
      headers: {
        Authorization: ['Bearer', token].join(' '),
        'Content-Type': 'application/json',
        Origin: webAppOrigin(),
      },
      body: JSON.stringify({ room_id: roomId, peer_id: peerId }),
    });
  } catch {
    return NextResponse.json(UPSTREAM_UNAVAILABLE, { status: 503 });
  }

  const raw = await upstream.text().catch(() => '');
  const parsed = parseJsonBody(raw);

  // Any upstream refusal errors, no ticket returned. Only the upstream's
  // generic error code/message are relayed — never a ticket field, never
  // the credential.
  if (!upstream.ok) {
    const envelope: ErrorEnvelope =
      isPlainObject(parsed) &&
      typeof parsed['code'] === 'string' &&
      typeof parsed['message'] === 'string'
        ? { code: parsed['code'], message: parsed['message'] }
        : UPSTREAM_ERROR;
    return NextResponse.json(envelope, { status: upstream.status });
  }

  // A 2xx whose body is not a well-formed ticket is never relayed as a
  // success — it is an upstream error. The response carries EXACTLY the
  // gateway's two fields.
  if (
    !isPlainObject(parsed) ||
    typeof parsed['ticket'] !== 'string' ||
    parsed['ticket'].length === 0 ||
    typeof parsed['expires_at'] !== 'number' ||
    !Number.isFinite(parsed['expires_at'])
  ) {
    return NextResponse.json(UPSTREAM_ERROR, { status: 502 });
  }

  return NextResponse.json(
    { ticket: parsed['ticket'], expires_at: parsed['expires_at'] },
    { status: upstream.status },
  );
}
