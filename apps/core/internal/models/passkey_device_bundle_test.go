package models

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/csprng/core/internal/testutil/ddlparity"
)

// TestPasskeyDeviceBundleModelParity is the TKT-404c deliverable-scoped
// model≡SQL gate for passkey_device_bundles. It compares the registered Bun
// model with its own rendered migration only, so a sibling lane's drift
// cannot block this child, and it is hermetic: ddlparity reads SQL from
// disk and Bun's reflected metadata needs no DSN or live Postgres.
func TestPasskeyDeviceBundleModelParity(t *testing.T) {
	db := openRenderDB(t)
	table, columns, err := ddlparity.FromBun(db, (*PasskeyDeviceBundle)(nil))
	if err != nil {
		t.Fatalf("model catalog for PasskeyDeviceBundle: %v", err)
	}
	if table != "passkey_device_bundles" {
		t.Fatalf("model PasskeyDeviceBundle renders table %q, want %q", table, "passkey_device_bundles")
	}
	modelCatalog := ddlparity.NewCatalog()
	modelCatalog.Tables[table] = columns

	const upSQL = "000069_passkey_device_bundles.up.sql"
	contents, err := os.ReadFile(filepath.Join("..", "..", "migrations", upSQL))
	if err != nil {
		t.Fatalf("read %s: %v", upSQL, err)
	}
	sqlCatalog := ddlparity.NewCatalog()
	if err := sqlCatalog.Apply(string(contents)); err != nil {
		t.Fatalf("apply %s to effective template catalog: %v", upSQL, err)
	}
	for _, difference := range ddlparity.Compare(modelCatalog, sqlCatalog) {
		t.Errorf("%s model≡SQL: %v", upSQL, difference)
	}
}
