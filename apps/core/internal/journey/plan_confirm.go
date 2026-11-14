// Plan-confirm seam (TKT-316h, ADR-012a D5/D6/D8, ADR-047 D-Ext-Sub
// branch (ii) at this dispatch).
//
// The seam is the ONLY path by which a plan cell on the tenant record
// is admitted to change. At HEAD the attach/swap mechanics do not
// exist (branch (ii) declaration, TKT-316h decision log 2026-11-15):
// the production binding is FailClosedPlanConfirmSeam, every confirm
// refuses sanity_undecidable, the tenant record is never written, and
// TenantPlanConfirmedFailed is emitted before the response returns.
// The full D8 matrix is exercised against a stub transport in tests.
//
// The closed verdict vocabulary maps one-to-one onto ADR-012a D8
// refusal classes. Unknown anything ⇒ refuse, never guess. The
// catalog_unreadable verdict is registry-gated (only reachable once
// the D-6/D-7 carrier exists); the production binding never produces
// it — the stub can.
package journey

import (
	"context"
	"strings"
)

// PlanConfirmVerdict is the closed verdict vocabulary of the confirm
// seam. No other value is legal; no caller may treat an unknown value
// as accepted.
type PlanConfirmVerdict string

const (
	PlanConfirmAccepted                 PlanConfirmVerdict = "accepted"
	PlanConfirmRefusedMetadataAbsent    PlanConfirmVerdict = "refused_metadata_absent"
	PlanConfirmRefusedMetadataMismatch  PlanConfirmVerdict = "refused_metadata_mismatch"
	PlanConfirmRefusedSanityUndecidable PlanConfirmVerdict = "refused_sanity_undecidable"
	PlanConfirmRefusedCatalogUnreadable PlanConfirmVerdict = "refused_catalog_unreadable"
)

// refusalClass maps a verdict onto its ADR-012a D8 refusal class.
// "" for the accepted verdict.
func refusalClass(v PlanConfirmVerdict) string {
	switch v {
	case PlanConfirmRefusedMetadataAbsent:
		return "metadata_absent"
	case PlanConfirmRefusedMetadataMismatch:
		return "metadata_mismatch"
	case PlanConfirmRefusedSanityUndecidable:
		return "sanity_undecidable"
	case PlanConfirmRefusedCatalogUnreadable:
		return "catalog_unreadable"
	default:
		return ""
	}
}

// PlanConfirmSeam is the port the confirm seam cuts against. The
// attach/swap mechanics (ADR-047 D4's subscription port) enter only by
// the pre-declared D-Ext-Sub branch — never mid-flight.
type PlanConfirmSeam interface {
	// ConfirmPlan asks the seam to confirm the attach/swap for this
	// confirm. tenantID is the canonical public.tenants id; planKey is
	// the opaque requested plan cell. Implementations MUST return one
	// of the closed verdicts and MUST refuse, never guess, on any
	// undecidable state. The call is expected to carry a caller-minted
	// idempotency token verbatim into the attach/swap call once the
	// sibling lands; at this altitude there is nothing to carry it to.
	ConfirmPlan(ctx context.Context, tenantID, planKey string) PlanConfirmVerdict
}

// FailClosedPlanConfirmSeam is the production binding at this altitude
// (D-Ext-Sub branch (ii), declared in the TKT-316h decision log
// 2026-11-15): no Subscription exists anywhere in this lane, every
// confirm is undecidable, every confirm refuses. It performs no I/O
// and cannot fabricate a confirmation.
type FailClosedPlanConfirmSeam struct{}

// ConfirmPlan always returns PlanConfirmRefusedSanityUndecidable.
func (FailClosedPlanConfirmSeam) ConfirmPlan(_ context.Context, _, _ string) PlanConfirmVerdict {
	return PlanConfirmRefusedSanityUndecidable
}

// planKeyForAudit renders the plan_key cell for the mask-only audit
// tuple: the requested opaque cell verbatim, or "unresolved" when it
// is empty (never fabricated, never guessed).
func planKeyForAudit(plan string) string {
	trimmed := strings.TrimSpace(plan)
	if trimmed == "" {
		return "unresolved"
	}
	return trimmed
}
