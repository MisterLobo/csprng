package authz

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/csprng/core/internal/db"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// ---------------------------------------------------------------------
// Bun record repo: SQL shape (DB-free) + typed-error mapping
// ---------------------------------------------------------------------

// fakeRecordDB opens a *bun.DB on the in-package fake driver
// registered in bun_repo_test.go ("csprngauthz": empty rows, no
// network). Same test binary, so the registration is shared —
// this file only consumes it.
func fakeRecordDB(t *testing.T) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("csprngauthz", "")
	if err != nil {
		t.Fatalf("sql.Open fake: %v", err)
	}
	t.Cleanup(func() { _ = sqldb.Close() })
	return bun.NewDB(sqldb, pgdialect.New())
}

func renderRaw(t *testing.T, db *bun.DB, query string, args ...any) string {
	t.Helper()
	b, err := db.NewRaw(query, args...).AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	return string(b)
}

// TestBunRecordSQLMatchesMigration asserts the record SQL is
// column-for-column aligned with 000005_opaque_records.up.sql +
// 000010_opaque_records_user_id.up.sql: the SELECT names every
// column the table carries (including the TKT-127 user_id FK),
// and the upsert writes (sub, tenant_id, user_id, record) with
// the re-enrollment overwrite semantics (record + tenant
// refreshed, user_id converged monotonically via COALESCE so
// legacy writes never clear it, created_at preserved) RETURNING
// the full row.
func TestBunRecordSQLMatchesMigration(t *testing.T) {
	db := fakeRecordDB(t)

	sel := renderRaw(t, db, selectOpaqueRecordSQL, "sub_01")
	for _, frag := range []string{
		"public.opaque_records",
		"sub", "tenant_id", "user_id", "record", "created_at", "updated_at",
		"WHERE sub = ",
	} {
		if !strings.Contains(sel, frag) {
			t.Errorf("select SQL missing %q — got:\n%s", frag, sel)
		}
	}

	tid := uuid.New()
	uid := uuid.New()
	up := renderRaw(t, db, upsertOpaqueRecordSQL, "sub_01", tid, uid, []byte("rec"))
	for _, frag := range []string{
		"public.opaque_records",
		"ON CONFLICT (sub) DO UPDATE",
		"EXCLUDED.tenant_id",
		"EXCLUDED.user_id",
		"EXCLUDED.record",
		"RETURNING sub, tenant_id, user_id, record, created_at, updated_at",
	} {
		if !strings.Contains(up, frag) {
			t.Errorf("upsert SQL missing %q — got:\n%s", frag, up)
		}
	}
	if strings.Contains(up, "created_at = EXCLUDED") {
		t.Errorf("upsert must preserve created_at across re-enrollment — got:\n%s", up)
	}
}

// TestBunRecordGetNotFound proves the empty-result path maps to
// ErrRecordNotFound (sql.ErrNoRows → typed sentinel, mirroring
// GetMembership) without a live Postgres.
func TestBunRecordGetNotFound(t *testing.T) {
	repo := NewBunOpaqueRecordRepository(fakeRecordDB(t))
	ctx := db.WithTenantContext(context.Background(), uuid.New(), false)
	if _, err := repo.GetRecord(ctx, "no-such-sub"); !errors.Is(err, ErrRecordNotFound) {
		t.Errorf("want ErrRecordNotFound, got %v", err)
	}
}

// TestBunRecordFailClosed covers the fail-fast branches that never
// touch the DB: nil handle, bad sub shape, empty bytes.
func TestBunRecordFailClosed(t *testing.T) {
	ctx := context.Background()
	var nilRepo *BunOpaqueRecordRepository
	if _, err := nilRepo.GetRecord(ctx, "s"); !errors.Is(err, ErrRecordStoreUnavailable) {
		t.Errorf("nil repo Get: want ErrRecordStoreUnavailable, got %v", err)
	}
	if err := nilRepo.PutRecord(ctx, OpaqueRecord{Sub: "s", Record: []byte("r")}); !errors.Is(err, ErrRecordStoreUnavailable) {
		t.Errorf("nil repo Put: want ErrRecordStoreUnavailable, got %v", err)
	}

	repo := NewBunOpaqueRecordRepository(fakeRecordDB(t))
	if _, err := repo.GetRecord(ctx, ""); !errors.Is(err, ErrInvalidSub) {
		t.Errorf("empty sub: want ErrInvalidSub, got %v", err)
	}
	if err := repo.PutRecord(ctx, OpaqueRecord{Sub: "s"}); err == nil {
		t.Errorf("empty record bytes: want error, got nil")
	}
}

// TestRecordTenantOrNil pins the NULL rendering for B1 rows: nil
// stays nil (NULL in SQL), non-nil unwraps to the UUID value.
func TestRecordTenantOrNil(t *testing.T) {
	if recordTenantOrNil(nil) != nil {
		t.Errorf("nil tenant must render nil (SQL NULL)")
	}
	tid := uuid.New()
	got, ok := recordTenantOrNil(&tid).(uuid.UUID)
	if !ok || got != tid {
		t.Errorf("non-nil tenant must unwrap, got %v", recordTenantOrNil(&tid))
	}
}

// ---------------------------------------------------------------------
// Mapping: DTO ↔ domain
// ---------------------------------------------------------------------

func TestRecordMappingRoundTrip(t *testing.T) {
	tid := uuid.New()
	domain := OpaqueRecord{
		Sub: "sub_01", TenantID: &tid, Record: []byte("record-bytes"),
	}
	dto := recordFromDomain(domain)
	back, err := recordToDomain(dto)
	if err != nil {
		t.Fatalf("recordToDomain: %v", err)
	}
	if back.Sub != domain.Sub || string(back.Record) != string(domain.Record) {
		t.Errorf("round-trip mismatch: %+v", back)
	}
	if back.TenantID == nil || *back.TenantID != tid {
		t.Errorf("tenant mismatch: %v", back.TenantID)
	}
	// Mutation isolation: the DTO must not alias the domain bytes.
	dto.Record[0] = 'X'
	if back.Record[0] == 'X' {
		t.Errorf("mapping aliases bytes across the boundary")
	}
}

func TestRecordMappingNilTenant(t *testing.T) {
	back, err := recordToDomain(recordFromDomain(OpaqueRecord{Sub: "b1-sub", Record: []byte("r")}))
	if err != nil {
		t.Fatalf("recordToDomain: %v", err)
	}
	if back.TenantID != nil {
		t.Errorf("B1 row must keep nil TenantID, got %v", back.TenantID)
	}
}

func TestRecordMappingRejectsEmptySub(t *testing.T) {
	if _, err := recordToDomain(recordFromDomain(OpaqueRecord{Record: []byte("r")})); !errors.Is(err, ErrInvalidSub) {
		t.Errorf("empty sub row: want ErrInvalidSub, got %v", err)
	}
}
