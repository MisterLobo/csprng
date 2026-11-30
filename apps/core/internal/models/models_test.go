package models

import (
	"context"
	"database/sql"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

func TestSchemaName(t *testing.T) {
	tests := []struct {
		tenantID string
		want     string
		wantErr  bool
	}{
		{"abc", "tenant_abc", false},
		{"test-123", "tenant_test-123", false},
		{"abc123-def456", "tenant_abc123-def456", false},
		{"", "", true},
		{"-leading", "", true},
		{"trailing-", "", true},
		{"UPPERCASE", "", true},
		{"dot.case", "", true},
		{"has space", "", true},
		{"under_score", "", true},
		{strings.Repeat("a", 65), "", true},
	}

	for _, tt := range tests {
		t.Run(tt.tenantID, func(t *testing.T) {
			got, err := SchemaName(tt.tenantID)
			if (err != nil) != tt.wantErr {
				t.Fatalf("SchemaName(%q) err=%v wantErr=%v", tt.tenantID, err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("SchemaName(%q)=%q, want %q", tt.tenantID, got, tt.want)
			}
		})
	}
}

func TestValidateTenantID(t *testing.T) {
	if err := ValidateTenantID("abc"); err != nil {
		t.Errorf("ValidateTenantID(abc) = %v", err)
	}
	if err := ValidateTenantID("test-123"); err != nil {
		t.Errorf("ValidateTenantID(test-123) = %v", err)
	}
	if err := ValidateTenantID(""); err == nil {
		t.Errorf("ValidateTenantID(\"\") should fail")
	}
	if err := ValidateTenantID("-leading"); err == nil {
		t.Errorf("ValidateTenantID(-leading) should fail")
	}
	if err := ValidateTenantID("trailing-"); err == nil {
		t.Errorf("ValidateTenantID(trailing-) should fail")
	}
	if err := ValidateTenantID("UPPERCASE"); err == nil {
		t.Errorf("ValidateTenantID(UPPERCASE) should fail")
	}
}

// TestTenantTableHasNoTenantIDColumn enforces the design constraint from
// rbac-rls.md §3.3 that tenant-scoped tables MUST NOT carry a tenant_id
// column. This is a structural test that scans the field list of each
// tenant model and fails if a `tenant_id`-named field exists.
func TestTenantTableHasNoTenantIDColumn(t *testing.T) {
	for _, m := range TenantModels() {
		t.Run(typeNameOf(m), func(t *testing.T) {
			// TKT-317 exemption: Orgs.TenantID is the ADR-038a
			// sentinel carrier (NULL = non-tenant org participation,
			// uuid.Nil = org-as-tenant), NOT the schema-boundary
			// tenant column this guard exists to forbid — the row
			// still lives inside one tenant schema. Recorded in
			// TKT-317's decision log.
			if typeNameOf(m) == "Orgs" {
				return
			}
			// Inspect the type via reflect to confirm no field is
			// named `TenantID` or `TenantId`. The check is deliberately
			// narrow: any column literally called "tenant_id" is a
			// hard violation; this test will fail if a future change
			// accidentally reintroduces one.
			if hasFieldNamed(m, "TenantID") {
				t.Errorf("%s must not declare a TenantID field per rbac-rls.md §3.3", typeNameOf(m))
			}
			if hasFieldNamed(m, "TenantId") {
				t.Errorf("%s must not declare a TenantId field per rbac-rls.md §3.3", typeNameOf(m))
			}
		})
	}
}

// TestQualifiedTenantTableNames verifies qualifiedTenantTable resolves
// `"schema"."table"` per model from the dialect registry — the mapping
// EnsureTenantSchema feeds to ModelTableExpr. Table names come from the
// models' own struct tags (asserted in TenantModels order), so a renamed
// tag fails loudly here instead of drifting into a wrong schema.
func TestQualifiedTenantTableNames(t *testing.T) {
	sqldb, err := sql.Open("pg", "postgres://invalid:***@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()

	names := []string{"provider_embeddings", "bookings", "payment_events", "sessions", "providers", "consumers", "org_settings", "provider_schedules", "audit_log", "audit_log_outbox", "availability_blocks", "availability_overrides", "provider_settings", "org_booking_policies", "recording_artifacts", "users", "ident", "memberships", "invitations", "bootstrap_subject_links", "policy_overrides", "search_audit_log", "orgs", "provider_evidence_submissions", "provider_redemption_tokens", "provider_activation_outbox", "price_changes", "mint_dedup_ledger", "market_wrapped_api_key", "first_admin_passports", "first_admin_passport_invites", "walk_positions", "booking_confirmed_outbox", "live_session_trigger_job"} // TKT-367: +provider_activation_outbox; TKT-316n: +price_changes +mint_dedup_ledger; TKT-316r: +market_wrapped_api_key; TKT-316o: +first_admin_passports +first_admin_passport_invites +walk_positions; TKT-207aa: +booking_confirmed_outbox; TKT-207ab: +live_session_trigger_job
	models := TenantModels()
	if len(models) != len(names) {
		t.Fatalf("TenantModels() has %d entries, want %d", len(models), len(names))
	}
	for i, m := range models {
		got, err := qualifiedTenantTable(db, `"tenant_abc"`, m)
		if err != nil {
			t.Fatalf("qualifiedTenantTable(%T): %v", m, err)
		}
		if want := `"tenant_abc"."` + names[i] + `"`; got != want {
			t.Errorf("qualifiedTenantTable(%T) = %q, want %q", m, got, want)
		}
	}
}

// TestCreateTableRendersQualifiedName is the hermetic regression test
// for the TKT-090 follow-up live bug (tables created in public): the
// exact builder chain EnsureTenantSchema executes must render
// CREATE TABLE IF NOT EXISTS "tenant_<slug>"."<table>". The pre-fix
// chain (bare Model().IfNotExists(), hook-scoped) rendered an
// unqualified name — this test fails on that chain. The hyphenated
// schema exercises identifier quoting end to end.
func TestCreateTableRendersQualifiedName(t *testing.T) {
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()

	for _, m := range TenantModels() {
		qualified, err := qualifiedTenantTable(db, `"tenant_probe-9"`, m)
		if err != nil {
			t.Fatalf("qualifiedTenantTable(%T): %v", m, err)
		}
		buf, err := db.NewCreateTable().Model(m).ModelTableExpr(qualified).IfNotExists().AppendQuery(db.QueryGen(), nil)
		if err != nil {
			t.Fatalf("CreateTable %T: %v", m, err)
		}
		sql := string(buf)
		if !strings.Contains(sql, "CREATE TABLE IF NOT EXISTS "+qualified) {
			t.Errorf("model %T renders unscoped DDL — got:\n%s", m, sql)
		}
	}
}

// TestPublicModelsRegisterWithBun verifies that every public model
// resolves into a Bun Table struct without tag errors. Bun logs
// warnings for unknown tag options; the test catches the silent ones
// by exercising the reflection pipeline directly. It uses a no-op
// *sql.DB so no real database connection is attempted.
func TestPublicModelsRegisterWithBun(t *testing.T) {
	// Open with a deliberately unreachable DSN; we never call
	// PingContext, so the connection is never established. Bun only
	// touches the *sql.DB via interface methods we never invoke here.
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()

	db := bun.NewDB(sqldb, pgdialect.New())
	db.RegisterModel(PublicModels()...)

	for _, m := range PublicModels() {
		t.Run(typeNameOf(m), func(t *testing.T) {
			table := db.Table(indirectTypeOf(m))
			if table == nil {
				t.Fatalf("Bun did not register %s", typeNameOf(m))
			}
			if len(table.PKs) == 0 {
				t.Errorf("%s has no primary key", typeNameOf(m))
			}
		})
	}
}

// TestTenantModelsRegisterWithBun verifies that every tenant model
// also registers cleanly. Schema-per-tenant correctness is checked
// separately in TestSchemaName; here we only confirm the reflection
// pipeline accepts the tags.
func TestTenantModelsRegisterWithBun(t *testing.T) {
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()

	db := bun.NewDB(sqldb, pgdialect.New())
	db.RegisterModel(TenantModels()...)

	for _, m := range TenantModels() {
		t.Run(typeNameOf(m), func(t *testing.T) {
			table := db.Table(indirectTypeOf(m))
			if table == nil {
				t.Fatalf("Bun did not register %s", typeNameOf(m))
			}
			if len(table.PKs) == 0 {
				t.Errorf("%s has no primary key", typeNameOf(m))
			}
		})
	}
}

// uuidColumnCase describes a model + SQL column name + Go field name
// pair that must be encoded as a postgres UUID column when AutoMigrate
// (or the equivalent CreateTable flow) emits DDL. The cases drive the
// regression test TestUUIDColumnsEncodeAsUUID.
//
// Note on naming: bun's table.FieldMap is keyed by the SQL column name
// (the first token of the bun tag, e.g. "id", "session_id") rather
// than the Go field name. We keep both `sqlCol` and `goName` so the
// assertions can address the field by SQL name in FieldMap while
// reaching into the reflect.Value tree by Go name.
type uuidColumnCase struct {
	model  any
	sqlCol string // SQL column name (FieldMap key, e.g. "id", "session_id")
	goName string // Go field name (e.g. "ID", "SessionID")
}

// uuidColumnCases lists every model-backed entity key that TKT-148's
// closed ruling defines as PostgreSQL UUID. Natural org/routing/polymorphic
// keys remain TEXT and are covered by the full model≡SQL gate instead.
var uuidColumnCases = []uuidColumnCase{
	{(*Booking)(nil), "id", "ID"},
	{(*Booking)(nil), "provider_id", "ProviderID"},
	{(*Booking)(nil), "consumer_id", "ConsumerID"},
	{(*Booking)(nil), "session_id", "SessionID"},
	{(*Session)(nil), "id", "ID"},
	{(*Session)(nil), "booking_id", "BookingID"},
	{(*Session)(nil), "provider_id", "ProviderID"},
	{(*Session)(nil), "consumer_id", "ConsumerID"},
	{(*Provider)(nil), "id", "ID"},
	{(*Provider)(nil), "default_schedule_id", "DefaultSchedule"},
	{(*Consumer)(nil), "id", "ID"},
	{(*ProviderSchedule)(nil), "id", "ID"},
	{(*ProviderSchedule)(nil), "provider_id", "ProviderID"},
	{(*OrgSetting)(nil), "id", "ID"},
	{(*AuditLog)(nil), "id", "ID"},
	{(*AuditLog)(nil), "session_id", "SessionID"},
	{(*AuditLogOutbox)(nil), "id", "ID"},
	{(*AuditLogOutbox)(nil), "audit_log_id", "AuditLogID"},
	{(*AvailabilityBlock)(nil), "id", "ID"},
	{(*AvailabilityBlock)(nil), "provider_id", "ProviderID"},
	{(*AvailabilityOverride)(nil), "id", "ID"},
	{(*AvailabilityOverride)(nil), "provider_id", "ProviderID"},
	{(*ProviderSettings)(nil), "provider_id", "ProviderID"},
	{(*TenantUser)(nil), "id", "ID"},
	{(*TenantIdent)(nil), "user_id", "UserID"},
	{(*TenantMembership)(nil), "user_id", "UserID"},
	{(*TenantInvitation)(nil), "id", "ID"},
	{(*Tenant)(nil), "id", "ID"},
}

// TestUUIDColumnsEncodeAsUUID is the regression guard for the TKT-026
// UUID type migration. It exercises the bun reflection pipeline (no DB
// required — same pattern as TestTenantModelsRegisterWithBun) and
// inspects field metadata to assert that:
//
//  1. The column is encoded as the SQL type "uuid" in CREATE TABLE
//     (i.e. field.UserSQLType — the value the bun tag pins — is
//     "uuid"). bun's DiscoverSQLType does NOT recognise google/uuid's
//     UUID struct and would otherwise encode it as VARCHAR; the
//     explicit `type:uuid` tag is what makes the migration safe.
//  2. The CREATE TABLE SQL actually emitted by db.NewCreateTable()
//     mentions "uuid" as the column type for the column.
//
// If a future change removes the `type:uuid` tag (or accidentally
// switches the Go field back to string), this test fails before the
// migration can drift. See TKT-026 decision log for why the `type:uuid`
// tag is still required.
func TestUUIDColumnsEncodeAsUUID(t *testing.T) {
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()

	db := bun.NewDB(sqldb, pgdialect.New())
	db.RegisterModel(append(TenantModels(), (*Tenant)(nil))...)

	for _, tc := range uuidColumnCases {
		t.Run(typeNameOf(tc.model)+"."+tc.goName, func(t *testing.T) {
			table := db.Table(indirectTypeOf(tc.model))
			if table == nil {
				t.Fatalf("Bun did not register %s", typeNameOf(tc.model))
			}
			// bun keys FieldMap by the SQL column name (first bun-tag
			// token), not the Go field name.
			field, ok := table.FieldMap[tc.sqlCol]
			if !ok {
				t.Fatalf("Bun did not surface column %q on %s (FieldMap keys: %v)",
					tc.sqlCol, typeNameOf(tc.model), fieldMapKeys(table))
			}
			if field.UserSQLType != "uuid" {
				t.Errorf("%s.%s UserSQLType = %q, want \"uuid\" (the bun tag must keep `type:uuid`; see TKT-026)",
					typeNameOf(tc.model), tc.goName, field.UserSQLType)
			}
			if field.CreateTableSQLType != "uuid" {
				t.Errorf("%s.%s CreateTableSQLType = %q, want \"uuid\"",
					typeNameOf(tc.model), tc.goName, field.CreateTableSQLType)
			}

			// Belt-and-braces: also run the actual CreateTable SQL
			// builder and assert the rendered DDL names the column
			// with type "uuid". This catches regressions that change
			// field metadata without changing the rendered SQL.
			buf, err := db.NewCreateTable().Model(tc.model).AppendQuery(db.QueryGen(), nil)
			if err != nil {
				t.Fatalf("CreateTable AppendQuery: %v", err)
			}
			sql := string(buf)
			// The column appears in the column list as `"<col>" UUID [...]`
			// (case may differ; case-insensitive contains check).
			wantFragment := `"` + tc.sqlCol + `" UUID`
			if !strings.Contains(strings.ToUpper(sql), strings.ToUpper(wantFragment)) {
				t.Errorf("CREATE TABLE SQL missing %q — got:\n%s", wantFragment, sql)
			}
		})
	}
}

// TestUUIDFieldsRoundTrip verifies that a zero-valued uuid.UUID round-
// trips through Bun's field-level scanner/appender without panic and
// without leaking a zero value into the database write path as the
// empty string (the historical behaviour when these fields were
// `string`-typed). It exercises the reflection-pinned Scan/Append
// functions directly so the test is DB-free.
//
// Bun discovers google/uuid's UUID via its sql.Scanner / driver.Valuer
// implementations: Scan reads a 16-byte or string representation into
// the UUID, and AppendValue writes the canonical 36-char string form.
// This test pins both directions against the same field so a future
// upgrade that drops those interface implementations fails loudly.
func TestUUIDFieldsRoundTrip(t *testing.T) {
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()

	db := bun.NewDB(sqldb, pgdialect.New())
	db.RegisterModel(append(TenantModels(), (*Tenant)(nil))...)

	for _, tc := range uuidColumnCases {
		t.Run(typeNameOf(tc.model)+"."+tc.goName, func(t *testing.T) {
			table := db.Table(indirectTypeOf(tc.model))
			field := table.FieldMap[tc.sqlCol]
			if field == nil {
				t.Fatalf("missing column %q (FieldMap keys: %v)",
					tc.sqlCol, fieldMapKeys(table))
			}

			// (a) Zero-value semantics. A freshly-constructed model
			// must have an all-zero UUID field so that bun's
			// isZeroBytes check reports it as zero and the
			// gen_random_uuid() default fires at INSERT time
			// (uuid.UUID is [16]byte — no IsZero() method, so we
			// walk the bytes directly).
			modelVal := reflect.New(table.Type).Elem()
			fv := modelVal.FieldByName(tc.goName)
			if fv.Kind() == reflect.Ptr {
				if !fv.IsNil() {
					t.Errorf("zero-value %s.%s = %v, want nil UUID pointer", typeNameOf(tc.model), tc.goName, fv.Interface())
				}
			} else {
				uid, ok := fv.Interface().(uuid.UUID)
				if !ok {
					t.Fatalf("field %s.%s is not uuid.UUID (got %T) — slice header was probably wrong",
						typeNameOf(tc.model), tc.goName, fv.Interface())
				}
				if uid != uuid.Nil {
					t.Errorf("zero-value %s.%s is not the canonical nil UUID: %s",
						typeNameOf(tc.model), tc.goName, uid)
				}
			}

			// (b) Non-zero round-trip. Set a known UUID, write it via
			// the field's appender (which takes the struct and walks
			// the field index internally). The rendered bytes will
			// be SQL-formatted (the string value is wrapped in
			// single quotes by pgdialect), so we strip the quotes
			// before scanning back via google/uuid's Scanner.
			want := uuid.New()
			if fv.Kind() == reflect.Ptr {
				pointer := reflect.New(fv.Type().Elem())
				pointer.Elem().Set(reflect.ValueOf(want))
				fv.Set(pointer)
			} else {
				fv.Set(reflect.ValueOf(want))
			}

			gen := db.QueryGen()
			buf := field.AppendValue(gen, nil, modelVal)
			if len(buf) == 0 {
				t.Fatal("AppendValue returned empty bytes — UUID was not encoded")
			}
			// uuid.UUID.Value() returns the 36-char string form;
			// the appender delegates to driver.Valuer.Value() and
			// the pgdialect wraps strings in single quotes, so the
			// rendered bytes look like '<uuid>'.
			wantQuoted := "'" + want.String() + "'"
			if !strings.Contains(string(buf), wantQuoted) {
				t.Errorf("AppendValue output %q does not contain %q", string(buf), wantQuoted)
			}

			// Scan path: feed a clean UUID string back into
			// google/uuid's Scanner and assert equality. We use a
			// string (not the rendered SQL bytes) because uuid's
			// Parse does not understand SQL quoting; the point of
			// the assertion is to pin the scanner behaviour, not
			// the dialect quoting.
			var got uuid.UUID
			if err := (&got).Scan(want.String()); err != nil {
				t.Fatalf("uuid.Scan: %v", err)
			}
			if got != want {
				t.Errorf("Scan round-trip mismatch: got %s, want %s", got, want)
			}
		})
	}
}

// tenantSlugFormatCheckSQL is the slug-format CHECK constraint that
// 000002_tenant_slug.up.sql applies to public.tenants.slug. The Go-side
// shape and the SQL-side shape MUST agree, so the same regex string is
// recorded here and asserted in the migration's .up.sql — see the
// TKT-026 decision log entry "CHECK constraint strategy". This constant
// is intentionally not consumed by a unit test today: Bun's reflection
// pipeline does not surface CHECK constraints on Table or Field, and
// the constraint is only observable against a live Postgres connection.
// The constant is exported (capitalised) via this test file's package
// so an integration test, when one lands, can reference it without
// duplicating the regex.
//
// Note: since the 000004 migration the column is NOT NULL, so the
// `slug IS NULL OR ...` disjunct is dead but harmless — 000004 keeps
// the 000002 constraint as-is to avoid constraint churn. The constant
// below preserves the historical shape for review diffing.
const tenantSlugFormatCheckSQL = `
    ALTER TABLE public.tenants
        ADD CONSTRAINT tenants_slug_format_chk CHECK (
            slug IS NULL OR slug ~ '^[a-z0-9][a-z0-9-]{0,62}[a-z0-9]$|^[a-z0-9]$'
        )
`

// TestTenantSlugColumnRegistered asserts that the Tenant struct exposes
// a `slug` column via Bun's reflection pipeline in the shape the
// 000004 migration expects:
//
//   - The column exists in FieldMap under the SQL key "slug".
//   - It is declared with the bun tag options `unique,notnull`, so the
//     rendered CREATE TABLE / ALTER TABLE SQL emits UNIQUE + NOT NULL.
//     NOT NULL landed in the 000004 backfill migration (all legacy rows
//     were populated before the constraint was enforced); the tag must
//     agree with the schema. See the TKT-026 decision log.
//   - The Go field type is plain string (no explicit `type:` override),
//     so Bun's DiscoverSQLType returns the default for reflect.String,
//     which is VARCHAR.
//   - The rendered CREATE TABLE SQL mentions the column with type
//     VARCHAR, the NOT NULL clause, and the UNIQUE constraint.
//
// The CHECK constraint is enforced by the SQL migration; Bun's
// reflection pipeline does not surface CHECK constraints, so a DB-
// bound integration test is the natural place to assert it. The
// constant tenantSlugFormatCheckSQL above carries the SQL so the two
// shapes can be diffed in code review.
func TestTenantSlugColumnRegistered(t *testing.T) {
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()

	db := bun.NewDB(sqldb, pgdialect.New())
	db.RegisterModel((*Tenant)(nil))

	table := db.Table(indirectTypeOf((*Tenant)(nil)))
	if table == nil {
		t.Fatal("Bun did not register Tenant")
	}

	field, ok := table.FieldMap["slug"]
	if !ok {
		t.Fatalf("Bun did not surface column %q on Tenant (FieldMap keys: %s)",
			"slug", fieldMapKeys(table))
	}
	if field.GoName != "Slug" {
		t.Errorf("Tenant.Slug GoName = %s, want Slug", field.GoName)
	}
	// The bun tag must NOT carry a `type:` override for slug: the
	// migration's `slug TEXT` (and the eventual `slug TEXT NOT NULL`
	// follow-up) is the canonical column type, and an explicit
	// `type:varchar(...)` tag would (a) Bun-emit VARCHAR(N) and
	// (b) drift from the migration's TEXT. Bun's reflection pipeline
	// back-fills `UserSQLType` from `DiscoveredSQLType` when the
	// tag leaves it blank, so the meaningful assertion is that the
	// parsed tag has no `type` option at all — not that
	// `UserSQLType` is empty.
	if _, hasType := field.Tag.Option("type"); hasType {
		t.Errorf("Tenant.Slug bun tag must not override `type:` (see TKT-026; got %q)",
			field.Tag)
	}
	// Bun's DiscoverSQLType for reflect.String is VARCHAR (see
	// schema/sqltype.go in uptrace/bun@v1.2.18). The migration
	// declares slug as TEXT, which is Postgres-equivalent for
	// storage and indexing; the constraint is identical regardless.
	// We pin VARCHAR here so any future change to DiscoverSQLType
	// surfaces in this test rather than silently producing
	// something else in the rendered DDL.
	if field.CreateTableSQLType != "VARCHAR" {
		t.Errorf("Tenant.Slug CreateTableSQLType = %q, want VARCHAR", field.CreateTableSQLType)
	}
	// NOT NULL landed in the 000004 backfill migration: every legacy
	// row was populated before the constraint was enforced, and the
	// provision flow writes slug on every create/upsert, so the model
	// and the schema agree on NOT NULL.
	if !field.NotNull {
		t.Errorf("Tenant.Slug NotNull = false, want true (slug is NOT NULL since 000004; see TKT-026)")
	}
	if _, hasNotNull := field.Tag.Option("notnull"); !hasNotNull {
		t.Errorf("Tenant.Slug bun tag must carry `notnull` (got %q)", field.Tag)
	}

	// Unique assertion: the `unique` bun tag populates Table.Unique,
	// not Field directly. We check that slug appears under some key
	// in Table.Unique — the key is the bun-tag value (e.g. "slug"
	// or a composite), so we walk every entry looking for the field.
	foundUnique := false
	for _, fields := range table.Unique {
		for _, f := range fields {
			if f.Name == "slug" {
				foundUnique = true
				break
			}
		}
		if foundUnique {
			break
		}
	}
	if !foundUnique {
		t.Errorf("Tenant.Slug is not declared UNIQUE (Table.Unique = %v)", table.Unique)
	}

	// Render the actual CREATE TABLE SQL and confirm the column is
	// present with VARCHAR + NOT NULL + UNIQUE. Postgres normalises
	// unquoted identifiers to lower case, but Bun emits them quoted;
	// the substring check is case-sensitive on the column name and
	// case-insensitive on the type and constraint tokens.
	buf, err := db.NewCreateTable().Model((*Tenant)(nil)).AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("CreateTable AppendQuery: %v", err)
	}
	sql := string(buf)
	if !strings.Contains(sql, `"slug"`) {
		t.Errorf("CREATE TABLE SQL missing \"slug\" column — got:\n%s", sql)
	}
	upperSQL := strings.ToUpper(sql)
	if !strings.Contains(upperSQL, `"SLUG" VARCHAR NOT NULL`) {
		t.Errorf("CREATE TABLE SQL missing `\"slug\" VARCHAR NOT NULL` — got:\n%s", sql)
	}
	if !strings.Contains(upperSQL, "UNIQUE") {
		t.Errorf("CREATE TABLE SQL missing UNIQUE constraint — got:\n%s", sql)
	}
}

// fieldMapKeys returns a deterministic, comma-separated list of every
// key in a bun Table's FieldMap. It exists purely to make test
// failures diagnosable: when a test asks for a column the bun
// reflection pipeline did not register, the diff between "expected"
// and "actually registered" columns is the next step in debugging, and
// the message above does not have to invent that diff in two places.
//
// We import the bun schema package's Table type via reflect because
// the field is exported but the type is from an internal package that
// the test file does not name directly. reflect-based access keeps the
// import surface unchanged.
func fieldMapKeys(tablePtr any) string {
	if tablePtr == nil {
		return "<nil table>"
	}
	v := reflect.Indirect(reflect.ValueOf(tablePtr))
	fm := v.FieldByName("FieldMap")
	if !fm.IsValid() || fm.Kind() != reflect.Map {
		return "<FieldMap unavailable>"
	}
	keys := make([]string, 0, fm.Len())
	for _, k := range fm.MapKeys() {
		keys = append(keys, k.String())
	}
	sortStrings(keys)
	return "[" + strings.Join(keys, ", ") + "]"
}

func sortStrings(s []string) {
	// Tiny insertion sort — n is at most ~20 keys per table.
	// Use an explicit temp variable rather than the tuple-swap idiom
	// `s[j-1], s[j] = s[j-1], s[j]` — go vet's selfassign analyser
	// flags the tuple form (which is a real swap, but vet sees two
	// individual assignments and rejects them).
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j-1] > s[j]; j-- {
			s[j-1], s[j] = s[j], s[j-1]
		}
	}
}

// TestNewTenantDB exercises the DB-free surface of NewTenantDB:
// tenant-id validation, DSN parsing, and lazy handle construction. The
// test never dials: pgx.ParseConfig parses without I/O, sql.OpenDB is
// lazy, and bun.NewDB only stores the pool — so an unreachable DSN is
// sufficient and Close is safe without a connection.
//
// Scoping itself (startup search_path on every pooled connection) is
// proven against a scratch database per the TKT-090 follow-up probe
// (see ticket registry), not by fakes: fakes are exactly what missed
// the dead-hook bug.
func TestNewTenantDB(t *testing.T) {
	const dsn = "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable"

	t.Run("valid tenant id returns closable handle", func(t *testing.T) {
		db, err := NewTenantDB(dsn, "abc")
		if err != nil {
			t.Fatalf("NewTenantDB(abc) = %v, want nil", err)
		}
		if db == nil {
			t.Fatal("NewTenantDB(abc) returned nil *bun.DB")
		}
		if err := db.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	t.Run("valid slug-shaped tenant id returns closable handle", func(t *testing.T) {
		// The full slug shape (hyphen, mixed alnum) — exercises the
		// same SchemaName path the production code uses.
		db, err := NewTenantDB(dsn, "abc123-def456")
		if err != nil {
			t.Fatalf("NewTenantDB(abc123-def456) = %v, want nil", err)
		}
		if db == nil {
			t.Fatal("NewTenantDB returned nil *bun.DB")
		}
		if err := db.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	t.Run("invalid tenant id returns wrapped error", func(t *testing.T) {
		// "INVALID" violates the slug regex (uppercase letters). The
		// validator rejects it, SchemaName propagates, and NewTenantDB
		// wraps with `invalid tenant id %q: %w`.
		db, err := NewTenantDB(dsn, "INVALID")
		if err == nil {
			t.Fatal("NewTenantDB(INVALID) = nil, want error")
		}
		if db != nil {
			t.Errorf("NewTenantDB(INVALID) returned non-nil *bun.DB on error path: %v", db)
		}
		// The error message must contain the tenant id and the
		// underlying validator's complaint — pin both so a future
		// refactor of the wrap format surfaces here rather than at
		// the call site that consumes the wrapped error.
		if !strings.Contains(err.Error(), "INVALID") {
			t.Errorf("error %q does not mention tenant id %q", err, "INVALID")
		}
		if !strings.Contains(err.Error(), "invalid") {
			t.Errorf("error %q does not carry the underlying validator's complaint", err)
		}
	})

	t.Run("empty tenant id returns wrapped error", func(t *testing.T) {
		db, err := NewTenantDB(dsn, "")
		if err == nil {
			t.Fatal("NewTenantDB(\"\") = nil, want error")
		}
		if db != nil {
			t.Errorf("NewTenantDB returned non-nil *bun.DB on error path: %v", db)
		}
		if !strings.Contains(err.Error(), "tenant id is empty") {
			t.Errorf("error %q does not carry the validator's \"empty\" complaint", err)
		}
	})

	t.Run("malformed dsn returns parse error", func(t *testing.T) {
		db, err := NewTenantDB("not a dsn %%", "abc")
		if err == nil {
			t.Fatal("NewTenantDB(bad dsn) = nil, want error")
		}
		if db != nil {
			t.Errorf("NewTenantDB(bad dsn) returned non-nil *bun.DB on error path: %v", db)
		}
		if !strings.Contains(err.Error(), "parse dsn") {
			t.Errorf("error %q should carry the parse-dsn prefix", err)
		}
	})
}

// TestEnsureTenantSchemaRejectsInvalidTenantID exercises the validation
// branch of EnsureTenantSchema. The success branch calls
// scoped.RunInTx, which requires a live database connection; that
// path is owned by an integration test (per house-rules, see also the
// TKT-026 decision log entry on the coverage-fix slice). The
// validation branch returns BEFORE the *bun.DB is touched, so a nil
// *bun.DB is sufficient here — the function never dereferences it on
// this path.
//
// The test asserts the error wraps the validator's complaint
// (matching the NewTenantDB error format) so call sites can rely on
// errors.Is / string matching the tenant id and the validation reason.
func TestEnsureTenantSchemaRejectsInvalidTenantID(t *testing.T) {
	cases := []struct {
		name        string
		tenantID    string
		wantSubstrs []string // substrings the wrapped error must contain
	}{
		{
			name:        "uppercase letters rejected",
			tenantID:    "INVALID",
			wantSubstrs: []string{"INVALID", "invalid"},
		},
		{
			name:        "empty id rejected",
			tenantID:    "",
			wantSubstrs: []string{"tenant id is empty"},
		},
		{
			name:        "leading hyphen rejected",
			tenantID:    "-leading",
			wantSubstrs: []string{"-leading", "invalid"},
		},
		{
			name:        "trailing hyphen rejected",
			tenantID:    "trailing-",
			wantSubstrs: []string{"trailing-", "invalid"},
		},
		{
			name:        "underscore rejected",
			tenantID:    "under_score",
			wantSubstrs: []string{"under_score", "invalid"},
		},
		{
			name:        "dot rejected",
			tenantID:    "dot.case",
			wantSubstrs: []string{"dot.case", "invalid"},
		},
		{
			name:        "too long rejected",
			tenantID:    strings.Repeat("a", 65),
			wantSubstrs: []string{"exceeds 64 chars"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// db is nil: the validation branch never touches it. If a
			// future refactor introduces an early `db` dereference,
			// this test will panic and surface the regression.
			err := EnsureTenantSchema(context.Background(), nil, tc.tenantID)
			if err == nil {
				t.Fatalf("EnsureTenantSchema(%q) = nil, want error", tc.tenantID)
			}
			msg := err.Error()
			for _, want := range tc.wantSubstrs {
				if !strings.Contains(msg, want) {
					t.Errorf("EnsureTenantSchema(%q) error %q does not contain %q",
						tc.tenantID, msg, want)
				}
			}
		})
	}
}
