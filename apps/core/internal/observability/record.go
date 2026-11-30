package observability

import "sort"

// Log-record key names. These are the exact snake_case keys the record
// emits; they are the pinned wire shape (TKT-106f Implementation
// details), and no key outside this set is ever added to a stage log.
const (
	KeyStageName         = "stage_name"
	KeyTenantID          = "tenant_id"
	KeyEnvelopeHash      = "envelope_hash"
	KeyCandidateCountIn  = "candidate_count_in"
	KeyCandidateCountOut = "candidate_count_out"
	KeyRubricVersion     = "rubric_version"
	KeyStageDurationMs   = "stage_duration_ms"
	KeyKID               = "kid"
	KeyScopeLabels       = "scope_labels"
)

// StageRecord is the per-stage log record layout pinned by TKT-106f
// (search-pipeline.md §2.4). One record is emitted at every stage
// boundary (Stages 1–8).
//
// The field set is a closed allow-list. There is deliberately no field
// for raw NL query text, PII-filtered text, key bytes, wrapped DEKs,
// blind-index keys/values, or plaintext PII — the record cannot carry
// them, so a future caller cannot accidentally log them through it. The
// Go identifiers are idiomatic CamelCase; the snake_case keys in the
// constants above are the emitted wire names, and LogAttrs is the single
// mapping between the two.
type StageRecord struct {
	// StageName is the pipeline stage boundary (e.g. "stage_4_retrieval").
	StageName string

	// TenantID is the authenticated tenant, never a caller-supplied scope.
	TenantID string

	// EnvelopeHash is a deterministic, privacy-preserving hash of the
	// structured intent envelope. It is a correlation handle, not the
	// envelope.
	EnvelopeHash string

	// CandidateCountIn is the candidate set size entering the stage.
	CandidateCountIn int

	// CandidateCountOut is the candidate set size leaving the stage.
	CandidateCountOut int

	// RubricVersion is the opaque rubric-config version where applicable.
	RubricVersion string

	// StageDurationMs is the stage's wall-clock duration in milliseconds.
	StageDurationMs int64

	// KID is the log-safe key identifier (crypto-layers.md §4). It is a
	// reference only; key bytes never travel with it.
	KID string

	// ScopeLabels are the log-safe scope labels (crypto-layers.md §4).
	// The values are scope descriptors (e.g. purpose names), never key
	// material.
	ScopeLabels map[string]string
}

// LogAttrs renders the record as slog key/value pairs in the pinned
// snake_case shape. It is the ONLY sanctioned way to put a StageRecord
// into a log: every key it can emit is in the allow-list above, so no
// banned value has a path into the log through this record.
func (r StageRecord) LogAttrs() []any {
	attrs := []any{
		KeyStageName, r.StageName,
		KeyTenantID, r.TenantID,
		KeyEnvelopeHash, r.EnvelopeHash,
		KeyCandidateCountIn, r.CandidateCountIn,
		KeyCandidateCountOut, r.CandidateCountOut,
		KeyRubricVersion, r.RubricVersion,
		KeyStageDurationMs, r.StageDurationMs,
		KeyKID, r.KID,
	}
	if len(r.ScopeLabels) > 0 {
		attrs = append(attrs, KeyScopeLabels, r.ScopeLabels)
	}
	return attrs
}

// ScopeKeys returns the scope labels' keys in sorted order. It exists so
// a debug emission can name the scopes without depending on map
// iteration order, which would make log output non-deterministic.
func (r StageRecord) ScopeKeys() []string {
	keys := make([]string, 0, len(r.ScopeLabels))
	for k := range r.ScopeLabels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// NewStageRecord is a small constructor that makes the required fields
// explicit at the call site and rejects the one shape that would break
// tenant scoping: an empty tenant id. It does not validate the content
// of the ids — each stage's own validator owns that.
func NewStageRecord(stageName, tenantID, envelopeHash string, in, out int) (StageRecord, error) {
	if stageName == "" {
		return StageRecord{}, ErrInvalidStageRecord
	}
	if tenantID == "" {
		return StageRecord{}, ErrEmptyTenantID
	}
	return StageRecord{
		StageName:         stageName,
		TenantID:          tenantID,
		EnvelopeHash:      envelopeHash,
		CandidateCountIn:  in,
		CandidateCountOut: out,
	}, nil
}
