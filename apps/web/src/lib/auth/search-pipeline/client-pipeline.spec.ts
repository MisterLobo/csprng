/**
 * Client pipeline contract (TKT-106p step 5 — ADR-035 Option G).
 *
 * The outbound payload carries only {envelope, model_version}.
 * No free-form text and no client vector cross the device edge.
 * The client WASM embedder and deterministic hash vector are retired.
 */
import {
  runClientPipeline,
  LEXICAL_FALLBACK_MODEL_VERSION,
  formatEnvelopeWithConfidence,
} from './client-pipeline';
import { WASM_PARSER_SAFETY_ERROR } from './wasm-parser';
import {
  __setHfIntentParserImporterForTests,
  __resetHfIntentParserCacheForTests,
} from './hf-intent-parser';

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

beforeEach(() => {
  __resetHfIntentParserCacheForTests();
  __setHfIntentParserImporterForTests(null);
});

afterAll(() => {
  __resetHfIntentParserCacheForTests();
  __setHfIntentParserImporterForTests(null);
});

// ---------------------------------------------------------------------------
// AC14 — client payload carries no text
// ---------------------------------------------------------------------------

describe('client payload carries no text', () => {
  it('ships only {envelope, model_version} — no PIIFilteredText, no int8Vector', async () => {
    const payload = await runClientPipeline('find math tutor tomorrow');

    // The payload must NOT contain PIIFilteredText or int8Vector
    expect(payload).not.toHaveProperty('PIIFilteredText');
    expect(payload).not.toHaveProperty('int8Vector');

    // The payload MUST contain structuredEnvelope and modelVersion
    expect(payload).toHaveProperty('structuredEnvelope');
    expect(payload).toHaveProperty('modelVersion');

    // The payload keys are exactly {structuredEnvelope, modelVersion}
    // (intentConfidence is optional and absent on the default lexical path)
    const keys = Object.keys(payload).sort();
    expect(keys).toEqual(['modelVersion', 'structuredEnvelope']);

    // The envelope carries no free-form text — only closed-vocabulary fields
    const envelope = payload.structuredEnvelope;
    expect(envelope.serviceType).toBe('tutoring');
    expect(envelope.abuseDetected).toBe(false);
  });

  it('HF opt-in path also ships only {envelope, model_version} (+ optional confidence)', async () => {
    // Stub the HF importer so no network/model is touched
    __setHfIntentParserImporterForTests(async () => ({
      pipeline: async () => async () => ({
        data: new Float32Array(384).fill(0.5),
        dims: [1, 384],
      }),
    }));

    const payload = await runClientPipeline('find math tutoring tomorrow', {
      useHfParser: true,
    });

    // No text, no vector
    expect(payload).not.toHaveProperty('PIIFilteredText');
    expect(payload).not.toHaveProperty('int8Vector');
    // Envelope + model version present
    expect(payload).toHaveProperty('structuredEnvelope');
    expect(payload).toHaveProperty('modelVersion');
    // Confidence is optional and additive (not free-form text)
    expect(payload).toHaveProperty('intentConfidence');
  });

  it('safety rejection: throws exact message, no payload', async () => {
    await expect(
      runClientPipeline('threat math tutoring tomorrow'),
    ).rejects.toThrow(WASM_PARSER_SAFETY_ERROR);
  });

  it('lexical intent classification produces a valid envelope', async () => {
    const payload = await runClientPipeline('find math tutor tomorrow');
    expect(payload.structuredEnvelope.serviceType).toBe('tutoring');
    expect(payload.structuredEnvelope.abuseDetected).toBe(false);
    expect(payload.modelVersion).toBe(LEXICAL_FALLBACK_MODEL_VERSION);
  });

  it('unknown text produces general/any fallback envelope', async () => {
    const payload = await runClientPipeline('zebra quantum unrelated');
    expect(payload.structuredEnvelope.serviceType).toBe('unknown');
    expect(payload.structuredEnvelope.subject).toBe('general');
  });

  it('formatEnvelopeWithConfidence renders without confidence', () => {
    const summary = formatEnvelopeWithConfidence(
      { serviceType: 'tutoring', subject: 'math' },
      undefined,
    );
    expect(summary).toBe('tutoring/math');
  });
});
