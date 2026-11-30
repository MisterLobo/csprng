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
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// itestDBURL is the dev-DB DSN, hardcoded exactly like the existing
// adapter integration precedent — no env indirection, no fallback.
const itestDBURL = "postgres://csprng:csprng@localhost:5432/csprng?sslmode=require"

// itestTenantTables is the full set TenantModels() must materialize per
// tenant schema (order matches TenantModels for diagnosability).
var itestTenantTables = []string{"bookings", "payment_events", "sessions", "providers", "provider_schedules", "consumers", "org_settings", "audit_log", "audit_log_outbox", "availability_blocks", "availability_overrides", "provider_settings", "org_booking_policies", "recording_artifacts", "users", "ident", "memberships", "invitations", "provider_embeddings", "search_audit_log", "bootstrap_subject_links", "policy_overrides", "orgs", "provider_evidence_submissions", "provider_redemption_tokens", "provider_activation_outbox", "price_changes", "mint_dedup_ledger", "market_wrapped_api_key", "first_admin_passports", "first_admin_passport_invites", "walk_positions", "booking_confirmed_outbox", "live_session_trigger_job"} // TKT-367: +provider_activation_outbox; TKT-316n: +price_changes +mint_dedup_ledger; TKT-316r: +market_wrapped_api_key; TKT-316o: +first_admin_passports +first_admin_passport_invites +walk_positions; TKT-207aa: +booking_confirmed_outbox; TKT-207ab: +live_session_trigger_job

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

// assertTenantSchemaComplete fails unless schema holds exactly the
// itestTenantTables set (no more, no fewer).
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

// sharedPublicTableNames are tenant-table names that LEGITIMATELY exist
// in public (TKT-141 Slice 1): the shared email anchor (public.users),
// B1/operator grants (public.memberships), and platform-global invites
// (public.invitations). The leak check below skips them — a leaked
// unqualified CREATE TABLE IF NOT EXISTS for one of these names is a
// structural no-op against the existing shared table, and the shared
// shapes are pinned elsewhere (the anchor guard for users,
// PublicModels registration + migrations for memberships/invitations).
// Every other tenant-table name must stay out of public.
var sharedPublicTableNames = map[string]bool{"users": true, "memberships": true, "invitations": true}

// assertPublicHasNoTenantTables fails if ANY tenant table name resolves
// in public — the exact regression of the dead-hook incident (DDL ran
// under default search_path, so tables silently landed in public).
func assertPublicHasNoTenantTables(t *testing.T, ctx context.Context, db *bun.DB) {
	t.Helper()
	got := listTables(t, ctx, db, "public")
	for _, name := range itestTenantTables {
		if sharedPublicTableNames[name] {
			continue
		}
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

	// Seed one canonical UUID provider so the re-run proves data survival,
	// not just DDL. p_itest belongs in Slug, never in the UUID ID column.
	providerID := uuid.New()
	providerSlug := "p_itest-" + providerID.String()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO `+quoteIdent(schema)+`.`+quoteIdent("providers")+
			` (id, slug, display_name, status) VALUES (?, ?, 'Itest', 'active')`, providerID, providerSlug); err != nil {
		t.Fatalf("seed provider row: %v", err)
	}

	// Idempotency: re-run is a no-op and keeps the row.
	if err := EnsureTenantSchema(ctx, db, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q) re-run: %v", slug, err)
	}
	assertTenantSchemaComplete(t, ctx, db, schema)
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM `+quoteIdent(schema)+`.`+quoteIdent("providers")+` WHERE id = ?`, providerID).Scan(&n); err != nil {
		t.Fatalf("count seeded row: %v", err)
	}
	if n != 1 {
		t.Errorf("seeded row count = %d, want 1 — re-run was not a no-op", n)
	}
	assertPublicHasNoTenantTables(t, ctx, db)
}

// TestEnsureTenantSchemaConvergesLegacyTextEntityIDsLive proves the
// per-tenant path handles a pre-existing TEXT/VARCHAR shape (the behavior
// CREATE TABLE IF NOT EXISTS alone cannot provide), preserves valid UUID
// values, reruns idempotently, and resolves the provider PK through its
// native UUID index.
func TestEnsureTenantSchemaConvergesLegacyTextEntityIDsLive(t *testing.T) {
	ctx := context.Background()
	db := openItestDB(t, ctx)
	slug := randomScratchSlug(t)
	schema, err := SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	dropScratchSchemaAfter(t, ctx, db, slug)
	if _, err := db.ExecContext(ctx, "CREATE SCHEMA "+quoteIdent(schema)); err != nil {
		t.Fatalf("create legacy scratch schema: %v", err)
	}
	qs := quoteIdent(schema)
	legacyDDL := []string{
		`CREATE TABLE ` + qs + `.providers (
			id TEXT PRIMARY KEY,
			-- TKT-262: slug/display_name/status are NOT NULL without
			-- defaults since 000001, so any populated providers table
			-- the chain ever produced carries them; a fixture that
			-- omitted them models a shape no migration ever created
			-- (same principle as the TKT-213 bookings note below).
			slug TEXT NOT NULL,
			display_name TEXT NOT NULL,
			status TEXT NOT NULL,
			default_schedule_id UUID
		)`,
		// TKT-262: display_name is NOT NULL without default since
		// 000001 (same historically-mandatory principle as above).
		`CREATE TABLE ` + qs + `.consumers (id TEXT PRIMARY KEY, display_name TEXT NOT NULL)`,
		`CREATE TABLE ` + qs + `.bookings (
			id UUID PRIMARY KEY,
			-- TKT-262: org_id/created_by are NOT NULL without defaults
			-- since 000001 (same historically-mandatory principle).
			org_id TEXT NOT NULL,
			created_by TEXT NOT NULL,
			provider_id VARCHAR NOT NULL,
			consumer_id VARCHAR NOT NULL,
			-- TKT-213: the single-winner slot exclusion names status,
			-- slot_start and slot_end, and EnsureTenantSchema now applies it
			-- to every materialised schema. The three columns carry DEFAULTs
			-- so the legacy seed INSERT below (which names only the id and
			-- the two converted entity keys) is unchanged, and one seeded row
			-- cannot conflict with itself. They are here because the fixture
			-- must model a legacy shape the chain could actually have
			-- produced: bookings has carried these columns since 000001, so
			-- a tenant schema without them cannot exist, and a fixture that
			-- omitted them was testing a shape no migration ever created.
			status TEXT NOT NULL DEFAULT 'pending',
			slot_start TIMESTAMPTZ NOT NULL DEFAULT '2030-01-01T10:00:00Z'::timestamptz,
			slot_end TIMESTAMPTZ NOT NULL DEFAULT '2030-01-01T11:00:00Z'::timestamptz
		)`,
		`CREATE TABLE ` + qs + `.sessions (
			id UUID PRIMARY KEY,
			booking_id UUID NOT NULL,
			-- TKT-262: status is NOT NULL without default since 000001
			-- (same historically-mandatory principle as providers above).
			status TEXT NOT NULL,
			provider_id VARCHAR NOT NULL,
			consumer_id VARCHAR NOT NULL
		)`,
		`CREATE TABLE ` + qs + `.provider_schedules (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			provider_id UUID NOT NULL,
			name TEXT NOT NULL DEFAULT 'Default',
			description TEXT NOT NULL DEFAULT '',
			is_default BOOLEAN NOT NULL DEFAULT false,
			weekly_schedule JSONB NOT NULL DEFAULT '[]',
			valid_from TIMESTAMPTZ NOT NULL DEFAULT now(),
			valid_until TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE ` + qs + `.availability_blocks (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			provider_id TEXT NOT NULL,
			name TEXT NOT NULL,
			day_of_week SMALLINT NOT NULL,
			start_local TIME NOT NULL,
			end_local TIME NOT NULL,
			timezone TEXT NOT NULL,
			buffer_minutes INTEGER NOT NULL DEFAULT 0,
			is_active BOOLEAN NOT NULL DEFAULT true,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE ` + qs + `.availability_overrides (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			provider_id TEXT NOT NULL,
			start_date DATE NOT NULL,
			end_date DATE NOT NULL,
			start_local TIME,
			end_local TIME,
			timezone TEXT NOT NULL,
			is_blocking BOOLEAN NOT NULL DEFAULT true,
			reason TEXT,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE ` + qs + `.provider_settings (
			provider_id TEXT PRIMARY KEY,
			slot_duration_minutes INTEGER NOT NULL DEFAULT 60,
			booking_pending_timeout_minutes INTEGER NOT NULL DEFAULT 15,
			confirmation_timeout_hours INTEGER NOT NULL DEFAULT 48,
			timezone TEXT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
	}
	for _, statement := range legacyDDL {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("create legacy table: %v", err)
		}
	}

	providerID, consumerID, bookingID := uuid.New(), uuid.New(), uuid.New()
	scheduleID := uuid.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.providers (id, slug, display_name, status) VALUES (?, ?, 'Itest Provider', 'active')`, providerID.String(), "p_itest-"+providerID.String()); err != nil {
		t.Fatalf("seed legacy provider: %v", err)
	}
	// Enough rows for PostgreSQL's primary-key equality planner to prefer the
	// UUID B-tree without disabling sequential scans.
	if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.providers (id, slug, display_name, status) SELECT g_id, 'p_bulk-' || g_id, 'Bulk Legacy', 'active' FROM (SELECT gen_random_uuid()::text AS g_id FROM generate_series(1, 1000)) s`); err != nil {
		t.Fatalf("seed provider index population: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.consumers (id, display_name) VALUES (?, 'Legacy Consumer')`, consumerID.String()); err != nil {
		t.Fatalf("seed legacy consumer: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.bookings (id, org_id, provider_id, consumer_id, created_by) VALUES (?, 'org_itest', ?, ?, 'seed')`, bookingID, providerID.String(), consumerID.String()); err != nil {
		t.Fatalf("seed legacy booking: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.sessions (id, booking_id, provider_id, consumer_id, status) VALUES (?, ?, ?, ?, 'live')`, uuid.New(), bookingID, providerID.String(), consumerID.String()); err != nil {
		t.Fatalf("seed legacy session: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.provider_schedules (id, provider_id) VALUES (?, ?)`, scheduleID, providerID); err != nil {
		t.Fatalf("seed legacy schedule: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE `+qs+`.providers SET default_schedule_id = ? WHERE id = ?`, scheduleID, providerID.String()); err != nil {
		t.Fatalf("set legacy default schedule: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.availability_blocks (provider_id, name, day_of_week, start_local, end_local, timezone) VALUES (?, 'Monday', 0, '09:00', '17:00', 'UTC')`, providerID.String()); err != nil {
		t.Fatalf("seed legacy block: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.availability_overrides (provider_id, start_date, end_date, timezone) VALUES (?, '2026-10-01', '2026-10-02', 'UTC')`, providerID.String()); err != nil {
		t.Fatalf("seed legacy override: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.provider_settings (provider_id, timezone) VALUES (?, 'UTC')`, providerID.String()); err != nil {
		t.Fatalf("seed legacy settings: %v", err)
	}

	if err := EnsureTenantSchema(ctx, db, slug); err != nil {
		t.Fatalf("converge legacy entity IDs: %v", err)
	}
	for _, conversion := range TenantEntityIDTypeConversions {
		var dataType string
		if err := db.QueryRowContext(ctx,
			`SELECT data_type FROM information_schema.columns
			 WHERE table_schema = ? AND table_name = ? AND column_name = ?`,
			schema, conversion.Table, conversion.Column,
		).Scan(&dataType); err != nil {
			t.Fatalf("inspect converted %s.%s: %v", conversion.Table, conversion.Column, err)
		}
		if dataType != "uuid" {
			t.Errorf("%s.%s type = %q, want uuid", conversion.Table, conversion.Column, dataType)
		}
	}
	var roundTrip string
	if err := db.QueryRowContext(ctx, `SELECT id::text FROM `+qs+`.providers WHERE id = ?`, providerID).Scan(&roundTrip); err != nil {
		t.Fatalf("read UUID round-trip: %v", err)
	}
	if roundTrip != providerID.String() {
		t.Errorf("provider round-trip = %q, want %q", roundTrip, providerID)
	}

	// A native UUID equality lookup must use the providers primary-key index;
	// no p.id::text workaround is present in this migration-path proof.
	rows, err := db.QueryContext(ctx, `EXPLAIN SELECT id FROM `+qs+`.providers WHERE id = '`+providerID.String()+`'`)
	if err != nil {
		t.Fatalf("EXPLAIN provider lookup: %v", err)
	}
	defer rows.Close()
	var planLines []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatalf("scan EXPLAIN row: %v", err)
		}
		planLines = append(planLines, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate EXPLAIN rows: %v", err)
	}
	plan := strings.Join(planLines, " ")
	usesIndex := strings.Contains(plan, "Index Scan") || strings.Contains(plan, "Index Only Scan")
	if !usesIndex || !strings.Contains(plan, "providers_pkey") {
		t.Fatalf("provider UUID lookup did not use providers_pkey: %s", plan)
	}

	if err := EnsureTenantSchema(ctx, db, slug); err != nil {
		t.Fatalf("idempotent UUID convergence re-run: %v", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM `+qs+`.bookings WHERE provider_id = ? AND consumer_id = ?`, providerID, consumerID).Scan(&count); err != nil {
		t.Fatalf("count converted booking: %v", err)
	}
	if count != 1 {
		t.Errorf("converted booking count = %d, want 1", count)
	}
}

func TestEnsureTenantSchemaRejectsNonUUIDIdentityWithoutChanges(t *testing.T) {
	ctx := context.Background()
	db := openItestDB(t, ctx)
	slug := randomScratchSlug(t)
	schema, err := SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	dropScratchSchemaAfter(t, ctx, db, slug)
	qs := quoteIdent(schema)
	if _, err := db.ExecContext(ctx, `CREATE SCHEMA `+quoteIdent(schema)); err != nil {
		t.Fatalf("create malformed-identity scratch schema: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE `+qs+`.providers (id TEXT PRIMARY KEY)`); err != nil {
		t.Fatalf("create legacy provider table: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.providers (id) VALUES ('p_legacy')`); err != nil {
		t.Fatalf("insert malformed identity: %v", err)
	}

	err = EnsureTenantSchema(ctx, db, slug)
	if err == nil {
		t.Fatal("non-UUID identity was silently accepted")
	}
	for _, want := range []string{"providers.id has 1 non-UUID value", "reviewed identity-reconciliation/backfill ticket", "no rows changed"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("preflight error %q missing %q", err, want)
		}
	}
	var dataType, value string
	if err := db.QueryRowContext(ctx,
		`SELECT data_type FROM information_schema.columns
		 WHERE table_schema = ? AND table_name = 'providers' AND column_name = 'id'`, schema,
	).Scan(&dataType); err != nil {
		t.Fatalf("inspect rejected provider type: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT id FROM `+qs+`.providers WHERE id = 'p_legacy'`).Scan(&value); err != nil {
		t.Fatalf("malformed row was changed or removed: %v", err)
	}
	if dataType != "text" || value != "p_legacy" {
		t.Fatalf("post-reject shape = (%s, %q), want (text, p_legacy)", dataType, value)
	}
}

func TestEnsureTenantSchemaRejectsOrphanAndCrossProviderSchedule(t *testing.T) {
	t.Run("orphan", func(t *testing.T) {
		ctx := context.Background()
		db := openItestDB(t, ctx)
		slug := randomScratchSlug(t)
		schema, err := SchemaName(slug)
		if err != nil {
			t.Fatal(err)
		}
		dropScratchSchemaAfter(t, ctx, db, slug)
		qs := quoteIdent(schema)
		for _, statement := range []string{
			`CREATE SCHEMA ` + quoteIdent(schema),
			`CREATE TABLE ` + qs + `.providers (id TEXT PRIMARY KEY)`,
			`CREATE TABLE ` + qs + `.provider_settings (provider_id TEXT PRIMARY KEY, timezone TEXT NOT NULL)`,
		} {
			if _, err := db.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		orphanID := uuid.New()
		if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.provider_settings (provider_id, timezone) VALUES (?, 'UTC')`, orphanID.String()); err != nil {
			t.Fatal(err)
		}
		err = EnsureTenantSchema(ctx, db, slug)
		if err == nil || !strings.Contains(err.Error(), "provider_settings.provider_id has 1 orphan") {
			t.Fatalf("orphan preflight error = %v", err)
		}
	})

	t.Run("cross-provider default schedule", func(t *testing.T) {
		ctx := context.Background()
		db := openItestDB(t, ctx)
		slug := randomScratchSlug(t)
		schema, err := SchemaName(slug)
		if err != nil {
			t.Fatal(err)
		}
		dropScratchSchemaAfter(t, ctx, db, slug)
		qs := quoteIdent(schema)
		for _, statement := range []string{
			`CREATE SCHEMA ` + quoteIdent(schema),
			`CREATE TABLE ` + qs + `.providers (id TEXT PRIMARY KEY, default_schedule_id UUID)`,
			`CREATE TABLE ` + qs + `.provider_schedules (id UUID PRIMARY KEY, provider_id UUID NOT NULL)`,
		} {
			if _, err := db.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		ownerID, otherID, scheduleID := uuid.New(), uuid.New(), uuid.New()
		if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.providers (id) VALUES (?), (?)`, ownerID.String(), otherID.String()); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.provider_schedules (id, provider_id) VALUES (?, ?)`, scheduleID, ownerID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE `+qs+`.providers SET default_schedule_id = ? WHERE id = ?`, scheduleID, otherID.String()); err != nil {
			t.Fatal(err)
		}
		err = EnsureTenantSchema(ctx, db, slug)
		if err == nil || !strings.Contains(err.Error(), "providers.default_schedule_id has 1 cross-provider schedule reference") {
			t.Fatalf("schedule ownership preflight error = %v", err)
		}
	})
}

func TestEnsureTenantSchemaRejectsDuplicateCanonicalSettingsIdentity(t *testing.T) {
	ctx := context.Background()
	db := openItestDB(t, ctx)
	slug := randomScratchSlug(t)
	schema, err := SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	dropScratchSchemaAfter(t, ctx, db, slug)
	qs := quoteIdent(schema)
	if _, err := db.ExecContext(ctx, `CREATE SCHEMA `+quoteIdent(schema)); err != nil {
		t.Fatalf("create duplicate-identity scratch schema: %v", err)
	}
	for _, statement := range []string{
		`CREATE TABLE ` + qs + `.providers (id TEXT PRIMARY KEY)`,
		`CREATE TABLE ` + qs + `.provider_settings (provider_id TEXT PRIMARY KEY, timezone TEXT NOT NULL)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("create duplicate fixture table: %v", err)
		}
	}
	providerID := uuid.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.providers (id) VALUES (?)`, providerID.String()); err != nil {
		t.Fatal(err)
	}
	for _, spelling := range []string{providerID.String(), strings.ToUpper(providerID.String())} {
		if _, err := db.ExecContext(ctx, `INSERT INTO `+qs+`.provider_settings (provider_id, timezone) VALUES (?, 'UTC')`, spelling); err != nil {
			t.Fatal(err)
		}
	}

	err = EnsureTenantSchema(ctx, db, slug)
	if err == nil || !strings.Contains(err.Error(), "provider_settings.provider_id has 1 duplicate UUID group") {
		t.Fatalf("duplicate canonical UUID error = %v", err)
	}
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
		`SELECT count(*) FROM `+quoteIdent(schema)+`.`+quoteIdent("providers")+` WHERE id = ?`, prov.ID).Scan(&tenantN); err != nil {
		t.Fatalf("count tenant providers row: %v", err)
	}
	if tenantN != 1 {
		t.Errorf("tenant providers row count = %d, want 1", tenantN)
	}
}
