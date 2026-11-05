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
  //
  // Gateway enroll challenge (TKT-277k): the accept page produces the
  // OPAQUE `Record` via the Gateway `/api/v1/auth/enroll` challenge
  // (`enrollChallenge` in src/lib/admin-accept/api.ts). Same-origin
  // discipline as the Ops leg: the browser never calls the Gateway
  // cross-origin.
  // - `gatewayRewriteTarget` (this file, server-side only): the Gateway
  //   base URL, taken from NEXT_PUBLIC_GATEWAY_URL (dev
  //   http://localhost:3001). The env is purely the internal rewrite
  //   target; the client never uses it as a fetch base (gatewayBase()
  //   always returns ''), so the browser calls the Gateway only
  //   same-origin via this rewrite. Unset means same-origin with no proxy.
  // - Rewrite source `/api/v1/auth/enroll`: the single Gateway path this
  //   surface needs.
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
    const gatewayRewriteTarget = (process.env.NEXT_PUBLIC_GATEWAY_URL ?? '')
      .replace(/\/+$/, '')
      .trim();
    if (gatewayRewriteTarget) {
      rewrites.push({
        source: '/api/v1/auth/enroll',
        destination: `${gatewayRewriteTarget}/api/v1/auth/enroll`,
      });
    }
    return rewrites;
  },
};

module.exports = nextConfig;
