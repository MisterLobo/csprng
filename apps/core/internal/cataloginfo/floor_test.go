package cataloginfo

// TKT-316n Stage C-1a — the D3 floor artefact gate.
//
// Two halves:
//
//  1. Hermetic (always runs, no infra): the ratified 2026-11-17 golden
//     integers pinned VERBATIM (the M-ProductRows RATIFIED row in
//     TKT-316n's decision log) — any accidental edit breaks loudly here —
//     the closed twelve-key set, the annual = 10× rule, ladder
//     monotonicity, the Free-row accessors, and the byte-exactness bars
//     (no case-folding, no substring matches).
//  2. Value-free discipline assertions over floor.go itself (the
//     plans_valuefree_test / market_template_valuefree_test class, this
//     file's own seam): floor.go carries ZERO occurrences of any
//     price_present-class token — the class-admissible name exists in
//     this artefact NEVER — and zero occurrences of the refused `floor_none`
//     token any or the Stripe-carrier names. floor.go is NOT a public
//     carrier (the value-free law binds carriers absolutely); it is the
//     floor ruling compiled in — the assertions pin what must NOT appear,
//     never a claim that amounts are illegal here.
//
// Changing any golden value below is a user act plus a one-line packet
// amendment row in TKT-316n — never a lane edit.

import (
	"os"
	"strings"
	"testing"
)

// ratifiedFloors is the verbatim 2026-11-17 M-ProductRows RATIFIED set
// (USD minor units, monthly cadence; annual = exactly 10× — pinned in
// AnnualMultiplier). Byte-for-byte the ruling; do not "fix" formatting.
var ratifiedFloors = map[string]int64{
	"free":             0,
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

func TestFloorGoldenValuesVerbatim(t *testing.T) {
	for key, want := range ratifiedFloors {
		got, ok := Floor(key)
		if !ok {
			t.Errorf("Floor(%q) not present, want %d", key, want)
			continue
		}
		if got != want {
			t.Errorf("Floor(%q) = %d, want %d (ratified 2026-11-17, M-ProductRows)", key, got, want)
		}
		gotMinor, interval, present := FloorMinorUnits(key)
		if !present {
			t.Errorf("FloorMinorUnits(%q) present=false, want true", key)
			continue
		}
		if gotMinor != want {
			t.Errorf("FloorMinorUnits(%q) amount = %d, want %d", key, gotMinor, want)
		}
		if interval != IntervalMonth {
			t.Errorf("FloorMinorUnits(%q) interval_unit = %q, want %q", key, interval, IntervalMonth)
		}
		annual, annualInterval, annualPresent := AnnualFloorMinorUnits(key)
		if !annualPresent {
			t.Errorf("AnnualFloorMinorUnits(%q) present=false, want true", key)
			continue
		}
		if annual != want*AnnualMultiplier {
			t.Errorf("AnnualFloorMinorUnits(%q) = %d, want exactly %d (10× monthly)", key, annual, want*AnnualMultiplier)
		}
		if annualInterval != IntervalYear {
			t.Errorf("AnnualFloorMinorUnits(%q) interval_unit = %q, want %q", key, annualInterval, IntervalYear)
		}
	}
}

func TestFloorClosedSetExactlyTwelve(t *testing.T) {
	if len(monthlyFloorMinorUnits) != len(ratifiedFloors) {
		t.Fatalf("floor artefact carries %d keys, want exactly %d", len(monthlyFloorMinorUnits), len(ratifiedFloors))
	}
	for key := range monthlyFloorMinorUnits {
		if _, ok := ratifiedFloors[key]; !ok {
			t.Errorf("floor artefact key %q is not in the ratified 2026-11-17 set", key)
		}
	}
}

func TestFloorLaddersStrictlyIncreasing(t *testing.T) {
	for _, ladder := range ladderOfRecord {
		for i := 1; i < len(ladder); i++ {
			prev, ok := Floor(ladder[i-1])
			if !ok {
				t.Fatalf("ladder references unruled key %q", ladder[i-1])
			}
			cur, ok := Floor(ladder[i])
			if !ok {
				t.Fatalf("ladder references unruled key %q", ladder[i])
			}
			if cur <= prev {
				t.Errorf("ladder not strictly increasing at %q: %d <= %d", ladder[i], cur, prev)
			}
		}
	}
}

func TestFloorAbsentCustomTier(t *testing.T) {
	for _, key := range []string{"custom-thing", "consumer-enterprise", "consumer_basic", "CONSUMER-BASIC",
		"consumer-basic ", " consumer-basic", "", "free-1"} {
		amount, ok := Floor(key)
		if ok {
			t.Errorf("Floor(%q) present=true (%d), want absent (custom tiers are floor-free by absence)", key, amount)
		}
		minor, interval, present := FloorMinorUnits(key)
		if present {
			t.Errorf("FloorMinorUnits(%q) present=true (%d, %q), want false", key, minor, interval)
		}
		if minor != 0 || interval != "" {
			t.Errorf("FloorMinorUnits(%q) = (%d, %q), want zero values on absence", key, minor, interval)
		}
		annual, annualInterval, annualPresent := AnnualFloorMinorUnits(key)
		if annualPresent {
			t.Errorf("AnnualFloorMinorUnits(%q) present=true, want false", key)
		}
		if annual != 0 || annualInterval != "" {
			t.Errorf("AnnualFloorMinorUnits(%q) = (%d, %q), want zero values on absence", key, annual, annualInterval)
		}
	}
}

func TestFreeRowAccessors(t *testing.T) {
	if got := FreeKey(); got != "free" {
		t.Errorf("FreeKey() = %q, want %q", got, "free")
	}
	if !IsFreeKey("free") {
		t.Error("IsFreeKey(\"free\") = false, want true")
	}
	for _, key := range []string{"FREE", "Free", "free-1", "freeee", "consumer-basic", "", " free"} {
		if IsFreeKey(key) {
			t.Errorf("IsFreeKey(%q) = true, want false (byte-exact match only)", key)
		}
	}
	amount, ok := Floor(FreeKey())
	if !ok || amount != 0 {
		t.Errorf("Floor(FreeKey()) = (%d, %v), want (0, true)", amount, ok)
	}
}

func TestAnnualIsExactlyTenTimesMonthly(t *testing.T) {
	for key, monthly := range ratifiedFloors {
		annual, _, present := AnnualFloorMinorUnits(key)
		if !present {
			t.Fatalf("annual floor for %q absent", key)
		}
		if annual != monthly*10 {
			t.Errorf("annual floor for %q = %d, want exactly %d", key, annual, monthly*10)
		}
	}
}

// --- value-free discipline over floor.go itself -------------------------

// floorSource reads the artefact under test (this package's own file).
func floorSource(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile("floor.go")
	if err != nil {
		t.Fatalf("read floor.go: %v", err)
	}
	return string(src)
}

// TestFloorSourceRefusesPricePresentClass pins the plans_valuefree_test
// discipline onto this file: zero occurrences of any price_present-class
// token (the class-admissible name is admissible NOWHERE in this file —
// floor.go never references the template's presence signal), zero
// occurrences of the refused `floor_none` token (the packet REFUSED it;
// custom tiers are floor-free by ABSENCE), and zero occurrences of the
// Stripe-carrier / price-cell names.
func TestFloorSourceRefusesPricePresentClass(t *testing.T) {
	src := floorSource(t)
	forbidden := []string{
		"price_present",
		"Price_Present",
		"pricePresent",
		"price_id",
		"price_cents",
		"price_",
		"floor_none",
		"stripe",
		"Stripe",
	}
	for _, token := range forbidden {
		if strings.Contains(src, token) {
			t.Errorf("floor.go contains forbidden token %q", token)
		}
	}
}

// TestFloorSourceKeysAgainstTemplateGrammar asserts every pinned key in
// floor.go matches the market template's pinned keyset grammar
// (^[a-z][a-z0-9-]{1,19}$) and that the file references no template table —
// floor.go is compiled constants, never a DB.
func TestFloorSourceKeysAgainstTemplateGrammar(t *testing.T) {
	src := floorSource(t)
	if strings.Contains(src, "market_template") {
		t.Error("floor.go references market_template — the floor artefact is compiled constants, never a table")
	}
	if strings.Contains(src, "mint_outbox") || strings.Contains(src, "price_changes") {
		t.Error("floor.go references a pg object — the floor artefact is compiled constants, never a DB")
	}
	for key := range ratifiedFloors {
		if !rungKeyPattern.MatchString(key) {
			t.Errorf("ratified key %q outside the pinned grammar", key)
		}
	}
}
