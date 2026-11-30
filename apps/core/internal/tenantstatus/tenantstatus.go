// Package tenantstatus is the SINGLE SOURCE OF TRUTH for the persisted
// public.tenants.status vocabulary (TKT-368b follow-up, 2026-11-21).
//
// It is a leaf package: no imports beyond the standard library (in fact it
// imports none). It exists so both `journey` and `authz` can name the same
// byte values without an import cycle — journey imports authz (see
// apps/core/internal/journey/payment.go:57 and service.go:28), so authz
// cannot import journey (documented in apps/core/internal/authz/enrollment_bun.go).
// `journey.TenantStatus` and every `journey.Status*` constant are ALIASES of
// the declarations below, so all existing journey callers compile and behave
// byte-identically. authz's mirrored literals become aliases too; the byte
// values are never duplicated again.
package tenantstatus

// TenantStatus is the persisted lifecycle status of a tenant row. Its byte
// values are bound by the tenants_status_journey_chk CHECK (TKT-368b,
// migration 000061) and are exactly the strings declared below.
type TenantStatus string

const (
	// StatusWizardInProgress marks a wizard session holding a slug
	// reservation (ADR-011 / TKT-049).
	StatusWizardInProgress TenantStatus = "wizard_in_progress"
	// StatusProvisioning marks infra creation in flight.
	StatusProvisioning TenantStatus = "provisioning"
	// StatusActive marks a fully provisioned, operational tenant.
	StatusActive TenantStatus = "active"
	// StatusProvisioningFailed marks exhausted provisioning retries.
	StatusProvisioningFailed TenantStatus = "provisioning_failed"
	// StatusSuspended marks a paused tenant (terminal / admin-owned).
	StatusSuspended TenantStatus = "suspended"
	// StatusDeleted marks a soft-deleted tenant (terminal / purge-owned).
	StatusDeleted TenantStatus = "deleted"
	// StatusAbandoned marks a reaped wizard reservation (terminal).
	StatusAbandoned TenantStatus = "abandoned"

	// The five lifecycle values added by TKT-368b / ADR-011a / ADR-049a.
	StatusPending        TenantStatus = "pending"
	StatusPendingAccept  TenantStatus = "pending_accept"
	StatusWaitForPayment TenantStatus = "waiting_for_payment"
	StatusPastDue        TenantStatus = "past_due"
	StatusPaymentFailed  TenantStatus = "payment_failed"
)
