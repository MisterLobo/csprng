import { NextRequest, NextResponse } from 'next/server';

/**
 * Session-cookie issuance endpoint (TKT-112; TKT-416c).
 *
 * Both credentials are planted by the SERVER via `Set-Cookie`. A
 * `document.cookie` write carrying `HttpOnly` is silently dropped by
 * Chromium, which is why the login page posts the OPAQUE-handshake token
 * here instead of writing a cookie from JS. Neither credential is ever
 * exposed to script or placed in a JS-readable store.
 *
 * Attribute policy:
 * - `csprng_auth_token`: `HttpOnly`, `Path=/`, `SameSite=Lax`, `Secure` on
 *   HTTPS. No `Max-Age` — the access cookie is a browser-session cookie.
 * - `csprng_refresh_token` (only when `remember === true`): `HttpOnly`,
 *   `Path=/api/auth` (never `/`), `SameSite=Lax`, `Secure` on HTTPS. No
 *   `Domain` attribute: the cookie is host-only, so each tenant host keeps
 *   its own credential (ADR-025 isolation). Cross-host sharing would need
 *   an ADR, not a request field.
 * - The refresh cookie's VALUE is the DISTINCT refresh credential emitted
 *   by the Gateway as `refresh_token` (TKT-416f), never a copy of the
 *   access token. It is accepted only for a remembered session and is
 *   planted server-side, so script never reads it.
 * - No numeric lifetime is accepted from the client and none is pinned
 *   here; the remembered configuration is gated on the ratified ADR-017
 *   sibling. Both cookies are therefore browser-session cookies today.
 *
 * Tenancy is resolved server-side from the credential just validated by
 * the Gateway — never from a request field or a supplied header. A
 * client-supplied tenant value, or a validated session with no tenant,
 * is refused generically and plants nothing.
 *
 * Error bodies stay generic (no token echo, no account or tenant
 * enumeration) to keep the login no-enumeration contract intact.
 */

const SESSION_COOKIE = 'csprng_auth_token';
const REFRESH_COOKIE = 'csprng_refresh_token';
const MAX_TOKEN_LENGTH = 8192;

/** Header names a caller might use to select a tenant — all refused. */
const SUPPLIED_TENANCY_HEADERS = [
  'x-tenant-id',
  'x-tenant',
  'tenant-id',
  'tenant',
];

const INVALID_REQUEST = {
  code: 'invalid_request',
  message: 'Invalid request.',
};

const TENANCY_REFUSED = {
  code: 'invalid_request',
  message: 'Session could not be established.',
};

const UNAUTHENTICATED = {
  code: 'unauthenticated',
  message: 'Session expired or invalid. Please sign in again.',
};

const UPSTREAM_UNAVAILABLE = {
  code: 'upstream_unavailable',
  message: 'Session could not be verified. Please try again.',
};

/** True when the request arrived over TLS (directly or via proxy). */
function isHttps(request: NextRequest): boolean {
  if (request.nextUrl.protocol === 'https:') return true;
  const forwarded = request.headers.get('x-forwarded-proto');
  return forwarded?.split(',')[0]?.trim().toLowerCase() === 'https';
}

/**
 * Validate the presented credential against the Gateway and read the
 * tenant from the VALIDATED session only. `undefined` means the upstream
 * could not be reached; `null` means the credential was refused; a string
 * (possibly empty) is the validated tenant id.
 */
async function validatedTenant(
  token: string,
): Promise<string | null | undefined> {
  const gatewayBase = process.env['NEXT_PUBLIC_GATEWAY_URL'] ?? '';
  let res: Response;
  try {
    res = await fetch(`${gatewayBase}/api/v1/auth/validate`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${token}`,
        'Idempotency-Key': crypto.randomUUID(),
      },
      body: JSON.stringify({ assertion: token }),
    });
  } catch {
    return undefined;
  }
  if (!res.ok) return null;
  try {
    const data = (await res.json()) as { tenant_id?: unknown };
    return typeof data?.tenant_id === 'string' ? data.tenant_id : '';
  } catch {
    return null;
  }
}

/**
 * Decode the `exp` claim of the server-side access JWT. This is a
 * discriminator only — it never leaves the server and is never returned
 * to script. Malformed or non-numeric claims yield `null`.
 */
function decodedExp(token: string): number | null {
  const parts = token.split('.');
  if (parts.length !== 3) return null;
  try {
    const payload = JSON.parse(
      Buffer.from(parts[1] ?? '', 'base64url').toString('utf8'),
    ) as { exp?: unknown };
    return typeof payload.exp === 'number' && Number.isFinite(payload.exp)
      ? payload.exp
      : null;
  } catch {
    return null;
  }
}

/**
 * Plant the session cookies. Only `{ token, remember?, refresh_token? }`
 * is accepted; `remember` must be exactly a boolean. Every other field —
 * including any caller-chosen duration — is refused without reflecting its
 * value. A remembered session additionally requires a valid refresh
 * credential; it is the value planted in the refresh cookie (TKT-416f).
 */
export async function POST(request: NextRequest) {
  let body: Record<string, unknown> | null = null;
  try {
    const parsed: unknown = await request.json();
    if (
      typeof parsed === 'object' &&
      parsed !== null &&
      !Array.isArray(parsed)
    ) {
      body = parsed as Record<string, unknown>;
    }
  } catch {
    body = null;
  }
  if (body === null) {
    return NextResponse.json(INVALID_REQUEST, { status: 400 });
  }

  const unknownField = Object.keys(body).some(
    (key) => key !== 'token' && key !== 'remember' && key !== 'refresh_token',
  );
  const remember = body['remember'];
  if (
    unknownField ||
    (remember !== undefined && typeof remember !== 'boolean')
  ) {
    return NextResponse.json(INVALID_REQUEST, { status: 400 });
  }

  if (SUPPLIED_TENANCY_HEADERS.some((name) => request.headers.has(name))) {
    return NextResponse.json(TENANCY_REFUSED, { status: 403 });
  }

  const token = body['token'];
  if (
    typeof token !== 'string' ||
    token.length === 0 ||
    token.length > MAX_TOKEN_LENGTH
  ) {
    return NextResponse.json(INVALID_REQUEST, { status: 400 });
  }

  // TKT-416f: the refresh leg is a DISTINCT credential supplied by the
  // Gateway. It is never derived from the access token, and a remembered
  // request without one fails closed before any upstream call or cookie.
  const presentedRefresh = body['refresh_token'];
  let refreshCredential: string | undefined;
  if (presentedRefresh !== undefined) {
    if (
      typeof presentedRefresh !== 'string' ||
      presentedRefresh.length === 0 ||
      presentedRefresh.length > MAX_TOKEN_LENGTH
    ) {
      return NextResponse.json(INVALID_REQUEST, { status: 400 });
    }
    refreshCredential = presentedRefresh;
  }
  if (remember === true && refreshCredential === undefined) {
    return NextResponse.json(INVALID_REQUEST, { status: 400 });
  }

  const tenant = await validatedTenant(token);
  if (tenant === undefined) {
    return NextResponse.json(UPSTREAM_UNAVAILABLE, { status: 503 });
  }
  if (tenant === null) {
    return NextResponse.json(UNAUTHENTICATED, { status: 401 });
  }
  if (tenant.length === 0) {
    return NextResponse.json(TENANCY_REFUSED, { status: 403 });
  }

  // The tenant was resolved from the validated session; it is used only as
  // the admission decision above, never as a response field or cookie value.
  const response = NextResponse.json({ stored: true });
  response.cookies.set(SESSION_COOKIE, token, {
    httpOnly: true,
    path: '/',
    sameSite: 'lax',
    secure: isHttps(request),
  });
  if (remember === true && refreshCredential !== undefined) {
    response.cookies.set(REFRESH_COOKIE, refreshCredential, {
      httpOnly: true,
      path: '/api/auth',
      sameSite: 'lax',
      secure: isHttps(request),
    });
  }
  return response;
}

/**
 * Read the session from the HttpOnly cookie (TKT-115 rehydration).
 *
 * The token itself is never echoed. On a Gateway 401 whose server-side
 * access JWT `exp` is already past, the response carries the single
 * byte-stable discriminator `access_token_expired`; every other denial
 * keeps the generic envelope so an authz or validation failure can never
 * be mistaken for expiry.
 */
export async function GET(request: NextRequest) {
  const raw = request.cookies.get(SESSION_COOKIE)?.value ?? '';
  if (raw.length === 0 || raw.length > MAX_TOKEN_LENGTH) {
    return NextResponse.json(UNAUTHENTICATED, { status: 401 });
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
    return NextResponse.json(UPSTREAM_UNAVAILABLE, { status: 503 });
  }

  if (!res.ok) {
    if (res.status === 503 || res.status === 502) {
      return NextResponse.json(UPSTREAM_UNAVAILABLE, { status: 503 });
    }
    if (res.status === 401) {
      const exp = decodedExp(raw);
      if (exp !== null && exp * 1000 < Date.now()) {
        return NextResponse.json(
          {
            authenticated: false,
            code: 'access_token_expired',
            message: 'Session expired or invalid. Please sign in again.',
          },
          { status: 401 },
        );
      }
    }
    return NextResponse.json(UNAUTHENTICATED, { status: 401 });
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
  // Least-privilege: subject + roles only — never echo the token or expiry.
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

/** Clear BOTH cookies, mirroring the plant attributes. */
export async function DELETE(request: NextRequest) {
  const response = NextResponse.json({ cleared: true });
  response.cookies.set('csprng_auth_token', '', {
    httpOnly: true,
    path: '/',
    sameSite: 'lax',
    maxAge: 0,
    secure: isHttps(request),
  });
  response.cookies.set('csprng_refresh_token', '', {
    httpOnly: true,
    path: '/api/auth',
    sameSite: 'lax',
    maxAge: 0,
    secure: isHttps(request),
  });
  return response;
}
