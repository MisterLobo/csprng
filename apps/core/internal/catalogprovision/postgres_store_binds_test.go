package catalogprovision

// TKT-365f — hermetic tests for the two write bindings' refusal paths
// (PutManifest / SetPricePresent on PostgresStore). No database, no
// network, no Stripe: every refusal asserted here returns BEFORE any
// handle is opened. The durable round-trip lives in
// postgres_store_writes_pgtest_test.go (pgtest 15432 only).

import (
	"context"
	"errors"
	"testing"
	"time"
)

func verifiedEntry() ManifestEntry {
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	return ManifestEntry{
		PlanKey:   PlanKeyPro,
		Digest:    "deadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
		Status:    ManifestStatusVerified,
		CheckedAt: now,
		ExpiresAt: now.Add(24 * time.Hour),
	}
}

// A non-'verified' status never reaches the carrier.
func TestPutManifestRefusesNonVerifiedStatus(t *testing.T) {
	s := NewPostgresStore("")
	for _, status := range []string{"unverified", "sentinel", "", "VERIFIED"} {
		e := verifiedEntry()
		e.Status = status
		err := s.PutManifest(context.Background(), e)
		var ce classError
		if !errors.As(err, &ce) || ce.class != ClassManifestWrite {
			t.Fatalf("status %q: class = %v, want classError{manifest_write}", status, err)
		}
	}
}

// An off-enum plan_key is an integrity failure, never a row.
func TestPutManifestRefusesNonClosedEnumKey(t *testing.T) {
	s := NewPostgresStore("")
	e := verifiedEntry()
	e.PlanKey = "enterprise"
	err := s.PutManifest(context.Background(), e)
	var ce classError
	if !errors.As(err, &ce) || ce.class != ClassManifestWrite {
		t.Fatalf("class = %v, want classError{manifest_write}", err)
	}
}

// A 'verified' row with no digest is a sentinel in disguise.
func TestPutManifestRefusesEmptyDigest(t *testing.T) {
	s := NewPostgresStore("")
	e := verifiedEntry()
	e.Digest = ""
	err := s.PutManifest(context.Background(), e)
	var ce classError
	if !errors.As(err, &ce) || ce.class != ClassManifestWrite {
		t.Fatalf("class = %v, want classError{manifest_write}", err)
	}
}

// The flip-down edge does not exist: present=false is refused by class
// and writes nothing (no handle is opened on this path).
func TestSetPricePresentRefusesFalse(t *testing.T) {
	s := NewPostgresStore("")
	err := s.SetPricePresent(context.Background(), PlanKeyPro, false)
	var ce classError
	if !errors.As(err, &ce) || ce.class != ClassFlipWrite {
		t.Fatalf("class = %v, want classError{flip_write}", err)
	}
}

// An off-enum key is refused before any handle is opened.
func TestSetPricePresentRefusesNonClosedEnumKey(t *testing.T) {
	s := NewPostgresStore("")
	for _, key := range []string{"enterprise", "pro ", "PRO", "", "scalee"} {
		err := s.SetPricePresent(context.Background(), key, true)
		var ce classError
		if !errors.As(err, &ce) || ce.class != ClassFlipWrite {
			t.Fatalf("key %q: class = %v, want classError{flip_write}", key, err)
		}
	}
}

// An unset DSN never dials: every access refuses fail-closed (the engine
// maps these to plans_undecidable / manifest_write / flip_write). A pgx
// empty DSN would otherwise fall back to localhost:5432 with ambient
// credentials — the durable cluster. Never.
func TestPostgresStoreUnsetDSNFailsClosed(t *testing.T) {
	s := NewPostgresStore("")
	ctx := context.Background()
	if _, err := s.ListManifest(ctx); err == nil {
		t.Fatal("ListManifest with unset DSN: want error, got nil")
	}
	if _, err := s.ListSellableKeys(ctx); err == nil {
		t.Fatal("ListSellableKeys with unset DSN: want error, got nil")
	} else if classOf(err) != ClassUndecidable {
		t.Fatalf("ListSellableKeys unset DSN: class = %q, want undecidable (engine maps to plans_undecidable)", classOf(err))
	}
	if err := s.PutManifest(ctx, verifiedEntry()); err == nil {
		t.Fatal("PutManifest with unset DSN: want error, got nil")
	} else if classOf(err) != ClassManifestWrite {
		t.Fatalf("PutManifest unset DSN: class = %q, want manifest_write", classOf(err))
	}
	if err := s.SetPricePresent(ctx, PlanKeyPro, true); err == nil {
		t.Fatal("SetPricePresent with unset DSN: want error, got nil")
	} else if classOf(err) != ClassFlipWrite {
		t.Fatalf("SetPricePresent unset DSN: class = %q, want flip_write", classOf(err))
	}
}

// The all-retired registry, as the engine sees it through the bound
// binding: the binding returns an EMPTY sellable set, and the engine's
// closed-enum pre-scan refuses with plans_undecidable — never
// plans_source_unbound, never a flip. (Verify #2 / AC4's class cell,
// re-measured at the dispatch HEAD against the landing engine.)
func TestAllRetiredRegistryFailsClosed(t *testing.T) {
	f := newFixture(false)
	// The bound PostgresStore.ListSellableKeys filters retired rows
	// out, so an all-retired registry reaches the engine as an EMPTY
	// sellable set. The fake reader returns rows verbatim, so the
	// fixture mirrors the binding contract with rows: nil.
	f.deps.Plans = fakePlansReader{rows: nil}
	_, err := NewProvisionerMust(t, f.deps).Provision(testCtx, testPolicyRows(t), false)
	if classOf(err) != ClassPlansUndecidable {
		t.Fatalf("class = %q, want %q", classOf(err), ClassPlansUndecidable)
	}
	assertZeroStripeCalls(t, f)
	for key, v := range f.presence.rows {
		if v {
			t.Fatalf("price_present flipped for %s on the all-retired path", key)
		}
	}
	for _, e := range f.manifest.entries {
		t.Fatalf("manifest row persisted for %s on the all-retired path", e.PlanKey)
	}
}
