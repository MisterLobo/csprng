/**
 * Ambient types for `@csprng/parser-wasm` (TKT-106a frontend-dev slice).
 *
 * The bundler resolves this specifier via the `apps/web` `next.config.js`
 * alias to the gitignored wasm-pack output `apps/parser/pkg/parser.js`
 * (rebuild with `wasm-pack build apps/parser --target web --release`). When `pkg/`
 * exists, its own `parser.d.ts` provides the authoritative types at bundle
 * time; this declaration is what `tsc` uses (the alias keeps `tsc` from
 * pulling `pkg/*.js` under the `src` rootDir).
 * It mirrors the `Model.load_from_url` / `parse` vector surface only:
 * `parse(text, max_tokens?) -> Float32Array(384)` — PII/safety/LLM-parse/
 * hash-embedding all run inside Rust on RAW text. The old string-envelope
 * exits (`parse_filtered` / `parse_envelope` / `build_prompt`) are gone.
 */
declare module '@csprng/parser-wasm' {
  const init: (moduleOrPath?: unknown) => Promise<unknown>;
  export default init;
  export const Model: {
    load_from_url(
      tokenizerUrl: string,
      ggufUrl: string,
    ): Promise<{
      parse(text: string, max_tokens?: number | null): Float32Array;
    }>;
  };
}
