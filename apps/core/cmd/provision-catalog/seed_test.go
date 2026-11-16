package main

// TKT-365g — hermetic command-layer tests for the seed subcommand.
// No database, no network, no Stripe: flag-set shape, drift mapping,
// and the empty-DSN refusal (which must return before any dial).

import (
	"bytes"
	"context"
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

// The seed's registered flag set is exactly {force} — no other flag is
// admitted in any pflag spelling.
func TestSeedAdmitsExactlyTheForceFlag(t *testing.T) {
	seed := newSeedCmd()
	var names []string
	seed.Flags().VisitAll(func(f *pflag.Flag) {
		names = append(names, f.Name)
	})
	if len(names) != 1 || names[0] != "force" {
		t.Fatalf("seed flag set = %v, want exactly [force]", names)
	}
	if seed.Args == nil {
		t.Fatal("seed must carry cobra.NoArgs as the positional-args carrier")
	}
}
