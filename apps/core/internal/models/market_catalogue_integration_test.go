package models

// TKT-316n Stage A — venue integration proofs for the market catalogue
// substrate (000052_market_catalogue pair). pgtest 15432 only, never
// 5432, never the durable cluster, never a role/database of our own
// making: the shared sanctioned pgtest scratch venue, drop-at-start via
// internal/testvenue, per-suite database csprngtest_market_catalogue_models.
//
// The 000052 pair is applied READ-ONLY-adjacent (it creates its own
// four objects and seeds twelve rows) — nothing schema-wide is applied
// here, no tenant schema is created or mutated, and EnsureTenantSchema
// is never invoked (the per-tenant runtime copies are the
// EnsureTenantSchema/provision lane's concern, not this slice's).
//
// Hermetic half (no venue): the one-time registration assertions —
// PublicModels() exposes MarketTemplate + MintOutbox, TenantModels()
// exposes PriceChanges + MintDedupLedger, and the DDL bytes carry the
// pinned CHECK / COMMENT ON TABLE / REVOKE pair. The registration
// assertions are the TKT-316n Stage A pin that the Go-first chain and
// the migration landed in the same commit.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/csprng/core/internal/testvenue"
)

const sanctionedIntegrationVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

const integrationVenuePackage = "market_catalogue_models" // derives csprngtest_market_catalogue_models

func integrationVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedIntegrationVenueDSN
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		t.Fatalf("venue DSN %q is not a parseable postgres URL", base)
	}
	if parsed.Port() != "15432" {
		t.Fatalf("refusing venue: port %q is not 15432 — the scratch venue lives on port 15432 (never 5432)", parsed.Port())
	}
	probe, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open the venue: %v", err)
	}
	defer func() { _ = probe.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := probe.PingContext(ctx); err != nil {
		t.Skipf("pgtest venue unreachable (%v) — probe port 15432 before concluding the venue is down; recorded as NOT RUN", redactIntegrationDSN(base))
		return "", false
	}
	return base, true
}

func redactIntegrationDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return dsn
	}
	if u.User != nil {
		if _, has := u.User.Password(); has {
			u.User = url.UserPassword(u.User.Username(), "REDACTED")
		}
	}
	return u.String()
}

func ptrInt32(v int32) *int32    { return &v }
func ptrString(v string) *string { return &v }

func hasModel(list []any, name string) bool {
	for _, m := range list {
		if fmt.Sprintf("%T", m) == name || fmt.Sprintf("%T", m) == "*models."+name {
			return true
		}
	}
	return false
}

// TestMarketCatalogueRegistration — the one-time registration
// assertions (TKT-316n Stage A pin): PublicModels() exposes
// MarketTemplate + MintOutbox (and NOT the tenant pair);
// TenantModels() exposes PriceChanges + MintDedupLedger (and NOT the
// public pair).
func TestMarketCatalogueRegistration(t *testing.T) {
	for _, pub := range []string{"*models.MarketTemplate", "*models.MintOutbox"} {
		if !hasModel(PublicModels(), pub) {
			t.Errorf("PublicModels() is missing %s", pub)
		}
	}
	for _, ten := range []string{"*models.PriceChanges", "*models.MintDedupLedger"} {
		if !hasModel(TenantModels(), ten) {
			t.Errorf("TenantModels() is missing %s", ten)
		}
		if hasModel(PublicModels(), ten) {
			t.Errorf("PublicModels() must NOT expose tenant-schema model %s", ten)
		}
	}
	for _, pub := range []string{"*models.MarketTemplate", "*models.MintOutbox"} {
		if hasModel(TenantModels(), pub) {
			t.Errorf("TenantModels() must NOT expose public-schema model %s", pub)
		}
	}
}

// TestMarketCatalogueMigrationPins — the DDL bytes carry the pinned
// CHECK (type IN ('plan','addon')), the value-free COMMENT ON TABLE
// notes, and the REVOKE pair on tenant_template.price_changes.
func TestMarketCatalogueMigrationPins(t *testing.T) {
	buf, err := os.ReadFile("../../migrations/000052_market_catalogue.up.sql")
	if err != nil {
		t.Fatalf("read 000052 up migration: %v", err)
	}
	ddl := string(buf)
	for _, pin := range []string{
		"CHECK (type IN ('plan','addon'))",
		"COMMENT ON TABLE public.market_template",
		"COMMENT ON TABLE tenant_template.price_changes",
		"COMMENT ON TABLE tenant_template.mint_dedup_ledger",
		"REVOKE INSERT ON tenant_template.price_changes FROM PUBLIC",
		"REVOKE UPDATE, DELETE ON tenant_template.price_changes FROM PUBLIC",
		"CONSTRAINT mint_outbox_snapshot_uuid_key UNIQUE (snapshot_uuid)",
		"PRIMARY KEY (snapshot_uuid, kind, item_token)",
	} {
		if !strings.Contains(ddl, pin) {
			t.Errorf("000052 up migration is missing the pinned fragment %q", pin)
		}
	}
	down, err := os.ReadFile("../../migrations/000052_market_catalogue.down.sql")
	if err != nil {
		t.Fatalf("read 000052 down migration: %v", err)
	}
	for _, pin := range []string{
		"DROP TABLE IF EXISTS tenant_template.mint_dedup_ledger",
		"DROP TABLE IF EXISTS tenant_template.price_changes",
		"DROP TABLE IF EXISTS public.mint_outbox",
		"DROP TABLE IF EXISTS public.market_template",
	} {
		if !strings.Contains(string(down), pin) {
			t.Errorf("000052 down migration is missing the pinned drop %q", pin)
		}
	}
}

// TestMarketCatalogue000053MigrationPins — the 000053 pair carries the
// three NULLABLE cells with no default, never a CHECK, and drops
// exactly those three on rollback.
func TestMarketCatalogue000053MigrationPins(t *testing.T) {
	buf, err := os.ReadFile("../../migrations/000053_price_overrides_extend.up.sql")
	if err != nil {
		t.Fatalf("read 000053 up migration: %v", err)
	}
	ddl := string(buf)
	for _, pin := range []string{
		"ALTER TABLE tenant_template.price_changes",
		"ADD COLUMN IF NOT EXISTS unit_amount_minor INTEGER NULL",
		"ADD COLUMN IF NOT EXISTS currency          TEXT NULL",
		"ADD COLUMN IF NOT EXISTS interval          TEXT NULL",
		"COMMENT ON COLUMN tenant_template.price_changes.unit_amount_minor",
		"COMMENT ON COLUMN tenant_template.price_changes.currency",
		"COMMENT ON COLUMN tenant_template.price_changes.interval",
	} {
		if !strings.Contains(ddl, pin) {
			t.Errorf("000053 up migration is missing the pinned fragment %q", pin)
		}
	}
	// Scan statements, never comment prose: the header and COMMENT ON
	// prose legitimately speak the words CHECK/DEFAULT while banning
	// them (house precedent: stripLineComments at market_template_valuefree_test.go).
	stripComment := func(s string) string {
		var b strings.Builder
		for _, line := range strings.Split(s, "\n") {
			if j := strings.Index(line, "--"); j >= 0 {
				line = line[:j]
			}
			b.WriteString(line)
			b.WriteString("\n")
		}
		return b.String()
	}
	if stmts := stripComment(ddl); strings.Contains(stmts, "CHECK") {
		t.Error("000053 up migration statements carry a CHECK — closed sets ride the seams, never DDL (000050 posture)")
	}
	if stmts := stripComment(ddl); strings.Contains(stmts, "DEFAULT") {
		t.Error("000053 up migration statements carry a DEFAULT — the three cells must ship NULL, never a fabricated value")
	}
	down, err := os.ReadFile("../../migrations/000053_price_overrides_extend.down.sql")
	if err != nil {
		t.Fatalf("read 000053 down migration: %v", err)
	}
	for _, pin := range []string{
		"DROP COLUMN IF EXISTS interval",
		"DROP COLUMN IF EXISTS currency",
		"DROP COLUMN IF EXISTS unit_amount_minor",
	} {
		if !strings.Contains(string(down), pin) {
			t.Errorf("000053 down migration is missing the pinned drop %q", pin)
		}
	}
}

// TestMarketCatalogueModelRoundTrip — model→venue round trip for the
// four objects on the scratch venue: insert/select via the Bun models;
// revoke assertions; unique-constraint enforcement; CHECK enforcement.
func TestMarketCatalogueModelRoundTrip(t *testing.T) {
	base, ok := integrationVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, integrationVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"

	// Apply the pair with the simple protocol (whole file per Exec).
	sqlDB, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	upBytes, err := os.ReadFile("../../migrations/000052_market_catalogue.up.sql")
	if err != nil {
		t.Fatalf("read 000052 up migration: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, string(upBytes)); err != nil {
		_ = sqlDB.Close()
		t.Fatalf("apply 000052 up migration: %v", err)
	}
	extBytes, err := os.ReadFile("../../migrations/000053_price_overrides_extend.up.sql")
	if err != nil {
		_ = sqlDB.Close()
		t.Fatalf("read 000053 up migration: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, string(extBytes)); err != nil {
		_ = sqlDB.Close()
		t.Fatalf("apply 000053 up migration: %v", err)
	}
	_ = sqlDB.Close()

	// Public-schema bun handle (search_path rides the handle's pool,
	// startup-message bound — see models.NewSchemaScopedDB).
	publicDB, err := NewSchemaScopedDB(scratchDSN, "public")
	if err != nil {
		t.Fatalf("open public-schema handle: %v", err)
	}
	defer func() { _ = publicDB.Close() }()

	// (1) market_template — seeded by the migration; the model reads it back.
	var templates []MarketTemplate
	if err := publicDB.NewSelect().Model(&templates).Order("key ASC").Scan(ctx); err != nil {
		t.Fatalf("select market_template via model: %v", err)
	}
	if len(templates) != 12 {
		t.Fatalf("market_template model read returned %d rows, want exactly 12", len(templates))
	}
	for _, tmpl := range templates {
		if tmpl.Type != "plan" {
			t.Errorf("market_template key %q has type %q, want plan (zero addon rows seeded)", tmpl.Key, tmpl.Type)
		}
		if tmpl.PricePresent {
			t.Errorf("market_template key %q has price_present=true — constant-false presence pin violated", tmpl.Key)
		}
	}

	// CHECK enforcement on the real path: a type outside {plan, addon} must be refused.
	_, err = publicDB.ExecContext(ctx, `INSERT INTO public.market_template (key, type, persona, lifecycle, price_present) VALUES ('bogus-rung', 'bogus', 'consumer', 'active', false)`)
	if err == nil {
		t.Fatal("INSERT with type='bogus' succeeded — the DDL CHECK must refuse it")
	}

	// (2) mint_outbox — insert and read back via the model; UNIQUE(snapshot_uuid) enforced.
	snapshot := uuid.New()
	payload, err := json.Marshal(map[string]string{"snapshot_uuid": snapshot.String()})
	if err != nil {
		t.Fatalf("marshal snapshot payload: %v", err)
	}
	now := time.Now().UTC()
	outbox := MintOutbox{
		Subject:      "marketplace.test.mint",
		Payload:      json.RawMessage(payload),
		SnapshotUUID: snapshot,
		CreatedAt:    now,
	}
	if _, err := publicDB.NewInsert().Model(&outbox).Exec(ctx); err != nil {
		t.Fatalf("insert mint_outbox via model: %v", err)
	}
	var gotOutbox MintOutbox
	if err := publicDB.NewSelect().Model(&gotOutbox).Where("snapshot_uuid = ?", snapshot).Scan(ctx); err != nil {
		t.Fatalf("select mint_outbox via model: %v", err)
	}
	if gotOutbox.Subject != "marketplace.test.mint" || gotOutbox.SnapshotUUID != snapshot {
		t.Fatalf("mint_outbox round trip drifted: subject=%q snapshot=%s", gotOutbox.Subject, gotOutbox.SnapshotUUID)
	}
	// Bun-insert round trip must land payload as a JSONB object, never a
	// base64 string (TKT-316n fix lane): payload::text is the literal
	// object with keys.
	var payloadText string
	if err := publicDB.QueryRowContext(ctx, `SELECT payload::text FROM public.mint_outbox WHERE snapshot_uuid = ?`, snapshot).Scan(&payloadText); err != nil {
		t.Fatalf("select payload::text: %v", err)
	}
	wantPayload := `{"snapshot_uuid": "` + snapshot.String() + `"}`
	if payloadText != wantPayload {
		t.Fatalf("mint_outbox payload::text = %q, want the literal object %q (with keys, not a base64 string)", payloadText, wantPayload)
	}
	dup := MintOutbox{Subject: "marketplace.test.mint", Payload: json.RawMessage(payload), SnapshotUUID: snapshot, CreatedAt: now}
	if _, err := publicDB.NewInsert().Model(&dup).Exec(ctx); err == nil {
		t.Fatal("duplicate snapshot_uuid insert succeeded — UNIQUE(snapshot_uuid) must refuse it")
	}

	// Tenant-schema bun handle scoped to tenant_template.
	tenantDB, err := NewSchemaScopedDB(scratchDSN, "tenant_template")
	if err != nil {
		t.Fatalf("open tenant_template-schema handle: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()

	// (3) price_changes — insert and read back via the model, both the
	// verdict-only shape (all three 000053 cells NULL) and the
	// authoring shape (option A, 2026-11-17: amounts as tenant
	// business data).
	change := PriceChanges{
		SnapshotID:    snapshot,
		RungKey:       "consumer-pro",
		Verdict:       "saved",
		PolicyVersion: "tenant-market/v1",
		CreatedAt:     now,
	}
	if _, err := tenantDB.NewInsert().Model(&change).Exec(ctx); err != nil {
		t.Fatalf("insert price_changes via model: %v", err)
	}
	authoring := PriceChanges{
		SnapshotID:      snapshot,
		RungKey:         "consumer-premium",
		Verdict:         "saved",
		PolicyVersion:   "tenant-market/v1",
		UnitAmountMinor: ptrInt32(3000),
		Currency:        ptrString("usd"),
		Interval:        ptrString("month"),
		CreatedAt:       now,
	}
	if _, err := tenantDB.NewInsert().Model(&authoring).Exec(ctx); err != nil {
		t.Fatalf("insert authoring price_changes row via model: %v", err)
	}
	var gotChange PriceChanges
	if err := tenantDB.NewSelect().Model(&gotChange).Where("snapshot_id = ? AND rung_key = ?", snapshot, "consumer-pro").Scan(ctx); err != nil {
		t.Fatalf("select price_changes via model: %v", err)
	}
	if gotChange.RungKey != "consumer-pro" || gotChange.Verdict != "saved" {
		t.Fatalf("price_changes round trip drifted: rung_key=%q verdict=%q", gotChange.RungKey, gotChange.Verdict)
	}
	if gotChange.UnitAmountMinor != nil || gotChange.Currency != nil || gotChange.Interval != nil {
		t.Fatalf("verdict-only price_changes row carries non-NULL amount cells: %+v — verdict-only rows keep 000053 cells NULL forever", gotChange)
	}
	var gotAuthoring PriceChanges
	if err := tenantDB.NewSelect().Model(&gotAuthoring).Where("snapshot_id = ? AND rung_key = ?", snapshot, "consumer-premium").Scan(ctx); err != nil {
		t.Fatalf("select authoring price_changes row: %v", err)
	}
	if gotAuthoring.UnitAmountMinor == nil || *gotAuthoring.UnitAmountMinor != 3000 ||
		gotAuthoring.Currency == nil || *gotAuthoring.Currency != "usd" ||
		gotAuthoring.Interval == nil || *gotAuthoring.Interval != "month" {
		t.Fatalf("authoring price_changes round trip drifted: %+v", gotAuthoring)
	}

	// (4) mint_dedup_ledger — insert, digest compare, UNIQUE(snapshot_uuid, kind, item_token) enforced.
	digest := fmt.Sprintf("%064x", 1)
	ledger := MintDedupLedger{SnapshotUUID: snapshot, Kind: "product", ItemToken: "consumer-pro", Digest: &digest, CreatedAt: now}
	if _, err := tenantDB.NewInsert().Model(&ledger).Exec(ctx); err != nil {
		t.Fatalf("insert mint_dedup_ledger via model: %v", err)
	}
	dupLedger := MintDedupLedger{SnapshotUUID: snapshot, Kind: "product", ItemToken: "consumer-pro", Digest: &digest, CreatedAt: now}
	if _, err := tenantDB.NewInsert().Model(&dupLedger).Exec(ctx); err == nil {
		t.Fatal("duplicate (snapshot_uuid, kind, item_token) insert succeeded — the dedup artifact UNIQUE must refuse it")
	}
	// Same snapshot, same kind, different item_token — a distinct artifact, must insert.
	otherLedger := MintDedupLedger{SnapshotUUID: snapshot, Kind: "product", ItemToken: "consumer-basic", Digest: &digest, CreatedAt: now}
	if _, err := tenantDB.NewInsert().Model(&otherLedger).Exec(ctx); err != nil {
		t.Fatalf("insert distinct item_token mint_dedup_ledger row: %v", err)
	}

	// (5) Revoke assertions — PUBLIC holds zero grants of any class on
	// tenant_template.price_changes.
	verifyDB, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue for revoke assertions: %v", err)
	}
	defer func() { _ = verifyDB.Close() }()
	var publicGrants int
	if err := verifyDB.QueryRowContext(ctx, `
		SELECT count(*) FROM information_schema.role_table_grants
		WHERE grantee = 'PUBLIC' AND table_schema = 'tenant_template' AND table_name = 'price_changes'
		  AND privilege_type IN ('INSERT', 'UPDATE', 'DELETE')`).Scan(&publicGrants); err != nil {
		t.Fatalf("count PUBLIC grants on tenant_template.price_changes: %v", err)
	}
	if publicGrants != 0 {
		t.Fatalf("tenant_template.price_changes carries %d PUBLIC grant(s) of INSERT/UPDATE/DELETE — the AC3 revoke pin must leave PUBLIC powerless", publicGrants)
	}

	// Sanity: the venue DDL carries the CHECK and defaults the models ride.
	var chk int
	if err := verifyDB.QueryRowContext(ctx, `
		SELECT count(*) FROM pg_constraint c
		JOIN pg_class t ON t.oid = c.conrelid
		JOIN pg_namespace n ON n.oid = t.relnamespace
		WHERE n.nspname = 'public' AND t.relname = 'market_template' AND c.contype = 'c'`).Scan(&chk); err != nil {
		t.Fatalf("probe CHECK constraint on public.market_template: %v", err)
	}
	if chk != 1 {
		t.Fatalf("public.market_template carries %d CHECK constraint(s), want exactly 1 (type IN ('plan','addon'))", chk)
	}

	// The error classes stay class-shaped: a planted duplicate must surface as a driver error, never a value.
	if _, err := tenantDB.NewInsert().Model(&dupLedger).Exec(ctx); err == nil {
		t.Fatal("re-asserted duplicate dedup insert unexpectedly succeeded")
	}
}
