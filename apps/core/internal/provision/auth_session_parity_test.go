package provision

// TKT-416b: the ticket-owned Go-first provenance gate for auth_sessions.
// It is hermetic: an unreachable DSN with no Ping, no network, no venue.
// The full family probe (TestTenantModelsParityWithTenantTemplate) is a
// DISCLOSED diagnostic with TKT-316o-owned findings; this test compares
// only the auth_sessions columns so the deliverable is checkable on its own.

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/testutil/ddlparity"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

func TestAuthSessionModelMatchesMigrationSQL(t *testing.T) {
	sqldb, err := sql.Open("pgx", unreachableDSN)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()

	table, modelCols, err := ddlparity.FromBun(db, (*models.AuthSession)(nil))
	if err != nil {
		t.Fatalf("ddlparity.FromBun(AuthSession): %v", err)
	}
	if table != "auth_sessions" {
		t.Fatalf("registered table = %q, want auth_sessions", table)
	}
	if _, ok := modelCols["tenant_id"]; ok {
		t.Fatal("auth_sessions must not carry a row-level tenant discriminator")
	}

	upPath := filepath.Join("..", "..", "migrations", "000070_auth_sessions.up.sql")
	upBytes, err := os.ReadFile(upPath)
	if err != nil {
		t.Fatalf("read %s: %v", upPath, err)
	}
	up := string(upBytes)
	sqlCatalog := ddlparity.NewCatalog()
	if err := sqlCatalog.Apply(up); err != nil {
		t.Fatalf("apply transcribed up migration: %v", err)
	}
	if _, ok := sqlCatalog.Tables["auth_sessions"]; !ok {
		t.Fatal("transcribed up migration did not define auth_sessions")
	}

	modelCatalog := ddlparity.NewCatalog()
	modelCatalog.Tables[table] = modelCols
	for _, difference := range ddlparity.Compare(modelCatalog.Select("auth_sessions"), sqlCatalog.Select("auth_sessions")) {
		t.Error(difference)
	}

	// The index descriptors are the single source for both runtime DDL and
	// the transcribed migration; every column list and uniqueness flag must
	// appear verbatim in the up pair.
	for _, idx := range models.AuthSessionIndexes {
		if idx.Table != "auth_sessions" {
			t.Errorf("AuthSessionIndexes table = %q, want auth_sessions", idx.Table)
			continue
		}
		if !strings.Contains(up, idx.Name) {
			t.Errorf("up migration is missing index name %q", idx.Name)
		}
		if !strings.Contains(up, idx.Columns) {
			t.Errorf("up migration is missing index column list %q", idx.Columns)
		}
		want := "CREATE INDEX"
		if idx.Unique {
			want = "CREATE UNIQUE INDEX"
		}
		if !strings.Contains(up, want) {
			t.Errorf("up migration is missing %q", want)
		}
	}

	downBytes, err := os.ReadFile(filepath.Join("..", "..", "migrations", "000070_auth_sessions.down.sql"))
	if err != nil {
		t.Fatalf("read down migration: %v", err)
	}
	if !strings.Contains(up, "WHY:") || !strings.Contains(string(downBytes), "WHY:") {
		t.Error("both migration halves must carry a WHY comment")
	}
	if !strings.Contains(string(downBytes), "DROP TABLE IF EXISTS tenant_template.auth_sessions") {
		t.Error("down migration must roll back the table")
	}
}
