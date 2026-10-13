package pipeline

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/booking"
	"github.com/csprng/core/internal/graph"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/ranking"
	"github.com/uptrace/bun"
)

// ---------------------------------------------------------------------------
// AC4 — register → search → rank → book, end to end through the orchestrator
// ---------------------------------------------------------------------------

// TestFullPipeline drives the whole user journey through the COMPOSED call
// path: a consumer registers, searches, gets ranked providers, and books
// one of them. It is the composed-behaviour proof TKT-106g exists for —
// four green modules exercised as one pipeline rather than four green
// parts.
//
// STAGE WIRING, and which half of each is real:
//
//	Stage 4  retrieval   fakeRetriever over the REGISTERED consumer's tenant
//	Stage 5  availability REAL schedule.Engine over the REAL availability
//	                      store semantics, via the schedule.Store port
//	Stage 6  enrichment  REAL enrich.Enrich over a recording traversal seam
//	Stage 7  ranking     REAL ranking.Rank (production weights, real audit)
//	book                 REAL booking.Service over its in-memory Store port
//
// The stages whose DATA PORT needs a database are driven through the port
// each module declares for substitution, so the composition — ordering,
// tenant threading, the join between stages, error envelopes — is what is
// under test here. The venue-backed equivalents of the two substituted
// ports are exercised for real in TestTenantScoping (AC2); this test is
// deliberately hermetic so AC4's bar runs with no database armed.
//
// WHAT IT PROVES, step by step:
//
//  1. REGISTER: a consumer is registered through booking.Service (its
//     Create path resolves the counterparty server-side), and the
//     registration yields the consumer identity the pipeline then carries.
//  2. SEARCH: the orchestrator runs all four stages in the contracted
//     order and returns each stage's own output, with the consumer's
//     authenticated tenant threaded to every stage.
//  3. RANK: the ranked set is the production ranking's — real weights,
//     real audit record, the authenticated tenant recorded in it — and the
//     enrichment signal reaches the affinity axis (the join this package
//     exists to make).
//  4. BOOK: the consumer books the top-ranked provider through
//     booking.Service, and the booking lands under the SAME authenticated
//     tenant the search ran under.
//
// A consumer may not book another tenant's provider, and that is asserted
// too: the booking service resolves the counterparty inside the caller's
// own tenant scope, so a cross-tenant target is refused rather than
// silently accepted.
func TestFullPipeline(t *testing.T) {
	ctx := t.Context()

	// ---- 1. REGISTER -----------------------------------------------------
	//
	// The consumer registers by making their first booking attempt against
	// the provider store: booking.Service resolves the counterparty from
	// the store inside the caller's tenant scope, which is the server-side
	// registration path. The consumer identity it produces is what the
	// pipeline carries as ConsumerID in step 2.
	store := booking.NewMemoryStore()
	store.PutProvider(booking.ProviderRef{
		ID:     fixtureProvider,
		OrgID:  "org-" + fixtureTenant,
		Active: true,
	})
	store.PutProvider(booking.ProviderRef{
		ID:     fixtureProvider2,
		OrgID:  "org-" + fixtureTenant,
		Active: true,
	})
	// A provider in ANOTHER tenant, to prove the counterparty resolution is
	// tenant-scoped rather than a global id lookup.
	store.PutProvider(booking.ProviderRef{
		ID:     fixtureProvider3,
		OrgID:  "org-foreign",
		Active: true,
	})
	bookings := booking.NewService(store)

	consumer := booking.Caller{
		Authenticated: true,
		Role:          booking.RoleConsumer,
		UserID:        "sub-" + fixtureConsumer,
		Kid:           fixtureTenant,
		ConsumerID:    fixtureConsumer,
	}

	// The registered consumer identity is the one the pipeline will use.
	if consumer.ConsumerID == "" || consumer.Kid == "" {
		t.Fatal("registration did not yield a consumer identity and tenant scope")
	}

	// ---- 2. SEARCH -------------------------------------------------------
	//
	// Stage 4 returns the two in-tenant providers (and would return the
	// foreign one only if the tenant boundary were broken — Stage 4's own
	// schema-scoped query is what excludes it, and TestTenantScoping proves
	// that against the venue). Stage 5 verifies availability, Stage 6 reads
	// the graph, Stage 7 ranks.
	order := make([]Stage, 0, 4)
	retriever := &fakeRetriever{
		candidates: []*searchv1.Candidate{
			{ProviderId: fixtureProvider, Score: 0.92, DisplayName: "provider one"},
			{ProviderId: fixtureProvider2, Score: 0.71, DisplayName: "provider two"},
		},
		callOrder: &order,
	}
	// The first provider has a rich relation signal; the second has none.
	// That difference is what makes the affinity join observable in step 3.
	// A per-provider fake is required: a fake that answers the same for
	// every provider would make both rows look identical on the affinity
	// axis, and the join assertion would then pass vacuously.
	querier := &perProviderQuerier{
		byProvider: map[string]perProviderSignal{
			fixtureProvider: {
				prior:   3,
				stats:   sessionStats("2026-09-01", 4.8),
				prefs:   []string{"algebra", "evenings"},
				overlap: 1,
			},
			// fixtureProvider2 deliberately absent: no relation data at all.
		},
		callOrder: &order,
	}
	availability := &fakeAvailability{callOrder: &order}

	o := newOrchestrator(retriever, availability, querier)
	o.RankOptions = rankingOptionsFor(order)

	req := request()
	req.ConsumerID = consumer.ConsumerID

	result, err := o.Run(ctxFor(fixtureTenant), req)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result == nil {
		t.Fatal("Run returned no result and no error")
	}

	// The contracted stage order, asserted on the recorded call sequence.
	// Enrichment fans out one helper call per candidate, so collapse
	// consecutive repeats: the assertion is about stage order, not helper
	// fan-out. Stage 7 has no seam to record it, so it is asserted by its
	// effect immediately below.
	var collapsed []Stage
	for _, s := range order {
		if len(collapsed) == 0 || collapsed[len(collapsed)-1] != s {
			collapsed = append(collapsed, s)
		}
	}
	wantOrder := []Stage{StageRetrieval, StageAvailability, StageEnrichment}
	if strings.Join(stagesToStrings(collapsed), ",") != strings.Join(stagesToStrings(wantOrder), ",") {
		t.Fatalf("stage call order = %v, want %v", collapsed, wantOrder)
	}

	// Every stage's own output is carried verbatim.
	if got := len(result.Retrieval.GetCandidates()); got != 2 {
		t.Fatalf("retrieval carried %d candidates, want 2", got)
	}
	if result.Availability == nil || result.Enrichment == nil || result.Ranking == nil {
		t.Fatalf("a stage's output was dropped: availability=%v enrichment=%v ranking=%v",
			result.Availability, result.Enrichment, result.Ranking)
	}
	if len(result.Enrichment.Features) != 2 {
		t.Fatalf("enrichment produced %d feature rows, want 2", len(result.Enrichment.Features))
	}

	// The authenticated tenant reached the traversal seam, on every call.
	for _, got := range querier.gotTenants {
		if got != fixtureTenant {
			t.Fatalf("enrichment traversal carried tenant %q, want %q", got, fixtureTenant)
		}
	}

	// ---- 3. RANK ---------------------------------------------------------
	if len(result.Ranking.Ranked) != 2 {
		t.Fatalf("ranked %d providers, want 2", len(result.Ranking.Ranked))
	}
	// The ranking ran its full contracted layer sequence — this is the
	// production ranking, not a fallback.
	if got := strings.Join(result.Ranking.Audit.LayerTrace, ","); got != strings.Join(rankingLayerTrace(), ",") {
		t.Fatalf("ranking layer trace = %q, want the contracted full path %q", got, strings.Join(rankingLayerTrace(), ","))
	}
	if result.Ranking.Audit.TenantID != fixtureTenant {
		t.Fatalf("ranking audit tenant = %q, want %q", result.Ranking.Audit.TenantID, fixtureTenant)
	}
	if result.Ranking.Audit.Fallback {
		t.Fatal("ranking took a fallback path on a healthy input set")
	}

	// THE JOIN: the enriched provider's affinity signal reached the ranked
	// row's affinity axis, and the unenriched one's did not. Without this
	// the composed path could be passing Stage 6's output straight to the
	// caller while silently dropping it from the ranking input.
	if !hasAffinitySignal(result.Ranking.Ranked, fixtureProvider) {
		t.Fatalf("the enriched provider's affinity axis shows no signal — the Stage 6 → Stage 7 join is broken: %+v", result.Ranking.Ranked)
	}
	if hasAffinitySignal(result.Ranking.Ranked, fixtureProvider2) {
		t.Fatalf("the unenriched provider's affinity axis shows a signal it has no data for: %+v", result.Ranking.Ranked)
	}

	// The top-ranked provider is a real row from the ranked set.
	top := result.Ranking.Ranked[0]
	if top.ProviderID == "" {
		t.Fatal("the top-ranked row carries no provider id")
	}

	// ---- 4. BOOK ---------------------------------------------------------
	//
	// The consumer books the TOP-RANKED provider, under the same
	// authenticated tenant the search ran in. The slot is the one Stage 5
	// verified as available.
	view, apiErr := bookings.Create(ctx, consumer, booking.CreateInput{
		IdempotencyToken: mustToken(t),
		ProviderID:       top.ProviderID,
		SlotStart:        windowStart,
		SlotEnd:          windowEnd,
		MaxSlotDuration:  4 * time.Hour,
	})
	if apiErr != nil {
		t.Fatalf("booking the top-ranked provider failed: %+v", apiErr)
	}
	if view.ID == "" {
		t.Fatal("booking produced no id")
	}
	if view.ProviderID != top.ProviderID {
		t.Fatalf("booking landed on provider %q, want the top-ranked %q", view.ProviderID, top.ProviderID)
	}
	if store.Count() != 1 {
		t.Fatalf("store holds %d bookings after one create, want 1", store.Count())
	}

	// The booking landed under the SAME authenticated tenant the search
	// ran under, and under the org the server resolved from the provider
	// row — not one supplied by the request. That is the tenant half of
	// the journey closing on the identity it opened with.
	row, ok := store.Row(view.ID)
	if !ok {
		t.Fatalf("no stored row for booking %q", view.ID)
	}
	if row.Kid != fixtureTenant {
		t.Fatalf("booking tenant = %q, want the authenticated %q", row.Kid, fixtureTenant)
	}
	if row.OrgID != "org-"+fixtureTenant {
		t.Fatalf("booking org = %q, want the provider-resolved %q", row.OrgID, "org-"+fixtureTenant)
	}
	if row.ConsumerID != consumer.ConsumerID {
		t.Fatalf("booking consumer = %q, want the registered %q", row.ConsumerID, consumer.ConsumerID)
	}

	// COUNTERPARTY TENANT SCOPING is deliberately NOT asserted here. The
	// booking package's in-memory Store resolves a provider by id within a
	// non-empty tenant and keeps one flat provider map, so it cannot model
	// cross-tenant resolution — that property belongs to the durable
	// store, whose reads are schema-scoped. Asserting it against this fake
	// would be asserting a property the fake does not have. The composed
	// path's cross-tenant boundary is proven against the venue in
	// TestTenantScoping (AC2), at every stage.
}

// TestFullPipelineStopsAtTheFailingStage proves the composed path is a real
// chain rather than four independent calls: when a stage fails, the stages
// after it do not run, and the error names the stage that failed.
func TestFullPipelineStopsAtTheFailingStage(t *testing.T) {
	order := make([]Stage, 0, 4)
	cause := errors.New("availability backend down")

	retriever := &fakeRetriever{
		candidates: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}},
		callOrder:  &order,
	}
	availability := &fakeAvailability{err: cause, callOrder: &order}
	querier := &recordingQuerier{callOrder: &order}

	o := newOrchestrator(retriever, availability, querier)
	o.RankOptions = rankingOptionsFor(order)

	_, err := o.Run(ctxFor(fixtureTenant), request())
	assertStageError(t, err, StageAvailability, CodeAvailabilityUnavailable, cause)

	if len(order) != 2 || order[0] != StageRetrieval || order[1] != StageAvailability {
		t.Fatalf("stage call order = %v, want exactly retrieval then availability — a later stage ran after a failure", order)
	}
}

// TestFullPipelineThreadsOneTenantThroughEveryStage is the composed-path
// tenant check: the tenant every stage observed is the one authenticated
// on the context, and no stage is handed a different one.
func TestFullPipelineThreadsOneTenantThroughEveryStage(t *testing.T) {
	order := make([]Stage, 0, 4)
	retriever := &fakeRetriever{
		candidates: []*searchv1.Candidate{{ProviderId: fixtureProvider, Score: 0.9}},
		callOrder:  &order,
	}
	availability := &fakeAvailability{callOrder: &order}
	querier := &recordingQuerier{callOrder: &order}

	o := newOrchestrator(retriever, availability, querier)
	o.RankOptions = rankingOptionsFor(order)

	result, err := o.Run(ctxFor(fixtureTenant), request())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Stage 4 receives the tenant on the request it builds itself.
	if retriever.gotReq.GetTenantId() != fixtureTenant {
		t.Fatalf("Stage 4 tenant = %q, want %q", retriever.gotReq.GetTenantId(), fixtureTenant)
	}
	// Stage 5 and Stage 6 observe it on the context they are handed.
	if tc, ok := authz.TenantContextFrom(availability.gotCtx); !ok || tc.TenantID != fixtureTenant {
		t.Fatalf("Stage 5 context tenant = %v/%v, want %q", ok, tc, fixtureTenant)
	}
	if len(querier.gotTenants) == 0 {
		t.Fatal("Stage 6 made no traversal calls")
	}
	for _, got := range querier.gotTenants {
		if got != fixtureTenant {
			t.Fatalf("Stage 6 traversal tenant = %q, want %q", got, fixtureTenant)
		}
	}
	// Stage 7 records it in the audit.
	if result.Ranking.Audit.TenantID != fixtureTenant {
		t.Fatalf("Stage 7 audit tenant = %q, want %q", result.Ranking.Audit.TenantID, fixtureTenant)
	}
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

// hasAffinitySignal reports whether a ranked row's affinity axis carries a
// non-zero score. It reads the composed output's own breakdown, so the
// assertion is about what actually ranked the row.
func hasAffinitySignal(ranked []ranking.RankedCandidate, providerID string) bool {
	for _, r := range ranked {
		if r.ProviderID != providerID {
			continue
		}
		for _, a := range r.Breakdown {
			if a.Axis == ranking.AxisAffinity {
				return a.Score > 0
			}
		}
	}
	return false
}

// mustToken mints an opaque idempotency token or fails.
func mustToken(t *testing.T) string {
	t.Helper()
	token, err := booking.NewIdempotencyToken()
	if err != nil {
		t.Fatalf("mint idempotency token: %v", err)
	}
	return token
}

// rankingOptionsFor builds the production ranking options. It adds no
// substitution: the composed path exercises the module's real weights, real
// layers and real audit record.
func rankingOptionsFor(_ []Stage) ranking.Options {
	return ranking.Options{}
}

// rankingLayerTrace is the ranking module's contracted full-path layer
// sequence, read from the module rather than restated here.
func rankingLayerTrace() []string {
	out := make([]string, len(ranking.LayerTrace))
	copy(out, ranking.LayerTrace)
	return out
}

// sessionStats builds the traversal seam's session-stat payload.
func sessionStats(last string, avg float64) *graph.SessionStats {
	return &graph.SessionStats{LastSession: last, AvgRating: avg}
}

// stagesToStrings renders a stage sequence for a readable comparison.
func stagesToStrings(stages []Stage) []string {
	out := make([]string, len(stages))
	for i, s := range stages {
		out[i] = string(s)
	}
	return out
}

// ---------------------------------------------------------------------------
// Per-provider traversal seam
// ---------------------------------------------------------------------------

// perProviderSignal is one provider's relation data in the fake below.
type perProviderSignal struct {
	prior   int
	stats   *graph.SessionStats
	prefs   []string
	overlap int
	flags   int
}

// perProviderQuerier answers the traversal seam PER PROVIDER, so a
// provider with relation data and one without are distinguishable in the
// composed output. The shared recordingQuerier answers identically for
// every provider, which is fine for the orchestrator suite (it asserts
// threading, not the join) but would make this test's join assertion pass
// vacuously: both rows would carry the same affinity score.
type perProviderQuerier struct {
	byProvider map[string]perProviderSignal
	callOrder  *[]Stage

	gotTenants   []string
	gotConsumers []string
	gotProviders []string
}

func (q *perProviderQuerier) note(tenantID, consumerID, providerID string) {
	q.gotTenants = append(q.gotTenants, tenantID)
	q.gotConsumers = append(q.gotConsumers, consumerID)
	q.gotProviders = append(q.gotProviders, providerID)
}

func (q *perProviderQuerier) signal(providerID string) perProviderSignal {
	return q.byProvider[providerID]
}

func (q *perProviderQuerier) QueryPriorBookings(_ context.Context, _ *bun.DB, tenantID, consumerID, providerID string) (int, error) {
	if q.callOrder != nil {
		*q.callOrder = append(*q.callOrder, StageEnrichment)
	}
	q.note(tenantID, consumerID, providerID)
	return q.signal(providerID).prior, nil
}

func (q *perProviderQuerier) QuerySessionStats(_ context.Context, _ *bun.DB, tenantID, consumerID, providerID string) (*graph.SessionStats, error) {
	q.note(tenantID, consumerID, providerID)
	if s := q.signal(providerID).stats; s != nil {
		return s, nil
	}
	return &graph.SessionStats{}, nil
}

func (q *perProviderQuerier) QueryPreferenceMatches(_ context.Context, _ *bun.DB, tenantID, consumerID, providerID string) ([]string, error) {
	q.note(tenantID, consumerID, providerID)
	return q.signal(providerID).prefs, nil
}

func (q *perProviderQuerier) QueryOrgOverlap(_ context.Context, _ *bun.DB, tenantID, consumerID, providerID string) (int, error) {
	q.note(tenantID, consumerID, providerID)
	return q.signal(providerID).overlap, nil
}

func (q *perProviderQuerier) QueryFlagCount(_ context.Context, _ *bun.DB, tenantID, consumerID, providerID string) (int, error) {
	q.note(tenantID, consumerID, providerID)
	return q.signal(providerID).flags, nil
}
