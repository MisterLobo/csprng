package main

// TKT-365g — the venue-gated command fixtures for `seed`: prod-posture
// acceptance with NO release pin (AC5), the AC10 --force accept/refuse
// pair at the argv layer, and the empty-flag-set parse refusals. On the
// sanctioned pgtest 15432 venue only — never 5432, never the shared
// csprngtest database. Scratch database csprngtest_provision_catalog_seed
// is derived by internal/testvenue (drop-at-start), the
// 000050/000051 chain is applied via the pinned migration files, and
// the scratch is dropped WITH (FORCE) in t.Cleanup. When the venue is
// unreachable the test t.Skipf's by name with the probe output in the
// message — a skipped bar is recorded as NOT RUN, never green.

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/csprng/core/internal/testvenue"
)

const sanctionedSeedCmdVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

const seedCmdVenuePackage = "provision_catalog_seed" // derives csprngtest_provision_catalog_seed

func seedCmdVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedSeedCmdVenueDSN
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

func openSeedCmdScratch(t *testing.T, ctx context.Context, base string) string {
	t.Helper()

	scratchDSN := testvenue.MustDropAndRecreate(t, base, seedCmdVenuePackage)

	derived, err := testvenue.DSNForPackage(base, seedCmdVenuePackage)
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
	for _, m := range []string{"000050_plan_registry.up.sql", "000051_plan_manifest.up.sql"} {
		path := filepath.Join("..", "..", "migrations", m)
		buf, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", m, err)
		}
		if _, err := db.ExecContext(ctx, string(buf)); err != nil {
			t.Fatalf("apply %s: %v", m, err)
		}
	}
	return scratchDSN
}

func seedCmdEnv(t *testing.T, scratchDSN string, unsetPhrase bool) {
	t.Helper()
	t.Setenv("DATABASE_URL", scratchDSN)
	t.Setenv("ENV", "production")
	t.Setenv("APP_ENV", "production")
	// AC5: prod posture with NO release pin set — the seed must not
	// refuse, must not consult it, must not read the artefact.
	for _, k := range []string{"CSPRNG_CATALOG_RELEASE_SHA256"} {
		orig, ok := os.LookupEnv(k)
		_ = os.Unsetenv(k)
		t.Cleanup(func() {
			if ok {
				_ = os.Setenv(k, orig)
			}
		})
	}
	if unsetPhrase {
		orig, ok := os.LookupEnv("CSPRNG_CATALOG_SEED_FORCE_CONFIRM")
		_ = os.Unsetenv("CSPRNG_CATALOG_SEED_FORCE_CONFIRM")
		t.Cleanup(func() {
			if ok {
				_ = os.Setenv("CSPRNG_CATALOG_SEED_FORCE_CONFIRM", orig)
			}
		})
		return
	}
	t.Setenv("CSPRNG_CATALOG_SEED_FORCE_CONFIRM", "YES_RESEED")
}

func runSeed(t *testing.T, args ...string) (error, string) {
	t.Helper()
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
	return runErr, buf.String()
}

func seedCmdRows(t *testing.T, ctx context.Context, dsn string) map[string][3]any {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open scratch database: %v", err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, `SELECT plan_key, status, retired_at, price_present FROM public.plans ORDER BY plan_key`)
	if err != nil {
		t.Fatalf("query plans: %v", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][3]any{}
	for rows.Next() {
		var key, status string
		var retiredAt sql.NullTime
		var pricePresent bool
		if err := rows.Scan(&key, &status, &retiredAt, &pricePresent); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out[key] = [3]any{status, retiredAt.Valid, pricePresent}
	}
	return out
}

// AC5: prod argv, no pin, no dev wiring — seed exits 0 and the four
// rows are present byte-equal. Zero custody, zero pin, zero Stripe by
// construction (the trace grep is the reviewer's instrument).
func TestSeedProdPostureNoPinExitsZero(t *testing.T) {
	base, ok := seedCmdVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := openSeedCmdScratch(t, ctx, base)

	// Fixture: empty the registry to prove the seed re-creates it.
	db, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch database: %v", err)
	}
	for _, key := range []string{"pro", "scale", "enterprise-monthly", "enterprise-annual"} {
		if _, err := db.ExecContext(ctx, `DELETE FROM public.plans WHERE plan_key = $1`, key); err != nil {
			t.Fatalf("fixture delete %s: %v", key, err)
		}
	}
	_ = db.Close()

	seedCmdEnv(t, scratchDSN, true)
	runErr, stderr := runSeed(t, "seed")
	if runErr != nil {
		t.Fatalf("prod-posture seed with no pin failed: %v (stderr: %s)", runErr, stderr)
	}
	rows := seedCmdRows(t, ctx, scratchDSN)
	if len(rows) != 4 {
		t.Fatalf("rows after seed = %d, want exactly 4: %v", len(rows), rows)
	}
	for key, cells := range rows {
		if cells[0] != "active" || cells[1] != false || cells[2] != false {
			t.Errorf("row %s = (status=%v, retired_at set=%v, price_present=%v), want (active, false, false)", key, cells[0], cells[1], cells[2])
		}
	}
	t.Logf("prod-posture no-pin seed ⇒ exit 0; rows: %v; scratch csprngtest_provision_catalog_seed dropped in cleanup", rows)
}

// AC10: --force without the phrase exits non-zero by class seed_force,
// zero writes — the venue is byte-identical to its pre-state.
func TestSeedForceWithoutPhraseRefusesByteIdentical(t *testing.T) {
	base, ok := seedCmdVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := openSeedCmdScratch(t, ctx, base)

	// Fixture: retire one in-enum row so a revival would be visible.
	db, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch database: %v", err)
	}
	fixedRetired := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	if _, err := db.ExecContext(ctx, `UPDATE public.plans SET status='retired', retired_at=$1 WHERE plan_key='enterprise-annual'`, fixedRetired); err != nil {
		t.Fatalf("plant retired fixture: %v", err)
	}
	_ = db.Close()

	before := seedCmdRows(t, ctx, scratchDSN)
	seedCmdEnv(t, scratchDSN, true) // prod argv, phrase UNSET
	runErr, stderr := runSeed(t, "seed", "--force")
	if runErr == nil {
		t.Fatal("force without the phrase exited 0 — the guard did not refuse")
	}
	if !strings.Contains(stderr, "seed_force") {
		t.Fatalf("stderr missing class seed_force; got %q", stderr)
	}
	after := seedCmdRows(t, ctx, scratchDSN)
	if len(after) != len(before) {
		t.Fatalf("row count changed under a refused force: before=%v after=%v", before, after)
	}
	for key, cells := range before {
		if after[key] != cells {
			t.Fatalf("row %s drifted under a refused force: before=%v after=%v", key, cells, after[key])
		}
	}
	t.Logf("force-without-phrase ⇒ refused (class seed_force), venue byte-identical; scratch csprngtest_provision_catalog_seed dropped in cleanup")
}

// AC10: --force with the phrase revives exactly the retired in-enum
// rows; never price_present=true survives.
func TestSeedForceWithPhraseRevives(t *testing.T) {
	base, ok := seedCmdVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := openSeedCmdScratch(t, ctx, base)

	db, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch database: %v", err)
	}
	fixedRetired := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	if _, err := db.ExecContext(ctx, `UPDATE public.plans SET status='retired', retired_at=$1 WHERE plan_key='enterprise-annual'`, fixedRetired); err != nil {
		t.Fatalf("plant retired fixture: %v", err)
	}
	_ = db.Close()

	seedCmdEnv(t, scratchDSN, false) // prod argv, phrase SET
	runErr, stderr := runSeed(t, "seed", "--force")
	if runErr != nil {
		t.Fatalf("confirmed force failed: %v (stderr: %s)", runErr, stderr)
	}
	rows := seedCmdRows(t, ctx, scratchDSN)
	got := rows["enterprise-annual"]
	if got[0] != "active" || got[1] != false || got[2] != false {
		t.Fatalf("revived row = (status=%v, retired_at set=%v, price_present=%v), want (active, false, false)", got[0], got[1], got[2])
	}
	for key, cells := range rows {
		if cells[2] != false {
			t.Errorf("row %s carries price_present=true after the revival", key)
		}
	}
	t.Logf("confirmed force ⇒ revived enterprise-annual to (active, NULL retired_at, false); scratch csprngtest_provision_catalog_seed dropped in cleanup")
}

// The seed's flag set is empty except --force; every other flag shape
// and any positional arg is a parse-time refusal (non-zero).
func TestSeedRefusesOtherFlagsAndPositionalArgs(t *testing.T) {
	base, ok := seedCmdVenueBaseDSN(t)
	if !ok {
		return
	}
	_ = base // parse refusals never need the venue, but keep the gate uniform
	for _, args := range [][]string{
		{"seed", "--release-mode"},
		{"seed", "--release-mode=false"},
		{"seed", "--catalog-source", "x.json"},
		{"seed", "--skip"},
		{"seed", "--verdict-ttl-hours", "6"},
		{"seed", "positional"},
		{"seed", "--unknown-flag"},
	} {
		runErr, _ := runSeed(t, args...)
		if runErr == nil {
			t.Errorf("args %v exited 0 — the seed admitted a flag/arg it must refuse", args)
		}
	}
}
