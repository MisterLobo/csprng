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

// FeeConfig is the persisted booking-fee policy carried by public.tenants.
// It is embedded into the canonical Bun model with `bun:"embed:fee_"`, so the
// subfield names deliberately carry NO fee_ prefix: Application/Kind/Value
// become the byte-identical columns fee_application / fee_kind / fee_value
// (Bun v1.2.18 schema/table.go:196-214, table_test.go:98-112). The wire and
// generated DDL are unchanged; this is a Go-model-only refactor.
//
// The typed carriers satisfy ADR-012f D4 at the Go/Bun layer. No DB defaults
// or NOT NULL: the service supplies commission/percent/zero; nullzero maps a
// zero int64 to SQL NULL on write and NULL back to zero on read.
type FeeConfig struct {
	Application FeeApplication `bun:",type:text"`
	Kind        FeeKind        `bun:",type:text"`
	Value       int64          `bun:",nullzero,type:bigint"`
}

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
