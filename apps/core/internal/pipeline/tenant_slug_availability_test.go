package pipeline_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/enrich"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/pipeline"
	"github.com/csprng/core/internal/schedule"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// ---------------------------------------------------------------------------
// TKT-291 — Stage 5 of the composed pipeline, with the REAL availability
// store, under the PRODUCTION tenant-id shape.
// ---------------------------------------------------------------------------
//
// The sibling isolation suite (tenant_scoping_test.go) drives Stage 5
// through a hand-written `venueScheduleStore` and provisions its tenant
// with a SLUG-shaped id. Both facts hid the defect this ticket closes:
// the real store was never driven, and the tenant id had the wrong shape
// — `models.SchemaName(slug-shaped-id)` resolves by accident, so a store
// that derived the schema from the id looked correct.
//
// This suite drives the REAL availability.BunStore, with the authz
// context carrying the tenant's UUID and the tenant's schema named by
// its SLUG.

// slugScopeVenuePackage is this suite's own fixed per-package venue
// database (TKT-267): csprngtest_pipeline_slug_scope. It is DISTINCT
// from the isolation suite's database, so the two suites cannot drop
// each other's state.
const slugScopeVenuePackage = "pipeline_slug_scope"

// slugScopeTenant is one provisioned tenant: the AUTHENTICATED id (a
// UUID), the SLUG the row carries, the schema the slug names, and the
// provider whose schedule rows Stage 5 must read.
type slugScopeTenant struct {
	tenantID   string
	slug       string
	schemaName string
	providerID string
	consumerID string
}

// slugScopeRetriever is the Stage 4 seam: it returns the tenant's own
// provider as the candidate set. Stage 4 is not this ticket's subject;
// the suite needs a candidate for Stage 5 to filter.
type slugScopeRetriever struct{ providerID string }

func (r slugScopeRetriever) Retrieve(_ context.Context, _ *searchv1.RetrieveRequest) (*searchv1.RetrieveResponse, error) {
	return &searchv1.RetrieveResponse{
		Candidates: []*searchv1.Candidate{{ProviderId: r.providerID, Score: 0.9}},
	}, nil
}

// newSlugScopeTenant provisions a tenant whose schema is named by its
// SLUG, and seeds one provider and one weekly availability block.
//
// The tenant id and the slug are DELIBERATELY different: the id is a
// UUID (the authenticated identity), the slug names the resources. A
// fixture where the two coincide is the shape that hid the defect.
func newSlugScopeTenant(t *testing.T, dsn, slug string) *slugScopeTenant {
	t.Helper()
	ctx := t.Context()

	schema, err := models.SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	f := &slugScopeTenant{
		tenantID:   uuid.NewString(),
		slug:       slug,
		schemaName: schema,
		providerID: uuid.NewString(),
		consumerID: uuid.NewString(),
	}

	// The tenant's relational tables, in the SLUG-named schema. The
	// provisioning handle is PLAIN because EnsureTenantSchema creates
	// extension-typed tables (provider_embeddings.embedding is a pgvector
	// type living in public) whose types do not resolve under a
	// schema-only search_path.
	plain, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open plain handle: %v", err)
	}
	adminDB := bun.NewDB(plain, pgdialect.New())
	t.Cleanup(func() { _ = adminDB.Close() })
	if err := models.EnsureTenantSchema(ctx, adminDB, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", slug, err)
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

	seed, err := models.NewSchemaScopedDB(dsn, schema+", public")
	if err != nil {
		t.Fatalf("seed handle for %q: %v", schema, err)
	}
	t.Cleanup(func() { _ = seed.Close() })

	providerID := uuid.MustParse(f.providerID)
	if _, err := seed.NewInsert().Model(&models.Provider{
		ID:          providerID,
		Slug:        "p-" + strings.ReplaceAll(f.providerID, "-", "")[:12],
		DisplayName: "t291 pipeline provider " + slug,
		Status:      "active",
	}).Returning("*").Exec(ctx); err != nil {
		t.Fatalf("seed provider for %q: %v", slug, err)
	}
	// A weekly block covering the fixture window's weekday, so Stage 5
	// has a slot to verify. DayOfWeek 0 is Monday in the model's
	// convention, and the fixture window opens on Monday 2026-10-05.
	if _, err := seed.NewInsert().Model(&models.AvailabilityBlock{
		ProviderID: providerID,
		Name:       "t291 pipeline block",
		DayOfWeek:  0,
		StartLocal: "09:00:00",
		EndLocal:   "17:00:00",
		Timezone:   "UTC",
		IsActive:   true,
	}).Returning("*").Exec(ctx); err != nil {
		t.Fatalf("seed availability block for %q: %v", slug, err)
	}
	return f
}

// scopeResolverFor is the tenant-scope seam in the shape the tenant
// directory's own resolver has: the ROW's own schema name and slug,
// never a name derived from the id.
//
// The return type is the UNNAMED function type on purpose: one such
// value satisfies both consumers' declared seams (availability.
// ScopeResolver and enrich.ScopeResolver share the underlying type), so
// the pipeline threads ONE resolution to both.
func scopeResolverFor(f *slugScopeTenant) func(context.Context, string) (authz.TenantResolution, error) {
	return func(_ context.Context, tenantID string) (authz.TenantResolution, error) {
		if tenantID != f.tenantID {
			return authz.TenantResolution{}, fmt.Errorf("unknown tenant %q", tenantID)
		}
		return authz.TenantResolution{
			ID:         uuid.MustParse(f.tenantID),
			SchemaName: f.schemaName,
			Slug:       f.slug,
		}, nil
	}
}

// TestPipelineResolvesTenantSlugForAvailability is the AC5 live regression
// (TKT-291): the composed pipeline's Stage 5 reports Degraded == false
// for a healthy store when the authz tenant id is the tenant's UUID —
// driving the REAL availability.BunStore.
//
// Before the fix the store derived the schema from the tenant id, read a
// schema that does not exist, failed closed with ErrStoreUnavailable, and
// the engine degraded to "return all candidates, flagged" — a silent
// degradation on every request, with the notice as the only symptom.
func TestPipelineResolvesTenantSlugForAvailability(t *testing.T) {
	dsn := venueDSNForPackage(t, slugScopeVenuePackage)
	f := newSlugScopeTenant(t, dsn, "t291-pipeline-a")

	// The authenticated tenant id is the tenant's UUID — production's
	// shape, and the shape that used to be addressed as a schema name.
	if _, err := uuid.Parse(f.tenantID); err != nil {
		t.Fatalf("the fixture's tenant id %q is not a UUID: %v", f.tenantID, err)
	}

	// The REAL availability store, over the venue. The store sets its own
	// search_path per transaction, so the handle itself is unscoped.
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open handle: %v", err)
	}
	handle := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = handle.Close() })

	resolver := scopeResolverFor(f)
	store := availability.NewBunStore(handle, resolver)
	engine := schedule.NewEngine(store)

	orchestrator := &pipeline.Orchestrator{
		Retriever:    slugScopeRetriever{providerID: f.providerID},
		Availability: engine,
		// Stage 6 reads the tenant row through the same seam. No graph
		// handle is opened here (the opener is nil), so Stage 6 takes its
		// documented "graph absent" fallback — this ticket's subject is
		// Stage 5.
		EnrichOptions: enrich.Options{Resolver: resolver},
	}

	ctx := authz.WithTenantContext(t.Context(), &authz.TenantContext{
		UserID:   f.consumerID,
		TenantID: f.tenantID,
	})
	result, err := orchestrator.Run(ctx, pipeline.Request{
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
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.Availability == nil {
		t.Fatal("the pipeline returned no availability result")
	}
	if result.Availability.Degraded {
		t.Fatalf("Stage 5 degraded on a healthy store (notice=%q) — the tenant's schedule was not read",
			result.Availability.Notice)
	}
	if len(result.Availability.Candidates) != 1 {
		t.Fatalf("Stage 5 kept %d candidates, want the tenant's own 1 (notice=%q)",
			len(result.Availability.Candidates), result.Availability.Notice)
	}
	if got := result.Availability.Candidates[0].GetProviderId(); got != f.providerID {
		t.Fatalf("Stage 5 kept provider %q, want the tenant's own %q", got, f.providerID)
	}
}
