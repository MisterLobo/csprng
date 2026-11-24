// Package coreexit holds the single closed-vocabulary terminal-exit emitter
// used by Core's classified handlers and by the named Core-side payment and
// booking boundary exits. It owns NO logger: a getter hook returns the
// existing server package logger (`server.go:72`), so there is no second
// logger instance, no logger configuration and no environment accessor.
// A nil logger is a no-op, which is the hermetic test mode.
package coreexit

import (
	"sync"

	"go.uber.org/zap"
)

// Closed reason-code vocabulary (the six codes pinned by TKT-401).
const (
	ReasonValidationFailed      = "validation_failed"
	ReasonAuthClaimDenied       = "auth_claim_denied"
	ReasonIdentityResolveFailed = "identity_resolution_failed"
	ReasonNotFoundConflict      = "not_found_conflict"
	ReasonBackendOutage         = "backend_outage"
	ReasonSuccess               = "success"
)

// Closed cause-class vocabulary. Unknown causes map to CauseOther; raw error
// prose is never accepted as a cause class.
const (
	CauseInvalidRequest            = "invalid_request"
	CauseSlotOffSchedule           = "slot_off_schedule"
	CauseInvalidUUID               = "invalid_uuid"
	CauseOutOfWindow               = "out_of_window"
	CauseMissingClaim              = "missing_claim"
	CauseRoleDenied                = "role_denied"
	CauseTokenInvalid              = "token_invalid"
	CauseMembershipDenied          = "membership_denied"
	CauseTenantResolveFailed       = "tenant_resolve_failed"
	CauseIdentityNotFound          = "identity_not_found"
	CauseDefaultSlugRefused        = "default_slug_refused"
	CauseNotFound                  = "not_found"
	CauseAlreadyExists             = "already_exists"
	CauseIllegalTransition         = "illegal_transition"
	CauseInviteMissing             = "invite_missing"
	CauseGRPCDownstreamUnavailable = "grpc_downstream_unavailable"
	CauseStoreUnavailable          = "store_unavailable"
	CauseStripeUnavailable         = "stripe_unavailable"
	CauseOK                        = "ok"
	CauseOther                     = "other"
)

// Closed status vocabulary: gRPC code names, or "error" for a non-gRPC fault.
const (
	StatusOK                 = "ok"
	StatusInvalidArgument    = "InvalidArgument"
	StatusUnauthenticated    = "Unauthenticated"
	StatusPermissionDenied   = "PermissionDenied"
	StatusNotFound           = "NotFound"
	StatusAlreadyExists      = "AlreadyExists"
	StatusFailedPrecondition = "FailedPrecondition"
	StatusAborted            = "Aborted"
	StatusResourceExhausted  = "ResourceExhausted"
	StatusUnavailable        = "Unavailable"
	StatusDeadlineExceeded   = "DeadlineExceeded"
	StatusInternal           = "Internal"
	StatusError              = "error"
)

var (
	mu     sync.RWMutex
	source func() *zap.Logger
)

// SetSource installs the getter for the existing server logger. The server
// package installs it once at package init; callers outside server need no
// logger of their own. Passing nil restores the no-op mode.
func SetSource(f func() *zap.Logger) {
	mu.Lock()
	source = f
	mu.Unlock()
}

func current() *zap.Logger {
	mu.RLock()
	f := source
	mu.RUnlock()
	if f == nil {
		return nil
	}
	return f()
}

// LogCoreExit emits exactly one structured terminal-exit record through the
// existing logger. Only closed tokens plus caller-supplied safe fields (role
// names, fingerprint output) reach the record; raw errors, identifiers and
// request values are never forwarded.
func LogCoreExit(rpc, reason, cause, status string, fields ...zap.Field) {
	logger := current()
	if logger == nil {
		return
	}
	base := make([]zap.Field, 0, 4+len(fields))
	base = append(base,
		zap.String("rpc", rpc),
		zap.String("reason_code", reason),
		zap.String("cause_class", cause),
		zap.String("status", status),
	)
	base = append(base, fields...)
	if reason == ReasonSuccess {
		logger.Info("core path exit", base...)
		return
	}
	logger.Warn("core path exit", base...)
}
