// Package pipeline composes the four landed search-pipeline modules into
// one call path (TKT-106g).
//
// The composed order is fixed and is the whole point of this package:
//
//	semantic retrieval (Stage 4) → availability filter (Stage 5) →
//	graph/relation enrichment (Stage 6) → rubric ranking (Stage 7)
//
// Each stage is a landed module with its own owner, its own acceptance
// criteria and its own contract:
//
//   - Stage 4 — apps/core/internal/server/semantic_retrieval_grpc.go
//     (TKT-106j), the csprng.search.v1.SemanticRetrieval server.
//   - Stage 5 — apps/core/internal/schedule (TKT-106c). The orchestrator
//     composes schedule.Engine directly through its AvailabilityFilter
//     seam rather than the server's FilterByAvailability RPC: the stage's
//     owner is the schedule package, and the RPC is a transport wrapper
//     around the same method. Going through the RPC would insert the
//     server's DB-opening policy into a stage that does not own it, and
//     would make the orchestrator's Stage 5 untestable without a tenant
//     handle.
//   - Stage 6 — apps/core/internal/enrich (TKT-106d). Per ADR-018a D2 this
//     is a versioned IN-PROCESS Go module: no server, no client stub, no
//     gRPC boundary around this stage, so the orchestrator calls it as a
//     library function exactly as that ADR requires.
//   - Stage 7 — apps/core/internal/ranking (TKT-106e), pure-Go rubric
//     composition.
//
// # What this package does not do
//
// It adds no pipeline stage, redefines no module's contract, and holds no
// business rule of its own. Everything it decides is a composition
// decision, and each one is documented at the point it is made. It owns
// no proto definition: Stage 4 and Stage 5 already have theirs, and the
// orchestrator consumes those messages rather than minting new ones.
//
// It emits observability boundary records, spans, and metrics at each
// stage boundary (TKT-106p wiring of the TKT-106f seams): a log record
// and a span per stage, plus tenant-bucketed latency and candidate-count
// metrics. It emits no audit records and no encrypted delivery — those
// are Stage 8, owned by the composed handler (apps/core/internal/server)
// which calls audit.EmitStageAudit and observability.Deliver after the
// orchestrator returns. The only thing a caller gets back is the
// composed Result, which carries each stage's own output verbatim.
//
// # Tenant threading
//
// The authenticated *authz.TenantContext is the ONLY tenant source. It is
// read from ctx once, at the top of Run, and every stage call in the same
// invocation receives the same ctx. Request deliberately carries no tenant
// field: a tenant id on the request would be a caller-supplied scope, and
// the gateway rule for this surface is that the tenant id is injected from
// the verified session, never taken from the request body. The orchestrator
// therefore builds each stage's tenant_id itself, from the context.
//
// A missing or empty tenant context is fail-closed: Run returns a
// StageError carrying ErrNoTenantContext and no stage is invoked at all.
// This mirrors the posture the landed stages already take — enrich and
// ranking both refuse to run without an authenticated context rather than
// defaulting to a tenant.
//
// # Failure posture
//
// Every stage error is wrapped in a StageError naming the stage, so a
// caller (and a test) can localize a failure without parsing prose. A
// stage that FAILS aborts the invocation; a stage that DEGRADES does not.
// The distinction is the landed modules' own and this package does not
// second-guess it:
//
//   - Availability reports degradation in-band (Degraded plus Notice) with
//     a nil error. The pipeline proceeds on the widened candidate set and
//     records the notice in the availability response.
//   - Enrichment reports degradation in-band (Fallback plus the
//     single-valued DegradedFlag) with a nil error. The pipeline proceeds
//     rubric-only and threads the flag into ranking as GraphDegraded.
//   - Enrichment's fail-closed errors (no tenant context, a rejected
//     graph-name override) are errors, never a fallback, and abort.
//   - Retrieval has no in-orchestrator fallback. Stage 4's documented
//     fallback is lexical matching, which is owned by the Python client
//     (TKT-106b) and not by this composition; inventing one here would be
//     a second, unaudited fallback path.
package pipeline
