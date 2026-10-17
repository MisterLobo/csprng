package audit

import (
	"context"
	"log/slog"
)

// ESTScoreComponents is the per-candidate explicit-signal-tree score
// breakdown recorded with a stage-boundary audit record. It carries only
// scores and the provider id — never query text, PII, or key material.
type ESTScoreComponents struct {
	// ProviderID is the candidate the components belong to.
	ProviderID string
	// ESTScore is the EST first-pass score.
	ESTScore float64
	// RubricScore is the weighted rubric score.
	RubricScore float64
	// FinalScore is the composed final score.
	FinalScore float64
}

// SearchAuditRecord is the stage-boundary audit record shape for the AI
// search pipeline (TKT-106f Implementation details; search-pipeline.md
// Stage 8).
//
// It is the record the audit call sites at each stage boundary hand to a
// SearchAuditWriter. It carries no raw NL query, no PII-filtered text, no
// key bytes, and no wrapped DEKs: those have no field here, so they have
// no path into the audit trail through this shape.
//
// Persistence and retention enforcement are owned by TKT-126 (audit
// trail) and the future Audit ADR; this ticket drives the record shape
// and the call site only.
type SearchAuditRecord struct {
	// EnvelopeHash is the deterministic, privacy-preserving hash of the
	// structured intent envelope.
	EnvelopeHash string

	// StageName is the stage boundary the record was written at.
	StageName string

	// CandidateCountIn is the candidate set size entering the stage.
	CandidateCountIn int

	// CandidateCountOut is the candidate set size leaving the stage.
	CandidateCountOut int

	// RubricVersion is the opaque rubric-config version that ranked the
	// set (values stay opaque).
	RubricVersion string

	// ESTScoreComponents is the per-candidate EST/rubric score breakdown.
	ESTScoreComponents []ESTScoreComponents

	// FinalRankedIds is the final ranked provider-id list at the stage
	// that produced it.
	FinalRankedIds []string
}

// SearchAuditWriter persists a stage-boundary audit record. The
// production implementation writes tenant.search_audit_log; tests inject
// a deterministic fake. The seam keeps the call site testable without
// live infrastructure.
type SearchAuditWriter interface {
	// WriteSearchAudit persists rec. A returned error means the record
	// was not durably written.
	WriteSearchAudit(ctx context.Context, rec SearchAuditRecord) error
}

// EmitStageAudit writes rec through w at a stage boundary. It is
// best-effort for delivery and mandatory for compliance: a failed write
// is logged and swallowed, because the Stage 8 contract is that "a failed
// audit write does not block the result" (search-pipeline.md §2.1,
// Stage 8 failure mode).
//
// It returns true only when the record was persisted. Callers use the
// result for telemetry; they MUST NOT gate the pipeline response on it.
func EmitStageAudit(ctx context.Context, logger *slog.Logger, w SearchAuditWriter, rec SearchAuditRecord) bool {
	if w == nil {
		if logger != nil {
			logger.Warn("audit: no stage-boundary writer configured; record not persisted",
				"stage_name", rec.StageName,
				"envelope_hash", rec.EnvelopeHash)
		}
		return false
	}
	if err := w.WriteSearchAudit(ctx, rec); err != nil {
		if logger != nil {
			logger.Warn("audit: stage-boundary write failed; result delivery not blocked",
				"stage_name", rec.StageName,
				"envelope_hash", rec.EnvelopeHash,
				"error", err)
		}
		return false
	}
	return true
}
