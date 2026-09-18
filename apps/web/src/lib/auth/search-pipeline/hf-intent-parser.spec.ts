/**
 * HF intent parser contract (TKT-106a, 2026-09-18).
 *
 * No network, no model downloads: the transformers `pipeline` importer is
 * stub-injected (mirrors the `wasm-parser.spec.ts` stub-importer pattern).
 * Covers: lazy singleton-per-model, empty-text rejection without touching
 * the importer, threshold nulling (`< threshold → null`), flat scorer
 * composition (similarity for service_type/subject + deterministic flat
 * rule tables for time/language/audience/urgency, no per-language
 * branches), 384-dim validation, failure → throw (never fabricate),
 * version stamp, and default-off wiring in `runClientPipeline`
 * (flag absent/false → zero HF network, zero behavior change).
 */
import {
  parseIntentWithHF,
  cosineSimilarity,
  extractByRules,
  extractTime,
  extractTimezone,
  extractDateTime,
  extractCurrencyCode,
  extractCountry,
  extractLanguage,
  extractPriceAmount,
  HF_INTENT_PARSER_MODEL_ID,
  HF_INTENT_PARSER_MODEL_VERSION,
  HF_INTENT_PARSER_EMBEDDING_DIM,
  HF_INTENT_PARSER_DEFAULT_THRESHOLD,
  __setHfIntentParserImporterForTests,
  __resetHfIntentParserCacheForTests,
  HfExtractorFn,
  HfTransformersModule,
} from './hf-intent-parser';
import {
  runClientPipeline,
  formatEnvelopeWithConfidence,
  WASM_PARSER_MODEL_VERSION,
  LEXICAL_FALLBACK_MODEL_VERSION,
} from './client-pipeline';
import {
  __setWasmParserImporterForTests,
  __resetWasmParserCacheForTests,
  WASM_PARSER_SAFETY_ERROR,
} from './wasm-parser';

/** Keywords the stub extractor encodes as one-hot dims (L2-normalized). */
const STUB_KEYWORDS = [
  'tutor',
  'consultant',
  'therapist',
  'coach',
  'math',
  'science',
  'language',
  'cheapest',
  'lowest',
  'minimum',
  'budget',
  'affordable',
  'inexpensive',
  'premium',
  'expensive',
  'high',
];

function keywordVector(text: string): Float32Array {
  const v = new Float32Array(HF_INTENT_PARSER_EMBEDDING_DIM);
  const lower = text.toLowerCase();
  STUB_KEYWORDS.forEach((kw, idx) => {
    if (lower.includes(kw)) v[idx] = 1;
  });
  let norm = 0;
  for (let i = 0; i < v.length; i++) norm += v[i] * v[i];
  norm = Math.sqrt(norm);
  if (norm > 0) {
    for (let i = 0; i < v.length; i++) v[i] /= norm;
  }
  return v;
}

function stubExtractor(
  overrides: Partial<{
    fn: HfExtractorFn;
  }> = {},
): HfExtractorFn {
  if (overrides.fn) return overrides.fn;
  return async (text: string) => ({
    data: keywordVector(text),
    dims: [1, HF_INTENT_PARSER_EMBEDDING_DIM],
  });
}

function stubModule(extractor: HfExtractorFn): HfTransformersModule {
  return {
    pipeline: async () => extractor,
  };
}

function stubWasmVector(): Float32Array {
  const v = new Float32Array(384);
  for (let i = 0; i < v.length; i++) v[i] = ((i % 5) - 2) / 4;
  return v;
}

function stubWasmPkg(): {
  default: () => Promise<unknown>;
  Model: { load_from_url: () => Promise<{ parse: () => Float32Array }> };
} {
  return {
    default: async () => undefined,
    Model: {
      load_from_url: async () => ({
        parse: () => stubWasmVector(),
      }),
    },
  };
}

beforeEach(() => {
  __resetHfIntentParserCacheForTests();
  __setHfIntentParserImporterForTests(null);
  __resetWasmParserCacheForTests();
  __setWasmParserImporterForTests(null);
});

afterAll(() => {
  __resetHfIntentParserCacheForTests();
  __setHfIntentParserImporterForTests(null);
  __resetWasmParserCacheForTests();
  __setWasmParserImporterForTests(null);
});

describe('hf-intent-parser constants', () => {
  it('pins the model id hosting the q8 quantized build (onnx-community lacks model_quantized.onnx → 404)', () => {
    expect(HF_INTENT_PARSER_MODEL_ID).toBe('Xenova/all-MiniLM-L6-v2');
  });

  it('stamps a distinct HF model version and 384-dim contract', () => {
    expect(HF_INTENT_PARSER_MODEL_VERSION).toBe('hf-minilm-L6-v2-384-v1');
    expect(HF_INTENT_PARSER_EMBEDDING_DIM).toBe(384);
    expect(HF_INTENT_PARSER_DEFAULT_THRESHOLD).toBe(0.65);
  });
});

describe('parseIntentWithHF (offline, stubbed pipeline)', () => {
  it('rejects empty filtered text without touching the importer', async () => {
    const importer = jest.fn(async () => stubModule(stubExtractor()));
    __setHfIntentParserImporterForTests(importer);
    await expect(parseIntentWithHF('   ', [])).rejects.toThrow(
      /non-empty PII-filtered text/,
    );
    expect(importer).not.toHaveBeenCalled();
  });

  it('loads the extractor once per model (lazy singleton)', async () => {
    const pipeline = jest.fn(async () => stubExtractor());
    const importer = jest.fn(async () => ({ pipeline }));
    __setHfIntentParserImporterForTests(importer);
    await parseIntentWithHF('find tutor for math', []);
    await parseIntentWithHF('find tutor for math', []);
    expect(importer).toHaveBeenCalledTimes(1);
    expect(pipeline).toHaveBeenCalledTimes(1);
    expect(pipeline).toHaveBeenCalledWith(
      'feature-extraction',
      HF_INTENT_PARSER_MODEL_ID,
      { dtype: 'q8' },
    );
  });

  it('evicts failed loads so the next call retries', async () => {
    const pipeline = jest
      .fn()
      .mockRejectedValueOnce(new Error('CDN down'))
      .mockImplementation(async () => stubExtractor());
    const importer = jest.fn(async () => ({ pipeline }));
    __setHfIntentParserImporterForTests(importer);
    await expect(parseIntentWithHF('find tutor', [])).rejects.toThrow(
      /CDN down/,
    );
    await parseIntentWithHF('find tutor for math', []);
    expect(pipeline).toHaveBeenCalledTimes(2);
  });

  it('classifies service_type/subject via similarity above threshold', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    const result = await parseIntentWithHF('find tutor for math', []);
    expect(result.envelope.serviceType).toBe('tutoring');
    expect(result.envelope.subject).toBe('math');
    expect(result.vector).toBeInstanceOf(Float32Array);
    expect(result.vector).toHaveLength(384);
    expect(result.confidence.serviceType.confidence).toBeGreaterThanOrEqual(
      0.65,
    );
    expect(result.confidence.intentConfidence).toBeGreaterThanOrEqual(0.65);
  });

  it('nulls similarity fields below threshold (single threshold rule)', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    const strict = await parseIntentWithHF('find tutor for math', [], {
      threshold: 0.99,
    });
    expect(strict.envelope.serviceType).toBeUndefined();
    expect(strict.envelope.subject).toBeUndefined();
    expect(strict.confidence.serviceType.confidence).toBeLessThan(0.99);
    const lax = await parseIntentWithHF('find tutor for math', [], {
      threshold: 0,
    });
    expect(lax.envelope.serviceType).toBe('tutoring');
    expect(lax.envelope.subject).toBe('math');
  });

  it('nulls unknown text with zero similarity (no fabrication)', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    const result = await parseIntentWithHF('zebra quantum unrelated', []);
    expect(result.envelope.serviceType).toBeUndefined();
    expect(result.envelope.subject).toBeUndefined();
    expect(result.confidence.intentConfidence).toBe(0);
  });

  it('composes deterministic extractors flatly (no per-field interference)', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    const base = await parseIntentWithHF('find tutor for math', []);
    const withTime = await parseIntentWithHF('find tutor for math morning', []);
    // Time marker fills only time; similarity fields stay stable.
    expect(withTime.envelope.time).toBe('morning');
    expect(base.envelope.time).toBeUndefined();
    expect(withTime.envelope.serviceType).toBe(base.envelope.serviceType);
    expect(withTime.envelope.subject).toBe(base.envelope.subject);
  });

  it('extracts audience/urgency via flat rule tables', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    const result = await parseIntentWithHF(
      'urgent math tutoring for kids tomorrow',
      [],
    );
    expect(result.envelope.audience).toBe('kids');
    expect(result.envelope.urgency).toBe('urgent');
  });

  it('detects language via a flat marker table with en default (no branches)', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    const english = await parseIntentWithHF('find tutor for math', []);
    expect(english.envelope.language).toBe('en');
    const spanish = await parseIntentWithHF('hola find tutor for math', []);
    expect(spanish.envelope.language).toBe('es');
    const french = await parseIntentWithHF('bonjour find tutor', []);
    expect(french.envelope.language).toBe('fr');
  });

  it('uses taxonomy tokens as extra haystack signal without branching', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    const without = await parseIntentWithHF('find tutor', []);
    expect(without.envelope.time).toBeUndefined();
    const withTokens = await parseIntentWithHF('find tutor', ['morning']);
    expect(withTokens.envelope.time).toBe('morning');
  });

  it('throws (no fabrication) when the importer fails', async () => {
    __setHfIntentParserImporterForTests(async () => {
      throw new Error('model CDN unreachable');
    });
    await expect(parseIntentWithHF('find tutor', [])).rejects.toThrow(
      /model CDN unreachable/,
    );
  });

  it('throws (no fabrication) when inference fails', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(async () => {
        throw new Error('inference crashed');
      }),
    );
    await expect(parseIntentWithHF('find tutor', [])).rejects.toThrow(
      /inference crashed/,
    );
  });

  it('throws when the vector has the wrong length', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(async () => ({ data: new Float32Array(10), dims: [1, 10] })),
    );
    await expect(parseIntentWithHF('find tutor', [])).rejects.toThrow(
      /length 10, expected 384/,
    );
  });

  it('throws when the extractor returns a misshapen value', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(
        async () => '{"serviceType":"tutoring"}' as unknown as Float32Array,
      ),
    );
    await expect(parseIntentWithHF('find tutor', [])).rejects.toThrow(
      /must return a Float32Array/,
    );
  });

  it('never sets abuseDetected (caller owns safety)', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    const result = await parseIntentWithHF('find tutor for math', []);
    expect('abuseDetected' in result.envelope).toBe(false);
  });
});

describe('cosineSimilarity + extractByRules units', () => {
  it('scores 1 for identical vectors and 0 for zero-norm input', () => {
    const a = new Float32Array([1, 0, 0]);
    const b = new Float32Array([1, 0, 0]);
    expect(cosineSimilarity(a, b)).toBeCloseTo(1);
    const zero = new Float32Array([0, 0, 0]);
    expect(cosineSimilarity(a, zero)).toBe(0);
  });

  it('extractByRules scans a flat table (first match wins)', () => {
    expect(
      extractByRules('meet in the morning', [
        { value: 'morning', markers: ['morning'] },
        { value: 'evening', markers: ['evening'] },
      ]),
    ).toBe('morning');
    expect(
      extractByRules('nothing scheduled', [
        { value: 'morning', markers: ['morning'] },
      ]),
    ).toBeUndefined();
  });
});

describe('runClientPipeline HF opt-in wiring', () => {
  it('default-off: never touches the HF importer (zero network, zero change)', async () => {
    const hfImporter = jest.fn(async () => stubModule(stubExtractor()));
    __setHfIntentParserImporterForTests(hfImporter);
    __setWasmParserImporterForTests(async () => stubWasmPkg());
    const payload = await runClientPipeline('find math tutoring tomorrow');
    expect(hfImporter).not.toHaveBeenCalled();
    expect(payload.modelVersion).toBe(WASM_PARSER_MODEL_VERSION);
    expect(payload.int8Vector).toBeInstanceOf(Int8Array);
  });

  it('explicit false: never touches the HF importer', async () => {
    const hfImporter = jest.fn(async () => stubModule(stubExtractor()));
    __setHfIntentParserImporterForTests(hfImporter);
    __setWasmParserImporterForTests(async () => stubWasmPkg());
    const payload = await runClientPipeline('find math tutoring tomorrow', {
      useHfParser: false,
    });
    expect(hfImporter).not.toHaveBeenCalled();
    expect(payload.modelVersion).toBe(WASM_PARSER_MODEL_VERSION);
  });

  it('opt-in success: HF envelope+vector with HF version stamp', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    // WASM must be skipped on the HF path — fail the test if it is reached.
    __setWasmParserImporterForTests(async () => {
      throw new Error('wasm must not load on the HF path');
    });
    const raw = 'Contact alice@example.com for math tutoring tomorrow';
    const payload = await runClientPipeline(raw, { useHfParser: true });
    expect(payload.modelVersion).toBe(HF_INTENT_PARSER_MODEL_VERSION);
    expect(payload.int8Vector).toBeInstanceOf(Int8Array);
    expect(payload.int8Vector).toHaveLength(384);
    // PII-first holds: only TS-sanitized text leaves the device.
    expect(payload.PIIFilteredText).not.toContain('alice@example.com');
    expect(payload.structuredEnvelope.abuseDetected).toBe(false);
    expect(payload.structuredEnvelope.serviceType).toBe('tutoring');
    expect(payload.structuredEnvelope.subject).toBe('math');
  });

  it('opt-in respects a custom threshold', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    __setWasmParserImporterForTests(async () => stubWasmPkg());
    const payload = await runClientPipeline('find tutor for math', {
      useHfParser: true,
      hfThreshold: 0.99,
    });
    expect(payload.modelVersion).toBe(HF_INTENT_PARSER_MODEL_VERSION);
    expect(payload.structuredEnvelope.serviceType).toBeUndefined();
  });

  it('opt-in failure: deterministic lexical fallback with distinct version', async () => {
    __setHfIntentParserImporterForTests(async () => {
      throw new Error('model CDN unreachable');
    });
    __setWasmParserImporterForTests(async () => stubWasmPkg());
    const payload = await runClientPipeline('find math tutoring tomorrow', {
      useHfParser: true,
    });
    expect(payload.int8Vector).toBeInstanceOf(Int8Array);
    expect(payload.int8Vector).toHaveLength(384);
    expect(payload.modelVersion).toBe(LEXICAL_FALLBACK_MODEL_VERSION);
    expect(payload.modelVersion).not.toBe(HF_INTENT_PARSER_MODEL_VERSION);
    expect(payload.structuredEnvelope.abuseDetected).toBe(false);
  });

  it('opt-in safety: TS detection blocks with the exact message (no fallback)', async () => {
    const hfImporter = jest.fn(async () => stubModule(stubExtractor()));
    __setHfIntentParserImporterForTests(hfImporter);
    __setWasmParserImporterForTests(async () => stubWasmPkg());
    await expect(
      runClientPipeline('threat math tutoring tomorrow', {
        useHfParser: true,
      }),
    ).rejects.toThrow(WASM_PARSER_SAFETY_ERROR);
    // Safety blocks before any HF inference runs.
    expect(hfImporter).not.toHaveBeenCalled();
  });
});

describe('confidence passthrough (TKT-106a confidence slice, offline)', () => {
  it('opt-in success carries measured per-field confidences + top intentConfidence verbatim', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    __setWasmParserImporterForTests(async () => {
      throw new Error('wasm must not load on the HF path');
    });
    const payload = await runClientPipeline('find tutor for math', {
      useHfParser: true,
    });
    expect(payload.modelVersion).toBe(HF_INTENT_PARSER_MODEL_VERSION);
    // Per-field scores present with measured (non-zero) similarity.
    expect(payload.intentConfidence).toBeDefined();
    expect(payload.intentConfidence?.serviceType.value).toBe('tutoring');
    expect(
      payload.intentConfidence?.serviceType.confidence,
    ).toBeGreaterThanOrEqual(0.65);
    expect(payload.intentConfidence?.subject.value).toBe('math');
    expect(payload.intentConfidence?.subject.confidence).toBeGreaterThanOrEqual(
      0.65,
    );
    // Top is the max of the two similarity fields.
    expect(payload.intentConfidence?.intentConfidence).toBeCloseTo(
      Math.max(
        payload.intentConfidence?.serviceType.confidence ?? 0,
        payload.intentConfidence?.subject.confidence ?? 0,
      ),
      5,
    );
    // Envelope labels match the confidence values where measured.
    expect(payload.structuredEnvelope.serviceType).toBe(
      payload.intentConfidence?.serviceType.value,
    );
    expect(payload.structuredEnvelope.subject).toBe(
      payload.intentConfidence?.subject.value,
    );
    // Demo UI string renders scores with two decimals.
    const summary = formatEnvelopeWithConfidence(
      payload.structuredEnvelope,
      payload.intentConfidence,
    );
    expect(summary).toMatch(/^tutoring \(\d\.\d\d\) \/ math \(\d\.\d\d\)$/);
  });

  it('strict threshold: nulls stay null with their sub-threshold score attached for debug', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    __setWasmParserImporterForTests(async () => stubWasmPkg());
    const payload = await runClientPipeline('find tutor for math', {
      useHfParser: true,
      hfThreshold: 0.99,
    });
    expect(payload.modelVersion).toBe(HF_INTENT_PARSER_MODEL_VERSION);
    // Nulled in the envelope but the measured score is preserved for debug.
    expect(payload.structuredEnvelope.serviceType).toBeUndefined();
    expect(payload.structuredEnvelope.subject).toBeUndefined();
    expect(payload.intentConfidence?.serviceType.value).toBeUndefined();
    expect(payload.intentConfidence?.serviceType.confidence).toBeLessThan(0.99);
    expect(typeof payload.intentConfidence?.serviceType.confidence).toBe(
      'number',
    );
    // Nulled low-confidence renders distinctly: fallback label + score.
    const summary = formatEnvelopeWithConfidence(
      payload.structuredEnvelope,
      payload.intentConfidence,
    );
    expect(summary).toMatch(/^general \(\d\.\d\d\) \/ any \(\d\.\d\d\)$/);
  });

  it('opt-in failure fallback carries zeroed confidence (no fabrication, ≤0.5 cap)', async () => {
    __setHfIntentParserImporterForTests(async () => {
      throw new Error('model CDN unreachable');
    });
    __setWasmParserImporterForTests(async () => stubWasmPkg());
    const payload = await runClientPipeline('find math tutoring tomorrow', {
      useHfParser: true,
    });
    expect(payload.modelVersion).toBe(LEXICAL_FALLBACK_MODEL_VERSION);
    expect(payload.intentConfidence).toBeDefined();
    expect(payload.intentConfidence?.intentConfidence).toBe(0);
    for (const field of [
      'serviceType',
      'subject',
      'time',
      'language',
      'audience',
      'urgency',
    ] as const) {
      expect(payload.intentConfidence?.[field].confidence).toBe(0);
      // Lexical performs no similarity measurement: capped low at the floor.
      expect(payload.intentConfidence?.[field].confidence).toBeLessThanOrEqual(
        0.5,
      );
    }
    expect(payload.intentConfidence?.language.value).toBe('en');
    const summary = formatEnvelopeWithConfidence(
      payload.structuredEnvelope,
      payload.intentConfidence,
    );
    expect(summary).toContain('(0.00)');
  });

  it('formatEnvelopeWithConfidence falls back to legacy form when confidence is absent (WASM-path compat)', () => {
    expect(
      formatEnvelopeWithConfidence(
        { serviceType: 'tutoring', subject: 'math' },
        undefined,
      ),
    ).toBe('tutoring/math');
    expect(formatEnvelopeWithConfidence({}, undefined)).toBe('general/any');
  });
});

describe('full JSON coverage (offline, stubbed)', () => {
  it('time aligns to JSON markers with clock-hour precedence (no breakfast/midday drift)', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    expect(extractTime('meet in the morning')).toBe('morning');
    expect(extractTime('meet early')).toBe('morning');
    expect(extractTime('10AM session')).toBe('morning');
    expect(extractTime('4PM today')).toBe('afternoon');
    expect(extractTime('late appointment')).toBe('afternoon');
    expect(extractTime('evening session')).toBe('evening');
    // Clock hour wins over the bare pm marker: 6PM is evening, not afternoon.
    expect(extractTime('6PM session')).toBe('evening');
    expect(extractTime('late evening session')).toBe('evening');
    // `exams` must not false-positive on the short `am` marker.
    expect(extractTime('Friday exams')).toBeUndefined();
    expect(extractTime('find tutor for math')).toBeUndefined();
    const evening = await parseIntentWithHF('tutor math 6PM', []);
    expect(evening.envelope.time).toBe('evening');
    expect(evening.confidence.time.confidence).toBe(1);
    const none = await parseIntentWithHF('find tutor for math', []);
    expect(none.envelope.time).toBeUndefined();
    expect(none.confidence.time.confidence).toBe(0);
  });

  it('timezone detects CET even though absent from the JSON seed (EST/PDT/Asia/Manila still work)', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    // Proof obligation: CET is NOT in the JSON seed list.
    const reference = require('./reference-phrases.json') as {
      categories: { timezone: string[] };
    };
    expect(reference.categories.timezone).toContain('EST');
    expect(reference.categories.timezone).toContain('PDT');
    expect(reference.categories.timezone).toContain('Asia/Manila');
    expect(reference.categories.timezone).not.toContain('CET');
    // Code abbreviation table still detects it (seed, not closed set).
    expect(extractTimezone('session at 6PM CET')).toBe('CET');
    expect(extractTimezone('session at 6PM EST')).toBe('EST');
    expect(extractTimezone('session PDT')).toBe('PDT');
    expect(extractTimezone('session in Asia/Manila')).toBe('Asia/Manila');
    expect(extractTimezone('session UTC+8')).toBe('UTC+8');
    expect(extractTimezone('find tutor for math')).toBeUndefined();
    const cet = await parseIntentWithHF('tutor math CET', []);
    expect(cet.envelope.timezone).toBe('CET');
    expect(cet.confidence.timezone.confidence).toBe(1);
    const est = await parseIntentWithHF('tutor math EST', []);
    expect(est.envelope.timezone).toBe('EST');
    const none = await parseIntentWithHF('find tutor for math', []);
    expect(none.envelope.timezone).toBeUndefined();
    expect(none.confidence.timezone.confidence).toBe(0);
  });

  it('date_time emits ISO-ish clock plus day anchor, null when absent', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    expect(extractDateTime('session 6PM')).toBe('18:00');
    expect(extractDateTime('Friday 6PM')).toBe('Friday 18:00');
    expect(extractDateTime('4PM today')).toBe('today 16:00');
    expect(extractDateTime('tomorrow')).toBe('tomorrow');
    expect(extractDateTime('next week')).toBe('next week');
    expect(extractDateTime('find tutor for math')).toBeUndefined();
    const full = await parseIntentWithHF('tutor math Friday 6PM', []);
    expect(full.envelope.dateTime).toBe('Friday 18:00');
    expect(full.confidence.dateTime.confidence).toBe(1);
    const none = await parseIntentWithHF('find tutor for math', []);
    expect(none.envelope.dateTime).toBeUndefined();
    expect(none.confidence.dateTime.confidence).toBe(0);
  });

  it('currency defaults to USD, explicit codes win', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    expect(extractCurrencyCode('find tutor')).toBeUndefined();
    expect(extractCurrencyCode('tutor $20')).toBe('USD');
    expect(extractCurrencyCode('tutor 20 EUR')).toBe('EUR');
    const implicit = await parseIntentWithHF('find tutor for math', []);
    expect(implicit.envelope.currency).toBe('USD');
    expect(implicit.confidence.currency.confidence).toBe(0.5);
    const explicit = await parseIntentWithHF('tutor math $20', []);
    expect(explicit.envelope.currency).toBe('USD');
    expect(explicit.confidence.currency.confidence).toBe(1);
  });

  it('price tier uses similarity, amount defaults to 5 USD unless currency-marked (clocks never fabricate)', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    const cheapest = await parseIntentWithHF('cheapest plan', []);
    expect(cheapest.envelope.price).toBe('cheapest');
    expect(cheapest.confidence.price.confidence).toBeGreaterThanOrEqual(0.65);
    const budget = await parseIntentWithHF('budget plan', []);
    expect(budget.envelope.price).toBe('budget');
    const premium = await parseIntentWithHF('premium plan', []);
    expect(premium.envelope.price).toBe('premium');
    const none = await parseIntentWithHF('find tutor for math', []);
    expect(none.envelope.price).toBeUndefined();
    // Raw extractor still measures only: no marker → undefined (no fabrication).
    expect(extractPriceAmount('tutor $20')).toBe(20);
    expect(extractPriceAmount('tutor 20 USD')).toBe(20);
    expect(extractPriceAmount('tutor 6PM')).toBeUndefined();
    expect(extractPriceAmount('find tutor')).toBeUndefined();
    // Explicit amounts override the default at 1.0.
    const withAmount = await parseIntentWithHF('tutor math $20', []);
    expect(withAmount.envelope.priceAmount).toBe(20);
    expect(withAmount.confidence.priceAmount.confidence).toBe(1);
    expect(withAmount.confidence.priceAmount.value).toBe(20);
    // Absent → schema default 5 (USD) at honest 0.5 (mirrors currency/language
    // defaults — not 1.0, nothing measured; not 0, a default IS carried).
    // Reference: reference-phrases.json price.decimal "defaults to 5 USD".
    const noAmount = await parseIntentWithHF('tutor math 6PM', []);
    expect(noAmount.envelope.priceAmount).toBe(5);
    expect(noAmount.confidence.priceAmount.confidence).toBe(0.5);
    expect(noAmount.confidence.priceAmount.value).toBe(5);
    const bareNone = await parseIntentWithHF('find tutor for math', []);
    expect(bareNone.envelope.priceAmount).toBe(5);
    expect(bareNone.confidence.priceAmount.confidence).toBe(0.5);
  });

  it('lexical fallback carries the schema 5 USD default at 0 (degraded, not measured)', async () => {
    __setHfIntentParserImporterForTests(async () => {
      throw new Error('model CDN unreachable');
    });
    __setWasmParserImporterForTests(async () => stubWasmPkg());
    const payload = await runClientPipeline('find math tutoring tomorrow', {
      useHfParser: true,
    });
    expect(payload.modelVersion).toBe(LEXICAL_FALLBACK_MODEL_VERSION);
    // User mandates the 5 default even on the degraded path; 0 (not 0.5)
    // distinguishes "nothing measured" from the HF deterministic default
    // (rules ran, no amount found → 0.5). Prior fallback zeros preserved.
    expect(payload.structuredEnvelope.priceAmount).toBe(5);
    expect(payload.structuredEnvelope.currency).toBe('USD');
    expect(payload.intentConfidence?.priceAmount.value).toBe(5);
    expect(payload.intentConfidence?.priceAmount.confidence).toBe(0);
    // Default stays transport-only in display (mirrors currency): no `$5` noise.
    const summary = formatEnvelopeWithConfidence(
      payload.structuredEnvelope,
      payload.intentConfidence,
    );
    expect(summary).not.toContain('$5');
  });

  it('formatter prints priceAmount only when explicit (default stays transport-only)', () => {
    const base = {
      serviceType: { value: 'tutoring', confidence: 0.71 },
      subject: { value: 'math', confidence: 0.71 },
      time: { value: undefined, confidence: 0 },
      language: { value: 'en', confidence: 0.5 },
      audience: { value: undefined, confidence: 0 },
      urgency: { value: undefined, confidence: 0 },
      timezone: { value: undefined, confidence: 0 },
      dateTime: { value: undefined, confidence: 0 },
      currency: { value: 'USD', confidence: 0.5 },
      price: { value: undefined, confidence: 0 },
      country: { value: undefined, confidence: 0 },
      intentConfidence: 0.71,
    } as const;
    // Default 5 @0.5 (HF) and 5 @0 (lexical) render as the bare base string.
    expect(
      formatEnvelopeWithConfidence(
        { serviceType: 'tutoring', subject: 'math', priceAmount: 5 },
        { ...base, priceAmount: { value: 5, confidence: 0.5 } },
      ),
    ).toBe('tutoring (0.71) / math (0.71)');
    expect(
      formatEnvelopeWithConfidence(
        { serviceType: 'tutoring', subject: 'math', priceAmount: 5 },
        { ...base, priceAmount: { value: 5, confidence: 0 } },
      ),
    ).toBe('tutoring (0.71) / math (0.71)');
    // Explicit $20 @1.0 renders (mirrors explicit-currency display).
    expect(
      formatEnvelopeWithConfidence(
        { serviceType: 'tutoring', subject: 'math', priceAmount: 20 },
        { ...base, priceAmount: { value: 20, confidence: 1 } },
      ),
    ).toBe('tutoring (0.71) / math (0.71); $20 (1.00)');
  });

  it('country matches US/CA/MX codes without pronoun false-positives', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    expect(extractCountry('tutor in US')).toBe('US');
    expect(extractCountry('tutor in Canada')).toBe('CA');
    expect(extractCountry('tutor in MX')).toBe('MX');
    // Lowercase pronoun `us` must not map to `US`.
    expect(extractCountry('tutor for us')).toBeUndefined();
    expect(extractCountry('find tutor for math')).toBeUndefined();
    const us = await parseIntentWithHF('tutor math US', []);
    expect(us.envelope.country).toBe('US');
    expect(us.confidence.country.confidence).toBe(1);
    const none = await parseIntentWithHF('find tutor for math', []);
    expect(none.envelope.country).toBeUndefined();
    expect(none.confidence.country.confidence).toBe(0);
  });

  it('language keeps en default with explicit es/fr and mixed (Latin stays en)', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    expect(extractLanguage('find tutor for math')).toBe('en');
    expect(extractLanguage('hola tutor')).toBe('es');
    expect(extractLanguage('bonjour tutor')).toBe('fr');
    expect(extractLanguage('hola bonjour tutor')).toBe('mixed');
    expect(extractLanguage('Math tutor for Friday exams, Latin')).toBe('en');
    const mixed = await parseIntentWithHF('hola bonjour tutor', []);
    expect(mixed.envelope.language).toBe('mixed');
    expect(mixed.confidence.language.confidence).toBe(1);
    const latin = await parseIntentWithHF(
      'Math tutor for Friday exams, Latin',
      [],
    );
    expect(latin.envelope.language).toBe('en');
  });

  it('full example carries every field with scores ("Math tutor for Friday exams, Latin, 6PM EST/CET")', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    __setWasmParserImporterForTests(async () => {
      throw new Error('wasm must not load on the HF path');
    });
    const payload = await runClientPipeline(
      'Math tutor for Friday exams, Latin, 6PM EST/CET',
      { useHfParser: true },
    );
    expect(payload.structuredEnvelope.serviceType).toBe('tutoring');
    expect(payload.structuredEnvelope.subject).toBe('math');
    expect(payload.structuredEnvelope.time).toBe('evening');
    expect(payload.structuredEnvelope.timezone).toBe('EST');
    expect(payload.structuredEnvelope.dateTime).toBe('Friday 18:00');
    expect(payload.structuredEnvelope.currency).toBe('USD');
    expect(payload.structuredEnvelope.language).toBe('en');
    // Filtered text ships (no PII in this query, so content is preserved);
    // abuse stays caller-owned (never set inside the HF parser).
    expect(payload.PIIFilteredText).toContain('tutor');
    expect(payload.structuredEnvelope.abuseDetected).toBe(false);
    expect('abuseDetected' in (payload.intentConfidence ?? {})).toBe(false);
    const summary = formatEnvelopeWithConfidence(
      payload.structuredEnvelope,
      payload.intentConfidence,
    );
    expect(summary).toContain('tutoring (');
    expect(summary).toContain('tz EST (1.00)');
    expect(summary).toContain('dt Friday 18:00 (1.00)');
  });

  it('format appends new fields only when present (legacy base preserved)', () => {
    expect(
      formatEnvelopeWithConfidence(
        { serviceType: 'tutoring', subject: 'math', timezone: 'CET' },
        {
          serviceType: { value: 'tutoring', confidence: 0.71 },
          subject: { value: 'math', confidence: 0.71 },
          time: { value: undefined, confidence: 0 },
          language: { value: 'en', confidence: 0.5 },
          audience: { value: undefined, confidence: 0 },
          urgency: { value: undefined, confidence: 0 },
          timezone: { value: 'CET', confidence: 1 },
          dateTime: { value: undefined, confidence: 0 },
          currency: { value: 'USD', confidence: 0.5 },
          price: { value: undefined, confidence: 0 },
          priceAmount: { value: undefined, confidence: 0 },
          country: { value: undefined, confidence: 0 },
          intentConfidence: 0.71,
        },
      ),
    ).toBe('tutoring (0.71) / math (0.71); tz CET (1.00)');
  });
});
