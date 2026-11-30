package models

// TKT-316z / ADR-027a D13 — venue integration proof for the org-as-tenant
// sentinel row EnsureTenantSchema mints at schema-creation time.
// pgtest 15432 only, never 5432, never the durable cluster, never a
// role/database of our own making: the sanctioned scratch venue with a
// per-suite drop-at-start database csprngtest_tenant_sentinel_models.
//
// Three behaviors pinned:
//   1. A schema materialised by this build carries exactly one sentinel
//      row: tenant_id = uuid.Nil, id = app-minted uuid-as-TEXT (never
//      NULL, never the uuid.Nil value, never a third uuid.Nil cell).
//   2. Re-running EnsureTenantSchema is a no-op for the sentinel: no
//      second row is minted and the existing row is preserved.
//   3. No retroactive placement: a schema whose orgs table predates this
//      build (simulated by pre-creating it here) is left untouched —
//      zero sentinel rows, zero rewrites of existing rows.
//
// The full public chain is never applied here; EnsureTenantSchema is
// self-contained and needs no public carriers.

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/testvenue"
)

const sentinelVenuePackage = "tenant_sentinel_models" // derives csprngtest_tenant_sentinel_models

func sentinelVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedIntegrationVenueDSN
	}
	if !strings.Contains(base, ":15432") {
		t.Fatalf("refusing venue: DSN does not name port 15432 — the scratch venue lives on 15432, never 5432 (got %q)", redactIntegrationDSN(base))
	}
	probe, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open the venue: %v", err)
	}
	defer func() { _ = probe.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := probe.PingContext(ctx); err != nil {
		t.Skipf("pgtest venue unreachable (%v) — probe port 15432 first; recorded as NOT RUN", err)
		return "", false
	}
	return base, true
}

func openSentinelScratch(t *testing.T, ctx context.Context, base string) (*bun.DB, *sql.DB) {
	t.Helper()
	scratch := testvenue.MustDropAndRecreate(t, base, sentinelVenuePackage)
	sqlDB, err := sql.Open("pgx", scratch)
	if err != nil {
		t.Fatalf("open scratch: %v", err)
	}
	// Keep the raw handle for probes; Bun rides it.
	return bun.NewDB(sqlDB, pgdialect.New()), sqlDB
}

func TestEnsureTenantSchemaMintsSentinelRow(t *testing.T) {
	base, ok := sentinelVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	db, sqlDB := openSentinelScratch(t, ctx, base)
	defer func() { _ = db.Close() }()
	defer func() { _ = sqlDB.Close() }()

	tenantID := "316z" + strings.ToLower(uuid.NewString()[:8])
	if err := EnsureTenantSchema(ctx, db, tenantID); err != nil {
		t.Fatalf("EnsureTenantSchema: %v", err)
	}

	schema := "tenant_" + tenantID
	var (
		count        int
		rowTenantID  uuid.UUID
		rowID        string
		nullTenantID int
	)
	if err := sqlDB.QueryRowContext(ctx,
		`SELECT count(*) FROM "`+schema+`"."orgs"`).Scan(&count); err != nil {
		t.Fatalf("count orgs: %v", err)
	}
	if count != 1 {
		t.Fatalf("orgs carries %d rows, want exactly 1 (the sentinel)", count)
	}
	if err := sqlDB.QueryRowContext(ctx,
		`SELECT tenant_id, id FROM "`+schema+`"."orgs" LIMIT 1`).Scan(&rowTenantID, &rowID); err != nil {
		t.Fatalf("read orgs row: %v", err)
	}
	if rowTenantID != uuid.Nil {
		t.Fatalf("sentinel tenant_id = %s, want uuid.Nil", rowTenantID)
	}
	parsed, err := uuid.Parse(rowID)
	if err != nil {
		t.Fatalf("sentinel id %q is not uuid-shaped: %v", rowID, err)
	}
	if parsed == uuid.Nil {
		t.Fatal("sentinel id is uuid.Nil — R21 forbids the uuid.Nil value in the id cell")
	}
	if err := sqlDB.QueryRowContext(ctx,
		`SELECT count(*) FROM "`+schema+`"."orgs" WHERE tenant_id IS NULL`).Scan(&nullTenantID); err != nil {
		t.Fatalf("count NULL sentinels: %v", err)
	}
	if nullTenantID != 0 {
		t.Fatalf("orgs carries %d NULL-tenant rows — the SaaS lane never mints a NULL sentinel (FA lane only)", nullTenantID)
	}

	// Re-run: no second sentinel, row preserved.
	if err := EnsureTenantSchema(ctx, db, tenantID); err != nil {
		t.Fatalf("EnsureTenantSchema re-run: %v", err)
	}
	var preserved string
	if err := sqlDB.QueryRowContext(ctx,
		`SELECT count(*), min(id) FROM "`+schema+`"."orgs"`).Scan(&count, &preserved); err != nil {
		t.Fatalf("re-read orgs: %v", err)
	}
	if count != 1 || preserved != rowID {
		t.Fatalf("re-run changed the sentinel: count=%d id=%s want count=1 id=%s", count, preserved, rowID)
	}
}

func TestEnsureTenantSchemaNeverBackfillsSentinel(t *testing.T) {
	base, ok := sentinelVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	db, sqlDB := openSentinelScratch(t, ctx, base)
	defer func() { _ = db.Close() }()
	defer func() { _ = sqlDB.Close() }()

	// Simulate a pre-this-build schema: orgs exists WITHOUT a sentinel.
	tenantID := "legacy" + strings.ToLower(uuid.NewString()[:6])
	schema := "tenant_" + tenantID
	if _, err := sqlDB.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS "`+schema+`"`); err != nil {
		t.Fatalf("pre-create schema: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, `
		CREATE TABLE "`+schema+`"."orgs" (
			id TEXT PRIMARY KEY,
			tenant_id UUID,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			CONSTRAINT orgs_tenant_id_sentinel_chk
				CHECK (tenant_id IS NULL OR tenant_id = '00000000-0000-0000-0000-000000000000')
		)`); err != nil {
		t.Fatalf("pre-create orgs: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx,
		`INSERT INTO "`+schema+`"."orgs" (id, tenant_id) VALUES ('legacy-null-row', NULL)`); err != nil {
		t.Fatalf("seed legacy NULL row: %v", err)
	}

	if err := EnsureTenantSchema(ctx, db, tenantID); err != nil {
		t.Fatalf("EnsureTenantSchema on legacy schema: %v", err)
	}

	var count, nilCount int
	if err := sqlDB.QueryRowContext(ctx,
		`SELECT count(*), count(*) FILTER (WHERE tenant_id IS NULL) FROM "`+schema+`"."orgs"`).Scan(&count, &nilCount); err != nil {
		t.Fatalf("read orgs: %v", err)
	}
	if count != 1 || nilCount != 1 {
		t.Fatalf("legacy schema changed: rows=%d null-rows=%d, want 1/1 (no retroactive placement)", count, nilCount)
	}
}
