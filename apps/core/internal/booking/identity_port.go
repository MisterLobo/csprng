package booking

import "context"

// CallerIdentityResolver resolves the caller's own tenant-local entity ids
// from the authenticated (kid, sub) and the caller's already-selected role.
// Declared here, in the package that consumes it, so internal/booking never
// imports internal/availability (ADR-039 D25).
type CallerIdentityResolver interface {
	ResolveIdentity(ctx context.Context, kid, sub string, role Role) (CallerIdentity, error)
}

// CallerIdentity carries the ids a caller may hold. Only the ids the caller's
// role is entitled to are ever populated (D25b).
type CallerIdentity struct {
	ConsumerID string
	ProviderID string
	OrgID      string
}

// ReadAuditSink is the read-audit port (ADR-039 D30a). Error-returning so the
// adapter compiles before the emitter exists and can fail closed.
type ReadAuditSink interface {
	Record(ctx context.Context, rec ReadAuditRecord) error
}

// ReadAuditRecord is the read-audit record shape (ADR-039 D30a).
// The port is declarative: Sub/TenantScope/ResourceID are populated by the
// adapter before Record is called; Action defaults to booking.ActionBookingRead
// in the sink when empty, so the action constant stays the single source of
// truth.
type ReadAuditRecord struct {
	// Action is the audit action. Defaults to booking.ActionBookingRead when
	// empty (see SignedReadAuditSink.Record); left unset here so the port is
	// declarative. A non-empty value that is not booking.read is refused by
	// the emitter (booking.read is not a transition — ADR-039 D30c).
	Action string
	// ResourceID is the booking opaque id (canonical resource_id).
	ResourceID string
	// TenantScope is the server-resolved Kid (ADR-039 D30a: the record
	// carries the server-resolved Kid, the causing actor's tenant-local Sub,
	// and the ResourceID — no PII). Retained from TKT-051a for compatibility;
	// it carries the same value the transition emitter passes as Kid.
	TenantScope string
	// Sub is the causing actor's tenant-local sub (ADR-039 D30a/D30e).
	// Empty is a refusal, never a silent unattributed record: the sink
	// refuses before any signing call — a missing sub never emits.
	Sub string
}
