//@ts-check

/** @type {import('next').NextConfig} */
const nextConfig = {
  // Admin-edge discipline (ADR-041 D13 / TKT-352c): every call the browser
  // makes is same-origin `/v1/*` to Ops; never gateway-relative, never
  // absolute. This server-side rewrite is the ONLY rewrite entry — it
  // proxies page-origin /v1/* to the Ops host. The rewrite set contains
  // exactly one entry; there is no other backend origin for this surface.
  //
  // Rewrite variables:
  // - `opsRewriteTarget` (this file, server-side only): the Ops base URL,
  //   taken from the app env var NEXT_PUBLIC_OPS_URL (e.g.
  //   http://localhost:8083). NEXT_PUBLIC_OPS_URL here is purely the
  //   internal rewrite target; the client never uses it as a fetch base.
  //   An empty/unset NEXT_PUBLIC_OPS_URL means "fetch relative to the page
  //   origin with no proxy" — no rewrite is emitted and /v1/* is served by
  //   whatever already owns the page origin.
  // - Rewrite source `/v1/:path*`: covers every Ops path pointed at by
  //   opsBase() — all call sites use `${opsBase()}/v1...`.
  //
  // Ops' WithOrigins CORS behavior is untouched: a same-origin /v1 request
  // needs no CORS at all, and Ops keeps its existing allowed-origins policy
  // for any direct cross-origin callers.
  async rewrites() {
    const rewrites = [];
    const opsRewriteTarget = (process.env.NEXT_PUBLIC_OPS_URL ?? '')
      .replace(/\/+$/, '')
      .trim();
    if (opsRewriteTarget) {
      rewrites.push({
        source: '/v1/:path*',
        destination: `${opsRewriteTarget}/v1/:path*`,
      });
    }
    return rewrites;
  },
  // CSP carrier (TKT-316r AC2 — dispatch ruling 2026-11-18, "land what
  // you think right"). Scoped deliberately to the integrations family:
  // the restricted-key paste surface (today the Stripe stanza at
  // /tenant-onboard/integrations/stripe; siblings inherit automatically).
  // No other admin page carries a CSP at this HEAD, by the same scope —
  // the wizard (/tenant-onboard/* outside this subtree) is untouched and
  // so is every operator page; the AC needed one carrier, this picks the
  // narrowest one with real teeth.
  //
  // Directive-by-directive, with the reason, never silence:
  // - default-src 'self'            — no origin but this one serves source.
  // - script-src 'self' 'unsafe-inline' — Next.js App Router emits inline
  //   RSC bootstrap chunks
  //   (`self.__next_f.push(...)`) at this HEAD; a strict-dynamic nonce
  //   carrier does not exist anywhere in apps/admin (no middleware nonce,
  //   no nonce-prop Script wiring). Fabricating nonce plumbing here would
  //   widen this ticket beyond the ruling. The 'unsafe-inline' exception
  //   is the deliberate, named compromise; removal trigger (never by
  //   silence): a nonce-based strict-dynamic CSP pass rides its own
  //   ticket (middleware nonce mint + Script `nonce` wiring), at which
  //   point 'unsafe-inline' is struck.
  // - style-src 'self' 'unsafe-inline' — same Next constraint (inline
  //   style serialization); same removal trigger.
  // - img-src 'self' data:          — icons/images, zero foreign origin.
  // - font-src 'self' data:         — same class.
  // - connect-src 'self'            — the browser calls same-origin
  //   /v1/* only (the only rewrite entry is the NEXT_PUBLIC_OPS_URL the
  //   server rewrite proxies; the origin serves /v1/* there in prod).
  // - form-action 'self'            — the paste form never navigates out.
  // - frame-ancestors 'none'        — clickjacking bar.
  // - base-uri 'none'               — no <base> injection.
  // - object-src 'none'             — no plugin surface anywhere.
  // - report-uri intentionally absent — apps/admin owns no violation-
  //   reporting endpoint at this HEAD; inventing one violates "nothing
  //   invented". Violations surface as console errors in the walk.
  async headers() {
    const csp = [
      "default-src 'self'",
      "script-src 'self' 'unsafe-inline'",
      "style-src 'self' 'unsafe-inline'",
      "img-src 'self' data:",
      "font-src 'self' data:",
      "connect-src 'self'",
      "form-action 'self'",
      "frame-ancestors 'none'",
      "base-uri 'none'",
      "object-src 'none'",
    ].join('; ');
    return [
      {
        source: '/tenant-onboard/integrations/:path*',
        headers: [{ key: 'Content-Security-Policy', value: csp }],
      },
    ];
  },
};

module.exports = nextConfig;
