package server

import (
	"strings"

	"github.com/csprng/core/internal/authz"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// bookingCauseClass is the closed cause-class taxonomy for booking failure
// logs (TKT-394 R10). A cause class is a fixed machine token — raw error
// prose, bearer tokens, subjects, PANs and SQL text are NEVER emitted through
// this type. An unrecognised cause is always bookingCauseOther.
type bookingCauseClass string

const (
	bookingCauseIdentityNotFound      bookingCauseClass = "identity_not_found"
	bookingCauseScopeUUIDParseFailed  bookingCauseClass = "scope_uuid_parse_failed"
	bookingCauseTenantResolveFailed   bookingCauseClass = "tenant_resolve_failed"
	bookingCauseGRPCDownstreamUnavail bookingCauseClass = "grpc_downstream_unavailable"
	bookingCauseOther                 bookingCauseClass = "other"
)

// classifyBookingCause maps an error onto the closed R10 taxonomy. The error
// text is inspected for classification ONLY — it is never returned and never
// logged. Unknown causes map to bookingCauseOther with no raw prose.
func classifyBookingCause(err error) bookingCauseClass {
	if err == nil {
		return bookingCauseOther
	}
	if code := status.Code(err); code == codes.Unavailable || code == codes.DeadlineExceeded {
		return bookingCauseGRPCDownstreamUnavail
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "invalid uuid"),
		strings.Contains(msg, "uuid parse"),
		strings.Contains(msg, "incorrect uuid length"):
		return bookingCauseScopeUUIDParseFailed
	case strings.Contains(msg, "no rows in result set"),
		strings.Contains(msg, "sql: no rows"):
		return bookingCauseIdentityNotFound
	case strings.Contains(msg, "tenant scope resolution failed"),
		strings.Contains(msg, "resolve tenant scope"),
		strings.Contains(msg, "resolve tenant by id"):
		return bookingCauseTenantResolveFailed
	default:
		return bookingCauseOther
	}
}

// logBookingFailure emits exactly one structured booking-failure record. Only
// a closed cause class and a stable SHA-256 fingerprint of the raw
// subject/token reach the log — never the raw subject, PAN, email or SQL
// prose (TKT-394 R10). The fingerprint is authz.TokenFingerprint, the same
// log-safe identifier the auth seams use; the tenant-local UUID subject is
// therefore never emitted in the clear.
func logBookingFailure(rpc string, class bookingCauseClass, rawSubject string) {
	authLogWarn("booking failure",
		zap.String("rpc", rpc),
		zap.String("cause_class", string(class)),
		zap.String("fingerprint", authz.TokenFingerprint(rawSubject)))
}
