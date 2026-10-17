package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/enrich"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/observability"
	"github.com/csprng/core/internal/ranking"
	"github.com/csprng/core/internal/schedule"
	"github.com/uptrace/bun"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/protobuf/proto"
)

// Retriever is the Stage 4 seam: the semantic-retrieval entry point.
//
// It is satisfied by the landed gRPC server
// (*server.SemanticRetrievalGRPCServer, TKT-106j) whose Retrieve method has
// exactly this signature. The orchestrator declares the seam rather than
// naming the concrete type so the call path is testable without a network
// listener, and the compile-time assertion in the package's tests proves
// the landed server satisfies it — the seam cannot silently drift from the
// server it is meant to compose.
//
// The orchestrator calls it in-process. That is not a shortcut around the
// gRPC boundary: the server method IS the entry point, the boundary exists
// for the Python P runtime that calls it over the wire, and a Go caller
// invoking it in-process crosses no trust boundary the server does not
// already enforce (it re-derives the tenant schema from tenant_id on every
// call and never trusts a caller-supplied scope beyond that id).
type Retriever interface {
	Retrieve(ctx context.Context, req *searchv1.RetrieveRequest) (*searchv1.RetrieveResponse, error)
}

// AvailabilityFilter is the Stage 5 seam: the availability search engine's
// entry point.
//
// It is satisfied by *schedule.Engine (TKT-106c) whose Filter method has
// exactly this signature. The orchestrator composes the schedule module
// directly rather than the server's FilterByAvailability RPC because the
// availability stage's owner is `apps/core/internal/schedule/` and the RPC
// is a transport wrapper around this same method; going through the RPC
// would insert the server's DB-opening policy into a stage that does not
// own it, and would make the orchestrator's Stage 5 untestable without a
// tenant handle.
type AvailabilityFilter interface {
	Filter(ctx context.Context, candidates []*searchv1.Candidate, windowStart, windowEnd time.Time) (*schedule.FilterResult, error)
}

// Request is one composed pipeline invocation.
//
// It carries NO tenant field, and that absence is the rule rather than an
// oversight: the tenant is read from the authenticated context and nowhere
// else (see Run). A tenant id on this struct would be a caller-supplied
// scope, and the contract for this surface — stated on the proto, on the
// gRPC server, and in search-pipeline.md §2.1 — is that the tenant id is
// injected from the verified session and never taken from a request body.
//
// It carries NO free-form text field either. The composed path is
// vector-only: the client pipeline (TKT-106a) filters PII, parses intent,
// embeds, and ships {envelope, int8_vector, model_version}. That is the
// zero-text invariant AC3 pins by grep, and this struct is part of the
// surface that grep covers.
type Request struct {
	// Envelope is the Stage 3 structured intent envelope. Its TimeWindow
	// supplies the Stage 5 window, so it is required.
	Envelope *searchv1.StructuredEnvelope

	// Embedding is the 768-dim float embedding (ADR-035 Option G).
	// Computed server-side by P from the structured envelope — never
	// supplied by the client. Its shape is validated by Stage 4,
	// which owns that contract.
	Embedding []float32

	// ModelVersion identifies the embedding model that produced the
	// vector. Validated by Stage 4, which owns that contract.
	ModelVersion string

	// TopN bounds Stage 4's result set. Zero or negative means Stage 4's
	// own default; above its cap, Stage 4 clamps. The orchestrator does
	// not restate either bound.
	TopN int32

	// ConsumerID is the authenticated consumer's graph identity, used by
	// Stage 6 to compute per-consumer relation features. It is required:
	// the affinity half of the ranking is meaningless without it, and an
	// empty value would silently produce an all-neutral affinity set
	// rather than an error.
	ConsumerID string

	// RubricVersion is the opaque rubric-config version. It is passed to
	// Stage 6 (which round-trips it untouched) and to Stage 7 (which
	// records it in the audit record). The orchestrator never interprets
	// it — values stay opaque.
	RubricVersion string

	// Policy is the Stage 7 tenant policy filter input (allow/deny lists).
	Policy ranking.Policy
}

// Result is one composed pipeline outcome. Each stage's own output is
// carried verbatim: the orchestrator does not reshape a module's result,
// because reshaping would be a contract change by another name.
type Result struct {
	// Retrieval is Stage 4's response: candidates with match scores,
	// plus the index-stale and fallback-used flags.
	Retrieval *searchv1.RetrieveResponse

	// Availability is Stage 5's result: the filtered candidate set, plus
	// the in-band degraded flag and consumer notice.
	Availability *schedule.FilterResult

	// Enrichment is Stage 6's result: per-candidate relation features,
	// plus the fallback flag and the single-valued degraded flag.
	Enrichment *enrich.Result

	// Ranking is Stage 7's result: the ranked rows, the single-valued
	// rubric flag, and the audit record.
	Ranking *ranking.Result
}

// Orchestrator composes the four landed stages into one call path.
//
// The zero value is not usable: Retriever and Availability must both be
// set. Run reports a nil seam as a not-configured StageError rather than
// panicking, so a wiring mistake is a diagnosable error at the first
// invocation instead of a nil dereference inside a request.
type Orchestrator struct {
	// Retriever is the Stage 4 entry point. Required.
	Retriever Retriever

	// Availability is the Stage 5 entry point. Required.
	Availability AvailabilityFilter

	// TenantDBOpener supplies the tenant-scoped traversal handle Stage 6
	// reads the graph through. It mirrors the field of the same name and
	// shape on the landed gRPC server, so the two are wired the same way.
	//
	// A NIL opener is not a configuration error: it means "no graph
	// handle is available", and Stage 6's own contract for an absent
	// graph is an in-band rubric-only fallback (Fallback plus the
	// single-valued DegradedFlag), not an error. That is ADR-018a's
	// degradation path and the orchestrator does not add a second one.
	TenantDBOpener func(tenantID string) (*bun.DB, error)

	// EnrichOptions tunes the Stage 6 call. The zero value is that
	// module's pinned contract (750ms whole-call budget, 150ms per-query
	// bound, production traversal helpers, no graph-name override). The
	// orchestrator never sets GraphNameOverride: the named graph is
	// resolved from the authenticated tenant context only.
	EnrichOptions enrich.Options

	// RankOptions tunes the Stage 7 call. The zero value ranks with the
	// module's default weights and no overrides. The orchestrator never
	// sets TenantOverride: the ranking scope is resolved from the
	// authenticated tenant context only.
	RankOptions ranking.Options

	// Logger receives per-stage boundary records (TKT-106p wiring of
	// TKT-106f observability). A nil logger suppresses boundary logging;
	// the pipeline runs silently rather than failing a search.
	Logger *slog.Logger

	// Tracer starts one span per stage boundary. A nil tracer suppresses
	// tracing; the global OTel provider returns a no-op tracer when no
	// SDK is configured, so production code passes that through.
	Tracer trace.Tracer

	// Metrics records per-stage latency and candidate counts, bucketed
	// by tenant_id. A nil metrics handle suppresses metric emission.
	Metrics *observability.Metrics
}

// Stage boundary names for observability and audit records. They are the
// Stage N boundary vocabulary of search-pipeline.md §2.1, so a boundary
// record reads in the same words the architecture document uses.
const (
	// StageBoundaryRetrieval is the Stage 4 boundary.
	StageBoundaryRetrieval = "stage_4_retrieval"
	// StageBoundaryAvailability is the Stage 5 boundary.
	StageBoundaryAvailability = "stage_5_availability"
	// StageBoundaryEnrichment is the Stage 6 boundary.
	StageBoundaryEnrichment = "stage_6_enrichment"
	// StageBoundaryRanking is the Stage 7 boundary.
	StageBoundaryRanking = "stage_7_ranking"
	// StageBoundaryDelivery is the Stage 8 boundary (audit + delivery).
	StageBoundaryDelivery = "stage_8_delivery"
)

// Run executes the composed call path for the authenticated tenant:
//
//	semantic retrieval → availability filter → graph enrichment → rubric ranking
//
// ctx MUST carry the authenticated *authz.TenantContext. It is read once,
// here, and the SAME ctx is handed to every stage, so no stage can observe
// a different scope than its neighbours. The tenant id each stage needs is
// derived from that context by the orchestrator — never from Request.
//
// Failure posture, stage by stage:
//
//   - A pre-stage gate failure (no tenant context, a malformed request, a
//     nil seam) returns a StageError before any stage runs.
//   - A stage ERROR aborts the invocation and returns a StageError naming
//     that stage. Later stages do not run.
//   - A stage that DEGRADES in band — availability widening its result
//     set, enrichment falling back to rubric-only — does NOT abort. The
//     degradation is recorded in that stage's own result, and where the
//     landed contract requires the flag to travel onward (Stage 6's
//     DegradedFlag into Stage 7's audit), the orchestrator carries it.
//
// The returned Result is non-nil if and only if err is nil.
func (o *Orchestrator) Run(ctx context.Context, req Request) (*Result, error) {
	// Gate 1 — the authenticated tenant context. Fail-closed and first:
	// a request with no verified session must not reach a stage, because
	// every stage below reads tenant-scoped data and a missing context is
	// an auth-plumbing bug rather than a reason to pick a default tenant.
	tenantID, err := tenantFromContext(ctx)
	if err != nil {
		return nil, &StageError{Stage: StageGate, Code: CodeNoTenantContext, Err: err}
	}

	// Gate 2 — composition seams. Checked before any stage runs so a
	// wiring mistake fails fast instead of after a retrieval round trip.
	// Each is attributed to the stage it blocks.
	if o == nil || o.Retriever == nil {
		return nil, &StageError{Stage: StageRetrieval, Code: CodeNotConfigured, Err: ErrNotConfigured}
	}
	if o.Availability == nil {
		return nil, &StageError{Stage: StageAvailability, Code: CodeNotConfigured, Err: ErrNotConfigured}
	}

	// Gate 3 — request shape. The window comes from the envelope, so both
	// are required; the consumer identity is required by Stage 6.
	windowStart, windowEnd, err := requestWindow(req)
	if err != nil {
		return nil, &StageError{Stage: StageGate, Code: CodeInvalidRequest, Err: err}
	}
	if req.ConsumerID == "" {
		return nil, &StageError{
			Stage: StageGate,
			Code:  CodeInvalidRequest,
			Err:   fmt.Errorf("%w: consumer id is required for relation enrichment", ErrInvalidRequest),
		}
	}

	// The envelope hash is the deterministic, privacy-preserving
	// correlation handle for every boundary record this run emits. It is
	// computed once, here, from the request's structured envelope — never
	// from raw text (the request carries none).
	envelopeHash := EnvelopeHash(req)
	rubricVersion := req.RubricVersion

	// Stage 4 — semantic retrieval. The tenant id is composed HERE, from
	// the verified context; Request has no field that could override it.
	var retrieved *searchv1.RetrieveResponse
	_, err = o.instrument(ctx, StageBoundaryRetrieval, tenantID, envelopeHash, rubricVersion,
		func(ctx context.Context) (int, error) {
			var rerr error
			retrieved, rerr = o.Retriever.Retrieve(ctx, &searchv1.RetrieveRequest{
				Envelope:     req.Envelope,
				Embedding:    req.Embedding,
				ModelVersion: req.ModelVersion,
				TenantId:     tenantID,
				TopN:         req.TopN,
			})
			if rerr != nil {
				return 0, rerr
			}
			return len(retrieved.GetCandidates()), nil
		})
	if err != nil {
		return nil, &StageError{Stage: StageRetrieval, Code: CodeRetrievalUnavailable, Err: err}
	}
	candidates := retrieved.GetCandidates()

	// Stage 5 — availability filter. Stage 4's candidate set is passed
	// through unchanged; the window is the envelope's, parsed by the
	// schedule module's own parser so the window grammar has one owner.
	var filtered *schedule.FilterResult
	_, err = o.instrument(ctx, StageBoundaryAvailability, tenantID, envelopeHash, rubricVersion,
		func(ctx context.Context) (int, error) {
			var ferr error
			filtered, ferr = o.Availability.Filter(ctx, candidates, windowStart, windowEnd)
			if ferr != nil {
				return 0, ferr
			}
			return len(filtered.Candidates), nil
		})
	if err != nil {
		return nil, &StageError{Stage: StageAvailability, Code: CodeAvailabilityUnavailable, Err: err}
	}
	survivors := filtered.Candidates

	// Stage 6 — graph/relation enrichment, as an in-process library call
	// (ADR-018a D2: no server, no client stub, no IDL boundary here).
	//
	// A nil opener passes a nil handle, which the module's own contract
	// defines as "graph absent" and answers with an in-band rubric-only
	// fallback. An opener that FAILS is an error: the orchestrator cannot
	// distinguish a tenant whose graph is unprovisioned from a database
	// that is down, and silently degrading on an outage would hide a real
	// operational failure behind a flag the consumer sees as "no
	// affinity". Degrading on absence and failing on outage is the
	// distinction the landed module already draws between a nil handle
	// and a helper error, applied one level up.
	db, err := o.openTenantDB(tenantID)
	if err != nil {
		return nil, &StageError{Stage: StageEnrichment, Code: CodeEnrichmentFailed, Err: err}
	}
	if db != nil {
		defer db.Close()
	}

	var enriched *enrich.Result
	_, err = o.instrument(ctx, StageBoundaryEnrichment, tenantID, envelopeHash, rubricVersion,
		func(ctx context.Context) (int, error) {
			var eerr error
			enriched, eerr = enrich.Enrich(ctx, db, req.ConsumerID, enrichCandidates(survivors), req.RubricVersion, o.EnrichOptions)
			if eerr != nil {
				return 0, eerr
			}
			return len(enriched.Features), nil
		})
	if err != nil {
		return nil, &StageError{Stage: StageEnrichment, Code: CodeEnrichmentFailed, Err: err}
	}

	// Stage 7 — rubric ranking. This is the join the orchestrator exists
	// for: Stage 6's per-candidate features become Stage 7's affinity
	// inputs, and Stage 6's degradation flag travels onward in the audit
	// record exactly as that module's contract requires (passthrough,
	// never re-emitted).
	var ranked *ranking.Result
	_, err = o.instrument(ctx, StageBoundaryRanking, tenantID, envelopeHash, rubricVersion,
		func(ctx context.Context) (int, error) {
			var rerr error
			ranked, rerr = ranking.Rank(ctx, ranking.Request{
				Candidates:    composeRankCandidates(survivors, enriched.Features, filtered.Degraded),
				RubricVersion: req.RubricVersion,
				GraphDegraded: enriched.Degraded,
				Policy:        req.Policy,
			}, o.RankOptions)
			if rerr != nil {
				return 0, rerr
			}
			return len(ranked.Ranked), nil
		})
	if err != nil {
		return nil, &StageError{Stage: StageRanking, Code: CodeRankingFailed, Err: err}
	}

	return &Result{
		Retrieval:    retrieved,
		Availability: filtered,
		Enrichment:   enriched,
		Ranking:      ranked,
	}, nil
}

// openTenantDB resolves the Stage 6 traversal handle. A nil opener is the
// documented "no graph handle" case, not a failure — see the field doc.
func (o *Orchestrator) openTenantDB(tenantID string) (*bun.DB, error) {
	if o.TenantDBOpener == nil {
		return nil, nil
	}
	db, err := o.TenantDBOpener(tenantID)
	if err != nil {
		return nil, fmt.Errorf("open tenant traversal handle: %w", err)
	}
	return db, nil
}

// requestWindow derives the Stage 5 window from the request envelope.
//
// The window is parsed with schedule.ParseTimeWindow — the availability
// module's own parser — so the RFC 3339 grammar and the half-open
// [start, end) rule have exactly one owner and the orchestrator cannot
// drift from the stage it feeds. search-pipeline.md §2.1 places the window
// on the intent envelope ("time window from intent envelope"), which is
// why it is read from there rather than duplicated as a field on Request.
func requestWindow(req Request) (time.Time, time.Time, error) {
	if req.Envelope == nil {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: structured envelope is required", ErrInvalidRequest)
	}
	tw := req.Envelope.GetTimeWindow()
	if tw == nil {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: envelope carries no time window", ErrInvalidRequest)
	}
	start, end, err := schedule.ParseTimeWindow(tw.GetStart(), tw.GetEnd())
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	return start, end, nil
}

// tenantFromContext reads the authenticated tenant id from ctx. It is the
// only tenant source in this package.
func tenantFromContext(ctx context.Context) (string, error) {
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil || tc.TenantID == "" {
		return "", ErrNoTenantContext
	}
	return tc.TenantID, nil
}

// enrichCandidates projects Stage 5's surviving candidates onto Stage 6's
// input shape. The projection is one field wide because that is all the
// enrichment stage takes — it reads the graph for a provider id, nothing
// else about the candidate.
func enrichCandidates(survivors []*searchv1.Candidate) []enrich.Candidate {
	out := make([]enrich.Candidate, 0, len(survivors))
	for _, c := range survivors {
		if c == nil || c.GetProviderId() == "" {
			continue
		}
		out = append(out, enrich.Candidate{ProviderID: c.GetProviderId()})
	}
	return out
}

// ---------------------------------------------------------------------------
// TKT-106p: observability boundary instrumentation (TKT-106f seams)
// ---------------------------------------------------------------------------

// instrument wraps one stage call with boundary observability: a span
// around the stage, a boundary log record at the stage's completion, and
// metrics. A nil logger, tracer, or metrics handle is tolerated — an
// unwired seam must not take down a search.
//
// fn returns the stage's output candidate count. On error, no boundary
// record is emitted (the stage did not complete); the error propagates to
// Run's StageError wrapping unchanged.
func (o *Orchestrator) instrument(
	ctx context.Context,
	stageName, tenantID, envelopeHash, rubricVersion string,
	fn func(context.Context) (int, error),
) (int, error) {
	rec := newStageRecord(stageName, tenantID, envelopeHash, 0, 0, rubricVersion)
	ctx, endSpan := o.startSpan(ctx, rec)
	start := time.Now()
	out, err := fn(ctx)
	endSpan()
	if err != nil {
		return out, err
	}
	rec.CandidateCountOut = out
	rec.StageDurationMs = time.Since(start).Milliseconds()
	observability.LogStageBoundary(o.Logger, rec)
	o.Metrics.RecordStage(ctx, rec)
	return out, nil
}

// newStageRecord builds a boundary record for one stage. The stage name
// and tenant id are always valid at the call sites (Gate 1 rejects an
// empty tenant, and the stage names are constants), so the error return
// is defensive only.
func newStageRecord(stageName, tenantID, envelopeHash string, in, out int, rubricVersion string) observability.StageRecord {
	rec, err := observability.NewStageRecord(stageName, tenantID, envelopeHash, in, out)
	if err != nil {
		return observability.StageRecord{}
	}
	rec.RubricVersion = rubricVersion
	return rec
}

// startSpan starts a span for one stage boundary. A nil tracer is
// tolerated: the returned end function is a no-op, so the pipeline runs
// without an OTel SDK configured.
func (o *Orchestrator) startSpan(ctx context.Context, rec observability.StageRecord) (context.Context, func()) {
	if o.Tracer == nil {
		return ctx, func() {}
	}
	_, span := observability.StartStageSpan(ctx, o.Tracer, rec)
	return ctx, func() { span.End() }
}

// EnvelopeHash computes the deterministic, privacy-preserving hash of the
// structured intent envelope for audit and log correlation. It hashes the
// envelope's proto wire form plus the model version and consumer id —
// never raw text (the request carries none). Two requests with the same
// envelope content hash identically; different content hashes
// differently.
func EnvelopeHash(req Request) string {
	h := sha256.New()
	if req.Envelope != nil {
		if b, err := proto.Marshal(req.Envelope); err == nil {
			h.Write(b)
		}
	}
	h.Write([]byte(req.ModelVersion))
	h.Write([]byte(req.ConsumerID))
	return hex.EncodeToString(h.Sum(nil))
}
