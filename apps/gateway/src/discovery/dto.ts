/**
 * Discovery DTOs (TKT-106o, TKT-106p gateway thin-proxy slice).
 *
 * Wire shapes: the POST body is the TKT-106a `PipelinePayload` exactly as
 * `apps/web/src/app/page-pipeline-demo.tsx` posts it (`PIIFilteredText`,
 * `structuredEnvelope`, `int8Vector`, `modelVersion`; `intentConfidence`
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
 */

import type {
  RankedCandidate,
  SearchRequest,
  StructuredEnvelope,
} from '../proto/csprng/search/v1/search';

/** Top-N forwarded to P when the caller does not choose one (proto default). */
export const DEFAULT_TOP_N = 10;

/** Generous cap on the int8 vector dimension (model dim is 384). */
export const MAX_INT8_VECTOR_DIM = 4096;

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
  int8Vector: number[];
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

  const vector = req['int8Vector'];
  if (!Array.isArray(vector) || vector.length === 0) {
    return {
      failure: {
        code: 'validation_failed',
        message: 'int8Vector must be a non-empty array',
      },
    };
  }
  if (vector.length > MAX_INT8_VECTOR_DIM) {
    return {
      failure: {
        code: 'validation_failed',
        message: `int8Vector must have at most ${MAX_INT8_VECTOR_DIM} components`,
      },
    };
  }
  for (const component of vector) {
    if (
      typeof component !== 'number' ||
      !Number.isInteger(component) ||
      component < -128 ||
      component > 127
    ) {
      return {
        failure: {
          code: 'validation_failed',
          message: 'int8Vector components must be integers in [-128, 127]',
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
      int8Vector: vector as number[],
      modelVersion: req['modelVersion'] as string,
    },
  };
}

/**
 * Map the validated payload to the privacy-contracted `SearchRequest`.
 *
 * Carries ONLY {envelope, int8_vector, model_version, top_n} —
 * no field derived from `PIIFilteredText` exists in this builder, so the
 * drop is structural, not conditional. `consumerId` is set by the caller
 * (DiscoveryService) from the session tenant — never from the body.
 * `rubricVersion` is a default version string; G's ranking uses it.
 */
export function toSearchRequest(
  payload: RankedPayload,
  consumerId: string,
): SearchRequest {
  const envelope: StructuredEnvelope = {
    serviceType: payload.serviceType,
    subjectTags: payload.subject ? [payload.subject] : [],
    timeWindow: undefined,
    language: payload.language,
    audience: payload.audience,
    urgency: payload.urgency,
  };
  return {
    envelope,
    int8Vector: payload.int8Vector,
    modelVersion: payload.modelVersion,
    topN: DEFAULT_TOP_N,
    consumerId,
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
