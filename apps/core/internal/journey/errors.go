// Typed journey errors (TKT-049 Slice A).
//
// Every failure carries a stable machine-readable Code (the frozen
// ErrorEnvelope vocabulary) plus the HTTP status the gateway
// translates to. Handlers never invent ad-hoc codes: use the
// constructors below so the wire stays frozen-contract-faithful.
package journey

import "fmt"

// Frozen error codes (TKT-049 contract tables + gateway→core leg).
const (
	CodeInvalidSlug       = "invalid_slug"
	CodeSlugTaken         = "slug_taken"
	CodeTenantNotFound    = "tenant_not_found"
	CodeSlugLocked        = "slug_locked"
	CodeInvalidTransition = "invalid_transition"
	CodeUseRetry          = "use_retry"
	CodeInvalidRole       = "invalid_role"
	CodeValidationFailed  = "validation_failed"
)

// Additive codes owned by this slice (auth + seam failures). These
// extend — never replace — the frozen codes: the frozen tables pin
// no auth/seam-failure codes, and an explicit code beats an
// invented one at the boundary. Recorded in the TKT-049 Decision log.
const (
	CodeUnauthorized         = "unauthorized"
	CodeForbidden            = "forbidden"
	CodeProvisionStartFailed = "provision_start_failed"
	// CodePlanConfirmRefused (TKT-316h): the confirm seam refused the
	// plan confirm/change. 422-class on refusal when the audit row
	// commits; 503 (availability, fail-closed) when the audit row cannot
	// commit (TKT-316h QA bridge 2026-11-15). The D8 refusal class is
	// carried by the audit row, never leaked on the wire.
	CodePlanConfirmRefused = "plan_confirm_refused"
	// CodePaymentBackendUnavailable (TKT-316g): the payment seam is
	// unavailable (no backend constructed at this altitude, the venue
	// refused, or the Stripe call failed). 503-class availability —
	// never a fabricated success, never a guess.
	CodePaymentBackendUnavailable = "payment_unavailable"
	// CodeBootstrapBindUnavailable (TKT-316z fail-closed binding):
	// the bootstrap credential's tenant binding could not be
	// persisted. 503 availability class — CreateTenant must NOT
	// succeed leaving a founder whose own-row PATCH denies 404.
	// The DB cause is kept server-side, never surfaced on the wire.
	CodeBootstrapBindUnavailable = "bootstrap_bind_unavailable"
	// CodeTransitionUnavailable (TKT-368g / ADR-041 D6): the lifecycle
	// carrier is down or the terminal poll timed out. 503-class availability
	// — a visible refusal with the recovery affordance, never a fabricated
	// state advance and never a silent retry loop.
	CodeTransitionUnavailable = "transition_unavailable"
	// RecoveryAffordance is the D6-safe message carried on that refusal. It
	// states the absence honestly and offers an explicit user retry; it never
	// fabricates a status, a member, a plan, or a dashboard figure.
	RecoveryAffordance = "transition service unavailable; retry from the journey status page"
)

// JourneyError is the service-layer failure: a stable Code, a human
// Message (safe to surface — never embeds secrets or tokens), and
// the HTTPStatus the gateway translates to.
type JourneyError struct {
	Code       string
	Message    string
	HTTPStatus int
}

// Error implements error.
func (e *JourneyError) Error() string {
	if e == nil {
		return "<nil journey error>"
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Envelope renders the frozen ErrorEnvelope body.
func (e *JourneyError) Envelope() ErrorEnvelope {
	return ErrorEnvelope{Code: e.Code, Message: e.Message}
}

// AsJourneyError unwraps err to the first *JourneyError in its chain,
// or nil when there is none.
func AsJourneyError(err error) *JourneyError {
	if je, ok := err.(*JourneyError); ok {
		return je
	}
	return nil
}

func errInvalidSlugf(format string, args ...any) *JourneyError {
	return &JourneyError{Code: CodeInvalidSlug, Message: fmt.Sprintf(format, args...), HTTPStatus: 400}
}

func errValidationf(format string, args ...any) *JourneyError {
	return &JourneyError{Code: CodeValidationFailed, Message: fmt.Sprintf(format, args...), HTTPStatus: 422}
}
