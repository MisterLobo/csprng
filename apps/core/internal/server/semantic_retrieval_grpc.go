package server

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/observability"
	"github.com/csprng/core/internal/schedule"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ---------------------------------------------------------------------------
// TKT-106j: SemanticRetrieval gRPC server (pgvector ANN)
// ---------------------------------------------------------------------------
//
// Contract (proto/csprng/search/v1/search.proto):
//
//	Retrieve(RetrieveRequest{envelope, int8_vector, model_version,
//	        tenant_id, top_n}) → RetrieveResponse{candidates,
//	        index_stale, fallback_used}
//
// The server receives ONLY {envelope, int8_vector, model_version} from the
// Python P runtime — zero free-form text crosses the wire (ADR-018 D2,
// search-pipeline.md Stage 4). The tenant_id is injected by the gateway
// from the verified JWT session, never from the request body.
//
// Tenant isolation is structural (schema-per-tenant): the tenant_id
// selects the schema, and the ANN query runs inside that schema. There
// is no post-filter — the schema IS the tenant predicate.
//
// Staleness: when the embedding model is upgraded, existing vectors are
// flagged is_stale=true. The server still serves them (with
// index_stale=true in the response) so the pipeline degrades gracefully.
//
// ANN unavailable → UNAVAILABLE error; the Python client handles lexical
// fallback (TKT-106b).

// SemanticRetrievalGRPCServer implements csprng.search.v1.SemanticRetrieval.
type SemanticRetrievalGRPCServer struct {
	searchv1.UnimplementedSemanticRetrievalServer

	// TenantDBOpener opens a tenant-schema-scoped *bun.DB for the given
	// tenant id. Required — a nil opener fails every call.
	TenantDBOpener func(tenantID string) (*bun.DB, error)

	// EmbeddingClient is the G→P embedding client (TKT-106y,
	// ADR-018b). It is the ONLY way the composed Search handler reaches
	// P, and it is a FIELD rather than a global or a literal so a test
	// can inject a stub that counts invocations and records the
	// metadata it received.
	//
	// A nil client is NOT a panic and NOT a startup failure: the
	// composed handler treats it as "P is not reachable" and takes the
	// degraded path (an empty ranked set, degraded=true, a notice that
	// names the degradation). The production wiring builds it from
	// configuration (config.AIGRPCURL) with a LAZY dial.
	EmbeddingClient searchv1.EmbeddingServiceClient

	// EmbedQueryDeadline bounds the G→P EmbedQuery call (TKT-106y).
	// Zero means DefaultEmbedQueryDeadline; a value above
	// MaxEmbedQueryDeadline is CLAMPED to it, because the ceiling is a
	// contract fact (TKT-106t) and no configuration may exceed it.
	//
	// The deadline applies to the EmbedQuery call ONLY — never to the
	// whole search.
	EmbedQueryDeadline time.Duration

	// ScopeResolver resolves the verified tenant id into the tenant
	// scope the search runs under (TKT-106y): the tenant directory's
	// own row, carrying the row's own id and schema name.
	//
	// It is the seam the authz gate's scope assertion reads. A NIL
	// resolver is a DENIAL (fail-closed) — never an allow — so every
	// fixture that expects a successful search must supply one.
	//
	// The production wiring builds it from the SAME tenant directory
	// the TenantDBOpener closure uses, so the gate and the
	// tenant-scoped read resolve through ONE directory.
	ScopeResolver func(ctx context.Context, tenantID string) (authz.TenantResolution, error)

	// RateLimitCharge is the seam at which TKT-281's discovery-path
	// rate-limit charge is taken (TKT-106y exposes the seam; TKT-281
	// owns the charge, the key, the thresholds and the policy, and its
	// charge does not exist yet).
	//
	// The composed Search handler calls it AFTER the session/tenant
	// validation and BEFORE the authz gate, because TKT-281's condition
	// F1 orders it that way: a charge placed AFTER the gate makes every
	// denied probe free.
	//
	// A nil seam means "no charge configured" — the pre-reorder state
	// of the tree, which carries no rate-limit control on the discovery
	// path at all (ADR-018b Amendment 1's M4). A non-nil error denies
	// the request.
	RateLimitCharge func(ctx context.Context, tc authz.TenantContext) error

	// DenyPathRecorder is the DENY-PATH WRITE SEAM (TKT-106v): the
	// composed Search handler calls it EXACTLY ONCE on the authz
	// gate's deny branch, BEFORE the deny response is returned,
	// carrying the verified tenant id and the gate's INTERNAL denial
	// cause.
	//
	// The cause never reaches the caller: the denial reason the caller
	// sees is the single opaque value ADR-018b:47 requires, and the
	// cause is recorded internally only.
	//
	// A nil seam is a NO-OP — never a panic, never a search failure.
	// The production wiring assigns it in server.RunWithDeps; a test
	// that counts deny-path records STUBS it.
	DenyPathRecorder func(ctx context.Context, tenantID, cause string)

	// TKT-106p: observability and audit seams (TKT-106f wiring). All are
	// optional; a nil seam suppresses that emission and never blocks a
	// search. They are set by the production wiring in server.RunWithDeps
	// and left nil in tests that do not exercise observability.

	// Logger receives per-stage boundary records and audit warnings.
	Logger *slog.Logger
	// Tracer starts one span per stage boundary.
	Tracer trace.Tracer
	// Metrics records per-stage latency and candidate counts, bucketed
	// by tenant_id.
	Metrics *observability.Metrics
	// Gateway receives the encrypted result envelope at Stage 8. Nil in
	// the composed gRPC path (the response travels over gRPC, not through
	// the N gateway routing boundary).
	Gateway observability.Gateway
	// SessionKey seals the result envelope at Stage 8. Required with
	// Gateway; a 32-byte L1 session key.
	SessionKey []byte
	// SessionKeyID is the log-safe key identifier for routing and
	// rotation tracking. Never key material.
	SessionKeyID string
}

// Retrieve implements the SemanticRetrieval.Retrieve RPC.
//
// Per ADR-035 Option G: the ANN query vector is a 768-dim float embedding
// computed server-side by P from the structured envelope. The client's
// 384-dim int8 vector is retired — no client-supplied vector crosses the edge.
func (s *SemanticRetrievalGRPCServer) Retrieve(ctx context.Context, req *searchv1.RetrieveRequest) (*searchv1.RetrieveResponse, error) {
	start := time.Now()
	if s == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if req == nil {
		logCoreExit("search.Retrieve", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusInvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	tenantID := strings.TrimSpace(req.GetTenantId())
	if tenantID == "" {
		return nil, status.Error(codes.InvalidArgument, "tenant_id is required")
	}
	if err := models.ValidateTenantID(tenantID); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid tenant_id")
	}

	embedding := req.GetEmbedding()
	if len(embedding) != EmbeddingDimension {
		return nil, status.Errorf(codes.InvalidArgument, "embedding must have %d floats, got %d", EmbeddingDimension, len(embedding))
	}

	modelVersion := strings.TrimSpace(req.GetModelVersion())
	if modelVersion == "" {
		return nil, status.Error(codes.InvalidArgument, "model_version is required")
	}

	topN := req.GetTopN()
	if topN <= 0 {
		topN = 10
	}
	if topN > 100 {
		topN = 100
	}

	// Open tenant-scoped DB
	if s.TenantDBOpener == nil {
		return nil, status.Error(codes.Unavailable, "database not configured")
	}
	tdb, err := s.TenantDBOpener(tenantID)
	if err != nil {
		authLogWarn("semantic retrieval: tenant db open failed",
			zap.String("tenant_id", tenantID),
			zap.Error(err))
		return nil, status.Error(codes.Unavailable, "database unavailable")
	}
	defer tdb.Close()

	// Format embedding as pgvector literal
	vectorLiteral := formatEmbeddingLiteral(embedding)

	// Run ANN query: cosine distance via pgvector <=> operator.
	// The query runs inside the tenant schema (opened above), so the
	// tenant predicate is the schema itself — never a post-filter.
	type resultRow struct {
		ID             uuid.UUID `bun:"id"`
		ProviderID     uuid.UUID `bun:"provider_id"`
		ModelVersion   string    `bun:"model_version"`
		ModelDimension int       `bun:"model_dimension"`
		IsStale        bool      `bun:"is_stale"`
		DisplayName    string    `bun:"display_name"`
		Distance       float64   `bun:"distance"`
	}

	var rows []resultRow
	err = tdb.NewRaw(
		`SELECT pe.id, pe.provider_id, pe.model_version, pe.model_dimension, pe.is_stale,
		        p.display_name,
		        pe.embedding operator(public.<=>) ?::public.vector AS distance
		 FROM provider_embeddings pe
		 LEFT JOIN providers p ON p.id = pe.provider_id
		 ORDER BY pe.embedding operator(public.<=>) ?::public.vector
		 LIMIT ?`,
		vectorLiteral, vectorLiteral, topN,
	).Scan(ctx, &rows)

	if err != nil {
		authLogWarn("semantic retrieval: query failed",
			zap.String("tenant_id", tenantID),
			zap.Error(err))
		return nil, status.Error(codes.Unavailable, "retrieval failed")
	}

	// Build response
	resp := &searchv1.RetrieveResponse{
		Candidates:   make([]*searchv1.Candidate, 0, len(rows)),
		IndexStale:   false,
		FallbackUsed: false,
	}

	for _, row := range rows {
		if row.IsStale {
			resp.IndexStale = true
		}
		// Cosine similarity = 1 - cosine distance
		score := 1.0 - row.Distance
		if score < 0 {
			score = 0
		}
		if score > 1 {
			score = 1
		}
		resp.Candidates = append(resp.Candidates, &searchv1.Candidate{
			ProviderId:  row.ProviderID.String(),
			Score:       score,
			DisplayName: row.DisplayName,
		})
	}

	authLogInfo("semantic retrieval: completed",
		zap.String("tenant_id", tenantID),
		zap.Int("candidates", len(resp.Candidates)),
		zap.Bool("index_stale", resp.IndexStale),
		zap.Int64("latency_ms", time.Since(start).Milliseconds()))

	return resp, nil
}

// FilterByAvailability implements the SemanticRetrieval.FilterByAvailability
// RPC (TKT-106c, Stage 5 of the AI search pipeline).
//
// It receives the candidate set from Stage 4 (semantic retrieval) plus
// a time window from the structured envelope, and returns the subset of
// candidates that have at least one available slot overlapping the
// requested time window.
//
// Tenant isolation is structural: the tenant_id selects the schema, and
// all schedule reads run inside that schema. There is no post-filter —
// the schema IS the tenant predicate.
//
// Degraded mode: when schedule data is unavailable, all candidates are
// returned with degraded=true (proceed with all Stage 2 candidates,
// flagged).
func (s *SemanticRetrievalGRPCServer) FilterByAvailability(ctx context.Context, req *searchv1.FilterByAvailabilityRequest) (*searchv1.FilterByAvailabilityResponse, error) {
	start := time.Now()
	if s == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if req == nil {
		logCoreExit("search.FilterByAvailability", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusInvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	tenantID := strings.TrimSpace(req.GetTenantId())
	if tenantID == "" {
		return nil, status.Error(codes.InvalidArgument, "tenant_id is required")
	}
	if err := models.ValidateTenantID(tenantID); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid tenant_id")
	}

	candidates := req.GetCandidates()
	if len(candidates) == 0 {
		return &searchv1.FilterByAvailabilityResponse{
			Candidates: []*searchv1.Candidate{},
		}, nil
	}

	timeWindow := req.GetTimeWindow()
	if timeWindow == nil {
		return nil, status.Error(codes.InvalidArgument, "time_window is required")
	}

	windowStart, windowEnd, err := schedule.ParseTimeWindow(timeWindow.GetStart(), timeWindow.GetEnd())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid time_window")
	}

	// Open tenant-scoped DB
	if s.TenantDBOpener == nil {
		return nil, status.Error(codes.Unavailable, "database not configured")
	}
	tdb, err := s.TenantDBOpener(tenantID)
	if err != nil {
		authLogWarn("availability filter: tenant db open failed",
			zap.String("tenant_id", tenantID),
			zap.Error(err))
		return nil, status.Error(codes.Unavailable, "database unavailable")
	}
	defer tdb.Close()

	// Set the tenant context for the BunStore. The DB is already
	// scoped to the tenant schema via search_path, but the BunStore
	// also needs the tenant context for its withTenant method.
	ctx = authz.WithTenantContext(ctx, &authz.TenantContext{
		TenantID: tenantID,
	})

	// Create the schedule engine with a BunStore backed by the
	// tenant-scoped DB. The BunStore enforces tenant isolation
	// structurally: every query runs inside the tenant schema.
	// The availability.BunStore implements schedule.Store directly.
	//
	// TKT-291: the store resolves the tenant's schema through the SAME
	// seam the composed search path reads — the tenant ROW's own schema
	// name and slug. A resolution failure is fail-closed inside the
	// store (ErrStoreUnavailable → the engine's degraded result), never
	// a name derived from the tenant id.
	scope, scopeErr := s.resolveTenantScope(ctx, tenantID)
	if scopeErr != nil {
		authLogWarn("availability filter: tenant scope unresolved",
			zap.String("tenant_id", tenantID),
			zap.Error(scopeErr))
	}
	scopeResolver := requestScopeResolver(scope, tenantID)
	if scopeErr != nil {
		scopeResolver = func(context.Context, string) (authz.TenantResolution, error) {
			return authz.TenantResolution{}, scopeErr
		}
	}
	bunStore := availability.NewBunStore(tdb, scopeResolver)
	engine := schedule.NewEngine(bunStore)

	result, err := engine.Filter(ctx, candidates, windowStart, windowEnd)
	if err != nil {
		authLogWarn("availability filter: engine error",
			zap.String("tenant_id", tenantID),
			zap.Error(err))
		return nil, status.Error(codes.Internal, "availability filter failed")
	}

	resp := &searchv1.FilterByAvailabilityResponse{
		Candidates: result.Candidates,
		Degraded:   result.Degraded,
		Notice:     result.Notice,
	}

	authLogInfo("availability filter: completed",
		zap.String("tenant_id", tenantID),
		zap.Int("candidates_in", len(candidates)),
		zap.Int("candidates_out", len(result.Candidates)),
		zap.Bool("degraded", result.Degraded),
		zap.Int64("latency_ms", time.Since(start).Milliseconds()))

	return resp, nil
}

// formatEmbeddingLiteral formats a float embedding as a pgvector literal string.
func formatEmbeddingLiteral(embedding []float32) string {
	var sb strings.Builder
	sb.WriteByte('[')
	for i, v := range embedding {
		if i > 0 {
			sb.WriteByte(',')
		}
		fmt.Fprintf(&sb, "%g", v)
	}
	sb.WriteByte(']')
	return sb.String()
}
