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
	// pgvector vector. The dimension is FIXED at 1536 per
	// docs/architecture/table-schemas.md ("Provider Embeddings (pgvector)":
	// `embedding vector(1536) NOT NULL` — dimension varies by model), and
	// pgvector requires a fixed dimension on any indexed vector column
	// (HNSW refuses an unconstrained `vector` with "column does not have
	// dimensions"). ModelDimension still records WHICH model produced the
	// row, so a model change flags staleness without reshaping the column.
	Embedding []int32 `bun:"embedding,notnull,type:vector(1536)"`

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

	// GraphFallback marks a rubric-only ranked set: the graph/relation
	// enrichment stage (TKT-106d, ADR-018a D2) was unavailable or its
	// traversal budget was exceeded, so no affinity signal contributed
	// to this ranking. Carries the machine layer of the contract-required
	// two-layer flag (`degraded:graph-fallback` in result metadata).
	// NULL = pre-flag rows written before the flag existed; no backfill
	// (DB-2). New rows default FALSE. Additive and NULLABLE per the
	// ADR-018a product verdict 2026-10-09.
	//
	// FallbackUsed above is untouched and keeps its lexical-retrieval
	// semantics: it MUST NOT be read as the graph signal.
	//
	// rubric_version vs model_version (DB-1 disambiguation): RubricVersion
	// below names the OPAQUE search-rubric config version that ranked the
	// set (values stay opaque per SEC-R3-b; the module + rubric config
	// move lockstep via a shared version string per TKT-106d), while
	// ModelVersion above names the embedding model that produced the
	// retrieval vector (TKT-106b). The two versions move on different
	// clocks — a rubric upgrade never implies an embedding re-index.
	GraphFallback bool `bun:"graph_fallback,default:false"`

	// RubricVersion is the opaque rubric-config version that ranked the
	// set, persisted alongside GraphFallback per the ADR-018a product
	// verdict 2026-10-09. NULL = pre-flag rows; no backfill. See the
	// rubric_version vs model_version note on GraphFallback (DB-1).
	RubricVersion *string `bun:"rubric_version,nullzero,type:text"`

	// IndexStale indicates whether the index was stale.
	IndexStale bool `bun:"index_stale,notnull,default:false"`

	// StageDurationMs is the server-side duration of the retrieval
	// stage in milliseconds.
	StageDurationMs int64 `bun:"stage_duration_ms,notnull,type:bigint"`

	// CreatedAt records when the audit entry was created.
	CreatedAt time.Time `bun:"created_at,notnull,default:now()"`
}
