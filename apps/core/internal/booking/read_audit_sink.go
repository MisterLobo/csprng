// SignedReadAuditSink: the production booking.ReadAuditSink (ADR-039
// D30d) — the TKT-051f emitter half of the read-audit port landed by
// TKT-051a.
//
// # WHAT THIS FILE IS, AND WHY IT LIVES HERE
//
// It signs nothing itself and stores nothing itself — it validates a
// ReadAuditRecord and forwards it to audit.EmitBookingRead over an
// audit.AuditLogger (the TKT-150 emitter contract). All validation happens
// inside the emitter BEFORE its single Log call (unknown-key-reject, no
// partial write), so a recording AuditLogger proves acceptance without a
// database or a signing key.
//
// It lives in internal/booking, beside SignedAuditTransitionSink
// (audit_adapter.go), and MUST NOT move to internal/audit: internal/booking
// already imports internal/audit (audit_adapter.go:11), so the reverse import
// would be a cycle (blocker T6 from the pre-flight). The dependency points
// port-implementation -> signing-emitter at exactly this one edge, mirroring
// SignedAuditTransitionSink's placement.
//
// # WHAT THIS FILE IS NOT
//
// booking.read is not a transition (it has no from/to state), so Record
// never routes through EmitBookingTransition or transitionMatrix (ADR-039
// D30c). The call site that constructs this sink and calls Record before the
// store read is TKT-051g's scope; this file owns only the sink contract.
package booking

import (
	"context"
	"errors"

	"github.com/csprng/core/internal/audit"
)

// SignedReadAuditSink is the production booking.ReadAuditSink
// (ADR-039 D30d). Logger is required; a nil logger reports an error
// (fail-closed and LOUD) rather than dropping the record in silence.
type SignedReadAuditSink struct {
	Logger audit.AuditLogger
}

// Record implements ReadAuditSink (ADR-039 D30a).
//
// It validates the actor sub, the server-resolved tenant scope (Kid), and the
// booking resource id BEFORE any signing call. A nil logger or an empty sub
// returns an error and makes ZERO Log calls — an empty sub is a refusal
// (D30e), never a silent unattributed record. When rec.Action is empty it
// defaults to audit.ActionBookingRead; a non-empty action that is not
// booking.read is refused by the emitter (booking.read is not a transition).
//
// The actor is derived inside audit.EmitBookingRead via
// ResolveBookingActorID (hex(sha256(kid + "\x00" + sub))), so one human's
// read differs per tenancy. No metadata map is passed — a read carries no
// tid/trigger/coords, and adding one would enter the closed transition
// allowlist (ADR-039 D30c: booking.read must not be routed through
// EmitBookingTransition).
func (s *SignedReadAuditSink) Record(ctx context.Context, rec ReadAuditRecord) error {
	// Nil-receiver safety mirrors SignedAuditTransitionSink: a nil sink or a
	// sink with no logger is a wiring fault, not a silent drop.
	if s == nil || s.Logger == nil {
		return errors.New("booking: signed read audit sink requires a non-nil audit logger")
	}
	if rec.Sub == "" {
		return errors.New("booking: read audit record requires an authenticated tenant-local actor sub")
	}
	if rec.TenantScope == "" {
		return errors.New("booking: read audit record requires a server-resolved tenant scope (kid)")
	}
	if rec.ResourceID == "" {
		return errors.New("booking: read audit record requires a booking resource id")
	}
	if rec.Action == "" {
		rec.Action = audit.ActionBookingRead
	}
	return audit.EmitBookingRead(ctx, s.Logger, audit.ReadAuditParams{
		Action:     rec.Action,
		Kid:        rec.TenantScope,
		Sub:        rec.Sub,
		ResourceID: rec.ResourceID,
	})
}

// Compile-time pin: SignedReadAuditSink satisfies the ReadAuditSink port
// landed by TKT-051a. If the port or the sink drift, this stops compiling.
var _ ReadAuditSink = (*SignedReadAuditSink)(nil)
