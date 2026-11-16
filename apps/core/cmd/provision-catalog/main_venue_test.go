package main

// TKT-365f — the venue-gated AC4 fixture: the all-retired registry, in
// dev posture, against a disposable scratch 15432 database. It asserts
// the class the landed engine emits (plans_undecidable — re-measured at
// the dispatch HEAD), never plans_source_unbound in the bound world,
// zero flips, zero manifest writes.
//
// VENUE CONTRACT: pgtest 15432 only, never 5432, never the shared
// csprngtest database. The scratch database csprngtest_provisionerwiring
// is derived by internal/testvenue (drop-at-start, TEMPLATE template1),
// the chain is applied via the pinned migration files, the retired
// fixture is planted via UPDATE only (never DDL), and the database is
// dropped WITH (FORCE) in t.Cleanup. Serial-per-package. When the venue
// is unreachable the test t.Skipf's by name with the probe output in the
// message — a skipped bar is NOT RUN, never green.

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

const sanctionedDevVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

const devVenuePackage = "provisionerwiring" // derives csprngtest_provisionerwiring

const fourArtefactRows = `[
  {"plan_key":"pro","unit_amount":9900,"currency":"usd","interval":"month","interval_count":1},
  {"plan_key":"scale","unit_amount":39900,"currency":"usd","interval":"month","interval_count":1},
  {"plan_key":"enterprise-monthly","unit_amount":150000,"currency":"usd","interval":"month","interval_count":1},
  {"plan_key":"enterprise-annual","unit_amount":1800000,"currency":"usd","interval":"year","interval_count":1}
]`

func devVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedDevVenueDSN
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Port() != "15432" {
		t.Fatalf("refusing venue: the scratch venue lives on port 15432 (never 5432); got %q", base)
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

func openDevScratch(t *testing.T, ctx context.Context, base string) string {
	t.Helper()

	scratchDSN := testvenue.MustDropAndRecreate(t, base, devVenuePackage)

	name, err := func() (string, error) {
		dsn, err := testvenue.DSNForPackage(base, devVenuePackage)
		if err != nil {
			return "", err
		}
		u, err := url.Parse(dsn)
		if err != nil {
			return "", err
		}
		return strings.TrimPrefix(u.Path, "/"), nil
	}()
	if err != nil {
		t.Fatalf("derive scratch database name: %v", err)
	}
	maint := func() (*sql.DB, error) {
		u, err := url.Parse(base)
		if err != nil {
			return nil, err
		}
		u.Path = "/postgres"
		return sql.Open("pgx", u.String())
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
		buf, err := os.ReadFile("../../migrations/" + m)
		if err != nil {
			t.Fatalf("read %s: %v", m, err)
		}
		if _, err := db.ExecContext(ctx, string(buf)); err != nil {
			t.Fatalf("apply %s: %v", m, err)
		}
	}
	// Plant the all-retired registry — UPDATE only. Never DDL, never a
	// migration, never 5432, never the shared csprngtest database.
	if _, err := db.ExecContext(ctx,
		`UPDATE public.plans SET status='retired', retired_at=now() WHERE plan_key IN ('pro','scale','enterprise-monthly','enterprise-annual')`); err != nil {
		t.Fatalf("plant retired fixture: %v", err)
	}
	var retired int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.plans WHERE status='retired'`).Scan(&retired); err != nil {
		t.Fatalf("count retired rows: %v", err)
	}
	if retired != 4 {
		t.Fatalf("retired rows = %d, want exactly 4", retired)
	}
	return scratchDSN
}

// AC4 (dev posture only): CSPRNG_STRIPE_DEV_WIRE=1 + both dev env names,
// against the disposable scratch with all four rows retired. The run must
// exit non-zero with the class the landed engine emits for an empty
// sellable set (plans_undecidable — re-measured at the dispatch HEAD),
// never plans_source_unbound, never a flip, never a manifest write.
func TestProvisionAllRetiredRegistryDevPostureFailsClosed(t *testing.T) {
	base, ok := devVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := openDevScratch(t, ctx, base)

	src := filepath.Join(t.TempDir(), "artefacts.json")
	if err := os.WriteFile(src, []byte(fourArtefactRows), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, k := range []string{"ENV", "APP_ENV", "CSPRNG_STRIPE_DEV_WIRE",
		"STRIPE_SECRET_KEY", "STRIPE_WH_SECRET", "DATABASE_URL",
		releaseSHA256Env, "CSPRNG_RLS_TEST_DATABASE_URL"} {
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
	t.Setenv("ENV", "development")
	t.Setenv("APP_ENV", "development")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "1")
	t.Setenv("STRIPE_SECRET_KEY", "sk_test_dummy_not_a_secret")
	t.Setenv("STRIPE_WH_SECRET", "whsec_dummy_not_a_secret")
	t.Setenv("DATABASE_URL", scratchDSN)

	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	root := newRootCmd()
	root.SetContext(context.Background())
	root.SetArgs([]string{"provision", "--catalog-source", src})
	runErr := root.Execute()
	_ = w.Close()
	os.Stderr = old
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	_ = r.Close()

	if runErr == nil {
		t.Fatal("expected non-nil error (fail-closed) on the all-retired registry")
	}
	stderr := buf.String()
	if !strings.Contains(stderr, "plans_undecidable") {
		t.Fatalf("stderr missing class plans_undecidable; got %q", stderr)
	}
	if strings.Contains(stderr, "plans_source_unbound") {
		t.Fatalf("stderr carried plans_source_unbound — unreachable in the bound world; got %q", stderr)
	}

	// Zero flips, zero manifest writes, on the disposable scratch.
	db, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch for witness: %v", err)
	}
	defer func() { _ = db.Close() }()
	var flips int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.plans WHERE price_present`).Scan(&flips); err != nil {
		t.Fatalf("count price_present flips: %v", err)
	}
	if flips != 0 {
		t.Fatalf("price_present flipped on %d row(s) — zero flips required", flips)
	}
	var verified int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.plan_manifest WHERE status='verified'`).Scan(&verified); err != nil {
		t.Fatalf("count verified manifest rows: %v", err)
	}
	if verified != 0 {
		t.Fatalf("manifest carries %d verified row(s) — zero manifest writes required", verified)
	}
	t.Logf("all-retired dev-posture run refused with plans_undecidable; zero flips; zero verified manifest rows")
}
