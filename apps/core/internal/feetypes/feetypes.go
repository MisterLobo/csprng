// Package feetypes is the SINGLE SOURCE OF TRUTH for the two closed
// booking-fee option sets (TKT-316f, ADR-012f D4 — docs/adr/ADR-012f-...:96:
// typed string constants `FeeApplication` / `FeeKind` with `Valid()` and a
// parser). It is a leaf package: no imports beyond the standard library (in
// fact it imports none).
//
// It follows the internal/tenantstatus precedent: `models` cannot import
// `journey` (journey imports models, see store_bun_adapter.go), so the typed
// carriers must live below both. `journey.FeeApplication` / `FeeKind` and
// every journey fee constant are ALIASES of the declarations below, so all
// existing journey callers compile and behave byte-identically. The canonical
// Bun model (models.Tenant in public.go) uses these types directly, so there
// is no second declaration that can drift.
package feetypes

// FeeApplication is the closed {commission,surcharge} option set: commission
// deducts from the tenant payout, surcharge is added to the booker's charge.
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

// FeeKind is the closed {fixed,percent} option set. `fee_kind` discriminates
// interpretation only: fixed carries currency minor units, percent carries
// hundredths of a percent (ADR-012f D1/D3).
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
