// Journey domain model (TKT-049 Slice A).
//
// This file promotes the frozen draft shapes in contracts_draft.go
// (same package — reused directly, the draft file itself untouched)
// to enforced domain types: the Tenant entity with its transition
// guard, the Invitation entity with its token-free view projection,
// and the step-2 role allowlist / step-3 plan validation.
package journey

import (
	"strings"
	"time"
)

// Booking-fee closed option sets (TKT-316f R5, pinned by ADR-012f D4).
// Typed string constants make an off-set value unrepresentable at a call
// site; Valid()/Parse* are the single closed-set authority. The DB keeps
// plain TEXT columns with no CHECK — the journey service is the sole
// fail-closed validator, so these types carry meaning, not a second rule.
type FeeApplication string

const (
	FeeApplicationCommission FeeApplication = "commission"
	FeeApplicationSurcharge  FeeApplication = "surcharge"
)

func (v FeeApplication) Valid() bool {
	switch v {
	case FeeApplicationCommission, FeeApplicationSurcharge:
		return true
	default:
		return false
	}
}

func ParseFeeApplication(s string) (FeeApplication, bool) {
	v := FeeApplication(s)
	return v, v.Valid()
}

type FeeKind string

const (
	FeeKindFixed   FeeKind = "fixed"
	FeeKindPercent FeeKind = "percent"
)

func (v FeeKind) Valid() bool {
	switch v {
	case FeeKindFixed, FeeKindPercent:
		return true
	default:
		return false
	}
}

func ParseFeeKind(s string) (FeeKind, bool) {
	v := FeeKind(s)
	return v, v.Valid()
}

const (
	defaultFeeApplication = string(FeeApplicationCommission)
	defaultFeeKind        = string(FeeKindPercent)
	// ADR-012f D1/D2/F1: one int64 INTEGER MINOR-UNIT value for both modes.
	// fixed bound 999,999,999.99 -> 99999999999; percent bound 100.00%
	// -> 10000 hundredths. Zero is a real value, not an unset sentinel.
	defaultFeeValue    int64 = 0
	maxFeeValueFixed   int64 = 99999999999
	maxFeeValuePercent int64 = 10000
)

// orDefault maps a zero-value persisted cell to its TKT-316f default.
// A fresh/legacy row with no fee application/kind reads as the no-fee
// tenant. FeeValue is NOT passed here: its integer zero is a real value.
func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// Tenant is the service-level tenant entity: one public.tenants row.
// ID is the canonical identity (UUID string); Slug is the
// user-facing lookup key resolved at the boundary, never joined by.
type Tenant struct {
	ID              string
	Slug            string
	Subdomain       string
	Name            string
	SchemaName      string
	Status          TenantStatus
	Plan            string
	Industry        string
	RequirementList string
	IndustrySource  string
	Timezone        string
	Currency        string
	Website         string
	// Class is the tenant-class discriminant (TKT-316z R11): 1 =
	// tenant-as-org, 2 = tenant-market-operator; nil for a
	// legacy/out-of-lane row (the persisted column is nullable —
	// F-DISPATCH-2 forbids a DB CHECK/NOT NULL gate). Wired from
	// CreateTenantRequest.Class at create; carried to the Bun row by
	// toDBTenant and read back by fromDBTenant.
	Class *int
	// AdminEmail is the wizard founder's contact address (000036,
	// TKT-125n): validated at CreateTenant, persisted on the row, and
	// carried onto the TenantRef seam by Complete/RetryTenant as the
	// seed derivation input. It never enters ProvisionWorkflowInput
	// (TKT-008: never PII in workflow history).
	AdminEmail string
	CreatedAt  time.Time
	UpdatedAt  time.Time
	// SaaS subscription projection cells (000048, TKT-316h).
	// SubscriptionID is the Stripe Subscription anchor
	// (sub_…-class); SubscriptionStatus the mapped provider state.
	// Both are mask-only: never serialized into Detail(), never
	// logged, never read at an admission seam. Detail() projects
	// presence only.
	SubscriptionID     *string
	SubscriptionStatus *string
	// PaymentMethodID is the opaque pm_…-class payment-method anchor
	// (000049, TKT-316g). Mask-only: never serialized into Detail(),
	// never logged, never read at an admission seam. Detail() projects
	// presence only.
	PaymentMethodID *string
	// Booking-fee policy (TKT-316f, revised under ADR-012f): application
	// mode × value kind × int64 integer-minor-unit value. Carried to/from
	// the Bun row by the store adapter and projected onto TenantDetail by
	// Detail(). FeeValue is currency minor units for fixed and hundredths
	// of a percent for percent; never a string or float.
	FeeApplication string
	FeeKind        string
	FeeValue       int64
}

// CanTransition reports whether the frozen state machine
// (AllowedTransitions in contracts_draft.go) permits from → to.
func CanTransition(from, to TenantStatus) bool {
	for _, next := range AllowedTransitions[from] {
		if next == to {
			return true
		}
	}
	return false
}

// Detail projects the frozen TenantDetail wire shape.
func (t *Tenant) Detail() TenantDetail {
	return TenantDetail{
		ID:                   t.ID,
		Slug:                 t.Slug,
		Name:                 t.Name,
		Status:               t.Status,
		Plan:                 t.Plan,
		Industry:             t.Industry,
		Timezone:             t.Timezone,
		Currency:             t.Currency,
		Website:              t.Website,
		SchemaName:           t.SchemaName,
		CreatedAt:            t.CreatedAt,
		UpdatedAt:            t.UpdatedAt,
		Class:                t.Class,                                              // TKT-316z R11: read-side discriminant carrier (nil = legacy/out-of-lane)
		SubscriptionPresent:  t.SubscriptionID != nil,                              // mask-only presence; raw id never crosses
		PaymentMethodPresent: t.PaymentMethodID != nil && *t.PaymentMethodID != "", // mask-only presence; raw id never crosses
		FeeApplication:       orDefault(t.FeeApplication, defaultFeeApplication),
		FeeKind:              orDefault(t.FeeKind, defaultFeeKind),
		FeeValue:             t.FeeValue,
	}
}

// Invitation is the service-level invite entity. Token is the bearer
// credential (32-byte rand, base64url) delivered via email/SMS link
// ONLY — it never leaves this struct toward a response; use View.
type Invitation struct {
	ID             string
	TenantID       string
	Email          string
	Role           string
	Token          string
	EncryptedEmail []byte  // TKT-128 L3 AES-GCM ciphertext; nil before backfill
	EmailLookup    *string // TKT-128 HMAC blind index; nil before backfill/dual-write; pass-through only (no Transit compute in journey store)
	ExpiresAt      time.Time
	CreatedAt      time.Time
	// AcceptedAt is nil until TKT-050's accept flow consumes the token.
	AcceptedAt *time.Time
}

// InvitationStatus derives the frozen pending|accepted|expired view
// status at now.
func (inv *Invitation) InvitationStatus(now time.Time) string {
	if inv.AcceptedAt != nil {
		return "accepted"
	}
	if !now.Before(inv.ExpiresAt) {
		return "expired"
	}
	return "pending"
}

// View projects the frozen token-free InvitationView.
func (inv *Invitation) View(now time.Time) InvitationView {
	return InvitationView{
		ID:        inv.ID,
		Email:     inv.Email,
		Role:      inv.Role,
		Status:    inv.InvitationStatus(now),
		ExpiresAt: inv.ExpiresAt,
		CreatedAt: inv.CreatedAt,
	}
}

// InviteRoleAllowlist is the frozen step-2 issuable set. Everything
// else — including b1.platform_admin — is rejected with 400
// invalid_role.
var InviteRoleAllowlist = []string{"c.provider", "b2.org_admin", "b2.org_member"}

// IsIssuableInviteRole reports whether role may be issued from the
// step-2 invite endpoint.
func IsIssuableInviteRole(role string) bool {
	for _, r := range InviteRoleAllowlist {
		if r == role {
			return true
		}
	}
	return false
}

// ValidatePlan checks a step-3 plan selection. The plan persists the
// selection ONLY (no charge); the plan-key vocabulary itself is still
// product-OPEN (see TKT-049 open questions), so this validates shape
// (non-empty, bounded) rather than a frozen value set.
func ValidatePlan(plan string) error {
	if strings.TrimSpace(plan) == "" {
		return errValidationf("plan must not be empty")
	}
	if len(plan) > 64 {
		return errValidationf("plan must be at most 64 characters")
	}
	return nil
}

// ValidateEmail is a minimal shape check for invite/admin addresses
// (deliverability is the mailer's job, not the journey's).
func ValidateEmail(email string) error {
	email = strings.TrimSpace(email)
	if email == "" || len(email) > 254 || strings.Contains(email, " ") {
		return errValidationf("email is invalid")
	}
	at := strings.Index(email, "@")
	if at < 1 || at == len(email)-1 || !strings.Contains(email[at+1:], ".") {
		return errValidationf("email is invalid")
	}
	return nil
}
