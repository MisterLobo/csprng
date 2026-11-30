/**
 * Provider-journey DTOs (TKT-293a, gateway slice).
 *
 * Wire shapes are snake_case REST matching the web transport
 * (`apps/web/src/lib/provider-journey/api.ts`) and the Core proto
 * (`proto/csprng/provider/v1/provider.proto`, ProviderJourneyService).
 * The gateway owns NO policy: every state decision lives in Core.
 */

/** Frozen error body (all endpoints, all 4xx/5xx). */
export interface ErrorEnvelope {
  code: string;
  message: string;
  request_id?: string;
}

/** One weekly availability block (snake_case REST). */
export interface AvailabilityBlock {
  id: string;
  name: string;
  day_of_week: number;
  start_local: string;
  end_local: string;
  timezone: string;
  buffer_minutes: number;
  is_active: boolean;
}

/** One ad-hoc override (snake_case REST). */
export interface AvailabilityOverride {
  id: string;
  start_date: string;
  end_date: string;
  start_local?: string;
  end_local?: string;
  timezone: string;
  is_blocking: boolean;
  reason?: string;
}

/** Provider settings (snake_case REST). */
export interface ProviderSettings {
  slot_duration_minutes: number;
  booking_pending_timeout_minutes: number;
  confirmation_timeout_hours: number;
  timezone: string;
}

/**
 * Provider profile (TKT-331j wave-2 transport). Mirrors the web
 * client's ProviderProfile field-for-field: avatar_url is the one
 * rename vs Core's Avatar. No provider_id/tenant_id on the wire —
 * both are derived server-side at Core.
 */
export interface ProviderProfile {
  display_name: string;
  bio: string;
  avatar_url: string;
  service_types: string[];
  timezone: string;
  /**
   * TKT-293k: provider-set session price in integer minor units of the
   * tenant currency. null = explicit unset; omitted = preserve the stored
   * value (the service maps null to the wire's unset_session_price flag).
   */
  session_price_minor?: number | null;
}

/** GET /v1/provider/availability → 200. */
export interface ListAvailabilityResponse {
  blocks: AvailabilityBlock[];
  overrides: AvailabilityOverride[];
  settings?: ProviderSettings;
}

/** GET /v1/provider/settings → 200. */
export interface GetProviderSettingsResponse {
  settings: ProviderSettings;
}

/** PUT /v1/provider/settings request body. */
export interface PutProviderSettingsRequest {
  slot_duration_minutes: number;
  booking_pending_timeout_minutes: number;
  confirmation_timeout_hours: number;
  timezone: string;
}

/** PUT /v1/provider/settings → 200. */
export interface PutProviderSettingsResponse {
  settings: ProviderSettings;
}

/** POST /v1/provider/availability/blocks request body. */
export interface CreateAvailabilityBlockRequest {
  name: string;
  day_of_week: number;
  start_local: string;
  end_local: string;
  timezone: string;
  buffer_minutes: number;
  is_active: boolean;
}

/** POST /v1/provider/availability/blocks → 201. */
export interface CreateAvailabilityBlockResponse {
  block: AvailabilityBlock;
}

/** GET /v1/provider/availability/blocks/{id} → 200. */
export interface GetAvailabilityBlockResponse {
  block: AvailabilityBlock;
}

/** PATCH /v1/provider/availability/blocks/{id} request body. */
export interface UpdateAvailabilityBlockRequest {
  name: string;
  day_of_week: number;
  start_local: string;
  end_local: string;
  timezone: string;
  buffer_minutes: number;
  is_active: boolean;
}

/** PATCH /v1/provider/availability/blocks/{id} → 200. */
export interface UpdateAvailabilityBlockResponse {
  block: AvailabilityBlock;
}

/** DELETE /v1/provider/availability/blocks/{id} → 200. */
export interface DeleteAvailabilityBlockResponse {
  deleted: boolean;
}

/** POST /v1/provider/availability/overrides request body. */
export interface CreateAvailabilityOverrideRequest {
  start_date: string;
  end_date: string;
  start_local?: string;
  end_local?: string;
  timezone: string;
  is_blocking: boolean;
  reason?: string;
}

/** POST /v1/provider/availability/overrides → 201. */
export interface CreateAvailabilityOverrideResponse {
  override: AvailabilityOverride;
}

/** PATCH /v1/provider/availability/overrides/{id} request body. */
export interface UpdateAvailabilityOverrideRequest {
  start_date: string;
  end_date: string;
  start_local?: string;
  end_local?: string;
  timezone: string;
  is_blocking: boolean;
  reason?: string;
}

/** PATCH /v1/provider/availability/overrides/{id} → 200. */
export interface UpdateAvailabilityOverrideResponse {
  override: AvailabilityOverride;
}

/** DELETE /v1/provider/availability/overrides/{id} → 200. */
export interface DeleteAvailabilityOverrideResponse {
  deleted: boolean;
}

/**
 * POST /api/v1/providers/join/evidence request body (TKT-293e).
 *
 * The `{evidence}` bundle shape (TKT-103d/103f): the map is keyed by
 * requirement key. No `vertical`, `industry`, or `provider_id` ever
 * travels — tenancy and the requirement list resolve server-side in
 * Core. The gateway never inspects, renames, or validates the keys;
 * extra top-level body keys are transport noise, ignored here, and
 * never forwarded.
 */
export interface SubmitEvidenceRequest {
  email: string;
  evidence: Record<string, string>;
}

/**
 * POST /api/v1/providers/join/evidence → 200 (TKT-293e, renamed in TKT-331c).
 *
 * snake_case REST: the adapter converts the generated proto field
 * `submissionId` → `submission_id`. The value is the pending
 * submission record's id (ADR-040 D6), never a membership id. The
 * web client-facing conversion is TKT-331d's surface (not this
 * ticket's file).
 */
export interface SubmitEvidenceResponse {
  submission_id: string;
  /**
   * Bare redemption token minted at auto-release, present only on
   * the EMPTY-set automatic-release path (user ruling, TKT-331
   * parent). Omitted on the general pending_review path, whose
   * response is unchanged. The web client consumes it in the same
   * session at the link page (`?token=`).
   */
  redemption_token?: string;
}

/**
 * GET /api/v1/providers/join/evidence → 200 (TKT-293i).
 *
 * snake_case REST matching the web client's `IntakeResponse`
 * (TKT-103f): the platform-default requirement list, resolved
 * server-side in Core. The gateway forwards the Core response's
 * fields verbatim (converting the generated proto field names to
 * snake_case where the adapter already does so) and never
 * inspects, renames, or filters the requirement keys; extra
 * top-level keys are never introduced. No request body on GET,
 * no query params (no `vertical`, `industry`, or `tenant_id` —
 * the applicant names nothing).
 */
export interface GetIntakeRequirementsResponse {
  vertical: string;
  requirements: Array<{ key: string; label: string; expires: boolean }>;
  missing: string[];
  attached: boolean;
}

/**
 * POST /api/v1/invitations/:token/accept request body (TKT-331i).
 *
 * The bare redemption token travels in the path only; it is never
 * placed in the body, a header, or a log event (ADR-040 URL
 * posture). `record` is the OPAQUE registration record produced by
 * the client's enroll ceremony, base64-framed on the REST edge
 * (same framing as the auth slice) and decoded to bytes by the
 * gRPC adapter. Extra top-level body keys are transport noise,
 * ignored here, and never forwarded.
 */
export interface AcceptRedemptionRequest {
  record: string;
}

/**
 * POST /api/v1/invitations/:token/accept → 200 (TKT-331i).
 *
 * Success is the single `{accepted: true}` shape; every Core
 * refusal (unknown/used/expired/record-less) passes through the
 * service layer's generic envelope unchanged.
 */
export interface AcceptRedemptionResponse {
  accepted: boolean;
}
