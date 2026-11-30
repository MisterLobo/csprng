package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// AC9 fixture (d) — entry-level mode refusal BEFORE custody construction
// (TKT-365c; A1 inherited ADR-012e security-fold obligation).
// Class tokens only; no seam is widened; no fake call-log asserted.
func TestProvisionRefusesModeByClassAtEntry(t *testing.T) {
	src := filepath.Join(t.TempDir(), "artefacts.json")
	if err := os.WriteFile(src, []byte(`[]`), 0o600); err != nil {
		t.Fatal(err)
	}
	keys := []string{"ENV", "APP_ENV", "CSPRNG_STRIPE_DEV_WIRE", releaseSHA256Env}
	for _, k := range keys {
		orig, ok := os.LookupEnv(k)
		_ = os.Unsetenv(k)
		k, orig, ok := k, orig, ok
		t.Cleanup(func() {
			if ok {
				_ = os.Setenv(k, orig)
			} else {
				_ = os.Unsetenv(k)
			}
		})
	}
	cases := []struct {
		name string
		env  map[string]string
		args []string
		want string
	}{
		{"both unset", nil, nil, "mode_unambiguously_missing"},
		{"APP_ENV=development ENV unset", map[string]string{"APP_ENV": "development"}, nil, "mode_unambiguously_missing"},
		{"ENV=APP_ENV=qa unruled dev-lean", map[string]string{"ENV": "qa", "APP_ENV": "qa"}, nil, "mode_ambiguous"},
		{"ENV=staging prod pin absent", map[string]string{"ENV": "staging", releaseSHA256Env: ""}, nil, "release_pin_absent"},
		{"dev wiring flag not 1", map[string]string{"ENV": "development", "APP_ENV": "development", "CSPRNG_STRIPE_DEV_WIRE": "development"}, nil, "dev_optin_missing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			args := []string{"provision", "--catalog-source", src}
			args = append(args, tc.args...)
			old := os.Stderr
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			os.Stderr = w
			root := newRootCmd()
			root.SetContext(context.Background())
			root.SetArgs(args)
			runErr := root.Execute()
			_ = w.Close()
			os.Stderr = old
			var buf bytes.Buffer
			_, _ = io.Copy(&buf, r)
			_ = r.Close()
			if runErr == nil {
				t.Fatal("expected non-nil error (fail-closed)")
			}
			if !strings.Contains(buf.String(), tc.want) {
				t.Fatalf("stderr missing class %q; got %q", tc.want, buf.String())
			}
		})
	}
}

// TKT-365f — composition: prod `--release-mode` with dummies and NO
// release pin refuses with release_pin_absent BEFORE any custody
// construction (the pre-custody barrier) — non-zero exit, the named
// class, and (by code path) zero Stripe calls; the argv scan stays
// strictest-wins. The prod all-retired bar is expressible only as
// release_pin_absent (custody precedes the plans read).
func TestProvisionProdReleaseModeNoPinRefusesBeforeCustody(t *testing.T) {
	src := filepath.Join(t.TempDir(), "artefacts.json")
	if err := os.WriteFile(src, []byte(`[]`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"ENV", "APP_ENV", "CSPRNG_STRIPE_DEV_WIRE",
		"STRIPE_SECRET_KEY", "STRIPE_WH_SECRET", "DATABASE_URL", releaseSHA256Env,
		"CSPRNG_RLS_TEST_DATABASE_URL"} {
		orig, had := os.LookupEnv(k)
		_ = os.Unsetenv(k)
		k, orig, had := k, orig, had
		t.Cleanup(func() {
			if had {
				_ = os.Setenv(k, orig)
			} else {
				_ = os.Unsetenv(k)
			}
		})
	}
	// Dummies everywhere; dev flag present and inert under release-mode.
	t.Setenv("ENV", "development")
	t.Setenv("APP_ENV", "development")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "1")
	t.Setenv("STRIPE_SECRET_KEY", "sk_test_dummy_not_a_secret")
	t.Setenv("STRIPE_WH_SECRET", "whsec_dummy_not_a_secret")
	t.Setenv("DATABASE_URL", "postgres://unused-dummy:unused@localhost:1/unused")

	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	root := newRootCmd()
	root.SetContext(context.Background())
	root.SetArgs([]string{"provision", "--catalog-source", src, "--release-mode"})
	runErr := root.Execute()
	_ = w.Close()
	os.Stderr = old
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	_ = r.Close()

	if runErr == nil {
		t.Fatal("expected non-nil error (fail-closed) on prod release-mode with no pin")
	}
	stderr := buf.String()
	if !strings.Contains(stderr, "release_pin_absent") {
		t.Fatalf("stderr missing class release_pin_absent; got %q", stderr)
	}
	if strings.Contains(stderr, "plans_undecidable") || strings.Contains(stderr, "plans_source_unbound") {
		t.Fatalf("refusal passed the plans seam — the pin barrier must fire first; got %q", stderr)
	}
}

func TestProdPostureArgs(t *testing.T) {
	cases := []struct {
		name string
		args []string
		env  string
		app  string
		want bool
	}{
		{"prod token in ENV refuses load", nil, "prod", "", true},
		{"production token in ENV refuses load", nil, "PRODUCTION", "", true},
		{"staging token in APP_ENV refuses load", nil, "", "Staging", true},
		{"release-mode in argv refuses load", []string{"--release-mode"}, "development", "development", true},
		{"release-mode among args refuses load", []string{"provision", "--release-mode"}, "dev", "test", true},
		{"--release-mode=true (pflag truthy bool) refuses load", []string{"--release-mode=true"}, "development", "development", true},
		{"--release-mode=1 (pflag truthy bool) refuses load", []string{"--release-mode=1"}, "development", "development", true},
		{"-release-mode=true (single-dash pflag) refuses load", []string{"-release-mode=true"}, "development", "development", true},
		{"--release-mode=TRUE refuses load", []string{"--release-mode=TRUE"}, "development", "development", true},
		{"--release-mode=True refuses load", []string{"--release-mode=True"}, "development", "development", true},
		{"--release-mode=T refuses load", []string{"--release-mode=T"}, "development", "development", true},
		// Fail-closed direction: the value spelling is irrelevant to the
		// argv scan, so --release-mode=false is prod-class (true). pflag
		// itself would parse that as false, but over-refusing prod is the
		// ruled-safe direction — prod never loads ./.env.
		{"--release-mode=false treated as prod (fail-closed)", []string{"--release-mode=false"}, "development", "development", true},
		// Mixed env case: dev env, prod argv — argv wins (prod posture
		// never loads ./.env; prod signal is strictest-wins).
		{"mixed env development + --release-mode=true: prod wins", []string{"provision", "--release-mode=true"}, "development", "development", true},
		// '--' terminates pflag flag parsing (following args are
		// positional); the argv scan is deliberately broader than pflag
		// parsing and keeps matching — '--' semantics left alone.
		{"arg after -- separator still counts (scan broader than pflag)", []string{"--", "--release-mode=true"}, "development", "development", true},
		{"dev env only: .env may load", nil, "development", "development", false},
		{"both unset: .env may load, mode gate refuses later", nil, "", "", false},
		{"unruled tokens with no prod class: .env may load", nil, "qa", "xx-s ", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := prodPostureArgs(c.args, c.env, c.app); got != c.want {
				t.Fatalf("prodPostureArgs(%v,%q,%q) = %v, want %v",
					c.args, c.env, c.app, got, c.want)
			}
		})
	}
}
