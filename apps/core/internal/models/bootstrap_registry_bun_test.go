package models

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// TestBootstrapRecordBunJTIUniquenessSingleSource is the TKT-086
// convergence regression guard.
//
// Mechanism (verified against bun v1.2.18 sources in the module cache
// and the stray artifact
// apps/core/internal/server/20260914072110_public_auto.up.sql):
//
//   - The versioned migration
//     apps/core/migrations/000008_bootstrap_registry.up.sql declares
//     `jti TEXT PRIMARY KEY NOT NULL` — exactly ONE uniqueness source
//     (Postgres backs the PK with the unique btree
//     `bootstrap_sessions_pkey`).
//   - The bun model declared `jti` as `pk,notnull,unique`, i.e. TWO
//     uniqueness sources. Bun's model inspector turns the bare `unique`
//     tag into an unnamed `Unique{Columns:[jti]}` desired-state entry
//     (migrate/sqlschema/inspector.go:162-178), while the pgdialect DB
//     inspector only reports `pg_constraint` rows with `contype = 'u'`
//     as unique constraints (dialect/pgdialect/inspector.go:238) — the
//     PK (`contype = 'p'`) is never listed there. `Unique.Equals`
//     compares column sets only (migrate/sqlschema/database.go:120),
//     so want={[jti]} vs got={} always mismatches and the detector
//     emits `AddUniqueConstraintOp` on every plan
//     (migrate/diff.go:180-191).
//   - pgdialect synthesises the constraint name `<table>_<cols>_key`
//     for unnamed uniques (dialect/pgdialect/alter_table.go:151),
//     producing byte-for-byte the observed perpetual diff:
//     `ALTER TABLE "public"."bootstrap_sessions" ADD CONSTRAINT
//     "bootstrap_sessions_jti_key" UNIQUE (jti);`
//     The reverse op carries the empty Name, hence the corrupt DOWN
//     (`DROP CONSTRAINT "";` — alter_table.go:59 + operations.go:208).
//
// The fix is to declare jti uniqueness exactly once: the PK tag alone.
// A Postgres PRIMARY KEY already enforces uniqueness (TKT-080 replay
// protection is intact), and dropping the redundant `unique` tag makes
// the model's desired state identical to the 000008 shape, so dev
// AutoMigrate plans an empty diff on a converged DB.
//
// This test is DB-free (same unreachable-DSN pattern as
// TestPublicModelsRegisterWithBun): it exercises bun's reflection
// pipeline and asserts the model contributes zero `table.Unique`
// entries for jti while keeping it the PK, plus that the rendered
// CREATE TABLE carries PRIMARY KEY and no separate UNIQUE token.
func TestBootstrapRecordBunJTIUniquenessSingleSource(t *testing.T) {
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()

	db := bun.NewDB(sqldb, pgdialect.New())
	db.RegisterModel((*BootstrapRecordBun)(nil))

	table := db.Table(indirectTypeOf((*BootstrapRecordBun)(nil)))
	if table == nil {
		t.Fatal("Bun did not register BootstrapRecordBun")
	}

	// (1) jti must exist and be NOT NULL, matching
	// `jti TEXT PRIMARY KEY NOT NULL` in 000008.
	field, ok := table.FieldMap["jti"]
	if !ok {
		t.Fatalf("Bun did not surface column %q on BootstrapRecordBun (FieldMap keys: %s)",
			"jti", fieldMapKeys(table))
	}
	if !field.NotNull {
		t.Error("BootstrapRecordBun.jti NotNull = false, want true (column is NOT NULL since 000008)")
	}

	// (2) jti must be the primary key — the single uniqueness source
	// that enforces TKT-080 replay protection.
	foundPK := false
	for _, pk := range table.PKs {
		if pk.Name == "jti" {
			foundPK = true
			break
		}
	}
	if !foundPK {
		t.Error("BootstrapRecordBun.jti is not the primary key (PK is the required uniqueness enforcer; see TKT-080)")
	}

	// (3) jti must NOT appear in Table.Unique: a redundant `unique`
	// tag is what feeds AutoMigrate its phantom
	// `bootstrap_sessions_jti_key` ADD CONSTRAINT diff on every boot
	// (TKT-086). The PK already implies uniqueness.
	for name, fields := range table.Unique {
		for _, f := range fields {
			if f.Name == "jti" {
				t.Errorf("BootstrapRecordBun.jti has a redundant UNIQUE declaration (Table.Unique[%q]) — "+
					"remove the `unique` bun tag, the PK already enforces uniqueness (TKT-086)", name)
			}
		}
	}

	// (4) Belt-and-braces: the rendered CREATE TABLE must carry
	// PRIMARY KEY for jti and no separate UNIQUE token, so the
	// desired state matches the 000008 DDL shape exactly.
	buf, err := db.NewCreateTable().Model((*BootstrapRecordBun)(nil)).AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("CreateTable AppendQuery: %v", err)
	}
	ddl := string(buf)
	if !strings.Contains(strings.ToUpper(ddl), "PRIMARY KEY") {
		t.Errorf("CREATE TABLE SQL missing PRIMARY KEY — got:\n%s", ddl)
	}
	if strings.Contains(strings.ToUpper(ddl), "UNIQUE") {
		t.Errorf("CREATE TABLE SQL carries a redundant UNIQUE token (phantom AutoMigrate diff source; TKT-086) — got:\n%s", ddl)
	}
}

// TestPublicModelsIncludesBootstrapRecord is a structural guard: the
// bootstrap-record model must show up in PublicModels() so AutoMigrate
// against the public default schema creates public.bootstrap_sessions
// in the same AutoMigrate call. If a future change to PublicModels()
// accidentally drops it, this test fails loudly (TKT-190; the TKT-080
// model landed without registration, so AutoMigrate-managed DBs never
// created the table). The sibling test above cannot catch that — it
// registers the model locally, so it passes while the production list
// stays empty.
//
// This is the twin of TestPublicModelsIncludesIdempotency (TKT-176,
// commit 96e288c) — same defect, same shape, different table.
func TestPublicModelsIncludesBootstrapRecord(t *testing.T) {
	publicSet := make(map[string]bool)
	for _, m := range PublicModels() {
		publicSet[typeNameOf(m)] = true
	}
	if !publicSet["BootstrapRecordBun"] {
		t.Errorf("PublicModels() missing %q — AutoMigrate would skip the table", "BootstrapRecordBun")
	}
}
