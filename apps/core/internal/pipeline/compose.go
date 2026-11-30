package pipeline

import (
	"github.com/csprng/core/internal/enrich"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/ranking"
)

// composeRankCandidates is THE join this package exists for: it turns
// Stage 5's surviving candidate set plus Stage 6's per-candidate relation
// features into Stage 7's ranking input.
//
// Every field it sets is DERIVED FROM A LANDED STAGE'S OUTPUT, and each
// derivation is named below with its source. Every field it does not set
// is left at the ranking module's zero value, and the reason is stated —
// the alternative (filling a field with a plausible-looking number no
// stage produced) would be this package inventing pipeline data, which is
// exactly what an integration slice must not do.
//
// The availability input, and why the degraded case differs:
//
//   - A candidate that survived a NON-degraded Stage 5 has, by that
//     stage's contract, at least one slot overlapping the window
//     (schedule.FilterResult.Candidates). A verified matching slot IS
//     perfect availability fit, so the axis is 1.
//   - When Stage 5 degraded, it returned the candidate set UNFILTERED
//     (schedule.FilterResult.Degraded) — no slot was verified for anyone.
//     The honest input is then the zero value, which reads "no verified
//     availability", and the widened set is explained to the caller by the
//     Degraded flag and Notice carried on Result.Availability. Scoring a
//     degraded candidate as a perfect availability match would assert a
//     slot check that never happened.
func composeRankCandidates(survivors []*searchv1.Candidate, features []enrich.RelationFeatures, degraded bool) []ranking.Candidate {
	fit := availabilityFit(degraded)
	byProvider := make(map[string]enrich.RelationFeatures, len(features))
	for _, f := range features {
		if f.ProviderID == "" {
			continue
		}
		// A repeated provider id (Stage 4 can return two rows for one
		// provider) shares one feature row. Stage 6 computes features per
		// provider, so there is nothing per-row to keep apart, and
		// collapsing here is a lookup detail rather than a merge of two
		// different signals.
		byProvider[f.ProviderID] = f
	}

	out := make([]ranking.Candidate, 0, len(survivors))
	for i, c := range survivors {
		if c == nil || c.GetProviderId() == "" {
			continue
		}
		// SemanticScore and SemanticOrder are Stage 4's ordering: the
		// score it returned and this candidate's position in its result
		// set (0-based). The ranking module uses exactly this pair for its
		// Stage-4 fallback re-emit, so it must be the retrieval ordering,
		// not the availability ordering.
		rc := ranking.Candidate{
			ProviderID:    c.GetProviderId(),
			SemanticScore: c.GetScore(),
			SemanticOrder: i,
			// Relevance is the semantic match score — the retrieval
			// stage's own output for this candidate.
			Relevance: c.GetScore(),
			// AvailabilityFit: see the doc above.
			AvailabilityFit: fit,
			// HasEmbeddings is DERIVED, not assumed: a candidate can only
			// have been returned by Stage 4's ANN query over
			// provider_embeddings if an embedding row exists for it.
			HasEmbeddings: true,
		}

		if f, ok := byProvider[rc.ProviderID]; ok {
			// Affinity consumes 106d directly, which is the mapping the
			// ranking module's own Candidate doc specifies: RelationScore
			// → Affinity, HasSignal → HasAffinitySignal. The flag is what
			// keeps a neutral/no-data zero from ranking differently from a
			// real signal by accident.
			rc.Affinity = f.RelationScore
			rc.HasAffinitySignal = f.HasSignal

			// The remaining derivations are facts Stage 6 already read
			// out of the graph, restated in Stage 7's vocabulary:
			//   - HasHistory: any relation fact contributed (prior
			//     bookings, session history, preferences, org overlap).
			//   - HasReviews: a non-zero average rating can only come from
			//     at least one ATTENDED edge carrying a rating.
			//   - SafetyClear: Stage 6's FlagCount read is the safety
			//     signal, and Flagged is exactly "the consumer flagged
			//     this provider". Clear is its negation. A flagged
			//     candidate is never dropped here — Stage 6's contract is
			//     that it keeps its row and receives no affinity boost.
			rc.HasHistory = f.HasSignal
			rc.HasReviews = f.AvgRating > 0
			rc.SafetyClear = !f.Flagged

			// EST inputs, from the same graph facts. They are supplied
			// because the EST pass-through carries them into the audit
			// trail (ranking.ESTInput), and leaving them empty would make
			// that trail say "no signals" about a consumer who has some.
			// ESTPassThrough contributes zero today — it is a named stub
			// whose weighting is gated on the consumer signal spec — so
			// this changes no score; it makes the recorded inputs true.
			rc.EST = ranking.ESTInput{
				PriorRelationship: f.PriorBookings > 0,
				PreferenceMatch:   boolToFloat(len(f.PreferenceMatches) > 0),
				OrgMember:         f.OrgOverlap > 0,
				// SavedProvider is left false: no composed stage produces
				// saved-provider data (it is a client-side opt-in the
				// pipeline does not carry), and asserting it would be a
				// fabricated signal.
			}
		}

		// Deliberately left at the zero value, with the reason:
		//
		//   - TrustBase / ComplianceBase: no composed stage produces them.
		//     Their live inputs are the settlement signals (completion
		//     rate, refund history, dispute status), which reach the trust
		//     and compliance axes through ranking's own SettlementFeed
		//     seam — a stub that contributes zero until TKT-093's values
		//     land behind it. A base score invented here would be a claim
		//     about a provider's reliability that nothing measured.
		//   - Denied: the tenant policy filter is applied by
		//     ranking.TenantPolicyFilter from Request.Policy. Setting a
		//     per-candidate Denied flag here would apply the same policy
		//     twice, at two layers, from one source.
		out = append(out, rc)
	}
	return out
}

// availabilityFit is the axis value for a candidate in a Stage 5 result.
// It is 1 only when Stage 5 actually verified a matching slot; in the
// degraded case no slot was verified for anyone, so it is the zero value.
// See composeRankCandidates for the full reasoning.
func availabilityFit(degraded bool) float64 {
	if degraded {
		return 0
	}
	return 1
}

// boolToFloat maps a boolean signal onto the EST input's float field.
// It is the module's own binary encoding, not a weighting decision: the
// EST stub ignores the value, and the weighting belongs to the consumer
// signal spec.
func boolToFloat(v bool) float64 {
	if v {
		return 1
	}
	return 0
}
