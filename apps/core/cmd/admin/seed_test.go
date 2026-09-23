// Smoke tests for admin tenant seed: flag surface plus hermetic failure
// paths through the built binary (buildAdminBinary idiom). Live-database
// paths are tolerated, not required — with an unroutable DATABASE_URL the
// command must fail loudly before any query.
package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestTenantSeedFlagsListed(t *testing.T) {
	root := newRootCmd()
	found, _, err := root.Find([]string{"tenant", "seed"})
	if err != nil || found == nil {
		t.Fatalf("tenant seed command not found: %v", err)
	}
	for _, want := range []string{"slug", "count", "seed", "dry-run", "clean"} {
		if found.Flags().Lookup(want) == nil {
			t.Errorf("tenant seed --help missing --%s", want)
		}
	}
	for _, want := range []string{"--slug", "--count", "--seed", "--dry-run", "--clean"} {
		if !strings.Contains(found.Long, want) {
			t.Errorf("tenant seed Long missing %q", want)
		}
	}
}

func TestTenantSeedHelp(t *testing.T) {
	bin := buildAdminBinary(t)
	cmd := exec.Command(bin, "tenant", "seed", "--help")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("tenant seed --help failed: %v", err)
	}
	for _, want := range []string{"--slug", "--count", "--seed", "--dry-run", "--clean"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("help output missing %q:\n%s", want, out)
		}
	}
}

func TestTenantSeedRequiresSlug(t *testing.T) {
	bin := buildAdminBinary(t)
	cmd := exec.Command(bin, "tenant", "seed", "--count", "2")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("expected non-zero exit without --slug")
	}
	if !strings.Contains(string(out), "--slug is required") {
		t.Errorf("output missing slug requirement:\n%s", out)
	}
}

func TestTenantSeedInvalidSlug(t *testing.T) {
	bin := buildAdminBinary(t)
	for _, slug := range []string{"UPPERCASE", "-leading", "trailing-", "has space", "under_score"} {
		cmd := exec.Command(bin, "tenant", "seed", "--slug="+slug)
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Errorf("expected non-zero exit for invalid slug %q", slug)
			continue
		}
		if !strings.Contains(string(out), "invalid --slug") {
			t.Errorf("slug %q: output missing validation:\n%s", slug, out)
		}
	}
}

// TestTenantSeedRefusesNonDev runs BEFORE any dial: a non-loopback DSN
// without the override must refuse hermetically (no database needed).
func TestTenantSeedRefusesNonDev(t *testing.T) {
	bin := buildAdminBinary(t)
	cmd := exec.Command(bin, "tenant", "seed", "--slug", "acme", "--dry-run")
	cmd.Env = append(os.Environ(), "DATABASE_URL=postgres://csprng:csprng@prod-db.internal:5432/csprng")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("expected non-zero exit for non-dev DSN without override")
	}
	if !strings.Contains(string(out), "non-dev") {
		t.Errorf("output missing prod-guard refusal:\n%s", out)
	}
}

// TestTenantSeedConnectFailure covers the dial failure path: a loopback
// DSN passes the guard, then the unroutable port fails loudly.
func TestTenantSeedConnectFailure(t *testing.T) {
	bin := buildAdminBinary(t)
	cmd := exec.Command(bin, "tenant", "seed", "--slug", "acme", "--count", "1")
	cmd.Env = append(os.Environ(), "DATABASE_URL=postgres://csprng:csprng@127.0.0.1:1/csprng?connect_timeout=2")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("expected non-zero exit without a database")
	}
	if !strings.Contains(string(out), "failed to connect") {
		t.Errorf("output missing connect failure:\n%s", out)
	}
}
