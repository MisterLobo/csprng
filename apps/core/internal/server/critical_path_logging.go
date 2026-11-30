package server

// TKT-401 — classified root-cause logging on Core's critical, hot and
// expected-to-fail paths. Every terminal exit of a classified handler emits
// exactly one structured record: a stable reason code, a closed cause class
// naming the failing predicate, a closed status token and only safe context
// (role names and TokenFingerprint output). The wire envelope, status code
// and refusal prose are byte-frozen — this file only observes exits.
//
// The closed vocabulary and the single emitter live in internal/coreexit so
// the named Core-side payment/booking boundary exits in other packages can
// use the same helper without owning a second logger. This package installs
// the getter for its existing `log` seam at init time.

import (
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/coreexit"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func init() { coreexit.SetSource(func() *zap.Logger { return log }) }

type coreReasonCode string

const (
	coreReasonValidationFailed      coreReasonCode = coreexit.ReasonValidationFailed
	coreReasonAuthClaimDenied       coreReasonCode = coreexit.ReasonAuthClaimDenied
	coreReasonIdentityResolveFailed coreReasonCode = coreexit.ReasonIdentityResolveFailed
	coreReasonNotFoundConflict      coreReasonCode = coreexit.ReasonNotFoundConflict
	coreReasonBackendOutage         coreReasonCode = coreexit.ReasonBackendOutage
	coreReasonSuccess               coreReasonCode = coreexit.ReasonSuccess
)

type coreCauseClass string

const (
	coreCauseInvalidRequest            coreCauseClass = coreexit.CauseInvalidRequest
	coreCauseSlotOffSchedule           coreCauseClass = coreexit.CauseSlotOffSchedule
	coreCauseInvalidUUID               coreCauseClass = coreexit.CauseInvalidUUID
	coreCauseOutOfWindow               coreCauseClass = coreexit.CauseOutOfWindow
	coreCauseMissingClaim              coreCauseClass = coreexit.CauseMissingClaim
	coreCauseRoleDenied                coreCauseClass = coreexit.CauseRoleDenied
	coreCauseTokenInvalid              coreCauseClass = coreexit.CauseTokenInvalid
	coreCauseMembershipDenied          coreCauseClass = coreexit.CauseMembershipDenied
	coreCauseTenantResolveFailed       coreCauseClass = coreexit.CauseTenantResolveFailed
	coreCauseIdentityNotFound          coreCauseClass = coreexit.CauseIdentityNotFound
	coreCauseDefaultSlugRefused        coreCauseClass = coreexit.CauseDefaultSlugRefused
	coreCauseNotFound                  coreCauseClass = coreexit.CauseNotFound
	coreCauseAlreadyExists             coreCauseClass = coreexit.CauseAlreadyExists
	coreCauseIllegalTransition         coreCauseClass = coreexit.CauseIllegalTransition
	coreCauseInviteMissing             coreCauseClass = coreexit.CauseInviteMissing
	coreCauseGRPCDownstreamUnavailable coreCauseClass = coreexit.CauseGRPCDownstreamUnavailable
	coreCauseStoreUnavailable          coreCauseClass = coreexit.CauseStoreUnavailable
	coreCauseStripeUnavailable         coreCauseClass = coreexit.CauseStripeUnavailable
	coreCauseOK                        coreCauseClass = coreexit.CauseOK
	coreCauseOther                     coreCauseClass = coreexit.CauseOther
)

type coreStatusToken string

const (
	coreStatusOK                 coreStatusToken = coreexit.StatusOK
	coreStatusInvalidArgument    coreStatusToken = coreexit.StatusInvalidArgument
	coreStatusUnauthenticated    coreStatusToken = coreexit.StatusUnauthenticated
	coreStatusPermissionDenied   coreStatusToken = coreexit.StatusPermissionDenied
	coreStatusNotFound           coreStatusToken = coreexit.StatusNotFound
	coreStatusAlreadyExists      coreStatusToken = coreexit.StatusAlreadyExists
	coreStatusFailedPrecondition coreStatusToken = coreexit.StatusFailedPrecondition
	coreStatusAborted            coreStatusToken = coreexit.StatusAborted
	coreStatusResourceExhausted  coreStatusToken = coreexit.StatusResourceExhausted
	coreStatusUnavailable        coreStatusToken = coreexit.StatusUnavailable
	coreStatusDeadlineExceeded   coreStatusToken = coreexit.StatusDeadlineExceeded
	coreStatusInternal           coreStatusToken = coreexit.StatusInternal
	coreStatusError              coreStatusToken = coreexit.StatusError
)

// coreStatusFromError classifies err into the closed status vocabulary. The
// error text is never returned; an unrecognised error becomes "error".
func coreStatusFromError(err error) coreStatusToken {
	if err == nil {
		return coreStatusOK
	}
	switch status.Code(err) {
	case codes.InvalidArgument:
		return coreStatusInvalidArgument
	case codes.Unauthenticated:
		return coreStatusUnauthenticated
	case codes.PermissionDenied:
		return coreStatusPermissionDenied
	case codes.NotFound:
		return coreStatusNotFound
	case codes.AlreadyExists:
		return coreStatusAlreadyExists
	case codes.FailedPrecondition:
		return coreStatusFailedPrecondition
	case codes.Aborted:
		return coreStatusAborted
	case codes.ResourceExhausted:
		return coreStatusResourceExhausted
	case codes.Unavailable:
		return coreStatusUnavailable
	case codes.DeadlineExceeded:
		return coreStatusDeadlineExceeded
	case codes.Internal:
		return coreStatusInternal
	default:
		return coreStatusError
	}
}

// coreCauseFromError maps err onto a closed cause class for outage/backend
// exits. It follows the same rule as classifyBookingCause: inspect for
// classification only, never emit the raw text. Unknown causes are "other".
func coreCauseFromError(err error) coreCauseClass {
	if err == nil {
		return coreCauseOK
	}
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded:
		return coreCauseGRPCDownstreamUnavailable
	case codes.InvalidArgument:
		return coreCauseInvalidRequest
	case codes.NotFound:
		return coreCauseNotFound
	case codes.AlreadyExists:
		return coreCauseAlreadyExists
	case codes.FailedPrecondition, codes.Aborted:
		return coreCauseIllegalTransition
	case codes.PermissionDenied:
		return coreCauseMembershipDenied
	default:
		return coreCauseOther
	}
}

// coreIdentityField returns the log-safe identity field for a raw subject or
// bearer. The primitive is authz.TokenFingerprint; only its hex output is
// emitted, so a UUID/email/token never reaches a record in the clear.
func coreIdentityField(raw string) zap.Field {
	return zap.String("fingerprint", authz.TokenFingerprint(raw))
}

// logCoreExit is the typed server-side adapter to the single emitter. The rpc
// token is the first argument so a static coverage check can assert that a
// handler literally calls logCoreExit("<rpc>" at its exit; no context is
// needed because the helper renders only the fields it is given.
func logCoreExit(rpc string, reason coreReasonCode, cause coreCauseClass, status coreStatusToken, fields ...zap.Field) {
	coreexit.LogCoreExit(rpc, string(reason), string(cause), string(status), fields...)
}
