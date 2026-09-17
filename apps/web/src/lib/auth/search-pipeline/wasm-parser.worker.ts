/**
 * Web Worker for `@csprng/parser-wasm` (TKT-106a — off-main-thread parse).
 *
 * Runs wasm loading + model.parse() on a dedicated worker thread so the main
 * thread never blocks on the synchronous `model.parse()` call or the
 * KB-sized wasm instantiation. Receives `{type:'parse', id, text, urls,
 * maxTokens}` messages and replies `{type:'parse:result', id, vector}` (the
 * Float32Array buffer transferred, not copied) or `{type:'parse:error', id,
 * error}`. The worker owns the per-URL model cache — models are loaded
 * lazily and reused across calls; failed loads are evicted so the next call
 * retries. A `{type:'reset'}` message clears the cache without restarting
 * the worker.
 */

import type {
  WasmParserModel,
  WasmParserPkg,
  WasmParserUrls,
} from './wasm-parser';

/** Self-reference typed for the worker postMessage signature. */
const ctx: Worker = self as unknown as Worker;

/** Per-URL-pair model cache — lazy singleton per blob pair. */
const modelCache = new Map<string, Promise<WasmParserModel>>();

function cacheKey(urls: WasmParserUrls): string {
  return `${urls.tokenizerUrl}\n${urls.ggufUrl}`;
}

async function getOrLoadModel(urls: WasmParserUrls): Promise<WasmParserModel> {
  const key = cacheKey(urls);
  const cached = modelCache.get(key);
  if (cached) return cached;
  const loading = (async (): Promise<WasmParserModel> => {
    const pkg = (await import(
      '@csprng/parser-wasm'
    )) as unknown as WasmParserPkg;
    // TKT-106a: Pass explicit wasm URL so the worker resolves parser_bg.wasm
    // from the public dir regardless of bundler asset hashing.
    await pkg.default({
      module_or_path: new URL('/parser_bg.wasm', location.origin).href,
    });
    return pkg.Model.load_from_url(urls.tokenizerUrl, urls.ggufUrl);
  })();
  modelCache.set(key, loading);
  void loading.catch(() => {
    if (modelCache.get(key) === loading) modelCache.delete(key);
  });
  return loading;
}

export interface WorkerParseRequest {
  type: 'parse';
  id: number;
  text: string;
  urls: WasmParserUrls;
  maxTokens: number | null;
}

export interface WorkerResetRequest {
  type: 'reset';
}

export type WorkerRequest = WorkerParseRequest | WorkerResetRequest;

export interface WorkerParseResult {
  type: 'parse:result';
  id: number;
  vector: Float32Array;
}

export interface WorkerParseError {
  type: 'parse:error';
  id: number;
  error: { message: string; name: string };
}

ctx.onmessage = async (event: MessageEvent<WorkerRequest>) => {
  const data = event.data;
  if (data.type === 'reset') {
    modelCache.clear();
    return;
  }
  if (data.type !== 'parse') return;
  const { id, text, urls, maxTokens } = data;

  const WORKER_TIMEOUT_MS = 30_000;
  let timedOut = false;
  const timeoutHandle = setTimeout(() => {
    timedOut = true;
    const error: WorkerParseError = {
      type: 'parse:error',
      id,
      error: {
        message: `parse timed out after ${WORKER_TIMEOUT_MS / 1000}s`,
        name: 'TimeoutError',
      },
    };
    ctx.postMessage(error);
  }, WORKER_TIMEOUT_MS);

  try {
    const model = await getOrLoadModel(urls);
    const vector = model.parse(text, maxTokens);
    if (timedOut) return;
    clearTimeout(timeoutHandle);
    if (!(vector instanceof Float32Array)) {
      const error: WorkerParseError = {
        type: 'parse:error',
        id,
        error: {
          message: `model.parse must return a Float32Array, got ${typeof vector}`,
          name: 'TypeError',
        },
      };
      ctx.postMessage(error);
      return;
    }
    const result: WorkerParseResult = { type: 'parse:result', id, vector };
    ctx.postMessage(result, [vector.buffer]);
  } catch (err) {
    if (timedOut) return;
    clearTimeout(timeoutHandle);
    const error: WorkerParseError = {
      type: 'parse:error',
      id,
      error: {
        message: err instanceof Error ? err.message : String(err),
        name: err instanceof Error ? err.name : 'Error',
      },
    };
    ctx.postMessage(error);
  }
};
