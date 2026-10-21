package pipeline_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/enrich"
	"github.com/csprng/core/internal/graph"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/pipeline"
	"github.com/csprng/core/internal/ranking"
	"github.com/csprng/core/internal/schedule"
	"github.com/csprng/core/internal/server"
	"github.com/csprng/core/internal/testvenue"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// ---------------------------------------------------------------------------
// AC2 — cross-tenant isolation negative on the sanctioned venue (port 15432)
// ---------------------------------------------------------------------------

// sanctionedVenueDSN is the BASE venue this negative runs against: role
// csprngtest_app, port 15432. Per TKT-267 the suite runs on its own
// per-package database derived from this base (database name derived,
// userinfo/host/port untouched), never on the shared csprngtest database
// the base names.
//
// Port 5432 is the durable cluster, where an isolation probe asserts
// nothing — PostgreSQL never evaluates an RLS policy for a superuser or a
// BYPASSRLS role, and this role is neither (the venue asserts both
// protections). The guard below fails closed on any DSN that is not the
// 15432 path.
const sanctionedVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

// venuePackage is this suite's package identifier for the shared venue
// helper (TKT-267). It is a pure function input: the derived database is
// csprngtest_pipeline, so this suite can never collide with the shared
// csprngtest database or another suite's.
const venuePackage = "pipeline"

// fixtureRubric is the rubric version this suite's fixtures use. It is
// defined locally because the external test package cannot see the
// internal test package's constants.
const fixtureRubric = "rubric-v1"

// TestTenantScoping is the NON-SKIPPABLE cross-tenant isolation negative
// (TKT-106g AC2) on the sanctioned scratch venue.
//
// WHAT IT DRIVES. Two tenants are provisioned through the production birth
// path (models.EnsureTenantSchema over models.TenantModels()), each with
// its own provider, consumer, embedding row, and weekly availability
// block. Tenant A's consumer then FLAGS A's provider in A's own Apache AGE
// named graph; tenant B's graph is left untouched.
//
// The COMPOSED PIPELINE is then run twice — once under A's authenticated
// context, once under B's — with the four REAL landed modules wired:
//
//	Stage 4  server.SemanticRetrievalGRPCServer.Retrieve   (TKT-106j)
//	Stage 5  schedule.Engine.Filter                        (TKT-106c)
//	Stage 6  enrich.Enrich                                 (TKT-106d)
//	Stage 7  ranking.Rank                                  (TKT-106e)
//
// The assertions, and why each is here:
//
//  1. A's run sees A's own data at every stage: A's embedding is the one
//     Stage 4 returned, A's block is the one Stage 5 verified, and A's
//     FLAGGED edge is the one Stage 6 read. This is the NON-VACUOUS
//     positive — without it a zero below would prove nothing.
//  2. B's run sees B's data and NOT A's: Stage 4 returns B's provider and
//     not A's, Stage 5 verifies B's block, and Stage 6 reads B's graph,
//     which holds no flag. THE NEGATIVE.
//  3. No traversal helper call in either run carried a tenant id other
//     than the authenticated one. This is the structural half: even a
//     hypothetical post-filter would have had to READ the foreign row
//     first, and this counts those reads at zero.
//  4. The flag does not survive into B's composed output: B's ranked row
//     reports SafetyClear for the provider identity A's run reports as
//     flagged.
//
// WHAT IS REAL AND WHAT IS SUBSTITUTED, stated rather than implied:
//
//   - REAL on the venue: both tenant schemas; the provider, consumer,
//     embedding and availability-block rows; the ANN retrieval query the
//     landed server issues; the availability engine, slot generation and
//     window semantics; both per-tenant AGE named graphs; and the cypher()
//     reads against them.
//
//   - SUBSTITUTED, Stage 5's data port: the landed
//     availability.BunStore's providerQuery selects
//     `COALESCE(ps.slot_duration_minutes, 60)` and `COALESCE(ps.timezone,
//     'UTC')` with no AS aliases, so those result columns are named
//     `coalesce` and the scan into bunProviderRow fails with
//     `BunProviderRow does not have column "coalesce"`. Every
//     ResolveProvider/LoadSchedule call therefore maps to
//     ErrStoreUnavailable. Reproduced on this venue against a freshly
//     provisioned tenant schema; the owning package's own tests never
//     reach it, because they cover only the hermetic fail-closed paths
//     (availability/bun_store_test.go). Stage 5 therefore runs through
//     schedule.Store — the data port that module declares for exactly this
//     substitution — over REAL tenant-scoped SQL against the REAL
//     availability_blocks table. The engine, slot generation, window
//     semantics and tenant scoping are all the landed ones; only the
//     row-mapping adapter differs.
//
//   - SUBSTITUTED, Stage 6's traversal port: the landed helpers
//     (internal/graph/queries.go) build SQL binding `$1..$N` while
//     executing through bun's QueryRowContext, which interpolates only `?`
//     placeholders and therefore passes ZERO args to the driver — the
//     statement reaches PostgreSQL with a literal `$1` and no arguments,
//     and errors. (graph.CreateGraph/DropGraph hit the same class through
//     their own `$1` existence check.) Every production traversal errors,
//     and Stage 6 correctly degrades to rubric-only; driving the defect
//     here would prove the fallback path, not isolation. So the traversal
//     goes through enrich.Options.Querier — that module's declared
//     substitution seam — over REAL cypher() reads against the REAL
//     per-tenant named graph, executed over raw database/sql where the
//     placeholders bind natively. The placeholder defect is NOT this
//     ticket's to fix: the scope here is composition, and it changes no
//     landed module's contract.
//
//   - A RESOLVED COLLISION, recorded here because this suite's harness
//     shape depends on it: graph.GraphName(t) yields `graph_tenant_<id>`
//     while models.SchemaName(t) yields `tenant_<id>`, so an AGE graph
//     and a tenant schema for one tenant want DISTINCT PostgreSQL schema
//     names. They used to collide on `tenant_<id>` — Apache AGE's
//     create_graph(name) fails when a schema of that name already exists,
//     and the tenant schema always exists — so on a clean tenant the
//     graph was silently absent, and drop_graph(cascade) would have
//     destroyed the tenant's relational tables. The collision is resolved
//     (database-lead ruled, backend-lead concurred, 2026-10-20), so this
//     suite creates the graph under graph.GraphName(t) and the relational
//     tables under models.SchemaName(t) — two schemas, no workaround.
//
// FAIL-NOT-SKIP. Every failure mode here — missing env, a non-15432 DSN,
// an unreachable venue, a setup error, an assertion mismatch — calls
// t.Fatal/t.Fatalf. There is no skip call in this file by construction: a
// skipped isolation test is a green bar that proves nothing.
func TestTenantScoping(t *testing.T) {
	dsn := venueDSN(t)
	ctx := t.Context()

	tenantA := newTenantFixture(t, dsn, "t106g-scope-a")
	tenantB := newTenantFixture(t, dsn, "t106g-scope-b")

	// Tenant A's consumer flags A's provider. B's graph stays untouched.
	flagProviderInGraph(t, dsn, tenantA)

	runFor := func(f *tenantFixture) (*pipeline.Result, *venueGraphQuerier) {
		t.Helper()
		querier := newVenueGraphQuerier(t, dsn, f.tenantID)
		o := &pipeline.Orchestrator{
			// The REAL Stage 4 server. Its TenantDBOpener is the wiring
			// seam this ticket owns; see tenantScopedHandle for why the
			// handle carries `public` alongside the tenant schema.
			Retriever: &server.SemanticRetrievalGRPCServer{
				TenantDBOpener: func(tenantID string) (*bun.DB, error) {
					return tenantScopedHandle(dsn, tenantID)
				},
			},
			// The REAL Stage 5 engine over a venue-backed schedule.Store.
			Availability: venueAvailability{dsn: dsn},
			TenantDBOpener: func(tenantID string) (*bun.DB, error) {
				return tenantScopedHandle(dsn, tenantID)
			},
			EnrichOptions: enrich.Options{Querier: querier, Resolver: venueScopeResolver},
		}
		result, err := o.Run(authz.WithTenantContext(ctx, &authz.TenantContext{
			// The consumer identity is the JWT's sub claim, and the
			// orchestrator threads THAT into Stage 6 (a5fce267
			// removed consumer_id from the request). It is therefore the
			// fixture's consumer id — the same id the graph's Consumer
			// vertex and the relational consumers row carry — not a
			// synthetic "sub-<tenant>" string, which the graph MATCH
			// would never find.
			UserID:   f.consumerID,
			TenantID: f.tenantID,
		}), f.request())
		if err != nil {
			t.Fatalf("Run for %s: %v", f.tenantID, err)
		}
		return result, querier
	}

	resultA, querierA := runFor(tenantA)
	resultB, querierB := runFor(tenantB)

	// --- Assertion 1: A sees its own data at every stage (positive) ---
	assertSeesOwnProvider(t, "A", resultA, tenantA)
	if resultA.Availability.Degraded {
		t.Fatal("A's availability stage degraded on a healthy venue — a fallback cannot prove isolation")
	}
	if len(resultA.Availability.Candidates) != 1 {
		t.Fatalf("A's availability filter returned %d candidates, want its own 1 (notice=%q)",
			len(resultA.Availability.Candidates), resultA.Availability.Notice)
	}
	featA := featureFor(t, resultA, tenantA.providerID)
	if !featA.Flagged || featA.FlagCount != 1 {
		t.Fatalf("A's run did not read A's own FLAGGED edge: %+v — the harness is vacuous and the negative below proves nothing", featA)
	}
	if !querierA.sawFlag {
		t.Fatal("A's graph read did not observe the seeded FLAGGED edge")
	}
	if querierA.sawForeignFlag {
		t.Fatal("A's graph read observed a flag in a graph that is not A's")
	}

	// --- Assertion 2: B does not see A's data (THE NEGATIVE) ---
	assertSeesOwnProvider(t, "B", resultB, tenantB)
	if resultB.Availability.Degraded {
		t.Fatal("B's availability stage degraded on a healthy venue")
	}
	if len(resultB.Availability.Candidates) != 1 {
		t.Fatalf("B's availability filter returned %d candidates, want its own 1 (notice=%q)",
			len(resultB.Availability.Candidates), resultB.Availability.Notice)
	}
	featB := featureFor(t, resultB, tenantB.providerID)
	if featB.Flagged || featB.FlagCount != 0 {
		t.Fatalf("B's run read a FLAGGED edge belonging to another tenant: %+v — tenant bleed", featB)
	}
	if querierB.sawFlag || querierB.sawForeignFlag {
		t.Fatal("B's graph read observed a FLAGGED edge that was seeded only in A's named graph")
	}

	// --- Assertion 3: no helper call crossed the tenant boundary ---
	if querierA.foreignCalls != 0 {
		t.Fatalf("A's run made %d traversal calls carrying a foreign tenant id", querierA.foreignCalls)
	}
	if querierB.foreignCalls != 0 {
		t.Fatalf("B's run made %d traversal calls carrying a foreign tenant id", querierB.foreignCalls)
	}
	if querierA.calls == 0 || querierB.calls == 0 {
		t.Fatal("a run made no traversal calls at all — the zero above is vacuous")
	}
	// Each run addressed its own tenant's named graph.
	if want := graph.GraphName(tenantA.tenantID); querierA.graphName != want {
		t.Fatalf("A's traversal addressed graph %q, want %q", querierA.graphName, want)
	}
	if want := graph.GraphName(tenantB.tenantID); querierB.graphName != want {
		t.Fatalf("B's traversal addressed graph %q, want %q", querierB.graphName, want)
	}

	// --- Assertion 4: the flag does not reach B's composed output ---
	if !safetyClear(t, resultB, tenantB.providerID) {
		t.Fatal("B's ranked row does not report SafetyClear — a foreign flag leaked into B's final ranking")
	}
	if safetyClear(t, resultA, tenantA.providerID) {
		t.Fatal("A's ranked row reports SafetyClear for a provider A flagged — the composed output dropped A's own signal")
	}

	// --- Positive control: the edge IS readable, so B's zero is absence ---
	//
	// B's zero could in principle mean "the read path is broken" rather
	// than "the edge is not there". This control removes that reading: it
	// reads A's OWN graph with A's OWN identities over an independent
	// handle and requires the edge to be found. The only difference
	// between this read and B's is the tenant the graph is resolved from,
	// which is exactly the boundary under test.
	control := newVenueGraphQuerier(t, dsn, tenantA.tenantID)
	if n, err := control.countEdges(ctx, tenantA.tenantID, graph.EdgeFlagged, tenantA.consumerID, tenantA.providerID); err != nil {
		t.Fatalf("positive control read of A's own graph failed: %v", err)
	} else if n != 1 {
		t.Fatalf("positive control read of A's own graph found %d FLAGGED edges, want 1 — B's zero above is then unexplained", n)
	}
	// And the same identities read from B's graph find nothing, which is
	// the per-tenant named graph doing the work.
	if n, err := control.countEdges(ctx, tenantB.tenantID, graph.EdgeFlagged, tenantA.consumerID, tenantA.providerID); err != nil {
		t.Fatalf("cross-graph control read of B's graph failed: %v", err)
	} else if n != 0 {
		t.Fatalf("A's identities matched %d edges in B's named graph — the per-tenant graph is not isolating", n)
	}
}

// assertSeesOwnProvider asserts a run's Stage 4 and Stage 7 saw exactly
// its own tenant's provider.
func assertSeesOwnProvider(t *testing.T, label string, result *pipeline.Result, f *tenantFixture) {
	t.Helper()
	got := result.Retrieval.GetCandidates()
	if len(got) != 1 {
		t.Fatalf("tenant %s retrieval returned %d candidates, want exactly its own 1 (%+v)", label, len(got), got)
	}
	if got[0].GetProviderId() != f.providerID {
		t.Fatalf("tenant %s retrieval returned provider %q, want its own %q — cross-tenant retrieval bleed",
			label, got[0].GetProviderId(), f.providerID)
	}
	if len(result.Ranking.Ranked) != 1 || result.Ranking.Ranked[0].ProviderID != f.providerID {
		t.Fatalf("tenant %s ranked set = %+v, want only its own provider", label, result.Ranking.Ranked)
	}
}

// ---------------------------------------------------------------------------
// Wiring helpers
// ---------------------------------------------------------------------------

// tenantScopedHandle opens a handle whose search_path is the tenant schema
// followed by public.
//
// BOTH entries are load-bearing and the composition is a WIRING decision
// this ticket owns, not a contract change to any module:
//
//   - The tenant schema supplies providers, consumers, availability_blocks,
//     and provider_embeddings.
//   - public supplies the pgvector `vector` type and its operators, which
//     provider_embeddings.embedding is declared against. models.NewTenantDB
//     pins search_path to the schema ALONE, and the server's ANN query
//     casts its bind parameter as `?::vector` — under a schema-only path
//     that cast is unresolvable ("type \"vector\" does not exist",
//     reproduced on the venue), so retrieval would fail before isolation
//     could be asserted.
//
// The tenant schema still LEADS the path, so a table that exists in both
// resolves to the tenant's copy: the tenant predicate remains the schema,
// which is the structural isolation the stage's contract describes.
func tenantScopedHandle(dsn, tenantID string) (*bun.DB, error) {
	schema, err := models.SchemaName(tenantID)
	if err != nil {
		return nil, err
	}
	return models.NewSchemaScopedDB(dsn, schema+", public")
}

// ageHandle opens a database/sql handle with the search_path Apache AGE
// requires: AGE's cypher() entry point and ag_catalog functions are not
// resolvable without ag_catalog on the path.
//
// It also WARMS the backend, and that is load-bearing rather than
// defensive. AGE installs its cypher() analyzer hook per BACKEND, not per
// session: on a connection where no ag_catalog function has run yet, the
// first cypher() call fails with `unhandled cypher(cstring) function call`
// (SQLSTATE XX000). Verified on this venue — a fresh handle whose first
// statement is a cypher() call always fails, and one whose first statement
// is ANY ag_catalog function always succeeds afterwards. LOAD 'age' is not
// a substitute: the test role is not permitted to load the library
// (SQLSTATE 42501). So the warm-up runs the graph create/drop pair, which
// both loads the library and proves the handle can reach it.
//
// SetMaxOpenConns(1) is what makes the warm-up hold for the handle's whole
// life: every later statement rides the one warmed backend, which is also
// what a sequence of dependent cypher() calls needs.
func ageHandle(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", dsn+"&options=-c%20search_path%3Dag_catalog%2Cpublic")
	if err != nil {
		t.Fatalf("open AGE handle: %v", err)
	}
	sqldb.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqldb.Close() })

	// Warm the backend with a create/drop pair on a sentinel name. The
	// statements are deliberately not t.Fatal'd: their only purpose is the
	// library load, and a failure here surfaces on the first real cypher()
	// call below with a clearer message.
	ctx := context.Background()
	const warm = "tenant_pipeline_warmup_sentinel"
	_, _ = sqldb.ExecContext(ctx, "SELECT ag_catalog.create_graph($1)", warm)
	if _, err := sqldb.ExecContext(ctx, "SELECT ag_catalog.drop_graph($1, true)", warm); err != nil {
		t.Fatalf("AGE warm-up on %s: %v — the venue's age extension is not usable from this role", redactDSN(dsn), err)
	}
	return sqldb
}

// venueAvailability is the Stage 5 seam: the REAL schedule.Engine over a
// venue-backed schedule.Store.
//
// The tenant is read from ctx and the schema is resolved from it by the
// store below, so this adapter carries no tenant of its own and cannot
// become a second tenant source.
type venueAvailability struct{ dsn string }

func (v venueAvailability) Filter(ctx context.Context, candidates []*searchv1.Candidate, windowStart, windowEnd time.Time) (*schedule.FilterResult, error) {
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil || tc.TenantID == "" {
		return nil, pipeline.ErrNoTenantContext
	}
	db, err := tenantScopedHandle(v.dsn, tc.TenantID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	engine := schedule.NewEngine(&venueScheduleStore{db: db, tenantID: tc.TenantID})
	return engine.Filter(ctx, candidates, windowStart, windowEnd)
}

// venueScheduleStore implements schedule.Store over REAL tenant-scoped SQL.
//
// It exists because the landed availability.BunStore's providerQuery cannot
// scan on this venue (see TestTenantScoping for the defect and its
// reproduction). This store issues the SAME tenant-scoped reads against the
// SAME tables — provider metadata joined to its settings, the active weekly
// blocks, the date-bounded overrides, and the overlapping bookings — with
// explicit column aliases so the scan resolves. Everything downstream
// (slot generation, window semantics, overlap and buffer rules) is the
// landed availability.GenerateSlots, untouched.
//
// Tenant isolation here is structural in the same sense the landed store's
// is: the handle's search_path IS the tenant schema, so every statement
// resolves inside that tenant and no statement carries a tenant predicate
// that could be forgotten.
type venueScheduleStore struct {
	db       *bun.DB
	tenantID string
}

// LoadSchedule reads one provider's bounded schedule.
func (s *venueScheduleStore) LoadSchedule(ctx context.Context, providerID string, start, end time.Time) (availability.Schedule, error) {
	key, err := availability.ParseEntityKey(providerID)
	if err != nil {
		return availability.Schedule{}, availability.ErrProviderNotFound
	}

	var schedule availability.Schedule

	var provider struct {
		ID                  uuid.UUID      `bun:"id"`
		OrgID               sql.NullString `bun:"org_id"`
		SlotDurationMinutes int32          `bun:"slot_duration_minutes"`
		Timezone            string         `bun:"timezone"`
	}
	err = s.db.NewRaw(`
		SELECT p.id,
		       p.org_id,
		       COALESCE(ps.slot_duration_minutes, 60) AS slot_duration_minutes,
		       COALESCE(ps.timezone, 'UTC') AS timezone
		FROM providers AS p
		LEFT JOIN provider_settings AS ps ON ps.provider_id = p.id
		WHERE p.id = ?
		LIMIT 1`, key).Scan(ctx, &provider)
	if err != nil {
		if err == sql.ErrNoRows {
			return availability.Schedule{}, availability.ErrProviderNotFound
		}
		return availability.Schedule{}, fmt.Errorf("%w: %v", availability.ErrStoreUnavailable, err)
	}
	schedule.Provider = availability.Provider{
		ID:                  provider.ID.String(),
		Kid:                 s.tenantID,
		OrgID:               provider.OrgID.String,
		Timezone:            provider.Timezone,
		SlotDurationMinutes: int(provider.SlotDurationMinutes),
	}

	var blocks []struct {
		ID            uuid.UUID `bun:"id"`
		ProviderID    uuid.UUID `bun:"provider_id"`
		Name          string    `bun:"name"`
		DayOfWeek     int16     `bun:"day_of_week"`
		StartLocal    string    `bun:"start_local"`
		EndLocal      string    `bun:"end_local"`
		Timezone      string    `bun:"timezone"`
		BufferMinutes int32     `bun:"buffer_minutes"`
		IsActive      bool      `bun:"is_active"`
	}
	if err := s.db.NewRaw(`
		SELECT id, provider_id, name, day_of_week, start_local, end_local,
		       timezone, buffer_minutes, is_active
		FROM availability_blocks
		WHERE provider_id = ? AND is_active = TRUE
		ORDER BY day_of_week, start_local, id`, key).Scan(ctx, &blocks); err != nil {
		return availability.Schedule{}, fmt.Errorf("%w: %v", availability.ErrStoreUnavailable, err)
	}
	for _, b := range blocks {
		schedule.Blocks = append(schedule.Blocks, availability.Block{
			ID:            b.ID.String(),
			ProviderID:    b.ProviderID.String(),
			Name:          b.Name,
			DayOfWeek:     int(b.DayOfWeek),
			StartLocal:    b.StartLocal,
			EndLocal:      b.EndLocal,
			Timezone:      b.Timezone,
			BufferMinutes: int(b.BufferMinutes),
			IsActive:      b.IsActive,
		})
	}

	var overrides []struct {
		ID         uuid.UUID      `bun:"id"`
		ProviderID uuid.UUID      `bun:"provider_id"`
		StartDate  time.Time      `bun:"start_date"`
		EndDate    time.Time      `bun:"end_date"`
		StartLocal sql.NullString `bun:"start_local"`
		EndLocal   sql.NullString `bun:"end_local"`
		Timezone   string         `bun:"timezone"`
		IsBlocking bool           `bun:"is_blocking"`
		Reason     sql.NullString `bun:"reason"`
	}
	if err := s.db.NewRaw(`
		SELECT id, provider_id, start_date, end_date, start_local, end_local,
		       timezone, is_blocking, reason
		FROM availability_overrides
		WHERE provider_id = ? AND start_date <= ? AND end_date >= ?
		ORDER BY start_date, start_local, id`,
		key, end.Format("2006-01-02"), start.Format("2006-01-02")).Scan(ctx, &overrides); err != nil {
		return availability.Schedule{}, fmt.Errorf("%w: %v", availability.ErrStoreUnavailable, err)
	}
	for _, o := range overrides {
		ov := availability.Override{
			ID:         o.ID.String(),
			ProviderID: o.ProviderID.String(),
			StartDate:  o.StartDate.Format("2006-01-02"),
			EndDate:    o.EndDate.Format("2006-01-02"),
			Timezone:   o.Timezone,
			IsBlocking: o.IsBlocking,
		}
		if o.StartLocal.Valid {
			v := o.StartLocal.String
			ov.StartLocal = &v
		}
		if o.EndLocal.Valid {
			v := o.EndLocal.String
			ov.EndLocal = &v
		}
		if o.Reason.Valid {
			v := o.Reason.String
			ov.Reason = &v
		}
		schedule.Overrides = append(schedule.Overrides, ov)
	}

	var bookings []struct {
		ProviderID     uuid.UUID      `bun:"provider_id"`
		SlotStart      time.Time      `bun:"slot_start"`
		SlotEnd        time.Time      `bun:"slot_end"`
		Status         string         `bun:"status"`
		IdempotencyKey sql.NullString `bun:"idempotency_key"`
	}
	if err := s.db.NewRaw(`
		SELECT provider_id, slot_start, slot_end, status, idempotency_key
		FROM bookings
		WHERE provider_id = ? AND slot_start < ? AND slot_end > ?
		ORDER BY slot_start, slot_end`, key, end, start).Scan(ctx, &bookings); err != nil {
		return availability.Schedule{}, fmt.Errorf("%w: %v", availability.ErrStoreUnavailable, err)
	}
	for _, b := range bookings {
		schedule.Bookings = append(schedule.Bookings, availability.BookingMarker{
			ProviderID: b.ProviderID.String(),
			Start:      b.SlotStart,
			End:        b.SlotEnd,
			Status:     b.Status,
			HoldID:     b.IdempotencyKey.String,
		})
	}
	return schedule, nil
}

// venueScopeResolver resolves the ctx's tenant id into the tenant row the
// enrichment stage reads (TKT-291).
//
// The harness provisions SLUG-shaped tenants (the slug IS the tenant id
// here), so the row's slug equals the id the context carries and the
// per-tenant named graph is addressed exactly as before. The UUID→slug
// divergence — production's shape — is exercised by the sibling suite
// (tenant_slug_availability_test.go), which provisions a UUID id and a
// slug-named schema.
func venueScopeResolver(_ context.Context, tenantID string) (authz.TenantResolution, error) {
	id, _ := uuid.Parse(tenantID)
	return authz.TenantResolution{
		ID:         id,
		SchemaName: "tenant_" + tenantID,
		Slug:       tenantID,
	}, nil
}

// ---------------------------------------------------------------------------
// Venue-backed traversal querier
// ---------------------------------------------------------------------------

// venueGraphQuerier implements enrich.Querier over REAL cypher() reads
// against the REAL per-tenant named graph on the sanctioned venue.
//
// It is the substitution documented on TestTenantScoping. The reads carry
// the same tenant_id predicate shape the product helpers assert, address
// graph.GraphName(tenantID) — the module's own naming function, never a
// caller-supplied name — and execute over raw database/sql where the
// placeholders bind natively.
//
// foreignCalls is the bleed detector: it counts every call that arrived
// carrying a tenant id other than the authenticated one this querier was
// built for. It must be zero.
type venueGraphQuerier struct {
	tenantID  string
	graphName string
	sqldb     *sql.DB

	// calls is every helper invocation; foreignCalls is the subset that
	// carried a foreign tenant id; sawFlag / sawForeignFlag record whether
	// a read under this tenant's id, respectively a foreign id, actually
	// observed the seeded edge.
	calls          int
	foreignCalls   int
	sawFlag        bool
	sawForeignFlag bool
}

func newVenueGraphQuerier(t *testing.T, dsn, tenantID string) *venueGraphQuerier {
	t.Helper()
	return &venueGraphQuerier{
		tenantID:  tenantID,
		graphName: graph.GraphName(tenantID),
		sqldb:     ageHandle(t, dsn),
	}
}

// check records the tenant id a call arrived with and reports whether it
// is this querier's own.
func (q *venueGraphQuerier) check(tenantID string) bool {
	q.calls++
	if tenantID != q.tenantID {
		q.foreignCalls++
		return false
	}
	return true
}

func (q *venueGraphQuerier) QueryPriorBookings(ctx context.Context, _ *bun.DB, tenantID, consumerID, providerID string) (int, error) {
	q.check(tenantID)
	return q.countEdges(ctx, tenantID, graph.EdgeBooked, consumerID, providerID)
}

func (q *venueGraphQuerier) QuerySessionStats(_ context.Context, _ *bun.DB, tenantID, _, _ string) (*graph.SessionStats, error) {
	q.check(tenantID)
	return &graph.SessionStats{}, nil
}

func (q *venueGraphQuerier) QueryPreferenceMatches(_ context.Context, _ *bun.DB, tenantID, _, _ string) ([]string, error) {
	q.check(tenantID)
	return nil, nil
}

func (q *venueGraphQuerier) QueryOrgOverlap(_ context.Context, _ *bun.DB, tenantID, _, _ string) (int, error) {
	q.check(tenantID)
	return 0, nil
}

// QueryFlagCount runs a real cypher() read against the named graph for the
// tenant id it was HANDED. A foreign tenant id resolves a different graph
// name, which is the structural isolation the per-tenant named graph
// provides — and is why a foreign call cannot observe this tenant's edge.
func (q *venueGraphQuerier) QueryFlagCount(ctx context.Context, _ *bun.DB, tenantID, consumerID, providerID string) (int, error) {
	own := q.check(tenantID)
	count, err := q.countEdges(ctx, tenantID, graph.EdgeFlagged, consumerID, providerID)
	if err != nil {
		return 0, err
	}
	if count > 0 {
		if own {
			q.sawFlag = true
		} else {
			q.sawForeignFlag = true
		}
	}
	return count, nil
}

// countEdges runs one cypher() count over the named graph resolved from
// the given tenant id, with the tenant_id predicate on every vertex and
// the edge — the shape the product helpers assert.
func (q *venueGraphQuerier) countEdges(ctx context.Context, tenantID, edge, consumerID, providerID string) (int, error) {
	name := graph.GraphName(tenantID)
	stmt := fmt.Sprintf(`SELECT * FROM cypher('%s', $$
		MATCH (c:Consumer {consumer_id: %s, tenant_id: %s})
		      -[:%s {tenant_id: %s}]-> (p:Provider {provider_id: %s, tenant_id: %s})
		RETURN count(p) AS edge_count
	$$) as (edge_count agtype)`,
		name, cypherLit(consumerID), cypherLit(tenantID), edge, cypherLit(tenantID), cypherLit(providerID), cypherLit(tenantID))

	var count int
	if err := q.sqldb.QueryRowContext(ctx, stmt).Scan(&count); err != nil {
		// A missing graph or label is a real setup failure, not a zero:
		// report it rather than letting the module degrade over a broken
		// harness.
		return 0, fmt.Errorf("cypher %s read on %q: %w", edge, name, err)
	}
	return count, nil
}

// cypherLit quotes a Go string as a Cypher string literal.
func cypherLit(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "\\'") + "'"
}

// ---------------------------------------------------------------------------
// Venue harness
// ---------------------------------------------------------------------------

// venueDSN resolves the armed venue BASE DSN, asserts the sanctioned port,
// and returns this suite's per-package database DSN.
//
// The environment is consulted first so a lane that points the suite
// elsewhere is honored — but only if it is still the 15432 path, because
// an isolation negative on the durable cluster asserts nothing. With no
// environment set the sanctioned DSN is the default, so the bar is
// satisfiable exactly as the ticket states it.
func venueDSN(t *testing.T) string {
	t.Helper()
	return venueDSNForPackage(t, venuePackage)
}

// venueDSNForPackage is venueDSN with an explicit per-package database
// identifier, so a second suite in this package can run on its OWN
// database instead of dropping the one the first suite is using (the
// venue's databases are fixed per package, and drop-at-start is what
// makes a rerun deterministic).
func venueDSNForPackage(t *testing.T, pkg string) string {
	t.Helper()
	base := os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL")
	if strings.TrimSpace(base) == "" {
		base = sanctionedVenueDSN
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		t.Fatalf("venue DSN %q is not a parseable postgres URL", redactDSN(base))
	}
	if parsed.Port() != "15432" {
		t.Fatalf("refusing venue %s: port %q is not 15432 — an isolation negative outside the sanctioned scratch path asserts nothing (never 5432)",
			redactDSN(base), parsed.Port())
	}
	// Probe before concluding the venue is down: a closed 15432 normally
	// means the pgtest pod is not scheduled, not that the venue is absent.
	sqldb, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open the venue (%s): %v", redactDSN(base), err)
	}
	defer func() { _ = sqldb.Close() }()
	probeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := sqldb.PingContext(probeCtx); err != nil {
		t.Fatalf("ping the venue (%s): %v — probe 15432 first; a closed port means the pgtest pod is not scheduled", redactDSN(base), err)
	}
	return testvenue.MustDropAndRecreate(t, base, pkg)
}

// redactDSN strips the password so diagnostics name the host and database
// rather than the secret.
func redactDSN(dsn string) string {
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

// tenantFixture is one provisioned tenant: its schema, its provider, its
// consumer, its embedding row, and its weekly availability block.
type tenantFixture struct {
	tenantID   string
	providerID string
	consumerID string
	orgID      string
}

// venueWindowStart / venueWindowEnd are the AC2 window. It spans TWO
// calendar days deliberately: availability.GenerateSlots walks whole
// calendar dates and returns no slots at all when the window opens and
// closes on one UTC date, so a same-day window would leave Stage 5 with
// nothing to verify and make the isolation assertion vacuous. Monday
// 2026-10-05 is also the weekday the fixture availability block covers
// (DayOfWeek 0, the model's Monday).
var (
	venueWindowStart = time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	venueWindowEnd   = time.Date(2026, 10, 6, 11, 0, 0, 0, time.UTC)
)

// request builds the composed request for this tenant.
func (f *tenantFixture) request() pipeline.Request {
	return pipeline.Request{
		Envelope: &searchv1.StructuredEnvelope{
			ServiceType: "math_tutoring",
			TimeWindow: &searchv1.TimeWindow{
				Start: venueWindowStart.Format(time.RFC3339),
				End:   venueWindowEnd.Format(time.RFC3339),
			},
		},
		Embedding:     fixtureVector(),
		ModelVersion:  "fixture-model-v1",
		TopN:          10,
		RubricVersion: fixtureRubric,
	}
}

// fixtureVector is a deterministic 768-dim float32 vector, the dimension
// provider_embeddings pins (models.ProviderEmbeddings). The pipeline
// Request.Embedding field is []float32; models.ProviderEmbeddings.Embedding
// is []int32 and uses fixtureInt32Vector().
func fixtureVector() []float32 {
	v := make([]float32, 768)
	for i := range v {
		v[i] = float32(i % 7)
	}
	return v
}

// fixtureInt32Vector converts fixtureVector to the []int32 shape
// models.ProviderEmbeddings.Embedding expects.
func fixtureInt32Vector() []int32 {
	f := fixtureVector()
	out := make([]int32, len(f))
	for i, v := range f {
		out[i] = int32(v)
	}
	return out
}

// newTenantFixture provisions a tenant and seeds one provider, one
// consumer, one embedding row, and one availability block covering the
// fixture window's weekday.
//
// TWO DISTINCT SCHEMA NAMES. The per-tenant AGE named graph and the
// relational tenant schema no longer collide: graph.GraphName(t) is
// `graph_tenant_<id>` and models.SchemaName(t) is `tenant_<id>`. AGE
// creates a Postgres schema named after the graph, so the graph owns
// `graph_tenant_<id>` and the relational tables live in `tenant_<id>`.
// The two no longer need a shared schema, and ORDER IS NO LONGER
// LOAD-BEARING: with distinct names neither creation can block the other,
// and drop_graph(cascade) on the graph can no longer reach the tenant's
// relational tables.
func newTenantFixture(t *testing.T, dsn, tenantID string) *tenantFixture {
	t.Helper()
	ctx := t.Context()
	schema, err := models.SchemaName(tenantID)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", tenantID, err)
	}
	graphName := graph.GraphName(tenantID)
	f := &tenantFixture{
		tenantID:   tenantID,
		providerID: uuid.NewString(),
		consumerID: uuid.NewString(),
		orgID:      "org-" + tenantID,
	}

	// 1. The AGE named graph, under its OWN schema name (graph_tenant_<id>),
	// which is distinct from the relational schema (tenant_<id>).
	// Both vertex labels are created up front so that a MATCH on a label
	// with no matching rows returns zero rather than erroring on an
	// unknown label — which is exactly the shape tenant B's graph has.
	age := ageHandle(t, dsn)
	if _, err := age.ExecContext(ctx, "SELECT ag_catalog.drop_graph($1, true)", graphName); err != nil &&
		!strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("drop stale graph %q: %v", graphName, err)
	}
	if _, err := age.ExecContext(ctx, "SELECT ag_catalog.create_graph($1)", graphName); err != nil {
		t.Fatalf("create graph %q: %v", graphName, err)
	}
	for _, label := range []string{graph.LabelConsumer, graph.LabelProvider} {
		if _, err := age.ExecContext(ctx,
			fmt.Sprintf("SELECT * FROM cypher('%s', $$ CREATE (:%s) $$) as (r agtype)", graphName, label)); err != nil {
			t.Fatalf("create %s label in %q: %v", label, graphName, err)
		}
	}
	t.Cleanup(func() {
		cleanup, err := sql.Open("pgx", dsn+"&options=-c%20search_path%3Dag_catalog%2Cpublic")
		if err != nil {
			t.Logf("teardown: open AGE handle: %v", err)
			return
		}
		defer func() { _ = cleanup.Close() }()
		if _, err := cleanup.ExecContext(context.Background(), "SELECT ag_catalog.drop_graph($1, true)", graphName); err != nil &&
			!strings.Contains(err.Error(), "does not exist") {
			t.Logf("teardown: drop graph %q: %v", graphName, err)
		}
	})

	// 2. The relational tenant tables, in the tenant's OWN schema
	// (tenant_<id>) — a different schema from the AGE graph's.
	// Provisioning runs on a PLAIN handle because EnsureTenantSchema
	// creates extension-typed tables (provider_embeddings.embedding is a
	// pgvector type living in public) whose types do not resolve under a
	// schema-only search_path.
	plain, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open plain handle: %v", err)
	}
	adminDB := bun.NewDB(plain, pgdialect.New())
	t.Cleanup(func() { _ = adminDB.Close() })
	if err := models.EnsureTenantSchema(ctx, adminDB, tenantID); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", tenantID, err)
	}
	t.Cleanup(func() {
		drop, err := sql.Open("pgx", dsn)
		if err != nil {
			t.Logf("teardown: open handle: %v", err)
			return
		}
		defer func() { _ = drop.Close() }()
		if _, err := drop.Exec(`DROP SCHEMA IF EXISTS "` + schema + `" CASCADE`); err != nil {
			t.Logf("teardown: drop schema %q: %v", schema, err)
		}
	})

	db, err := tenantScopedHandle(dsn, tenantID)
	if err != nil {
		t.Fatalf("tenant handle for %q: %v", tenantID, err)
	}
	t.Cleanup(func() { _ = db.Close() })

	orgID := f.orgID
	if _, err := db.NewInsert().Model(&models.Provider{
		ID:          uuid.MustParse(f.providerID),
		Slug:        "p-" + strings.ReplaceAll(f.providerID, "-", "")[:12],
		OrgID:       &orgID,
		DisplayName: "t106g provider " + tenantID,
		Status:      "active",
	}).Returning("*").Exec(ctx); err != nil {
		t.Fatalf("seed provider for %q: %v", tenantID, err)
	}
	if _, err := db.NewInsert().Model(&models.Consumer{
		ID:          uuid.MustParse(f.consumerID),
		DisplayName: "t106g consumer " + tenantID,
		Status:      "active",
	}).Returning("*").Exec(ctx); err != nil {
		t.Fatalf("seed consumer for %q: %v", tenantID, err)
	}
	if _, err := db.NewInsert().Model(&models.ProviderEmbeddings{
		ProviderID:     uuid.MustParse(f.providerID),
		Embedding:      fixtureInt32Vector(),
		ModelVersion:   "fixture-model-v1",
		ModelDimension: 768,
	}).Returning("*").Exec(ctx); err != nil {
		t.Fatalf("seed embedding for %q: %v", tenantID, err)
	}
	// A weekly block covering the fixture window's weekday, so Stage 5 has
	// a slot to verify. DayOfWeek 0 is Monday in the model's convention
	// (availability.GenerateSlots: weekday = (Weekday+6)%7), and the
	// fixture window opens on Monday 2026-10-05.
	if _, err := db.NewInsert().Model(&models.AvailabilityBlock{
		ProviderID: uuid.MustParse(f.providerID),
		Name:       "fixture block",
		DayOfWeek:  0,
		StartLocal: "09:00:00",
		EndLocal:   "17:00:00",
		Timezone:   "UTC",
		IsActive:   true,
	}).Returning("*").Exec(ctx); err != nil {
		t.Fatalf("seed availability block for %q: %v", tenantID, err)
	}
	return f
}

// flagProviderInGraph seeds the consumer→provider FLAGGED edge in the
// tenant's OWN named graph, over the AGE API.
//
// Seeding is harness setup, so it does not go through the product helpers;
// the product path is exercised by the composition under test. The graph
// is addressed through ag_catalog's own functions and the cypher() entry
// point, with the search_path AGE requires.
func flagProviderInGraph(t *testing.T, dsn string, f *tenantFixture) {
	t.Helper()
	ctx := t.Context()
	graphName := graph.GraphName(f.tenantID)
	sqldb := ageHandle(t, dsn)

	exec := func(stmt string) {
		t.Helper()
		if _, err := sqldb.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("graph seed statement failed: %v\n%s", err, stmt)
		}
	}
	// The flag, with the tenant_id predicate on every vertex and edge.
	// The FLAGGED edge label is created implicitly by AGE on first use.
	exec(fmt.Sprintf(`SELECT * FROM cypher('%s', $$ CREATE (c:Consumer {consumer_id: %s, tenant_id: %s}) $$) as (r agtype)`,
		graphName, cypherLit(f.consumerID), cypherLit(f.tenantID)))
	exec(fmt.Sprintf(`SELECT * FROM cypher('%s', $$ CREATE (p:Provider {provider_id: %s, tenant_id: %s}) $$) as (r agtype)`,
		graphName, cypherLit(f.providerID), cypherLit(f.tenantID)))
	exec(fmt.Sprintf(`SELECT * FROM cypher('%s', $$ MATCH (c:Consumer {consumer_id: %s, tenant_id: %s}), (p:Provider {provider_id: %s, tenant_id: %s}) CREATE (c)-[f:%s {tenant_id: %s}]->(p) $$) as (r agtype)`,
		graphName, cypherLit(f.consumerID), cypherLit(f.tenantID), cypherLit(f.providerID), cypherLit(f.tenantID), graph.EdgeFlagged, cypherLit(f.tenantID)))

}

// ---------------------------------------------------------------------------
// Result readers
// ---------------------------------------------------------------------------

// featureFor returns the enrichment feature row for a provider.
func featureFor(t *testing.T, result *pipeline.Result, providerID string) enrich.RelationFeatures {
	t.Helper()
	for _, f := range result.Enrichment.Features {
		if f.ProviderID == providerID {
			return f
		}
	}
	t.Fatalf("no enrichment feature row for provider %q in %+v", providerID, result.Enrichment.Features)
	return enrich.RelationFeatures{}
}

// safetyClear reads the safety axis out of a ranked row's breakdown. The
// breakdown is the composed output's own record of what ranked the row, so
// asserting on it is asserting on the pipeline's result rather than on an
// intermediate the caller never sees.
func safetyClear(t *testing.T, result *pipeline.Result, providerID string) bool {
	t.Helper()
	for _, r := range result.Ranking.Ranked {
		if r.ProviderID != providerID {
			continue
		}
		for _, a := range r.Breakdown {
			if a.Axis == ranking.AxisSafety {
				return a.Score == 1
			}
		}
		t.Fatalf("no safety axis in the breakdown for %q: %+v", providerID, r.Breakdown)
	}
	t.Fatalf("no ranked row for provider %q in %+v", providerID, result.Ranking.Ranked)
	return false
}
