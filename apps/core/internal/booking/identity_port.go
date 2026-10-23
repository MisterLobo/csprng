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

// ReadAuditRecord is the read-audit record shape.
type ReadAuditRecord struct {
	Action      string
	ResourceID  string
	TenantScope string
}
