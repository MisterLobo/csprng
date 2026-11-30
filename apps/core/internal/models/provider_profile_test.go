package models

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/csprng/core/internal/testutil/ddlparity"
)

// TKT-050b hermetic tests for the provider-profile columns slice.
// Everything here runs without a database (Bun rendering + SQL-text
// catalog), mirroring availability_test.go's ddlparity pattern.
// Live-venue enforcement (column presence after EnsureTenantSchema,
// round-trip through the durable ProfileStore) lives in
// internal/authz/profile_bun_test.go.

// providerProfileChain lists the reviewed tenant-template migrations
// in numeric order — the whole chain, because later files ALTER tables
// created by earlier ones (000033 alters users from 000025; 000021
// alters availability_blocks from 000020) and catalog.Apply requires
// the unknown-table ALTER to fail loudly rather than silently skip.
// Select("providers") narrows the comparison to the one table this
// ticket owns.
func effectiveProvidersCatalog(t *testing.T) ddlparity.Catalog {
	t.Helper()
	catalog := ddlparity.NewCatalog()
	dir := filepath.Join("..", "..", "migrations")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read migrations dir: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".up.sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		contents, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if err := catalog.Apply(string(contents)); err != nil {
			t.Fatalf("apply %s to effective template catalog: %v", name, err)
		}
	}
	return catalog.Select("providers")
}

// TestProviderProfileColumnsParity is the TKT-050b model≡SQL gate: the
// extended Provider model must match the effective post-000041
// tenant_template.providers catalog in both directions (type,
// nullability, default, PK). A future column added to the model without
// a migration (or vice versa) fails here.
func TestProviderProfileColumnsParity(t *testing.T) {
	db := openRenderDB(t)
	table, columns, err := ddlparity.FromBun(db, (*Provider)(nil))
	if err != nil {
		t.Fatalf("model catalog for Provider: %v", err)
	}
	if table != "providers" {
		t.Fatalf("model Provider renders table %q, want %q", table, "providers")
	}
	modelCatalog := ddlparity.NewCatalog()
	modelCatalog.Tables[table] = columns
	sqlCatalog := effectiveProvidersCatalog(t)
	for _, difference := range ddlparity.Compare(modelCatalog, sqlCatalog) {
		t.Error(difference)
	}
}

// TestProviderProfileTenantModelsRegistered pins the landed
// registration: Provider is in TenantModels() (migration-policy §1
// stage 2 — no new entry was needed for the column add, and this test
// fails if the entry ever disappears).
func TestProviderProfileTenantModelsRegistered(t *testing.T) {
	for _, m := range TenantModels() {
		if reflect.TypeOf(m) == reflect.TypeOf((*Provider)(nil)) {
			return
		}
	}
	t.Error("(*Provider)(nil) is not registered in TenantModels()")
}

// TestProviderProfileColumnTypes pins the TKT-050b DDL types in
// Bun-rendered output: nullable TEXT for bio/avatar_url/timezone, JSONB
// NOT NULL DEFAULT '[]' for service_types (the Credentials idiom). The
// migration SQL was transcribed from this same rendering (plus the two
// disclosed edits in the 000041 header), so this test guards the
// transcription source.
func TestProviderProfileColumnTypes(t *testing.T) {
	db := openRenderDB(t)
	buf, err := db.NewCreateTable().Model((*Provider)(nil)).AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("CreateTable Provider: %v", err)
	}
	ddl := string(buf)
	for _, want := range []string{
		`"bio" TEXT`,
		`"avatar_url" TEXT`,
		`"service_types" JSONB NOT NULL DEFAULT '[]'`,
		`"timezone" TEXT`,
	} {
		if !strings.Contains(strings.ToUpper(ddl), strings.ToUpper(want)) {
			t.Errorf("Provider DDL missing %q — got:\n%s", want, ddl)
		}
	}
	// The three nullable profile strings must NOT be NOT NULL (nullzero
	// = not yet set); service_types must be (a new row has a set,
	// possibly empty).
	upper := strings.ToUpper(ddl)
	for _, col := range []string{`"bio" TEXT NOT NULL`, `"avatar_url" TEXT NOT NULL`, `"timezone" TEXT NOT NULL`} {
		if strings.Contains(upper, col) {
			t.Errorf("Provider DDL must not render %q (nullzero profile string) — got:\n%s", col, ddl)
		}
	}
}

// readProviderProfileMigration loads the 000041 up/down SQL. The
// relative path holds because this test runs with CWD = the models
// package dir.
func readProviderProfileMigration(t *testing.T) (up, down string) {
	t.Helper()
	dir := filepath.Join("..", "..", "migrations")
	upBytes, err := os.ReadFile(filepath.Join(dir, "000041_provider_profile_columns.up.sql"))
	if err != nil {
		t.Fatalf("read 000041 up.sql: %v", err)
	}
	downBytes, err := os.ReadFile(filepath.Join(dir, "000041_provider_profile_columns.down.sql"))
	if err != nil {
		t.Fatalf("read 000041 down.sql: %v", err)
	}
	return string(upBytes), string(downBytes)
}

// TestProviderProfileMigrationCarriesColumnsAndWhy pins the 000041
// file's contract: the WHY header, exactly the four profile ALTERs (no
// diff-engine noise — the slug-constraint and wrap-default artifacts
// are excluded per the header), no RLS policy, and the matching
// DROP COLUMN rollback.
func TestProviderProfileMigrationCarriesColumnsAndWhy(t *testing.T) {
	up, down := readProviderProfileMigration(t)
	for _, want := range []string{
		"000041_provider_profile_columns",
		"TKT-050b",
		"WHY",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("up.sql missing %q", want)
		}
	}
	upCount := 0
	for _, line := range strings.Split(up, "\n") {
		if strings.HasPrefix(line, "ALTER TABLE tenant_template.providers ADD COLUMN") {
			upCount++
		}
	}
	if upCount != 4 {
		t.Errorf("up.sql must carry exactly 4 profile ADD COLUMN statements, got %d", upCount)
	}
	downCount := 0
	for _, line := range strings.Split(down, "\n") {
		if strings.HasPrefix(line, "ALTER TABLE tenant_template.providers DROP COLUMN") {
			downCount++
		}
	}
	if downCount != 4 {
		t.Errorf("down.sql must carry exactly 4 profile DROP COLUMN statements, got %d", downCount)
	}
	// No RLS policy smuggled into the migration (isolation is the
	// schema-per-tenant boundary, enforced in Go).
	for _, banned := range []string{"CREATE POLICY", "ENABLE ROW LEVEL SECURITY"} {
		if strings.Contains(up, banned) {
			t.Errorf("up.sql must not contain %q (RLS-in-Go posture)", banned)
		}
	}
	// Diff-engine noise excluded: the slug unique constraint and the
	// wrap-default repairs are not this ticket's scope. Only
	// statement lines are checked — the header names the excluded
	// artifacts in prose, which must not trip the pin.
	for _, line := range strings.Split(up, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "ALTER TABLE") {
			continue
		}
		for _, banned := range []string{"providers_slug_key", "SET DEFAULT"} {
			if strings.Contains(trimmed, banned) {
				t.Errorf("up.sql statement carries the excluded diff artifact %q: %s", banned, trimmed)
			}
		}
		if !strings.Contains(trimmed, "ADD COLUMN") {
			t.Errorf("up.sql statement is not a profile ADD COLUMN (diff noise?): %s", trimmed)
		}
	}
}
