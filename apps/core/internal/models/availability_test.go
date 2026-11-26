package models

import (
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/csprng/core/internal/testutil/ddlparity"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// TKT-149 hermetic tests for the availability/settings/policy slice.
// Live-Postgres enforcement (CHECK negative inserts, index presence,
// EnsureTenantSchema idempotency with the new tables) lives in
// availability_integration_test.go — same package, DB-gated like the
// TKT-090 integration tests. Everything here runs without a database.

// availabilityModels lists the four TKT-149 models with their SQL table
// names (TenantModels order is asserted separately by
// TestQualifiedTenantTableNames in models_test.go).
var availabilityModels = []struct {
	model any
	table string
}{
	{(*AvailabilityBlock)(nil), "availability_blocks"},
	{(*AvailabilityOverride)(nil), "availability_overrides"},
	{(*ProviderSettings)(nil), "provider_settings"},
	{(*OrgBookingPolicies)(nil), "org_booking_policies"},
}

func openRenderDB(t *testing.T) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = sqldb.Close() })
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	db.RegisterModel(TenantModels()...)
	return db
}

// TestAvailabilityModelsInTenantModels pins that all four TKT-149 models
// are registered in TenantModels (migration-policy §1 stage 2).
func TestAvailabilityModelsInTenantModels(t *testing.T) {
	models := TenantModels()
	for _, tc := range availabilityModels {
		found := false
		for _, m := range models {
			if reflect.TypeOf(m) == reflect.TypeOf(tc.model) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%T is not registered in TenantModels()", tc.model)
		}
	}
}

// TestAvailabilityNoOrgIDColumn pins TKT-142 decision (b): the §7 shape
// carries no org_id — org scope resolves via providers.org_id. A future
// change re-adding the column fails here (and in the SQL-parity test,
// which would find no org_id line in the migration block).
func TestAvailabilityNoOrgIDColumn(t *testing.T) {
	for _, tc := range []struct {
		model any
		table string
	}{
		{(*AvailabilityBlock)(nil), "availability_blocks"},
		{(*AvailabilityOverride)(nil), "availability_overrides"},
	} {
		if hasFieldNamed(tc.model, "OrgID") || hasFieldNamed(tc.model, "OrgId") {
			t.Errorf("%s must not declare an org_id field per TKT-142 decision (b)", tc.table)
		}
		db := openRenderDB(t)
		table := db.Table(indirectTypeOf(tc.model))
		if table == nil {
			t.Fatalf("Bun did not register %T", tc.model)
		}
		if _, ok := table.FieldMap["org_id"]; ok {
			t.Errorf("%s Bun FieldMap must not contain org_id", tc.table)
		}
	}
}

// TestAvailabilityColumnTypes pins the TKT-148-converged DDL types in
// Bun-rendered output: UUID provider keys, explicit TEXT natural
// labels/timezones, TIME/DATE literals, and SMALLINT/INTEGER numerics. The
// migration SQL was transcribed from this same rendering, so this test
// guards the transcription source.
func TestAvailabilityColumnTypes(t *testing.T) {
	db := openRenderDB(t)
	cases := []struct {
		model  any
		column string
		want   string // fragment of the rendered column definition
	}{
		{(*AvailabilityBlock)(nil), "provider_id", `"provider_id" UUID NOT NULL`},
		{(*AvailabilityBlock)(nil), "name", `"name" TEXT NOT NULL`},
		{(*AvailabilityBlock)(nil), "day_of_week", `"day_of_week" SMALLINT NOT NULL`},
		{(*AvailabilityBlock)(nil), "start_local", `"start_local" TIME NOT NULL`},
		{(*AvailabilityBlock)(nil), "end_local", `"end_local" TIME NOT NULL`},
		{(*AvailabilityBlock)(nil), "buffer_minutes", `"buffer_minutes" INTEGER NOT NULL DEFAULT 0`},
		{(*AvailabilityBlock)(nil), "is_active", `"is_active" BOOLEAN NOT NULL DEFAULT true`},
		{(*AvailabilityOverride)(nil), "provider_id", `"provider_id" UUID NOT NULL`},
		{(*AvailabilityOverride)(nil), "start_date", `"start_date" DATE NOT NULL`},
		{(*AvailabilityOverride)(nil), "end_date", `"end_date" DATE NOT NULL`},
		{(*AvailabilityOverride)(nil), "start_local", `"start_local" TIME`},
		{(*AvailabilityOverride)(nil), "is_blocking", `"is_blocking" BOOLEAN NOT NULL DEFAULT true`},
		{(*ProviderSettings)(nil), "provider_id", `"provider_id" UUID NOT NULL`},
		{(*ProviderSettings)(nil), "slot_duration_minutes", `INTEGER NOT NULL DEFAULT 60`},
		{(*ProviderSettings)(nil), "booking_pending_timeout_minutes", `INTEGER NOT NULL DEFAULT 15`},
		{(*ProviderSettings)(nil), "confirmation_timeout_hours", `INTEGER NOT NULL DEFAULT 48`},
		{(*OrgBookingPolicies)(nil), "org_id", `"org_id" TEXT NOT NULL`},
		{(*OrgBookingPolicies)(nil), "no_show_grace_minutes", `INTEGER NOT NULL DEFAULT 15`},
	}
	rendered := map[any]string{}
	for _, tc := range cases {
		ddl, ok := rendered[tc.model]
		if !ok {
			buf, err := db.NewCreateTable().Model(tc.model).AppendQuery(db.QueryGen(), nil)
			if err != nil {
				t.Fatalf("CreateTable %T: %v", tc.model, err)
			}
			ddl = string(buf)
			rendered[tc.model] = ddl
		}
		if !strings.Contains(strings.ToUpper(ddl), strings.ToUpper(tc.want)) {
			t.Errorf("%T DDL missing %q — got:\n%s", tc.model, tc.want, ddl)
		}
	}
	// provider_settings uses the UUID provider PK; org_booking_policies
	// retains its TEXT natural org key.
	for _, m := range []any{(*ProviderSettings)(nil), (*OrgBookingPolicies)(nil)} {
		ddl := rendered[m]
		if !strings.Contains(ddl, "PRIMARY KEY") {
			t.Errorf("%T DDL missing PRIMARY KEY — got:\n%s", m, ddl)
		}
	}
}

// readAvailabilityMigration loads the 000020 up/down SQL. The relative
// path holds because this test runs with CWD = the models package dir.
func readAvailabilityMigration(t *testing.T) (up, down string) {
	t.Helper()
	dir := filepath.Join("..", "..", "migrations")
	upBytes, err := os.ReadFile(filepath.Join(dir, "000020_availability_ddl.up.sql"))
	if err != nil {
		t.Fatalf("read 000020 up.sql: %v", err)
	}
	downBytes, err := os.ReadFile(filepath.Join(dir, "000020_availability_ddl.down.sql"))
	if err != nil {
		t.Fatalf("read 000020 down.sql: %v", err)
	}
	return string(upBytes), string(downBytes)
}

// migrationTableBlock extracts the CREATE TABLE block for table from up
// SQL: everything between the table's opening paren and the closing
// "\n);". Returns "" when the table has no CREATE TABLE statement.
func migrationTableBlock(up, table string) string {
	marker := "tenant_template." + table + " ("
	i := strings.Index(up, marker)
	if i < 0 {
		return ""
	}
	rest := up[i+len(marker):]
	j := strings.Index(rest, "\n);")
	if j < 0 {
		return ""
	}
	return rest[:j]
}

// effectiveTemplateCatalog applies the reviewed tenant-template migration
// chain in order. Historical 000001/000017 use the non-executable
// public.tenant_template spelling; the catalog intentionally models their
// declared intent, then 000020 and TKT-154's 000021 produce the effective
// post-migration shape, 000022 adds the TKT-180 recording consent
// contract, and 000023 adds its insert-order column (F1). The gate does
// not mutate applied migration history.
func effectiveTemplateCatalog(t *testing.T, tables ...string) ddlparity.Catalog {
	t.Helper()
	catalog := ddlparity.NewCatalog()
	dir := filepath.Join("..", "..", "migrations")
	for _, name := range []string{
		"000001_init.up.sql",
		"000017_audit_template.up.sql",
		"000020_availability_ddl.up.sql",
		"000021_entity_id_uuid_convergence.up.sql",
		"000022_recording_consent.up.sql",
		"000023_recording_consent_insert_seq.up.sql",
	} {
		contents, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if err := catalog.Apply(string(contents)); err != nil {
			t.Fatalf("apply %s to effective template catalog: %v", name, err)
		}
	}
	return catalog.Select(tables...)
}

// TestAvailabilityModelSQLParity is the availability half of the sole
// TKT-154 model≡SQL gate. It compares the four Bun models with the effective
// post-migration template in both directions, including normalized type,
// nullability, default, PK membership, and declared FKs.
func TestAvailabilityModelSQLParity(t *testing.T) {
	db := openRenderDB(t)
	tables := make([]string, 0, len(availabilityModels))
	modelCatalog := ddlparity.NewCatalog()
	for _, tc := range availabilityModels {
		table, columns, err := ddlparity.FromBun(db, tc.model)
		if err != nil {
			t.Fatalf("model catalog for %T: %v", tc.model, err)
		}
		if table != tc.table {
			t.Fatalf("model %T renders table %q, want %q", tc.model, table, tc.table)
		}
		modelCatalog.Tables[table] = columns
		tables = append(tables, table)
	}
	sqlCatalog := effectiveTemplateCatalog(t, tables...)
	for _, difference := range ddlparity.Compare(modelCatalog, sqlCatalog) {
		t.Error(difference)
	}
}

// TestAvailabilityMigrationCarriesChecksAndIndexes pins the R1/R2
// normative extras in the migration file: every AvailabilityChecks expr
// and AvailabilityIndexes definition must appear verbatim (they are the
// Go single source — this test fails if the SQL transcription drifts),
// plus the §7-literal defaults and the WHY header.
func TestAvailabilityMigrationCarriesChecksAndIndexes(t *testing.T) {
	up, down := readAvailabilityMigration(t)
	for _, chk := range AvailabilityChecks {
		want := "CONSTRAINT " + chk.Name + " CHECK (" + chk.Expr + ")"
		if !strings.Contains(up, want) {
			t.Errorf("up.sql missing %q", want)
		}
	}
	for _, idx := range AvailabilityIndexes {
		if !strings.Contains(up, "CREATE INDEX IF NOT EXISTS "+idx.Name) {
			t.Errorf("up.sql missing CREATE INDEX for %q", idx.Name)
		}
		want := "tenant_template." + idx.Table + " " + idx.Columns
		if !strings.Contains(up, want) {
			t.Errorf("up.sql missing index target %q", want)
		}
	}
	for _, want := range []string{
		"000020_availability_ddl",
		"TKT-149",
		"WHY",
		"booking_pending_timeout_minutes INTEGER NOT NULL DEFAULT 15",
		"confirmation_timeout_hours     INTEGER NOT NULL DEFAULT 48",
		"no_show_grace_minutes            INTEGER NOT NULL DEFAULT 15",
		"name            TEXT NOT NULL",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("up.sql missing %q", want)
		}
	}
	// No org_id anywhere near the blocks/overrides tables.
	for _, table := range []string{"availability_blocks", "availability_overrides"} {
		block := migrationTableBlock(up, table)
		if strings.Contains(strings.ToLower(block), "org_id") {
			t.Errorf("up.sql %s block must not mention org_id per TKT-142 decision (b)", table)
		}
	}
	// Down migration drops exactly the four tables, nothing else.
	for _, table := range []string{"availability_blocks", "availability_overrides", "provider_settings", "org_booking_policies"} {
		if !strings.Contains(down, "DROP TABLE IF EXISTS tenant_template."+table) {
			t.Errorf("down.sql missing DROP for %s", table)
		}
	}
	for _, line := range strings.Split(strings.ToLower(down), "\n") {
		if strings.Contains(line, "drop") && strings.Contains(line, "provider_schedules") {
			t.Errorf("down.sql must not drop provider_schedules (R5 contract deferred): %q", line)
		}
	}
}

// TestExtraDDLRenderers pins the runtime DDL builders EnsureTenantSchema
// uses: qualified ALTER TABLE for CHECKs and idempotent CREATE INDEX.
func TestExtraDDLRenderers(t *testing.T) {
	qs := `"tenant_acme"`
	chk := TableCheck{Table: "availability_blocks", Name: "availability_blocks_end_after_start_chk", Expr: "end_local > start_local"}
	if got, want := checkConstraintSQL(qs, chk), `"tenant_acme"."availability_blocks" ADD CONSTRAINT "availability_blocks_end_after_start_chk" CHECK (end_local > start_local)`; !strings.Contains(got, want) {
		t.Errorf("checkConstraintSQL = %q, want substring %q", got, want)
	}
	idx := TableIndex{Table: "availability_overrides", Name: "availability_overrides_provider_dates_idx", Columns: "(provider_id, start_date, end_date)"}
	if got, want := createIndexSQL(qs, idx), `CREATE INDEX IF NOT EXISTS "availability_overrides_provider_dates_idx" ON "tenant_acme"."availability_overrides" (provider_id, start_date, end_date)`; got != want {
		t.Errorf("createIndexSQL = %q, want %q", got, want)
	}
	// TKT-207aa: the UNIQUE capability renders a unique index, never a
	// plain one — IF NOT EXISTS alone would silently accept a same-named
	// non-unique index and lose the carrier on existing schemas.
	uidx := TableIndex{Table: "booking_confirmed_outbox", Name: "booking_confirmed_outbox_booking_id_key", Columns: "(booking_id)", Unique: true}
	if got, want := createIndexSQL(qs, uidx), `CREATE UNIQUE INDEX IF NOT EXISTS "booking_confirmed_outbox_booking_id_key" ON "tenant_acme"."booking_confirmed_outbox" (booking_id)`; got != want {
		t.Errorf("createIndexSQL(unique) = %q, want %q", got, want)
	}
	// Registry completeness: every check/index/exclusion names a real
	// tenant table from a registered slice (availability + the TKT-180
	// recording consent contract + the TKT-188 payment-event dedup ledger
	// + TKT-213's bookings slot exclusion), and names are unique (duplicate
	// constraint names would break multi-tenant rollout).
	seen := map[string]bool{}
	tables := map[string]bool{}
	for _, tc := range availabilityModels {
		tables[tc.table] = true
	}
	tables["recording_artifacts"] = true
	// TKT-188: the payment-event dedup ledger slice is the third
	// tenantExtraIndexes() contributor.
	tables["payment_events"] = true
	// TKT-213: the bookings slot exclusion is the first tenantExtraExclusions()
	// contributor. Its table is registered in TenantModels() but is not one
	// of this slice's models, so it is named explicitly here — a check/index/
	// exclusion pointing at a table no model registers would be invisible to
	// every other gate.
	tables["bookings"] = true
	// TKT-317: the orgs sentinel CHECK is the fourth
	// tenantExtraChecks() contributor. Its table is registered in
	// TenantModels() but is not one of this slice's availability
	// models, so it is named explicitly here.
	tables["orgs"] = true
	// TKT-207aa: the UNIQUE (booking_id) carrier index is the fourth
	// tenantExtraIndexes() contributor; its model is registered in
	// TenantModels(), not in this slice's availability models.
	tables["booking_confirmed_outbox"] = true
	// TKT-207ab: the UNIQUE (tenant_id, booking_id) carrier index is the
	// fifth tenantExtraIndexes() contributor; its model is registered in
	// TenantModels(), not in this slice's availability models.
	tables["live_session_trigger_job"] = true
	// TKT-207z: the UNIQUE (booking_id) carrier index is the sixth
	// tenantExtraIndexes() contributor; Session is registered in
	// TenantModels(), not in this slice's availability models.
	tables["sessions"] = true
	for _, chk := range tenantExtraChecks() {
		if !tables[chk.Table] {
			t.Errorf("check %q names unknown table %q", chk.Name, chk.Table)
		}
		if seen[chk.Name] {
			t.Errorf("duplicate constraint name %q", chk.Name)
		}
		seen[chk.Name] = true
	}
	for _, idx := range tenantExtraIndexes() {
		if !tables[idx.Table] {
			t.Errorf("index %q names unknown table %q", idx.Name, idx.Table)
		}
		if seen[idx.Name] {
			t.Errorf("duplicate index name %q", idx.Name)
		}
		seen[idx.Name] = true
	}
	for _, ex := range tenantExtraExclusions() {
		if !tables[ex.Table] {
			t.Errorf("exclusion constraint %q names unknown table %q", ex.Name, ex.Table)
		}
		if seen[ex.Name] {
			t.Errorf("duplicate constraint name %q", ex.Name)
		}
		if len(ex.StatusTokens) == 0 {
			t.Errorf("exclusion constraint %q has no status tokens; a partial predicate is the point (ADR-007 §M4)", ex.Name)
		}
		seen[ex.Name] = true
	}
}

// TestIsReservedOrgSettingKey pins the R6 forbidden-duplicate rule's
// executable definition: every typed column spelling (plus the dotted
// §2.4 vocabulary) is reserved; ordinary keys pass through.
func TestIsReservedOrgSettingKey(t *testing.T) {
	for _, key := range []string{
		"slot_duration_minutes",
		"booking_pending_timeout_minutes",
		"confirmation_timeout_hours",
		"timezone",
		"consumer_cancel_refund_48h",
		"consumer_cancel_refund_24h",
		"consumer_cancel_no_refund_under_24h",
		"no_show_grace_minutes",
		"org.booking_pending_timeout_minutes",
		"platform.no_show_grace_minutes",
	} {
		if !IsReservedOrgSettingKey(key) {
			t.Errorf("IsReservedOrgSettingKey(%q) = false, want true", key)
		}
	}
	for _, key := range []string{"industry", "reminder_tiers", "brand_color", ""} {
		if IsReservedOrgSettingKey(key) {
			t.Errorf("IsReservedOrgSettingKey(%q) = true, want false", key)
		}
	}
}
