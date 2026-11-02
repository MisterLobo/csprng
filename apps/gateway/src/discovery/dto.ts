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
 * Time window (TKT-275, TKT-305): the envelope's `timeWindow` may be supplied
 * by the client (TKT-305) and is forwarded verbatim when RFC 3339-valid;
 * otherwise it is composed server-side from the server clock via
 * `composeTimeWindow` (TKT-275) — see below for the two landed-code
 * constraints that fix its shape.
 */

import {
  AvailabilityState,
  type RankedCandidate,
  type SearchRequest,
  type StructuredEnvelope,
  type TimeWindow,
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
  /** Client-supplied time window (shape-valid only; RFC-validity re-checked by isClientTimeWindowValid). */
  timeWindow?: TimeWindow;
}

/**
 * One bookable slot on a provider card. Instants only — never a hold
 * id, a block name, a reason, or a booking status.
 */
export interface ProviderSlot {
  readonly start_utc: string;
  readonly end_utc: string;
}

/**
 * The card's bookable-availability state.
 */
export type ProviderAvailabilityState = 'available' | 'unavailable' | 'unknown';

/**
 * Bookable availability for one provider, inside the search window.
 */
export interface ProviderAvailability {
  /**
   * 'available' = at least one bookable slot; 'unavailable' = read and
   * none; 'unknown' = could not be read. 'unavailable' and 'unknown'
   * are different facts and must never share a rendering.
   */
  readonly state: ProviderAvailabilityState;
  /** Total bookable slots in the window, before the wire cap. */
  readonly slot_count: number;
  /** The bookable slots, earliest first, at most 5. */
  readonly slots: readonly ProviderSlot[];
}

/** One C2 provider card, as the web slice renders it (TKT-106m). */
export interface ProviderCard {
  /** Provider display name (G `RankedCandidate.displayName`). */
  name: string;
  /** Opaque provider id, passed through verbatim from G. */
  provider_id: string;
  /** Final composed score from G (rubric-weighted). */
  score: number;
  /** Bookable availability inside the search window (TKT-290b). */
  readonly availability: ProviderAvailability;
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

/** RFC 3339 shape (full-date T full-time with required tz offset). */
const RFC3339_RE =
  /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,9})?(Z|[+-]\d{2}:\d{2})$/;

/**
 * Round-trip validity check for a single RFC 3339 instant: parse it, then
 * verify the instant's calendar components (in the input's own offset) match
 * the input's components. This rejects rollover (e.g. Feb 30) that
 * `Date.parse` silently accepts, keeping gateway validity a subset of Go's
 * `time.Parse(time.RFC3339)`. Conservative: some Go-accepted forms may be
 * rejected; that is safe because the caller falls back to the composed
 * default.
 */
function isRfc3339InstantValid(s: string): boolean {
  const m = s.match(
    /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(\.(\d{1,9}))?(Z|([+-])(\d{2}):(\d{2}))$/,
  );
  if (!m) return false;
  const ms = Date.parse(s);
  if (Number.isNaN(ms)) return false;
  const offsetMinutes =
    m[9] === 'Z' || m[9] === undefined
      ? 0
      : (m[10] === '-' ? -1 : 1) *
        (parseInt(m[11]!, 10) * 60 + parseInt(m[12]!, 10));
  // Instant shifted into the input's own offset; compare calendar components.
  const local = new Date(ms + offsetMinutes * 60_000);
  if (local.getUTCFullYear() !== parseInt(m[1]!, 10)) return false;
  if (local.getUTCMonth() + 1 !== parseInt(m[2]!, 10)) return false;
  if (local.getUTCDate() !== parseInt(m[3]!, 10)) return false;
  if (local.getUTCHours() !== parseInt(m[4]!, 10)) return false;
  if (local.getUTCMinutes() !== parseInt(m[5]!, 10)) return false;
  if (local.getUTCSeconds() !== parseInt(m[6]!, 10)) return false;
  // Millisecond round-trip (fractional beyond ms is truncated by Date.parse).
  if (m[8] !== undefined) {
    const fracMs = parseInt((m[8] + '000').slice(0, 3), 10);
    if (local.getUTCMilliseconds() !== fracMs) return false;
  } else if (local.getUTCMilliseconds() !== 0) {
    return false;
  }
  return true;
}

/**
 * Validate a client-supplied time window: RFC 3339 shape on both bounds,
 * round-trip validity (no rollover), and `end > start`. Returns a type guard.
 */
export function isClientTimeWindowValid(value: unknown): value is TimeWindow {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) {
    return false;
  }
  const o = value as Record<string, unknown>;
  if (typeof o.start !== 'string' || typeof o.end !== 'string') {
    return false;
  }
  if (!RFC3339_RE.test(o.start) || !RFC3339_RE.test(o.end)) {
    return false;
  }
  if (!isRfc3339InstantValid(o.start) || !isRfc3339InstantValid(o.end)) {
    return false;
  }
  const startMs = Date.parse(o.start);
  const endMs = Date.parse(o.end);
  if (Number.isNaN(startMs) || Number.isNaN(endMs)) {
    return false;
  }
  return endMs > startMs;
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
  // Client-supplied time window: shape check only at the boundary; malformed
  // values are dropped (fail-safe) rather than rejected, so a bad window
  // never 500s the search — toSearchRequest falls back to the composed default.
  let timeWindow: TimeWindow | undefined;
  const rawTw = envelope['timeWindow'];
  if (typeof rawTw === 'object' && rawTw !== null && !Array.isArray(rawTw)) {
    const o = rawTw as Record<string, unknown>;
    if (
      typeof o.start === 'string' &&
      typeof o.end === 'string' &&
      o.start.length <= MAX_TEXT_FIELD_LENGTH &&
      o.end.length <= MAX_TEXT_FIELD_LENGTH
    ) {
      timeWindow = { start: o.start, end: o.end };
    }
  }
  return {
    input: {
      serviceType: str('serviceType'),
      subject: str('subject'),
      language: str('language'),
      audience: str('audience'),
      urgency: str('urgency'),
      modelVersion: req['modelVersion'] as string,
      ...(timeWindow !== undefined ? { timeWindow } : {}),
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
 * `time_window` prefers the client's expressed time (TKT-305) when it passes
 * `isClientTimeWindowValid` (RFC 3339, no rollover, `end > start`); otherwise
 * it falls back to the composed server-side default (TKT-275). An absent or
 * invalid window never reaches core — the default is supplied here rather than
 * defaulted downstream where a client defect would launder into a silent
 * green 200.
 */
export function toSearchRequest(payload: RankedPayload): SearchRequest {
  const window =
    payload.timeWindow !== undefined &&
    isClientTimeWindowValid(payload.timeWindow)
      ? payload.timeWindow
      : composeTimeWindow();
  const envelope: StructuredEnvelope = {
    serviceType: payload.serviceType,
    subjectTags: payload.subject ? [payload.subject] : [],
    timeWindow: window,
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
 *
 * The mapper stays a 1:1 pure per-row mapper with an unchanged
 * signature, so `out.ranked.map(toProviderCard)` is unchanged.
 */
export function toProviderCard(candidate: RankedCandidate): ProviderCard {
  return {
    name: candidate.displayName,
    provider_id: candidate.providerId,
    score: candidate.finalScore,
    availability: toProviderAvailability(candidate),
  };
}

/**
 * Map the row's bookable-availability state and slots to the card's
 * availability object.
 *
 * The state mapping is FAIL-SAFE: `AVAILABILITY_STATE_AVAILABLE` becomes
 * `'available'`, `AVAILABILITY_STATE_UNAVAILABLE` becomes
 * `'unavailable'`, and EVERYTHING ELSE — including
 * `AVAILABILITY_STATE_UNSPECIFIED`, a state this gateway has never seen —
 * becomes `'unknown'`. A core that omits the field can therefore never
 * produce a false `'available'`.
 *
 * The slots are carried verbatim: core already dropped the non-bookable
 * ones, and each slot carries its two instants and nothing else. The
 * card never claims "these are all the slots" — `slot_count` is the
 * total before the wire cap.
 */
export function toProviderAvailability(
  candidate: RankedCandidate,
): ProviderAvailability {
  const state = toProviderAvailabilityState(candidate.availabilityState);
  const slots = (candidate.slots ?? []).map((slot) => ({
    start_utc: slot.startUtc,
    end_utc: slot.endUtc,
  }));
  return {
    state,
    slot_count: candidate.slotCount ?? slots.length,
    slots,
  };
}

/**
 * Map the proto's availability state to the card's state vocabulary.
 *
 * Fail-safe by construction: only the two explicit states map to
 * themselves, and every other value — including the unset
 * `AVAILABILITY_STATE_UNSPECIFIED` — is `'unknown'`.
 */
export function toProviderAvailabilityState(
  state: AvailabilityState | undefined,
): ProviderAvailabilityState {
  switch (state) {
    case AvailabilityState.AVAILABILITY_STATE_AVAILABLE:
      return 'available';
    case AvailabilityState.AVAILABILITY_STATE_UNAVAILABLE:
      return 'unavailable';
    default:
      return 'unknown';
  }
}
