package main

// Sentinel-venue tests for TKT-231: --migrations-dir / CSPRNG_MIGRATIONS_DIR
// scoping, and the ordered one/up-to subcommands. These run the REAL migrate
// binary against a scratch PostgreSQL venue named by the developer via
// CSPRNG_MIGRATE_TEST_DATABASE_URL. There is NO default venue: the suite
// fails closed (no silent fall-back to the durable cluster), mirroring the
// TKT-129 RLS-suite contract with one deliberate deviation — when the env
// var is unset the test SKIPS (loud message) instead of failing, so the
// hermetic core:test gate (apps/core/scripts/test.sh, which does not arm
// this variable) is not turned red by the absence of a named venue. When
// the variable IS set, every failure is t.Fatal, never a skip.

import (
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// The blank import above registers "pgx" — the SAME driver cmd/migrate
// opens in production (TKT-233). The suite used to open pgdriver's "pg",
// which meant it exercised different wiring from the command it guards and
// could not reach a non-UTF8 venue at all: pgdriver refuses to finish a
// connection whose server reports client_encoding != UTF8
// (pgdriver@v1.2.18/proto.go:1140-1166). Every sql.Open below therefore
// names "pgx".

const migrateVenueEnv = "CSPRNG_MIGRATE_TEST_DATABASE_URL"

func migrateVenueDSN(t *testing.T) string {
	t.Helper()
	raw := os.Getenv(migrateVenueEnv)
	if raw == "" {
		t.Skipf("%s not set — skipping the TKT-231 sentinel venue suite; set it to a scratch-venue DSN (never the durable 5432 cluster, never the csprngtest venue) to run it", migrateVenueEnv)
	}
	db, err := sql.Open("pgx", raw)
	if err != nil {
		t.Fatalf("%s is malformed (%v)", migrateVenueEnv, err)
	}
	if err := db.Ping(); err != nil {
		t.Fatalf("%s is set but unreachable (%v) — provision the scratch venue and re-run; NOTHING was applied", migrateVenueEnv, err)
	}
	_ = db.Close()
	return raw
}

// resetMigrationVenue returns the scratch database to a pristine, pre-chain
// state: the public schema is dropped and recreated, and every tenant_*
// schema 000001 may have created is dropped. The connecting role owns the
// database, so it holds the needed rights on its own objects.
func resetMigrationVenue(t *testing.T, dsn string) {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open venue: %v", err)
	}
	defer db.Close()
	stmts := []string{
		`DROP SCHEMA IF EXISTS public CASCADE`,
		`CREATE SCHEMA public`,
	}
	// Drop any tenant_* schemas a prior run created. Guard EXISTS because
	// schemas may be absent on the first reset.
	rows, err := db.Query(`SELECT nspname FROM pg_namespace WHERE nspname LIKE 'tenant%'`)
	if err != nil {
		t.Fatalf("list tenant schemas: %v", err)
	}
	var schemas []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			t.Fatalf("scan schema: %v", err)
		}
		schemas = append(schemas, s)
	}
	rows.Close()
	for _, s := range schemas {
		stmts = append(stmts, fmt.Sprintf(`DROP SCHEMA IF EXISTS %q CASCADE`, s))
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("reset venue (%s): %v", q, err)
		}
	}
}

// copyMigrationFiles copies the named migration basenames (without the
// .up.sql/.down.sql suffix) from the real chain into a scratch directory,
// so a scoped run against that directory cannot leak into the full chain.
func copyMigrationFiles(t *testing.T, names ...string) string {
	t.Helper()
	src := filepath.Join("..", "..", "migrations")
	dst := t.TempDir()
	for _, n := range names {
		for _, ext := range []string{".up.sql", ".down.sql"} {
			b, err := os.ReadFile(filepath.Join(src, n+ext))
			if err != nil {
				t.Fatalf("read %s: %v", n+ext, err)
			}
			if err := os.WriteFile(filepath.Join(dst, n+ext), b, 0o600); err != nil {
				t.Fatalf("write %s: %v", n+ext, err)
			}
		}
	}
	return dst
}

// runMigrateBinary executes the built migrate binary with a sanitised
// environment: DATABASE_URL points at the scratch venue, and
// CSPRNG_MIGRATIONS_DIR is inherited only when the test sets it
// explicitly (extraEnv entries "KEY=VALUE").
func runMigrateBinary(t *testing.T, dsn string, args ...string) (string, int, error) {
	t.Helper()
	return runMigrateBinaryEnv(t, dsn, nil, args...)
}

func runMigrateBinaryEnv(t *testing.T, dsn string, extraEnv []string, args ...string) (string, int, error) {
	t.Helper()
	bin := buildBinary(t, "./cmd/migrate")
	cmd := exec.Command(bin, args...)
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "DATABASE_URL=" + dsn}
	return runBinaryWith(t, cmd, env, extraEnv)
}

func runBinaryWith(t *testing.T, cmd *exec.Cmd, env, extraEnv []string) (string, int, error) {
	t.Helper()
	cmd.Env = append(env, extraEnv...)
	out, err := cmd.CombinedOutput()
	exit := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exit = ee.ExitCode()
		} else {
			t.Fatalf("run binary: %v", err)
		}
	}
	return string(out), exit, nil
}

func schemaMigrationRowCount(t *testing.T, dsn string) int {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	return n
}

func tableExists(t *testing.T, dsn string, table string) bool {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	var reg *string
	if err := db.QueryRow(`SELECT to_regclass($1)`, table).Scan(&reg); err != nil {
		t.Fatalf("to_regclass(%s): %v", table, err)
	}
	return reg != nil
}

// TestMigrateUpScopesToMigrationsDirFlag is the TKT-192-defect regression
// pin: a --migrations-dir pointing at a 1-file prefix must apply exactly
// that migration and must NOT leak into the full on-disk chain.
func TestMigrateUpScopesToMigrationsDirFlag(t *testing.T) {
	dsn := migrateVenueDSN(t)
	resetMigrationVenue(t, dsn)
	prefix := copyMigrationFiles(t, "000001_init")
	out, code, err := runMigrateBinary(t, dsn, "up", "--migrations-dir", prefix)
	t.Logf("out:\n%s", out)
	if code != 0 || err != nil {
		t.Fatalf("up --migrations-dir: exit %d: %v", code, err)
	}
	if got := schemaMigrationRowCount(t, dsn); got != 1 {
		t.Errorf("schema_migrations rows = %d, want 1 (prefix scoping leaked)", got)
	}
	if tableExists(t, dsn, "public.opaque_records") {
		t.Errorf("public.opaque_records exists after a 1-file scoped run — the scoped run leaked into the chain")
	}
}

// TestMigrateUpScopesToMigrationsDirEnv proves the env-var route also
// scopes `up` (the only route that worked pre-TKT-231).
func TestMigrateUpScopesToMigrationsDirEnv(t *testing.T) {
	dsn := migrateVenueDSN(t)
	resetMigrationVenue(t, dsn)
	prefix := copyMigrationFiles(t, "000001_init")
	out, code, err := runMigrateBinaryEnv(t, dsn, []string{"CSPRNG_MIGRATIONS_DIR=" + prefix}, "up")
	t.Logf("out:\n%s", out)
	if code != 0 || err != nil {
		t.Fatalf("up with CSPRNG_MIGRATIONS_DIR: exit %d: %v", code, err)
	}
	if got := schemaMigrationRowCount(t, dsn); got != 1 {
		t.Errorf("schema_migrations rows = %d, want 1", got)
	}
	if tableExists(t, dsn, "public.opaque_records") {
		t.Errorf("leak: public.opaque_records exists")
	}
}

// TestMigrateStatusScopesToMigrationsDirFlag proves `status` is scoped too:
// against an untouched database, pending must list exactly the prefix dir's
// files, not the full chain.
func TestMigrateStatusScopesToMigrationsDirFlag(t *testing.T) {
	dsn := migrateVenueDSN(t)
	resetMigrationVenue(t, dsn)
	prefix := copyMigrationFiles(t, "000001_init", "000002_tenant_slug")
	out, code, err := runMigrateBinary(t, dsn, "status", "--migrations-dir", prefix)
	t.Logf("out:\n%s", out)
	if code != 0 || err != nil {
		t.Fatalf("status: exit %d: %v", code, err)
	}
	if !strings.Contains(out, "pending (2)") {
		t.Errorf("status --migrations-dir did not scope to the 2-file prefix:\n%s", out)
	}
}

// TestMigrateDownScopesToMigrationsDirFlag proves `down` is scoped: after
// applying a 2-file prefix, rolling back with --migrations-dir leaves the
// first migration applied and only removes the second.
func TestMigrateDownScopesToMigrationsDirFlag(t *testing.T) {
	dsn := migrateVenueDSN(t)
	resetMigrationVenue(t, dsn)
	prefix := copyMigrationFiles(t, "000001_init", "000002_tenant_slug")
	// Apply each file via `one` so each lands in its OWN migration group;
	// `up` puts both in one group, and `down` rolls back the whole group.
	if out, code, _ := runMigrateBinary(t, dsn, "one", "000001_init", "--migrations-dir", prefix); code != 0 {
		t.Fatalf("one 000001: exit %d: %s", code, out)
	}
	if out, code, _ := runMigrateBinary(t, dsn, "one", "000002_tenant_slug", "--migrations-dir", prefix); code != 0 {
		t.Fatalf("one 000002: exit %d: %s", code, out)
	}
	if got := schemaMigrationRowCount(t, dsn); got != 2 {
		t.Fatalf("rows after 2 ones = %d, want 2", got)
	}
	out, code, err := runMigrateBinary(t, dsn, "down", "--migrations-dir", prefix)
	t.Logf("out:\n%s", out)
	if code != 0 || err != nil {
		t.Fatalf("down: exit %d: %v", code, err)
	}
	if got := schemaMigrationRowCount(t, dsn); got != 1 {
		t.Errorf("rows after scoped down = %d, want 1", got)
	}
}

// TestMigrateFreshScopesToMigrationsDirFlag proves `fresh` is scoped: it
// must re-apply only the prefix, not the full chain.
func TestMigrateFreshScopesToMigrationsDirFlag(t *testing.T) {
	dsn := migrateVenueDSN(t)
	resetMigrationVenue(t, dsn)
	prefix := copyMigrationFiles(t, "000001_init", "000002_tenant_slug")
	out, code, err := runMigrateBinary(t, dsn, "fresh", "--migrations-dir", prefix)
	t.Logf("out:\n%s", out)
	if code != 0 || err != nil {
		t.Fatalf("fresh: exit %d: %v", code, err)
	}
	if got := schemaMigrationRowCount(t, dsn); got != 2 {
		t.Errorf("rows after scoped fresh = %d, want 2", got)
	}
	if tableExists(t, dsn, "public.opaque_records") {
		t.Errorf("leak: public.opaque_records exists after scoped fresh")
	}
}

// TestMigrateOneRefusesNonNextMigration exercises the ordering guard:
// naming the third migration while the second is pending must refuse.
func TestMigrateOneRefusesNonNextMigration(t *testing.T) {
	dsn := migrateVenueDSN(t)
	resetMigrationVenue(t, dsn)
	triple := copyMigrationFiles(t, "000001_init", "000002_tenant_slug", "000003_rbac_membership")
	if out, code, _ := runMigrateBinary(t, dsn, "one", "000001_init", "--migrations-dir", triple); code != 0 {
		t.Fatalf("one 000001: exit %d: %s", code, out)
	}
	// now only 000001 is applied; 000002 is the next pending
	if got := schemaMigrationRowCount(t, dsn); got != 1 {
		t.Fatalf("rows = %d, want 1", got)
	}
	out, code, _ := runMigrateBinary(t, dsn, "one", "000003_rbac_membership", "--migrations-dir", triple)
	t.Logf("out:\n%s", out)
	if code == 0 {
		t.Errorf("one 000003 while 000002 pending: exit 0, want refusal")
	}
	if got := schemaMigrationRowCount(t, dsn); got != 1 {
		t.Errorf("rows after refused one = %d, want 1", got)
	}
	out, code, err := runMigrateBinary(t, dsn, "one", "000002_tenant_slug", "--migrations-dir", triple)
	t.Logf("out:\n%s", out)
	if code != 0 || err != nil {
		t.Fatalf("one 000002 (next pending): exit %d", code)
	}
	if got := schemaMigrationRowCount(t, dsn); got != 2 {
		t.Errorf("rows after one 000002 = %d, want 2", got)
	}
	// Re-applying an already-applied name must also refuse and add no rows.
	out, code, _ = runMigrateBinary(t, dsn, "one", "000002_tenant_slug", "--migrations-dir", triple)
	t.Logf("out:\n%s", out)
	if code == 0 {
		t.Errorf("one 000002 (already applied): exit 0, want refusal")
	}
	if got := schemaMigrationRowCount(t, dsn); got != 2 {
		t.Errorf("rows after re-one = %d, want 2", got)
	}
}

// TestMigrateUpToStopsAfterNamedFile exercises `up-to`: from a clean
// database it must apply exactly 000001..000003 and stop.
func TestMigrateUpToStopsAfterNamedFile(t *testing.T) {
	dsn := migrateVenueDSN(t)
	resetMigrationVenue(t, dsn)
	five := copyMigrationFiles(t, "000001_init", "000002_tenant_slug", "000003_rbac_membership", "000004_tenant_slug_notnull", "000005_opaque_records")
	out, code, err := runMigrateBinary(t, dsn, "up-to", "000003_rbac_membership", "--migrations-dir", five)
	t.Logf("out:\n%s", out)
	if code != 0 || err != nil {
		t.Fatalf("up-to: exit %d: %v", code, err)
	}
	if got := schemaMigrationRowCount(t, dsn); got != 3 {
		t.Errorf("rows after up-to 000003 = %d, want 3", got)
	}
	if tableExists(t, dsn, "public.opaque_records") {
		t.Errorf("leak: public.opaque_records exists — up-to did not stop after 000003")
	}
}

// TestMigrateOneUnknownName errors cleanly on a name with no matching file.
func TestMigrateOneUnknownName(t *testing.T) {
	dsn := migrateVenueDSN(t)
	resetMigrationVenue(t, dsn)
	prefix := copyMigrationFiles(t, "000001_init", "000002_tenant_slug")
	out, code, _ := runMigrateBinary(t, dsn, "one", "000099_nope", "--migrations-dir", prefix)
	t.Logf("out:\n%s", out)
	if code == 0 {
		t.Errorf("one 000099_nope: exit 0, want refusal")
	}
}
