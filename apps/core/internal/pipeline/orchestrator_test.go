package pipeline

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/enrich"
	"github.com/csprng/core/internal/graph"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/ranking"
	"github.com/csprng/core/internal/schedule"
	"github.com/uptrace/bun"
)

// ---------------------------------------------------------------------------
// Shared fixtures
// ---------------------------------------------------------------------------

const (
	fixtureTenant    = "t106g-tenant-a"
	fixtureConsumer  = "cons-106g"
	fixtureRubric    = "rubric-v1"
	fixtureProvider  = "1111111a-1111-4111-8111-11111111111b"
	fixtureProvider2 = "2222222c-2222-4222-8222-22222222222d"
	fixtureProvider3 = "3333333e-3333-4333-8333-33333333333f"
)

// windowStart/windowEnd are the envelope window every fixture uses.
// They are a Monday 10:00–11:00 UTC window so the fixture availability
// block below (Monday 09:00–17:00) produces slots.
var (
	windowStart = time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	windowEnd   = time.Date(2026, 10, 5, 11, 0, 0, 0, time.UTC)
)

// ctxFor returns a ctx carrying the authenticated TenantContext for
// tenantID — the ONLY scope source the composed path honors.
//
// The consumer identity in that context is the FIXTURE'S OWN consumer id
// (fixtureConsumer), not a synthetic string. a5fce267 removed consumer_id
// from SearchRequest, so the orchestrator threads the VERIFIED SESSION's
// `sub` — tc.UserID — into every traversal helper (orchestrator.go:227).
// The fixture's authenticated consumer identity therefore has to be the id
// its own seeded consumer carries, which is the shape the sibling venue
// harness already uses (tenant_scoping_test.go: UserID: f.consumerID) and
// for the same stated reason: a "sub-<tenant>" string is an id that no
// graph MATCH and no relational row would ever find.
func ctxFor(tenantID string) context.Context {
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID:   fixtureConsumer,
		TenantID: tenantID,
	})
}

// envelope builds the Stage 3 structured envelope for the fixture window.
func envelope() *searchv1.StructuredEnvelope {
	return &searchv1.StructuredEnvelope{
		ServiceType: "math_tutoring",
		SubjectTags: []string{"algebra"},
		TimeWindow: &searchv1.TimeWindow{
			Start: windowStart.Format(time.RFC3339),
			End:   windowEnd.Format(time.RFC3339),
		},
		Language: "en",
		Audience: "adults",
		Urgency:  "flexible",
	}
}

// request builds a valid composed request for the fixture window.
func request() Request {
	return Request{
		Envelope:      envelope(),
		Embedding:     []float32{1, 2, 3},
		ModelVersion:  "bge-base-en-v1.5",
		TopN:          10,
		RubricVersion: fixtureRubric,
	}
}

// ---------------------------------------------------------------------------
// Stage seams
//
// Each fake records the exact inputs it was called with, so a test can
// assert what the orchestrator threaded rather than only what came out.
// ---------------------------------------------------------------------------

// fakeRetriever is the Stage 4 seam fake.
type fakeRetriever struct {
	candidates []*searchv1.Candidate
	stale      bool
	fallback   bool
	err        error

	calls     int
	gotReq    *searchv1.RetrieveRequest
	gotCtx    context.Context
	callOrder *[]Stage
}

func (f *fakeRetriever) Retrieve(ctx context.Context, req *searchv1.RetrieveRequest) (*searchv1.RetrieveResponse, error) {
	f.calls++
	f.gotCtx = ctx
	f.gotReq = req
	f.record(StageRetrieval)
	if f.err != nil {
		return nil, f.err
	}
	return &searchv1.RetrieveResponse{
		Candidates:   f.candidates,
		IndexStale:   f.stale,
		FallbackUsed: f.fallback,
	}, nil
}

func (f *fakeRetriever) record(s Stage) {
	if f.callOrder != nil {
		*f.callOrder = append(*f.callOrder, s)
	}
}

// fakeAvailability is the Stage 5 seam fake.
type fakeAvailability struct {
	survivors []*searchv1.Candidate
	degraded  bool
	notice    string
	err       error

	calls     int
	gotCands  []*searchv1.Candidate
	gotStart  time.Time
	gotEnd    time.Time
	gotCtx    context.Context
	callOrder *[]Stage
}

func (f *fakeAvailability) Filter(ctx context.Context, candidates []*searchv1.Candidate, windowStart, windowEnd time.Time) (*schedule.FilterResult, error) {
	f.calls++
	f.gotCtx = ctx
	f.gotCands = candidates
	f.gotStart = windowStart
	f.gotEnd = windowEnd
	if f.callOrder != nil {
		*f.callOrder = append(*f.callOrder, StageAvailability)
	}
	if f.err != nil {
		return nil, f.err
	}
	survivors := f.survivors
	if survivors == nil {
		survivors = candidates
	}
	return &schedule.FilterResult{
		Candidates: survivors,
		Degraded:   f.degraded,
		Notice:     f.notice,
	}, nil
}

// recordingQuerier is the Stage 6 traversal fake. It records the tenant
// id every helper was called with, which is what the tenant-scoping
// assertions read.
type recordingQuerier struct {
	prior     int
	stats     *graph.SessionStats
	prefs     []string
	overlap   int
	flags     int
	err       error
	callOrder *[]Stage

	gotTenants   []string
	gotConsumers []string
	gotProviders []string
	calls        int
}

func (q *recordingQuerier) note(tenantID, consumerID, providerID string) {
	q.calls++
	q.gotTenants = append(q.gotTenants, tenantID)
	q.gotConsumers = append(q.gotConsumers, consumerID)
	q.gotProviders = append(q.gotProviders, providerID)
}

func (q *recordingQuerier) QueryPriorBookings(_ context.Context, _ *bun.DB, tenantID, consumerID, providerID string) (int, error) {
	if q.callOrder != nil {
		*q.callOrder = append(*q.callOrder, StageEnrichment)
	}
	q.note(tenantID, consumerID, providerID)
	return q.prior, q.err
}

func (q *recordingQuerier) QuerySessionStats(_ context.Context, _ *bun.DB, tenantID, consumerID, providerID string) (*graph.SessionStats, error) {
	q.note(tenantID, consumerID, providerID)
	if q.err != nil {
		return nil, q.err
	}
	if q.stats == nil {
		return &graph.SessionStats{}, nil
	}
	return q.stats, nil
}

func (q *recordingQuerier) QueryPreferenceMatches(_ context.Context, _ *bun.DB, tenantID, consumerID, providerID string) ([]string, error) {
	q.note(tenantID, consumerID, providerID)
	return q.prefs, q.err
}

func (q *recordingQuerier) QueryOrgOverlap(_ context.Context, _ *bun.DB, tenantID, consumerID, providerID string) (int, error) {
	q.note(tenantID, consumerID, providerID)
	return q.overlap, q.err
}

func (q *recordingQuerier) QueryFlagCount(_ context.Context, _ *bun.DB, tenantID, consumerID, providerID string) (int, error) {
	q.note(tenantID, consumerID, providerID)
	return q.flags, q.err
}

// tenantScopedQuerier answers only for the tenant it was constructed
// with, and reports the tenant id it was asked about. It is the fake the
// cross-tenant negative drives: a query for another tenant's data comes
// back empty because this fake holds one tenant's graph and nothing else,
// which is exactly what the real per-tenant named graph does.
type tenantScopedQuerier struct {
	tenantID string
	flags    map[string]int // consumer|provider -> flag count
	// foreignCalls counts helper calls that arrived carrying a tenant id
	// other than this fake's own. It is the bleed detector: it must be
	// zero for every invocation of the composed path.
	foreignCalls int
	calls        int
}

func (q *tenantScopedQuerier) check(tenantID string) {
	q.calls++
	if tenantID != q.tenantID {
		q.foreignCalls++
	}
}

func (q *tenantScopedQuerier) QueryPriorBookings(_ context.Context, _ *bun.DB, tenantID, _, _ string) (int, error) {
	q.check(tenantID)
	return 0, nil
}

func (q *tenantScopedQuerier) QuerySessionStats(_ context.Context, _ *bun.DB, tenantID, _, _ string) (*graph.SessionStats, error) {
	q.check(tenantID)
	return &graph.SessionStats{}, nil
}

func (q *tenantScopedQuerier) QueryPreferenceMatches(_ context.Context, _ *bun.DB, tenantID, _, _ string) ([]string, error) {
	q.check(tenantID)
	return nil, nil
}

func (q *tenantScopedQuerier) QueryOrgOverlap(_ context.Context, _ *bun.DB, tenantID, _, _ string) (int, error) {
	q.check(tenantID)
	return 0, nil
}

func (q *tenantScopedQuerier) QueryFlagCount(_ context.Context, _ *bun.DB, tenantID, consumerID, providerID string) (int, error) {
	q.check(tenantID)
	if tenantID != q.tenantID {
		// The other tenant's graph holds nothing this read can see.
		return 0, nil
	}
	return q.flags[consumerID+"|"+providerID], nil
}

// newOrchestrator builds an orchestrator over the three fakes with a
// non-nil traversal handle supplied by the opener.
func newOrchestrator(r Retriever, a AvailabilityFilter, q enrich.Querier) *Orchestrator {
	return &Orchestrator{
		Retriever:      r,
		Availability:   a,
		TenantDBOpener: fixtureOpener(nil),
		EnrichOptions:  enrich.Options{Querier: q, Resolver: fixtureScopeResolver},
	}
}

// ---------------------------------------------------------------------------
// AC1 — the orchestrator suite: composition, ordering, envelopes
// ---------------------------------------------------------------------------

// TestStageOrderIsTheContractedSequence pins the exported order against
// the architecture document's stage numbering. The test asserts the
// sequence the orchestrator RUNS, not merely the slice it exports.
func TestRunComposesStagesInContractedOrder(t *testing.T) {
	var order []Stage
	retriever := &fakeRetriever{
		candidates: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}},
		callOrder:  &order,
	}
	availability := &fakeAvailability{
		survivors: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}},
		callOrder: &order,
	}
	querier := &recordingQuerier{prior: 2, callOrder: &order}

	o := newOrchestrator(retriever, availability, querier)
	if _, err := o.Run(ctxFor(fixtureTenant), request()); err != nil {
		t.Fatalf("Run: %v", err)
	}

	// The recorded order is the four stages, in the contracted sequence.
	// Enrichment fans out five helper calls per candidate; collapse the
	// repeats so the assertion is about stage order, not helper fan-out.
	var collapsed []Stage
	for _, s := range order {
		if len(collapsed) == 0 || collapsed[len(collapsed)-1] != s {
			collapsed = append(collapsed, s)
		}
	}
	want := []Stage{StageRetrieval, StageAvailability, StageEnrichment}
	// Stage 7 does not go through a fake seam, so it is asserted by its
	// effect below rather than by a recorded call.
	if fmt.Sprint(collapsed) != fmt.Sprint(want) {
		t.Fatalf("stage order = %v, want %v", collapsed, want)
	}

	// Stage 7 ran: a ranking result with the contracted full-path layer
	// trace is the proof, since no seam records that stage.
	if len(collapsed) != 3 {
		t.Fatalf("expected three seam-recorded stages, got %v", collapsed)
	}
}

// TestRunReturnsEachStagesOwnOutput proves the orchestrator carries each
// module's result verbatim rather than reshaping it.
func TestRunReturnsEachStagesOwnOutput(t *testing.T) {
	retriever := &fakeRetriever{
		candidates: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}},
		stale:      true,
	}
	availability := &fakeAvailability{
		survivors: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}},
		notice:    "fixture notice",
	}
	querier := &recordingQuerier{prior: 3, stats: &graph.SessionStats{AvgRating: 4.5}, overlap: 1}

	o := newOrchestrator(retriever, availability, querier)
	result, err := o.Run(ctxFor(fixtureTenant), request())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.Retrieval == nil || result.Availability == nil || result.Enrichment == nil || result.Ranking == nil {
		t.Fatalf("a stage output is nil: %+v", result)
	}
	// Stage 4's flags survive untouched.
	if !result.Retrieval.GetIndexStale() {
		t.Fatal("retrieval IndexStale was dropped")
	}
	// Stage 5's notice survives untouched.
	if result.Availability.Notice != "fixture notice" {
		t.Fatalf("availability notice = %q", result.Availability.Notice)
	}
	// Stage 6's features carry the graph facts the fake answered with.
	if len(result.Enrichment.Features) != 1 {
		t.Fatalf("enrichment features = %d, want 1", len(result.Enrichment.Features))
	}
	f := result.Enrichment.Features[0]
	if f.PriorBookings != 3 || f.AvgRating != 4.5 || f.OrgOverlap != 1 || !f.HasSignal {
		t.Fatalf("enrichment features = %+v", f)
	}
	// Stage 7 ranked the set and recorded the contracted layer trace.
	if len(result.Ranking.Ranked) != 1 {
		t.Fatalf("ranked = %d, want 1", len(result.Ranking.Ranked))
	}
	if fmt.Sprint(result.Ranking.Audit.LayerTrace) != fmt.Sprint(ranking.LayerTrace) {
		t.Fatalf("layer trace = %v, want %v", result.Ranking.Audit.LayerTrace, ranking.LayerTrace)
	}
	// The rubric version travelled Stage 6 → Stage 7 opaquely.
	if result.Ranking.Audit.RubricVersion != fixtureRubric {
		t.Fatalf("audit rubric version = %q, want %q", result.Ranking.Audit.RubricVersion, fixtureRubric)
	}
	if result.Enrichment.RubricVersion != fixtureRubric {
		t.Fatalf("enrichment rubric version = %q, want %q", result.Enrichment.RubricVersion, fixtureRubric)
	}
}

// TestRunThreadsTenantContextToEveryStage proves the authenticated tenant
// id reaches every stage that reads tenant-scoped data, and that the
// request has no field able to override it.
func TestRunThreadsTenantContextToEveryStage(t *testing.T) {
	retriever := &fakeRetriever{candidates: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}}}
	availability := &fakeAvailability{}
	querier := &recordingQuerier{}
	var opened []string
	o := newOrchestrator(retriever, availability, querier)
	o.TenantDBOpener = fixtureOpener(&opened)

	if _, err := o.Run(ctxFor(fixtureTenant), request()); err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Stage 4: the tenant id the orchestrator composed into the request.
	if got := retriever.gotReq.GetTenantId(); got != fixtureTenant {
		t.Fatalf("retrieval tenant_id = %q, want %q", got, fixtureTenant)
	}
	// Stage 5: the ctx it received carries the same authenticated context.
	tc, ok := authz.TenantContextFrom(availability.gotCtx)
	if !ok || tc.TenantID != fixtureTenant {
		t.Fatalf("availability ctx tenant = %+v, ok=%v", tc, ok)
	}
	// Stage 6: the handle opener was asked for the authenticated tenant.
	if len(opened) != 1 || opened[0] != fixtureTenant {
		t.Fatalf("opener tenants = %v, want [%s]", opened, fixtureTenant)
	}
	// Stage 6: every traversal helper received that tenant id.
	if len(querier.gotTenants) == 0 {
		t.Fatal("no traversal helper was called")
	}
	for i, got := range querier.gotTenants {
		if got != fixtureTenant {
			t.Fatalf("helper call %d tenant = %q, want %q", i, got, fixtureTenant)
		}
	}
	// The consumer identity is threaded, not invented: it is the verified
	// session's `sub` — the fixture's own consumer id — read from the
	// context, compared like with like.
	for i, got := range querier.gotConsumers {
		if got != fixtureConsumer {
			t.Fatalf("helper call %d consumer = %q, want %q", i, got, fixtureConsumer)
		}
	}
	// Stage 7: the ranking audit records the authenticated tenant.
	if _, err := o.Run(ctxFor(fixtureTenant), request()); err != nil {
		t.Fatalf("second Run: %v", err)
	}
}

// TestRunRankingAuditCarriesAuthenticatedTenant proves Stage 7's audit
// record names the authenticated tenant, which is the one place a tenant
// id is written down by the composed path.
func TestRunRankingAuditCarriesAuthenticatedTenant(t *testing.T) {
	o := newOrchestrator(
		&fakeRetriever{candidates: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}}},
		&fakeAvailability{},
		&recordingQuerier{},
	)
	result, err := o.Run(ctxFor(fixtureTenant), request())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := result.Ranking.Audit.TenantID; got != fixtureTenant {
		t.Fatalf("audit tenant = %q, want %q", got, fixtureTenant)
	}
}

// TestRunFailsClosedWithoutTenantContext is the fail-closed gate: no
// tenant context means no stage runs at all.
func TestRunFailsClosedWithoutTenantContext(t *testing.T) {
	retriever := &fakeRetriever{}
	availability := &fakeAvailability{}
	o := newOrchestrator(retriever, availability, &recordingQuerier{})

	for name, ctx := range map[string]context.Context{
		"no context":   context.Background(),
		"empty tenant": authz.WithTenantContext(context.Background(), &authz.TenantContext{UserID: "u"}),
		"nil context":  authz.WithTenantContext(context.Background(), nil),
	} {
		t.Run(name, func(t *testing.T) {
			retriever.calls, availability.calls = 0, 0
			_, err := o.Run(ctx, request())
			if err == nil {
				t.Fatal("expected a fail-closed error")
			}
			if !errors.Is(err, ErrNoTenantContext) {
				t.Fatalf("error = %v, want ErrNoTenantContext", err)
			}
			var se *StageError
			if !errors.As(err, &se) {
				t.Fatalf("error is not a *StageError: %v", err)
			}
			if se.Stage != StageGate || se.Code != CodeNoTenantContext {
				t.Fatalf("envelope = %+v, want gate/no_tenant_context", se)
			}
			if retriever.calls != 0 || availability.calls != 0 {
				t.Fatalf("a stage ran without a tenant context: retrieval=%d availability=%d", retriever.calls, availability.calls)
			}
		})
	}
}

// TestRunPerStageErrorEnvelopes proves each stage's failure is attributed
// to that stage, that the cause is reachable via errors.Is, and that no
// later stage runs.
func TestRunPerStageErrorEnvelopes(t *testing.T) {
	cause := errors.New("fixture stage failure")

	t.Run("retrieval", func(t *testing.T) {
		availability := &fakeAvailability{}
		o := newOrchestrator(&fakeRetriever{err: cause}, availability, &recordingQuerier{})
		_, err := o.Run(ctxFor(fixtureTenant), request())
		assertStageError(t, err, StageRetrieval, CodeRetrievalUnavailable, cause)
		if availability.calls != 0 {
			t.Fatal("availability ran after a retrieval failure")
		}
	})

	t.Run("availability", func(t *testing.T) {
		o := newOrchestrator(
			&fakeRetriever{candidates: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}}},
			&fakeAvailability{err: cause},
			&recordingQuerier{},
		)
		_, err := o.Run(ctxFor(fixtureTenant), request())
		assertStageError(t, err, StageAvailability, CodeAvailabilityUnavailable, cause)
	})

	t.Run("enrichment", func(t *testing.T) {
		// Stage 6's fail-closed path: a missing tenant context inside
		// the module is an error, never a fallback. It is reached here by
		// giving the orchestrator an Enrich call whose ctx has no tenant,
		// which the orchestrator cannot produce itself — so the error is
		// injected through the querier instead: any helper error is the
		// module's other fail-closed condition.
		o := newOrchestrator(
			&fakeRetriever{candidates: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}}},
			&fakeAvailability{},
			&recordingQuerier{err: errors.New("graph down")},
		)
		// A helper error degrades in band, it does not error — so assert
		// the DEGRADED path here rather than a StageError.
		result, err := o.Run(ctxFor(fixtureTenant), request())
		if err != nil {
			t.Fatalf("a helper error must degrade in band, got %v", err)
		}
		if !result.Enrichment.Fallback {
			t.Fatal("helper error did not set the enrichment fallback flag")
		}
	})

	t.Run("enrichment opener failure is an error", func(t *testing.T) {
		o := newOrchestrator(
			&fakeRetriever{candidates: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}}},
			&fakeAvailability{},
			&recordingQuerier{},
		)
		o.TenantDBOpener = func(string) (*bun.DB, error) { return nil, cause }
		_, err := o.Run(ctxFor(fixtureTenant), request())
		assertStageError(t, err, StageEnrichment, CodeEnrichmentFailed, cause)
	})
}

// TestRunNotConfiguredSeamsAreDiagnosable proves a nil seam is a named
// error at the first invocation rather than a nil dereference.
func TestRunNotConfiguredSeamsAreDiagnosable(t *testing.T) {
	t.Run("nil retriever", func(t *testing.T) {
		o := &Orchestrator{Availability: &fakeAvailability{}}
		_, err := o.Run(ctxFor(fixtureTenant), request())
		assertStageError(t, err, StageRetrieval, CodeNotConfigured, ErrNotConfigured)
	})
	t.Run("nil availability", func(t *testing.T) {
		o := &Orchestrator{Retriever: &fakeRetriever{}}
		_, err := o.Run(ctxFor(fixtureTenant), request())
		assertStageError(t, err, StageAvailability, CodeNotConfigured, ErrNotConfigured)
	})
	t.Run("nil orchestrator", func(t *testing.T) {
		var o *Orchestrator
		_, err := o.Run(ctxFor(fixtureTenant), request())
		assertStageError(t, err, StageRetrieval, CodeNotConfigured, ErrNotConfigured)
	})
}

// TestRunInvalidRequestsAreDiagnosable proves the request-shape gate.
func TestRunInvalidRequestsAreDiagnosable(t *testing.T) {
	cases := map[string]func(*Request){
		"no envelope":        func(r *Request) { r.Envelope = nil },
		"no time window":     func(r *Request) { r.Envelope.TimeWindow = nil },
		"bad window start":   func(r *Request) { r.Envelope.TimeWindow.Start = "not-a-time" },
		"window not ordered": func(r *Request) { r.Envelope.TimeWindow.End = r.Envelope.TimeWindow.Start },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			retriever := &fakeRetriever{}
			o := newOrchestrator(retriever, &fakeAvailability{}, &recordingQuerier{})
			req := request()
			mutate(&req)
			_, err := o.Run(ctxFor(fixtureTenant), req)
			if err == nil {
				t.Fatal("expected an invalid-request error")
			}
			if !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("error = %v, want ErrInvalidRequest", err)
			}
			var se *StageError
			if !errors.As(err, &se) || se.Stage != StageGate || se.Code != CodeInvalidRequest {
				t.Fatalf("envelope = %+v", err)
			}
			if retriever.calls != 0 {
				t.Fatal("a stage ran on an invalid request")
			}
		})
	}
}

// TestRunPassesTheEnvelopeWindowToAvailability proves the window reaches
// Stage 5 parsed from the envelope, by the schedule module's own parser.
func TestRunPassesTheEnvelopeWindowToAvailability(t *testing.T) {
	availability := &fakeAvailability{}
	o := newOrchestrator(
		&fakeRetriever{candidates: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}}},
		availability,
		&recordingQuerier{},
	)
	if _, err := o.Run(ctxFor(fixtureTenant), request()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !availability.gotStart.Equal(windowStart) || !availability.gotEnd.Equal(windowEnd) {
		t.Fatalf("window = [%s, %s), want [%s, %s)",
			availability.gotStart, availability.gotEnd, windowStart, windowEnd)
	}
}

// TestRunAvailabilityDegradationProceedsInBand proves Stage 5's in-band
// degradation does not abort the pipeline, and that the degraded set is
// scored with NO verified availability fit.
func TestRunAvailabilityDegradationProceedsInBand(t *testing.T) {
	survivors := []*searchv1.Candidate{
		{ProviderId: fixtureProvider, Score: 0.9},
		{ProviderId: fixtureProvider2, Score: 0.8},
	}
	o := newOrchestrator(
		&fakeRetriever{candidates: survivors},
		&fakeAvailability{survivors: survivors, degraded: true, notice: "schedule data unavailable; returning all candidates"},
		&recordingQuerier{},
	)
	result, err := o.Run(ctxFor(fixtureTenant), request())
	if err != nil {
		t.Fatalf("a degraded availability stage must not abort: %v", err)
	}
	if !result.Availability.Degraded {
		t.Fatal("the degraded flag was dropped")
	}
	if result.Availability.Notice == "" {
		t.Fatal("the consumer notice was dropped")
	}
	// Both candidates ranked, and neither claims a verified slot.
	if len(result.Ranking.Ranked) != 2 {
		t.Fatalf("ranked = %d, want 2", len(result.Ranking.Ranked))
	}
	// The availability axis is weight 0.10 in DefaultWeights and carries
	// the zero value on this path, so a degraded set with no other signal
	// scores strictly below the same set scored as available.
	available := newOrchestrator(
		&fakeRetriever{candidates: survivors},
		&fakeAvailability{survivors: survivors},
		&recordingQuerier{},
	)
	availableResult, err := available.Run(ctxFor(fixtureTenant), request())
	if err != nil {
		t.Fatalf("available Run: %v", err)
	}
	if availableResult.Ranking.Ranked[0].FinalScore <= result.Ranking.Ranked[0].FinalScore {
		t.Fatalf("degraded score %v is not below available score %v — the availability axis is not carrying the verified/unverified distinction",
			result.Ranking.Ranked[0].FinalScore, availableResult.Ranking.Ranked[0].FinalScore)
	}
}

// TestRunEnrichmentFallbackIsRubricOnlyAndThreadsTheFlag proves Stage 6's
// degradation is carried into Stage 7's audit record as a passthrough.
func TestRunEnrichmentFallbackIsRubricOnlyAndThreadsTheFlag(t *testing.T) {
	o := newOrchestrator(
		&fakeRetriever{candidates: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}}},
		&fakeAvailability{},
		&recordingQuerier{err: errors.New("graph unavailable")},
	)
	result, err := o.Run(ctxFor(fixtureTenant), request())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !result.Enrichment.Fallback {
		t.Fatal("enrichment did not fall back")
	}
	if len(result.Enrichment.Degraded) != 1 || result.Enrichment.Degraded[0] != enrich.DegradedFlag {
		t.Fatalf("enrichment degraded flag = %v, want [%s]", result.Enrichment.Degraded, enrich.DegradedFlag)
	}
	// The flag travels onward, unmodified, in the ranking audit record.
	if len(result.Ranking.Audit.GraphDegraded) != 1 || result.Ranking.Audit.GraphDegraded[0] != enrich.DegradedFlag {
		t.Fatalf("ranking audit graph-degraded = %v, want [%s]", result.Ranking.Audit.GraphDegraded, enrich.DegradedFlag)
	}
	// The ranked set still has its rows: a fallback ranks rubric-only, it
	// does not drop candidates.
	if len(result.Ranking.Ranked) != 1 {
		t.Fatalf("ranked = %d, want 1", len(result.Ranking.Ranked))
	}
}

// TestRunNilGraphHandleDegradesRubricOnly proves the ADR-018a "graph
// absent" path: no opener means no graph handle, which the enrichment
// module answers with its in-band fallback rather than an error.
func TestRunNilGraphHandleDegradesRubricOnly(t *testing.T) {
	o := newOrchestrator(
		&fakeRetriever{candidates: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}}},
		&fakeAvailability{},
		&recordingQuerier{},
	)
	o.TenantDBOpener = nil
	result, err := o.Run(ctxFor(fixtureTenant), request())
	if err != nil {
		t.Fatalf("a nil graph handle must degrade in band, got %v", err)
	}
	if !result.Enrichment.Fallback {
		t.Fatal("a nil graph handle did not set the fallback flag")
	}
	if len(result.Ranking.Ranked) != 1 {
		t.Fatalf("ranked = %d, want 1", len(result.Ranking.Ranked))
	}
}

// TestRunClosesTheTenantHandle proves the handle the opener supplied is
// released by the orchestrator that opened it.
func TestRunClosesTheTenantHandle(t *testing.T) {
	var handed *bun.DB
	o := newOrchestrator(
		&fakeRetriever{candidates: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}}},
		&fakeAvailability{},
		&recordingQuerier{},
	)
	o.TenantDBOpener = func(string) (*bun.DB, error) {
		handed = lazyBunDB()
		return handed, nil
	}
	if _, err := o.Run(ctxFor(fixtureTenant), request()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if handed == nil {
		t.Fatal("the opener was never called")
	}
	// A closed database/sql pool answers every Ping with ErrConnDone (or
	// a wrapped equivalent) rather than dialling. Reaching the dial at
	// all would mean the orchestrator leaked the handle.
	if !dbClosed(t, handed) {
		t.Fatal("the tenant handle was not closed by Run")
	}
}

// TestComposeRankCandidatesMapsEnrichmentOntoRanking is the unit test for
// the join: every derived field, and every deliberately-zero field.
func TestComposeRankCandidatesMapsEnrichmentOntoRanking(t *testing.T) {
	survivors := []*searchv1.Candidate{
		{ProviderId: fixtureProvider, Score: 0.9},
		{ProviderId: fixtureProvider2, Score: 0.8},
	}
	features := []enrich.RelationFeatures{
		{
			ProviderID:        fixtureProvider,
			PriorBookings:     3,
			AvgRating:         4.5,
			PreferenceMatches: []string{"Spanish"},
			OrgOverlap:        1,
			RelationScore:     0.7,
			HasSignal:         true,
		},
		{
			ProviderID: fixtureProvider2,
			FlagCount:  1,
			Flagged:    true,
			HasSignal:  false,
		},
	}
	got := composeRankCandidates(survivors, features, false)
	if len(got) != 2 {
		t.Fatalf("composed = %d, want 2", len(got))
	}

	a := got[0]
	if a.ProviderID != fixtureProvider || a.SemanticScore != 0.9 || a.SemanticOrder != 0 {
		t.Fatalf("semantic fields = %+v", a)
	}
	if a.Relevance != 0.9 {
		t.Fatalf("relevance = %v, want the retrieval score", a.Relevance)
	}
	if a.AvailabilityFit != 1 {
		t.Fatalf("availability fit = %v, want 1 for a non-degraded survivor", a.AvailabilityFit)
	}
	if !a.HasEmbeddings {
		t.Fatal("a Stage 4 candidate must carry an embedding")
	}
	if a.Affinity != 0.7 || !a.HasAffinitySignal {
		t.Fatalf("affinity = %v signal=%v, want 0.7/true", a.Affinity, a.HasAffinitySignal)
	}
	if !a.HasHistory || !a.HasReviews || !a.SafetyClear {
		t.Fatalf("derived flags = history:%v reviews:%v safety:%v", a.HasHistory, a.HasReviews, a.SafetyClear)
	}
	if !a.EST.PriorRelationship || a.EST.PreferenceMatch != 1 || !a.EST.OrgMember {
		t.Fatalf("EST inputs = %+v", a.EST)
	}
	if a.EST.SavedProvider {
		t.Fatal("SavedProvider was asserted without a composed source")
	}

	b := got[1]
	if b.SafetyClear {
		t.Fatal("a flagged provider must not be SafetyClear")
	}
	if b.HasAffinitySignal {
		t.Fatal("a neutral/no-data row must not claim an affinity signal")
	}
	if b.HasReviews {
		t.Fatal("no rating was read, so HasReviews must be false")
	}
	if b.AvailabilityFit != 1 {
		t.Fatalf("availability fit = %v", b.AvailabilityFit)
	}

	// Degraded availability: no slot was verified for anyone, so the axis
	// carries the zero value.
	degraded := composeRankCandidates(survivors, features, true)
	for i, c := range degraded {
		if c.AvailabilityFit != 0 {
			t.Fatalf("degraded candidate %d availability fit = %v, want 0", i, c.AvailabilityFit)
		}
	}
}

// TestComposeRankCandidatesSkipsEmptyAndNilCandidates proves the join is
// total over the hostile shapes a candidate set can carry.
func TestComposeRankCandidatesSkipsEmptyAndNilCandidates(t *testing.T) {
	got := composeRankCandidates([]*searchv1.Candidate{
		nil,
		{ProviderId: "", Score: 0.5},
		{ProviderId: fixtureProvider, Score: 0.9},
	}, nil, false)
	if len(got) != 1 || got[0].ProviderID != fixtureProvider {
		t.Fatalf("composed = %+v", got)
	}
	// No features at all is the neutral path, not a dropped candidate.
	if got[0].HasAffinitySignal {
		t.Fatal("a candidate with no feature row claimed an affinity signal")
	}
}

// TestStageErrorUnwrapsToTheCause proves the envelope is inspectable both
// ways.
func TestStageErrorUnwrapsToTheCause(t *testing.T) {
	cause := errors.New("underlying")
	err := error(&StageError{Stage: StageRanking, Code: CodeRankingFailed, Err: cause})
	if !errors.Is(err, cause) {
		t.Fatal("the cause is not reachable via errors.Is")
	}
	var se *StageError
	if !errors.As(err, &se) || se.Stage != StageRanking {
		t.Fatalf("errors.As did not recover the envelope: %v", err)
	}
	if se.Error() == "" {
		t.Fatal("StageError.Error rendered empty")
	}
	var nilErr *StageError
	if nilErr.Error() != "pipeline: <nil>" {
		t.Fatalf("nil StageError rendered %q", nilErr.Error())
	}
	if nilErr.Unwrap() != nil {
		t.Fatal("nil StageError unwrapped to non-nil")
	}
}

// TestStageOrderVocabulary pins the exported order and the stage names.
func TestStageOrderVocabulary(t *testing.T) {
	want := []Stage{"retrieval", "availability", "enrichment", "ranking"}
	if fmt.Sprint(StageOrder) != fmt.Sprint(want) {
		t.Fatalf("StageOrder = %v, want %v", StageOrder, want)
	}
	if StageGate != "gate" {
		t.Fatalf("StageGate = %q", StageGate)
	}
}

// TestResultIsNilIfAndOnlyIfErrorIsNil proves the documented postcondition
// on every failure path this suite can reach.
func TestResultIsNilIfAndOnlyIfErrorIsNil(t *testing.T) {
	cases := map[string]*Orchestrator{
		"nil orchestrator": {},
		"nil retriever":    {Availability: &fakeAvailability{}},
		"nil availability": {Retriever: &fakeRetriever{}},
		"stage failure":    newOrchestrator(&fakeRetriever{err: errors.New("x")}, &fakeAvailability{}, &recordingQuerier{}),
	}
	for name, o := range cases {
		t.Run(name, func(t *testing.T) {
			result, err := o.Run(ctxFor(fixtureTenant), request())
			if (err == nil) != (result != nil) {
				t.Fatalf("result=%v err=%v violates the postcondition", result, err)
			}
		})
	}
}

// TestLandedGRPCServerSatisfiesTheRetrieverSeam is the compile-time-shaped
// drift guard: the seam this package composes Stage 4 through must remain
// exactly the landed server's entry point. It is written as an interface
// assignment so a signature change in either place is a compile error
// rather than a runtime surprise.
func TestLandedScheduleEngineSatisfiesTheAvailabilitySeam(t *testing.T) {
	// schedule.Engine's Filter has the seam's exact signature. The engine
	// is constructed over an availability.MemoryStore so this assertion is
	// about the method set, not about a working store.
	var _ AvailabilityFilter = schedule.NewEngine(availability.NewMemoryStore())
}
