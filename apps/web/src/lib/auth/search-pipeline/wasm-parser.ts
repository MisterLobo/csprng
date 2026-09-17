/**
 * WASM vector-parser loader (TKT-106a frontend-dev slice, 2026-09-17).
 *
 * Thin RPC layer: spawns a dedicated module worker (`wasm-parser.worker.ts`)
 * that owns the `@csprng/parser-wasm` import, model cache, and the
 * synchronous `model.parse()` call — all off the main thread. This module
 * serializes requests via `{type:'parse', id, text, urls, maxTokens}` and
 * resolves the returned promise on `{type:'parse:result'}` / rejects on
 * `{type:'parse:error'}`. `Float32Array` buffers are transferred (not copied).
 *
 * Fallback for SSR / environments without Worker support (including Jest):
 * when a test importer is injected via `__setWasmParserImporterForTests` or
 * `Worker` is unavailable in the global scope, the direct synchronous path
 * runs on the calling thread (identical to the pre-worker behavior).
 *
 * Vector contract (`Model::parse(text, max_tokens?) -> Float32Array(384)`):
 * the parser runs PII-filter + safety-screen + LLM envelope parse +
 * hash-embedding INTERNALLY on RAW text, in that load-bearing order. TS
 * therefore passes RAW user text and performs NO pre-filtering on the wasm
 * path — a single PII authority (Rust) avoids double-redaction drift between
 * divergent TS/Rust redaction rules.
 *
 * Abuse handling: Rust fails CLOSED — abusive input throws (`JsError`) with
 * NO partial vector. The throw propagates unchanged to the caller, which
 * MUST block safety rejections without fallback or payload construction.
 * Availability/shape failures may use a safety-checked lexical fallback;
 * this module never fabricates vectors.
 *
 * URLs come from explicit caller args only — no hardcoded CDN. The bundler
 * resolves `@csprng/parser-wasm` via the `apps/web` `next.config.js` alias to
 * `apps/parser/pkg/parser.js` (gitignored build output; run
 * `wasm-pack build apps/parser --target web` first).
 */

/** Embedding dimension contract — must match Rust `EMBEDDING_DIM` (384). */
export const WASM_PARSER_EMBEDDING_DIM = 384;

/** Exact Rust safety rejection contract; callers must never fall back on it. */
export const WASM_PARSER_SAFETY_ERROR =
  'safety: input rejected (abuse/inappropriate content detected)';

export interface WasmParserUrls {
  tokenizerUrl: string;
  ggufUrl: string;
}

export interface WasmParseOptions {
  urls: WasmParserUrls;
  maxTokens?: number;
}

/**
 * Minimal structural view of the wasm model handle (`pkg/parser.d.ts`).
 *
 * Single entry: `parse` takes RAW text (PII/safety live inside Rust) and
 * returns a 384-dim L2-normalized `Float32Array`. Abuse throws — never a
 * partial vector. There are no string-envelope exits.
 */
export interface WasmParserModel {
  parse(text: string, max_tokens?: number | null): Float32Array;
}

/** Minimal structural view of the wasm-pack `--target web` `pkg` module. */
export interface WasmParserPkg {
  default: (moduleOrPath?: unknown) => Promise<unknown>;
  Model: {
    load_from_url(
      tokenizerUrl: string,
      ggufUrl: string,
    ): Promise<WasmParserModel>;
  };
}

function defaultImportPkg(): Promise<WasmParserPkg> {
  return import('@csprng/parser-wasm') as unknown as Promise<WasmParserPkg>;
}

let importer: () => Promise<WasmParserPkg> = defaultImportPkg;

/** When set, forces the direct (main-thread) path — used by Jest tests. */
let useMainThread = false;

/** Singleton-per-URL-pair cache for the direct (test/SSR) path. */
const modelCache = new Map<string, Promise<WasmParserModel>>();

function cacheKey(urls: WasmParserUrls): string {
  return `${urls.tokenizerUrl}\n${urls.ggufUrl}`;
}

/** Pure URL validation — no network, throws on empty/missing URLs. */
export function validateWasmParserUrls(urls: WasmParserUrls): void {
  if (
    !urls ||
    typeof urls.tokenizerUrl !== 'string' ||
    urls.tokenizerUrl.trim() === ''
  ) {
    throw new Error(
      'wasm-parser: tokenizerUrl must be a non-empty URL string (explicit caller arg; no default CDN)',
    );
  }
  if (typeof urls.ggufUrl !== 'string' || urls.ggufUrl.trim() === '') {
    throw new Error(
      'wasm-parser: ggufUrl must be a non-empty URL string (explicit caller arg; no default CDN)',
    );
  }
}

function getOrLoadModel(urls: WasmParserUrls): Promise<WasmParserModel> {
  validateWasmParserUrls(urls);
  const key = cacheKey(urls);
  const cached = modelCache.get(key);
  if (cached) return cached;
  const loading = (async (): Promise<WasmParserModel> => {
    const pkg = await importer();
    await pkg.default();
    return pkg.Model.load_from_url(urls.tokenizerUrl, urls.ggufUrl);
  })();
  modelCache.set(key, loading);
  void loading.catch(() => {
    if (modelCache.get(key) === loading) modelCache.delete(key);
  });
  return loading;
}

/** Worker RPC layer state (browser only). */
let workerInstance: Worker | null = null;
let nextRequestId = 1;
const pendingRequests = new Map<
  number,
  { resolve: (v: Float32Array) => void; reject: (e: Error) => void }
>();

function getWorker(): Worker {
  if (workerInstance) return workerInstance;
  // Inline worker URL via bundler; type-only import avoids bundler resolution.
  const workerUrl = new URL('./wasm-parser.worker.ts', import.meta.url);
  workerInstance = new Worker(workerUrl, { type: 'module' });
  workerInstance.onmessage = (event: MessageEvent) => {
    const data = event.data;
    if (data?.type === 'parse:result') {
      const pending = pendingRequests.get(data.id);
      if (pending) {
        pendingRequests.delete(data.id);
        pending.resolve(data.vector);
      }
    } else if (data?.type === 'parse:error') {
      const pending = pendingRequests.get(data.id);
      if (pending) {
        pendingRequests.delete(data.id);
        const err = new Error(data.error.message);
        err.name = data.error.name;
        pending.reject(err);
      }
    }
  };
  workerInstance.onerror = (event) => {
    // Reject all in-flight requests on a fatal worker error.
    for (const [, pending] of pendingRequests) {
      pending.reject(new Error(event.message || 'wasm worker error'));
    }
    pendingRequests.clear();
    workerInstance = null;
  };
  return workerInstance;
}

/**
 * Parse RAW text into a 384-dim float embedding vector via the wasm parser.
 *
 * Spawns the worker lazily on first use and caches models per URL pair across
 * calls. The synchronous `model.parse()` runs off the main thread.
 *
 * @param rawText RAW user text — passed VERBATIM to `Model::parse`.
 * @throws on empty input, bad URLs, model load failure, abuse rejection, or
 *   a misshapen vector. Safety rejections MUST block the request.
 */
export async function parseWithWasmParser(
  rawText: string,
  opts: WasmParseOptions,
): Promise<Float32Array> {
  if (typeof rawText !== 'string' || rawText.trim() === '') {
    throw new Error(
      'wasm-parser: rawText must be non-empty RAW user text ' +
        '(parser owns PII/safety internally — do NOT pre-filter on this path)',
    );
  }
  if (!opts || !opts.urls) {
    throw new Error(
      'wasm-parser: opts.urls (tokenizerUrl, ggufUrl) is required',
    );
  }

  // Direct path: test injector set, or Worker unavailable (SSR / Jest).
  if (useMainThread || typeof Worker === 'undefined') {
    const model = await getOrLoadModel(opts.urls);
    const vector = model.parse(rawText, opts.maxTokens ?? null);
    if (!(vector instanceof Float32Array)) {
      throw new Error(
        'wasm-parser: model.parse must return a Float32Array (no fabrication)',
      );
    }
    if (vector.length !== WASM_PARSER_EMBEDDING_DIM) {
      throw new Error(
        `wasm-parser: model.parse returned length ${vector.length}, expected ${WASM_PARSER_EMBEDDING_DIM}`,
      );
    }
    return vector;
  }

  // Worker RPC path.
  const id = nextRequestId++;
  const worker = getWorker();
  return new Promise<Float32Array>((resolve, reject) => {
    pendingRequests.set(id, { resolve, reject });
    worker.postMessage({
      type: 'parse',
      id,
      text: rawText,
      urls: opts.urls,
      maxTokens: opts.maxTokens ?? null,
    });
  });
}

/** Test-only: inject a stub `pkg` importer (no browser, no download). */
export function __setWasmParserImporterForTests(
  fn: (() => Promise<WasmParserPkg>) | null,
): void {
  useMainThread = fn !== null;
  importer = fn ?? defaultImportPkg;
}

/** Test-only: clear the model cache between cases. */
export function __resetWasmParserCacheForTests(): void {
  modelCache.clear();
}
