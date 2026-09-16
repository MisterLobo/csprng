import { NextRequest, NextResponse } from 'next/server';

/**
 * Session-cookie issuance endpoint (TKT-112).
 *
 * The `csprng_auth_token` cookie carries `HttpOnly`, which browsers only
 * accept via a server `Set-Cookie` header — a `document.cookie` assignment
 * containing `HttpOnly` is silently dropped by Chromium, so the proxy guard
 * never saw a session and bounced `/dashboard` → `/auth/login` in a loop.
 * The login page therefore POSTs the OPAQUE-handshake token here after
 * `authLoginFinish`, and this handler plants the cookie server-side.
 *
 * Attribute policy (dev-vs-prod):
 * - `HttpOnly` always (server `Set-Cookie` only — the point of this route).
 * - `Path=/`, `SameSite=Lax`, `Max-Age` = client-supplied `maxAge`
 *   clamped to [60s, 24h], default 3600s.
 * - `Domain` NEVER set (host-only cookie): Chromium rejects
 *   `Domain=localhost` and any `Domain` that does not domain-match the
 *   request host (e.g. `Domain=slug.brand.com` on localhost/dev), which
 *   killed the old client-side write. Host-only cookies are still
 *   per-subdomain isolated in prod (each `slug.brand.com` gets its own),
 *   so tenant isolation is preserved without an explicit `Domain`.
 *   Cross-subdomain sharing, if ever needed, requires an ADR — not a flag.
 * - `Secure` only over https (request URL protocol or `x-forwarded-proto`
 *   for TLS-terminating proxies); omitted on plain-http localhost/dev
 *   where a `Secure` cookie would never be sent back.
 *
 * Error bodies stay generic (no token echo, no sub/email leakage) to keep
 * the login no-enumeration contract intact.
 */

const SESSION_COOKIE = 'csprng_auth_token';

const DEFAULT_MAX_AGE = 3600;
const MIN_MAX_AGE = 60;
const MAX_MAX_AGE = 24 * 60 * 60;
const MAX_TOKEN_LENGTH = 8192;

/** True when the request arrived over TLS (directly or via proxy). */
function isHttps(request: NextRequest): boolean {
  if (request.nextUrl.protocol === 'https:') return true;
  const forwarded = request.headers.get('x-forwarded-proto');
  return forwarded?.split(',')[0]?.trim().toLowerCase() === 'https';
}

function clampMaxAge(value: unknown): number {
  if (typeof value !== 'number' || !Number.isFinite(value)) {
    return DEFAULT_MAX_AGE;
  }
  return Math.min(MAX_MAX_AGE, Math.max(MIN_MAX_AGE, Math.floor(value)));
}

interface SessionBody {
  token?: unknown;
  maxAge?: unknown;
}

/** Plant the session cookie. Body: `{ token: string, maxAge?: number }`. */
export async function POST(request: NextRequest) {
  let body: SessionBody | null = null;
  try {
    body = (await request.json()) as SessionBody;
  } catch {
    body = null;
  }

  const token = typeof body?.token === 'string' ? body.token : '';
  if (token.length === 0 || token.length > MAX_TOKEN_LENGTH) {
    return NextResponse.json(
      { code: 'invalid_request', message: 'Invalid request.' },
      { status: 400 },
    );
  }

  // The token is the client's own OPAQUE-handshake result; the proxy guard
  // re-validates it against the gateway on every protected hit, so this
  // handler stores it without an extra gateway round-trip (which would turn
  // a validate outage into a login outage with no added security).
  const response = NextResponse.json({ stored: true });
  response.cookies.set(SESSION_COOKIE, token, {
    httpOnly: true,
    path: '/',
    sameSite: 'lax',
    maxAge: clampMaxAge(body?.maxAge),
    secure: isHttps(request),
  });
  return response;
}

/** Read the session from the HttpOnly cookie (TKT-115 rehydration).
 *
 * Hard refresh wipes the in-memory token cache (TKT-070: survives
 * navigation, not hard-refresh), and JS cannot read the HttpOnly cookie —
 * so the dashboard cannot re-validate from memory after a reload. This
 * endpoint lets the client rehydrate WITHOUT ever exposing the token to
 * JS: it reads the cookie server-side, re-validates it against the gateway
 * `POST /api/v1/auth/validate`, and returns only session state
 * (`authenticated`/`subject`/`roles`). The token itself is never echoed.
 *
 * Error bodies stay generic (no token echo, no sub/email leakage) to keep
 * the login no-enumeration contract intact.
 */
export async function GET(request: NextRequest) {
  const raw = request.cookies.get(SESSION_COOKIE)?.value ?? '';
  if (raw.length === 0 || raw.length > MAX_TOKEN_LENGTH) {
    return NextResponse.json(
      {
        authenticated: false,
        code: 'unauthenticated',
        message: 'Session expired or invalid. Please sign in again.',
      },
      { status: 401 },
    );
  }

  const gatewayBase = process.env['NEXT_PUBLIC_GATEWAY_URL'] ?? '';
  let res: Response;
  try {
    res = await fetch(`${gatewayBase}/api/v1/auth/validate`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${raw}`,
        'Idempotency-Key': crypto.randomUUID(),
      },
      body: JSON.stringify({ assertion: raw }),
    });
  } catch {
    return NextResponse.json(
      {
        authenticated: false,
        code: 'upstream_unavailable',
        message: 'Session could not be verified. Please try again.',
      },
      { status: 503 },
    );
  }

  if (!res.ok) {
    const generic =
      res.status === 503 || res.status === 502
        ? {
            authenticated: false as const,
            code: 'upstream_unavailable',
            message: 'Session could not be verified. Please try again.',
          }
        : {
            authenticated: false as const,
            code: 'unauthenticated',
            message: 'Session expired or invalid. Please sign in again.',
          };
    return NextResponse.json(generic, {
      status: generic.code === 'upstream_unavailable' ? 503 : 401,
    });
  }

  let data: {
    subject?: unknown;
    roles?: unknown;
  } | null = null;
  try {
    data = (await res.json()) as { subject?: unknown; roles?: unknown };
  } catch {
    data = null;
  }
  // Least-privilege: subject + roles only — never echo the token.
  return NextResponse.json({
    authenticated: true,
    subject: typeof data?.subject === 'string' ? data.subject : '',
    roles: Array.isArray(data?.roles)
      ? (data.roles as unknown[]).filter(
          (r): r is string => typeof r === 'string',
        )
      : [],
  });
}

/** Clear the session cookie. Mirrors the plant attributes (minus Max-Age). */
export async function DELETE(request: NextRequest) {
  const response = NextResponse.json({ cleared: true });
  response.cookies.set(SESSION_COOKIE, '', {
    httpOnly: true,
    path: '/',
    sameSite: 'lax',
    maxAge: 0,
    secure: isHttps(request),
  });
  return response;
}
