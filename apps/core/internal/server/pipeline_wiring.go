package server

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/observability"
	"github.com/csprng/core/internal/pipeline"
	"github.com/csprng/core/internal/ranking"
	"github.com/csprng/core/internal/schedule"
	"github.com/uptrace/bun"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// searchNotPermitted is the SINGLE caller-visible denial reason on the
// composed Search path.
//
// ADR-018b:47 requires one opaque indicator for every denial cause —
// "role insufficient" and "tenant visibility denied" must be
// indistinguishable to the caller, or the reason string becomes a free
// oracle. The literal is the ADR's own.
//
// It is used at ALL FIVE denial sites of the composed path: the
// interceptor's deny builder (jwt_tenant_interceptor.go), the handler's
// missing-tenant-context denial (below), the rate-limit-charge
// rejection, the authz gate's denial, and the gate's
// failed-scope-resolution path. The gRPC status code is
// codes.Unauthenticated at every one of them.
//
// The CAUSE of a denial is never in the status message and never in the
// details: it goes to the server log only (authLogWarn), and never
// carries the token.
//
// There is NO end-user oracle: the gateway collapses UNAUTHENTICATED and
// PERMISSION_DENIED to one HTTP 401 with the envelope code
// `invalid_or_expired` and the message `Authentication failed`, so this
// string never reaches an HTTP client.
const searchNotPermitted = "search not permitted"

// ---------------------------------------------------------------------------
// TKT-106p: Composed Search pipeline wiring
// ---------------------------------------------------------------------------
//
// The composed Search RPC is the production entry point for the AI search
// pipeline. It runs the full composed path:
//
//	Stage 4: semantic retrieval  → Retriever.Retrieve (the server itself)
//	Stage 5: availability filter  → AvailabilityFilter.Filter (schedule.Engine)
//	Stage 6: graph enrichment    → in-process enrich.Enrich
//	Stage 7: rubric ranking      → ranking.Rank
//
// The production constructor (NewComposedSearchPipeline) instantiates
// pipeline.Orchestrator with the real seams — no mocks on the composed path.

// NewComposedSearchPipeline builds the production pipeline.Orchestrator
// for the composed Search RPC.
//
// The retriever is the SemanticRetrievalGRPCServer itself (Stage 4 — the
// server's Retrieve method is the ANN entry point). The engine is the
// schedule availability filter (Stage 5). The tenantDBOpener supplies the
// tenant-scoped traversal handle for Stage 6 (enrichment).
//
// The observability seams (Logger, Tracer, Metrics) are read from the
// retriever and threaded into the orchestrator, so a production wiring
// that sets them on the server gets per-stage boundary records, spans,
// and metrics without any further change here. A nil seam is tolerated:
// the orchestrator runs silently rather than failing a search.
//
// This is the single production constructor — the wiring bar must drive
// the real orchestrator, not a mock.
func NewComposedSearchPipeline(
	retriever *SemanticRetrievalGRPCServer,
	engine *schedule.Engine,
	tenantDBOpener func(string) (*bun.DB, error),
) *pipeline.Orchestrator {
	return &pipeline.Orchestrator{
		Retriever:      retriever,
		Availability:   engine,
		TenantDBOpener: tenantDBOpener,
		Logger:         retriever.Logger,
		Tracer:         retriever.Tracer,
		Metrics:        retriever.Metrics,
	}
}

// Search implements the SemanticRetrieval.Search RPC (TKT-106p),
// REORDERED by ADR-018b (TKT-106y).
//
// ADR-018b moves the discovery request path from N→P→G→N to
// N→G→P→G→N: G decides FIRST, G asks P for the query embedding, and G
// runs the ANN and the remaining stages in-process. The request carries
// the envelope and top_n — a caller-chosen tenant field is forbidden;
// the tenant is derived from the verified session context.
//
// The handler, in this order:
//
//  1. Validates the request shape (non-nil, required fields present)
//  2. Validates the session/tenant context — the ONLY tenant source
//  3. The rate-limit charge SEAM (TKT-281 owns the charge; this ticket
//     only exposes the seam and orders the gate AFTER it, because a
//     charge placed after the gate makes every denied probe free)
//  4. The authz gate: resolve the tenant scope through the
//     ScopeResolver seam, then assert it against the verified tenant id
//  5. The G→P EmbedQuery hop, under the pinned deadline, with the
//     caller's bearer forwarded verbatim
//  6. Opens the tenant-scoped DB for the schedule engine (Stage 5) and
//     the audit writer (Stage 8)
//  7. Runs the orchestrator (Stages 4→7 in order) — Stage 4's ANN is
//     IN-PROCESS (the orchestrator calls o.Retriever.Retrieve)
//  8. Maps the orchestrator result to the gRPC response
//
// THE DEGRADED PATH: when the G→P hop fails — the deadline expires, P is
// absent, P is unreachable — the handler returns an EMPTY ranked set
// with degraded=true and a notice that NAMES the degradation. It never
// hangs and never returns an error for a missing P.
//
// THE MODEL STAMP and the EMBEDDING both come from the EmbedQuery
// RESPONSE (ADR-035 Option G: the client's vector is retired; P is the
// AI authority). The caller's stamp is not read.
//
// Errors from the orchestrator are returned directly (not wrapped in a
// status.Error) so callers can inspect the pipeline.StageError envelope
// via errors.As.
func (s *SemanticRetrievalGRPCServer) Search(ctx context.Context, req *searchv1.SearchRequest) (*searchv1.SearchResponse, error) {
	if s == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if req == nil {
		logCoreExit("search.Search", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusInvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	// Get tenant from context — the ONLY tenant source.
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil || tc.TenantID == "" {
		// TenantContextFrom reports presence, not failure — there is no
		// error to carry, so the two rejection modes are distinguished by
		// the predicates themselves: no context at all, or a context whose
		// tenant id is empty.
		authLogWarn("search: missing tenant context",
			zap.Bool("context_present", ok),
			zap.Bool("tenant_id_present", tc != nil && tc.TenantID != ""))
		return nil, status.Error(codes.Unauthenticated, searchNotPermitted)
	}
	tenantID := tc.TenantID

	// (3) The rate-limit charge SEAM (TKT-281 owns the charge; this
	// ticket exposes the seam and orders the gate AFTER it — condition
	// F1: a charge placed after the gate makes every denied probe free).
	// A nil seam means "no charge configured", which is the tree's
	// pre-reorder state (the discovery path carries no rate-limit
	// control in any runtime — ADR-018b Amendment 1's M4).
	if s.RateLimitCharge != nil {
		if err := s.RateLimitCharge(ctx, *tc); err != nil {
			authLogWarn("composed search: rate-limit charge rejected",
				zap.String("tenant_id", tenantID),
				zap.Error(err))
			return nil, status.Error(codes.Unauthenticated, searchNotPermitted)
		}
	}

	// (4) The authz gate (TKT-106y, ADR-018b). The gate decides
	// BEFORE the embedding hop: a denied search must skip P's embedding
	// work entirely (ADR-018b:15).
	//
	// The scope is resolved FIRST and asserted SECOND. A resolution
	// failure — including a nil resolver — is a DENIAL, never an allow.
	scope, err := s.resolveTenantScope(ctx, tenantID)
	if err != nil {
		authLogWarn("composed search: authz gate denied — tenant scope unresolved",
			zap.String("tenant_id", tenantID),
			zap.Error(err))
		return nil, status.Error(codes.Unauthenticated, searchNotPermitted)
	}
	decision, gateErr := ranking.SearchGate(ctx, *tc, ranking.GateRequest{
		Envelope: req.GetEnvelope(),
		TopN:     req.GetTopN(),
		Scope:    scope,
	})
	if gateErr != nil || !decision.Allowed {
		// The cause is INTERNAL-ONLY: it goes to the log for audit and
		// never to the caller, whose denial reason is the single opaque
		// value (ADR-018b:47).
		authLogWarn("composed search: authz gate denied",
			zap.String("tenant_id", tenantID),
			zap.String("cause", decision.Cause),
			zap.String("resolved_scope_id", scope.ID.String()),
			zap.String("resolved_schema", scope.SchemaName),
			zap.Error(gateErr))
		// The deny-path record (TKT-106v): EXACTLY ONE record per gate
		// denial, written through the seam, carrying the verified tenant
		// id and the specific internal cause. A nil seam is a no-op —
		// never a panic, never a search failure.
		if s.DenyPathRecorder != nil {
			s.DenyPathRecorder(ctx, tenantID, decision.Cause)
		}
		return nil, status.Error(codes.Unauthenticated, searchNotPermitted)
	}

	// (5) The G→P embed hop, under the pinned deadline. A failure here
	// is the DEGRADED path: an empty ranked set, degraded=true, and a
	// notice that names the degradation.
	embedding, modelVersion, embedErr := s.embedQuery(ctx, req)
	if embedErr != nil {
		authLogWarn("composed search: embedding hop degraded",
			zap.String("tenant_id", tenantID),
			zap.Error(embedErr))
		return degradedSearchResponse(req.GetRubricVersion(), embeddingDegradedNotice), nil
	}

	// (6) Open tenant DB for the schedule engine (Stage 5) and the
	// audit writer (Stage 8). If this fails, the engine degrades
	// gracefully (returns all candidates with degraded=true), so we log
	// and continue rather than failing.
	//
	// The open happens AFTER the gate and AFTER the embed hop, so a
	// denied or a degraded search never pays for it.
	var tdb *bun.DB
	if s.TenantDBOpener != nil {
		var err error
		tdb, err = s.TenantDBOpener(tenantID)
		if err != nil {
			authLogWarn("composed search: tenant db open failed",
				zap.String("tenant_id", tenantID),
				zap.Error(err))
		}
	}
	if tdb != nil {
		defer tdb.Close()
	}

	// Create the schedule engine (Stage 5).
	// A nil DB is retained by BunStore and fails closed on use (returns
	// ErrStoreUnavailable), which the engine catches and degrades.
	//
	// The store resolves the tenant's schema through the request's ONE
	// tenant-scope resolution — the authz gate's (TKT-291). The closure
	// hands the gate's row back to the store, so the schema name the
	// store reads is the ROW's own value and is never derived from the
	// authenticated tenant id.
	bunStore := availability.NewBunStore(tdb, requestScopeResolver(scope, tenantID))
	engine := schedule.NewEngine(bunStore)

	// Create the orchestrator via the production constructor.
	orchestrator := NewComposedSearchPipeline(s, engine, s.TenantDBOpener)
	// Stage 6 reads the same tenant row through the same seam: the
	// enrichment path names the tenant's per-tenant graph and stamps
	// every Cypher tenant_id predicate with the tenant's SLUG.
	orchestrator.EnrichOptions.Resolver = requestScopeResolver(scope, tenantID)

	// Build the pipeline request from the gRPC request AND the embed
	// hop's response.
	// Neither tenant nor consumer identity is set here — the orchestrator
	// derives both from the authenticated context. The embedding and the
	// model stamp are the RESPONSE's (ADR-035 Option G), never the
	// caller's.
	pipelineReq := pipeline.Request{
		Envelope:      req.GetEnvelope(),
		Embedding:     embedding,
		ModelVersion:  modelVersion,
		TopN:          req.GetTopN(),
		RubricVersion: req.GetRubricVersion(),
	}

	// (7) Run the orchestrator (Stages 4→7). Stage 4's ANN is
	// IN-PROCESS: the orchestrator calls o.Retriever.Retrieve.
	result, err := orchestrator.Run(ctx, pipelineReq)
	if err != nil {
		return nil, err
	}

	// Stage 8 — audit + encrypted delivery. The audit record is emitted
	// best-effort: a failed write is logged and swallowed, never blocking
	// the result (search-pipeline.md §2.1, Stage 8 failure mode). The
	// encrypted delivery fires only when a gateway seam is configured;
	// the composed gRPC path has none, so the response travels over gRPC.
	s.emitStage8Audit(ctx, tdb, result, pipelineReq, tenantID)

	// (8) Build the gRPC response from the orchestrator result.
	resp := buildSearchResponse(result)

	authLogInfo("composed search: completed",
		zap.String("tenant_id", tenantID),
		zap.Int("candidates_in", int(resp.CandidateCountIn)),
		zap.Int("candidates_out", int(resp.CandidateCountOut)),
		zap.Bool("degraded", resp.Degraded),
		zap.Bool("graph_fallback", resp.GraphFallback),
	)

	return resp, nil
}

// ---------------------------------------------------------------------------
// The G→P embed hop, the deadline, the degraded path, the scope seam
// ---------------------------------------------------------------------------

// The G→P deadline (TKT-106y).
//
// The CEILING is a contract fact pinned by TKT-106t: the G→P deadline
// MUST NOT exceed 500 ms. The VALUE is this ticket's, and it is
// recorded in TKT-106y's decision log.
//
// The value is 250 ms: half the ceiling, which leaves the composed
// server-side budget (250 embed + 300 ANN + 150 availability + 200
// enrichment + 100 ranking + 100 audit) at ~1.1 s — inside the ~1.5–2.0 s
// end-to-end target of search-pipeline.md §2.2 and far inside ADR-018's
// unchanged 5 s threshold — while still leaving an order of magnitude of
// headroom over a warm bge-base-en-v1.5 inference, so the degraded path
// fires on a genuinely degraded or hung P rather than on a healthy one.
const (
	// DefaultEmbedQueryDeadline is the pinned G→P deadline value.
	DefaultEmbedQueryDeadline = 250 * time.Millisecond

	// MaxEmbedQueryDeadline is the ceiling TKT-106t pins. A configured
	// deadline above it is CLAMPED, never honoured: the ceiling is a
	// contract fact and no configuration may exceed it.
	MaxEmbedQueryDeadline = 500 * time.Millisecond
)

// The consumer-facing notices of the degraded paths.
//
// The COPY is owned by product/ui-ux under the TKT-098 glossary; what
// this ticket owns is the CONTRACT: a notice that is non-empty AND
// names the degradation it reports. A generic placeholder ("results may
// be incomplete") would not name either degradation, so it is not an
// acceptable value.
const (
	// embeddingDegradedNotice names the G→P degradation: the embedding
	// hop was unavailable or timed out.
	embeddingDegradedNotice = "embedding service unavailable or timed out; returning no results"

	// embeddingUnusableNotice names the other embedding degradation: P
	// answered, but with a response the pipeline cannot use.
	embeddingUnusableNotice = "embedding service returned an unusable response; returning no results"

	// availabilityDegradedNotice names the availability degradation. It
	// is the fallback for a stage that degraded WITHOUT saying why; the
	// stage's own notice is preferred whenever it carries one.
	availabilityDegradedNotice = "availability data unavailable; returning degraded results"
)

// errNoScopeResolver is the fail-closed cause for a missing scope seam.
var errNoScopeResolver = errors.New("server: no tenant scope resolver is configured")

// requestScopeResolver is the REQUEST's tenant-scope seam: it hands the
// request's ONE resolution — the authz gate's — to the consumers that
// need the tenant's row (TKT-291).
//
// The row is the authority: its SchemaName and Slug are used verbatim by
// the consumers, and no consumer re-derives a name from the tenant id.
// The closure refuses a request for a DIFFERENT tenant than the one the
// gate resolved, so a consumer cannot be pointed at another tenant's
// resources; the refusal is fail-closed at the consumer (the store's
// ErrStoreUnavailable, the enrichment module's rubric-only fallback).
func requestScopeResolver(scope authz.TenantResolution, tenantID string) func(ctx context.Context, tenantID string) (authz.TenantResolution, error) {
	return func(_ context.Context, requested string) (authz.TenantResolution, error) {
		if requested != "" && requested != tenantID {
			return authz.TenantResolution{}, errors.New("server: tenant scope mismatch")
		}
		return scope, nil
	}
}

// embedQueryDeadline returns the effective G→P deadline: the configured
// value when one is set, the pinned default otherwise, CLAMPED to the
// ceiling.
func (s *SemanticRetrievalGRPCServer) embedQueryDeadline() time.Duration {
	deadline := s.EmbedQueryDeadline
	if deadline <= 0 {
		deadline = DefaultEmbedQueryDeadline
	}
	if deadline > MaxEmbedQueryDeadline {
		return MaxEmbedQueryDeadline
	}
	return deadline
}

// resolveTenantScope resolves the verified tenant id into the tenant
// scope the search will run under.
//
// A NIL resolver is a DENIAL (fail-closed): the gate's assertion has
// nothing to assert against, and a gate that allows when it cannot see
// the scope is not a gate. The same is true of a resolution error.
func (s *SemanticRetrievalGRPCServer) resolveTenantScope(ctx context.Context, tenantID string) (authz.TenantResolution, error) {
	if s.ScopeResolver == nil {
		return authz.TenantResolution{}, errNoScopeResolver
	}
	return s.ScopeResolver(ctx, tenantID)
}

// embedQuery performs the G→P EmbedQuery hop under the pinned deadline.
//
// The caller's bearer is forwarded VERBATIM in the `authorization` gRPC
// metadata: byte-identical to the value that arrived, never re-encoded
// and never re-derived. The bearer IS the tenant assertion G forwards
// (the request body carries no tenant field — the landed proto's
// envelope-only shape), and P validates it independently.
//
// The deadline applies to THIS call only, never to the whole search.
func (s *SemanticRetrievalGRPCServer) embedQuery(ctx context.Context, req *searchv1.SearchRequest) ([]float32, string, error) {
	if s.EmbeddingClient == nil {
		// P is not configured. That is a DEGRADATION, not a panic and
		// not a startup failure.
		return nil, "", errors.New("embedding client is not configured")
	}

	embedCtx, cancel := context.WithTimeout(ctx, s.embedQueryDeadline())
	defer cancel()

	if bearer := inboundBearer(ctx); bearer != "" {
		embedCtx = metadata.AppendToOutgoingContext(embedCtx, grpcAuthorizationMDKey, bearer)
	} else {
		// The interceptor denies a missing bearer before the handler
		// runs, so this is reachable only by a direct call. P validates
		// the bearer independently and denies it too; the search then
		// degrades rather than reaching an unauthenticated hop.
		authLogWarn("composed search: no inbound bearer to forward to the embedding service")
	}

	resp, err := s.EmbeddingClient.EmbedQuery(embedCtx, &searchv1.EmbedQueryRequest{
		Envelope: req.GetEnvelope(),
	})
	if err != nil {
		return nil, "", err
	}
	if resp == nil {
		return nil, "", errors.New("embedding service returned no response")
	}
	embedding := resp.GetEmbedding()
	if len(embedding) == 0 {
		return nil, "", errors.New("embedding service returned an empty embedding")
	}
	modelVersion := strings.TrimSpace(resp.GetModelVersion())
	if modelVersion == "" {
		return nil, "", errors.New("embedding service returned no model version")
	}
	return embedding, modelVersion, nil
}

// inboundBearer returns the caller's `authorization` header VALUE,
// verbatim — the whole "Bearer <token>" string as it arrived. It is
// never re-parsed, re-encoded or re-derived.
func inboundBearer(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	values := md.Get(grpcAuthorizationMDKey)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// degradedSearchResponse builds the response of the DEGRADED path: an
// empty ranked set, degraded=true, and a notice that names the
// degradation.
//
// The empty set is the point: a degraded search must not look like a
// search that found nothing, and it must not look like a search that
// found something either.
func degradedSearchResponse(rubricVersion, notice string) *searchv1.SearchResponse {
	return &searchv1.SearchResponse{
		Ranked:            []*searchv1.RankedCandidate{},
		CandidateCountIn:  0,
		CandidateCountOut: 0,
		RubricVersion:     rubricVersion,
		Degraded:          true,
		Notice:            notice,
	}
}

// buildSearchResponse maps the orchestrator result to the gRPC response.
//
// The degraded flag and the notice come from the AVAILABILITY stage
// (result.Availability.Degraded / result.Availability.Notice), so BOTH
// degraded causes of the composed path — the availability stage's own
// degradation and the G→P hop's — carry the pair: degraded=true AND a
// non-empty notice that names the degradation.
//
// The notice is non-empty EXACTLY when degraded is true (the proto's
// bicondical): the availability stage also sets a notice for the
// ordinary "no matching slots" case, which is not a degradation, and
// that notice is not surfaced as one.
//
// The row's DISPLAY NAME and its BOOKABLE SLOTS are joined here, at the
// transport-mapping seam — the one function that composes two stages'
// outputs. Both joins are plain string lookups on ONE key domain: the
// candidate's provider id, verbatim. Neither is re-formatted, re-cased
// or re-parsed, because a mismatch here is a SILENT empty slot list,
// not an error.
func buildSearchResponse(result *pipeline.Result) *searchv1.SearchResponse {
	resp := &searchv1.SearchResponse{
		Ranked:        []*searchv1.RankedCandidate{},
		Degraded:      false,
		GraphFallback: false,
	}
	if result == nil {
		return resp
	}

	var ranked []ranking.RankedCandidate
	if result.Ranking != nil {
		ranked = result.Ranking.Ranked
	}
	resp.Ranked = make([]*searchv1.RankedCandidate, 0, len(ranked))
	resp.CandidateCountIn = int32(len(result.Retrieval.GetCandidates()))
	resp.CandidateCountOut = int32(len(ranked))
	if result.Ranking != nil {
		resp.RubricVersion = result.Ranking.Audit.RubricVersion
	}
	if result.Enrichment != nil {
		resp.GraphFallback = result.Enrichment.Fallback
	}

	// The display name's owner is Stage 4, whose candidate set is a
	// SUPERSET of the survivors — so a survivor's name cannot be missing.
	displayNames := make(map[string]string, len(result.Retrieval.GetCandidates()))
	for _, candidate := range result.Retrieval.GetCandidates() {
		if candidate == nil || candidate.ProviderId == "" {
			continue
		}
		displayNames[candidate.ProviderId] = candidate.DisplayName
	}

	for i, rc := range ranked {
		state, slots, slotCount := rankedAvailability(result.Availability, rc.ProviderID)
		resp.Ranked = append(resp.Ranked, &searchv1.RankedCandidate{
			ProviderId:        rc.ProviderID,
			DisplayName:       displayNames[rc.ProviderID],
			FinalScore:        rc.FinalScore,
			SemanticScore:     rc.SemanticScore,
			Rank:              int32(i + 1),
			Slots:             slots,
			AvailabilityState: state,
			SlotCount:         slotCount,
		})
	}

	if result.Availability != nil && result.Availability.Degraded {
		resp.Degraded = true
		resp.Notice = strings.TrimSpace(result.Availability.Notice)
		if resp.Notice == "" {
			resp.Notice = availabilityDegradedNotice
		}
	}

	return resp
}

// MaxSlotsPerCard bounds the number of bookable slots ONE ranked row
// carries on the wire.
//
// It is a WIRE bound, not a semantic claim: the row's slot_count reports
// the total, so a capped row never claims "these are all the slots".
const MaxSlotsPerCard = 5

// rankedAvailability resolves one ranked row's bookable-availability
// state, its slots and its slot count.
//
// It is the SINGLE owner of the state table:
//
//	availability == nil           → UNKNOWN,    no slots, count 0
//	availability.Degraded == true → UNKNOWN,    no slots, count 0
//	≥ 1 bookable slot              → AVAILABLE,  the first MaxSlotsPerCard, earliest first
//	0 bookable slots               → UNAVAILABLE, no slots, count 0
//
// UNKNOWN and UNAVAILABLE are DIFFERENT facts and are never conflated:
// UNKNOWN is an absence of evidence (availability could not be read, so
// no slot was verified for this row or any other), and UNAVAILABLE is a
// verified negative (availability WAS read and there is nothing free).
// The degraded path returns before any slot is generated, which is why
// the first two rows are the same answer.
//
// The provider-id key is the candidate's provider id VERBATIM — the same
// string domain as ranking.RankedCandidate.ProviderID, because both come
// from Stage 4's one value.
//
// The instants cross the proto boundary as time.RFC3339Nano over the UTC
// instant — the same format core's HTTP consumer availability path
// emits, so the two surfaces cannot drift.
func rankedAvailability(avail *schedule.FilterResult, providerID string) (searchv1.AvailabilityState, []*searchv1.TimeSlot, int32) {
	if avail == nil || avail.Degraded {
		return searchv1.AvailabilityState_AVAILABILITY_STATE_UNKNOWN, nil, 0
	}
	bookable := avail.Slots[providerID]
	if len(bookable) == 0 {
		return searchv1.AvailabilityState_AVAILABILITY_STATE_UNAVAILABLE, nil, 0
	}
	total := int32(len(bookable))
	capped := bookable
	if len(capped) > MaxSlotsPerCard {
		capped = capped[:MaxSlotsPerCard]
	}
	slots := make([]*searchv1.TimeSlot, 0, len(capped))
	for _, slot := range capped {
		slots = append(slots, &searchv1.TimeSlot{
			StartUtc: slot.Start.UTC().Format(time.RFC3339Nano),
			EndUtc:   slot.End.UTC().Format(time.RFC3339Nano),
		})
	}
	return searchv1.AvailabilityState_AVAILABILITY_STATE_AVAILABLE, slots, total
}

// emitStage8Audit writes the Stage 8 audit record and, when a gateway
// seam is configured, delivers the encrypted result envelope.
//
// The audit writer is constructed over the per-request schema-scoped
// handle (tdb), so the row lands in tenant.search_audit_log under the
// tenant's own schema. A nil tdb (DB open failed) means no writer, and
// EmitStageAudit logs the miss without blocking the result.
func (s *SemanticRetrievalGRPCServer) emitStage8Audit(
	ctx context.Context,
	tdb *bun.DB,
	result *pipeline.Result,
	pipelineReq pipeline.Request,
	tenantID string,
) {
	// Stage 8 audit record.
	var writer audit.SearchAuditWriter
	if tdb != nil {
		writer = audit.NewBunSearchAuditWriter(tdb)
	}

	rankedIds := make([]string, 0, len(result.Ranking.Ranked))
	for _, rc := range result.Ranking.Ranked {
		rankedIds = append(rankedIds, rc.ProviderID)
	}

	audit.EmitStageAudit(ctx, s.Logger, writer, audit.SearchAuditRecord{
		EnvelopeHash:      pipeline.EnvelopeHash(pipelineReq),
		StageName:         pipeline.StageBoundaryDelivery,
		CandidateCountIn:  len(result.Retrieval.GetCandidates()),
		CandidateCountOut: len(result.Ranking.Ranked),
		RubricVersion:     result.Ranking.Audit.RubricVersion,
		FinalRankedIds:    rankedIds,
	})

	// Stage 8 encrypted delivery (only when a gateway seam is configured).
	if s.Gateway == nil || len(s.SessionKey) == 0 {
		return
	}
	payload := observability.ResultPayload{
		TenantID:       tenantID,
		CandidateCount: len(result.Ranking.Ranked),
		Ranked:         make([]observability.RankedResult, 0, len(result.Ranking.Ranked)),
	}
	for i, rc := range result.Ranking.Ranked {
		payload.Ranked = append(payload.Ranked, observability.RankedResult{
			ProviderID:    rc.ProviderID,
			Rank:          i + 1,
			DegradedGraph: result.Enrichment.Fallback,
		})
	}
	if _, err := observability.Deliver(ctx, s.Gateway, observability.AESGCMBox{}, s.SessionKey, s.SessionKeyID, payload); err != nil {
		authLogWarn("composed search: delivery failed",
			zap.String("tenant_id", tenantID),
			zap.Error(err))
	}
}
