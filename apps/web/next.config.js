//@ts-check
// Absolute path to the wasm-pack `--target web` output (gitignored build
// output — run `wasm-pack build apps/parser --target web` first). Resolving
// via bundler alias (not tsconfig `paths`) keeps `tsc` on the ambient
// `declare module` types in `src/lib/auth/search-pipeline/parser-wasm.d.ts`
// instead of pulling `pkg/*.js` under the `src` rootDir.
const parserWasmPkg = '../parser/pkg/parser.js';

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
    };
    return config;
  },
  turbopack: {
    resolveAlias: {
      '@csprng/parser-wasm': parserWasmPkg,
    },
  },
};

module.exports = nextConfig;
