package models

// TKT-317 acceptance tests for the orgs carrier (AC2–AC7, AC10).
//
// VENUE CONTRACT: the sanctioned scratch venue only
// (postgres://csprngtest_app:***@localhost:15432/csprngtest, house-rules
// "Test database venues"), via CSPRNG_RLS_TEST_DATABASE_URL when set,
// else the sanctioned DSN constant. NEVER 5432 — a set DSN without
// ":15432/" is fatal. When the venue is unreachable (pgtest pod
// unscheduled) the tests Skipf loudly (the t262 precedent): a skipped
// bar is a red bar under the ticket's fail-closed grep anchors, never
// a silent green.
//
// WHY NOT EnsureTenantSchema: the FULL pass cannot run on 15432 — its
// extension pass needs CREATE on the database for `vector` and the
// venue role is NOSUPERUSER (t262 measured 2026-10-12). These tests
// therefore build the three tables they need (orgs, providers,
// audit_log) through Bun's own renderer against the LIVE models, then
// apply the CHECK and FK through the production descriptors and
// renderers (OrgsChecks / OrgsForeignKeys, checkConstraintSQL /
// foreignKeyConstraintSQL) — the same statements EnsureTenantSchema
// executes. Scratch schemas only, dropped in Cleanup.

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// orgsVenueDSN is the sanctioned scratch venue (house-rules). Used as
// the fallback when CSPRNG_RLS_TEST_DATABASE_URL is unset, so the
// ticket's AC bars run as written in any lane on this machine.
const orgsVenueDSN = "postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable"

// openOrgsVenueDB opens the admin (unscoped) Bun handle on the
// sanctioned venue, or skips loudly when the venue is unreachable.
func openOrgsVenueDB(t *testing.T, ctx context.Context) *bun.DB {
	t.Helper()
	dsn := orgsVenueDSN
	if raw := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL")); raw != "" {
		dsn = raw
	}
	if !strings.Contains(dsn, ":15432/") {
		t.Fatalf("orgs venue DSN must point at the 15432 scratch venue (STOP LINE: never 5432): %q", dsn)
	}
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open orgs venue DB: %v", err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(ctx); err != nil {
		t.Skipf("sanctioned venue unreachable at 15432 (pgtest pod unscheduled?): %v", err)
	}
	return db
}

// provisionOrgsScratch creates a scratch schema with the orgs,
// providers, and audit_log tables (Bun-rendered from the live models)
// plus the production CHECK and FK, and returns the schema name. The
// schema is dropped in Cleanup.
func provisionOrgsScratch(t *testing.T, ctx context.Context, db *bun.DB) string {
	t.Helper()
	slug := randomScratchSlug(t)
	schema, err := SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	qs := quoteIdent(schema)
	t.Cleanup(func() {
		if _, err := db.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+qs+" CASCADE"); err != nil {
			t.Errorf("drop scratch schema %q: %v", schema, err)
		}
	})
	if _, err := db.ExecContext(ctx, "CREATE SCHEMA "+qs); err != nil {
		t.Fatalf("create scratch schema: %v", err)
	}
	for _, m := range []any{(*Orgs)(nil), (*Provider)(nil), (*AuditLog)(nil)} {
		qualified, err := qualifiedTenantTable(db, qs, m)
		if err != nil {
			t.Fatalf("qualified table for %T: %v", m, err)
		}
		if _, err := db.NewCreateTable().Model(m).ModelTableExpr(qualified).IfNotExists().Exec(ctx); err != nil {
			t.Fatalf("create table for %T: %v", m, err)
		}
	}
	for _, chk := range OrgsChecks {
		if _, err := db.ExecContext(ctx, checkConstraintSQL(qs, chk)); err != nil {
			t.Fatalf("apply CHECK %q: %v", chk.Name, err)
		}
	}
	for _, fk := range OrgsForeignKeys {
		if _, err := db.ExecContext(ctx, foreignKeyConstraintSQL(qs, fk)); err != nil {
			t.Fatalf("apply FK %q: %v", fk.Name, err)
		}
	}
	return schema
}

func insertOrgsRow(t *testing.T, ctx context.Context, db *bun.DB, schema string, row *Orgs) {
	t.Helper()
	qualified := quoteIdent(schema) + "." + quoteIdent("orgs")
	if _, err := db.NewInsert().Model(row).ModelTableExpr(qualified).Exec(ctx); err != nil {
		t.Fatalf("insert orgs row: %v", err)
	}
}

func insertProviderRow(t *testing.T, ctx context.Context, db *bun.DB, schema string, orgID *string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	slug := "orgs-itest-" + strings.ReplaceAll(id.String()[:8], "-", "")
	provider := &Provider{
		ID:          id,
		Slug:        slug,
		OrgID:       orgID,
		DisplayName: "Orgs Fixture",
		Status:      "active",
		KYCStatus:   "pending",
		Credentials: []byte(`[]`),
	}
	qualified := quoteIdent(schema) + "." + quoteIdent("providers")
	if _, err := db.NewInsert().Model(provider).ModelTableExpr(qualified).Exec(ctx); err != nil {
		t.Fatalf("insert provider fixture: %v", err)
	}
	return id
}

func strPtr(s string) *string { return &s }

// TestOrgsFKSetNull (AC2): deleting an org detaches its providers
// instead of deleting them — the provider row survives with org_id
// NULL.
func TestOrgsFKSetNull(t *testing.T) {
	ctx := context.Background()
	db := openOrgsVenueDB(t, ctx)
	schema := provisionOrgsScratch(t, ctx, db)
	qs := quoteIdent(schema)

	insertOrgsRow(t, ctx, db, schema, &Orgs{ID: "org-ac2"})
	providerID := insertProviderRow(t, ctx, db, schema, strPtr("org-ac2"))

	if _, err := db.ExecContext(ctx, `DELETE FROM `+qs+`.orgs WHERE id = 'org-ac2'`); err != nil {
		t.Fatalf("delete org row: %v", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM `+qs+`.providers WHERE id = ?`, providerID).Scan(&n); err != nil {
		t.Fatalf("count provider after org delete: %v", err)
	}
	if n != 1 {
		t.Fatalf("provider row count after org delete = %d, want 1 (detach, not delete)", n)
	}
	var orgID *string
	if err := db.QueryRowContext(ctx, `SELECT org_id FROM `+qs+`.providers WHERE id = ?`, providerID).Scan(&orgID); err != nil {
		t.Fatalf("read provider org_id: %v", err)
	}
	if orgID != nil {
		t.Fatalf("provider org_id after org delete = %q, want NULL (ON DELETE SET NULL)", *orgID)
	}
}

// TestOrgsDetachAudit (AC3): DeleteOrg writes a tenancy-level audit
// entry naming the actor and every detached provider id.
func TestOrgsDetachAudit(t *testing.T) {
	ctx := context.Background()
	db := openOrgsVenueDB(t, ctx)
	schema := provisionOrgsScratch(t, ctx, db)
	qs := quoteIdent(schema)

	insertOrgsRow(t, ctx, db, schema, &Orgs{ID: "org-ac3"})
	p1 := insertProviderRow(t, ctx, db, schema, strPtr("org-ac3"))
	p2 := insertProviderRow(t, ctx, db, schema, strPtr("org-ac3"))

	detached, err := DeleteOrg(ctx, db, schema, "org-ac3", "actor-ac3")
	if err != nil {
		t.Fatalf("DeleteOrg: %v", err)
	}
	want := map[string]bool{p1.String(): true, p2.String(): true}
	if len(detached) != 2 {
		t.Fatalf("DeleteOrg detached = %v, want both provider ids", detached)
	}
	for _, id := range detached {
		if !want[id] {
			t.Fatalf("DeleteOrg detached contains unexpected id %q", id)
		}
	}

	var action, actorID, resourceType, resourceID, metadata string
	if err := db.QueryRowContext(ctx,
		`SELECT action, actor_id, resource_type, resource_id, metadata::text FROM `+qs+`.audit_log WHERE resource_id = 'org-ac3'`).Scan(
		&action, &actorID, &resourceType, &resourceID, &metadata); err != nil {
		t.Fatalf("read detach audit entry: %v", err)
	}
	if action != "org.deleted" || actorID != "actor-ac3" || resourceType != "org" || resourceID != "org-ac3" {
		t.Fatalf("audit entry = (%q, actor %q, %q/%q), want (org.deleted, actor-ac3, org/org-ac3)",
			action, actorID, resourceType, resourceID)
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(metadata), &meta); err != nil {
		t.Fatalf("unmarshal audit metadata: %v", err)
	}
	ids, ok := meta["detached_provider_ids"].([]any)
	if !ok || len(ids) != 2 {
		t.Fatalf("audit metadata detached_provider_ids = %v, want both provider ids", meta["detached_provider_ids"])
	}
	for _, raw := range ids {
		s, _ := raw.(string)
		if !want[s] {
			t.Fatalf("audit metadata names unexpected provider id %q", s)
		}
	}
}

// TestOrgsDetachReevaluatesStatus (AC4): detached providers leave the
// active set (status → inactive), so the booking gates — which refuse
// on !provider.Active only — refuse them until the marketplace
// release re-decides.
func TestOrgsDetachReevaluatesStatus(t *testing.T) {
	ctx := context.Background()
	db := openOrgsVenueDB(t, ctx)
	schema := provisionOrgsScratch(t, ctx, db)
	qs := quoteIdent(schema)

	insertOrgsRow(t, ctx, db, schema, &Orgs{ID: "org-ac4"})
	providerID := insertProviderRow(t, ctx, db, schema, strPtr("org-ac4"))

	if _, err := DeleteOrg(ctx, db, schema, "org-ac4", "actor-ac4"); err != nil {
		t.Fatalf("DeleteOrg: %v", err)
	}
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM `+qs+`.providers WHERE id = ?`, providerID).Scan(&status); err != nil {
		t.Fatalf("read provider status: %v", err)
	}
	if status != "inactive" {
		t.Fatalf("detached provider status = %q, want inactive (left the active set)", status)
	}
}

// TestOrgsSentinelOnlyForOrgAsTenants (AC5): uuid.Nil appears only on
// org-as-tenant rows; every other org row carries NULL.
func TestOrgsSentinelOnlyForOrgAsTenants(t *testing.T) {
	ctx := context.Background()
	db := openOrgsVenueDB(t, ctx)
	schema := provisionOrgsScratch(t, ctx, db)
	qs := quoteIdent(schema)

	nilID := uuid.Nil
	insertOrgsRow(t, ctx, db, schema, &Orgs{ID: "org-tenant", TenantID: &nilID})
	insertOrgsRow(t, ctx, db, schema, &Orgs{ID: "org-plain"})

	isTenant := func(id string) bool {
		var tenantID *uuid.UUID
		if err := db.QueryRowContext(ctx, `SELECT tenant_id FROM `+qs+`.orgs WHERE id = ?`, id).Scan(&tenantID); err != nil {
			t.Fatalf("read orgs.tenant_id for %q: %v", id, err)
		}
		return IsOrgAsTenant(&Orgs{ID: id, TenantID: tenantID})
	}
	if !isTenant("org-tenant") {
		t.Fatal("org-tenant row (uuid.Nil) must be classified org-as-tenant")
	}
	if isTenant("org-plain") {
		t.Fatal("org-plain row (NULL) must NOT be classified org-as-tenant")
	}
	// Exhaustive over the table: no row outside the org-as-tenant
	// classification may carry uuid.Nil.
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM `+qs+`.orgs WHERE tenant_id = '00000000-0000-0000-0000-000000000000' AND id <> 'org-tenant'`).Scan(&n); err != nil {
		t.Fatalf("count sentinel rows outside org-as-tenant: %v", err)
	}
	if n != 0 {
		t.Fatalf("%d rows carry uuid.Nil outside the org-as-tenant row, want 0", n)
	}
}

// TestOrgsTenantIDCheckRejectsThirdValue (AC6): a non-nil, non-sentinel
// tenant_id fails the CHECK.
func TestOrgsTenantIDCheckRejectsThirdValue(t *testing.T) {
	ctx := context.Background()
	db := openOrgsVenueDB(t, ctx)
	schema := provisionOrgsScratch(t, ctx, db)
	qs := quoteIdent(schema)

	third := uuid.New()
	qualified := qs + "." + quoteIdent("orgs")
	if _, err := db.NewInsert().Model(&Orgs{ID: "org-third", TenantID: &third}).ModelTableExpr(qualified).Exec(ctx); err == nil {
		t.Fatal("insert with a third tenant_id value succeeded, want CHECK violation")
	} else if !strings.Contains(err.Error(), "violates check constraint") {
		t.Fatalf("third-value insert error %q does not mention check-constraint violation", err)
	}
	// And the two legal values still insert cleanly (the CHECK is
	// exhaustive, not blanket-rejecting).
	nilID := uuid.Nil
	insertOrgsRow(t, ctx, db, schema, &Orgs{ID: "org-ok-nil", TenantID: &nilID})
	insertOrgsRow(t, ctx, db, schema, &Orgs{ID: "org-ok-null"})
}

// TestOrgsNoOrgWithoutRow (AC7): a provider cannot reference an org
// that has no orgs row — the FK enforces row existence, so org
// creation (the onboarding write path) must write the row in every
// schema the org participates in.
func TestOrgsNoOrgWithoutRow(t *testing.T) {
	ctx := context.Background()
	db := openOrgsVenueDB(t, ctx)
	schema := provisionOrgsScratch(t, ctx, db)
	qs := quoteIdent(schema)

	// No orgs row exists for "ghost": the provider insert must fail
	// the FK rather than dangle.
	ghost := uuid.New()
	slug := "orgs-itest-" + strings.ReplaceAll(ghost.String()[:8], "-", "")
	provider := &Provider{
		ID:          ghost,
		Slug:        slug,
		OrgID:       strPtr("ghost"),
		DisplayName: "Orgs Fixture",
		Status:      "active",
		KYCStatus:   "pending",
		Credentials: []byte(`[]`),
	}
	qualified := qs + "." + quoteIdent("providers")
	if _, err := db.NewInsert().Model(provider).ModelTableExpr(qualified).Exec(ctx); err == nil {
		t.Fatal("provider insert referencing a rowless org succeeded, want FK violation (no org without a row)")
	} else if !strings.Contains(err.Error(), "violates foreign key constraint") {
		t.Fatalf("rowless-org insert error %q does not mention FK violation", err)
	}

	// Once the orgs row exists (the onboarding write), the same
	// provider inserts cleanly.
	insertOrgsRow(t, ctx, db, schema, &Orgs{ID: "ghost"})
	insertProviderRow(t, ctx, db, schema, strPtr("ghost"))
}

// TestOrgsSentinelDoorRefused (AC10): a handle resolving
// tenant_id = uuid.Nil is refused as a cross-tenant read, and the
// sentinel is never a join key to public.tenants (no FK on orgs).
func TestOrgsSentinelDoorRefused(t *testing.T) {
	ctx := context.Background()
	db := openOrgsVenueDB(t, ctx)
	schema := provisionOrgsScratch(t, ctx, db)

	// The door rule is executable without the DB: every resolving
	// attempt is refused.
	nilID := uuid.Nil
	if _, err := ResolveOrgTenantSchema(&Orgs{ID: "org-tenant", TenantID: &nilID}); err == nil {
		t.Fatal("ResolveOrgTenantSchema(uuid.Nil row) succeeded, want refusal (sentinel is not a join key)")
	}
	if _, err := ResolveOrgTenantSchema(&Orgs{ID: "org-plain"}); err == nil {
		t.Fatal("ResolveOrgTenantSchema(NULL row) succeeded, want refusal (no identity to resolve)")
	}
	if _, err := ResolveOrgTenantSchema(nil); err == nil {
		t.Fatal("ResolveOrgTenantSchema(nil) succeeded, want refusal")
	}

	// And structurally: orgs carries no FK at all, so tenant_id can
	// never join to public.tenants (or anywhere else).
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM pg_constraint c JOIN pg_class t ON t.oid = c.conrelid JOIN pg_namespace ns ON ns.oid = t.relnamespace
		 WHERE c.contype = 'f' AND ns.nspname = ? AND t.relname = 'orgs'`, schema).Scan(&n); err != nil {
		t.Fatalf("probe orgs FKs: %v", err)
	}
	if n != 0 {
		t.Fatalf("orgs carries %d FK constraint(s), want 0 (sentinel must never be a join key)", n)
	}
}
