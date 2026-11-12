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
};

module.exports = nextConfig;
