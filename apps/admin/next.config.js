//@ts-check

/** @type {import('next').NextConfig} */
const nextConfig = {
  // Same-origin Ops access (CSRF fix, TKT-277): the browser must never call
  // Ops cross-origin. `opsBase()` in src/lib/tenant-journey/api.ts always
  // returns '' (relative fetch to the page origin), so the browser can
  // receive the csprng.tenant.csrf cookie that Ops sets on safe-method GET
  // responses — cross-origin responses would set cookies on the Ops host,
  // which the page host cannot read. This server-side rewrite proxies
  // page-origin /v1/* to the Ops host.
  //
  // Rewrite variables:
  // - `opsRewriteTarget` (this file, server-side only): the Ops base URL,
  //   taken from the app env var NEXT_PUBLIC_OPS_URL (e.g.
  //   http://localhost:8083). NEXT_PUBLIC_OPS_URL here is purely the
  //   internal rewrite target; the client never uses it as a fetch base.
  //   An empty/unset NEXT_PUBLIC_OPS_URL means "fetch relative to the page
  //   origin with no proxy" — no rewrite is emitted and /v1/* is served by
  //   whatever already owns the page origin.
  // - Rewrite source `/v1/:path*`: covers every Ops path currently pointed
  //   at by opsBase() — all call sites use `${opsBase()}/v1...`.
  //
  // Ops' WithOrigins CORS behavior is untouched: a same-origin /v1 request
  // needs no CORS at all, and Ops keeps its existing allowed-origins policy
  // for any direct cross-origin callers.
  async rewrites() {
    const opsRewriteTarget = (process.env.NEXT_PUBLIC_OPS_URL ?? '')
      .replace(/\/+$/, '')
      .trim();
    if (!opsRewriteTarget) return [];
    return [
      {
        source: '/v1/:path*',
        destination: `${opsRewriteTarget}/v1/:path*`,
      },
    ];
  },
};

module.exports = nextConfig;
