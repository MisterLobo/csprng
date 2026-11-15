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
