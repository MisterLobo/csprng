package models

// TKT-316s AC3 — venue integration proof for the Bun model registered
// as public.market_transit_verdicts (000056_public_market_transit_verdicts
// pair; internal/models/market_transit_verdicts_bun.go). pgtest 15432
// only, never 5432, never the durable cluster: the shared sanctioned
// pgtest scratch venue, drop-at-start via internal/testvenue,
// per-package scratch database csprngtest_market_transit_verdicts_models.
//
// Hermetic registration assertions live in models_test.go /
// membership_verification_test.go (TestPublicModelsRegisterWithBun,
// TestTenantMembershipStillInTenantModels). This file is the Bun
// round-trip on the venue: insert via the model, select, upsert on the
// same tenant_id (single slot), drop. The insert/upsert/select run
// first-in-tx with the B1 GUC shape (app.current_tenant = the zero
// UUID, app.is_b1_admin = 'true') because the table is FORCE ROW LEVEL
// SECURITY with a USING-only policy whose app.current_tenant arm reads
// the GUC without missing-ok — a bare statement aborts (SQLSTATE 42704).
// Nothing schema-wide is applied; the 000056 down migration drops the
// table (and its policy) in defer; the venue is left clean.
//
// Skips loudly when CSPRNG_RLS_TEST_DATABASE_URL is unset or the port
// is closed — never silent, never a 5432 fallback.

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/testvenue"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
)

const marketTransitIntegrationVenuePackage = "market_transit_verdicts_models"

func marketTransitVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		t.Skipf("CSPRNG_RLS_TEST_DATABASE_URL not set — skipping the TKT-316s Bun round-trip proof; set it to the 15432 scratch DSN to run")
		return "", false
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		t.Fatalf("venue DSN is not a parseable postgres URL")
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
		t.Skipf("pgtest venue unreachable (%s) — Bun round-trip proof NOT RUN; probe port 15432 before concluding the venue is down", redactIntegrationDSN(base))
		return "", false
	}
	return base, true
}

func TestMarketTransitVerdictsBunModelRoundTrip(t *testing.T) {
	base, ok := marketTransitVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, marketTransitIntegrationVenuePackage)

	upBytes, err := os.ReadFile("../../migrations/000056_public_market_transit_verdicts.up.sql")
	if err != nil {
		t.Fatalf("read 000056 up migration: %v", err)
	}
	downBytes, err := os.ReadFile("../../migrations/000056_public_market_transit_verdicts.down.sql")
	if err != nil {
		t.Fatalf("read 000056 down migration: %v", err)
	}

	sqlDB, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, string(upBytes)); err != nil {
		_ = sqlDB.Close()
		t.Fatalf("apply 000056 up migration: %v", err)
	}
	defer func() {
		if _, err := sqlDB.ExecContext(context.Background(), string(downBytes)); err != nil {
			t.Errorf("apply 000056 down migration: %v", err)
		}
		_ = sqlDB.Close()
	}()

	publicDB, err := NewSchemaScopedDB(scratchDSN+"&default_query_exec_mode=exec", "public")
	if err != nil {
		t.Fatalf("open public-schema handle: %v", err)
	}
	defer func() { _ = publicDB.Close() }()

	tid := uuid.New()
	checkedAt := time.Now().UTC().Truncate(time.Microsecond)
	row := &MarketTransitVerdict{
		TenantID:         tid,
		Status:           "backfilled",
		MountSlug:        "transit-roundtrip",
		MigrationTimeAct: 1,
		CheckedAt:        checkedAt,
		Scope:            "tenant_market",
	}

	b1 := func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.NewRaw(`SELECT set_config('app.current_tenant', '00000000-0000-0000-0000-000000000000', true), set_config('app.is_b1_admin', 'true', true)`).Exec(ctx)
		return err
	}

	// insert via the Bun model (B1 shape first-in-tx)
	if err := publicDB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := b1(ctx, tx); err != nil {
			return err
		}
		_, err := tx.NewInsert().Model(row).Exec(ctx)
		return err
	}); err != nil {
		t.Fatalf("bun insert: %v", err)
	}

	// select via the Bun model
	var got MarketTransitVerdict
	if err := publicDB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := b1(ctx, tx); err != nil {
			return err
		}
		return tx.NewSelect().Model(&got).Where("tenant_id = ?", tid).Scan(ctx)
	}); err != nil {
		t.Fatalf("bun select: %v", err)
	}
	if got.TenantID != tid || got.Status != "backfilled" || got.MountSlug != "transit-roundtrip" ||
		got.MigrationTimeAct != 1 || got.Scope != "tenant_market" {
		t.Errorf("selected row = %+v, want the inserted backfilled/1/tenant_market row", got)
	}
	if len(got.DetailJSONB) != 0 {
		t.Errorf("selected detail_jsonb = %q, want NULL on the backfilled path", string(got.DetailJSONB))
	}

	// upsert the same tenant_id (state transition backfilled -> provisioned):
	// the single-slot row flips status and refreshes checked_at.
	transitionedAt := checkedAt.Add(2 * time.Second).UTC().Truncate(time.Microsecond)
	if err := publicDB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := b1(ctx, tx); err != nil {
			return err
		}
		_, err := tx.NewInsert().Model(&MarketTransitVerdict{
			TenantID:         tid,
			Status:           "provisioned",
			MountSlug:        "transit-roundtrip",
			MigrationTimeAct: 1,
			CheckedAt:        transitionedAt,
			Scope:            "tenant_market",
		}).On("CONFLICT (tenant_id) DO UPDATE SET status = EXCLUDED.status, checked_at = now(), detail_jsonb = EXCLUDED.detail_jsonb").Exec(ctx)
		return err
	}); err != nil {
		t.Fatalf("bun upsert: %v", err)
	}
	var got2 MarketTransitVerdict
	if err := publicDB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := b1(ctx, tx); err != nil {
			return err
		}
		return tx.NewSelect().Model(&got2).Where("tenant_id = ?", tid).Scan(ctx)
	}); err != nil {
		t.Fatalf("bun select after upsert: %v", err)
	}
	if got2.Status != "provisioned" {
		t.Errorf("row status after upsert = %q, want provisioned (state transition wrote)", got2.Status)
	}
	if got2.MountSlug != "transit-roundtrip" {
		t.Errorf("row mount_slug after upsert = %q, want unchanged 'transit-roundtrip' (never in the SET clause)", got2.MountSlug)
	}
	if got2.MigrationTimeAct != 1 {
		t.Errorf("row migration_time_act after upsert = %d, want 1 (never bumped at runtime)", got2.MigrationTimeAct)
	}

	// one row for one tenant, forever — no second row can be persuaded in
	if err := publicDB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := b1(ctx, tx); err != nil {
			return err
		}
		_, err := tx.NewInsert().Model(&MarketTransitVerdict{
			TenantID:         tid,
			Status:           "refused",
			MountSlug:        "transit-roundtrip",
			MigrationTimeAct: 1,
			CheckedAt:        time.Now().UTC(),
			Scope:            "tenant_market",
			DetailJSONB:      []byte(`{"class":"transit_unreachable"}`),
		}).Exec(ctx)
		return err
	}); err == nil {
		t.Fatal("second insert for one tenant succeeded — want the UNIQUE (tenant_id) slot to refuse it (AC7)")
	} else if !strings.Contains(err.Error(), "tenant_id") && !strings.Contains(err.Error(), "duplicate") && !strings.Contains(err.Error(), "market_transit_verdicts") {
		t.Errorf("second insert error = %v, want a UNIQUE (tenant_id) violation", err)
	}

	// drop: the down migration drops the table and its policy
}
