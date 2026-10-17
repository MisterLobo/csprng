/**
 * WASM parser integration test (TKT-106a).
 *
 * Uses the REAL wasm module from apps/parser/pkg/ and REAL model bytes
 * from apps/parser/include/Qwen3-0.6B-Q4_K_M/. Verifies the parser
 * actually produces a 384-dim Float32Array output — not stubbed.
 *
 * Model files:
 * - tokenizer.json: 11.4 MB
 * - Qwen3.5-0.8B-Q4_K_M.gguf: 532 MB
 *
 * These are the actual quantized Qwen3 model weights used in production.
 */
import * as fs from 'fs';
import * as path from 'path';
import { TextDecoder, TextEncoder } from 'util';

// Polyfill browser APIs for Node.js (wasm-pack --target web uses these)
if (typeof globalThis.TextDecoder === 'undefined') {
  (globalThis as any).TextDecoder = TextDecoder;
}
if (typeof globalThis.TextEncoder === 'undefined') {
  (globalThis as any).TextEncoder = TextEncoder;
}
import {
  parseWithWasmParser,
  WASM_PARSER_EMBEDDING_DIM,
  __resetWasmParserCacheForTests,
  __setWasmParserImporterForTests,
  WasmParserPkg,
} from './wasm-parser';

// Real model files from apps/parser/include/Qwen3-0.6B-Q4_K_M/
// process.cwd() = apps/web when running jest from there
const MODEL_DIR = path.resolve(
  process.cwd(),
  '../parser/include/Qwen3-0.6B-Q4_K_M',
);
const TOKENIZER_PATH = path.join(MODEL_DIR, 'tokenizer.json');
const GGUF_PATH = path.join(MODEL_DIR, 'Qwen3-0.6B-Q4_K_M.gguf');
const WASM_PATH = path.resolve(process.cwd(), '../parser/pkg/parser_bg.wasm');

// Read real model bytes
const tokenizerBytes = fs.readFileSync(TOKENIZER_PATH);
const ggufBytes = fs.readFileSync(GGUF_PATH);
const wasmBytes = fs.readFileSync(WASM_PATH);

/**
 * Real wasm pkg importer — loads the actual wasm module and model bytes.
 * Uses Model.load_from_bytes (no network) with the real Qwen3 model.
 */
function realImporter(): Promise<WasmParserPkg> {
  // eslint-disable-next-line @nx/enforce-module-boundaries -- integration test loads the real wasm pkg
  return import('../../../../../parser/pkg/parser.js').then((mod) => {
    const pkg = mod.default as (moduleOrPath?: unknown) => Promise<unknown>;
    return pkg(wasmBytes).then(() => {
      const Model = (mod as unknown as { Model: WasmParserPkg['Model'] }).Model;
      return {
        default: async () => undefined,
        Model: {
          load_from_url: async () => {
            // Use load_from_bytes with real model bytes (no network)
            return Model.load_from_bytes(tokenizerBytes, ggufBytes);
          },
        },
      };
    });
  });
}

beforeAll(() => {
  __setWasmParserImporterForTests(realImporter);
});

afterAll(() => {
  __resetWasmParserCacheForTests();
  __setWasmParserImporterForTests(null);
});

describe('wasm-parser integration (real wasm + real model)', () => {
  it('loads the real wasm module and produces a 384-dim Float32Array', async () => {
    const vector = await parseWithWasmParser('math tutoring tomorrow', {
      urls: {
        tokenizerUrl: 'http://localhost/unused', // load_from_bytes is used instead
        ggufUrl: 'http://localhost/unused',
      },
    });

    expect(vector).toBeInstanceOf(Float32Array);
    expect(vector).toHaveLength(WASM_PARSER_EMBEDDING_DIM);
    expect(vector.length).toBe(384);

    // Verify it's a real embedding (not all zeros, not all same value)
    const uniqueValues = new Set(vector);
    expect(uniqueValues.size).toBeGreaterThan(1);

    // Verify L2 normalization (vector should be unit length)
    const l2Norm = Math.sqrt(
      Array.from(vector).reduce((sum, v) => sum + v * v, 0),
    );
    expect(l2Norm).toBeCloseTo(1.0, 5);
  }, 120000); // 2 min timeout for model loading

  it('produces deterministic output for the same input', async () => {
    const v1 = await parseWithWasmParser('math tutoring tomorrow', {
      urls: {
        tokenizerUrl: 'http://localhost/unused',
        ggufUrl: 'http://localhost/unused',
      },
    });
    const v2 = await parseWithWasmParser('math tutoring tomorrow', {
      urls: {
        tokenizerUrl: 'http://localhost/unused',
        ggufUrl: 'http://localhost/unused',
      },
    });

    expect(v1).toBeInstanceOf(Float32Array);
    expect(v2).toBeInstanceOf(Float32Array);
    expect(v1.length).toBe(384);
    expect(v2.length).toBe(384);

    // Deterministic: same input → same output
    for (let i = 0; i < v1.length; i++) {
      expect(v1[i]).toBe(v2[i]);
    }
  }, 120000);

  it('produces different output for different input', async () => {
    const v1 = await parseWithWasmParser('math tutoring tomorrow', {
      urls: {
        tokenizerUrl: 'http://localhost/unused',
        ggufUrl: 'http://localhost/unused',
      },
    });
    const v2 = await parseWithWasmParser('piano lessons next week', {
      urls: {
        tokenizerUrl: 'http://localhost/unused',
        ggufUrl: 'http://localhost/unused',
      },
    });

    expect(v1).toBeInstanceOf(Float32Array);
    expect(v2).toBeInstanceOf(Float32Array);

    // Different input → different output
    let diffCount = 0;
    for (let i = 0; i < v1.length; i++) {
      if (v1[i] !== v2[i]) diffCount++;
    }
    expect(diffCount).toBeGreaterThan(0);
  }, 120000);

  // TKT-106p step 5 (ADR-035 Option G): the WASM embedder path in
  // `runClientPipeline` is retired. The `parseWithWasmParser` tests above
  // cover the WASM parser module directly; the client pipeline now ships
  // only {envelope, model_version} and is tested in `client-pipeline.spec.ts`.
});
