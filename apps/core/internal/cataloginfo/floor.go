// Package cataloginfo — TKT-316n Stage C-1a: the D3 floor artefact
// (ADR-041f D3 "floor artefact" / posture pinned; values ratified by the
// user 2026-11-17 in-session, M-ProductRows RATIFIED row in TKT-316n's
// decision log; the product packet filed 2026-11-17 is the source).
//
// The floor artefact is deliberately NOT a table, NOT a config file, NOT
// embedded yaml/json, NOT an env var: it is compiled Go constants. The
// user ratified that shape (2026-11-17 in-session, atom (2) option (a):
// 'the floor artifact lands as Go constants with a package seam —
// apps/core/internal/cataloginfo/floor.go ... pinning free=0 ·
// consumer-basic=500 · consumer-pro=1500 · consumer-premium=3000 ·
// provider-basic=500 · provider-pro=1500 · provider-premium=3000 ·
// guardian-solo=800 · guardian-family=1500 · org-starter=4900 ·
// org-team=9900 · org-scale=19900 (USD minor units, month+year cadences,
// annual = 10× integer rule, USD-only, the refused floor token ...)'). The
// reasoning, recorded by the same ruling: twelve constants, no audit
// benefit to a table, a new migration surface for zero value, an env
// file is fragile and untraceable, and a file-parsing seam would admit
// parse errors on a money path at boot. Changing any number here requires
// a user act + a one-line packet amendment row in TKT-316n BEFORE this
// file is re-cut — never a lane edit.
//
// What this artefact is
//   - the closed set of twelve ruled rung keys and their monthly floor
//     amounts, in USD minor units (integer cents, ISO 4217 alpha-3 USD —
//     the only currency at launch; a future currency needs its own pinned
//     floor row by product-packet amendment);
//   - the binding minimum for the Save floor check (D3) only: floors are
//     minimums, they price nothing, they bind no tenant, and the market
//     template seed stays value-free (ADR-041f value-free law binds the
//     public carrier absolutely);
//   - custom tiers are floor-free BY ABSENCE: a rung key absent from the
//     closed map has no floor — never a refused floor token (the packet
//     REFUSED that token; silence = refused; absence is the mechanism).
//
// What this artefact is NOT
//   - not a public carrier, not a model, not a migration surface; the
//     value-free law is untouched by this file (amounts here are the floor
//     ruling itself — the law binds template/manifest/outbox cells, never
//     this compiled seam);
//   - not a cadence table: both admitted cadences (month + year) ride the
//     same integers with annual = exactly AnnualMultiplier × monthly
//     (pinned integer rule, 2026-11-17 packet; at-most-16.7% annual
//     discount posture; no rule table);
//   - not a presence/sellability/floor oracle for the market template
//     (M-PresenceSemantics ruling 2026-11-17: the presence cell is a
//     constant-false signal on the template forever and this file never
//     reads it, never names it, never carries it).
//
// Fail-closed construction: the closed map is a package-level map
// literal built once at init; duplicates are impossible by construction.
// The init still re-derives the invariants (exact-key set, monthly
// monotonicity per ladder, annual = multiplier × monthly) and PANICS on
// any violation — a floor artefact that cannot prove its own invariants
// must never reach a Save decision silently.
package cataloginfo

import (
	"fmt"
	"regexp"
)

// IntervalMonth / IntervalYear are the closed admitted cadence set
// (2026-11-17 packet: `interval ∈ {month, year}`, interval_count=1).
// Everything else — including the Free rung's `cadence_none` seam literal —
// is refused at the Save's shape check; neither token is minted here as a
// mintable cadence for FloorMinorUnits purposes beyond this closed pair.
const (
	IntervalMonth = "month"
	IntervalYear  = "year"
)

// CurrencyUSD is the only admitted currency at launch (2026-11-17 packet:
// USD (ISO 4217) only; minor-unit exponents differ across ISO 4217 — JPY
// 0, BHD 3 — so no non-USD floor row exists or will be minted without a
// product-packet amendment). Byte-exact: "usd" is not "USD".
const CurrencyUSD = "USD"

// AnnualMultiplier is the pinned integer rule: the annual floor is
// EXACTLY this multiple of the monthly floor (2026-11-17 packet: "annual
// floor = exactly 10 × monthly, uniformly (pinned integer; at-most-16.7%
// annual discount posture; no rule table)").
const AnnualMultiplier = 10

// freeKey is the one chargeability-only row. It exists once, across every
// segment; its segmented mint behaviour (consumer-ladder $0 mint vs
// guardian/org refuse-all) is the mint consumer's and the Save's to
// enforce — this artefact only pins the constant.
const freeKey = "free"

// FreeKey returns the closed Free rung key ("free"). It is a function, not
// an exported variable, so no caller can rebind the identity of the Free
// row.
func FreeKey() string {
	return freeKey
}

// policyOfRecord pins the four ladders of the ratified packet, in
// spelling order, for the init-time invariant check. Any new rung is a
// product-packet amendment + user act, never a lane edit.
var ladderOfRecord = [][]string{
	{"consumer-basic", "consumer-pro", "consumer-premium"},
	{"provider-basic", "provider-pro", "provider-premium"},
	{"guardian-solo", "guardian-family"},
	{"org-starter", "org-team", "org-scale"},
}

// monthlyFloorMinorUnits is the closed map. The literal IS the ruling;
// there is no file, no table, no env to drift from it.
var monthlyFloorMinorUnits = map[string]int64{
	freeKey:            0,
	"consumer-basic":   500,
	"consumer-pro":     1500,
	"consumer-premium": 3000,
	"provider-basic":   500,
	"provider-pro":     1500,
	"provider-premium": 3000,
	"guardian-solo":    800,
	"guardian-family":  1500,
	"org-starter":      4900,
	"org-team":         9900,
	"org-scale":        19900,
}

// rungKeyPattern is the packet grammar: `<segment>-<rung>` lower kebab,
// ^[a-z][a-z0-9-]{1,19}$, closed set of twelve; `free` already matches it.
var rungKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,19}$`)

func init() {
	// Invariant 1: the closed set is exactly twelve keys, each grammar-valid.
	if len(monthlyFloorMinorUnits) != 12 {
		panic(fmt.Sprintf("cataloginfo: floor artefact carries %d keys, want exactly 12", len(monthlyFloorMinorUnits)))
	}
	for key := range monthlyFloorMinorUnits {
		if !rungKeyPattern.MatchString(key) {
			panic(fmt.Sprintf("cataloginfo: floor artefact key %q outside the pinned grammar", key))
		}
	}
	// Invariant 2: monthly floors strictly increase per ladder (packet:
	// machine-checkable invariant).
	for _, ladder := range ladderOfRecord {
		for i := 1; i < len(ladder); i++ {
			prev, ok := monthlyFloorMinorUnits[ladder[i-1]]
			if !ok {
				panic(fmt.Sprintf("cataloginfo: ladder references unruled key %q", ladder[i-1]))
			}
			cur, ok := monthlyFloorMinorUnits[ladder[i]]
			if !ok {
				panic(fmt.Sprintf("cataloginfo: ladder references unruled key %q", ladder[i]))
			}
			if cur <= prev {
				panic(fmt.Sprintf("cataloginfo: ladder not strictly increasing at %q (%d <= %d)", ladder[i], cur, prev))
			}
		}
	}
	// Invariant 3: the annual floor is exactly AnnualMultiplier × monthly
	// for every key (constructed here — there is no stored annual row to
	// drift — but the multiplication is overflow-checked for the fixed-width
	// INTEGER cell the Save writes).
	for key, monthly := range monthlyFloorMinorUnits {
		annual := monthly * AnnualMultiplier
		if annual/AnnualMultiplier != monthly {
			panic(fmt.Sprintf("cataloginfo: annual floor overflows int64 for %q", key))
		}
		if annual > int64(1<<31-1) {
			panic(fmt.Sprintf("cataloginfo: annual floor %d for %q exceeds the override-carrier INTEGER cell", annual, key))
		}
	}
}

// FloorMinorUnits returns the floor amount (USD minor units) for rungKey
// under the pinned monthly cadence. interval_unit is IntervalMonth; the
// annual floor is exactly AnnualMultiplier × that amount (see
// AnnualFloorMinorUnits). present is false — and both other values are
// zero — when rungKey is absent from the closed set (a custom tier; custom
// tiers are floor-free by absence).
func FloorMinorUnits(rungKey string) (unit_amount_minor int64, interval_unit string, present bool) {
	amount, ok := monthlyFloorMinorUnits[rungKey]
	if !ok {
		return 0, "", false
	}
	return amount, IntervalMonth, true
}

// AnnualFloorMinorUnits is FloorMinorUnits under the pinned annual rule:
// the floor is exactly AnnualMultiplier × the monthly integer, interval
// IntervalYear. present is false exactly when FloorMinorUnits reports
// present == false.
func AnnualFloorMinorUnits(rungKey string) (unit_amount_minor int64, interval_unit string, present bool) {
	monthly, _, ok := FloorMinorUnits(rungKey)
	if !ok {
		return 0, "", false
	}
	return monthly * AnnualMultiplier, IntervalYear, true
}

// Floor returns the monthly floor amount in USD minor units. ok is false
// exactly when rungKey is absent from the closed set (a custom tier —
// floor-free by absence).
func Floor(rungKey string) (amount int64, ok bool) {
	amount, ok = monthlyFloorMinorUnits[rungKey]
	return amount, ok
}

// IsFreeKey reports whether rungKey is byte-exactly the Free row. No
// other key is the Free row; never a substring match.
func IsFreeKey(rungKey string) bool {
	return rungKey == freeKey
}
