package models

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// TestOpaqueRecordRegistersWithBun verifies the verifier-record
// model resolves into a Bun Table without tag errors, carries the
// public.opaque_records table name with a sub primary key, and
// renders DDL aligned with 000005_opaque_records.up.sql. DB-free
// (same unreachable-DSN pattern as TestPublicModelsRegisterWithBun).
func TestOpaqueRecordRegistersWithBun(t *testing.T) {
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()

	db := bun.NewDB(sqldb, pgdialect.New())
	db.RegisterModel((*OpaqueRecord)(nil))

	table := db.Table(indirectTypeOf((*OpaqueRecord)(nil)))
	if table == nil {
		t.Fatal("Bun did not register OpaqueRecord")
	}
	if table.Name != "public.opaque_records" {
		t.Errorf("table name = %q, want public.opaque_records", table.Name)
	}
	if len(table.PKs) == 0 {
		t.Errorf("OpaqueRecord has no primary key")
	}

	sub, ok := table.FieldMap["sub"]
	if !ok {
		t.Fatalf("Bun did not surface column %q (keys: %s)", "sub", fieldMapKeys(table))
	}
	if !sub.NotNull {
		t.Errorf("OpaqueRecord.Sub NotNull = false, want true (TEXT PRIMARY KEY)")
	}

	rec, ok := table.FieldMap["record"]
	if !ok {
		t.Fatalf("Bun did not surface column %q (keys: %s)", "record", fieldMapKeys(table))
	}
	if rec.UserSQLType != "bytea" {
		t.Errorf("OpaqueRecord.Record UserSQLType = %q, want bytea", rec.UserSQLType)
	}

	tid, ok := table.FieldMap["tenant_id"]
	if !ok {
		t.Fatalf("Bun did not surface column %q (keys: %s)", "tenant_id", fieldMapKeys(table))
	}
	if tid.UserSQLType != "uuid" {
		t.Errorf("OpaqueRecord.TenantID UserSQLType = %q, want uuid", tid.UserSQLType)
	}

	buf, err := db.NewCreateTable().Model((*OpaqueRecord)(nil)).AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("CreateTable AppendQuery: %v", err)
	}
	rendered := string(buf)
	for _, frag := range []string{`"sub"`, `"tenant_id"`, `"record"`, "PRIMARY KEY"} {
		if !strings.Contains(rendered, frag) {
			t.Errorf("CREATE TABLE SQL missing %q — got:\n%s", frag, rendered)
		}
	}
}

// TestOpaqueRecordInPublicModels pins the placement decision:
// the verifier-record model registers with the GLOBAL public set
// (TKT-052 membership precedent — cross-tenant-addressed by sub),
// not with the tenant-scoped set.
func TestOpaqueRecordInPublicModels(t *testing.T) {
	found := false
	for _, m := range PublicModels() {
		if typeNameOf(m) == "OpaqueRecord" {
			found = true
		}
	}
	if !found {
		t.Errorf("PublicModels must include OpaqueRecord (global public placement)")
	}
	for _, m := range TenantModels() {
		if typeNameOf(m) == "OpaqueRecord" {
			t.Errorf("TenantModels must NOT include OpaqueRecord (not tenant-scoped)")
		}
	}
	if got := OpaqueRecordPublicModels(); len(got) != 1 || typeNameOf(got[0]) != "OpaqueRecord" {
		t.Errorf("OpaqueRecordPublicModels must return exactly the OpaqueRecord model, got %v", got)
	}
}

// TestNoCredentialStringsInModelSources extends the P0
// no-credential-string rule to this slice's model file: only
// proof/record bytes cross the wire (auth.md §2), so the
// forbidden string must read zero here. Assembled at runtime so
// the test itself stays clean under the repo-wide `rg -i` gate.
func TestNoCredentialStringsInModelSources(t *testing.T) {
	needle := "pass" + "word" // forbidden server-side string; see above
	for _, name := range []string{"opaque_record.go"} {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", name, err)
		}
		if strings.Contains(strings.ToLower(string(raw)), needle) {
			t.Errorf("%s contains a forbidden credential string", name)
		}
	}
}
