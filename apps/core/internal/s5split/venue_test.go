package s5split

// Rehearsal venue harness (TKT-218b, Plan step 5).
//
// WHERE: the dedicated scratch Postgres named by CSPRNG_RLS_TEST_DATABASE_URL
// (armed with CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1 — the same armed pair
// as the RLS lane, no new env). Port 15432 is asserted on the DSN: a venue
// naming 5432 or a dev database refuses before anything runs (the STOP
// LINE — never fall back to the durable cluster or dev data).
//
// PER-PACKAGE VENUE (TKT-267): that env names the venue BASE (the shared
// scratch cluster), while the suite itself runs on its own fixed
// per-package database, derived from the base DSN by internal/testvenue
// and dropped-and-recreated from template1 at the start of every venue
// open (drop-at-start, the same discipline the internal/db pilot uses).
// The derivation replaces only the database path segment, so credentials,
// host, port, and the sslmode posture of the armed venue survive. What
// changes is the blast radius: this suite applies the FULL committed
// chain, so a partial venue or a failed demotion latch used to poison the
// shared csprngtest database for every other lane — now it poisons only
// csprngtest_internal_s5split, whose recovery is the next run's
// drop-and-recreate rather than a pod recycle. Failure to derive or
// recreate is fatal (testvenue fails loudly) — there is no silent
// fallback to the shared database.
//
// HOW BUILT: the COMMITTED chain from ../../migrations through the
// production bun/migrate wiring (the same wiring cmd/migrate uses, with
// the production ledger table schema_migrations) — never a hand-made
// schema. cmd/migrate itself cannot run here: its pgdriver refuses the
// cluster's SQL_ASCII encoding (house-rules, measured), while the
// pgx-stdio route this harness uses applies the chain (TKT-194
// precedent: 30 migrations on this cluster). The two RLS GUCs ride the
// DSN exactly like the RLS lane (nil-tenant + b1), because 000014 and
// 000027 abort without them.
//
// TWO PHASES: when the ledger lacks 000027 the chain applies in two
// phases — everything below 000027, then the fixture (with pre-erasure
// user_id values), then 000027 and the rest — so the demotion erasure
// fires ON the fixture and the suite proves it. When the ledger already
// carries 000027 (a re-run on a previously built venue) the chain
// applies in one catch-up pass and the fixture is seeded in
// post-erasure shape; the first run's recorded evidence is the
// erasure-fire proof, and every run still asserts the erasure holds.
//
// CLEANUP: every fixture row, tenant-schema, and tenant-directory row
// this harness creates is removed afterwards with a zero-residue
// assertion. The chain-built schema is per-package and disposable by
// construction (TKT-267): the per-package database is dropped and
// recreated empty from template1 at the start of the next venue open, so
// no residue survives a run and no other lane's venue can be harmed.

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/migrate"

	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/testvenue"
)

const (
	envVenueDSN = "CSPRNG_RLS_TEST_DATABASE_URL"
	envVenueArm = "CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL"

	s5MigrationsDir   = "../../migrations"
	s5LedgerTable     = "schema_migrations"
	s5ChainTenantGUC  = "00000000-0000-0000-0000-000000000000"
	s5ChainB1AdminGUC = "true"

	// s5VenuePkg is this suite's package identifier for internal/testvenue.
	// It is the only input to the fixed per-package database name
	// (csprngtest_internal_s5split), so the venue a run targets is a pure
	// function of a constant that is greppable in this file (TKT-267).
	s5VenuePkg = "internal/s5split"
)

// s5VenueDSN resolves the armed venue BASE DSN, asserts the 15432 port,
// and returns this suite's per-package DSN: the base DSN's database path
// segment replaced by the fixed per-package name, with that database
// dropped and recreated empty from template1 first (TKT-267).
//
// Drop-at-start is what makes reruns deterministic on the destructive
// chain: no rows, no ledger, and no partial-venue state survive from a
// previous run, and a latch the demotion latched dies with the database.
// The suite is serial-per-package (no t.Parallel in this package) — see
// testvenue's caveat on fixed names.
func s5VenueDSN(t *testing.T) string {
	t.Helper()
	raw, set := os.LookupEnv(envVenueDSN)
	if !set || strings.TrimSpace(raw) == "" {
		t.Fatalf("no rehearsal venue named — set %s and %s=1 (the disposable scratch Postgres on 15432); refusing to run with no venue", envVenueDSN, envVenueArm)
	}
	if os.Getenv(envVenueArm) != "1" {
		t.Fatalf("%s is set but %s != 1 — refusing to run without the explicit arm", envVenueDSN, envVenueArm)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("venue DSN does not parse: %v", err)
	}
	if u.Port() != "15432" {
		t.Fatalf("venue DSN names port %q, want 15432 — refusing (never 5432, never dev data)", u.Port())
	}
	if strings.Trim(u.Path, "/") == "" {
		t.Fatalf("venue DSN names no database — refusing")
	}
	// MustDropAndRecreate derives the per-package DSN from the armed base
	// and fails loudly (t.Fatalf) rather than falling back to the shared
	// database when the venue is unreachable or the per-package database
	// cannot be created.
	return testvenue.MustDropAndRecreate(t, raw, s5VenuePkg)
}

// s5ChainDSN attaches the two RLS GUCs as startup parameters (the RLS
// lane's route: unrecognised query parameters become pgx RuntimeParams,
// in force before the first statement).
func s5ChainDSN(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse venue DSN: %v", err)
	}
	q := u.Query()
	q.Set("app.current_tenant", s5ChainTenantGUC)
	q.Set("app.is_b1_admin", s5ChainB1AdminGUC)
	u.RawQuery = q.Encode()
	return u.String()
}

func openBun(t *testing.T, dsn string) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open %s: %v", redactVenueDSN(dsn), err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(context.Background()); err != nil {
		t.Fatalf("ping %s: %v — is the pgtest pod scheduled on 15432?", redactVenueDSN(dsn), err)
	}
	return db
}

func redactVenueDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return "unparseable-dsn"
	}
	if u.User != nil {
		if _, has := u.User.Password(); has {
			u.User = url.UserPassword(u.User.Username(), "REDACTED")
		}
	}
	return u.String()
}

// discoverChain reads the committed chain from disk.
func discoverChain(t *testing.T) migrate.MigrationSlice {
	t.Helper()
	abs, err := filepath.Abs(s5MigrationsDir)
	if err != nil {
		t.Fatalf("resolve %s: %v", s5MigrationsDir, err)
	}
	ms := migrate.NewMigrations(migrate.WithMigrationsDirectory(abs))
	if err := ms.Discover(os.DirFS(abs)); err != nil {
		t.Fatalf("discover chain in %s: %v", abs, err)
	}
	sorted := ms.Sorted()
	if len(sorted) == 0 {
		t.Fatalf("committed chain in %s is empty", abs)
	}
	return sorted
}

// ledgerHas000027 reports whether the venue already carries the demotion.
func ledgerHas000027(ctx context.Context, db *bun.DB) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.schema_migrations WHERE name LIKE '000027%'`).Scan(&n); err != nil {
		// A missing ledger table means nothing applied yet — not an error.
		if strings.Contains(err.Error(), "does not exist") {
			return false, nil
		}
		return false, err
	}
	return n != 0, nil
}

// applyChainSubset applies exactly the given migrations through the
// production migrator wiring with the production ledger table.
func applyChainSubset(t *testing.T, ctx context.Context, db *bun.DB, subset migrate.MigrationSlice) {
	t.Helper()
	ms := migrate.NewMigrations()
	for _, m := range subset {
		ms.Add(m)
	}
	m := migrate.NewMigrator(db, ms,
		migrate.WithTableName(s5LedgerTable),
		migrate.WithLocksTableName(s5LedgerTable+"_locks"),
	)
	if err := m.Init(ctx); err != nil {
		t.Fatalf("init migration ledger: %v", err)
	}
	group, err := m.Migrate(ctx)
	if err != nil {
		failed := "(unnamed)"
		if len(group.Migrations) > 0 {
			failed = group.Migrations[len(group.Migrations)-1].Name
		}
		t.Fatalf("apply chain subset (failed at %q): %v — venue is partial; recreate the pgtest pod for a clean rehearsal", failed, err)
	}
	if len(group.Migrations) > 0 {
		t.Logf("applied %d migration(s): %s ... %s", len(group.Migrations), group.Migrations[0].Name, group.Migrations[len(group.Migrations)-1].Name)
	}
}

// ensureChainPhase1 applies everything below 000027. It returns true
// when 000027 still needs applying (fresh-venue path: the caller seeds
// the pre-erasure fixture next, then calls ensureChainPhase2).
func ensureChainPhase1(t *testing.T, ctx context.Context, db *bun.DB) (needPhase2 bool) {
	t.Helper()
	has, err := ledgerHas000027(ctx, db)
	if err != nil {
		t.Fatalf("read 000027 ledger state: %v", err)
	}
	if has {
		// Re-run path: catch up anything pending (e.g. migrations newer
		// than the last build) in one pass.
		applyChainSubset(t, ctx, db, discoverChain(t))
		return false
	}
	var p1 migrate.MigrationSlice
	for _, m := range discoverChain(t) {
		if m.Name < "000027" {
			p1 = append(p1, m)
		}
	}
	if len(p1) == 0 {
		t.Fatalf("no migrations below 000027 — chain discovery is broken")
	}
	applyChainSubset(t, ctx, db, p1)
	return true
}

// ensureChainPhase2 applies 000027 and everything above it.
func ensureChainPhase2(t *testing.T, ctx context.Context, db *bun.DB) {
	t.Helper()
	var p2 migrate.MigrationSlice
	for _, m := range discoverChain(t) {
		if m.Name >= "000027" {
			p2 = append(p2, m)
		}
	}
	applyChainSubset(t, ctx, db, p2)
}

// assertVenuePosture fails closed unless the connecting role is
// NOSUPERUSER + NOBYPASSRLS (the RLS suite's assertion: RLS is inert
// for superuser/bypass roles, so a rehearsal on one proves nothing).
func assertVenuePosture(t *testing.T, ctx context.Context, db *bun.DB) {
	t.Helper()
	var isSuper, canBypass bool
	if err := db.QueryRowContext(ctx, `SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&isSuper, &canBypass); err != nil {
		t.Fatalf("measure venue role posture: %v", err)
	}
	if isSuper || canBypass {
		t.Fatalf("venue role is superuser=%v bypassrls=%v — refusing (isolation evidence from this venue would be vacuous)", isSuper, canBypass)
	}
}

// provisionSplitTenant inserts the tenant directory row and births its
// schema through the REAL birth path (models.EnsureTenantSchema — the
// same path production uses, never hand-written tenant DDL).
func provisionSplitTenant(t *testing.T, ctx context.Context, db *bun.DB, id uuid.UUID, slug string) {
	t.Helper()
	row := models.Tenant{
		ID:         id,
		Subdomain:  slug + ".csprng.app",
		Slug:       slug,
		Name:       "S5 split rehearsal " + slug,
		SchemaName: "tenant_" + slug,
		Status:     "active",
		Plan:       "starter",
	}
	if _, err := db.NewInsert().Model(&row).Exec(ctx); err != nil {
		t.Fatalf("insert tenant row %q: %v", slug, err)
	}
	if err := models.EnsureTenantSchema(ctx, db, slug); err != nil {
		t.Fatalf("birth tenant schema for %q: %v", slug, err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = db.NewRaw(`DELETE FROM public.tenants WHERE slug = ?`, slug).Exec(ctx)
		_, _ = db.NewRaw(`DROP SCHEMA IF EXISTS "tenant_` + slug + `" CASCADE`).Exec(ctx)
	})
}
