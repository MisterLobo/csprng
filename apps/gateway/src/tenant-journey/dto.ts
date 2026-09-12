/**
 * Tenant-journey DTOs (TKT-049, gateway thin-proxy slice).
 *
 * Wire shapes mirror `apps/core/internal/journey/contracts_draft.go`
 * (Step 1 contract freeze): canonical identity is `tenants.id` UUID, the
 * `{slug}` URL segment is a lookup key only, and every error body uses
 * `ErrorEnvelope {code, message, request_id?}`.
 *
 * Validation here is boundary-only (fail fast with 4xx before any forward);
 * state guards (`slug_taken`, `invalid_transition`, `use_retry`,
 * `tenant_not_found`) live in core and are passed through verbatim.
 */

/** Frozen slug rule (contracts_draft.go): 1–63 chars, DNS label safe. */
export const MAX_SLUG_LENGTH = 63;

/** Frozen slug shape: start with a lowercase letter (ADR-011). */
export const SLUG_PATTERN = /^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$/;

/** Frozen tenant-status vocabulary (wire value of `tenants.status`). */
export type TenantStatus =
  | 'wizard_in_progress'
  | 'provisioning'
  | 'active'
  | 'provisioning_failed'
  | 'suspended'
  | 'deleted'
  | 'abandoned';

/** Frozen error body (all endpoints, all 4xx/5xx). */
export interface ErrorEnvelope {
  code: string;
  message: string;
  request_id?: string;
}

/** GET /v1/slugs/{slug}/available → 200. */
export interface SlugAvailabilityResponse {
  slug: string;
  available: boolean;
  reserved_until?: string;
  reservation_ttl: string;
}

/** POST /v1/tenants → 201 (200 on Idempotency-Key replay). */
export interface CreateTenantRequest {
  name: string;
  slug: string;
  admin_email: string;
  industry?: string;
  timezone?: string;
  currency?: string;
  website?: string;
}

/** POST /v1/tenants → 201. */
export interface CreateTenantResponse {
  id: string;
  slug: string;
  name: string;
  status: TenantStatus;
}

/** GET /v1/tenants/{slug} → 200. */
export interface TenantDetail {
  id: string;
  slug: string;
  name: string;
  status: TenantStatus;
  plan: string;
  industry?: string;
  timezone?: string;
  currency?: string;
  website?: string;
  schema_name: string;
  created_at: string;
  updated_at: string;
}

/** PATCH /v1/tenants/{slug} → 200. Plan persists the step-3 selection only. */
export interface PatchTenantRequest {
  name?: string;
  industry?: string;
  timezone?: string;
  currency?: string;
  website?: string;
  plan?: string;
}

/** One infra artifact's progress line on the T4 page. */
export interface ProvisioningStep {
  name: string;
  status: string;
  error?: string;
}

/** GET /v1/tenants/{slug}/status → 200 (polled by the T4 page). */
export interface TenantStatusResponse {
  id: string;
  slug: string;
  status: TenantStatus;
  steps?: ProvisioningStep[];
}

/** POST /v1/tenants/{slug}/complete → 202 (200 no-op when active). */
export interface CompleteTenantResponse {
  id: string;
  slug: string;
  status: TenantStatus;
}

/** POST /v1/tenants/{slug}/retry → 202. */
export interface RetryTenantResponse {
  id: string;
  slug: string;
  status: TenantStatus;
}

/** POST /v1/tenants/{slug}/invitations → 201 (200 on replay). */
export interface CreateInvitationRequest {
  email: string;
  role: string;
}

/** Token-free listing shape (the invite token travels via email/SMS only). */
export interface InvitationView {
  id: string;
  email: string;
  role: string;
  status: string;
  expires_at: string;
  created_at: string;
}

/** POST /v1/tenants/{slug}/invitations → 201. */
export interface CreateInvitationResponse {
  invitation: InvitationView;
}

/** GET /v1/tenants/{slug}/invitations → 200. */
export interface ListInvitationsResponse {
  invitations: InvitationView[];
}

// ---------------------------------------------------------------------------
// Boundary validation (no new deps: hand-rolled to mirror the frozen rules).
// ---------------------------------------------------------------------------

/** Boundary validation failure: becomes an `ErrorEnvelope` at the controller. */
export interface ValidationFailure {
  code: string;
  message: string;
}

/**
 * Step-2 issuable roles (contracts_draft.go): the wire type reuses the RBAC
 * matrix entries `c.provider`, `b2.org_admin`, `b2.org_member`.
 * `b1.platform_admin` is NEVER issuable here → 400 `invalid_role`.
 */
export const ISSUABLE_INVITE_ROLES: readonly string[] = [
  'c.provider',
  'b2.org_admin',
  'b2.org_member',
];

/** Step-3 plan labels (TKT-044 mockup: Free/Pro/Enterprise selector). */
export const KNOWN_PLANS: readonly string[] = ['Free', 'Pro', 'Enterprise'];

const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
const MAX_NAME_LENGTH = 200;
const MAX_FIELD_LENGTH = 120;

/** Validate a `{slug}` path segment. Failure → 400 `invalid_slug`. */
export function validateSlugParam(slug: unknown): ValidationFailure | null {
  if (typeof slug !== 'string' || slug.length > MAX_SLUG_LENGTH) {
    return {
      code: 'invalid_slug',
      message: `slug must be 1-${MAX_SLUG_LENGTH} chars matching ${SLUG_PATTERN.source}`,
    };
  }
  if (!SLUG_PATTERN.test(slug)) {
    return {
      code: 'invalid_slug',
      message: `slug must start with a lowercase letter and match ${SLUG_PATTERN.source}`,
    };
  }
  return null;
}

function isNonEmptyString(value: unknown, max: number): value is string {
  return typeof value === 'string' && value.length > 0 && value.length <= max;
}

function isValidEmail(value: unknown): value is string {
  return typeof value === 'string' && EMAIL_PATTERN.test(value);
}

function isValidWebsite(value: unknown): boolean {
  if (typeof value !== 'string' || value.length === 0) {
    return false;
  }
  try {
    const url = new URL(value);
    return url.protocol === 'http:' || url.protocol === 'https:';
  } catch {
    return false;
  }
}

/** Validate POST /v1/tenants. Failure → 400 `invalid_slug`/`validation_failed`. */
export function validateCreateTenant(body: unknown): ValidationFailure | null {
  if (typeof body !== 'object' || body === null) {
    return {
      code: 'validation_failed',
      message: 'request body must be an object',
    };
  }
  const req = body as Record<string, unknown>;
  if (!isNonEmptyString(req['name'], MAX_NAME_LENGTH)) {
    return {
      code: 'validation_failed',
      message: `name is required (1-${MAX_NAME_LENGTH} chars)`,
    };
  }
  const slugFailure = validateSlugParam(req['slug']);
  if (slugFailure) {
    return slugFailure;
  }
  if (!isValidEmail(req['admin_email'])) {
    return {
      code: 'validation_failed',
      message: 'admin_email must be a valid email',
    };
  }
  for (const field of ['industry', 'timezone', 'currency'] as const) {
    if (
      req[field] !== undefined &&
      !isNonEmptyString(req[field], MAX_FIELD_LENGTH)
    ) {
      return {
        code: 'validation_failed',
        message: `${field} must be a non-empty string (max ${MAX_FIELD_LENGTH} chars)`,
      };
    }
  }
  if (req['website'] !== undefined && !isValidWebsite(req['website'])) {
    return {
      code: 'validation_failed',
      message: 'website must be a valid http(s) URL',
    };
  }
  return null;
}

const PATCH_FIELDS = [
  'name',
  'industry',
  'timezone',
  'currency',
  'website',
  'plan',
] as const;

/**
 * Validate PATCH /v1/tenants/{slug}.
 * - A `slug` key in the body → 409 `slug_locked` (frozen subdomain-lock rule:
 *   slug is immutable once status ≠ `wizard_in_progress`).
 * - Unknown keys / bad values → 422 `validation_failed`.
 */
export function validatePatchTenant(body: unknown): ValidationFailure | null {
  if (typeof body !== 'object' || body === null) {
    return {
      code: 'validation_failed',
      message: 'request body must be an object',
    };
  }
  const req = body as Record<string, unknown>;
  if ('slug' in req) {
    return {
      code: 'slug_locked',
      message:
        'slug is immutable after the wizard reservation (subdomain lock)',
    };
  }
  const keys = Object.keys(req).filter((k) => req[k] !== undefined);
  if (keys.length === 0) {
    return {
      code: 'validation_failed',
      message: 'at least one field must be provided',
    };
  }
  for (const key of keys) {
    if (!(PATCH_FIELDS as readonly string[]).includes(key)) {
      return { code: 'validation_failed', message: `unknown field: ${key}` };
    }
  }
  if (
    req['name'] !== undefined &&
    !isNonEmptyString(req['name'], MAX_NAME_LENGTH)
  ) {
    return {
      code: 'validation_failed',
      message: `name must be 1-${MAX_NAME_LENGTH} chars`,
    };
  }
  for (const field of ['industry', 'timezone', 'currency'] as const) {
    if (
      req[field] !== undefined &&
      !isNonEmptyString(req[field], MAX_FIELD_LENGTH)
    ) {
      return {
        code: 'validation_failed',
        message: `${field} must be a non-empty string (max ${MAX_FIELD_LENGTH} chars)`,
      };
    }
  }
  if (req['website'] !== undefined && !isValidWebsite(req['website'])) {
    return {
      code: 'validation_failed',
      message: 'website must be a valid http(s) URL',
    };
  }
  if (
    req['plan'] !== undefined &&
    (typeof req['plan'] !== 'string' ||
      !(KNOWN_PLANS as readonly string[]).includes(req['plan']))
  ) {
    return {
      code: 'validation_failed',
      message: `plan must be one of: ${KNOWN_PLANS.join(', ')}`,
    };
  }
  return null;
}

/**
 * Validate POST /v1/tenants/{slug}/invitations.
 * - Non-issuable role (incl. `b1.platform_admin`) → 400 `invalid_role`.
 * - Bad email → 422 `validation_failed`.
 */
export function validateCreateInvitation(
  body: unknown,
): ValidationFailure | null {
  if (typeof body !== 'object' || body === null) {
    return {
      code: 'validation_failed',
      message: 'request body must be an object',
    };
  }
  const req = body as Record<string, unknown>;
  if (
    typeof req['role'] !== 'string' ||
    !ISSUABLE_INVITE_ROLES.includes(req['role'])
  ) {
    return {
      code: 'invalid_role',
      message: `role must be one of: ${ISSUABLE_INVITE_ROLES.join(', ')}`,
    };
  }
  if (!isValidEmail(req['email'])) {
    return {
      code: 'validation_failed',
      message: 'email must be a valid email',
    };
  }
  return null;
}
