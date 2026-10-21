package enrich

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/graph"
	"github.com/google/uuid"
)

// errCapture aborts captured helper calls after recording their SQL.
// The helpers surface it wrapped; tests assert on the recording, never
// on rows — no result parsing is involved, so the capture is exact.
var errCapture = errors.New("capture-only")

type captureConnector struct {
	mu      *sync.Mutex
	queries *[]string
}

func (c *captureConnector) Connect(context.Context) (driver.Conn, error) {
	return &captureConn{mu: c.mu, queries: c.queries}, nil
}

func (c *captureConnector) Driver() driver.Driver { return captureDriver{} }

type captureDriver struct{}

func (captureDriver) Open(string) (driver.Conn, error) {
	return nil, errCapture
}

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

// captureHelperSQL runs the real helper entry points against a stub
// driver and returns the exact SQL each helper issued, in helper order:
// PriorBookings, SessionStats, PreferenceMatches, OrgOverlap, FlagCount.
// This keeps the AC3 assertions pinned to production query text without
// a venue: the capture sees what the helpers actually execute.
func captureHelperSQL(t *testing.T) []string {
	t.Helper()
	var mu sync.Mutex
	var queries []string
	sqldb := sql.OpenDB(&captureConnector{mu: &mu, queries: &queries})
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()
	ctx := context.Background()

	if _, err := graph.QueryPriorBookings(ctx, db, "acme", "c1", "p1"); !errors.Is(err, errCapture) {
		t.Fatalf("QueryPriorBookings err = %v, want capture-only abort", err)
	}
	if _, err := graph.QuerySessionStats(ctx, db, "acme", "c1", "p1"); !errors.Is(err, errCapture) {
		t.Fatalf("QuerySessionStats err = %v, want capture-only abort", err)
	}
	if _, err := graph.QueryPreferenceMatches(ctx, db, "acme", "c1", "p1"); !errors.Is(err, errCapture) {
		t.Fatalf("QueryPreferenceMatches err = %v, want capture-only abort", err)
	}
	if _, err := graph.QueryOrgOverlap(ctx, db, "acme", "c1", "p1"); !errors.Is(err, errCapture) {
		t.Fatalf("QueryOrgOverlap err = %v, want capture-only abort", err)
	}
	if _, err := graph.QueryFlagCount(ctx, db, "acme", "c1", "p1"); !errors.Is(err, errCapture) {
		t.Fatalf("QueryFlagCount err = %v, want capture-only abort", err)
	}
	if len(queries) != 5 {
		t.Fatalf("captured %d queries, want 5", len(queries))
	}
	return queries
}

// ctxWithTenant returns a ctx carrying the authenticated TenantContext
// for tenantID — the only scope source the module honors.
func ctxWithTenant(tenantID string) context.Context {
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID:   "u-consumer-1",
		TenantID: tenantID,
	})
}

// The tenant fixtures of this suite, in the PRODUCTION shape (TKT-291):
// the authenticated tenant id is the tenant's UUID, and the tenant ROW
// carries the slug that names the tenant's resources.
//
// Before the fix these were the same string, which is exactly what hid
// the defect: a UUID passed where a slug is required names a graph that
// does not exist.
const (
	// fixtureTenantUUID is the AUTHENTICATED tenant id — the value the
	// JWT interceptor puts on the authz context.
	fixtureTenantUUID = "2320e7fc-1140-4be2-af6e-6640d76a3f2d"
	// fixtureSlug is the tenant ROW's slug: the value the per-tenant
	// graph is named after and the value every tenant_id predicate
	// carries.
	fixtureSlug = "acme"
	// fixtureSchemaName is the tenant ROW's own schema name.
	fixtureSchemaName = "tenant_acme"
)

// fixtureResolver resolves the authenticated tenant id into the tenant
// row — the seam the module reads (TKT-291). It is the shape the tenant
// directory's own resolver has: the row's own slug and schema name,
// never a name derived from the id.
func fixtureResolver(_ context.Context, tenantID string) (authz.TenantResolution, error) {
	if tenantID != fixtureTenantUUID {
		return authz.TenantResolution{}, errors.New("enrich test: unknown tenant " + tenantID)
	}
	return authz.TenantResolution{
		ID:         uuid.MustParse(fixtureTenantUUID),
		SchemaName: fixtureSchemaName,
		Slug:       fixtureSlug,
	}, nil
}

// fakeQuerier is the hermetic traversal backend. tenants records the
// tenant id of every call in order; row, when set, is served per
// provider id; err, when set, fails every call (graph unavailable);
// block, when set, waits for ctx cancellation (budget-exceeded path)
// with a 5s watchdog so a broken bound fails instead of hanging.
type fakeRow struct {
	prior   int
	stats   *graph.SessionStats
	prefs   []string
	overlap int
	flags   int
}

type fakeQuerier struct {
	mu      sync.Mutex
	tenants []string
	rows    map[string]fakeRow
	err     error
	block   bool
}

func (f *fakeQuerier) record(tenantID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tenants = append(f.tenants, tenantID)
}

func (f *fakeQuerier) row(providerID string) fakeRow {
	if f.rows == nil {
		return fakeRow{}
	}
	return f.rows[providerID]
}

func (f *fakeQuerier) maybeBlock(ctx context.Context) error {
	if !f.block {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(5 * time.Second):
		return errors.New("fakeQuerier: bound not enforced within 5s")
	}
}

func (f *fakeQuerier) QueryPriorBookings(ctx context.Context, _ *bun.DB, tenantID, _, _ string) (int, error) {
	f.record(tenantID)
	if err := f.maybeBlock(ctx); err != nil {
		return 0, err
	}
	if f.err != nil {
		return 0, f.err
	}
	// ProviderID is not forwarded here: the package-level fake serves
	// one row shape for every candidate; per-candidate shapes use rows.
	return 0, nil
}

func (f *fakeQuerier) QuerySessionStats(ctx context.Context, _ *bun.DB, tenantID, _, _ string) (*graph.SessionStats, error) {
	f.record(tenantID)
	if err := f.maybeBlock(ctx); err != nil {
		return nil, err
	}
	if f.err != nil {
		return nil, f.err
	}
	return nil, nil
}

func (f *fakeQuerier) QueryPreferenceMatches(ctx context.Context, _ *bun.DB, tenantID, _, _ string) ([]string, error) {
	f.record(tenantID)
	if err := f.maybeBlock(ctx); err != nil {
		return nil, err
	}
	if f.err != nil {
		return nil, f.err
	}
	return nil, nil
}

func (f *fakeQuerier) QueryOrgOverlap(ctx context.Context, _ *bun.DB, tenantID, _, _ string) (int, error) {
	f.record(tenantID)
	if err := f.maybeBlock(ctx); err != nil {
		return 0, err
	}
	if f.err != nil {
		return 0, f.err
	}
	return 0, nil
}

func (f *fakeQuerier) QueryFlagCount(ctx context.Context, _ *bun.DB, tenantID, _, _ string) (int, error) {
	f.record(tenantID)
	if err := f.maybeBlock(ctx); err != nil {
		return 0, err
	}
	if f.err != nil {
		return 0, f.err
	}
	return 0, nil
}

// rowQuerier serves per-provider rows for the partial-signal tests
// (AC8) while recording tenant ids like fakeQuerier.
type rowQuerier struct {
	fakeQuerier
}

func (q *rowQuerier) QueryPriorBookings(_ context.Context, _ *bun.DB, tenantID, _, providerID string) (int, error) {
	q.record(tenantID)
	return q.row(providerID).prior, nil
}

func (q *rowQuerier) QuerySessionStats(_ context.Context, _ *bun.DB, tenantID, _, providerID string) (*graph.SessionStats, error) {
	q.record(tenantID)
	return q.row(providerID).stats, nil
}

func (q *rowQuerier) QueryPreferenceMatches(_ context.Context, _ *bun.DB, tenantID, _, providerID string) ([]string, error) {
	q.record(tenantID)
	return q.row(providerID).prefs, nil
}

func (q *rowQuerier) QueryOrgOverlap(_ context.Context, _ *bun.DB, tenantID, _, providerID string) (int, error) {
	q.record(tenantID)
	return q.row(providerID).overlap, nil
}

func (q *rowQuerier) QueryFlagCount(_ context.Context, _ *bun.DB, tenantID, _, providerID string) (int, error) {
	q.record(tenantID)
	return q.row(providerID).flags, nil
}

func recordedTenants(q *fakeQuerier) []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]string(nil), q.tenants...)
}

// TestResolveGraphNameUsesTenantSlug proves the named graph resolves from
// the tenant ROW, not from the authenticated tenant id (TKT-291).
//
// The shape is the PRODUCTION shape: the ctx carries the tenant's UUID
// (that is what the JWT interceptor puts there), and the injected
// resolver answers with the row — slug "acme", schema "tenant_acme". The
// asserted graph name is therefore graph_tenant_acme, the SLUG-derived
// name, and every helper call in a full Enrich run carries the slug.
//
// The pre-fix derivation (graph_tenant_<ctx tenant id>) would name a
// graph that does not exist, and its predicate value would not match the
// tenant_id the projection stamps — a silent zero-match, not an error.
func TestResolveGraphNameUsesTenantSlug(t *testing.T) {
	ctx := ctxWithTenant(fixtureTenantUUID)
	name, err := ResolveGraphName(ctx, fixtureResolver)
	if err != nil {
		t.Fatalf("ResolveGraphName: %v", err)
	}
	if name != "graph_tenant_acme" {
		t.Errorf("ResolveGraphName = %q, want %q (the RESOLVED slug, not the tenant id)", name, "graph_tenant_acme")
	}
	if strings.Contains(name, fixtureTenantUUID) {
		t.Errorf("ResolveGraphName = %q carries the tenant UUID — the graph is named by the slug", name)
	}

	fq := &fakeQuerier{}
	candidates := []Candidate{{ProviderID: "p1"}, {ProviderID: "p2"}}
	if _, err := Enrich(ctx, bun.NewDB(nil, pgdialect.New()), "c1", candidates, "rubric-v1", Options{Querier: fq, Resolver: fixtureResolver}); err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	got := recordedTenants(fq)
	if len(got) != 5*len(candidates) {
		t.Fatalf("recorded %d tenant ids, want %d (5 reads x %d candidates)", len(got), 5*len(candidates), len(candidates))
	}
	for _, tenantID := range got {
		if tenantID != fixtureSlug {
			t.Errorf("helper call carried tenant %q, want %q (the resolved slug)", tenantID, fixtureSlug)
		}
		if tenantID == fixtureTenantUUID {
			t.Errorf("helper call carried the tenant UUID %q — the predicate would match nothing", tenantID)
		}
	}
}

// TestUnresolvableScopeFallsBackToRubricOnly proves the fail-closed
// default (TKT-291): a missing resolver, a failing resolver, and a row
// with no slug all degrade to the rubric-only fallback — never to a
// graph_tenant_<uuid> name.
func TestUnresolvableScopeFallsBackToRubricOnly(t *testing.T) {
	ctx := ctxWithTenant(fixtureTenantUUID)
	candidates := []Candidate{{ProviderID: "p1"}}

	failing := func(context.Context, string) (authz.TenantResolution, error) {
		return authz.TenantResolution{}, errors.New("directory unavailable")
	}
	slugless := func(context.Context, string) (authz.TenantResolution, error) {
		return authz.TenantResolution{ID: uuid.MustParse(fixtureTenantUUID), SchemaName: fixtureSchemaName}, nil
	}

	for name, tc := range map[string]struct {
		resolver ScopeResolver
	}{
		"no resolver":      {resolver: nil},
		"failing resolver": {resolver: failing},
		"slugless row":     {resolver: slugless},
	} {
		t.Run(name, func(t *testing.T) {
			fq := &fakeQuerier{}
			res, err := Enrich(ctx, bun.NewDB(nil, pgdialect.New()), "c1", candidates, "rubric-v1", Options{
				Querier:  fq,
				Resolver: tc.resolver,
			})
			if err != nil {
				t.Fatalf("Enrich: %v", err)
			}
			if !res.Fallback {
				t.Error("Fallback = false on an unresolvable scope, want true")
			}
			if len(res.Degraded) != 1 || res.Degraded[0] != DegradedFlag {
				t.Errorf("Degraded = %q, want exactly [%q]", res.Degraded, DegradedFlag)
			}
			if len(recordedTenants(fq)) != 0 {
				t.Error("an unresolvable scope still reached the traversal backend")
			}
		})
	}
}

// TestCallerSuppliedGraphNameRejected proves an override attempt against
// another tenant's graph fails closed, and that a missing context does
// too. An override equal to the derived name is harmless and proceeds.
func TestCallerSuppliedGraphNameRejected(t *testing.T) {
	ctx := ctxWithTenant(fixtureTenantUUID)
	fq := &fakeQuerier{}
	candidates := []Candidate{{ProviderID: "p1"}}

	_, err := Enrich(ctx, bun.NewDB(nil, pgdialect.New()), "c1", candidates, "rubric-v1", Options{
		Querier:           fq,
		Resolver:          fixtureResolver,
		GraphNameOverride: "tenant_evil",
	})
	if !errors.Is(err, ErrGraphNameOverrideRejected) {
		t.Errorf("override err = %v, want ErrGraphNameOverrideRejected", err)
	}
	if len(recordedTenants(fq)) != 0 {
		t.Error("rejected override still reached the traversal backend")
	}

	if _, err := Enrich(context.Background(), bun.NewDB(nil, pgdialect.New()), "c1", candidates, "rubric-v1", Options{Querier: &fakeQuerier{}, Resolver: fixtureResolver}); !errors.Is(err, ErrNoTenantContext) {
		t.Errorf("missing context err = %v, want ErrNoTenantContext", err)
	}

	fq2 := &fakeQuerier{}
	if _, err := Enrich(ctx, bun.NewDB(nil, pgdialect.New()), "c1", candidates, "rubric-v1", Options{
		Querier:  fq2,
		Resolver: fixtureResolver,
		// The harmless override is the DERIVED graph name — the prefix
		// is part of it, so "tenant_acme" is no longer equal to the
		// derived name and would be rejected as a foreign graph.
		GraphNameOverride: "graph_tenant_acme",
	}); err != nil {
		t.Errorf("harmless override err = %v, want nil", err)
	}
}

// TestVertexReadRequiresTenantPredicate runs the validator over the real
// helper SQL (captured, no venue): every production vertex read must
// carry its tenant_id predicate. The planted unpredicated vertex query
// MUST be rejected — remove one vertex predicate from production SQL
// and this test goes red.
func TestVertexReadRequiresTenantPredicate(t *testing.T) {
	queries := captureHelperSQL(t)
	for i, q := range queries {
		if err := validateTraversalQuery(q); err != nil {
			t.Errorf("production query %d rejected: %v\n%s", i, err, q)
		}
	}

	planted := strings.Replace(queries[0], "(c:Consumer {consumer_id: 'c1', tenant_id: 'acme'})", "(c:Consumer {consumer_id: 'c1'})", 1)
	if planted == queries[0] {
		t.Fatal("plant setup failed: vertex predicate not found in captured SQL")
	}
	if err := validateTraversalQuery(planted); err == nil {
		t.Error("planted unpredicated VERTEX query was accepted — validator is blind to vertex reads")
	} else if !strings.Contains(err.Error(), "vertex") {
		t.Errorf("planted vertex rejection names the wrong layer: %v", err)
	}
}

// TestEdgeReadRequiresTenantPredicate is the edge-side mirror: every
// production edge read must carry its tenant_id predicate, and the
// planted unpredicated edge query MUST be rejected.
func TestEdgeReadRequiresTenantPredicate(t *testing.T) {
	queries := captureHelperSQL(t)
	for i, q := range queries {
		if err := validateTraversalQuery(q); err != nil {
			t.Errorf("production query %d rejected: %v\n%s", i, err, q)
		}
	}

	planted := strings.Replace(queries[0], "-[:BOOKED {tenant_id: 'acme'}]->", "-[:BOOKED]->", 1)
	if planted == queries[0] {
		t.Fatal("plant setup failed: edge predicate not found in captured SQL")
	}
	if err := validateTraversalQuery(planted); err == nil {
		t.Error("planted unpredicated EDGE query was accepted — validator is blind to edge reads")
	} else if !strings.Contains(err.Error(), "edge") {
		t.Errorf("planted edge rejection names the wrong layer: %v", err)
	}
}

// TestFallbackEmitsDegradedFlag proves the machine layer: an unavailable
// graph degrades the whole set with exactly the single-valued flag.
func TestFallbackEmitsDegradedFlag(t *testing.T) {
	ctx := ctxWithTenant(fixtureTenantUUID)
	candidates := []Candidate{{ProviderID: "p1"}, {ProviderID: "p2"}}

	res, err := Enrich(ctx, bun.NewDB(nil, pgdialect.New()), "c1", candidates, "rubric-v1", Options{
		Querier:  &fakeQuerier{err: errors.New("graph unavailable")},
		Resolver: fixtureResolver,
	})
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if !res.Fallback {
		t.Error("Fallback = false on unavailable graph, want true")
	}
	if len(res.Degraded) != 1 || res.Degraded[0] != DegradedFlag {
		t.Errorf("Degraded = %q, want exactly [%q] (single-valued, SEC-A1)", res.Degraded, DegradedFlag)
	}
}

// TestFallbackEmitsRubricVersion proves the opaque version round-trips
// untouched into fallback metadata for the audit record.
func TestFallbackEmitsRubricVersion(t *testing.T) {
	ctx := ctxWithTenant(fixtureTenantUUID)
	candidates := []Candidate{{ProviderID: "p1"}}

	res, err := Enrich(ctx, nil, "c1", candidates, "rubric-2026-10-09-rc3", Options{Resolver: fixtureResolver})
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if !res.Fallback {
		t.Error("Fallback = false on absent graph, want true")
	}
	if res.RubricVersion != "rubric-2026-10-09-rc3" {
		t.Errorf("RubricVersion = %q, want the opaque input round-tripped", res.RubricVersion)
	}

	ok, err := Enrich(ctx, bun.NewDB(nil, pgdialect.New()), "c1", candidates, "rubric-2026-10-09-rc3", Options{Querier: &fakeQuerier{}, Resolver: fixtureResolver})
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if ok.RubricVersion != "rubric-2026-10-09-rc3" {
		t.Errorf("success-path RubricVersion = %q, want round-trip", ok.RubricVersion)
	}
	if ok.ModuleVersion != ModuleVersion {
		t.Errorf("ModuleVersion = %q, want %q (lockstep marker)", ok.ModuleVersion, ModuleVersion)
	}
}

// TestNeutralScoreEmitsNoFlag proves the flag fires ONLY on an
// actually-dropped affinity signal: a healthy traversal with no history
// (cold start) or all-zero facts stays unflagged.
func TestNeutralScoreEmitsNoFlag(t *testing.T) {
	ctx := ctxWithTenant(fixtureTenantUUID)
	candidates := []Candidate{{ProviderID: "p1"}, {ProviderID: "p2"}}

	res, err := Enrich(ctx, bun.NewDB(nil, pgdialect.New()), "c1", candidates, "rubric-v1", Options{Querier: &fakeQuerier{}, Resolver: fixtureResolver})
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if res.Fallback {
		t.Error("Fallback = true on neutral scores, want false (flag fires only on dropped signal)")
	}
	if len(res.Degraded) != 0 {
		t.Errorf("Degraded = %q on neutral scores, want empty", res.Degraded)
	}
	if len(res.Features) != len(candidates) {
		t.Fatalf("Features has %d rows, want %d (candidates kept)", len(res.Features), len(candidates))
	}
	for _, f := range res.Features {
		if f.RelationScore != 0 || f.HasSignal {
			t.Errorf("neutral row %+v: want zero score with HasSignal=false", f)
		}
	}
}

// TestUnavailableFallsBackToRubricOnly proves both unavailable shapes —
// absent handle and failing backend — degrade to rubric-only with the
// flag set and no affinity signal, keeping every candidate row.
func TestUnavailableFallsBackToRubricOnly(t *testing.T) {
	ctx := ctxWithTenant(fixtureTenantUUID)
	candidates := []Candidate{{ProviderID: "p1"}, {ProviderID: "p2"}}

	for name, tc := range map[string]struct {
		db *bun.DB
		q  Querier
	}{
		"absent handle":   {db: nil, q: nil},
		"failing backend": {db: bun.NewDB(nil, pgdialect.New()), q: &fakeQuerier{err: errors.New("connection refused")}},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := Enrich(ctx, tc.db, "c1", candidates, "rubric-v1", Options{Querier: tc.q, Resolver: fixtureResolver})
			if err != nil {
				t.Fatalf("Enrich: %v", err)
			}
			if !res.Fallback {
				t.Error("Fallback = false, want true")
			}
			if len(res.Degraded) != 1 || res.Degraded[0] != DegradedFlag {
				t.Errorf("Degraded = %q, want [%q]", res.Degraded, DegradedFlag)
			}
			if len(res.Features) != len(candidates) {
				t.Fatalf("Features has %d rows, want %d (candidates kept)", len(res.Features), len(candidates))
			}
			for _, f := range res.Features {
				if f.HasSignal || f.RelationScore != 0 {
					t.Errorf("fallback row %+v carries affinity, want none", f)
				}
			}
		})
	}
}

// TestContextTimeoutFallsBack proves a traversal that outlives its
// budget degrades with the flag set instead of hanging the caller.
func TestContextTimeoutFallsBack(t *testing.T) {
	ctx := ctxWithTenant(fixtureTenantUUID)
	candidates := []Candidate{{ProviderID: "p1"}}

	res, err := Enrich(ctx, bun.NewDB(nil, pgdialect.New()), "c1", candidates, "rubric-v1", Options{
		Querier:          &fakeQuerier{block: true},
		Resolver:         fixtureResolver,
		TraversalTimeout: 20 * time.Millisecond,
		StatementTimeout: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if !res.Fallback {
		t.Error("Fallback = false after budget expiry, want true")
	}
	if len(res.Degraded) != 1 || res.Degraded[0] != DegradedFlag {
		t.Errorf("Degraded = %q, want [%q]", res.Degraded, DegradedFlag)
	}
}

// TestMissingEdgeScoresZero proves partial data degrades one row, not
// the set: the candidate with missing edge facts scores zero and is
// kept, while the set-level signal (and flag state) is untouched.
func TestMissingEdgeScoresZero(t *testing.T) {
	ctx := ctxWithTenant(fixtureTenantUUID)
	candidates := []Candidate{{ProviderID: "p-signal"}, {ProviderID: "p-missing"}}
	q := &rowQuerier{}
	q.rows = map[string]fakeRow{
		"p-signal": {
			prior:   3,
			stats:   &graph.SessionStats{LastSession: "2026-09-30", AvgRating: 4.5},
			prefs:   []string{"quiet"},
			overlap: 1,
		},
		"p-missing": {}, // no edge facts at all
	}

	res, err := Enrich(ctx, bun.NewDB(nil, pgdialect.New()), "c1", candidates, "rubric-v1", Options{Querier: q, Resolver: fixtureResolver})
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if res.Fallback {
		t.Error("Fallback = true on partial data, want false (one zero row is not a dropped set)")
	}
	if len(res.Features) != 2 {
		t.Fatalf("Features has %d rows, want 2 (candidate kept)", len(res.Features))
	}
	byID := map[string]RelationFeatures{}
	for _, f := range res.Features {
		byID[f.ProviderID] = f
	}
	missing, ok := byID["p-missing"]
	if !ok {
		t.Fatal("p-missing row absent — candidates must be kept")
	}
	if missing.RelationScore != 0 || missing.HasSignal {
		t.Errorf("p-missing row %+v: want zero score, no signal", missing)
	}
	signal, ok := byID["p-signal"]
	if !ok {
		t.Fatal("p-signal row absent")
	}
	if !signal.HasSignal || signal.RelationScore <= 0 {
		t.Errorf("p-signal row %+v: want positive scored signal", signal)
	}
	if signal.PriorBookings != 3 || signal.AvgRating != 4.5 || signal.LastSession != "2026-09-30" {
		t.Errorf("p-signal facts not passed through: %+v", signal)
	}
	if len(signal.PreferenceMatches) != 1 || signal.OrgOverlap != 1 {
		t.Errorf("p-signal match facts not passed through: %+v", signal)
	}
}

// TestNoHistoryScoresNeutral proves a healthy traversal over an empty
// graph yields neutral rows for every candidate with no flag.
func TestNoHistoryScoresNeutral(t *testing.T) {
	ctx := ctxWithTenant(fixtureTenantUUID)
	candidates := []Candidate{{ProviderID: "p-new-1"}, {ProviderID: "p-new-2"}}
	q := &rowQuerier{}
	q.rows = map[string]fakeRow{}

	res, err := Enrich(ctx, bun.NewDB(nil, pgdialect.New()), "c-new", candidates, "rubric-v1", Options{Querier: q, Resolver: fixtureResolver})
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if res.Fallback || len(res.Degraded) != 0 {
		t.Errorf("Fallback=%v Degraded=%q on empty history, want false/empty", res.Fallback, res.Degraded)
	}
	for _, f := range res.Features {
		if f.RelationScore != 0 || f.HasSignal {
			t.Errorf("cold-start row %+v: want neutral zero, no signal", f)
		}
	}
}

// TestFlaggedCandidateKeepsRowWithoutAffinity pins the safety-check
// reading of the flag helper: a flagged candidate keeps its row but
// receives no affinity boost.
func TestFlaggedCandidateKeepsRowWithoutAffinity(t *testing.T) {
	ctx := ctxWithTenant(fixtureTenantUUID)
	candidates := []Candidate{{ProviderID: "p-flagged"}}
	q := &rowQuerier{}
	q.rows = map[string]fakeRow{
		"p-flagged": {prior: 4, stats: &graph.SessionStats{LastSession: "2026-09-01", AvgRating: 5}, flags: 2},
	}

	res, err := Enrich(ctx, bun.NewDB(nil, pgdialect.New()), "c1", candidates, "rubric-v1", Options{Querier: q, Resolver: fixtureResolver})
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if res.Fallback {
		t.Error("Fallback = true for a flagged row, want false (flags are signal, not outage)")
	}
	if len(res.Features) != 1 {
		t.Fatalf("Features has %d rows, want 1 (kept)", len(res.Features))
	}
	f := res.Features[0]
	if !f.Flagged || f.FlagCount != 2 {
		t.Errorf("flag facts not passed through: %+v", f)
	}
	if f.RelationScore != 0 || f.HasSignal {
		t.Errorf("flagged row %+v carries affinity, want none", f)
	}
}

// TestScoreRelationWeights pins the v1 composition corners.
func TestScoreRelationWeights(t *testing.T) {
	if s, sig := scoreRelation(0, 0, 0, 0, false); s != 0 || sig {
		t.Errorf("empty = (%v,%v), want (0,false)", s, sig)
	}
	if s, sig := scoreRelation(9, 9, 9, 5, false); s != 1 || !sig {
		t.Errorf("saturated = (%v,%v), want (1,true)", s, sig)
	}
	if s, sig := scoreRelation(5, 5, 5, 5, true); s != 0 || sig {
		t.Errorf("flagged = (%v,%v), want (0,false)", s, sig)
	}
	if s, sig := scoreRelation(0, 0, 0, 4, false); !sig || s <= 0 || s > 1 {
		t.Errorf("rating-only = (%v,%v), want (0,1] with signal", s, sig)
	}
}

// TestDegradedBeyondThreshold pins the PROPOSED bound predicate without
// claiming sign-off: the value is verify until product confirms.
func TestDegradedBeyondThreshold(t *testing.T) {
	if DegradedThresholdS != 180 {
		t.Errorf("DegradedThresholdS = %d, want the proposed 180 (verify, product-confirm outstanding)", DegradedThresholdS)
	}
	if DegradedBeyondThreshold(179 * time.Second) {
		t.Error("179s reports beyond the bound, want false (subtle notice below)")
	}
	if !DegradedBeyondThreshold(180 * time.Second) {
		t.Error("180s reports within the bound, want true (banner plus alert beyond)")
	}
}
