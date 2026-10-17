package audit

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// BunSearchAuditWriter is the production SearchAuditWriter (TKT-106p
// wiring of the TKT-106f seam). It writes stage-boundary audit records
// to tenant.search_audit_log under the per-request schema-scoped handle.
//
// The handle's search_path MUST resolve to the tenant schema; the writer
// does not qualify the table name — the schema IS the tenant boundary
// (rbac-rls.md §3.3, ADR-004). A failed write is returned as an error to
// the caller (EmitStageAudit), which swallows it so a failed audit write
// never blocks the result (search-pipeline.md §2.1, Stage 8 failure
// mode).
//
// Field mapping note: the SearchAuditRecord shape is pinned by TKT-106f
// and carries EnvelopeHash, StageName, CandidateCountIn, CandidateCountOut,
// RubricVersion, ESTScoreComponents, and FinalRankedIds. The stored table
// (models.SearchAuditLog, migrations 000032 + 000034) carries
// envelope_hash, candidate_count_in, candidate_count_out, and
// rubric_version; it has no columns for stage_name, EST score components,
// or final ranked ids. The writer persists the intersecting fields and
// leaves the rest at their defaults — the record shape is the contract,
// the table is the storage, and the mapping is the honest intersection.
type BunSearchAuditWriter struct {
	db *bun.DB
}

// Compile-time assertion that the production writer satisfies the seam.
var _ SearchAuditWriter = (*BunSearchAuditWriter)(nil)

// NewBunSearchAuditWriter constructs the production writer over a
// schema-scoped handle. The handle is opened per request by the
// TenantDBOpener seam and MUST carry the tenant schema in its
// search_path.
func NewBunSearchAuditWriter(db *bun.DB) *BunSearchAuditWriter {
	return &BunSearchAuditWriter{db: db}
}

// WriteSearchAudit implements SearchAuditWriter. It inserts one row into
// search_audit_log in the handle's schema. A nil writer or nil handle
// returns an error rather than panicking — the caller (EmitStageAudit)
// treats any error as a best-effort miss and does not block the result.
func (w *BunSearchAuditWriter) WriteSearchAudit(ctx context.Context, rec SearchAuditRecord) error {
	if w == nil || w.db == nil {
		return fmt.Errorf("audit: search audit writer has no database handle")
	}
	// The record shape carries no model_version or stage_duration_ms;
	// both columns are NOT NULL, so the writer supplies the zero values
	// ("" and 0) rather than omitting them. rubric_version is nullable
	// and the record's value (possibly "") is written verbatim.
	_, err := w.db.NewRaw(
		`INSERT INTO search_audit_log
		 (envelope_hash, model_version, candidate_count_in, candidate_count_out, rubric_version, stage_duration_ms)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		rec.EnvelopeHash,
		"",
		rec.CandidateCountIn,
		rec.CandidateCountOut,
		rec.RubricVersion,
		0,
	).Exec(ctx)
	if err != nil {
		return fmt.Errorf("audit: write search audit: %w", err)
	}
	return nil
}
