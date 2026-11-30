// Package enrich implements Stage 6 graph/relation enrichment as a
// versioned in-process Go module (TKT-106d, ADR-018a D2): tenant-scoped
// traversal over the Apache AGE named graph through the internal/graph
// helpers landed by TKT-106k, plus rubric-only fallback.
//
// Shape: library call inside G on the v1 N→P→G→N path — no listener, no
// client stub, no IDL boundary around this stage. Inputs are the
// availability-filtered candidate set, the authenticated TenantContext
// carried by ctx, and the opaque rubric version. Outputs are
// per-candidate relation features plus the fallback flag.
//
// Isolation posture (ADR-018a P4): the per-tenant named graph is
// resolved from the authenticated TenantContext ONLY (a caller-supplied
// graph name is never honored — Options.GraphNameOverride exists only
// to reject override attempts loudly), and the resolved tenant SLUG is
// passed to every helper call, so every vertex read and every edge read
// carries its tenant_id predicate. The slug comes from the tenant ROW,
// through the injected ScopeResolver (TKT-291) — the authenticated
// tenant id is a UUID and never names a resource. There is no PG RLS on
// AGE objects; this module is the single enforcement point for graph
// isolation, and a missing context is a fail-closed error, never a
// fallback. The per-read predicate text itself is asserted by the AC3
// capture tests over the real helper SQL (see validateTraversalQuery),
// and by the non-skippable AC4 negative on the pinned venue.
//
// Fallback contract (ADR-018a product verdict 2026-10-09): graph absent
// or traversal budget exceeded → rubric-only ranking with the
// CONTRACT-REQUIRED two layers — machine layer DegradedFlag
// (single-valued per SEC-A1) plus the opaque RubricVersion in result
// metadata, persisted into the audit record by the caller — and the
// flag fires ONLY on an actually-dropped affinity signal, never on
// neutral-score or cold-start paths. The human layer (C2 notice) is
// owned by ui-ux-design via glossary/TKT-106m, not here. Results are
// per-recipient and MUST NOT be cached across recipients (SEC-R3-c).
package enrich

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/graph"
)

// ModuleVersion is the shared version string that moves the module and
// the rubric config lockstep (ADR-018a D2). Result.ModuleVersion always
// carries this value so a rubric/audit reader can prove which module
// build produced a ranked set.
const ModuleVersion = "v1"

// TraversalTimeout bounds the whole candidate fan-out call (ADR-018a
// D1b pin, recorded in the TKT-106d Decision log). Exceeding it degrades
// the ranked set to rubric-only with the fallback flag set.
const TraversalTimeout = 750 * time.Millisecond

// StatementTimeout bounds each AGE helper call (ADR-018a D1b pin,
// recorded in the TKT-106d Decision log). It is enforced client-side via
// per-call context cancellation, which pgx turns into a server-side
// cancel request; deployers additionally set statement_timeout=150ms on
// the traversal pool as defense in depth (server-side GUC note for the
// G wiring slice, not applied here — this module never mutates pooled
// session state).
const StatementTimeout = 150 * time.Millisecond

// DegradedFlag is the single-valued machine-layer fallback flag
// (SEC-A1 — no per-cause enum). Every fallback-ranked set carries
// exactly this value in Result.Degraded.
const DegradedFlag = "degraded:graph-fallback"

// DegradedThresholdS bounds continuous graph-fallback degradation in
// seconds: subtle notice below the bound, explicit banner plus ops alert
// beyond it (ADR-018a Deferred row 5). PROPOSED value marked verify —
// NOT accepted, product-confirm outstanding per the TKT-106d Decision
// log. No sign-off is claimed here; DegradedBeyondThreshold gives the
// notice shape an implementable predicate without fabricating one.
const DegradedThresholdS = 180

// MaxCandidates bounds the fan-out parallelism for one module call
// (ADR-018a D2 load isolation: the 20-candidate fan-out runs in-process
// over the existing pool with bounded parallelism inside the traversal
// budget). More candidates than this are still all processed — the cap
// is on concurrent traversal calls, never a silent truncation.
const MaxCandidates = 20

// ErrNoTenantContext is returned when ctx carries no authenticated
// tenant context (or an empty tenant id). Fail-closed: a missing context
// is an auth-plumbing bug, never a degradation — it must be loud, so it
// is an error, not a fallback.
var ErrNoTenantContext = errors.New("enrich: no authenticated tenant context")

// ErrGraphNameOverrideRejected is returned when the caller attempts to
// supply a graph name that differs from the TenantContext-derived one.
// The named graph is resolved from the authenticated TenantContext ONLY.
var ErrGraphNameOverrideRejected = errors.New("enrich: caller-supplied graph name rejected")

// ScopeResolver resolves an authenticated tenant id into the tenant
// ROW's own scope: the schema name and the slug the row carries.
//
// The seam exists because the per-tenant AGE graph and every Cypher
// tenant_id predicate are named by the tenant's SLUG, while the
// authenticated identity is the tenant's UUID (TKT-291). The resolver is
// the ONE place that knows how the two meet, and the row is the
// authority: the returned Slug is the row's own value, never a name
// re-derived from the id.
//
// A nil resolver, a resolver error, or an EMPTY slug is a fail-closed
// condition for this module: the call degrades to the rubric-only
// fallback, never to a graph_tenant_<uuid> name.
type ScopeResolver func(ctx context.Context, tenantID string) (authz.TenantResolution, error)

// ErrTenantScopeUnresolved is returned when the tenant's scope cannot be
// resolved to a slug: no resolver was injected, the resolver failed, or
// the resolved row carries no slug.
//
// It is a DEGRADATION, not an error: the module answers with its
// rubric-only fallback (the machine-layer DegradedFlag set) and never
// addresses a graph named after the tenant's UUID. A missing AUTHZ
// context stays ErrNoTenantContext — that is a caller bug, and it is
// loud.
var ErrTenantScopeUnresolved = errors.New("enrich: tenant scope unresolved")

// Candidate is one availability-filtered provider to enrich.
type Candidate struct {
	// ProviderID is the provider's graph id (Provider vertex provider_id).
	ProviderID string
}

// RelationFeatures are the per-candidate relation facts computed from
// the consumer's graph data. Raw counts/values are the primary output;
// RelationScore is the v1 convenience composition for the rubric stage,
// which owns final weighting.
type RelationFeatures struct {
	ProviderID string
	// PriorBookings is the prior-booking count (BOOKED/PROVIDED paths).
	PriorBookings int
	// LastSession is the latest session end stamp (Session ended_at).
	LastSession string
	// AvgRating is the average rating aggregated over the ATTENDED edge.
	AvgRating float64
	// PreferenceMatches are the explicit opt-in preference values shared
	// with the provider's orgs (resolved against real Org columns).
	PreferenceMatches []string
	// OrgOverlap is the shared-org-membership count.
	OrgOverlap int
	// FlagCount is the consumer→provider safety-flag count.
	FlagCount int
	// Flagged is true when FlagCount > 0: flagged candidates keep their
	// row (never dropped) but receive no affinity boost.
	Flagged bool
	// RelationScore is the v1 affinity composition in [0,1]. Zero is both
	// the missing-data score and the neutral score — HasSignal tells the
	// two apart.
	RelationScore float64
	// HasSignal is false for neutral/no-data rows (no affinity either
	// way) and true once any relation fact contributes.
	HasSignal bool
}

// Result is the module output for one recipient (tenant + consumer).
// Per-recipient: MUST NOT be cached or shared across recipients
// (SEC-R3-c — a shared cache entry would oracle-ize the flag).
type Result struct {
	Features []RelationFeatures
	// Fallback is true when the affinity signal was actually dropped and
	// ranking degrades to rubric-only.
	Fallback bool
	// Degraded carries the machine-layer flag. Empty unless Fallback;
	// when set it holds exactly DegradedFlag (single-valued, SEC-A1).
	Degraded []string
	// RubricVersion is the opaque rubric-config version passed in by the
	// caller, round-tripped untouched (values stay opaque, SEC-R3-b).
	RubricVersion string
	// ModuleVersion is always ModuleVersion (lockstep marker).
	ModuleVersion string
}

// Querier is the traversal contract: the five internal/graph helpers,
// with signatures mirrored exactly. The production implementation calls
// the graph package directly; tests substitute fakes. The interface
// exists so every test below runs hermetically — no AGE venue needed
// except the AC4 negative, which pins the real venue explicitly.
//
// The first tenant argument is the tenant ROW's SLUG (TKT-291), never
// its UUID: it is the value the helper stamps into every tenant_id
// predicate and the value the projection writes. The interface's TYPE is
// unchanged — only the parameter's MEANING changed.
type Querier interface {
	QueryPriorBookings(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) (int, error)
	QuerySessionStats(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) (*graph.SessionStats, error)
	QueryPreferenceMatches(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) ([]string, error)
	QueryOrgOverlap(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) (int, error)
	QueryFlagCount(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) (int, error)
}

// productionQuerier routes every traversal call to the internal/graph
// helpers. It is the only production Querier; the tenant slug it
// forwards always comes from resolveScope, never from a caller argument.
type productionQuerier struct{}

func (productionQuerier) QueryPriorBookings(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) (int, error) {
	return graph.QueryPriorBookings(ctx, db, tenantSlug, consumerID, providerID)
}

func (productionQuerier) QuerySessionStats(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) (*graph.SessionStats, error) {
	return graph.QuerySessionStats(ctx, db, tenantSlug, consumerID, providerID)
}

func (productionQuerier) QueryPreferenceMatches(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) ([]string, error) {
	return graph.QueryPreferenceMatches(ctx, db, tenantSlug, consumerID, providerID)
}

func (productionQuerier) QueryOrgOverlap(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) (int, error) {
	return graph.QueryOrgOverlap(ctx, db, tenantSlug, consumerID, providerID)
}

func (productionQuerier) QueryFlagCount(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) (int, error) {
	return graph.QueryFlagCount(ctx, db, tenantSlug, consumerID, providerID)
}

// Options tunes one Enrich call. Zero value is the pinned contract:
// 750ms whole-call budget, 150ms per-query bound, production helpers,
// no override.
type Options struct {
	// TraversalTimeout overrides TraversalTimeout (tests only — the
	// contract value is the const).
	TraversalTimeout time.Duration
	// StatementTimeout overrides StatementTimeout (tests only).
	StatementTimeout time.Duration
	// GraphNameOverride, when non-empty, must equal the
	// TenantContext-derived graph name or Enrich fails closed with
	// ErrGraphNameOverrideRejected. There is no parameter that selects
	// another tenant's graph — the override exists only so an override
	// attempt is rejected loudly instead of silently ignored.
	GraphNameOverride string
	// Querier substitutes the traversal backend (tests only).
	Querier Querier
	// Resolver resolves the authenticated tenant id into the tenant
	// row's slug (TKT-291). It is REQUIRED in production: without it
	// the module cannot name the tenant's graph, and the call degrades
	// to the rubric-only fallback instead of addressing a
	// graph_tenant_<uuid> that does not exist.
	Resolver ScopeResolver
}

func (o Options) traversalTimeout() time.Duration {
	if o.TraversalTimeout > 0 {
		return o.TraversalTimeout
	}
	return TraversalTimeout
}

func (o Options) statementTimeout() time.Duration {
	if o.StatementTimeout > 0 {
		return o.StatementTimeout
	}
	return StatementTimeout
}

func (o Options) querier() Querier {
	if o.Querier != nil {
		return o.Querier
	}
	return productionQuerier{}
}

// resolveScope derives the traversal scope from the authenticated
// TenantContext and the injected ScopeResolver.
//
// The ctx carries the authenticated tenant id — the id the resolver is
// asked to resolve — and the resolver answers with the tenant ROW. The
// row's SLUG is what names the per-tenant graph and what every
// tenant_id predicate carries (TKT-291); the row's UUID never names a
// resource.
//
// Outcomes:
//   - the missing-context case is ErrNoTenantContext: a caller bug, and
//     it is loud;
//   - an unresolvable scope (no resolver, a resolver error, an empty
//     slug) is ErrTenantScopeUnresolved: a degradation, and the caller
//     answers with the rubric-only fallback;
//   - an override attempt is ErrGraphNameOverrideRejected: a caller bug,
//     and it is loud.
func resolveScope(ctx context.Context, resolver ScopeResolver, graphNameOverride string) (tenantSlug, graphName string, err error) {
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil || tc.TenantID == "" {
		return "", "", ErrNoTenantContext
	}
	if resolver == nil {
		return "", "", fmt.Errorf("%w: no scope resolver configured", ErrTenantScopeUnresolved)
	}
	scope, err := resolver(ctx, tc.TenantID)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrTenantScopeUnresolved, err)
	}
	if scope.Slug == "" {
		return "", "", fmt.Errorf("%w: resolved tenant row carries no slug", ErrTenantScopeUnresolved)
	}
	want := graph.GraphName(scope.Slug)
	if graphNameOverride != "" && graphNameOverride != want {
		return "", "", fmt.Errorf("%w: got %q", ErrGraphNameOverrideRejected, graphNameOverride)
	}
	return scope.Slug, want, nil
}

// ResolveGraphName is the exported scope probe: the named graph for the
// authenticated tenant, or a fail-closed error. The traversal path uses
// resolveScope; this export exists for the regression tests and for
// operators asserting the binding without running a traversal.
//
// The resolver is an argument because a package-level function cannot
// receive an injected seam (TKT-291): the graph name is derived from the
// tenant ROW's slug, and the row is only reachable through the seam.
func ResolveGraphName(ctx context.Context, resolver ScopeResolver) (string, error) {
	_, name, err := resolveScope(ctx, resolver, "")
	return name, err
}

// vertexPattern matches a labeled Cypher vertex pattern with its
// property map: (alias:Label {props}). Anonymous patterns and function
// calls (count(b), max(s.ended_at)) carry no :Label and never match.
var vertexPattern = regexp.MustCompile(`\([A-Za-z0-9_]+:[A-Za-z][A-Za-z0-9_]*(\s*\{[^{}]*\})?\)`)

// edgePattern matches a labeled Cypher edge pattern with its property
// map: [alias:Label {props}].
var edgePattern = regexp.MustCompile(`\[([A-Za-z0-9_]*):([A-Za-z][A-Za-z0-9_]*)(\s*\{[^{}]*\})?\]`)

// validateTraversalQuery asserts the tenant-isolation shape of one
// traversal read: the query must be a cypher() call, and EVERY labeled
// vertex pattern and EVERY labeled edge pattern must carry a tenant_id
// predicate. It is the shared assertion core for the AC3 capture tests,
// which run it over the real helper SQL (captured via a stub driver, no
// venue needed) plus planted unpredicated variants that MUST be
// rejected — remove one predicate from production SQL and the tests go
// red (mutation-style, SEC-A4).
func validateTraversalQuery(query string) error {
	start := strings.Index(query, "$$")
	end := strings.LastIndex(query, "$$")
	if start < 0 || end <= start {
		return fmt.Errorf("enrich: traversal query is not a cypher() read")
	}
	body := query[start+2 : end]

	vertices := vertexPattern.FindAllString(body, -1)
	if len(vertices) == 0 {
		return fmt.Errorf("enrich: traversal query has no labeled vertex read")
	}
	for _, v := range vertices {
		if !strings.Contains(v, "tenant_id") {
			return fmt.Errorf("enrich: vertex read missing tenant_id predicate: %s", v)
		}
	}

	edges := edgePattern.FindAllString(body, -1)
	if len(edges) == 0 {
		return fmt.Errorf("enrich: traversal query has no labeled edge read")
	}
	for _, e := range edges {
		if !strings.Contains(e, "tenant_id") {
			return fmt.Errorf("enrich: edge read missing tenant_id predicate: %s", e)
		}
	}
	return nil
}

// scoreRelation composes raw relation facts into the v1 affinity score.
// Flagged candidates and signal-free candidates both score zero with
// HasSignal=false — the row is kept either way (candidates are never
// dropped here); only HasSignal=true rows carry affinity into ranking.
// Weights are v1 module defaults, versioned with ModuleVersion; the
// rubric stage owns final weighting.
func scoreRelation(priorBookings, prefMatches, orgOverlap int, avgRating float64, flagged bool) (float64, bool) {
	if flagged {
		return 0, false
	}
	if priorBookings == 0 && prefMatches == 0 && orgOverlap == 0 && avgRating == 0 {
		return 0, false
	}
	capped := func(n int) float64 {
		if n > 5 {
			n = 5
		}
		return float64(n) / 5
	}
	rating := avgRating / 5
	if rating < 0 {
		rating = 0
	}
	if rating > 1 {
		rating = 1
	}
	score := 0.35*capped(priorBookings) + 0.25*capped(prefMatches) + 0.20*capped(orgOverlap) + 0.20*rating
	if score > 1 {
		score = 1
	}
	return score, true
}

// DegradedBeyondThreshold reports whether continuous fallback
// degradation has crossed the PROPOSED DegradedThresholdS bound — subtle
// notice below, explicit banner plus ops alert beyond (ADR-018a Deferred
// row 5). The bound itself stands verify until product confirms; this
// predicate only makes the notice shape implementable.
func DegradedBeyondThreshold(degradedFor time.Duration) bool {
	return degradedFor.Seconds() >= DegradedThresholdS
}

// fallbackResult builds the rubric-only result: neutral features for the
// call's candidates (rows kept, no affinity), the single-valued flag,
// and the opaque rubric version. Fires only on an actually-dropped
// affinity signal — callers never invoke it for neutral-score rows.
func fallbackResult(candidates []Candidate, rubricVersion string) *Result {
	features := make([]RelationFeatures, 0, len(candidates))
	for _, c := range candidates {
		features = append(features, RelationFeatures{ProviderID: c.ProviderID})
	}
	return &Result{
		Features:      features,
		Fallback:      true,
		Degraded:      []string{DegradedFlag},
		RubricVersion: rubricVersion,
		ModuleVersion: ModuleVersion,
	}
}

// Enrich computes per-candidate relation features for the
// availability-filtered candidate set. ctx must carry the authenticated
// *authz.TenantContext (see resolveScope); db is the traversal handle;
// consumerID is the Consumer vertex id; rubricVersion is opaque and is
// round-tripped untouched into Result (and from there into the audit
// record by the caller).
//
// Outcomes: full signal → Fallback=false with per-candidate features;
// graph absent (nil db), any helper error, an unresolvable tenant scope,
// or traversal-budget expiry → rubric-only fallback result with
// DegradedFlag set; missing tenant context or a graph-name override
// attempt → fail-closed error (never a fallback — those are caller bugs,
// not degradation).
func Enrich(ctx context.Context, db *bun.DB, consumerID string, candidates []Candidate, rubricVersion string, opts Options) (*Result, error) {
	tenantSlug, _, err := resolveScope(ctx, opts.Resolver, opts.GraphNameOverride)
	if err != nil {
		// An unresolvable scope is a DEGRADATION: the module cannot
		// name the tenant's graph, so it answers with the rubric-only
		// fallback and never with a graph_tenant_<uuid> name
		// (TKT-291). Every other failure here is a caller bug and stays
		// loud.
		if errors.Is(err, ErrTenantScopeUnresolved) {
			return fallbackResult(candidates, rubricVersion), nil
		}
		return nil, err
	}
	if db == nil {
		return fallbackResult(candidates, rubricVersion), nil
	}
	if ctx.Err() != nil {
		return fallbackResult(candidates, rubricVersion), nil
	}

	traversalCtx, cancel := context.WithTimeout(ctx, opts.traversalTimeout())
	defer cancel()

	q := opts.querier()
	perQuery := opts.statementTimeout()

	features := make([]RelationFeatures, len(candidates))
	failed := make(chan struct{}, 1)
	var wg sync.WaitGroup
	sem := make(chan struct{}, MaxCandidates)

	for i, c := range candidates {
		// A pre-cancelled traversal degrades immediately instead of
		// fanning out calls that cannot succeed.
		if traversalCtx.Err() != nil {
			return fallbackResult(candidates, rubricVersion), nil
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, providerID string) {
			defer wg.Done()
			defer func() { <-sem }()
			f, ok := enrichOne(traversalCtx, q, db, tenantSlug, consumerID, providerID, perQuery)
			if !ok {
				select {
				case failed <- struct{}{}:
				default:
				}
				return
			}
			features[i] = f
		}(i, c.ProviderID)
	}
	wg.Wait()

	select {
	case <-failed:
		return fallbackResult(candidates, rubricVersion), nil
	default:
	}

	if traversalCtx.Err() != nil {
		return fallbackResult(candidates, rubricVersion), nil
	}
	return &Result{
		Features:      features,
		Fallback:      false,
		Degraded:      nil,
		RubricVersion: rubricVersion,
		ModuleVersion: ModuleVersion,
	}, nil
}

// enrichOne runs the five helper reads for one candidate. Each read
// carries the tenant ROW's slug (vertex AND edge predicates live in the
// helper SQL — asserted by the AC3 capture tests) under its own per-query
// bound. ok=false means the candidate's signal is incomplete: graph
// unavailable, per-query bound exceeded, or traversal cancelled.
func enrichOne(ctx context.Context, q Querier, db *bun.DB, tenantSlug, consumerID, providerID string, perQuery time.Duration) (RelationFeatures, bool) {
	f := RelationFeatures{ProviderID: providerID}

	callCtx, cancel := context.WithTimeout(ctx, perQuery)
	prior, err := q.QueryPriorBookings(callCtx, db, tenantSlug, consumerID, providerID)
	cancel()
	if err != nil {
		return RelationFeatures{ProviderID: providerID}, false
	}
	f.PriorBookings = prior

	callCtx, cancel = context.WithTimeout(ctx, perQuery)
	stats, err := q.QuerySessionStats(callCtx, db, tenantSlug, consumerID, providerID)
	cancel()
	if err != nil {
		return RelationFeatures{ProviderID: providerID}, false
	}
	if stats != nil {
		f.LastSession = stats.LastSession
		f.AvgRating = stats.AvgRating
	}

	callCtx, cancel = context.WithTimeout(ctx, perQuery)
	prefs, err := q.QueryPreferenceMatches(callCtx, db, tenantSlug, consumerID, providerID)
	cancel()
	if err != nil {
		return RelationFeatures{ProviderID: providerID}, false
	}
	f.PreferenceMatches = prefs

	callCtx, cancel = context.WithTimeout(ctx, perQuery)
	overlap, err := q.QueryOrgOverlap(callCtx, db, tenantSlug, consumerID, providerID)
	cancel()
	if err != nil {
		return RelationFeatures{ProviderID: providerID}, false
	}
	f.OrgOverlap = overlap

	callCtx, cancel = context.WithTimeout(ctx, perQuery)
	flags, err := q.QueryFlagCount(callCtx, db, tenantSlug, consumerID, providerID)
	cancel()
	if err != nil {
		return RelationFeatures{ProviderID: providerID}, false
	}
	f.FlagCount = flags
	f.Flagged = flags > 0

	f.RelationScore, f.HasSignal = scoreRelation(f.PriorBookings, len(f.PreferenceMatches), f.OrgOverlap, f.AvgRating, f.Flagged)
	return f, true
}
