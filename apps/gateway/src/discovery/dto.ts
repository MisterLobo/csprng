/**
 * Discovery DTOs (TKT-106o, TKT-106p gateway thin-proxy slice).
 *
 * Wire shapes: the POST body is the TKT-106a `PipelinePayload` exactly as
 * `apps/web/src/app/page-pipeline-demo.tsx` posts it (`PIIFilteredText`,
 * `structuredEnvelope`, `modelVersion`; `intentConfidence`
 * optional and ignorable). The response is the C2 card shape the web slice
 * already renders per TKT-106m: a list of `{name, ...}` entries the page's
 * `toProviderCards` adopts.
 *
 * Privacy (ADR-018 D2, binding): `PIIFilteredText` is shape-checked at the
 * boundary and then DROPPED — it never reaches the `SearchRequest` mapper
 * below, so it cannot reach P or G. `toSearchRequest` is the only builder of
 * the outbound message and carries no text field by construction.
 *
 * Validation is boundary-only (fail fast with 400 before any forward), per
 * the gateway thin-controller discipline.
 *
 * Time window (TKT-275): the envelope's `timeWindow` is composed server-side
 * from the server clock — see `composeTimeWindow` below for the two landed-code
 * constraints that fix its shape.
 */

import type {
  RankedCandidate,
  SearchRequest,
  StructuredEnvelope,
  TimeWindow,
} from '../proto/csprng/search/v1/search';

/** Top-N forwarded to P when the caller does not choose one (proto default). */
export const DEFAULT_TOP_N = 10;

/**
 * Default search window length in days (TKT-275).
 *
 * Product ruling: supply is weekly-recurring (ADR-007), so any window
 * shorter than one recurrence period is broken rather than narrow. Held
 * well under the TKT-147 30-day ceiling so a Stage-5 predicate that admits
 * a single slot anywhere in the window is not diluted.
 */
export const DEFAULT_WINDOW_DAYS = 7;

/** Milliseconds in one day, for the window arithmetic below. */
const MS_PER_DAY = 86_400_000;

/** Bound on `PIIFilteredText` / envelope string fields (shape check only). */
export const MAX_TEXT_FIELD_LENGTH = 20000;

/** Frozen error body shape (all endpoints, all 4xx/5xx). */
export interface ErrorEnvelope {
  code: string;
  message: string;
  request_id?: string;
}

/** Boundary validation failure: becomes an `ErrorEnvelope` at the controller. */
export interface ValidationFailure {
  code: string;
  message: string;
}

/**
 * Normalized ranked payload — the four `PipelinePayload` fields after
 * boundary validation, with `PIIFilteredText` already discarded.
 */
export interface RankedPayload {
  serviceType: string;
  /** Single client-side subject tag; P's `subjectTags` is repeated. */
  subject: string;
  language: string;
  audience: string;
  urgency: string;
  modelVersion: string;
}

/** One C2 provider card, as the web slice renders it (TKT-106m). */
export interface ProviderCard {
  /** Provider display name (G `RankedCandidate.displayName`). */
  name: string;
  /** Opaque provider id, passed through verbatim from G. */
  provider_id: string;
  /** Final composed score from G (rubric-weighted). */
  score: number;
}

/** `POST /v1/discovery/ranked` → 200. */
export interface RankedProvidersResponse {
  providers: ProviderCard[];
}

/** `GET /v1/discovery/providers` → 200 (direct-supply fallback list). */
export interface ProvidersResponse {
  providers: ProviderCard[];
}

/** Build an `ErrorEnvelope` failure for `HttpException`. */
export function toEnvelope(
  code: string,
  message: string,
  requestId: string,
): ErrorEnvelope {
  return { code, message, request_id: requestId };
}

function isBoundedString(value: unknown, max = MAX_TEXT_FIELD_LENGTH): boolean {
  return typeof value === 'string' && value.length > 0 && value.length <= max;
}

function isEnvelopeStringField(
  env: Record<string, unknown>,
  key: string,
): boolean {
  const value = env[key];
  return value === undefined || isBoundedString(value);
}

/**
 * Validate the ranked POST body (the TKT-106a `PipelinePayload`).
 *
 * `PIIFilteredText` is accepted (the web posts it) and shape-checked, then
 * dropped — the returned `RankedPayload` carries no field derived from it.
 * Anything else malformed → 400 `validation_failed` before any forward.
 */
export function validateRankedPayload(
  body: unknown,
): { input: RankedPayload } | { failure: ValidationFailure } {
  if (typeof body !== 'object' || body === null || Array.isArray(body)) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'request body must be an object',
      },
    };
  }
  const req = body as Record<string, unknown>;

  // Dropped-by-contract field: type-check only, never mapped, never logged.
  if (
    req['PIIFilteredText'] !== undefined &&
    typeof req['PIIFilteredText'] !== 'string'
  ) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'PIIFilteredText must be a string when present',
      },
    };
  }

  const env = req['structuredEnvelope'];
  if (typeof env !== 'object' || env === null || Array.isArray(env)) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'structuredEnvelope must be an object',
      },
    };
  }
  const envelope = env as Record<string, unknown>;
  for (const field of [
    'serviceType',
    'subject',
    'language',
    'audience',
    'urgency',
  ] as const) {
    if (!isEnvelopeStringField(envelope, field)) {
      return {
        failure: {
          code: 'validation_failed',
          message: `structuredEnvelope.${field} must be a non-empty string when present`,
        },
      };
    }
  }

  if (!isBoundedString(req['modelVersion'], 120)) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'modelVersion must be a non-empty string',
      },
    };
  }

  const str = (key: string): string => {
    const value = envelope[key];
    return typeof value === 'string' ? value : '';
  };
  return {
    input: {
      serviceType: str('serviceType'),
      subject: str('subject'),
      language: str('language'),
      audience: str('audience'),
      urgency: str('urgency'),
      modelVersion: req['modelVersion'] as string,
    },
  };
}

/**
 * Compose the envelope's default time window (TKT-275).
 *
 * `[start of the current UTC day, +DEFAULT_WINDOW_DAYS days)` — the window
 * G's orchestrator Gate 3 hard-requires and no other layer supplies.
 *
 * Two bound facts constrain this shape, both from landed code rather than
 * from preference:
 *
 * - **Day-granular start, not rolling `now`.** P folds `time_window` into the
 *   query embedding text
 *   (`apps/ai/src/embedding_servicer.py:_envelope_to_text`),
 *   so a per-second rolling start would make two identical searches embed
 *   differently — poisoning recall measurement (ADR-035 D5) and leaking a
 *   timing signal. Truncating to `00:00:00.000Z` keeps identical searches
 *   embedding identically within a day.
 * - **Must cross a UTC calendar boundary.** `availability.GenerateSlots`
 *   returns zero slots, silently, when both bounds land on the same UTC date
 *   (`apps/core/internal/availability/slots.go:34-38`); a 7-day window spans
 *   seven.
 *
 * Both bounds are emitted with `toISOString()` — the full offset-qualified
 * form ending in `Z`, which is what `schedule.ParseTimeWindow` parses with
 * `time.Parse(time.RFC3339, …)` and requires `end.After(start)`
 * (`apps/core/internal/schedule/engine.go:126`).
 */
function composeTimeWindow(now: Date = new Date()): TimeWindow {
  const start = new Date(now);
  start.setUTCHours(0, 0, 0, 0);
  const end = new Date(start.getTime() + DEFAULT_WINDOW_DAYS * MS_PER_DAY);
  return { start: start.toISOString(), end: end.toISOString() };
}

/**
 * Map the validated payload to the privacy-contracted `SearchRequest`.
 *
 * Carries ONLY {envelope, embedding, model_version, top_n, rubric_version} —
 * no field derived from `PIIFilteredText` exists in this builder, so the
 * drop is structural, not conditional. `rubricVersion` is a default
 * version string; G's ranking uses it. Neither tenant nor consumer
 * identity is set here — both come from the JWT via the gRPC
 * interceptor, never from the request body.
 *
 * `time_window` is composed server-side (TKT-275): the client's optional
 * expressed time is not consumed in v1, and an absent window fails G's
 * Gate 3 outright, so the default is supplied here rather than defaulted
 * downstream where a client defect would launder into a silent green 200.
 */
export function toSearchRequest(payload: RankedPayload): SearchRequest {
  const envelope: StructuredEnvelope = {
    serviceType: payload.serviceType,
    subjectTags: payload.subject ? [payload.subject] : [],
    timeWindow: composeTimeWindow(),
    language: payload.language,
    audience: payload.audience,
    urgency: payload.urgency,
  };
  return {
    envelope,
    embedding: [],
    modelVersion: payload.modelVersion,
    topN: DEFAULT_TOP_N,
    rubricVersion: 'default',
  };
}

/**
 * Map one G `RankedCandidate` to the C2 card shape the web slice renders.
 *
 * The composed path returns `RankedCandidate` with `finalScore` (the
 * rubric-weighted score) rather than the bare `Candidate.score` from the
 * Stage-4 Retrieve RPC. The web slice renders `score` as the match
 * indicator, so we surface `finalScore` there.
 */
export function toProviderCard(candidate: RankedCandidate): ProviderCard {
  return {
    name: candidate.displayName,
    provider_id: candidate.providerId,
    score: candidate.finalScore,
  };
}
