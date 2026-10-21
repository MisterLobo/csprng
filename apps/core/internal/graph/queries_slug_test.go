package graph_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/enrich"
	"github.com/csprng/core/internal/graph"
	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// TKT-291 — the Cypher the helpers emit is stamped with the tenant SLUG
// ---------------------------------------------------------------------------
//
// The projection (cmd/sync) stamps `tenant_id: <slug>` on every vertex and
// edge it writes. A traversal predicate that carries a different value —
// the tenant's UUID, say — matches NOTHING, and it fails silently: no
// error, no warning, just a zero row that reads as "this consumer has no
// history". These tests pin the predicate side to the slug, which is the
// value the stamp carries.
//
// THE PRODUCTION CHAIN, not a hand-rolled call. The test drives the
// enrichment module with the PRODUCTION querier (Options.Querier left
// nil), which issues the five real graph helpers. The authenticated
// tenant id on the context is the tenant's UUID — the shape production
// carries — and the tenant row's slug is what reaches the helpers. Before
// the fix the ctx's tenant id was handed to the helpers verbatim, so every
// emitted predicate carried the UUID and this test went red.

// tenantUUID is the tenant's UUID: the AUTHENTICATED identity (what the
// JWT interceptor puts on the authz context). It must never appear in an
// emitted predicate.
const tenantUUID = "2320e7fc-1140-4be2-af6e-6640d76a3f2d"

// tenantSlug is the tenant ROW's slug: the value that names the tenant's
// graph and that every predicate carries.
const tenantSlug = "acme"

// tenantIDPredicate matches every `tenant_id: '<value>'` the helpers
// inline, so the assertion can walk the predicates one by one instead of
// counting substring occurrences.
var tenantIDPredicate = regexp.MustCompile(`tenant_id:\s*'([^']*)'`)

// errCapture aborts the captured statements after recording them. The
// capture sees the exact SQL the helpers execute; no rows are parsed.
var errCapture = errors.New("capture-only")

// captureConnector records every statement a bun handle issues.
type captureConnector struct {
	mu      *sync.Mutex
	queries *[]string
}

func (c *captureConnector) Connect(context.Context) (driver.Conn, error) {
	return &captureConn{mu: c.mu, queries: c.queries}, nil
}

func (c *captureConnector) Driver() driver.Driver { return captureDriver{} }

type captureDriver struct{}

func (captureDriver) Open(string) (driver.Conn, error) { return nil, errCapture }

type captureConn struct {
	mu      *sync.Mutex
	queries *[]string
}

func (c *captureConn) Prepare(query string) (driver.Stmt, error) {
	return &captureStmt{q: query, mu: c.mu, queries: c.queries}, nil
}

func (c *captureConn) Close() error { return nil }

func (c *captureConn) Begin() (driver.Tx, error) { return nil, errCapture }

type captureStmt struct {
	q       string
	mu      *sync.Mutex
	queries *[]string
}

func (s *captureStmt) Close() error { return nil }

func (s *captureStmt) NumInput() int { return -1 }

func (s *captureStmt) record() {
	s.mu.Lock()
	defer s.mu.Unlock()
	*s.queries = append(*s.queries, s.q)
}

func (s *captureStmt) Exec([]driver.Value) (driver.Result, error) {
	s.record()
	return nil, errCapture
}

func (s *captureStmt) Query([]driver.Value) (driver.Rows, error) {
	s.record()
	return nil, errCapture
}

// captureProductionHelperSQL runs the enrichment module over the PRODUCTION
// querier and returns the exact SQL the graph helpers issued.
//
// The traversal stops at the FIRST helper error (the module's own
// contract), so the capture yields the first helper's statement — which
// is the one that proves the PRODUCTION chain: the ctx carries the
// tenant's UUID, and what reaches the helper is the row's slug.
func captureProductionHelperSQL(t *testing.T) []string {
	t.Helper()
	var mu sync.Mutex
	var queries []string
	sqldb := sql.OpenDB(&captureConnector{mu: &mu, queries: &queries})
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()

	// The authenticated context carries the tenant's UUID — production's
	// shape, and the shape that used to be stamped into the predicates.
	ctx := authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID:   "u-consumer-1",
		TenantID: tenantUUID,
	})
	resolver := func(_ context.Context, id string) (authz.TenantResolution, error) {
		if id != tenantUUID {
			return authz.TenantResolution{}, errors.New("capture: unknown tenant " + id)
		}
		return authz.TenantResolution{
			ID:         uuid.MustParse(tenantUUID),
			SchemaName: "tenant_" + tenantSlug,
			Slug:       tenantSlug,
		}, nil
	}

	// Options.Querier is left nil ON PURPOSE: that is the production
	// querier, the one that calls the five graph helpers.
	if _, err := enrich.Enrich(ctx, db, "c1", []enrich.Candidate{{ProviderID: "p1"}}, "rubric-v1", enrich.Options{
		Resolver: resolver,
	}); err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if len(queries) == 0 {
		t.Fatal("the production querier issued no statement — the capture proves nothing")
	}
	return queries
}

// captureSlugHelperSQL runs the five production helpers against the same
// stub driver and returns the exact SQL each one issued, in helper order.
func captureSlugHelperSQL(t *testing.T) []string {
	t.Helper()
	var mu sync.Mutex
	var queries []string
	sqldb := sql.OpenDB(&captureConnector{mu: &mu, queries: &queries})
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()
	ctx := context.Background()

	if _, err := graph.QueryPriorBookings(ctx, db, tenantSlug, "c1", "p1"); !errors.Is(err, errCapture) {
		t.Fatalf("QueryPriorBookings err = %v, want capture-only abort", err)
	}
	if _, err := graph.QuerySessionStats(ctx, db, tenantSlug, "c1", "p1"); !errors.Is(err, errCapture) {
		t.Fatalf("QuerySessionStats err = %v, want capture-only abort", err)
	}
	if _, err := graph.QueryPreferenceMatches(ctx, db, tenantSlug, "c1", "p1"); !errors.Is(err, errCapture) {
		t.Fatalf("QueryPreferenceMatches err = %v, want capture-only abort", err)
	}
	if _, err := graph.QueryOrgOverlap(ctx, db, tenantSlug, "c1", "p1"); !errors.Is(err, errCapture) {
		t.Fatalf("QueryOrgOverlap err = %v, want capture-only abort", err)
	}
	if _, err := graph.QueryFlagCount(ctx, db, tenantSlug, "c1", "p1"); !errors.Is(err, errCapture) {
		t.Fatalf("QueryFlagCount err = %v, want capture-only abort", err)
	}
	if len(queries) != 5 {
		t.Fatalf("captured %d statements, want 5 (the five graph helpers)", len(queries))
	}
	return queries
}

// TestQueryHelpersUseTenantSlugStamp is the AC4 regression (TKT-291):
// every Cypher statement the five helpers emit carries the tenant's SLUG
// in EVERY tenant_id predicate, names the slug-derived graph, and carries
// no tenant UUID anywhere.
//
// Two halves, and both are load-bearing:
//
//  1. THE PRODUCTION CHAIN. The enrichment module — with the PRODUCTION
//     querier — is driven under an authenticated context carrying the
//     tenant's UUID, and the statement it issues must carry the SLUG.
//     Before the fix the ctx's tenant id was handed to the helpers
//     verbatim, so this statement carried the UUID.
//
//  2. EVERY HELPER. All five helpers are driven directly and each of
//     their statements must carry the slug in every tenant_id predicate.
//
// The UUID half is the load-bearing one: a predicate carrying the UUID
// matches nothing the projection wrote, and the failure is a silent
// zero-match rather than an error.
func TestQueryHelpersUseTenantSlugStamp(t *testing.T) {
	wantGraph := graph.GraphName(tenantSlug)

	assertSlugStamped := func(label string, q string) {
		t.Helper()
		if !strings.Contains(q, wantGraph) {
			t.Errorf("%s does not name the slug-derived graph %q:\n%s", label, wantGraph, q)
		}
		if strings.Contains(q, tenantUUID) {
			t.Errorf("%s carries the tenant UUID — the predicate matches nothing the projection wrote:\n%s", label, q)
		}
		predicates := tenantIDPredicate.FindAllStringSubmatch(q, -1)
		if len(predicates) == 0 {
			t.Fatalf("%s carries no tenant_id predicate at all:\n%s", label, q)
		}
		for _, p := range predicates {
			if p[1] != tenantSlug {
				t.Errorf("%s carries tenant_id %q, want the tenant slug %q:\n%s", label, p[1], tenantSlug, q)
			}
		}
	}

	for i, q := range captureProductionHelperSQL(t) {
		assertSlugStamped(fmt.Sprintf("production querier statement %d", i), q)
	}
	for i, q := range captureSlugHelperSQL(t) {
		assertSlugStamped(fmt.Sprintf("helper statement %d", i), q)
	}
}

// TestGraphNameIsSlugDerived pins the naming rule the helpers rely on:
// the graph is named after the tenant's SLUG.
//
// The slug-derived name and the id-derived name are DIFFERENT names —
// which is exactly why the slug has to be resolved before a graph is
// addressed: a caller that passes the UUID reaches a graph that does not
// exist.
func TestGraphNameIsSlugDerived(t *testing.T) {
	got := graph.GraphName(tenantSlug)
	if got != "graph_tenant_acme" {
		t.Errorf("GraphName(%q) = %q, want %q", tenantSlug, got, "graph_tenant_acme")
	}
	if graph.GraphName(tenantUUID) == got {
		t.Error("the tenant id and the tenant slug address the same graph — the id must never name a resource")
	}
}
