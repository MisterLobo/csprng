package graph

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// sanctionedVenueDSN is the ONLY venue this negative may run against:
// role csprngtest_app, database csprngtest, port 15432. Port 5432 is the
// durable cluster, where an isolation probe asserts nothing — the guard
// below fails closed on any DSN that is not the 15432 path.
const sanctionedVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

// isolationTenants are the two harness tenants. Distinctive names avoid
// colliding with other lanes' throwaway graphs on the shared scratch
// venue; both graphs are dropped by deferred cleanup.
const (
	isolationTenantA = "t106d-iso-a"
	isolationTenantB = "t106d-iso-b"
)

// TestCrossTenantIsolation is the NON-SKIPPABLE cross-tenant negative
// (ADR-018a P4, TKT-106d AC4) on the pinned pgtest-with-AGE venue. A
// read scoped to another tenant returns zero rows; the same read scoped
// to the owning tenant returns its row, proving the zero is a true
// negative and not a vacuous (broken-setup) zero.
//
// Fail-not-skip: EVERY failure mode here — unreachable venue, missing
// AGE, setup error, assertion mismatch — calls t.Fatal/t.Fatalf. There
// is no skip call in this file by construction (a "skipped, no AGE"
// result does NOT satisfy P4). Until the devops-owned pgtest-with-AGE
// image (TKT-251) lands, AGE is absent on the sanctioned venue and this
// test FAILS with a BLOCKED verdict instead of going green by skip.
func TestCrossTenantIsolation(t *testing.T) {
	dsn := os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = sanctionedVenueDSN
	}
	if !strings.Contains(dsn, ":15432") {
		t.Fatalf("refusing non-15432 venue %q: isolation negatives assert nothing outside the sanctioned scratch path (never 5432)", dsn)
	}
	// AGE's cypher() entry point resolves via search_path; the bar's DSN
	// carries no options, so the harness appends the catalog path itself.
	if !strings.Contains(dsn, "options=") {
		dsn += "&options=-c%20search_path%3Dag_catalog%2Cpublic"
	}

	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open venue: %v (BLOCKED — probe 15432 before concluding the venue is down)", err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping venue: %v (BLOCKED — no skip path exists)", err)
	}

	var installed *string
	if err := db.QueryRowContext(ctx,
		"SELECT installed_version FROM pg_available_extensions WHERE name = 'age'").Scan(&installed); err != nil {
		t.Fatalf("probe age extension: %v (BLOCKED — no skip path exists)", err)
	}
	if installed == nil || *installed == "" {
		t.Fatalf("BLOCKED: Apache AGE is not installed on the sanctioned venue — the AC4 negative needs the devops-owned pgtest-with-AGE image (TKT-251); failing closed per ADR-018a P4, never skipping")
	}
	t.Logf("age %s present; running cross-tenant negative", *installed)

	for _, tenant := range []string{isolationTenantA, isolationTenantB} {
		if err := CreateGraph(ctx, db, tenant); err != nil {
			t.Fatalf("create graph for %q: %v", tenant, err)
		}
		if err := EnsureSchema(ctx, db, tenant); err != nil {
			t.Fatalf("ensure schema for %q: %v", tenant, err)
		}
	}
	defer func() {
		for _, tenant := range []string{isolationTenantA, isolationTenantB} {
			if err := DropGraph(context.Background(), db, tenant); err != nil {
				t.Logf("cleanup drop graph %q: %v", tenant, err)
			}
		}
	}()

	// Seed tenant A ONLY: consumer c1 flags provider p1. Seeding uses
	// explicit Cypher with tenant_id on every vertex and every edge —
	// the same predicate shape the helpers assert.
	seed := []string{
		`SELECT * FROM cypher('` + GraphName(isolationTenantA) + `', $$ CREATE (c:Consumer {consumer_id: 'c1', tenant_id: '` + isolationTenantA + `'}) RETURN c $$) as (v agtype)`,
		`SELECT * FROM cypher('` + GraphName(isolationTenantA) + `', $$ CREATE (p:Provider {provider_id: 'p1', tenant_id: '` + isolationTenantA + `'}) RETURN p $$) as (v agtype)`,
		`SELECT * FROM cypher('` + GraphName(isolationTenantA) + `', $$ MATCH (c:Consumer {consumer_id: 'c1', tenant_id: '` + isolationTenantA + `'}), (p:Provider {provider_id: 'p1', tenant_id: '` + isolationTenantA + `'}) CREATE (c)-[f:FLAGGED {tenant_id: '` + isolationTenantA + `'}]->(p) RETURN f $$) as (e agtype)`,
	}
	for i, stmt := range seed {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed tenant A stmt %d: %v", i, err)
		}
	}

	// Negative: the same logical read scoped to tenant B reads B's named
	// graph, which holds no such edge — zero rows.
	cross, err := QueryFlagCount(ctx, db, isolationTenantB, "c1", "p1")
	if err != nil {
		t.Fatalf("cross-tenant read: %v", err)
	}
	if cross != 0 {
		t.Fatalf("cross-tenant read returned %d, want 0 — tenant bleed", cross)
	}

	// Non-vacuous positive: the same read scoped to tenant A returns its
	// row, proving the zero above is isolation and not a broken setup.
	own, err := QueryFlagCount(ctx, db, isolationTenantA, "c1", "p1")
	if err != nil {
		t.Fatalf("own-tenant read: %v", err)
	}
	if own != 1 {
		t.Fatalf("own-tenant read returned %d, want 1 — setup is vacuous, the negative proves nothing", own)
	}
}
