package graph

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// TestProbeLive is a throwaway diagnostic run.
// It requires a live AGE instance on the sanctioned venue (port 15432).
// When the venue is unavailable or AGE is not installed, the test skips.
func TestProbeLive(t *testing.T) {
	dsn := "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Skipf("skipping: cannot open venue: %v", err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()
	ctx := context.Background()

	// Check if the venue is reachable.
	if err := db.PingContext(ctx); err != nil {
		t.Skipf("skipping: venue unreachable: %v", err)
	}

	// Check if AGE is installed.
	var installed *string
	if err := db.QueryRowContext(ctx,
		"SELECT installed_version FROM pg_available_extensions WHERE name = 'age'").Scan(&installed); err != nil {
		t.Skipf("skipping: cannot probe age extension: %v", err)
	}
	if installed == nil || *installed == "" {
		t.Skip("skipping: Apache AGE is not installed on the venue")
	}

	tenant := "106kprobe"

	t.Logf("CreateGraph err = %v", CreateGraph(ctx, db, tenant))
	// fallback bootstrap
	if _, err := db.ExecContext(ctx, "SELECT ag_catalog.create_graph('"+GraphName(tenant)+"')"); err != nil {
		t.Logf("fallback create_graph: %v", err)
	}
	t.Logf("EnsureSchema err = %v", EnsureSchema(ctx, db, tenant))
	if err := InsertVertex(ctx, db, tenant, LabelConsumer, map[string]interface{}{"consumer_id": "c1", "tenant_id": tenant}); err != nil {
		t.Logf("InsertVertex err = %v", err)
	}
	if err := InsertVertex(ctx, db, tenant, LabelProvider, map[string]interface{}{"provider_id": "p1", "tenant_id": tenant}); err != nil {
		t.Logf("InsertVertex provider err = %v", err)
	}
	if err := InsertVertex(ctx, db, tenant, LabelBooking, map[string]interface{}{"booking_id": "b1", "tenant_id": tenant, "created_at": "2026-10-01"}); err != nil {
		t.Logf("InsertVertex booking err = %v", err)
	}
	if err := InsertVertex(ctx, db, tenant, LabelSession, map[string]interface{}{"session_id": "s1", "tenant_id": tenant, "ended_at": "2026-10-02", "rating": 4.5}); err != nil {
		t.Logf("InsertVertex session err = %v", err)
	}
	if err := InsertEdge(ctx, db, tenant, EdgeBooked, "c1", "b1", "consumer_id", map[string]interface{}{"tenant_id": tenant}); err != nil {
		t.Logf("InsertEdge BOOKED err = %v", err)
	}
	if err := InsertEdge(ctx, db, tenant, EdgeProvided, "p1", "b1", "provider_id", map[string]interface{}{"tenant_id": tenant, "role": "primary"}); err != nil {
		t.Logf("InsertEdge PROVIDED err = %v", err)
	}
	if n, err := QueryPriorBookings(ctx, db, tenant, "c1", "p1"); err != nil {
		t.Logf("QueryPriorBookings err = %v", err)
	} else {
		t.Logf("QueryPriorBookings = %d", n)
	}
	if st, err := QuerySessionStats(ctx, db, tenant, "c1", "p1"); err != nil {
		t.Logf("QuerySessionStats err = %v", err)
	} else {
		t.Logf("QuerySessionStats = %+v", st)
	}
	if m, err := QueryPreferenceMatches(ctx, db, tenant, "c1", "p1"); err != nil {
		t.Logf("QueryPreferenceMatches err = %v", err)
	} else {
		t.Logf("QueryPreferenceMatches = %v", m)
	}
	if n, err := QueryOrgOverlap(ctx, db, tenant, "c1", "p1"); err != nil {
		t.Logf("QueryOrgOverlap err = %v", err)
	} else {
		t.Logf("QueryOrgOverlap = %d", n)
	}
	if n, err := QueryFlagCount(ctx, db, tenant, "c1", "p1"); err != nil {
		t.Logf("QueryFlagCount err = %v", err)
	} else {
		t.Logf("QueryFlagCount = %d", n)
	}
	_ = fmt.Sprint()
	t.Logf("DropGraph err = %v", DropGraph(ctx, db, tenant))
}
