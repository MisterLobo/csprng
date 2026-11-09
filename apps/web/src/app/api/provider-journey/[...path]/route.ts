import { randomUUID } from 'node:crypto';

import { NextRequest, NextResponse } from 'next/server';

import { gatewayBase } from '@/lib/auth/api';

/**
 * Same-origin provider-journey proxy (TKT-293c).
 *
 * The provider-journey client used to read its bearer from the in-memory
 * token cache, which a hard refresh clears. This handler is the fix: it
 * reads the durable `HttpOnly` `csprng_auth_token` cookie **server-side**,
 * attaches `Authorization: Bearer ***`, and forwards to the gateway at
 * `gatewayBase() + '/api/v1' + <client path>`. The cookie value is never
 * returned to the browser, never written to a response header, and never
 * logged.
 *
 * Contract highlights:
 *  - the client's `Idempotency-Key` header value is forwarded upstream as
 *    `x-idempotency-key` (the name the gateway controller reads);
 *  - the proxy resolves `x-request-id` (echoing the caller's value,
 *    generating one when absent) and emits that value on its own response
 *    — the gateway never sets the response header;
 *  - successful gateway payloads are unwrapped per route to the client's
 *    expected shape (`{settings}` → settings, `{block}` → block,
 *    `{override}` → override; `{deleted}` and the availability list already
 *    match and pass through);
 *  - the gateway's error envelope passes through unchanged;
 *  - deferred paths (invitations, evidence, profile) are answered 404
 *    not-yet-served WITHOUT forwarding — no gateway route exists for them;
 *  - a missing cookie fails closed with 401 `invalid_or_expired` and the
 *    gateway is never called.
 */

/** The durable session cookie — `HttpOnly`, server-side only. */
const SESSION_COOKIE = 'csprng_auth_token';

/** No session cookie: the proxy fails closed without calling the gateway. */
const UNAUTHENTICATED = {
  code: 'invalid_or_expired',
  message: 'Authentication failed',
};

/** The gateway could not be reached at all. */
const UPSTREAM_UNAVAILABLE = {
  code: 'upstream_unavailable',
  message: 'Provider journey service is temporarily unavailable.',
};

/** The gateway answered, but not with something this endpoint can relay. */
const UPSTREAM_ERROR = {
  code: 'upstream_error',
  message: 'Provider journey service returned an unexpected response.',
};

/** Deferred path (no gateway route exists): answered without forwarding. */
const NOT_YET_SERVED = {
  code: 'not_yet_served',
  message: 'This provider journey step is not yet served.',
};

/**
 * Deferred paths have no gateway route (verified by controller grep: only
 * the ten wave-1 routes are registered). Serving them from here turns a
 * silent/misleading gateway 404 into an auditable not-yet-served envelope.
 */
/**
 * The one no-auth contract (TKT-293f POST, TKT-293i GET):
 * `providers/join/evidence` carries auth `none` for both methods, so it
 * bypasses BOTH early gates (cookie 401 and deferred-path 404) and
 * forwards with no `Authorization` header.
 */
const EVIDENCE_PATH = '/providers/join/evidence';

function isDeferredPath(clientPath: string, method: string): boolean {
  // TKT-331i: POST /invitations/:token/accept is served by the
  // gateway redemption route, so it is served (authenticated: the
  // wizard establishes the server session before acceptInvite).
  // TKT-331j wave-2: the remaining invitation paths (context GET,
  // decline POST) and `/provider/profile` forward too — only
  // `/providers/*` stays deferred.
  void method;
  return clientPath.startsWith('/providers/');
}

/** Parse a body as JSON; `undefined` when it is not JSON. */
function parseJsonBody(raw: string): unknown {
  try {
    return JSON.parse(raw) as unknown;
  } catch {
    return undefined;
  }
}

/**
 * Unwrap the gateway's single-object payload per route to the client's
 * expected bare-object shape. Routes whose payload already matches the
 * client (`{deleted}`, the availability list) pass through untouched.
 */
function unwrapPayload(clientPath: string, parsed: unknown): unknown {
  if (typeof parsed !== 'object' || parsed === null) return parsed;
  const body = parsed as Record<string, unknown>;
  if (clientPath.endsWith('/settings') && 'settings' in body) {
    return body['settings'];
  }
  if (clientPath.includes('/blocks') && 'block' in body) {
    return body['block'];
  }
  if (clientPath.includes('/overrides') && 'override' in body) {
    return body['override'];
  }
  return parsed;
}

interface RouteContext {
  params: Promise<{ path: string[] }>;
}

/** Shared forwarding handler behind the five method exports. */
async function forward(
  request: NextRequest,
  context: RouteContext,
  method: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE',
): Promise<NextResponse> {
  const requestId = request.headers.get('x-request-id')?.trim() || randomUUID();
  const respond = (body: unknown, status: number): NextResponse =>
    NextResponse.json(body, {
      status,
      headers: { 'x-request-id': requestId },
    });

  const { path } = await context.params;
  const clientPath = `/${path.join('/')}`;
  const isEvidencePost = method === 'POST' && clientPath === EVIDENCE_PATH;
  const isIntakeGet = method === 'GET' && clientPath === EVIDENCE_PATH;
  // TKT-331j wave-2 transport: the token-scoped context GET and
  // decline POST are anonymous (token-is-credential — no session
  // cookie exists), so they join the no-auth exception. Accept is
  // NOT exempt (TKT-331i pins its session-cookie gate), and profile
  // paths get NO exception (anonymous refused with 401, as designed).
  const isInvitationAnonymous =
    clientPath.startsWith('/invitations/') &&
    !/^\/invitations\/[^/]+\/accept$/.test(clientPath);
  const isNoAuthException =
    isEvidencePost || isIntakeGet || isInvitationAnonymous;

  const token = isNoAuthException
    ? ''
    : (request.cookies.get(SESSION_COOKIE)?.value ?? '');
  if (!isNoAuthException && token.length === 0) {
    return respond(UNAUTHENTICATED, 401);
  }

  if (!isNoAuthException && isDeferredPath(clientPath, method)) {
    return respond({ ...NOT_YET_SERVED, request_id: requestId }, 404);
  }

  const headers: Record<string, string> = {
    'x-request-id': requestId,
  };
  if (!isNoAuthException) {
    headers['Authorization'] = `Bearer ${token}`;
  }
  const idempotencyKey = request.headers.get('idempotency-key');
  if (idempotencyKey) {
    headers['x-idempotency-key'] = idempotencyKey;
  }

  let body: string | undefined;
  if (method === 'POST' || method === 'PUT' || method === 'PATCH') {
    const raw = await request.text().catch(() => '');
    if (raw.length > 0) {
      body = raw;
      headers['Content-Type'] = 'application/json';
    }
  }

  let upstream: Response;
  try {
    upstream = await fetch(`${gatewayBase()}/api/v1${clientPath}`, {
      method,
      headers,
      body,
    });
  } catch {
    return respond(UPSTREAM_UNAVAILABLE, 503);
  }

  const raw = await upstream.text().catch(() => '');
  const parsed = parseJsonBody(raw);

  // A failed upstream is relayed with its own status and body (the
  // gateway's error envelope passes through unchanged).
  if (!upstream.ok) {
    if (parsed === undefined) {
      return new NextResponse(raw, {
        status: upstream.status,
        headers: {
          'Content-Type': 'text/plain; charset=utf-8',
          'x-request-id': requestId,
        },
      });
    }
    return respond(parsed, upstream.status);
  }

  // A 2xx whose body is not JSON is never relayed as a success.
  if (parsed === undefined) {
    return respond(UPSTREAM_ERROR, 502);
  }

  return respond(unwrapPayload(clientPath, parsed), upstream.status);
}

export async function GET(request: NextRequest, context: RouteContext) {
  return forward(request, context, 'GET');
}

export async function POST(request: NextRequest, context: RouteContext) {
  return forward(request, context, 'POST');
}

export async function PUT(request: NextRequest, context: RouteContext) {
  return forward(request, context, 'PUT');
}

export async function PATCH(request: NextRequest, context: RouteContext) {
  return forward(request, context, 'PATCH');
}

export async function DELETE(request: NextRequest, context: RouteContext) {
  return forward(request, context, 'DELETE');
}
