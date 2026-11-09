package provision

// TKT-090: live-DB test for the shared postgres step.
//
// SIGNAL (why this file exists beyond the models-level suite): the
// incident was never in EnsureTenantSchema — it was the step not calling
// it. Hermetic sequencing tests (tenant_tables_test.go) prove order via
// substituted stubs, so they stay green if the step is unwired again;
// only this test executes the REAL provisionPostgresSchema chain (pgx
// CREATE SCHEMA + Bun EnsureTenantSchema over the same DSN, behind the
// tenantSchemaName guard) against live Postgres. One test is enough —
// the step is thin glue; idempotency, public-leak, and runtime-scoping
// depth live in models/tenant_integration_test.go.
//
// CONTRACT: same as the models suite — REQUIRES the dev DB
// (postgres://csprng:csprng@localhost:5432/csprng?sslmode=require) and
// FAILS EXPLICITLY when unreachable (no t.Skip). Randomized scratch slug
// (`itest-<hex>`), t.Cleanup drops ONLY the scratch schema CASCADE.
// No t.Parallel in this package: stub-based hermetic tests swap the same
// package vars this test executes for real.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"testing"

	"github.com/jackc/pgx/v5"
)

const stepItestDBURL = "postgres://csprng:csprng@localhost:5432/csprng?sslmode=require"

// stepItestTenantTables is the exact set of BASE TABLES a provisioned
// tenant schema must contain: one per models.TenantModels() entry, and no
// more. Adding a model to TenantModels() without adding it here fails this
// test (and vice versa) — which is the point: it is the live-venue
// counterpart to the DB-free model≡SQL gate.
var stepItestTenantTables = []string{"bookings", "payment_events", "sessions", "providers", "provider_schedules", "consumers", "org_settings", "audit_log", "audit_log_outbox", "availability_blocks", "availability_overrides", "provider_settings", "org_booking_policies", "recording_artifacts", "users", "ident", "memberships", "invitations", "bootstrap_subject_links", "provider_embeddings", "search_audit_log", "orgs", "policy_overrides", "provider_evidence_submissions", "provider_redemption_tokens"}

// stepSharedPublicTableNames mirrors the models-suite exclusion (TKT-141
// Slice 1): public.users / public.memberships / public.invitations are
// the pre-existing shared tables (anchor + B1/operator grants +
// platform-global invites), not step-DDL leaks. A leaked unqualified
// CREATE TABLE IF NOT EXISTS for one of these names is a structural
// no-op; the shared shapes are pinned by the anchor guard and the
// PublicModels registration.
var stepSharedPublicTableNames = map[string]bool{"users": true, "memberships": true, "invitations": true}

// stepScratchSlug mints `itest-<8 hex>` (hyphenated, like the models
// suite): hyphens are legal per ValidateSlug and the step must handle
// them — the pgx half double-quotes the schema identifier, so
// `CREATE SCHEMA IF NOT EXISTS "tenant_itest-…"` parses. The slug stays
// randomized per run so the suite is re-runnable and name-collision-free.
func stepScratchSlug(t *testing.T) string {
	t.Helper()
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return "itest-" + hex.EncodeToString(b[:])
}

// stepListTables returns the BASE TABLE names in schema, straight from
// information_schema.
func stepListTables(t *testing.T, ctx context.Context, conn *pgx.Conn, schema string) map[string]bool {
	t.Helper()
	rows, err := conn.Query(ctx,
		"SELECT table_name FROM information_schema.tables WHERE table_schema = $1 AND table_type = 'BASE TABLE'", schema)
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

// TestProvisionPostgresSchemaCreatesTablesLive runs the REAL shared step
// (the func both CLI Provision and journey RunStep dispatch through) for
// a scratch slug and pins: schema tenant_<scratch> holds the full
// stepItestTenantTables set, public holds none of them, and a re-run
// converges idempotently.
func TestProvisionPostgresSchemaCreatesTablesLive(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, stepItestDBURL)
	if err != nil {
		t.Fatalf("connect test DB (%s): %v — start the dev DB (Tilt `postgres` 5432 forward) and re-run", stepItestDBURL, err)
	}
	defer conn.Close(ctx)

	slug := stepScratchSlug(t)
	schema := SchemaNameForSlug(slug)
	// Cleanup dials its own connection: the main conn is closed by the
	// deferred Close below before t.Cleanup callbacks run.
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), stepItestDBURL)
		if err != nil {
			t.Errorf("cleanup connect: %v", err)
			return
		}
		defer c.Close(context.Background())
		if _, err := c.Exec(context.Background(), `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`); err != nil {
			t.Errorf("drop scratch schema %q: %v", schema, err)
		}
	})

	// First run: the wiring the incident was missing.
	if err := provisionPostgresSchema(ctx, stepItestDBURL, slug); err != nil {
		t.Fatalf("provisionPostgresSchema(%q): %v", slug, err)
	}
	got := stepListTables(t, ctx, conn, schema)
	for _, want := range stepItestTenantTables {
		if !got[want] {
			t.Errorf("schema %q missing table %q (have %v)", schema, want, got)
		}
	}
	if len(got) != len(stepItestTenantTables) {
		t.Errorf("schema %q has %d tables, want %d (%v)", schema, len(got), len(stepItestTenantTables), got)
	}
	pub := stepListTables(t, ctx, conn, "public")
	for _, name := range stepItestTenantTables {
		if stepSharedPublicTableNames[name] {
			continue
		}
		if pub[name] {
			t.Errorf("public.%s exists — step DDL leaked out of its schema", name)
		}
	}

	// Re-run: idempotent convergence (empty-schema fill + no-op).
	if err := provisionPostgresSchema(ctx, stepItestDBURL, slug); err != nil {
		t.Fatalf("provisionPostgresSchema(%q) re-run: %v", slug, err)
	}
	if again := stepListTables(t, ctx, conn, schema); len(again) != len(stepItestTenantTables) {
		t.Errorf("after re-run schema %q has %d tables, want %d (%v)",
			schema, len(again), len(stepItestTenantTables), again)
	}
}
