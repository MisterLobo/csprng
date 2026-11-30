package provision

// TKT-416e: the ticket-owned Go-first provenance gate for the durable
// rotation-state table. Hermetic: an unreachable DSN with no Ping, no
// network and no venue. The full family probe
// (TestTenantModelsParityWithTenantTemplate) also applies this migration
// from its explicit reviewed chain; this test isolates the new table so a
// deliverable is checkable on its own.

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

func TestAuthRefreshFamilyModelMatchesMigrationSQL(t *testing.T) {
	sqldb, err := sql.Open("pgx", unreachableDSN)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()

	table, modelCols, err := ddlparity.FromBun(db, (*models.AuthRefreshFamily)(nil))
	if err != nil {
		t.Fatalf("ddlparity.FromBun(AuthRefreshFamily): %v", err)
	}
	if table != "auth_refresh_family" {
		t.Fatalf("registered table = %q, want auth_refresh_family", table)
	}
	// The rotation ledger carries opaque identifiers only. A second
	// identity store or a device hint here would break ADR-025/017b D5.
	for _, forbidden := range []string{"tenant_id", "sub", "user_agent", "last_ip"} {
		if _, ok := modelCols[forbidden]; ok {
			t.Errorf("auth_refresh_family must not carry %q", forbidden)
		}
	}
	registered := false
	for _, model := range models.TenantModels() {
		if _, ok := model.(*models.AuthRefreshFamily); ok {
			registered = true
			break
		}
	}
	if !registered {
		t.Fatal("AuthRefreshFamily is not registered in TenantModels()")
	}

	upPath := filepath.Join("..", "..", "migrations", "000072_auth_refresh_family.up.sql")
	upBytes, err := os.ReadFile(upPath)
	if err != nil {
		t.Fatalf("read %s: %v", upPath, err)
	}
	up := string(upBytes)
	sqlCatalog := ddlparity.NewCatalog()
	if err := sqlCatalog.Apply(up); err != nil {
		t.Fatalf("apply transcribed up migration: %v", err)
	}
	if _, ok := sqlCatalog.Tables["auth_refresh_family"]; !ok {
		t.Fatal("transcribed up migration did not define auth_refresh_family")
	}

	modelCatalog := ddlparity.NewCatalog()
	modelCatalog.Tables[table] = modelCols
	for _, difference := range ddlparity.Compare(modelCatalog.Select("auth_refresh_family"), sqlCatalog.Select("auth_refresh_family")) {
		t.Error(difference)
	}

	// The index descriptors are the single source for both runtime DDL and
	// the transcribed migration; every name and column list must appear
	// verbatim in the up pair.
	for _, idx := range models.AuthRefreshFamilyIndexes {
		if idx.Table != "auth_refresh_family" {
			t.Errorf("AuthRefreshFamilyIndexes table = %q, want auth_refresh_family", idx.Table)
			continue
		}
		if !strings.Contains(up, idx.Name) {
			t.Errorf("up migration is missing index name %q", idx.Name)
		}
		if !strings.Contains(up, idx.Columns) {
			t.Errorf("up migration is missing index column list %q", idx.Columns)
		}
	}

	downBytes, err := os.ReadFile(filepath.Join("..", "..", "migrations", "000072_auth_refresh_family.down.sql"))
	if err != nil {
		t.Fatalf("read down migration: %v", err)
	}
	if !strings.Contains(up, "WHY:") || !strings.Contains(string(downBytes), "WHY:") {
		t.Error("both migration halves must carry a WHY comment")
	}
	if !strings.Contains(string(downBytes), "DROP TABLE IF EXISTS tenant_template.auth_refresh_family") {
		t.Error("down migration must roll back the table")
	}
}
