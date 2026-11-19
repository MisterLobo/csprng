package payments

// TKT-316i R15/S-4 — venue integration proof for the 000058 pair:
// public.webhook_endpoints + public.webhook_events, both FORCE ROW LEVEL
// SECURITY with USING-only policies (app.current_tenant-first, nullif-
// aware; the B1/service arm is the only cross-tenant limb). pgtest 15432
// only, never 5432, never the durable cluster: the shared sanctioned
// pgtest scratch venue, drop-at-start via internal/testvenue, package
// identifier pinned at dispatch F-DISPATCH-2 ("316i" → csprngtest_316i).
//
// Skips loudly when CSPRNG_RLS_TEST_DATABASE_URL is unset or the venue is
// unreachable — never silent, never a 5432 fallback.

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/testvenue"

	_ "github.com/jackc/pgx/v5/stdlib"
)

const webhookRLSVenuePackage = "316i"

func webhookRLSVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		t.Skipf("CSPRNG_RLS_TEST_DATABASE_URL not set — skipping the TKT-316i RLS isolation proof; set it to the 15432 scratch DSN to run")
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
		t.Skipf("pgtest venue unreachable (%s) — RLS isolation proof NOT RUN; probe port 15432 before concluding the venue is down", webhookRedactDSN(base))
		return "", false
	}
	return base, true
}

func webhookRedactDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return "(unparseable dsn)"
	}
	if u.User != nil {
		u.User = url.UserPassword(u.User.Username(), "xxxxx")
	}
	return u.String()
}

// webhookRLSApplyMigrations applies the committed 000058 pair to the
// scratch database; returns the open handle (caller closes).
func webhookRLSApplyMigrations(t *testing.T, ctx context.Context, scratchDSN string) *sql.DB {
	t.Helper()
	upBytes, err := os.ReadFile("../../migrations/000058_webhook_endpoints.up.sql")
	if err != nil {
		t.Fatalf("read 000058 up migration: %v", err)
	}
	downBytes, err := os.ReadFile("../../migrations/000058_webhook_endpoints.down.sql")
	if err != nil {
		t.Fatalf("read 000058 down migration: %v", err)
	}
	sqlDB, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, string(upBytes)); err != nil {
		_ = sqlDB.Close()
		t.Fatalf("apply 000058 up migration: %v", err)
	}
	t.Cleanup(func() {
		if _, err := sqlDB.ExecContext(context.Background(), string(downBytes)); err != nil {
			t.Errorf("apply 000058 down migration: %v", err)
		}
		_ = sqlDB.Close()
	})
	return sqlDB
}

// webhookRLSInTenantTx runs fn inside a transaction with
// app.current_tenant (and, when isB1, the service arm) set LOCAL to the
// tx — the house GUC shape. Absent context means fn runs in a bare tx
// with neither GUC set.
func webhookRLSInTenantTx(t *testing.T, ctx context.Context, db *sql.DB, tenantID *uuid.UUID, isB1 bool, fn func(tx *sql.Tx)) {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	stmts := []string{}
	if tenantID != nil {
		stmts = append(stmts, fmt.Sprintf("SELECT set_config('app.current_tenant', '%s', true)", tenantID))
	}
	if isB1 {
		stmts = append(stmts, "SELECT set_config('app.is_b1_admin', 'true', true)")
	}
	for _, s := range stmts {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			_ = tx.Rollback()
			t.Fatalf("arm GUC (%s): %v", s, err)
		}
	}
	fn(tx)
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit tx: %v", err)
	}
}

func TestWebhookEndpointsRLSIsolation(t *testing.T) {
	base, ok := webhookRLSVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, webhookRLSVenuePackage)
	db := webhookRLSApplyMigrations(t, ctx, scratchDSN)

	tidA := uuid.New()
	tidB := uuid.New()
	whpA := uuid.New()
	whpB := uuid.New()
	whpPlatform := uuid.New()

	// Seed via the service (B1) arm: T1/T2 tenant rows + a platform-lane
	// row (tenant_id NULL) that must read NOTHING under any tenant
	// context at this cut.
	webhookRLSInTenantTx(t, ctx, db, nil, true, func(tx *sql.Tx) {
		for _, seed := range []struct {
			whp    uuid.UUID
			tid    *uuid.UUID
			weid   string
			mode   string
		}{
			{whpA, &tidA, "we_test_aaa", "test"},
			{whpB, &tidB, "we_test_bbb", "test"},
			{whpPlatform, nil, "we_test_ppp", "test"},
		} {
			var tidArg interface{}
			if seed.tid != nil {
				tidArg = *seed.tid
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO public.webhook_endpoints
				(tenant_id, mode, type, whp_uuid, we_id, secret_ciphertext, kid, endpoint_hint, active_status)
				VALUES ($1, $2, 'stripe', $3, $4, '\xDEADBEEF', 'kid/test', 'hint-mask-only', 'test_only')`,
				tidArg, seed.mode, seed.whp, seed.weid)
			if err != nil {
				t.Fatalf("seed endpoint %s: %v", seed.weid, err)
			}
		}
	})

	countUnder := func(tenantID *uuid.UUID, isB1 bool) int {
		t.Helper()
		count := -1
		webhookRLSInTenantTx(t, ctx, db, tenantID, isB1, func(tx *sql.Tx) {
			row := tx.QueryRowContext(ctx, `SELECT count(*) FROM public.webhook_endpoints`)
			if err := row.Scan(&count); err != nil {
				t.Fatalf("count under context: %v", err)
			}
		})
		return count
	}

	// Tenant A reads exactly its own row.
	if got := countUnder(&tidA, false); got != 1 {
		t.Errorf("tenant A sees %d webhook_endpoints rows, want 1 (own row only)", got)
	}
	// Tenant B reads exactly its own row.
	if got := countUnder(&tidB, false); got != 1 {
		t.Errorf("tenant B sees %d webhook_endpoints rows, want 1 (own row only)", got)
	}
	// Tenant A can never read tenant B's row by hint.
	webhookRLSInTenantTx(t, ctx, db, &tidA, false, func(tx *sql.Tx) {
		row := tx.QueryRowContext(ctx, `SELECT count(*) FROM public.webhook_endpoints WHERE whp_uuid = $1`, whpB)
		var n int
		if err := row.Scan(&n); err != nil {
			t.Fatalf("tenant A probe of tenant B hint: %v", err)
		}
		if n != 0 {
			t.Errorf("tenant A read tenant B's endpoint row by hint (%d rows), want 0", n)
		}
	})
	// Absent context yields zero rows — never permission to read.
	if got := countUnder(nil, false); got != 0 {
		t.Errorf("absent context sees %d webhook_endpoints rows, want 0", got)
	}
	// Empty-string context (the nullif limb) also yields zero rows.
	webhookRLSInTenantTx(t, ctx, db, nil, false, func(tx *sql.Tx) {
		if _, err := tx.ExecContext(ctx, "SELECT set_config('app.current_tenant', '', true)"); err != nil {
			t.Fatalf("set empty app.current_tenant: %v", err)
		}
		row := tx.QueryRowContext(ctx, `SELECT count(*) FROM public.webhook_endpoints`)
		var n int
		if err := row.Scan(&n); err != nil {
			t.Fatalf("count under empty context: %v", err)
		}
		if n != 0 {
			t.Errorf("empty-string context sees %d webhook_endpoints rows, want 0", n)
		}
	})
	// Platform-lane rows (tenant_id NULL) read NOTHING under a tenant context.
	for label, tid := range map[string]*uuid.UUID{"tenant A": &tidA, "tenant B": &tidB} {
		webhookRLSInTenantTx(t, ctx, db, tid, false, func(tx *sql.Tx) {
			row := tx.QueryRowContext(ctx, `SELECT count(*) FROM public.webhook_endpoints WHERE tenant_id IS NULL`)
			var n int
			if err := row.Scan(&n); err != nil {
				t.Fatalf("%s platform-row probe: %v", label, err)
			}
			if n != 0 {
				t.Errorf("%s reads %d platform-lane webhook_endpoints rows, want 0", label, n)
			}
		})
	}
	// The service (B1) arm reads all three rows (the hint resolver's limb).
	if got := countUnder(nil, true); got != 3 {
		t.Errorf("B1/service arm sees %d webhook_endpoints rows, want 3", got)
	}
}

func TestWebhookEventsRLSIsolation(t *testing.T) {
	base, ok := webhookRLSVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, webhookRLSVenuePackage)
	db := webhookRLSApplyMigrations(t, ctx, scratchDSN)

	tidA := uuid.New()
	tidB := uuid.New()

	webhookRLSInTenantTx(t, ctx, db, nil, true, func(tx *sql.Tx) {
		for _, seed := range []struct {
			eventID string
			tid     *uuid.UUID
			mode    string
			lane    string
		}{
			{"evt_test_aaaa", &tidA, "test", "tenant"},
			{"evt_test_bbbb", &tidB, "test", "tenant"},
			{"evt_test_pppp", nil, "live", "platform"},
		} {
			var tidArg interface{}
			if seed.tid != nil {
				tidArg = *seed.tid
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO public.webhook_events
				(event_id, mode, lane, tenant_id, event_type)
				VALUES ($1, $2, $3, $4, 'invoice.payment_succeeded')`,
				seed.eventID, seed.mode, seed.lane, tidArg)
			if err != nil {
				t.Fatalf("seed webhook_events %s: %v", seed.eventID, err)
			}
		}
	})

	countUnder := func(tenantID *uuid.UUID, isB1 bool) int {
		t.Helper()
		count := -1
		webhookRLSInTenantTx(t, ctx, db, tenantID, isB1, func(tx *sql.Tx) {
			row := tx.QueryRowContext(ctx, `SELECT count(*) FROM public.webhook_events`)
			if err := row.Scan(&count); err != nil {
				t.Fatalf("count under context: %v", err)
			}
		})
		return count
	}

	if got := countUnder(&tidA, false); got != 1 {
		t.Errorf("tenant A sees %d webhook_events rows, want 1 (own row only)", got)
	}
	if got := countUnder(&tidB, false); got != 1 {
		t.Errorf("tenant B sees %d webhook_events rows, want 1 (own row only)", got)
	}
	// Tenant A probe of tenant B's event id yields zero rows.
	webhookRLSInTenantTx(t, ctx, db, &tidA, false, func(tx *sql.Tx) {
		row := tx.QueryRowContext(ctx, `SELECT count(*) FROM public.webhook_events WHERE event_id = 'evt_test_bbbb'`)
		var n int
		if err := row.Scan(&n); err != nil {
			t.Fatalf("tenant A probe of tenant B event: %v", err)
		}
		if n != 0 {
			t.Errorf("tenant A read tenant B's ledger row (%d rows), want 0", n)
		}
	})
	// Absent context yields zero rows.
	if got := countUnder(nil, false); got != 0 {
		t.Errorf("absent context sees %d webhook_events rows, want 0", got)
	}
	// Platform-lane rows read NOTHING under a tenant context.
	for label, tid := range map[string]*uuid.UUID{"tenant A": &tidA, "tenant B": &tidB} {
		webhookRLSInTenantTx(t, ctx, db, tid, false, func(tx *sql.Tx) {
			row := tx.QueryRowContext(ctx, `SELECT count(*) FROM public.webhook_events WHERE lane = 'platform'`)
			var n int
			if err := row.Scan(&n); err != nil {
				t.Fatalf("%s platform-lane probe: %v", label, err)
			}
			if n != 0 {
				t.Errorf("%s reads %d platform-lane webhook_events rows, want 0", label, n)
			}
		})
	}
	// The service (B1) arm reads all three rows.
	if got := countUnder(nil, true); got != 3 {
		t.Errorf("B1/service arm sees %d webhook_events rows, want 3", got)
	}
}
