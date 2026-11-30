package pipeline

import (
	"errors"
	"fmt"
)

// Stage names one composed stage. The values are the stage vocabulary of
// docs/architecture/search-pipeline.md §2.1, so a StageError reads in the
// same words the architecture document uses.
type Stage string

const (
	// StageGate is not a pipeline stage: it names a failure in the
	// pre-stage gates (tenant context, request shape, composition seams)
	// that run before any stage is invoked. It exists so those failures
	// are attributed to the orchestrator itself rather than to a stage
	// that never ran.
	StageGate Stage = "gate"
	// StageRetrieval is Stage 4 — semantic retrieval.
	StageRetrieval Stage = "retrieval"
	// StageAvailability is Stage 5 — schedule/availability filtering.
	StageAvailability Stage = "availability"
	// StageEnrichment is Stage 6 — graph/relation enrichment.
	StageEnrichment Stage = "enrichment"
	// StageRanking is Stage 7 — rubric ranking and result composition.
	StageRanking Stage = "ranking"
)

// StageOrder is the contracted call order. It is exported so a test can
// assert the orchestrator ran the stages in exactly this sequence rather
// than restating the sequence in two places that can drift.
var StageOrder = []Stage{StageRetrieval, StageAvailability, StageEnrichment, StageRanking}

// Code is the machine-readable reason a stage failed. It is deliberately a
// closed set: a caller switches on Code, and a code that only ever appears
// in a message string is not a contract.
type Code string

const (
	// CodeNoTenantContext is the fail-closed gate: ctx carried no
	// authenticated TenantContext, or carried one with an empty tenant id.
	// No stage ran.
	CodeNoTenantContext Code = "pipeline.no_tenant_context"
	// CodeNotConfigured is a composition bug: the seam for this stage is
	// nil, so the stage cannot be invoked.
	CodeNotConfigured Code = "pipeline.stage_not_configured"
	// CodeInvalidRequest is a request the orchestrator cannot turn into a
	// stage input (a non-positive window, a missing consumer identity).
	CodeInvalidRequest Code = "pipeline.invalid_request"
	// CodeRetrievalUnavailable is a Stage 4 error.
	CodeRetrievalUnavailable Code = "pipeline.retrieval_unavailable"
	// CodeAvailabilityUnavailable is a Stage 5 error.
	CodeAvailabilityUnavailable Code = "pipeline.availability_unavailable"
	// CodeEnrichmentFailed is a Stage 6 fail-closed error. Note that Stage
	// 6's in-band degradation is NOT this code — a fallback result with a
	// nil error is a successful stage that ranked rubric-only.
	CodeEnrichmentFailed Code = "pipeline.enrichment_failed"
	// CodeRankingFailed is a Stage 7 error.
	CodeRankingFailed Code = "pipeline.ranking_failed"
)

// Sentinel errors. They exist so callers and tests can assert with
// errors.Is instead of matching on message text, and so the StageError
// below can wrap a stable cause rather than a formatted string.
var (
	// ErrNoTenantContext is returned when ctx carries no authenticated
	// tenant context (or one with an empty tenant id). Fail-closed: a
	// missing context is an auth-plumbing bug, never a default tenant.
	ErrNoTenantContext = errors.New("pipeline: no authenticated tenant context")
	// ErrNotConfigured is returned when a stage seam is nil.
	ErrNotConfigured = errors.New("pipeline: stage is not configured")
	// ErrInvalidRequest is returned when the request cannot be composed
	// into a valid stage input.
	ErrInvalidRequest = errors.New("pipeline: invalid request")
)

// StageError is the per-stage error envelope. Exactly one is returned per
// failed invocation, and it names the stage that failed, a closed-set
// Code, and the underlying cause, which Unwrap exposes to errors.Is/As.
//
// The cause is retained rather than flattened into a string because the
// landed modules' errors are the contract: an availability
// ErrStoreUnavailable and an availability "provider not found" are
// different operational facts, and a caller that can only read prose
// cannot tell them apart.
type StageError struct {
	// Stage is the stage that failed. It is one of the Stage values above.
	Stage Stage
	// Code is the machine reason.
	Code Code
	// Err is the cause. It is nil only for a pure configuration failure
	// that has no underlying error to point at.
	Err error
}

// Error renders the envelope as "stage (code): cause".
func (e *StageError) Error() string {
	if e == nil {
		return "pipeline: <nil>"
	}
	if e.Err == nil {
		return string(e.Stage) + " (" + string(e.Code) + ")"
	}
	return fmt.Sprintf("%s (%s): %v", e.Stage, e.Code, e.Err)
}

// Unwrap exposes the cause to errors.Is and errors.As, so a caller can
// ask both "which stage failed" (via errors.As on *StageError) and "what
// went wrong underneath" (via errors.Is on the landed module's sentinel).
func (e *StageError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}
