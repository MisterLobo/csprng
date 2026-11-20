// Package journey holds DRAFT API contract types for TKT-049 step 1.
//
// DESIGN-ONLY SLICE: this file freezes request/response shapes, status
// codes, and state-transition vocabulary consistent with ADR-011 §5. It
// contains NO handlers, NO migrations, and NO business logic. The
// implementation slices (TKT-049 plan steps 2–3) will consume these
// shapes when wiring routes in internal/server.
//
// Canonical identity rule (per TKT-052 Decision log 2026-09-08):
// public.tenants.id (UUID) is the canonical tenant identity. The {slug}
// URL segment is a user-facing lookup key resolved server-side to the id;
// every FK (memberships.tenant_id, invitations.tenant_id) is by UUID.
//
// Slug rule frozen here: 1–63 chars, start with a lowercase letter, end
// alphanumeric, interior lowercase alphanumeric + hyphens:
//
//	^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$
//
// This tightens the current provision-slug ValidateSlug (1–64, may start
// with a digit). The 63-char cap is the DNS label limit (RFC 1035); the
// CLI's 64 is a bug. Implementation slices must align ValidateSlug, the
// 000002 CHECK constraint, and UI validation to this pattern.
package journey

import "time"

// ---------------------------------------------------------------------------
// Slug + status vocabulary
// ---------------------------------------------------------------------------

// MaxSlugLength is the frozen slug cap: DNS labels are at most 63 octets
// (RFC 1035). ADR-011 says ≤63; the CLI's 1–64 is superseded by this file.
const MaxSlugLength = 63

// SlugPattern is the frozen slug shape for documentation/reference.
// Enforcement lives in Go validators + the SQL CHECK (impl slices).
const SlugPattern = `^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$`

// TenantStatus is the wire value of the tenants.status column.
type TenantStatus string

const (
	// StatusWizardInProgress marks a wizard session holding a slug
	// reservation. No infra artifacts exist yet. Expires after the
	// reservation TTL (default 24h) via the cleanup job.
	StatusWizardInProgress TenantStatus = "wizard_in_progress"
	// StatusProvisioning marks infra creation in flight (Temporal
	// namespace, Postgres schema, OpenBao path, Valkey prefix).
	StatusProvisioning TenantStatus = "provisioning"
	// StatusActive marks a fully provisioned, operational tenant.
	StatusActive TenantStatus = "active"
	// StatusProvisioningFailed marks exhausted retries; re-enter
	// provisioning via POST /v1/tenants/{slug}/retry.
	StatusProvisioningFailed TenantStatus = "provisioning_failed"
	// StatusSuspended marks a paused tenant (non-payment, TOS).
	// Transitions active ↔ suspended are admin ops (out of TKT-049 scope).
	StatusSuspended TenantStatus = "suspended"
	// StatusDeleted marks a soft-deleted tenant (retention before purge).
	// Out of TKT-049 scope; listed so the status CHECK covers it.
	StatusDeleted TenantStatus = "deleted"
	// StatusAbandoned marks a wizard_in_progress row reaped by the
	// cleanup job after the reservation TTL. Terminal; keeps the audit
	// trail (extends ADR-011's diagram, which names no terminal state
	// for abandoned wizards — see TKT-049 Decision log).
	StatusAbandoned TenantStatus = "abandoned"
)

// AllowedTransitions is the frozen state machine (documentation value;
// enforcement is a SQL CHECK + handler guards in the impl slices).
var AllowedTransitions = map[TenantStatus][]TenantStatus{
	StatusWizardInProgress:   {StatusProvisioning, StatusAbandoned},
	StatusProvisioning:       {StatusActive, StatusProvisioningFailed},
	StatusProvisioningFailed: {StatusProvisioning},
	StatusActive:             {StatusSuspended, StatusDeleted},
	StatusSuspended:          {StatusActive, StatusDeleted},
}

// ---------------------------------------------------------------------------
// Error envelope (all endpoints, all 4xx/5xx)
// ---------------------------------------------------------------------------

// ErrorEnvelope is the frozen error body. Code is a stable
// machine-readable string (e.g. "slug_taken", "slug_locked",
// "invalid_transition", "idempotency_replay" is NOT an error —
// replays return the original success body with 200).
type ErrorEnvelope struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

// ---------------------------------------------------------------------------
// Slug availability + reservation
// ---------------------------------------------------------------------------

// SlugAvailabilityResponse is GET /v1/slugs/{slug}/available → 200.
// 400 + ErrorEnvelope{Code:"invalid_slug"} when the slug fails SlugPattern.
// Reservation TTL default 24h (configurable); the reservation is the
// tenants row in wizard_in_progress holding the unique slug.
type SlugAvailabilityResponse struct {
	Slug           string     `json:"slug"`
	Available      bool       `json:"available"`
	ReservedUntil  *time.Time `json:"reserved_until,omitempty"`
	ReservationTTL string     `json:"reservation_ttl"` // e.g. "24h"
}

// ---------------------------------------------------------------------------
// Tenant wizard session
// ---------------------------------------------------------------------------

// CreateTenantRequest is POST /v1/tenants → 201 (first time) or 200
// replaying the original body when Idempotency-Key repeats. Auth: real
// OPAQUE-first session (TKT-045); the creator becomes Org Admin via the
// TKT-052 seed hook (SeedOrgAdmin by tenants.id UUID, never by slug).
type CreateTenantRequest struct {
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	AdminEmail string `json:"admin_email"`
	Industry   string `json:"industry,omitempty"`
	Timezone   string `json:"timezone,omitempty"`
	Currency   string `json:"currency,omitempty"`
	Website    string `json:"website,omitempty"`
	// Class is the tenant-class discriminant (TKT-316z R11): 1 =
	// tenant-as-org, 2 = tenant-market-operator; 0 = unset
	// (legacy/out-of-lane row). The lane-scoped admit at create
	// admits {1,2}; a 0 leaves the persisted column NULL.
	Class int `json:"class,omitempty"`
}

// CreateTenantResponse is POST /v1/tenants → 201.
type CreateTenantResponse struct {
	ID     string       `json:"id"` // tenants.id UUID (canonical identity)
	Slug   string       `json:"slug"`
	Name   string       `json:"name"`
	Status TenantStatus `json:"status"` // always wizard_in_progress here
}

// TenantDetail is GET /v1/tenants/{slug} → 200. Lookup by slug,
// resolved server-side to tenants.id. 404 + {"code":"tenant_not_found"}.
type TenantDetail struct {
	ID         string       `json:"id"`
	Slug       string       `json:"slug"`
	Name       string       `json:"name"`
	Status     TenantStatus `json:"status"`
	Plan       string       `json:"plan"`
	Industry   string       `json:"industry,omitempty"`
	Timezone   string       `json:"timezone,omitempty"`
	Currency   string       `json:"currency,omitempty"`
	Website    string       `json:"website,omitempty"`
	SchemaName string       `json:"schema_name"`
	CreatedAt  time.Time    `json:"created_at"`
	UpdatedAt  time.Time    `json:"updated_at"`
	// Class is the tenant-class discriminant (TKT-316z R11): 1 =
	// tenant-as-org, 2 = tenant-market-operator; nil for a
	// legacy/out-of-lane row (persisted NULL → 0 on the wire). Read-side
	// carrier so GetTenant can project the discriminant onto the outer
	// response without any join.
	Class *int `json:"class,omitempty"`
	// SubscriptionPresent projects the SaaS Subscription anchor as
	// mask-only presence (TKT-316h). The raw id and the status cell
	// never enter the wire shape.
	SubscriptionPresent bool `json:"subscription_present"`
	// PaymentMethodPresent projects the payment-method anchor as
	// mask-only presence (TKT-316g, 000049). The raw id and any card
	// material never enter the wire shape.
	PaymentMethodPresent bool `json:"payment_method_present"`
}

// PaymentSetupIntentResponse is create-payment-setup-intent → 200.
// The client secret is the one secret-class value on the wire — the
// handler returns it; nothing upstream logs, stores or audits it.
type PaymentSetupIntentResponse struct {
	ClientSecret string `json:"client_secret"`
}

// SavePaymentMethodResponse is save-payment-method → 200 (ack only;
// the pm id is never echoed anywhere).
type SavePaymentMethodResponse struct {
	Saved bool `json:"saved"`
}

// PatchTenantRequest is PATCH /v1/tenants/{slug} → 200.
// Subdomain lock rule: once status != wizard_in_progress, slug is
// immutable — a slug change attempt returns 409 + {"code":"slug_locked"}.
// Plan records the step-3 selection only (no Kill Bill charge in scope).
type PatchTenantRequest struct {
	Name     *string `json:"name,omitempty"`
	Industry *string `json:"industry,omitempty"`
	Timezone *string `json:"timezone,omitempty"`
	Currency *string `json:"currency,omitempty"`
	Website  *string `json:"website,omitempty"`
	Plan     *string `json:"plan,omitempty"` // Free|Pro|Enterprise selection
}

// ---------------------------------------------------------------------------
// Provisioning status + completion + retry
// ---------------------------------------------------------------------------

// ProvisioningStep is one infra artifact's progress line on the T4 page.
type ProvisioningStep struct {
	Name   string `json:"name"`   // temporal_namespace|postgres_schema|openbao_path|valkey_prefix|tenant_row
	Status string `json:"status"` // pending|in_progress|done|failed
	Error  string `json:"error,omitempty"`
}

// TenantStatusResponse is GET /v1/tenants/{slug}/status → 200.
// Polled by the T4 "Complete" page; surfaces retry affordance when
// status == provisioning_failed.
type TenantStatusResponse struct {
	ID     string             `json:"id"`
	Slug   string             `json:"slug"`
	Status TenantStatus       `json:"status"`
	Steps  []ProvisioningStep `json:"steps,omitempty"`
	// Class is the tenant-class discriminant (TKT-316z R11): 1 =
	// tenant-as-org, 2 = tenant-market-operator; nil for a
	// legacy/out-of-lane row (persisted NULL → 0 on the wire). Read-side
	// carrier so GetStatus can project the discriminant onto the outer
	// response without any join.
	Class *int `json:"class,omitempty"`
}

// CompleteTenantRequest is POST /v1/tenants/{slug}/complete → 202.
// The ONLY transition wizard_in_progress → provisioning. Idempotent:
// repeat calls while provisioning return 202 with current status;
// calls when already active return 200 with the active detail;
// calls from provisioning_failed return 409 + {"code":"use_retry"}.
type CompleteTenantRequest struct {
	// No body fields in v1; Idempotency-Key header carries dedup.
}

// CompleteTenantResponse is POST /v1/tenants/{slug}/complete → 202.
type CompleteTenantResponse struct {
	ID     string       `json:"id"`
	Slug   string       `json:"slug"`
	Status TenantStatus `json:"status"` // provisioning (or active on no-op)
}

// RetryTenantResponse is POST /v1/tenants/{slug}/retry → 202.
// Valid ONLY from provisioning_failed (→ provisioning). Any other
// state returns 409 + {"code":"invalid_transition"}. Each retry
// re-runs the Temporal workflow; activities retry with exponential
// backoff, max 3 per activity (ADR-011 §6).
type RetryTenantResponse struct {
	ID     string       `json:"id"`
	Slug   string       `json:"slug"`
	Status TenantStatus `json:"status"` // provisioning
}

// ---------------------------------------------------------------------------
// Team invites (wizard step 2; accept flow owned by TKT-050)
// ---------------------------------------------------------------------------

// InviteRole is restricted at step 2 to Provider/Admin per the TKT-044
// mockup; the wire type reuses the RBAC matrix (c.provider,
// b2.org_admin, b2.org_member). b1.platform_admin is NEVER issuable here.
type InviteRole = string

// CreateInvitationRequest is POST /v1/tenants/{slug}/invitations → 201
// (or 200 replay on Idempotency-Key). The token is delivered via
// email/SMS link and is NEVER returned in the response body.
type CreateInvitationRequest struct {
	Email string     `json:"email"`
	Role  InviteRole `json:"role"`
}

// InvitationView is the safe listing shape (no token).
type InvitationView struct {
	ID        string     `json:"id"`
	Email     string     `json:"email"`
	Role      InviteRole `json:"role"`
	Status    string     `json:"status"` // pending|accepted|expired
	ExpiresAt time.Time  `json:"expires_at"`
	CreatedAt time.Time  `json:"created_at"`
}

// CreateInvitationResponse is POST /v1/tenants/{slug}/invitations → 201.
type CreateInvitationResponse struct {
	Invitation InvitationView `json:"invitation"`
}

// ListInvitationsResponse is GET /v1/tenants/{slug}/invitations → 200.
type ListInvitationsResponse struct {
	Invitations []InvitationView `json:"invitations"`
}
