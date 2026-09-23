package models

// TKT-090: REAL-database integration tests pinning tenant DDL/runtime
// scoping — the class of bug hermetic fakes cannot catch (the dead
// search_path hook shipped because every hermetic test observed SQL
// without executing it).
//
// CONTRACT: these tests REQUIRE the dev DB
// (postgres://csprng:csprng@localhost:5432/csprng?sslmode=require —
// Tilt `postgres` 5432 forward or equivalent) and FAIL EXPLICITLY when
// it is unreachable. No t.Skip gate: silent skips are exactly how the
// hook bug survived, and this matches the repo precedent
// (journey/store_bun_adapter_integration_test.go).
//
// Isolation: every test mints a randomized scratch slug (`itest-<hex>`)
// so runs are re-runnable and name-collision-free; t.Cleanup drops ONLY
// the scratch schema CASCADE. Existing `tenant_*` schemas, `public.*`
// (except a decoy this file creates and removes itself), and
// `tenant_template` are never touched.
//
// Tests run sequentially within this package (no t.Parallel): the
// NewTenantDB test briefly creates a same-named `public.providers`
// decoy, and concurrent "nothing leaked into public" reads from sibling
// tests would race it. Randomized names keep the suite parallel-safe by
// construction for future parallelization.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/google/uuid"
)

// itestDBURL is the dev-DB DSN, hardcoded exactly like the existing
// adapter integration precedent — no env indirection, no fallback.
const itestDBURL = "postgres://csprng:csprng@localhost:5432/csprng?sslmode=require"

// itestTenantTables is the full set TenantModels() must materialize per
// tenant schema (order matches TenantModels for diagnosability).
var itestTenantTables = []string{"bookings", "sessions", "providers", "provider_schedules", "consumers", "org_settings", "audit_log", "audit_log_outbox", "availability_blocks", "availability_overrides", "provider_settings", "org_booking_policies"}

// openItestDB opens the admin (unscoped) Bun handle and fails LOUDLY
// when the dev DB is unreachable — never Skip.
func openItestDB(t *testing.T, ctx context.Context) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", itestDBURL)
	if err != nil {
		t.Fatalf("open test DB: %v", err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping test DB (%s): %v — start the dev DB (Tilt `postgres` 5432 forward) and re-run", itestDBURL, err)
	}
	return db
}

// randomScratchSlug mints `itest-<8 hex>` — lowercase alnum with one
// interior hyphen, valid per ValidateTenantID, unique per test run.
func randomScratchSlug(t *testing.T) string {
	t.Helper()
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return "itest-" + hex.EncodeToString(b[:])
}

// dropScratchSchemaAfter registers cleanup dropping ONLY the scratch
// schema derived from slug. It resolves the name through SchemaName so
// the dropped schema is by construction the one the test created.
func dropScratchSchemaAfter(t *testing.T, ctx context.Context, db *bun.DB, slug string) {
	t.Helper()
	schema, err := SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	t.Cleanup(func() {
		if _, err := db.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+quoteIdent(schema)+" CASCADE"); err != nil {
			t.Errorf("drop scratch schema %q: %v", schema, err)
		}
	})
}

// listTables returns the BASE TABLE names in schema via
// information_schema — ground truth from the server, not the driver.
func listTables(t *testing.T, ctx context.Context, db *bun.DB, schema string) map[string]bool {
	t.Helper()
	rows, err := db.QueryContext(ctx,
		"SELECT table_name FROM information_schema.tables WHERE table_schema = ? AND table_type = 'BASE TABLE'", schema)
	if err != nil {
		t.Fatalf("list tables in %q: %v", schema, err)
	}
	defer rows.Close()
	got := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		got[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate tables in %q: %v", schema, err)
	}
	return got
}

// assertTenantSchemaComplete fails unless schema holds exactly the five
// tenant tables (no more, no fewer).
func assertTenantSchemaComplete(t *testing.T, ctx context.Context, db *bun.DB, schema string) {
	t.Helper()
	got := listTables(t, ctx, db, schema)
	for _, want := range itestTenantTables {
		if !got[want] {
			t.Errorf("schema %q missing table %q (have %v)", schema, want, got)
		}
	}
	if len(got) != len(itestTenantTables) {
		t.Errorf("schema %q has %d tables, want %d (%v)", schema, len(got), len(itestTenantTables), got)
	}
}

// assertPublicHasNoTenantTables fails if ANY tenant table name resolves
// in public — the exact regression of the dead-hook incident (DDL ran
// under default search_path, so tables silently landed in public).
func assertPublicHasNoTenantTables(t *testing.T, ctx context.Context, db *bun.DB) {
	t.Helper()
	got := listTables(t, ctx, db, "public")
	for _, name := range itestTenantTables {
		if got[name] {
			t.Errorf("public.%s exists — tenant DDL leaked out of its schema (have %v)", name, got)
		}
	}
}

// TestEnsureTenantSchemaCreatesTablesInTenantSchemaOnly is the incident
// regression test: on a scratch slug, EnsureTenantSchema must create all
// five tables inside tenant_<scratch> and NOTHING in public. Pre-1341896
// (dead search_path hook) this fails with five tables in public and an
// empty tenant schema.
func TestEnsureTenantSchemaCreatesTablesInTenantSchemaOnly(t *testing.T) {
	ctx := context.Background()
	db := openItestDB(t, ctx)
	slug := randomScratchSlug(t)
	schema, err := SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	dropScratchSchemaAfter(t, ctx, db, slug)

	if err := EnsureTenantSchema(ctx, db, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", slug, err)
	}

	assertTenantSchemaComplete(t, ctx, db, schema)
	assertPublicHasNoTenantTables(t, ctx, db)
}

// TestEnsureTenantSchemaIdempotentAndConvergesEmptySchema pins the two
// halves of the TKT-090 re-run contract against live Postgres:
// (a) a pre-existing EMPTY schema (e.g. live tenant_aasdasdad2 —
// recreated here as scratch, never touched) converges to the full table
// set; (b) a second EnsureTenantSchema is a no-op that preserves rows.
func TestEnsureTenantSchemaIdempotentAndConvergesEmptySchema(t *testing.T) {
	ctx := context.Background()
	db := openItestDB(t, ctx)
	slug := randomScratchSlug(t)
	schema, err := SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	dropScratchSchemaAfter(t, ctx, db, slug)

	// Pre-existing empty schema, as left by the unwired provision path.
	if _, err := db.ExecContext(ctx, "CREATE SCHEMA "+quoteIdent(schema)); err != nil {
		t.Fatalf("pre-create empty schema %q: %v", schema, err)
	}
	if got := listTables(t, ctx, db, schema); len(got) != 0 {
		t.Fatalf("scratch schema %q not empty: %v", schema, got)
	}

	// Convergence: empty schema fills on next run.
	if err := EnsureTenantSchema(ctx, db, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q) on empty schema: %v", slug, err)
	}
	assertTenantSchemaComplete(t, ctx, db, schema)

	// Seed a row so the re-run proves data survival, not just DDL.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO `+quoteIdent(schema)+`.`+quoteIdent("providers")+` (id, display_name, status) VALUES ('p_itest', 'Itest', 'active')`); err != nil {
		t.Fatalf("seed provider row: %v", err)
	}

	// Idempotency: re-run is a no-op and keeps the row.
	if err := EnsureTenantSchema(ctx, db, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q) re-run: %v", slug, err)
	}
	assertTenantSchemaComplete(t, ctx, db, schema)
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM `+quoteIdent(schema)+`.`+quoteIdent("providers")+` WHERE id = 'p_itest'`).Scan(&n); err != nil {
		t.Fatalf("count seeded row: %v", err)
	}
	if n != 1 {
		t.Errorf("seeded row count = %d, want 1 — re-run was not a no-op", n)
	}
	assertPublicHasNoTenantTables(t, ctx, db)
}

// TestNewTenantDBRuntimeScoping pins that INSERT/SELECT through the
// search_path-pinned handle land in the tenant schema: a same-named
// decoy public.providers (full-column, so a mis-scoped write would land
// as data, not error) must stay empty while the tenant-side row reads
// back. The handle's SHOW search_path is asserted as the mechanism pin.
func TestNewTenantDBRuntimeScoping(t *testing.T) {
	ctx := context.Background()
	admin := openItestDB(t, ctx)
	slug := randomScratchSlug(t)
	schema, err := SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	dropScratchSchemaAfter(t, ctx, admin, slug)

	if err := EnsureTenantSchema(ctx, admin, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", slug, err)
	}
	assertTenantSchemaComplete(t, ctx, admin, schema)

	// Decoy: same-named public.providers. Created only when absent (the
	// normal case — public is clean); a pre-existing stray is reused and
	// NEVER dropped, with its initial count as the baseline.
	var decoyPreExisting bool
	var decoyBaseline int
	if err := admin.QueryRowContext(ctx,
		"SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name='providers'").Scan(&decoyBaseline); err != nil {
		t.Fatalf("probe public.providers: %v", err)
	}
	decoyPreExisting = decoyBaseline > 0
	if decoyPreExisting {
		if err := admin.QueryRowContext(ctx, `SELECT count(*) FROM public.providers`).Scan(&decoyBaseline); err != nil {
			t.Fatalf("count pre-existing public.providers: %v", err)
		}
	} else {
		if _, err := admin.ExecContext(ctx, `CREATE TABLE public.providers (
			id TEXT PRIMARY KEY,
			org_id TEXT,
			display_name TEXT NOT NULL,
			status TEXT NOT NULL,
			kyc_status TEXT NOT NULL DEFAULT 'pending',
			credentials JSONB NOT NULL DEFAULT '[]',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`); err != nil {
			t.Fatalf("create decoy public.providers: %v", err)
		}
		t.Cleanup(func() {
			if _, err := admin.ExecContext(context.Background(), `DROP TABLE IF EXISTS public.providers`); err != nil {
				t.Errorf("drop decoy public.providers: %v", err)
			}
		})
	}

	tenantDB, err := NewTenantDB(itestDBURL, slug)
	if err != nil {
		t.Fatalf("NewTenantDB(%q): %v", slug, err)
	}
	t.Cleanup(func() { _ = tenantDB.Close() })
	if err := tenantDB.PingContext(ctx); err != nil {
		t.Fatalf("ping tenant handle: %v", err)
	}

	// Mechanism pin: every pooled connection is born scoped.
	var searchPath string
	if err := tenantDB.QueryRowContext(ctx, "SHOW search_path").Scan(&searchPath); err != nil {
		t.Fatalf("SHOW search_path: %v", err)
	}
	if searchPath != quoteIdent(schema) && searchPath != schema {
		t.Errorf("tenant handle search_path = %q, want %q", searchPath, schema)
	}

	// INSERT through the tenant handle (unqualified model — scoping must
	// come from the handle, not the query).
	prov := &Provider{ID: uuid.New(), Slug: "p_scope", DisplayName: "Scope", Status: "active", KYCStatus: "pending", Credentials: []byte(`[]`)}
	if _, err := tenantDB.NewInsert().Model(prov).Exec(ctx); err != nil {
		t.Fatalf("insert provider via tenant handle: %v", err)
	}

	// SELECT reads tenant-side.
	got := &Provider{ID: prov.ID}
	if err := tenantDB.NewSelect().Model(got).Where("id = ?", prov.ID).Scan(ctx); err != nil {
		t.Fatalf("select provider via tenant handle: %v", err)
	}
	if got.DisplayName != "Scope" {
		t.Errorf("tenant-side DisplayName = %q, want %q", got.DisplayName, "Scope")
	}

	// Decoy stays at baseline — nothing leaked into public.
	var publicN int
	if err := admin.QueryRowContext(ctx, `SELECT count(*) FROM public.providers`).Scan(&publicN); err != nil {
		t.Fatalf("count decoy public.providers: %v", err)
	}
	if publicN != decoyBaseline {
		t.Errorf("public.providers count = %d, want baseline %d (pre-existing=%v) — write leaked out of tenant schema",
			publicN, decoyBaseline, decoyPreExisting)
	}

	// Tenant side holds exactly the one row.
	var tenantN int
	if err := admin.QueryRowContext(ctx,
		`SELECT count(*) FROM `+quoteIdent(schema)+`.`+quoteIdent("providers")+` WHERE id = 'p_scope'`).Scan(&tenantN); err != nil {
		t.Fatalf("count tenant providers row: %v", err)
	}
	if tenantN != 1 {
		t.Errorf("tenant providers row count = %d, want 1", tenantN)
	}
}
