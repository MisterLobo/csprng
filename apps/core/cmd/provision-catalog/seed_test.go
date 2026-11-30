package main

// TKT-365g — hermetic command-layer tests for the seed subcommand.
// No database, no network, no Stripe: flag-set shape, drift mapping,
// and the empty-DSN refusal (which must return before any dial).

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/csprng/core/internal/catalogprovision"
)

// seedAuditDrift admits exactly the pinned tokens; never a third.
func TestSeedAuditDriftMapping(t *testing.T) {
	cases := map[string]string{
		catalogprovision.ClassPlansAbsent: catalogprovision.ClassPlansAbsent,
		catalogprovision.ClassSeedForce:   catalogprovision.SeedForceRefused,
		catalogprovision.ClassStoreError:  catalogprovision.ClassStoreError,
		"undecidable":                     catalogprovision.ClassStoreError,
		"":                                catalogprovision.ClassStoreError,
	}
	for in, want := range cases {
		if got := seedAuditDrift(in); got != want {
			t.Errorf("seedAuditDrift(%q) = %q, want %q", in, got, want)
		}
	}
}

// The seed's flag set is exactly {force}; prod-posture argv with no pin
// and an unset DATABASE_URL refuses plans_absent (never a dial, never a
// custody construction, never a Stripe call).
func TestSeedEmptyDSNProdPostureRefusesPlansAbsent(t *testing.T) {
	for _, k := range []string{"DATABASE_URL", "CSPRNG_CATALOG_RELEASE_SHA256", "CSPRNG_CATALOG_SEED_FORCE_CONFIRM"} {
		orig, ok := os.LookupEnv(k)
		_ = os.Unsetenv(k)
		t.Cleanup(func() {
			if ok {
				_ = os.Setenv(k, orig)
			}
		})
	}
	t.Setenv("ENV", "production")
	t.Setenv("APP_ENV", "production")

	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	root := newRootCmd()
	root.SetContext(context.Background())
	root.SetArgs([]string{"seed"})
	runErr := root.Execute()
	_ = w.Close()
	os.Stderr = old
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	_ = r.Close()
	if runErr == nil {
		t.Fatal("expected non-nil error (fail-closed)")
	}
	if !strings.Contains(buf.String(), "plans_absent") {
		t.Fatalf("stderr missing class plans_absent; got %q", buf.String())
	}
}

// The seed's registered flag set is exactly {force, topology} (TKT-316n
// Stage A widens the TKT-365g-pinned {force} set by exactly one flag —
// the closed --topology pair saas|market, default saas) — no other
// flag is admitted in any pflag spelling.
func TestSeedAdmitsExactlyTheForceAndTopologyFlags(t *testing.T) {
	seed := newSeedCmd()
	var names []string
	seed.Flags().VisitAll(func(f *pflag.Flag) {
		names = append(names, f.Name)
	})
	if len(names) != 2 || names[0] != "force" || names[1] != "topology" {
		t.Fatalf("seed flag set = %v, want exactly [force topology]", names)
	}
	if seed.Args == nil {
		t.Fatal("seed must carry cobra.NoArgs as the positional-args carrier")
	}
	topo := seed.Flags().Lookup("topology")
	if topo == nil || topo.DefValue != "saas" {
		t.Fatalf("--topology default = %v, want byte-untouched default saas", topo)
	}
}

// TKT-316n Stage A — out-of-pair --topology values refuse fail-closed
// BEFORE any store handle exists: the sentinel error (mapped to exit 2
// by main) is returned without consulting DATABASE_URL — proven here by
// unsetting it and asserting the sentinel, not plans_absent.
func TestSeedInvalidTopologyRefusesBeforeAnyStore(t *testing.T) {
	for _, k := range []string{"DATABASE_URL", "CSPRNG_CATALOG_RELEASE_SHA256", "CSPRNG_CATALOG_SEED_FORCE_CONFIRM"} {
		orig, ok := os.LookupEnv(k)
		_ = os.Unsetenv(k)
		t.Cleanup(func() {
			if ok {
				_ = os.Setenv(k, orig)
			}
		})
	}
	for _, bad := range []string{"enterprise", "saas,market", "", "SAAS", "Market", "--topology="} {
		old := os.Stderr
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		os.Stderr = w
		root := newRootCmd()
		root.SetContext(context.Background())
		root.SetArgs([]string{"seed", "--topology=" + bad})
		runErr := root.Execute()
		_ = w.Close()
		os.Stderr = old
		_ = r.Close()
		if !errors.Is(runErr, errSeedTopology) {
			t.Fatalf("--topology=%q: error = %v, want the errSeedTopology sentinel (fail-closed, exit 2, zero writes)", bad, runErr)
		}
	}
}
