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

import (
	"time"

	"github.com/csprng/core/internal/tenantstatus"
)

// ---------------------------------------------------------------------------
// Slug + status vocabulary
// ---------------------------------------------------------------------------

// MaxSlugLength is the frozen slug cap: DNS labels are at most 63 octets
// (RFC 1035). ADR-011 says ≤63; the CLI's 1–64 is superseded by this file.
const MaxSlugLength = 63

// SlugPattern is the frozen slug shape for documentation/reference.
// Enforcement lives in Go validators + the SQL CHECK (impl slices).
const SlugPattern = `^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$`

// TenantStatus is the wire value of the tenants.status column. It is an
// alias of the leaf package's type so journey and authz share ONE byte
// vocabulary without an import cycle (TKT-368b follow-up, 2026-11-21):
// journey imports authz (payment.go:57, service.go:28), so authz cannot
// import journey back. The declaration and the persisted bytes live in
// apps/core/internal/tenantstatus; nothing is duplicated here.
type TenantStatus = tenantstatus.TenantStatus

// Every Status* constant below is an alias of the leaf constant with the
// same name and the same byte value. Existing journey.Status* references
// across the repo therefore compile and behave byte-identically. The
// lifecycle commentary is retained here verbatim: several contract tests
// read this file as the documentation carrier, and none of it is a second
// byte definition.
const (
	// StatusWizardInProgress marks a wizard session holding a slug
	// reservation. No infra artifacts exist yet. Expires after the
	// reservation TTL (default 24h) via the cleanup job.
	StatusWizardInProgress = tenantstatus.StatusWizardInProgress
	// StatusProvisioning marks infra creation in flight (Temporal
	// namespace, Postgres schema, OpenBao path, Valkey prefix).
	StatusProvisioning = tenantstatus.StatusProvisioning
	// StatusActive marks a fully provisioned, operational tenant.
	StatusActive = tenantstatus.StatusActive
	// StatusProvisioningFailed marks exhausted retries; re-enter
	// provisioning via POST /v1/tenants/{slug}/retry.
	StatusProvisioningFailed = tenantstatus.StatusProvisioningFailed
	// StatusSuspended marks a paused tenant (non-payment, TOS).
	// Transitions active ↔ suspended are admin ops (out of TKT-049 scope).
	StatusSuspended = tenantstatus.StatusSuspended
	// StatusDeleted marks a soft-deleted tenant (retention before purge).
	// Out of TKT-049 scope; listed so the status CHECK covers it.
	StatusDeleted = tenantstatus.StatusDeleted
	// StatusAbandoned marks a wizard_in_progress row reaped by the
	// cleanup job after the reservation TTL. Terminal; keeps the audit
	// trail (extends ADR-011's diagram, which names no terminal state
	// for abandoned wizards — see TKT-049 Decision log).
	StatusAbandoned = tenantstatus.StatusAbandoned

	// The five lifecycle values added by TKT-368b. All are persisted
	// tenants.status values and all are bound by tenants_status_journey_chk
	// (000061 pair). Persisted bytes are byte-equal to the leaf constants.
	//
	// StatusPending is the out-of-band (B1/sales-led) mint or the in-app
	// onboarding row open — one and the same row, never a second (ADR-011a D11).
	StatusPending = tenantstatus.StatusPending
	// StatusPendingAccept is entered from provisioning only (ADR-011a D11).
	StatusPendingAccept = tenantstatus.StatusPendingAccept
	// StatusWaitForPayment is the payment gate; it carries NO grace timer
	// (ADR-011a D11 in-flight correction).
	StatusWaitForPayment = tenantstatus.StatusWaitForPayment
	// StatusPastDue is the no-attempt entry (ADR-049a D9/D13): NO payment attempt was made.
	// Dunning exhaustion is NOT this state — it is payment_failed → past_due (ADR-049a D2-R2 row 12).
	StatusPastDue = tenantstatus.StatusPastDue
	// StatusPaymentFailed is the attempt-failed state (ADR-049a D8): an
	// ATTEMPT was made and failed within the due date. Provider failure
	// reasons are corroborating telemetry only, never suffixed state tokens
	// (ADR-047 D4). ADR-049a D2-R2 rows 9/11/12 own its edges.
	StatusPaymentFailed = tenantstatus.StatusPaymentFailed
)

// AllowedTransitions is the widened state machine (TKT-368b; documentation
// value — enforcement is a SQL CHECK + fail-closed handler guards). The map
// is the union of:
//   - the nine HEAD edges (ADR-011 / TKT-049), preserved verbatim;
//   - the ADR-011a D3/D11 extensions (pending/pending_accept/waiting_for_payment/
//     past_due, plus the broader active/suspended post-onboarding legs);
//   - ADR-049a D2-R2's three payment_failed edges and row 14
//     past_due → wizard_in_progress.
//
// Every new edge fires only from its named source with a DECIDED precondition
// fact; undecidable/unreadable ⇒ refuse, remain in the current state + one
// refusal audit row (ADR-049 D5/D9). See GuardTransition and the D9 emit site.
//
// The superseded direct waiting_for_payment → active edge stays ABSENT:
// exit (a) re-points at phase-2 wizard_in_progress (ADR-011a D11).
var AllowedTransitions = map[TenantStatus][]TenantStatus{
	// HEAD edge, reused.
	StatusWizardInProgress: {StatusProvisioning, StatusAbandoned, StatusActive},
	// HEAD edges, reused. provisioning → pending_accept is the ONLY source
	// edge into pending_accept (ADR-011a D11); provisioning → active is HEAD.
	StatusProvisioning: {StatusActive, StatusProvisioningFailed, StatusPendingAccept},
	// HEAD edge, reused.
	StatusProvisioningFailed: {StatusProvisioning},
	// ADR-011a D11: the mint / step-1 wizard dispatch only; one definition.
	StatusPending: {StatusWizardInProgress},
	// ADR-011a D11: the accept fact only — no confirmation-state token is minted.
	StatusPendingAccept: {StatusWaitForPayment},
	// ADR-011a D11 rows 8/10 + ADR-049a D2-R2 rows 8/9/10: paid → wizard
	// (phase 2); attempt failed → payment_failed; NO attempt → past_due.
	// Dunning exhaustion is NOT an exit from here (ADR-049a D9/D13).
	StatusWaitForPayment: {StatusWizardInProgress, StatusPaymentFailed, StatusPastDue},
	// ADR-049a D2-R2 rows 11/12: payment captured after a failed attempt →
	// wizard (phase 2, decided confirm fact only); attempts exhausted
	// (final-class failure, next_payment_attempt == null) → past_due.
	StatusPaymentFailed: {StatusWizardInProgress, StatusPastDue},
	// ADR-011a D2: confirm-seam failure surface only; undecidable ⇒ refuse.
	StatusActive: {StatusSuspended, StatusDeleted, StatusPastDue},
	// ADR-049a D2-R2 rows 13/14: T+30 sweep only → suspended; first invoice
	// PAID (decided confirm fact) → wizard_in_progress (recovery leg).
	// past_due → active is the broader post-onboarding ADR-011a D5 leg;
	// ADR-049a is onboarding-scoped and leaves it to ADR-011a.
	StatusPastDue: {StatusActive, StatusSuspended, StatusWizardInProgress},
	// ADR-011a D5: HEAD edge reused with STRENGTHENED PRECONDITIONS — payment confirmation PLUS idempotent re-provision (namespace/schema/mount/prefix);
	// slug and tenant id never change; no re-invite; no fresh wizard. This is a
	// comment obligation, not a redefinition of the edge.
	StatusSuspended: {StatusActive, StatusDeleted},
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
	// Booking-fee policy (TKT-316f, revised under ADR-012f): persisted
	// tenant configuration. fee_value is an int64 INTEGER-MINOR-UNIT value
	// for BOTH modes (fixed = currency minor units, percent = hundredths),
	// never a string or float. Legacy rows read back as commission /
	// percent / 0. The application/kind strings are the closed sets of D4.
	FeeApplication string `json:"fee_application"`
	FeeKind        string `json:"fee_kind"`
	FeeValue       int64  `json:"fee_value"`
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

// UpdateCustomerDetailsResponse is update-customer-details → 200 (ack
// only). The retrieved billing name/email are PII and are never echoed.
type UpdateCustomerDetailsResponse struct {
	Updated bool `json:"updated"`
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
	// Booking-fee policy (TKT-316f, revised under ADR-012f). nil = absent
	// (partial patch leaves the persisted value untouched). A present but
	// empty application/kind is a validation failure, not "unset".
	// FeeValue is a *int64 with explicit presence: absent ⇒ unchanged,
	// present 0 ⇒ set to zero (ADR-012f F1). Never a string or float.
	FeeApplication *string `json:"fee_application,omitempty"`
	FeeKind        *string `json:"fee_kind,omitempty"`
	FeeValue       *int64  `json:"fee_value,omitempty"`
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
