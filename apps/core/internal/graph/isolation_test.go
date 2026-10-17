package graph

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/csprng/core/internal/testvenue"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// sanctionedVenueDSN is the BASE venue this negative runs against: role
// csprngtest_app, port 15432. Per TKT-267 the suite runs on its own
// per-package database derived from this base (database name derived,
// userinfo/host/port untouched), never on the shared csprngtest database
// the base names. Port 5432 is the durable cluster, where an isolation
// probe asserts nothing — the guard below fails closed on any DSN that is
// not the 15432 path.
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
	base := os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL")
	if base == "" {
		base = sanctionedVenueDSN
	}
	if !strings.Contains(base, ":15432") {
		t.Fatalf("refusing non-15432 venue %q: isolation negatives assert nothing outside the sanctioned scratch path (never 5432)", base)
	}
	// TKT-267: run this suite on its own fixed per-package database,
	// derived from the venue base DSN and dropped/recreated from
	// template1 at start, so reruns are deterministic and a poisoned run
	// blocks only this package. MustDropAndRecreate fails loudly when the
	// venue is unreachable — there is no silent fallback to a shared
	// database.
	dsn := testvenue.MustDropAndRecreate(t, base, "graph")
	if u, err := url.Parse(dsn); err == nil && u.User != nil {
		// The log names the venue this suite runs on — host and per-package
		// database, never the secret.
		u.User = url.User(u.User.Username())
		t.Logf("TKT-267: running the cross-tenant negative on the per-package venue %s", u.String())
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
	defer sqldb.Close()
	// Single-backend pinning (load-bearing, not tuning): AGE executes
	// cypher() via a per-backend analyzer hook installed when age.so is
	// first auto-loaded into that backend by a C-function call
	// (create_graph/drop_graph below). A pooled FRESH backend has no hook
	// and every cypher() on it fails with "unhandled cypher(cstring)
	// function call" — so the whole test must ride ONE connection whose
	// first AGE statement is the drop/create pair, never cypher().
	sqldb.SetMaxOpenConns(1)
	ctx := context.Background()
	if err := sqldb.PingContext(ctx); err != nil {
		t.Fatalf("ping venue: %v (BLOCKED — no skip path exists)", err)
	}

	var installed *string
	if err := sqldb.QueryRowContext(ctx,
		"SELECT installed_version FROM pg_available_extensions WHERE name = 'age'").Scan(&installed); err != nil {
		t.Fatalf("probe age extension: %v (BLOCKED — no skip path exists)", err)
	}
	if installed == nil || *installed == "" {
		t.Fatalf("BLOCKED: Apache AGE is not installed on the sanctioned venue — the AC4 negative needs the devops-owned pgtest-with-AGE image (TKT-251); failing closed per ADR-018a P4, never skipping")
	}
	t.Logf("age %s present; running cross-tenant negative", *installed)

	for _, tenant := range []string{isolationTenantA, isolationTenantB} {
		if err := ensureIsolationGraph(ctx, sqldb, tenant); err != nil {
			t.Fatalf("create graph for %q: %v", tenant, err)
		}
		if err := ensureIsolationSchema(ctx, sqldb, tenant); err != nil {
			t.Fatalf("ensure schema for %q: %v", tenant, err)
		}
	}
	defer func() {
		for _, tenant := range []string{isolationTenantA, isolationTenantB} {
			if err := dropIsolationGraph(context.Background(), sqldb, tenant); err != nil {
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
		if _, err := sqldb.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed tenant A stmt %d: %v", i, err)
		}
	}

	// Negative: the same logical read scoped to tenant B reads B's named
	// graph, which holds no such edge — zero rows.
	cross, err := queryIsolationFlagCount(ctx, sqldb, isolationTenantB, "c1", "p1")
	if err != nil {
		t.Fatalf("cross-tenant read: %v", err)
	}
	if cross != 0 {
		t.Fatalf("cross-tenant read returned %d, want 0 — tenant bleed", cross)
	}

	// Non-vacuous positive: the same read scoped to tenant A returns its
	// row, proving the zero above is isolation and not a broken setup.
	own, err := queryIsolationFlagCount(ctx, sqldb, isolationTenantA, "c1", "p1")
	if err != nil {
		t.Fatalf("own-tenant read: %v", err)
	}
	if own != 1 {
		t.Fatalf("own-tenant read returned %d, want 1 — setup is vacuous, the negative proves nothing", own)
	}
}

// Harness-local DDL/read helpers (TKT-106d AC4 micro-fix).
//
// Root cause of the green-venue failure
// "create graph ...: check graph existence: expected 1 arguments, got 0":
// the product helpers (graph.go CreateGraph/DropGraph, schema.go
// ensureLabel, queries.go *) bind SQL parameters as $1..$N but execute
// through bun.DB.QueryRowContext/ExecContext. bun interpolates Go args
// ONLY at "?" placeholders — bun v1.2.18 db.go QueryRowContext calls
// db.format (gen.FormatQuery) and then invokes the driver with the
// formatted query and ZERO args — so a literal "$1" survives formatting
// while the Go arg is dropped, and pgx sees one placeholder with zero
// args. The fellow-lane diagnostic zz_bunparam_test.go shows the same
// shape ("SELECT $1::int" + arg fails, "SELECT ?" + arg works). The defect
// is therefore provably in the product helpers' placeholder style, not in
// the venue and not in this test's call arity (CreateGraph(ctx, db,
// tenant) matches its signature exactly).
//
// A second, independent block sits behind the first (probed live on 15432
// as csprngtest_app, 2026-10-09): the role has NO SELECT on
// ag_catalog.ag_graph ("permission denied for table ag_graph",
// SQLSTATE 42501 — raw-psql repro, driver-independent), so even a
// placeholder-correct existence check cannot run as this role; and the
// product DropGraph statement ("DROP GRAPH IF EXISTS ...") is rejected by
// the server ("syntax error at or near GRAPH"). The working,
// least-privilege path is AGE's own API — create_graph($1) /
// drop_graph($1, cascade) — which this role IS permitted to execute.
//
// This slice is authorized to edit ONLY this test file, so the test
// routes around both defects with check-free raw-database/sql helpers
// (drop-if-present, then create fresh, then create labels
// unconditionally — a fresh graph is label-free by construction, so no
// catalog read is needed anywhere). The drop/create pair doubles as the
// session's AGE library load: the first C-function call auto-loads
// age.so into the backend and installs the cypher analyzer hook, which
// is why the pool is pinned to one connection (see SetMaxOpenConns
// above) — cypher() before any C call on a backend fails with the stub
// error, proven by probe, not by reading code. The owning lanes'
// product fixes are: helpers to "?" placeholders, DropGraph to
// drop_graph(cascade), EnsureSchema's "as (agtype)" alias to a full
// "as (r agtype)" column definition (bare alias is a syntax error on
// AGE 1.8's SETOF-record cypher), and a venue-grant decision for
// catalog reads (TKT-251 follow-up). Never "fix" this from this slice
// by editing graph.go/schema.go/queries.go.

// ensureIsolationGraph creates a FRESH per-tenant named graph: any stale
// graph from an interrupted run is cascade-dropped first ("does not
// exist" on a clean venue is swallowed, not failed), then the graph is
// created via AGE's create_graph API over raw database/sql, where $1
// binds natively.
func ensureIsolationGraph(ctx context.Context, sqldb *sql.DB, tenantID string) error {
	graphName := GraphName(tenantID)

	if _, err := sqldb.ExecContext(ctx,
		"SELECT ag_catalog.drop_graph($1, true)", graphName); err != nil {
		if !strings.Contains(err.Error(), "does not exist") {
			return fmt.Errorf("reset graph: %w", err)
		}
	}

	if _, err := sqldb.ExecContext(ctx,
		"SELECT ag_catalog.create_graph($1)", graphName); err != nil {
		return fmt.Errorf("create graph: %w", err)
	}

	return nil
}

// dropIsolationGraph cascade-drops the per-tenant named graph.
// "does not exist" is swallowed so deferred cleanup is idempotent.
func dropIsolationGraph(ctx context.Context, sqldb *sql.DB, tenantID string) error {
	if _, err := sqldb.ExecContext(ctx,
		"SELECT ag_catalog.drop_graph($1, true)", GraphName(tenantID)); err != nil {
		if strings.Contains(err.Error(), "does not exist") {
			return nil
		}
		return fmt.Errorf("drop graph: %w", err)
	}

	return nil
}

// ensureIsolationSchema creates all vertex and edge labels in the graph
// if they do not exist. It mirrors EnsureSchema's label set (driven by
// the same VertexLabels()/EdgeLabels() product tables) over raw
// database/sql.
func ensureIsolationSchema(ctx context.Context, sqldb *sql.DB, tenantID string) error {
	graphName := GraphName(tenantID)

	for _, vl := range VertexLabels() {
		if err := ensureIsolationLabel(ctx, sqldb, graphName, vl.Name, "vertex"); err != nil {
			return fmt.Errorf("ensure vertex label %s: %w", vl.Name, err)
		}
	}

	for _, el := range EdgeLabels() {
		if err := ensureIsolationLabel(ctx, sqldb, graphName, el.Name, "edge"); err != nil {
			return fmt.Errorf("ensure edge label %s: %w", el.Name, err)
		}
	}

	return nil
}

// ensureIsolationLabel creates a vertex or edge label. The graph is
// always freshly created by ensureIsolationGraph, hence label-free by
// construction, so creation is unconditional — no catalog read, which
// this role is not permitted (see helpers header).
func ensureIsolationLabel(ctx context.Context, sqldb *sql.DB, graphName, labelName, labelType string) error {
	var query string
	if labelType == "vertex" {
		query = fmt.Sprintf("SELECT * FROM cypher('%s', $$ CREATE (:%s) $$) as (r agtype)", graphName, labelName)
	} else {
		query = fmt.Sprintf("SELECT * FROM cypher('%s', $$ CREATE ()-[:%s]->() $$) as (r agtype)", graphName, labelName)
	}

	if _, err := sqldb.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("create %s label %s: %w", labelType, labelName, err)
	}

	return nil
}

// queryIsolationFlagCount returns the number of FLAGGED edges between a
// consumer and provider in the tenant's named graph. It mirrors
// QueryFlagCount's predicate shape, with values interpolated as Cypher
// literals (the same style the seed statements above already use) so no
// SQL-parameter placeholder crosses a driver boundary at all.
func queryIsolationFlagCount(ctx context.Context, sqldb *sql.DB, tenantID, consumerID, providerID string) (int, error) {
	graphName := GraphName(tenantID)

	query := fmt.Sprintf(`
		SELECT * FROM cypher('%s', $$
			MATCH (c:Consumer {consumer_id: %s, tenant_id: %s})
			      -[:FLAGGED {tenant_id: %s}]-> (p:Provider {provider_id: %s, tenant_id: %s})
			RETURN count(p) AS flag_count
		$$) as (flag_count agtype)
	`, graphName, cypherLit(consumerID), cypherLit(tenantID), cypherLit(tenantID), cypherLit(providerID), cypherLit(tenantID))

	var result int
	if err := sqldb.QueryRowContext(ctx, query).Scan(&result); err != nil {
		return 0, fmt.Errorf("query flag count: %w", err)
	}

	return result, nil
}

// cypherLit is defined in queries.go (moved here from the test file).
