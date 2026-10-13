package policy

import "github.com/google/uuid"

// PredicateClause is the read-path predicate as a stated contract, tenant
// scope in the same clause (TKT-103a AC6): only a verified, unexpired
// membership row in the READING tenancy satisfies it. Discovery (TKT-051)
// and payout (TKT-093) own their implementations; this string is what they
// must honor, quoted into both tickets.
//
// The clause reads the ruled persistence shape (verification_status,
// verification_expires_at on public.memberships, tenant_id equality under
// the tenant_isolation_memberships predicate) — a single-row read, no join.
const PredicateClause = "verification_state = 'verified'" +
	" AND (verification_expires_at IS NULL OR verification_expires_at > now())" +
	" AND tenant_id = $1"

// PredicateForTenant binds the contract clause to one tenancy.
func PredicateForTenant(tenantID uuid.UUID) (clause string, args []any) {
	return PredicateClause, []any{tenantID}
}

// FilterByVerification is the ADOPTED BIND-NOW seam for ranking Layer 4
// (architect lane 2026-10-13, verdict BIND-NOW): the predicate above,
// expressed as a pure filter the ranking lane can call without changing
// ranking behavior today.
//
// Binding points, named now so TKT-106f/106g cannot entrench list-only
// semantics silently (ranking files UNTOUCHED by this slice — that lane
// owns them):
//   - ranking/stubs.go Policy gains RequireVerification bool (default
//     false) plus Verified func(providerID string, tenantID uuid.UUID)
//     bool;
//   - ranking/stubs.go TenantPolicyFilter consults Verified when
//     RequireVerification is set, after the Deny/Allow lists;
//   - ranking audit dims gain a verification dimension answering "what did
//     this tenant require" (the TKT-103:56 boolean rejection).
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
