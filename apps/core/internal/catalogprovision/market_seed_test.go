package catalogprovision

// TKT-316n Stage A — hermetic tests for the market catalogue seed
// backstop. No database, no network: the mask-only drift mapping and
// the empty-DSN refusal (which must return before any dial).

import (
	"context"
	"testing"
)

func TestMarketSeedAuditDriftMapping(t *testing.T) {
	cases := map[string]string{
		ClassMarketTemplateAbsent: ClassMarketTemplateAbsent,
		ClassStoreError:           ClassStoreError,
		ClassPlansAbsent:          ClassStoreError, // the SaaS class never leaks into the market mapping
		"undecidable":             ClassStoreError,
		"":                        ClassStoreError,
	}
	for in, want := range cases {
		if got := MarketSeedAuditDrift(in); got != want {
			t.Errorf("MarketSeedAuditDrift(%q) = %q, want %q", in, got, want)
		}
	}
}

// An empty DSN never dials — it fails closed with the market-path
// refusal class, never a store error, never a value.
func TestSeedMarketTemplateEmptyDSNRefusesWithoutDial(t *testing.T) {
	s := NewPostgresStore("")
	res, err := s.SeedMarketTemplate(context.Background())
	if err == nil {
		t.Fatal("expected non-nil error (fail-closed)")
	}
	if ClassOf(err) != ClassMarketTemplateAbsent {
		t.Fatalf("class = %q, want %q", ClassOf(err), ClassMarketTemplateAbsent)
	}
	if res.Inserted != 0 {
		t.Fatalf("Inserted = %d, want 0 on the refusal path", res.Inserted)
	}
}
