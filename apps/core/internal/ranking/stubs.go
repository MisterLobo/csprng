package ranking

import (
	"context"
)

// DegradedFlag is the contracted single-valued machine-layer flag this
// stage emits whenever it cannot rank on live rubric weights — config
// unavailable (default-weights fallback) or engine error (Stage 4
// semantic-ordering fallback). Result.Flags holds exactly this one value
// when degraded and is nil otherwise: single-valued by construction.
// The human render layer is owned by TKT-106m / glossary, not here —
// this ticket emits the machine flag only (Decision log R5).
const DegradedFlag = "degraded:rubric-fallback"

// StubNeutralScore is the explicit constant scored by stubbed axes
// (diversity axis, pre-verdict). Constant across candidates, hence
// ordering-neutral: the stub holds the composition slot without moving
// any candidate. The algorithm verdict belongs to its own ADR loop
// (Decision log R4).
const StubNeutralScore = 0.0

// ESTInput is the spec-shaped EST input threaded through the R3
// pass-through stub. Field shape mirrors the consumer opt-in signals the
// future signal spec will weight (saved providers, prior relationship,
// explicit preferences, org membership); the stub proves the composition
// slot without inventing the spec's weighting.
type ESTInput struct {
	SavedProvider     bool
	PriorRelationship bool
	PreferenceMatch   float64
	OrgMember         bool
}

// ESTPassThrough is the R3 EST stub: neutral identity contribution. Every
// candidate scores 0, so the EST layer provably preserves input order
// (stable) while carrying the spec-shaped input into the audit trail.
// Full EST is gated on the consumer signal spec dependency — this stub
// must NOT grow weighting logic inline.
func ESTPassThrough(_ ESTInput) float64 {
	return 0
}

// SettlementSignals is the settlement-aware feed shape consumed by the
// trust and compliance axes (marketplace-settlement-model.md §6–§7:
// completion rate, refund history, dispute status). Values are not
// redesigned here — the R2 neutral stub pins the interface and
// contributes zero while TKT-093 values stay behind it.
type SettlementSignals struct {
	CompletionRate float64
	RefundRate     float64
	DisputeOpen    bool
}

// SettlementFeed is the defined interface the neutral stub implements
// and the future live feed will implement without changing the rubric.
type SettlementFeed interface {
	Signals(ctx context.Context, providerID string) (SettlementSignals, error)
}

// NeutralSettlementFeed is the R2 settlement-neutral stub: zero-value
// signals for every provider, never an error.
type NeutralSettlementFeed struct{}

// Signals returns the neutral (zero-contribution) settlement signals.
func (NeutralSettlementFeed) Signals(_ context.Context, _ string) (SettlementSignals, error) {
	return SettlementSignals{}, nil
}

// ApplySettlementToTrust feeds settlement signals into the trust axis.
// Neutral stub: zero contribution — the base score passes through
// untouched. The live feed lands behind this function, not around it.
func ApplySettlementToTrust(base float64, _ SettlementSignals) float64 {
	return base
}

// ApplySettlementToCompliance feeds settlement signals into the
// compliance axis. Neutral stub: zero contribution, same contract as
// the trust axis.
func ApplySettlementToCompliance(base float64, _ SettlementSignals) float64 {
	return base
}

// DiversityReRank is the R4 diversity named stub: stable identity —
// order preserved exactly. The diversification algorithm (shuffle vs
// calibrated diversity) needs its own ADR loop; this named function
// holds the fixed re-rank slot in the composition trace until the
// verdict lands. It must NOT gain reordering logic inline.
func DiversityReRank(in []RankedCandidate) []RankedCandidate {
	out := make([]RankedCandidate, len(in))
	copy(out, in)
	return out
}

// CompositionWeighting is the R4 composition-weighting named stub:
// identity over the input scores. Holds the weighting slot (and its
// name, for the ADR loop to find) without inventing the verdict.
func CompositionWeighting(scores []float64) []float64 {
	out := make([]float64, len(scores))
	copy(out, scores)
	return out
}

// Policy is the tenant policy filter input: org-level allow/deny lists
// plus white-label weighting hooks (weighting itself is a future pass;
// the lists enforce here).
type Policy struct {
	// Deny lists provider IDs excluded for this tenant.
	Deny map[string]bool
	// Allow, when non-empty, restricts results to listed provider IDs.
	Allow map[string]bool
}

// TenantPolicyFilter applies the tenant policy lists as the final
// re-ranker before final_rank: denied providers are removed, and a
// non-empty allow list restricts to its members. Order is preserved.
func TenantPolicyFilter(in []RankedCandidate, p Policy) []RankedCandidate {
	out := make([]RankedCandidate, 0, len(in))
	for _, c := range in {
		if p.Deny[c.ProviderID] {
			continue
		}
		if len(p.Allow) > 0 && !p.Allow[c.ProviderID] {
			continue
		}
		out = append(out, c)
	}
	return out
}
