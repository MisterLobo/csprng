package observability

import "errors"

// Sentinel errors for the observability package. They are returned where
// a caller could otherwise observe a silent privacy or scoping failure.
var (
	// ErrInvalidStageRecord is returned when a record is missing its
	// stage name — a boundary cannot be attributed without it.
	ErrInvalidStageRecord = errors.New("observability: stage record requires a stage name")

	// ErrEmptyTenantID is returned when a record or emission is missing
	// its tenant id. A missing tenant predicate is a data-breach-class
	// incident (search-pipeline.md §1 Rule 4), so it fails closed rather
	// than defaulting a tenant.
	ErrEmptyTenantID = errors.New("observability: empty tenant id")

	// ErrEmptyCacheKeyComponent is returned when a cache-key tuple
	// component is empty. Omitting any of (tenant_id, envelope_hash,
	// rubric_version) would weaken isolation, so it is rejected rather
	// than defaulted.
	ErrEmptyCacheKeyComponent = errors.New("observability: cache key requires tenant_id, envelope_hash and rubric_version")

	// ErrInvalidSessionKey is returned when the consumer session key is
	// not a 32-byte symmetric L1 session key. Derivation and rotation
	// belong to the crypto-layers L1 work (TKT-125 family); this package
	// only consumes the key and refuses a shape it cannot seal under.
	ErrInvalidSessionKey = errors.New("observability: session key must be a 32-byte L1 session key")
)
