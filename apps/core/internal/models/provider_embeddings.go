package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// ProviderEmbeddings is tenant.provider_embeddings — the pgvector index
// for semantic retrieval (TKT-106b, Stage 4 of the AI search pipeline).
//
// Each row stores the int8-quantized embedding vector for a provider's
// service description. The vector is generated server-side by the P
// runtime (Python AI authority) using vLLM at provider registration or
// update time. The ANN retrieval at query time uses this stored vector
// (no vLLM needed at query time).
//
// Privacy contract (ADR-018 D2, search-pipeline.md Stage 4):
//   - Vectors are derived from generic service descriptions authored by
//     the provider, never from consumer query text.
//   - The server never sees raw or PII-filtered query text — only the
//     int8 vector and the typed envelope.
//   - Per-tenant pgvector index; no cross-tenant bleed.
//
// The embedding column uses pgvector's vector type. The int8 quantization
// is applied at the application layer (Python) before storage; the
// database stores the quantized values as a vector.
//
// Index: HNSW index on the embedding column for ANN search.
// Parameters: m=16, ef_construction=64 (sensible defaults per ADR-018
// deferred #2).
type ProviderEmbeddings struct {
	bun.BaseModel `bun:"table:provider_embeddings"`

	ID uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`

	// ProviderID references providers.id (logical FK, no SQL FK per
	// tenant-table convention).
	ProviderID uuid.UUID `bun:"provider_id,notnull,type:uuid"`

	// Embedding is the int8-quantized embedding vector stored as a
	// pgvector vector. The dimension is determined by the embedding
	// model (e.g. 768 for bge-base-en-v1.5).
	Embedding []int32 `bun:"embedding,notnull,type:vector"`

	// ModelVersion identifies the embedding model that produced this
	// vector (e.g. "BAAI/bge-base-en-v1.5"). Used for staleness
	// detection: when the model is upgraded, existing vectors are
	// flagged as stale until re-indexed.
	ModelVersion string `bun:"model_version,notnull,type:text"`

	// ModelDimension is the embedding dimension (e.g. 768). Stored
	// for validation and index maintenance.
	ModelDimension int `bun:"model_dimension,notnull,type:integer"`

	// IsStale flags whether this vector is stale (model upgrade in
	// progress). Stale vectors are served with a staleness flag but
	// are not excluded from retrieval.
	IsStale bool `bun:"is_stale,notnull,default:false"`

	// CreatedAt records when the vector was first stored.
	CreatedAt time.Time `bun:"created_at,notnull,default:now()"`

	// UpdatedAt records when the vector was last updated (re-indexed).
	UpdatedAt time.Time `bun:"updated_at,notnull,default:now()"`
}

// SearchAuditLog is tenant.search_audit_log — the audit trail for
// semantic retrieval queries (TKT-106b, Stage 8 of the AI search
// pipeline).
//
// Privacy contract (search-pipeline.md §2.4):
//   - Never logged: raw NL query, PII-filtered text, key bytes, wrapped
//     DEKs, blind-index keys/values, plaintext PII.
//   - Log-safe: envelope_hash, candidate_count, model_version, stage
//     duration.
//
// The audit log records stage-by-stage candidate counts, rubric version,
// and final ranked IDs. It never includes raw text or PII.
//
// No tenant_id column: the tenant boundary is the schema itself
// (rbac-rls.md §3.3). Each tenant's audit log lives in their own
// schema; the schema name IS the tenant identifier.
type SearchAuditLog struct {
	bun.BaseModel `bun:"table:search_audit_log"`

	ID uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`

	// EnvelopeHash is a hash of the structured envelope (for dedup and
	// correlation without storing the envelope itself).
	EnvelopeHash string `bun:"envelope_hash,notnull,type:text"`

	// ModelVersion is the embedding model version used for this query.
	ModelVersion string `bun:"model_version,notnull,type:text"`

	// CandidateCountIn is the number of candidates before retrieval.
	CandidateCountIn int `bun:"candidate_count_in,notnull,type:integer"`

	// CandidateCountOut is the number of candidates after retrieval.
	CandidateCountOut int `bun:"candidate_count_out,notnull,type:integer"`

	// FallbackUsed indicates whether lexical fallback was used.
	FallbackUsed bool `bun:"fallback_used,notnull,default:false"`

	// IndexStale indicates whether the index was stale.
	IndexStale bool `bun:"index_stale,notnull,default:false"`

	// StageDurationMs is the server-side duration of the retrieval
	// stage in milliseconds.
	StageDurationMs int64 `bun:"stage_duration_ms,notnull,type:bigint"`

	// CreatedAt records when the audit entry was created.
	CreatedAt time.Time `bun:"created_at,notnull,default:now()"`
}
