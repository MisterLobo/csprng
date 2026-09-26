package models

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// TKT-141 Slice 2 (ADR-025:51, :69, :112): the platform-global pending
// row that hosts a B1 first-admin pre-provisioning invite.
//
// The gates here are about SHAPE DISCIPLINE, because this table's whole
// reason to exist is a set of prohibitions: it is platform-global (no
// tenant_id), email-only (no user id, no credential, no `sub`), and
// carry-less of consumed state (destroyed at accept, so no accepted_at
// column exists to drift).

// openUnreachableDB returns a *sql.DB on an unreachable DSN. Bun only
// touches it through reflection, which never connects — the same trick
// models_test.go and the other model gates use.
func openUnreachableDB(t *testing.T) *sql.DB {
	t.Helper()
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = sqldb.Close() })
	return sqldb
}

// readMigration reads one reviewed migration by filename.
func readMigration(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join("..", "..", "migrations", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(data)
}

// TestPendingAdminInviteRegistered pins the table into PublicModels()
// and its reflected shape: the columns the issuance door writes, the two
// UNIQUEs (the lookup tag and the bearer token), and the ABSENCES the
// ADR requires.
func TestPendingAdminInviteRegistered(t *testing.T) {
	db := bun.NewDB(openUnreachableDB(t), pgdialect.New())
	db.RegisterModel(PublicModels()...)

	var found bool
	for _, m := range PublicModels() {
		if typeNameOf(m) == "PendingAdminInvite" {
			found = true
		}
	}
	if !found {
		t.Fatalf("PendingAdminInvite must be registered in PublicModels()")
	}

	table := db.Table(indirectTypeOf((*PendingAdminInvite)(nil)))
	if table == nil {
		t.Fatal("Bun did not register PendingAdminInvite")
	}
	// The tag carries the schema, matching the migration's
	// `public.pending_admin_invites` (like the other public models).
	if table.Name != "public.pending_admin_invites" {
		t.Errorf("table name = %q, want public.pending_admin_invites", table.Name)
	}
	if len(table.PKs) == 0 {
		t.Fatal("PendingAdminInvite must have a primary key")
	}

	// The columns that must exist.
	for _, col := range []string{
		"id", "tenant_slug", "email", "email_lookup", "encrypted_email",
		"role", "token", "expires_at", "created_by", "created_at",
	} {
		if _, ok := table.FieldMap[col]; !ok {
			t.Errorf("missing column %q", col)
		}
	}
	// The columns that must NOT exist — each one would re-create a
	// linkage or a consumed-state authority the ADR forbids.
	for _, banned := range []string{
		"user_id",      // no identity reference (the row is email-only)
		"tenant_id",    // platform-global; a UUID would dangle pre-provisioning
		"sub",          // no login identifier
		"record",       // no verifier
		"accepted_at",  // the row is DESTROYED at accept, not marked
		"accepted_by",  // ditto
		"display_name", // profile data is tenant-side
	} {
		if _, ok := table.FieldMap[banned]; ok {
			t.Errorf("column %q must not exist on the pending-invite table (ADR-025:51)", banned)
		}
	}
	// UNIQUE on the lookup tag and on the token: a capability resolves to
	// exactly one row, and one email carries one pending invite. Bun
	// records per-table UNIQUE groups (tag `unique`), so assert the
	// membership rather than a per-field flag.
	uniqueColumns := map[string]bool{}
	for _, fields := range table.Unique {
		for _, field := range fields {
			uniqueColumns[field.Name] = true
		}
	}
	for _, col := range []string{"email_lookup", "token"} {
		if !uniqueColumns[col] {
			t.Errorf("column %q must be UNIQUE (table UNIQUE groups: %v)", col, table.Unique)
		}
	}
	// tenant_slug addresses a tenant that may not exist yet, so the
	// relation is LOGICAL: the model declares no `rel:` / `table:` tag, so
	// Bun must have registered no relations at all for this table.
	if len(table.Relations) != 0 {
		t.Errorf("pending-invite table must declare no ORM relations (no FK, no m2m), got %v", table.Relations)
	}
	// expires_at is NOT NULL with NO default: a first-admin capability is
	// time-bounded, and the adapter supplies the TTL explicitly rather
	// than letting a forgotten field become an unbounded seat.
	expires := table.FieldMap["expires_at"]
	if expires == nil || !expires.NotNull {
		t.Fatalf("expires_at must be NOT NULL")
	}
	if expires.SQLDefault != "" {
		t.Errorf("expires_at must carry no SQL default (the adapter sets the TTL), got %q", expires.SQLDefault)
	}
}

// TestPendingAdminInviteMatchesMigrationSQL is the model≡SQL drift gate
// for this table (migration-policy §1: "Model fields must match SQL
// columns exactly. Drift between models/*.go and migrations/*.sql is a
// bug"). It asserts the reviewed 000026 DDL declares exactly the
// reflected columns with the same type and nullability, and that the
// down-migration drops the table.
func TestPendingAdminInviteMatchesMigrationSQL(t *testing.T) {
	up := readMigration(t, "000026_pending_admin_invites.up.sql")
	if !strings.Contains(up, "CREATE TABLE IF NOT EXISTS public.pending_admin_invites") {
		t.Fatal("000026 must create public.pending_admin_invites (idempotent form)")
	}
	// The columns the model promises, with their DDL lines. A missing
	// line, a renamed column, or a retyped column fails here.
	for _, want := range []string{
		"id              UUID PRIMARY KEY DEFAULT gen_random_uuid()",
		"tenant_slug     TEXT NOT NULL",
		"email           TEXT NOT NULL",
		"email_lookup    TEXT UNIQUE",
		"encrypted_email BYTEA",
		"role            TEXT NOT NULL",
		"token           TEXT NOT NULL UNIQUE",
		"expires_at      TIMESTAMPTZ NOT NULL",
		"created_by      UUID",
		"created_at      TIMESTAMPTZ NOT NULL DEFAULT now()",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("000026 DDL missing the reviewed line %q (model≡SQL drift)", want)
		}
	}
	// The prohibition set, asserted on the STATEMENT (not the header,
	// which discusses the pins in prose): no identity, no tenant_id, no
	// consumed-state columns, no FK.
	lowerUp := strings.ToLower(up)
	stmt := lowerUp[strings.LastIndex(lowerUp, "create table"):]
	for _, banned := range []string{
		"user_id", "tenant_id uuid", " sub ", "accepted_at", "accepted_by", "references",
	} {
		if strings.Contains(stmt, banned) {
			t.Errorf("000026 DDL must not contain %q (ADR-025:51 shape pins)", banned)
		}
	}
	down := readMigration(t, "000026_pending_admin_invites.down.sql")
	if !strings.Contains(down, "DROP TABLE IF EXISTS public.pending_admin_invites") {
		t.Errorf("000026 down must drop public.pending_admin_invites")
	}
}
