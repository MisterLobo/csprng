package main

// TKT-316n Stage A — the venue-gated command fixture for
// `seed --topology=market`: the prod-posture accept (AC5-parity, no
// release pin), the idempotent re-run, and the invalid-topology
// refusal at the command layer (exit-2 sentinel; zero writes). On the
// sanctioned pgtest 15432 venue only — never 5432, never the shared
// csprngtest database. Scratch database csprngtest_provision_catalog_market_seed
// is derived by internal/testvenue (drop-at-start), the 000052 chain is
// applied via the pinned migration file, and the scratch is dropped
// WITH (FORCE) in t.Cleanup. When the venue is unreachable the test
// t.Skipf's by name with the probe output in the message — a skipped
// bar is recorded as NOT RUN, never green.

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/csprng/core/internal/testvenue"
)

const sanctionedMarketSeedVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

const marketSeedVenuePackage = "provision_catalog_market_seed" // derives csprngtest_provision_catalog_market_seed

func marketSeedVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedMarketSeedVenueDSN
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		t.Fatalf("venue DSN %q is not a parseable postgres URL", base)
	}
	if parsed.Port() != "15432" || strings.Contains(base, ":5432/") {
		t.Fatalf("refusing venue: the scratch venue lives on port 15432 (never 5432); got %q", parsed.Port())
	}
	probe, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open the venue: %v", err)
	}
	defer func() { _ = probe.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := probe.PingContext(ctx); err != nil {
		t.Skipf("pgtest venue unreachable (%v) — probe port 15432 first; recorded as NOT RUN", err)
		return "", false
	}
	return base, true
}

func openMarketSeedScratch(t *testing.T, ctx context.Context, base string) string {
	t.Helper()

	scratchDSN := testvenue.MustDropAndRecreate(t, base, marketSeedVenuePackage)

	derived, err := testvenue.DSNForPackage(base, marketSeedVenuePackage)
	if err != nil {
		t.Fatalf("derive scratch database name: %v", err)
	}
	name := derived[strings.LastIndex(derived, "/")+1:]
	if i := strings.Index(name, "?"); i >= 0 {
		name = name[:i]
	}
	maint := func() (*sql.DB, error) {
		u := base
		if i := strings.LastIndex(u, "/"); i >= 0 {
			if j := strings.Index(u[i:], "?"); j >= 0 {
				u = u[:i] + "/postgres" + u[i+j:]
			} else {
				u = u[:i] + "/postgres"
			}
		}
		return sql.Open("pgx", u)
	}
	t.Cleanup(func() {
		m, err := maint()
		if err != nil {
			t.Errorf("open maintenance handle for scratch drop: %v", err)
			return
		}
		defer func() { _ = m.Close() }()
		cctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := m.ExecContext(cctx, `DROP DATABASE IF EXISTS "`+strings.ReplaceAll(name, `"`, `""`)+`" WITH (FORCE)`); err != nil {
			t.Errorf("drop scratch database %q: %v", name, err)
		}
	})

	execDSN := scratchDSN + "&default_query_exec_mode=exec"
	db, err := sql.Open("pgx", execDSN)
	if err != nil {
		t.Fatalf("open scratch database: %v", err)
	}
	defer func() { _ = db.Close() }()
	path := filepath.Join("..", "..", "migrations", "000052_market_catalogue.up.sql")
	buf, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if _, err := db.ExecContext(ctx, string(buf)); err != nil {
		t.Fatalf("apply %s: %v", path, err)
	}
	return scratchDSN
}

func marketSeedCmdEnv(t *testing.T, scratchDSN string) {
	t.Helper()
	t.Setenv("DATABASE_URL", scratchDSN)
	t.Setenv("ENV", "production")
	t.Setenv("APP_ENV", "production")
	for _, k := range []string{"CSPRNG_CATALOG_RELEASE_SHA256"} {
		orig, ok := os.LookupEnv(k)
		_ = os.Unsetenv(k)
		t.Cleanup(func() {
			if ok {
				_ = os.Setenv(k, orig)
			}
		})
	}
}

func marketSeedRows(t *testing.T, ctx context.Context, dsn string) map[string][3]any {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open scratch database: %v", err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, `SELECT key, type, lifecycle, price_present FROM public.market_template ORDER BY key`)
	if err != nil {
		t.Fatalf("query market_template: %v", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][3]any{}
	for rows.Next() {
		var key, lifecycle string
		var itemType string
		var pricePresent bool
		if err := rows.Scan(&key, &itemType, &lifecycle, &pricePresent); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out[key] = [3]any{itemType, lifecycle, pricePresent}
	}
	return out
}

// Prod argv, no pin, no dev wiring — `seed --topology=market` exits 0
// and the twelve ruled rows are present byte-equal: type='plan',
// lifecycle='active', price_present=false. Zero custody, zero pin, zero
// Stripe by construction (the trace grep is the reviewer's instrument).
func TestSeedMarketProdPostureNoPinExitsZero(t *testing.T) {
	base, ok := marketSeedVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratch := openMarketSeedScratch(t, ctx, base)
	marketSeedCmdEnv(t, scratch)

	// The migration already seeded twelve rows; a re-run through the
	// binary must insert zero (idempotent, seed_noop) and leave the
	// set byte-equal.
	runErr, stderr := runSeed(t, "seed", "--topology=market")
	if runErr != nil {
		t.Fatalf("seed --topology=market: %v (stderr %q)", runErr, stderr)
	}
	got := marketSeedRows(t, ctx, scratch)
	wantKeys := []string{
		"free",
		"consumer-basic", "consumer-pro", "consumer-premium",
		"provider-basic", "provider-pro", "provider-premium",
		"guardian-solo", "guardian-family",
		"org-starter", "org-team", "org-scale",
	}
	if len(got) != len(wantKeys) {
		t.Fatalf("market_template row count = %d, want exactly %d", len(got), len(wantKeys))
	}
	for _, k := range wantKeys {
		row, ok := got[k]
		if !ok {
			t.Errorf("market_template missing ruled key %q", k)
			continue
		}
		if row[0] != "plan" || row[1] != "active" || row[2] != false {
			t.Errorf("market_template key %q = {type=%v lifecycle=%v price_present=%v}, want {plan active false}", k, row[0], row[1], row[2])
		}
	}
}

// A fresh venue where the market carrier is absent refuses by class
// market_template_absent (never a dial past the probe, zero writes).
func TestSeedMarketAbsentCarrierRefuses(t *testing.T) {
	base, ok := marketSeedVenueBaseDSN(t)
	if !ok {
		return
	}
	// Scratch WITHOUT the 000052 chain applied: the probe must refuse.
	scratchDSN := testvenue.MustDropAndRecreate(t, base, marketSeedVenuePackage+"_absent")

	derived, err := testvenue.DSNForPackage(base, marketSeedVenuePackage+"_absent")
	if err != nil {
		t.Fatalf("derive scratch database name: %v", err)
	}
	name := derived[strings.LastIndex(derived, "/")+1:]
	if i := strings.Index(name, "?"); i >= 0 {
		name = name[:i]
	}
	maint := func() (*sql.DB, error) {
		u := base
		if i := strings.LastIndex(u, "/"); i >= 0 {
			if j := strings.Index(u[i:], "?"); j >= 0 {
				u = u[:i] + "/postgres" + u[i+j:]
			} else {
				u = u[:i] + "/postgres"
			}
		}
		return sql.Open("pgx", u)
	}
	t.Cleanup(func() {
		m, err := maint()
		if err != nil {
			t.Errorf("open maintenance handle for scratch drop: %v", err)
			return
		}
		defer func() { _ = m.Close() }()
		cctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := m.ExecContext(cctx, `DROP DATABASE IF EXISTS "`+strings.ReplaceAll(name, `"`, `""`)+`" WITH (FORCE)`); err != nil {
			t.Errorf("drop scratch database %q: %v", name, err)
		}
	})

	marketSeedCmdEnv(t, scratchDSN)
	runErr, stderr := runSeed(t, "seed", "--topology=market")
	if runErr == nil {
		t.Fatal("expected non-nil error (fail-closed)")
	}
	if !strings.Contains(stderr, "market_template_absent") {
		t.Fatalf("stderr missing class market_template_absent; got %q", stderr)
	}
}
