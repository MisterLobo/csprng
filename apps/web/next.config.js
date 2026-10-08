//@ts-check
// Absolute path to the wasm-pack `--target web` output (gitignored build
// output — run `wasm-pack build apps/parser --target web` first). Resolving
// via bundler alias (not tsconfig `paths`) keeps `tsc` on the ambient
// `declare module` types in `src/lib/auth/search-pipeline/parser-wasm.d.ts`
// instead of pulling `pkg/*.js` under the `src` rootDir.
const parserWasmPkg = '../parser/pkg/parser.js';
// TKT-125 Phase 1: `@csprng/crypto-wasm` → crypto-only pkg (same crate,
// separate out-dir `pkg-crypto/` so the two wasm-pack outputs never share
// files — the crate name makes both emit `parser.js`/`parser_bg.wasm`, so
// out-dir separation (not a rename) is the coexistence mechanism. Build
// with `wasm-pack build apps/parser --target web --no-default-features
// --features crypto` into a scratch `pkg/`, then move it to `pkg-crypto/`
// — wasm-pack 0.14 `--out-dir` is broken on stable).
const cryptoWasmPkg = '../crates/crypto/pkg/csprng_crypto.js';

/** @type {import('next').NextConfig} */
const nextConfig = {
  // Next.js options go here
  // See: https://nextjs.org/docs/app/api-reference/config/next-config-js
  webpack: (config) => {
    // TKT-106a: `@csprng/parser-wasm` → built parser pkg (opt-in client
    // pipeline only; default path never imports it). `--target web` fetches
    // `parser_bg.wasm` at runtime relative to the module URL, so no
    // `asyncWebAssembly` experiment or wasm rule is needed.
    config.resolve.alias = {
      ...config.resolve.alias,
      '@csprng/parser-wasm': parserWasmPkg,
      '@csprng/crypto-wasm': cryptoWasmPkg,
    };
    return config;
  },
  turbopack: {
    resolveAlias: {
      '@csprng/parser-wasm': parserWasmPkg,
      '@csprng/crypto-wasm': cryptoWasmPkg,
    },
  },
};

module.exports = nextConfig;
