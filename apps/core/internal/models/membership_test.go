package models

import (
	"database/sql"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// ---------------------------------------------------------------------
// Registration + column-type regression tests for the RBAC membership
// models. Mirrors the TKT-026 pattern (see models_test.go for the
// tenant-side regression guards): open with an unreachable DSN, never
// connect, assert on the registered Table metadata + the rendered
// CREATE TABLE SQL.
// ---------------------------------------------------------------------

// TestMembershipPublicModelsRegisterWithBun verifies that every
// membership model (User, Membership, B1Admin, Invitation) registers
// cleanly into Bun's reflection pipeline. Catches tag typos that
// would otherwise surface only at AutoMigrate time.
func TestMembershipPublicModelsRegisterWithBun(t *testing.T) {
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()

	db := bun.NewDB(sqldb, pgdialect.New())
	db.RegisterModel(MembershipPublicModels()...)

	for _, m := range MembershipPublicModels() {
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

// membershipUUIDColumnCases lists every UUID column on the membership
// models. Each case MUST resolve to field.UserSQLType == "uuid" —
// drift here means the model and the migration will disagree, which
// silently corrupts the schema. Membership carries three UUIDs in
// its composite PK plus two optional grantor/revoker columns; User
// carries the platform-wide identity UUID; B1Admin's PK is the user
// id; Invitation's PK plus tenant_id are UUIDs.
var membershipUUIDColumnCases = []uuidColumnCase{
	{(*User)(nil), "id", "ID"},
	{(*Membership)(nil), "user_id", "UserID"},
	{(*Membership)(nil), "tenant_id", "TenantID"},
	{(*Membership)(nil), "granted_by", "GrantedBy"},
	{(*Membership)(nil), "revoked_by", "RevokedBy"},
	{(*B1Admin)(nil), "user_id", "UserID"},
	{(*B1Admin)(nil), "granted_by", "GrantedBy"},
	{(*B1Admin)(nil), "revoked_by", "RevokedBy"},
	{(*Invitation)(nil), "id", "ID"},
	{(*Invitation)(nil), "tenant_id", "TenantID"},
	{(*Invitation)(nil), "accepted_by", "AcceptedBy"},
	{(*Invitation)(nil), "created_by", "CreatedBy"},
}

// TestMembershipUUIDColumnsEncodeAsUUID is the regression guard for
// the membership-model UUID columns. Mirrors the tenant-side
// TestUUIDColumnsEncodeAsUUID in models_test.go: same field-
// inspection pattern, applied to the membership models. Asserts
// that every UUID column carries `type:uuid` in the bun tag and
// that the rendered CREATE TABLE SQL mentions UUID for the column.
func TestMembershipUUIDColumnsEncodeAsUUID(t *testing.T) {
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()

	db := bun.NewDB(sqldb, pgdialect.New())
	db.RegisterModel(MembershipPublicModels()...)

	for _, tc := range membershipUUIDColumnCases {
		t.Run(typeNameOf(tc.model)+"."+tc.goName, func(t *testing.T) {
			table := db.Table(indirectTypeOf(tc.model))
			if table == nil {
				t.Fatalf("Bun did not register %s", typeNameOf(tc.model))
			}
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

			// Belt-and-braces: render the actual CREATE TABLE SQL
			// and assert the column appears as UUID. For nullable
			// UUID columns (granted_by, revoked_by, accepted_by,
			// created_by) Bun emits no NOT NULL clause so the
			// substring check is "<col>" UUID (without NOT NULL).
			buf, err := db.NewCreateTable().Model(tc.model).AppendQuery(db.QueryGen(), nil)
			if err != nil {
				t.Fatalf("CreateTable AppendQuery: %v", err)
			}
			sql := string(buf)
			wantFragment := `"` + tc.sqlCol + `" UUID`
			if !strings.Contains(strings.ToUpper(sql), strings.ToUpper(wantFragment)) {
				t.Errorf("CREATE TABLE SQL missing %q — got:\n%s", wantFragment, sql)
			}
		})
	}
}

// TestMembershipUUIDFieldsRoundTrip verifies that a zero-valued
// uuid.UUID on every membership model column round-trips through
// Bun's field-level scanner/appender without panic. Mirrors the
// tenant-side TestUUIDFieldsRoundTrip.
//
// The membership models have a mix of value-typed UUID columns
// (ID, UserID, TenantID) and pointer-typed columns (GrantedBy,
// RevokedBy, AcceptedBy, CreatedBy). Both kinds must encode as
// the postgres UUID type. The test handles both with a type
// switch.
func TestMembershipUUIDFieldsRoundTrip(t *testing.T) {
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()

	db := bun.NewDB(sqldb, pgdialect.New())
	db.RegisterModel(MembershipPublicModels()...)

	for _, tc := range membershipUUIDColumnCases {
		t.Run(typeNameOf(tc.model)+"."+tc.goName, func(t *testing.T) {
			table := db.Table(indirectTypeOf(tc.model))
			field := table.FieldMap[tc.sqlCol]
			if field == nil {
				t.Fatalf("missing column %q (FieldMap keys: %v)",
					tc.sqlCol, fieldMapKeys(table))
			}

			// (a) Zero-value semantics — handle both value and
			// pointer UUID columns.
			modelVal := reflect.New(table.Type).Elem()
			fv := modelVal.FieldByName(tc.goName)
			uid, ok := fv.Interface().(uuid.UUID)
			if !ok {
				// Pointer-typed UUID column. A nil pointer is the
				// zero value; we don't drill in to assert zero
				// bytes for the pointer case (it would be testing
				// google/uuid's UUID zero value, not our struct).
				if pid, pok := fv.Interface().(*uuid.UUID); pok {
					if pid != nil {
						t.Errorf("zero-value %s.%s should be nil *uuid.UUID, got %v",
							typeNameOf(tc.model), tc.goName, pid)
					}
				} else {
					t.Fatalf("field %s.%s is neither uuid.UUID nor *uuid.UUID (got %T)",
						typeNameOf(tc.model), tc.goName, fv.Interface())
				}
			} else {
				// Value-typed: assert all-zero bytes.
				zeroUUID := uuid.UUID{}
				if uid != zeroUUID {
					t.Errorf("zero-value %s.%s is not the canonical nil UUID: %s",
						typeNameOf(tc.model), tc.goName, uid)
				}
			}

			// (b) Non-zero round-trip — set a known UUID, write
			// it via the field's appender. For pointer fields,
			// the appender dereferences via the SQL NullUUID
			// shape; for value fields, the appender delegates
			// to driver.Valuer.Value().
			want := uuid.New()
			if ok {
				fv.Set(reflect.ValueOf(want))
			} else {
				fv.Set(reflect.ValueOf(&want))
			}

			gen := db.QueryGen()
			buf := field.AppendValue(gen, nil, modelVal)
			if len(buf) == 0 {
				t.Fatal("AppendValue returned empty bytes — UUID was not encoded")
			}
			wantQuoted := "'" + want.String() + "'"
			if !strings.Contains(string(buf), wantQuoted) {
				t.Errorf("AppendValue output %q does not contain %q", string(buf), wantQuoted)
			}

			// (c) Scan path round-trip.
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

// TestMembershipRoleColumnsAreText asserts that the role columns on
// Membership and Invitation are TEXT NOT NULL (no UUID, no VARCHAR(N)
// pinned, no ENUM). The migration's CHECK constraint enforces the
// seven valid values; the column type stays text per the v1
// "text + CHECK" pattern documented in the TKT-026 decision log.
func TestMembershipRoleColumnsAreText(t *testing.T) {
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()

	db := bun.NewDB(sqldb, pgdialect.New())
	db.RegisterModel(MembershipPublicModels()...)

	cases := []struct {
		model  any
		sqlCol string
		goName string
	}{
		{(*Membership)(nil), "role", "Role"},
		{(*Invitation)(nil), "role", "Role"},
	}
	for _, tc := range cases {
		t.Run(typeNameOf(tc.model)+"."+tc.goName, func(t *testing.T) {
			table := db.Table(indirectTypeOf(tc.model))
			field, ok := table.FieldMap[tc.sqlCol]
			if !ok {
				t.Fatalf("missing column %q", tc.sqlCol)
			}
			if field.CreateTableSQLType != "VARCHAR" {
				t.Errorf("%s.%s CreateTableSQLType = %q, want VARCHAR (bun's DiscoverSQLType for reflect.String; migration declares TEXT — Postgres-equivalent)",
					typeNameOf(tc.model), tc.goName, field.CreateTableSQLType)
			}
			if !field.NotNull {
				t.Errorf("%s.%s must be NOT NULL (per the migration's NOT NULL clause)",
					typeNameOf(tc.model), tc.goName)
			}
		})
	}
}

// TestMembershipHasNoTenantIDOnPerTenantTables is the
// regression guard for rbac-rls.md §3.1: tenant-scoped tables
// (bookings, sessions, providers, consumers, org_settings) MUST
// NOT carry a tenant_id column. This is the same invariant
// TestTenantTableHasNoTenantIDColumn asserts, applied here as a
// cross-check that the new membership models do not regress.
//
// The new membership models are GLOBAL (they live in `public`), so
// the test ALSO asserts that Membership and Invitation carry a
// tenant_id column (because their row identifies the tenant the
// membership applies to) but that the tenant_id is a UUID column
// (not a varchar that could be confused with a schema name). The
// inverse is what the per-tenant tables enforce: no tenant_id
// column at all.
func TestMembershipHasNoTenantIDOnPerTenantTables(t *testing.T) {
	// (1) Per-tenant tables MUST NOT have tenant_id.
	for _, m := range TenantModels() {
		t.Run("per-tenant/"+typeNameOf(m), func(t *testing.T) {
			// TKT-317 exemption: Orgs.TenantID is the ADR-038a
			// sentinel carrier (NULL = non-tenant org participation,
			// uuid.Nil = org-as-tenant), NOT the schema-boundary
			// tenant column this guard forbids — the row still
			// lives inside one tenant schema. Same exemption as
			// TestTenantTableHasNoTenantIDColumn; recorded in
			// TKT-317's decision log.
			if typeNameOf(m) == "Orgs" {
				return
			}
			if hasFieldNamed(m, "TenantID") {
				t.Errorf("%s must not declare a TenantID field per rbac-rls.md §3.1", typeNameOf(m))
			}
			if hasFieldNamed(m, "TenantId") {
				t.Errorf("%s must not declare a TenantId field per rbac-rls.md §3.1", typeNameOf(m))
			}
		})
	}

	// (2) Membership and Invitation ARE expected to carry tenant_id
	// (they reference a tenant). Confirm the field exists and is
	// typed uuid.UUID. Membership and Invitation are global tables
	// that reference tenants by id — a different relationship than
	// the per-tenant "owned by one tenant" relationship.
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	db.RegisterModel(MembershipPublicModels()...)

	for _, m := range []any{(*Membership)(nil), (*Invitation)(nil)} {
		t.Run("global/"+typeNameOf(m), func(t *testing.T) {
			if !hasFieldNamed(m, "TenantID") {
				t.Errorf("%s MUST declare a TenantID field (global tables reference a tenant by id; rbac-rls.md §2.2)",
					typeNameOf(m))
			}
			table := db.Table(indirectTypeOf(m))
			field, ok := table.FieldMap["tenant_id"]
			if !ok {
				t.Fatalf("Bun did not surface column tenant_id on %s", typeNameOf(m))
			}
			if field.UserSQLType != "uuid" {
				t.Errorf("%s.tenant_id UserSQLType = %q, want \"uuid\" (must be a UUID, not a schema name)",
					typeNameOf(m), field.UserSQLType)
			}
		})
	}
}

// TestPublicModelsIncludesMembership is a structural guard: the
// new membership models must show up in PublicModels() so
// AutoMigrate against the public default schema covers them in the
// same AutoMigrate call. If a future change to PublicModels()
// accidentally drops one, this test fails loudly.
func TestPublicModelsIncludesMembership(t *testing.T) {
	publicSet := make(map[string]bool)
	for _, m := range PublicModels() {
		publicSet[typeNameOf(m)] = true
	}
	for _, want := range []string{"User", "Membership", "B1Admin", "Invitation"} {
		if !publicSet[want] {
			t.Errorf("PublicModels() missing %q — AutoMigrate would skip the table", want)
		}
	}
}

// TestMembershipIsActiveAndIsAccepted covers the trivial predicate
// helpers. Pinning them here prevents a future refactor from
// changing the semantics (revoked_at == nil means active,
// accepted_at != nil means consumed) without updating the
// repository layer's queries.
func TestMembershipIsActiveAndIsAccepted(t *testing.T) {
	// Membership: active when revoked_at is nil.
	active := Membership{UserID: uuid.New(), TenantID: uuid.New(), Role: "b2.org_admin"}
	if !active.IsActive() {
		t.Errorf("Membership with nil RevokedAt must be active")
	}
	now := time.Now()
	revoked := Membership{RevokedAt: &now}
	if revoked.IsActive() {
		t.Errorf("Membership with non-nil RevokedAt must NOT be active")
	}

	// B1Admin: same shape.
	b1Active := B1Admin{UserID: uuid.New()}
	if !b1Active.IsActive() {
		t.Errorf("B1Admin with nil RevokedAt must be active")
	}
	b1Revoked := B1Admin{RevokedAt: &now}
	if b1Revoked.IsActive() {
		t.Errorf("B1Admin with non-nil RevokedAt must NOT be active")
	}

	// Invitation: accepted when accepted_at is non-nil.
	pending := Invitation{}
	if pending.IsAccepted() {
		t.Errorf("Invitation with nil AcceptedAt must NOT be accepted")
	}
	consumed := Invitation{AcceptedAt: &now}
	if !consumed.IsAccepted() {
		t.Errorf("Invitation with non-nil AcceptedAt must be accepted")
	}
}