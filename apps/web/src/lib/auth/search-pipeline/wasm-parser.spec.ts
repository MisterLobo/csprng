/**
 * WASM-first pipeline contract (TKT-106a, 2026-09-17).
 *
 * No browser, no model downloads: the wasm `pkg` importer is stub-injected.
 * Covers: URL validation, RAW-text passthrough (no TS pre-filter on the wasm
 * path), throw-on-abuse fail-closed (no fabricated vector), Float32Array
 * shape validation, Float32Array→int8 conversion in the pipeline, WASM-first
 * ordering, absent-URL/load-failure fallback with a distinct lexical
 * model version, Rust safety rejection propagation (exact message, no
 * fallback), TS safety blocking, and TS-produced envelope fields.
 */
import {
  parseWithWasmParser,
  validateWasmParserUrls,
  WASM_PARSER_EMBEDDING_DIM,
  __resetWasmParserCacheForTests,
  __setWasmParserImporterForTests,
  WasmParserPkg,
} from './wasm-parser';

const URLS = {
  tokenizerUrl: 'https://cdn.example/models/tokenizer.json',
  ggufUrl: 'https://cdn.example/models/Qwen3-0.6B-Q4_K_M.gguf',
};

/** Deterministic 384-dim stub vector: v[i] = (i % 5 - 2) / 4. */
function stubVector(): Float32Array {
  const v = new Float32Array(WASM_PARSER_EMBEDDING_DIM);
  for (let i = 0; i < v.length; i++) v[i] = ((i % 5) - 2) / 4;
  return v;
}

function stubPkg(
  overrides: Partial<WasmParserPkg['Model']> = {},
): WasmParserPkg {
  return {
    default: async () => undefined,
    Model: {
      load_from_url: async () => ({
        parse: () => stubVector(),
      }),
      ...overrides,
    },
  };
}

beforeEach(() => {
  __resetWasmParserCacheForTests();
  __setWasmParserImporterForTests(null);
});

afterAll(() => {
  __resetWasmParserCacheForTests();
  __setWasmParserImporterForTests(null);
});

describe('validateWasmParserUrls', () => {
  it('accepts a non-empty URL pair without touching the network', () => {
    expect(() => validateWasmParserUrls(URLS)).not.toThrow();
  });

  it('rejects empty URLs', () => {
    expect(() =>
      validateWasmParserUrls({ tokenizerUrl: '', ggufUrl: URLS.ggufUrl }),
    ).toThrow(/tokenizerUrl/);
    expect(() =>
      validateWasmParserUrls({
        tokenizerUrl: URLS.tokenizerUrl,
        ggufUrl: '  ',
      }),
    ).toThrow(/ggufUrl/);
  });
});

describe('parseWithWasmParser (vector contract)', () => {
  it('rejects empty raw text without touching the importer', async () => {
    const importer = jest.fn(async () => stubPkg());
    __setWasmParserImporterForTests(importer);
    await expect(parseWithWasmParser('   ', { urls: URLS })).rejects.toThrow(
      /non-empty RAW/,
    );
    expect(importer).not.toHaveBeenCalled();
  });

  it('rejects bad URLs without touching the importer', async () => {
    const importer = jest.fn(async () => stubPkg());
    __setWasmParserImporterForTests(importer);
    await expect(
      parseWithWasmParser('raw text', {
        urls: { tokenizerUrl: '', ggufUrl: '' },
      }),
    ).rejects.toThrow(/tokenizerUrl/);
    expect(importer).not.toHaveBeenCalled();
  });

  it('throws (no fabrication) when the pkg import fails', async () => {
    __setWasmParserImporterForTests(async () => {
      throw new Error('wasm fetch failed');
    });
    await expect(
      parseWithWasmParser('raw text', { urls: URLS }),
    ).rejects.toThrow(/wasm fetch failed/);
  });

  it('throws (no fabrication) when load_from_url rejects', async () => {
    __setWasmParserImporterForTests(async () =>
      stubPkg({
        load_from_url: async () => {
          throw new Error('HTTP 404');
        },
      }),
    );
    await expect(
      parseWithWasmParser('raw text', { urls: URLS }),
    ).rejects.toThrow(/HTTP 404/);
  });

  it('passes RAW text VERBATIM to model.parse (no TS pre-filter on this path)', async () => {
    const parse = jest.fn(() => stubVector());
    __setWasmParserImporterForTests(async () =>
      stubPkg({
        load_from_url: async () => ({ parse }),
      }),
    );
    // PII-containing input: TS `filterPIIAndSafety` would redact the email —
    // the wasm path must NOT (parser owns PII internally; single authority).
    const raw = 'Contact alice@example.com for math tutoring tomorrow';
    const vector = await parseWithWasmParser(raw, { urls: URLS });
    expect(parse).toHaveBeenCalledTimes(1);
    expect(parse.mock.calls[0][0]).toBe(raw);
    expect(parse.mock.calls[0][0]).toContain('alice@example.com');
    expect(vector).toBeInstanceOf(Float32Array);
    expect(vector).toHaveLength(WASM_PARSER_EMBEDDING_DIM);
  });

  it('propagates Rust abuse rejection unchanged (fail-closed, no vector)', async () => {
    __setWasmParserImporterForTests(async () =>
      stubPkg({
        load_from_url: async () => ({
          parse: () => {
            throw new Error(
              'safety: input rejected (abuse/inappropriate content detected)',
            );
          },
        }),
      }),
    );
    await expect(
      parseWithWasmParser('abusive raw input', { urls: URLS }),
    ).rejects.toThrow(/safety: input rejected/);
  });

  it('throws when model.parse does not return a Float32Array', async () => {
    __setWasmParserImporterForTests(async () =>
      stubPkg({
        load_from_url: async () => ({
          // Stale string-envelope shape must never be mistaken for a vector.
          parse: () => '{"serviceType":"tutoring"}' as unknown as Float32Array,
        }),
      }),
    );
    await expect(
      parseWithWasmParser('raw text', { urls: URLS }),
    ).rejects.toThrow(/must return a Float32Array/);
  });

  it('throws when the vector has the wrong length', async () => {
    __setWasmParserImporterForTests(async () =>
      stubPkg({
        load_from_url: async () => ({
          parse: () => new Float32Array(10),
        }),
      }),
    );
    await expect(
      parseWithWasmParser('raw text', { urls: URLS }),
    ).rejects.toThrow(/length 10, expected 384/);
  });

  it('forwards maxTokens positionally (generation cap only)', async () => {
    const parse = jest.fn(() => stubVector());
    __setWasmParserImporterForTests(async () =>
      stubPkg({
        load_from_url: async () => ({ parse }),
      }),
    );
    await parseWithWasmParser('math tutoring tomorrow', {
      urls: URLS,
      maxTokens: 128,
    });
    expect(parse).toHaveBeenCalledTimes(1);
    expect(parse).toHaveBeenCalledWith('math tutoring tomorrow', 128);
  });

  it('never forwards a caller-supplied schema/prompt to Rust', async () => {
    const parse = jest.fn(() => stubVector());
    __setWasmParserImporterForTests(async () =>
      stubPkg({
        load_from_url: async () => ({ parse }),
      }),
    );
    await parseWithWasmParser('math tutoring tomorrow', {
      urls: URLS,
      // Simulates a stale caller still carrying a schema: the loader has no
      // such option, so it must never reach `parse`.
      ...({ systemPrompt: '{"evil":"schema"}' } as unknown as Record<
        string,
        unknown
      >),
    });
    expect(parse).toHaveBeenCalledTimes(1);
    expect(parse).toHaveBeenCalledWith('math tutoring tomorrow', null);
    for (const arg of parse.mock.calls[0]) {
      expect(arg).not.toBe('{"evil":"schema"}');
    }
  });

  it('loads the model once per URL pair (lazy singleton)', async () => {
    const loadFromUrl = jest.fn(async () => ({
      parse: () => stubVector(),
    }));
    const importer = jest.fn(async () =>
      stubPkg({ load_from_url: loadFromUrl }),
    );
    __setWasmParserImporterForTests(importer);
    await parseWithWasmParser('first query', { urls: URLS });
    await parseWithWasmParser('second query', { urls: URLS });
    expect(importer).toHaveBeenCalledTimes(1);
    expect(loadFromUrl).toHaveBeenCalledTimes(1);
    expect(loadFromUrl).toHaveBeenCalledWith(URLS.tokenizerUrl, URLS.ggufUrl);
  });
});

// TKT-106p step 5 (ADR-035 Option G): the WASM embedder path in
// `runClientPipeline` is retired. The `parseWithWasmParser` tests above
// cover the WASM parser module directly; the client pipeline now ships
// only {envelope, model_version} and is tested in `client-pipeline.spec.ts`.

afterAll(() => {
  __resetWasmParserCacheForTests();
  __setWasmParserImporterForTests(null);
});
