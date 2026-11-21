package authz

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/models"
)

// Scratch-venue enrollment proof for the TKT-208c party-row writer
// (AC2 + AC3 + AC5 shapes): runs ensureTenantIdentityTx end-to-end
// against the SANCTIONED scratch venue only (15432, via
// CSPRNG_RLS_TEST_DATABASE_URL), never the durable 5432 cluster —
// the STOP LINE. When the variable is unset the suite skips loudly
// (the migrate_venue_test.go precedent), so the hermetic gate is
// never turned red by an unprovisioned venue. When set, every
// failure is fatal.
//
// What it proves, on real per-tenant tables born from the LIVE
// models (EnsureTenantSchema):
//   - AC2 (consumer): a consumer enrollment commits triple + consumer
//     party row atomically — consumers.user_id = the identity's id,
//     display_name = the ceremony name — and a forced-failure
//     rollback removes ALL FOUR rows (the party insert lives in the
//     ceremony transaction, not beside it).
//   - AC3 (no phantom row): an org-admin enrollment (B2 role, no
//     single owning party) commits the triple ONLY — consumers and
//     providers stay empty.
//   - Provider arm: a provider enrollment commits triple + provider
//     row with a minted slug and the linkage.
//   - The Q3 DROP is real on a newborn schema: users has NO
//     display_name column (information_schema), while the party
//     rows carry it.
func TestPartyRowWriterScratchVenue(t *testing.T) {
	dsn := os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CSPRNG_RLS_TEST_DATABASE_URL not set — skipping the TKT-208c scratch-venue proof; set it to the 15432 scratch DSN to run")
	}
	if !strings.Contains(dsn, ":15432/") {
		t.Fatalf("CSPRNG_RLS_TEST_DATABASE_URL must point at the 15432 scratch venue (STOP LINE: never 5432): %q", dsn)
	}
	ctx := context.Background()

	admin, err := models.NewSchemaScopedDB(dsn, "public")
	if err != nil {
		t.Fatalf("open scratch admin handle: %v", err)
	}
	defer func() { _ = admin.Close() }()
	if err := admin.PingContext(ctx); err != nil {
		t.Fatalf("ping scratch venue (%s): %v — provision pgtest and re-run; NOTHING was applied", dsn, err)
	}

	slug := fmt.Sprintf("t208c-%s", strings.ReplaceAll(uuid.NewString()[:8], "-", ""))
	schema, err := models.SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	})
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatalf("create scratch schema: %v", err)
	}
	// EnsureTenantSchema takes the tenant ID (slug) and derives the
	// schema itself; the schema must exist first (it does, above).
	if err := models.EnsureTenantSchema(ctx, admin, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", slug, err)
	}

	// Q3 on a newborn schema: users has no display_name column.
	var usersDisplayName int
	if err := admin.QueryRowContext(ctx,
		`SELECT count(*) FROM information_schema.columns
		 WHERE table_schema = ? AND table_name = 'users' AND column_name = 'display_name'`,
		schema).Scan(&usersDisplayName); err != nil {
		t.Fatalf("inspect users columns: %v", err)
	}
	if usersDisplayName != 0 {
		t.Fatalf("users.display_name still exists on a newborn schema — the 000040 DROP is not in effect")
	}
	// And the linkage columns exist, nullable, no default.
	for _, table := range []string{"consumers", "providers"} {
		var nullable, def string
		if err := admin.QueryRowContext(ctx,
			`SELECT is_nullable, COALESCE(column_default, '')
			 FROM information_schema.columns
			 WHERE table_schema = ? AND table_name = ? AND column_name = 'user_id'`,
			schema, table).Scan(&nullable, &def); err != nil {
			t.Fatalf("inspect %s.user_id: %v", table, err)
		}
		if nullable != "YES" || def != "" {
			t.Fatalf("%s.user_id must be NULLABLE with no default, got nullable=%s default=%q", table, nullable, def)
		}
	}

	opener := func(s string) (*bun.DB, error) {
		return models.NewSchemaScopedDB(dsn, s)
	}
	store := NewBunTenantIdentityStore(admin, opener)
	channel := TenantChannel{Slug: slug, TenantID: uuid.New(), Schema: schema}

	rowCount := func(table string) int {
		var n int
		if err := admin.QueryRowContext(ctx, `SELECT count(*) FROM "`+schema+`"."`+table+`"`).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		return n
	}

	// --- AC2: consumer enrollment commits triple + party row. ---
	consumerID := uuid.New()
	req := TenantEnrollment{
		Channel:     channel,
		UserID:      consumerID,
		LoginID:     "sub_consumer_208c",
		Role:        RoleConsumer,
		Record:      []byte("verifier-envelope-consumer"),
		DisplayName: "Scratch Consumer",
	}
	ident, created, err := store.EnsureIdentity(ctx, req)
	if err != nil {
		t.Fatalf("EnsureIdentity(consumer): %v", err)
	}
	if !created || ident.UserID != consumerID {
		t.Fatalf("EnsureIdentity(consumer) created=%v user=%s, want created=true user=%s", created, ident.UserID, consumerID)
	}
	var consumerRow models.Consumer
	tenantDB, err := models.NewSchemaScopedDB(dsn, schema)
	if err != nil {
		t.Fatalf("open tenant handle: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()
	if err := tenantDB.NewSelect().Model(&consumerRow).Where("user_id = ?", consumerID).Scan(ctx); err != nil {
		t.Fatalf("read consumer party row: %v", err)
	}
	if consumerRow.DisplayName != "Scratch Consumer" {
		t.Fatalf("consumer display_name = %q, want the ceremony name", consumerRow.DisplayName)
	}
	if consumerRow.UserID == nil || *consumerRow.UserID != consumerID {
		t.Fatalf("consumer user_id linkage = %v, want %s", consumerRow.UserID, consumerID)
	}
	for _, table := range []string{"users", "ident", "memberships"} {
		if rowCount(table) != 1 {
			t.Fatalf("after consumer enrollment: %s count = %d, want 1", table, rowCount(table))
		}
	}
	if rowCount("providers") != 0 {
		t.Fatalf("consumer enrollment must not write a provider row")
	}

	// --- Rollback arm: forced failure removes all four rows. ---
	rollbackID := uuid.New()
	rollbackReq := TenantEnrollment{
		Channel:     channel,
		UserID:      rollbackID,
		LoginID:     "sub_rollback_208c",
		Role:        RoleConsumer,
		Record:      []byte("verifier-envelope-rollback"),
		DisplayName: "Rollback Consumer",
	}
	err = tenantDB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, _, err := ensureTenantIdentityTx(ctx, tx, rollbackReq, time.Now(), false); err != nil {
			return err
		}
		return errors.New("forced failure (TKT-208c rollback arm)")
	})
	if err == nil {
		t.Fatal("forced-failure transaction must return the forced error")
	}
	for _, table := range []string{"users", "ident", "memberships", "consumers"} {
		want := 1 // only the committed consumer enrollment above
		if got := rowCount(table); got != want {
			t.Fatalf("after rollback: %s count = %d, want %d (rollback must remove triple + party row)", table, got, want)
		}
	}

	// --- Provider arm: triple + provider row with minted slug. ---
	providerID := uuid.New()
	providerReq := TenantEnrollment{
		Channel:     channel,
		UserID:      providerID,
		LoginID:     "sub_provider_208c",
		Role:        RoleProvider,
		Record:      []byte("verifier-envelope-provider"),
		DisplayName: "Scratch Provider",
	}
	if _, created, err := store.EnsureIdentity(ctx, providerReq); err != nil || !created {
		t.Fatalf("EnsureIdentity(provider) created=%v err=%v", created, err)
	}
	var providerRow models.Provider
	if err := tenantDB.NewSelect().Model(&providerRow).Where("user_id = ?", providerID).Scan(ctx); err != nil {
		t.Fatalf("read provider party row: %v", err)
	}
	if providerRow.Slug != providerSlugForUser(providerID) || providerRow.DisplayName != "Scratch Provider" {
		t.Fatalf("provider row slug=%q name=%q, want minted slug + ceremony name", providerRow.Slug, providerRow.DisplayName)
	}

	// --- AC3: org-admin enrollment writes NO party row. ---
	orgID := uuid.New()
	orgReq := TenantEnrollment{
		Channel:     channel,
		UserID:      orgID,
		LoginID:     "sub_orgadmin_208c",
		Role:        RoleOrgAdmin,
		Record:      []byte("verifier-envelope-org"),
		DisplayName: "Org Admin",
	}
	if _, created, err := store.EnsureIdentity(ctx, orgReq); err != nil || !created {
		t.Fatalf("EnsureIdentity(org admin) created=%v err=%v", created, err)
	}
	if got, want := rowCount("consumers"), 1; got != want {
		t.Fatalf("org-admin enrollment wrote a consumer row: consumers count = %d, want %d", got, want)
	}
	if got, want := rowCount("providers"), 1; got != want {
		t.Fatalf("org-admin enrollment wrote a provider row: providers count = %d, want %d", got, want)
	}
	var orgParty int
	if err := admin.QueryRowContext(ctx,
		`SELECT (SELECT count(*) FROM "`+schema+`".consumers WHERE user_id = ?)
		       + (SELECT count(*) FROM "`+schema+`".providers WHERE user_id = ?)`,
		orgID, orgID).Scan(&orgParty); err != nil {
		t.Fatalf("count org party rows: %v", err)
	}
	if orgParty != 0 {
		t.Fatalf("org-owned enrollment materialized %d party row(s) — no phantom row allowed", orgParty)
	}
}
