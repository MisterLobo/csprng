package policy

import (
	"errors"

	"github.com/google/uuid"
)

// PredicateClause is the read-path predicate as a stated contract
// (TKT-103g AC8): only a verified, unexpired membership row satisfies it.
// Discovery (TKT-051) and payout (TKT-093) own their implementations; this
// string is what they must honor, quoted into both tickets.
//
// The target is the tenant-scoped membership row (tenant_{tid}.memberships):
// the tenant scope is carried by the relation's SCHEMA, so the clause is a
// single-row read by primary key with no join and no bound argument. It is
// valid only inside a TenantHandle (see below); a handle whose tenancy is
// not the caller's is refused, not read.
//
// The clause reads the ruled persistence shape (verification_status,
// verification_expires_at on the tenant-scoped membership row).
const PredicateClause = "verification_status = 'verified'" +
	" AND (verification_expires_at IS NULL OR verification_expires_at > now())"

// ErrMisScopedHandle is a read attempted through a handle whose tenancy is
// not the caller's. Fail-closed. (No non-handle caller may reference
// PredicateClause — see RequireTenantHandle.)
var ErrMisScopedHandle = errors.New("policy: tenant handle does not match the caller's tenancy")

// TenantHandle is the tenant handle a read path must hold before the
// clause is evaluated. The schema boundary alone is a naming convention,
// not a privilege boundary, so the handle carries the binding.
type TenantHandle struct {
	TenantID uuid.UUID
}

// RequireTenantHandle refuses a handle whose tenancy is not the caller's.
// Read paths hold a handle BEFORE the clause is evaluated.
func RequireTenantHandle(handle TenantHandle, callerTenantID uuid.UUID) error {
	if handle.TenantID != callerTenantID {
		return ErrMisScopedHandle
	}
	return nil
}

// FilterByVerification is the ADOPTED BIND-NOW seam for ranking Layer 4
// (architect lane 2026-10-13, verdict BIND-NOW): the predicate above,
// expressed as a pure filter the ranking lane can call without changing
// ranking behavior today.
//
// Neutral default: a nil isVerified predicate returns items UNCHANGED
// (order and membership preserved) — additive, no behavior change either
// way. A non-nil predicate keeps only items verified in tenantID.
func FilterByVerification[T any](items []T, tenantID uuid.UUID, isVerified func(T, uuid.UUID) bool) []T {
	if isVerified == nil {
		return items
	}
	out := make([]T, 0, len(items))
	for _, it := range items {
		if isVerified(it, tenantID) {
			out = append(out, it)
		}
	}
	return out
}
