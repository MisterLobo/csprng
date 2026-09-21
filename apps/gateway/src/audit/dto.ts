/**
 * Audit edge DTOs (TKT-126 Phase 3, Gateway thin proxy).
 *
 * Boundary-only validation for query parameters and response shaping.
 * Admin-only enforcement is the caller's concern (middleware/guard) —
 * the gateway is a pure proxy and authorizes nothing locally.
 */

/** Generic error envelope (mirrors `ErrorEnvelope` from tenant-journey). */
export interface AuditErrorEnvelope {
  code: string;
  message: string;
  request_id: string;
}

/** Boundary validation failure (generic code + message). */
export interface ValidationFailure {
  code: string;
  message: string;
}

/** Max page size accepted from clients (abuse bound). */
export const MAX_PAGE_SIZE = 200;

/** Default page size when not specified. */
export const DEFAULT_PAGE_SIZE = 50;

/** Parse comma-separated action filter. Empty string → empty array. */
export function parseActionFilter(raw: string | undefined): string[] {
  if (!raw) return [];
  return raw
    .split(',')
    .map((a) => a.trim())
    .filter((a) => a.length > 0);
}

/** Validate ISO-8601 date string. Returns null if valid, failure otherwise. */
export function validateIsoDate(
  raw: string | undefined,
  field: string,
): ValidationFailure | null {
  if (raw === undefined || raw === '') return null;
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) {
    return {
      code: 'validation_failed',
      message: `${field} must be a valid ISO-8601 date`,
    };
  }
  return null;
}

/** Validate page_size query param. Returns a clamped integer. */
export function parsePageSize(raw: string | undefined): number {
  if (raw === undefined) return DEFAULT_PAGE_SIZE;
  const parsed = Number.parseInt(raw, 10);
  if (!Number.isSafeInteger(parsed) || parsed <= 0) return DEFAULT_PAGE_SIZE;
  return Math.min(parsed, MAX_PAGE_SIZE);
}

/** Validate the GET /v1/audit query parameters. */
export interface AuditListQuery {
  action: string[];
  actor_id: string;
  resource_type: string;
  from: string;
  to: string;
  page_size: number;
  page_token: string;
}

export function parseAuditListQuery(
  query: Record<string, unknown>,
): { input: AuditListQuery } | { failure: ValidationFailure } {
  const fromFailure = validateIsoDate(
    query['from'] as string | undefined,
    'from',
  );
  if (fromFailure) return { failure: fromFailure };

  const toFailure = validateIsoDate(query['to'] as string | undefined, 'to');
  if (toFailure) return { failure: toFailure };

  return {
    input: {
      action: parseActionFilter(query['action'] as string | undefined),
      actor_id: (query['actor_id'] as string | undefined) ?? '',
      resource_type: (query['resource_type'] as string | undefined) ?? '',
      from: (query['from'] as string | undefined) ?? '',
      to: (query['to'] as string | undefined) ?? '',
      page_size: parsePageSize(query['page_size'] as string | undefined),
      page_token: (query['page_token'] as string | undefined) ?? '',
    },
  };
}

/** Validate the GET /v1/audit/verify/:id param. */
export function parseVerifyIdParam(
  id: unknown,
): { id: string } | { failure: ValidationFailure } {
  if (typeof id !== 'string' || id.length === 0) {
    return {
      failure: { code: 'validation_failed', message: 'id is required' },
    };
  }
  return { id };
}

/** Build an `AuditErrorEnvelope` failure body. */
export function toAuditEnvelope(
  code: string,
  message: string,
  requestId: string,
): AuditErrorEnvelope {
  return { code, message, request_id: requestId };
}

// ---------------------------------------------------------------------------
// Response shapes (mirror proto REST DTOs)
// ---------------------------------------------------------------------------

export interface AuditRecordView {
  id: string;
  occurred_at: string;
  version: string;
  action: string;
  actor_type: string;
  actor_id: string;
  actor_ip_hash: string;
  session_id: string;
  resource_type: string;
  resource_id: string;
  outcome: string;
  failure_reason: string;
  envelope_hash: string;
  rubric_version: string;
  stage: string;
  metadata: string;
  signature: string;
  signer_kid: string;
}

export interface AuditListResponse {
  records: AuditRecordView[];
  next_page_token: string;
}

export interface AuditVerifyResponse {
  valid: boolean;
  signed_at: string;
  signer_kid: string;
}
