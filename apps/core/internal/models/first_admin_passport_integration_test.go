package models

// TKT-316o — venue integration proofs for the ephemeral first-admin
// passport substrate (000057_ephemeral_passport_session pair). pgtest
// :15432 only, never :5432, never the durable cluster, never a
// role/database of our own making: the shared sanctioned pgtest scratch
// venue, drop-at-start via internal/testvenue, per-suite database
// csprngtest_first_admin_passport_models.
//
// The 000057 pair is applied READ-ONLY-adjacent (it creates its own
// three tenant_template objects) — no public schema object is touched,
// and EnsureTenantSchema is never invoked (the per-tenant runtime
// copies are the EnsureTenantSchema/provision lane's concern, not this
// slice's).
//
// Hermetic half (no venue): the registration assertions —
// PublicModels() exposes none of the three, TenantModels() exposes all
// three, and the DDL bytes carry the pinned CHECK set / COMMENT ON
// TABLE notes / PRIMARY KEYs. The registration assertions are the
// TKT-316o pin that the Go-first chain and the migration landed in the
// same commit.

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/csprng/core/internal/testvenue"
)

const passportIntegrationVenuePackage = "first_admin_passport_models" // derives csprngtest_first_admin_passport_models

// TestFirstAdminPassportRegistration — the one-time registration
// assertions (TKT-316o pin): TenantModels() exposes exactly the three
// new models, PublicModels() exposes none of them.
func TestFirstAdminPassportRegistration(t *testing.T) {
	for _, pub := range []string{"*models.FirstAdminPassport", "*models.FirstAdminPassportInvite", "*models.WalkPosition"} {
		if hasModel(PublicModels(), pub) {
			t.Errorf("PublicModels() exposes tenant-schema model %s — tenancy is the schema, PublicModels() stays 17", pub)
		}
	}
	for _, ten := range []string{"*models.FirstAdminPassport", "*models.FirstAdminPassportInvite", "*models.WalkPosition"} {
		if !hasModel(TenantModels(), ten) {
			t.Errorf("TenantModels() is missing %s", ten)
		}
	}
}

// TestFirstAdminPassportMigrationPins — the DDL bytes carry the pinned
// walk-vocabulary CHECK, the monotone-index CHECK, the COMMENT ON
// TABLE notes, the composite and single PKs, and the named UNIQUE on
// the minting invite hash.
func TestFirstAdminPassportMigrationPins(t *testing.T) {
	buf, err := os.ReadFile("../../migrations/000057_ephemeral_passport_session.up.sql")
	if err != nil {
		t.Fatalf("read 000057 up migration: %v", err)
	}
	ddl := string(buf)
	for _, pin := range []string{
		"'welcome','payment','organization','team','billing','fees',",
		"'market-catalog','add-ons','cart-preview','identity','branding',",
		"'certifications','public-directory','integrations','consent',",
		"'settings','complete')),",
		"CONSTRAINT walk_positions_furthest_step_index_check CHECK (furthest_step_index >= 0)",
		"COMMENT ON TABLE tenant_template.first_admin_passports",
		"COMMENT ON TABLE tenant_template.first_admin_passport_invites",
		"COMMENT ON TABLE tenant_template.walk_positions",
		"CONSTRAINT first_admin_passports_invite_token_hash_key UNIQUE (invite_token_hash)",
		"PRIMARY KEY (passport_id, invite_token_hash)",
		"PRIMARY KEY (passport_id)",
		"CREATE SCHEMA IF NOT EXISTS tenant_template;",
		"lifetime_seconds",
	} {
		if !strings.Contains(ddl, pin) {
			t.Errorf("000057 up migration is missing the pinned fragment %q", pin)
		}
	}
	// No new RLS posture on tenant carriers (the schema is the boundary,
	// the 000025/000052 posture) and no REVOKE copied from price_changes.
	// Scan statements, never comment prose (the header legitimately speaks
	// the words while banning them — the 000053 stripLineComments precedent).
	var stmt strings.Builder
	for _, line := range strings.Split(ddl, "\n") {
		if j := strings.Index(line, "--"); j >= 0 {
			line = line[:j]
		}
		stmt.WriteString(line)
		stmt.WriteString("\n")
	}
	stmts := stmt.String()
	for _, forbidden := range []string{"ENABLE ROW LEVEL SECURITY", "FORCE ROW LEVEL SECURITY", "CREATE POLICY", "REVOKE"} {
		if strings.Contains(stmts, forbidden) {
			t.Errorf("000057 up migration statements carry %q — tenant carriers carry no RLS/REVOKE posture (schema is the boundary)", forbidden)
		}
	}
	down, err := os.ReadFile("../../migrations/000057_ephemeral_passport_session.down.sql")
	if err != nil {
		t.Fatalf("read 000057 down migration: %v", err)
	}
	for _, pin := range []string{
		"DROP TABLE IF EXISTS tenant_template.walk_positions;",
		"DROP TABLE IF EXISTS tenant_template.first_admin_passport_invites;",
		"DROP TABLE IF EXISTS tenant_template.first_admin_passports;",
	} {
		if !strings.Contains(string(down), pin) {
			t.Errorf("000057 down migration is missing the pinned drop %q", pin)
		}
	}
}

// TestFirstAdminPassportWalkStepsClosedSet — the Go closed vocabulary is
// exactly the TKT-371 pinned walk (welcome first; complete last; the
// dashboard terminus is outside the family), 1-based indices are
// monotone, and index lookup round-trips.
func TestFirstAdminPassportWalkStepsClosedSet(t *testing.T) {
	want := []string{
		"welcome", "payment", "organization", "team", "billing", "fees",
		"market-catalog", "add-ons", "cart-preview", "identity", "branding",
		"certifications", "public-directory", "integrations", "consent",
		"settings", "complete",
	}
	if len(FirstAdminPassportWalkSteps) != len(want) {
		t.Fatalf("FirstAdminPassportWalkSteps has %d entries, want %d", len(FirstAdminPassportWalkSteps), len(want))
	}
	for i, step := range want {
		if FirstAdminPassportWalkSteps[i] != step {
			t.Errorf("FirstAdminPassportWalkSteps[%d] = %q, want %q", i, FirstAdminPassportWalkSteps[i], step)
		}
	}
	for i, step := range want {
		if got := FirstAdminPassportWalkStepIndex(step); got != int32(i+1) {
			t.Errorf("index of %q = %d, want %d", step, got, i+1)
		}
	}
	for _, bogus := range []string{"", "dashboard", "Welcome", "COMPLETE", "payment ", "setup"} {
		if got := FirstAdminPassportWalkStepIndex(bogus); got != 0 {
			t.Errorf("index of out-of-set token %q = %d, want 0", bogus, got)
		}
	}
}

// TestFirstAdminPassportModelRoundTrip — model→venue round trip for the
// three objects on the scratch venue: insert/select via the Bun models;
// UNIQUE enforcement on the minting hash; composite-PK enforcement on the
// successor binding; CHECK enforcement on the walk step.
func TestFirstAdminPassportModelRoundTrip(t *testing.T) {
	base, ok := integrationVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, passportIntegrationVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"

	// Apply the pair with the simple protocol (whole file per Exec).
	sqlDB, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	upBytes, err := os.ReadFile("../../migrations/000057_ephemeral_passport_session.up.sql")
	if err != nil {
		t.Fatalf("read 000057 up migration: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, string(upBytes)); err != nil {
		_ = sqlDB.Close()
		t.Fatalf("apply 000057 up migration: %v", err)
	}
	_ = sqlDB.Close()

	tenantDB, err := NewSchemaScopedDB(scratchDSN, "tenant_template")
	if err != nil {
		t.Fatalf("open tenant_template-schema handle: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()

	now := time.Now().UTC()
	hash := fmt.Sprintf("%064x", 1)
	hash2 := fmt.Sprintf("%064x", 2)
	passport := FirstAdminPassport{
		InviteTokenHash: hash,
		InviteeEmail:    "founder@acme.example",
		Role:            "b2.org_admin",
		TenantSlug:      "acme",
		CreatedVia:      "first_admin_accept",
		LifetimeSeconds: 7 * 24 * 3600,
		ExpiresAt:       now.Add(7 * 24 * time.Hour),
		RefreshedAt:     now,
		LastAccessedAt:  now,
		CreatedAt:       now,
	}
	if _, err := tenantDB.NewInsert().Model(&passport).Exec(ctx); err != nil {
		t.Fatalf("insert first_admin_passports via model: %v", err)
	}
	var gotPassport FirstAdminPassport
	if err := tenantDB.NewSelect().Model(&gotPassport).Where("invite_token_hash = ?", hash).Scan(ctx); err != nil {
		t.Fatalf("select first_admin_passports via model: %v", err)
	}
	if gotPassport.InviteeEmail != "founder@acme.example" || gotPassport.Role != "b2.org_admin" {
		t.Fatalf("passport round trip drifted: %+v", gotPassport)
	}
	if gotPassport.InvalidatedAt != nil || gotPassport.InvalidatedReason != nil {
		t.Fatalf("fresh passport carries invalidation state: %+v", gotPassport)
	}
	// UNIQUE on the minting invite hash enforces one bound minting invite per passport.
	dup := passport
	dup.ID = uuid.UUID{}
	if _, err := tenantDB.NewInsert().Model(&dup).Exec(ctx); err == nil {
		t.Fatal("duplicate invite_token_hash insert succeeded — UNIQUE must refuse it")
	}

	// Successor binding — composite PK (passport_id, invite_token_hash).
	inviteRow := FirstAdminPassportInvite{PassportID: gotPassport.ID, InviteTokenHash: hash, CreatedAt: now}
	if _, err := tenantDB.NewInsert().Model(&inviteRow).Exec(ctx); err != nil {
		t.Fatalf("insert first_admin_passport_invites via model: %v", err)
	}
	successor := FirstAdminPassportInvite{PassportID: gotPassport.ID, InviteTokenHash: hash2, CreatedAt: now}
	if _, err := tenantDB.NewInsert().Model(&successor).Exec(ctx); err != nil {
		t.Fatalf("insert successor binding via model: %v", err)
	}
	dupBinding := FirstAdminPassportInvite{PassportID: gotPassport.ID, InviteTokenHash: hash2, CreatedAt: now}
	if _, err := tenantDB.NewInsert().Model(&dupBinding).Exec(ctx); err == nil {
		t.Fatal("duplicate (passport_id, invite_token_hash) insert succeeded — the composite PK must refuse it")
	}
	var bindings []FirstAdminPassportInvite
	if err := tenantDB.NewSelect().Model(&bindings).Where("passport_id = ?", gotPassport.ID).Order("invite_token_hash ASC").Scan(ctx); err != nil {
		t.Fatalf("select first_admin_passport_invites via model: %v", err)
	}
	if len(bindings) != 2 {
		t.Fatalf("bindings for the passport = %d rows, want 2 (minting + successor)", len(bindings))
	}

	// walk_positions — insert, forward-only max semantics exercised at the seam,
	// and the closed-set CHECK enforced at the DDL.
	position := WalkPosition{PassportID: gotPassport.ID, FurthestStepIndex: 2, Step: "payment", UpdatedAt: now}
	if _, err := tenantDB.NewInsert().Model(&position).Exec(ctx); err != nil {
		t.Fatalf("insert walk_positions via model: %v", err)
	}
	var gotPosition WalkPosition
	if err := tenantDB.NewSelect().Model(&gotPosition).Where("passport_id = ?", gotPassport.ID).Scan(ctx); err != nil {
		t.Fatalf("select walk_positions via model: %v", err)
	}
	if gotPosition.Step != "payment" || gotPosition.FurthestStepIndex != 2 {
		t.Fatalf("walk position round trip drifted: %+v", gotPosition)
	}
	// The closed-vocabulary CHECK refuses an out-of-set step token.
	if _, err := tenantDB.ExecContext(ctx,
		`INSERT INTO tenant_template.walk_positions (passport_id, furthest_step_index, step, updated_at) VALUES (gen_random_uuid(), 1, 'dashboard', now())`); err == nil {
		t.Fatal("INSERT with step='dashboard' succeeded — the closed-set CHECK must refuse it")
	}
	// The monotone-index CHECK refuses a negative index.
	if _, err := tenantDB.ExecContext(ctx,
		`INSERT INTO tenant_template.walk_positions (passport_id, furthest_step_index, step, updated_at) VALUES (gen_random_uuid(), -1, 'welcome', now())`); err == nil {
		t.Fatal("INSERT with furthest_step_index=-1 succeeded — the CHECK must refuse it")
	}

	// D3 invalidation tombstone — the exact statement shape the /complete seam runs:
	// select the live ids, then update by id only.
	if _, err := tenantDB.ExecContext(ctx,
		`UPDATE tenant_template.first_admin_passports
		    SET invalidated_at = now(), invalidated_reason = 'completed'
		  WHERE id IN (SELECT id FROM tenant_template.first_admin_passports WHERE invalidated_at IS NULL)`); err != nil {
		t.Fatalf("tombstone invalidation statement: %v", err)
	}
	var live int
	if err := tenantDB.NewSelect().Model(&FirstAdminPassport{}).ColumnExpr("count(*)").Where("invalidated_at IS NULL").Scan(ctx, &live); err != nil {
		t.Fatalf("count live passports after tombstone: %v", err)
	}
	if live != 0 {
		t.Fatalf("live passports after tombstone = %d, want 0", live)
	}
}
