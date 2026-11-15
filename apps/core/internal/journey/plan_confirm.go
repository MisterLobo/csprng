// Plan-confirm seam (TKT-316h, ADR-012a D5/D6/D8; TKT-316g —
// dispatch-corrections ruling 3, 2026-11-15: the ordinary SaaS binding
// built on the sibling ports is the authorized production replacement
// for the fail-closed production binding).
//
// The seam is the ONLY path by which a plan cell on the tenant record
// is admitted to change. The production binding at this altitude is:
//   - the ordinary SaaS confirm binding (OrdinarySaaSPlanConfirm,
//     plan_confirm_saas.go) when — and only when — the platform sibling
//     ports are constructed through the composition wiring seam
//     (TKT-316j/k, extended by TKT-316g) and wired onto
//     Service.PlanConfirm by the composition root;
//   - otherwise the fail-closed default below: every confirm refuses
//     sanity_undecidable, the tenant record is never written, and
//     TenantPlanConfirmedFailed is emitted before the response returns.
//     This remains the default whenever wiring is locked/unavailable/
//     refused (the honest backend-absent state) — fail-closed, never a
//     fabricated accepted.
//
// The full D8 matrix is exercised against a stub transport in tests.
//
// The closed verdict vocabulary maps one-to-one onto ADR-012a D8
// refusal classes. Unknown anything ⇒ refuse, never guess. The
// catalog_unreadable verdict is registry-gated (only reachable once
// the D-6/D-7 carrier exists); the production bindings never produce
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

// FailClosedPlanConfirmSeam is the fail-closed production binding kept
// as the default whenever the platform sibling ports are not wired
// (construction locked/unavailable/refused — the honest backend-absent
// state, TKT-316h branch (ii) at its dispatch): it performs no I/O and
// cannot fabricate a confirmation. When the composition root wires the
// ordinary SaaS binding (built on the sibling ports, TKT-316g
// dispatch-corrections ruling 3), THIS binding is not in effect — the
// wiring, never a handler, decides that.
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
