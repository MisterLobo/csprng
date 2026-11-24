package booking

import "fmt"

// APIError is the endpoint-shaped failure of this package: an HTTP
// status, a stable machine-readable code, and a caller-safe message.
//
// It mirrors the shape availability.APIError already established
// (internal/availability/ports.go) so the eventual fiber handlers in
// internal/server shape booking denials the same way they shape query
// denials, and so a domain test can assert the wire contract without an
// HTTP server.
//
// Message is caller-safe by construction: it names the rule that
// refused, never the stored value that tripped it, and never PII (S1
// posture: no PII in responses beyond the caller's own booking data).
type APIError struct {
	Status  int
	Code    string
	Message string
	// Reason is the finer-grained machine code carried on a denial audit
	// (e.g. "not-owning-party" vs "cross-tenant"). It is set only on
	// authorization denials and is deliberately NOT part of the caller
	// message: a caller learns that it is refused, not how the rule
	// tree is shaped.
	Reason string
}

// Error implements error.
func (e *APIError) Error() string {
	if e == nil {
		return "booking: <nil>"
	}
	if e.Reason != "" {
		return fmt.Sprintf("booking: %d %s (%s)", e.Status, e.Code, e.Reason)
	}
	return fmt.Sprintf("booking: %d %s", e.Status, e.Code)
}

// Machine-readable failure codes. These are the values a client
// branches on; the prose Message is not a contract.
//
// Status discipline:
//   - 401 only when nothing authenticated the request (no token, or no
//     tenant claim). A 401 NEVER carries an audit emission.
//   - 403 for a rule that refused an authenticated caller (wrong role,
//     not the owning party, wrong tenant, refused signature).
//   - 404 for a booking id that does not exist in the caller's tenant —
//     and, deliberately, indistinguishable from a booking that exists in
//     another tenant (no cross-tenant existence oracle).
//   - 409 for a state conflict (illegal transition, idempotency key
//     owned by another caller).
//   - 422 for a well-formed request the domain refuses (bad input
//     shape, unsupported payment event, amount/currency mismatch).
const (
	CodeAuthRequired = "AUTH_REQUIRED"

	CodeForbiddenNotOwningParty = "FORBIDDEN_NOT_OWNING_PARTY"
	CodeForbiddenRole           = "FORBIDDEN_ROLE"
	CodeForbiddenCrossTenant    = "FORBIDDEN_CROSS_TENANT"
	CodeForbiddenTenantMismatch = "FORBIDDEN_TENANT_MISMATCH"
	CodeForbiddenOrgMismatch    = "FORBIDDEN_ORG_MISMATCH"

	CodeBookingNotFound            = "BOOKING_NOT_FOUND"
	CodeBookingEnvelopeUnsupported = "BOOKING_ENVELOPE_UNSUPPORTED"

	CodeIdempotencyKeyConflict  = "IDEMPOTENCY_KEY_CONFLICT"
	CodeIdempotencyKeyNotOpaque = "IDEMPOTENCY_KEY_NOT_OPAQUE"
	CodeIllegalTransition       = "ILLEGAL_TRANSITION"
	// CodeSlotUnavailable is the 409 a caller receives when the slot it
	// asked for is no longer bookable — the window is held by another
	// booking, and the table's exclusion constraint (ADR-007 `Amendment
	// 2026-10-04` §M4) or the in-transaction election refused the row.
	//
	// It is a DISTINCT code inside the EXISTING 409 rather than a reuse of
	// CodeIdempotencyKeyConflict, because the two 409s need different
	// remedies and a client branches on the code: this one means "pick
	// another window, your token is fine", while IDEMPOTENCY_KEY_CONFLICT
	// means "stop reusing this token, the slot is not the problem". Folding
	// them would make a lost slot look like a token collision, and would
	// also erase the duplicate-vs-slot-loss distinction that a same-key
	// race depends on (a duplicate must be handed the original booking,
	// never a conflict).
	CodeSlotUnavailable = "SLOT_UNAVAILABLE"

	CodeValidationFailed  = "VALIDATION_FAILED"
	CodeProviderNotFound  = "PROVIDER_NOT_FOUND"
	CodeProviderInactive  = "PROVIDER_INACTIVE"
	CodeDepositUnknown    = "DEPOSIT_EXPECTATION_UNKNOWN"
	CodeUnsupportedEvent  = "PAYMENT_EVENT_UNSUPPORTED"
	CodeAmountMismatch    = "PAYMENT_AMOUNT_MISMATCH"
	CodeCurrencyMismatch  = "PAYMENT_CURRENCY_MISMATCH"
	CodePaymentSignature  = "PAYMENT_SIGNATURE_INVALID"
	CodePaymentTimestamp  = "PAYMENT_TIMESTAMP_OUT_OF_TOLERANCE"
	CodePaymentEventID    = "PAYMENT_EVENT_ID_INVALID"
	CodeStoreUnavailable  = "BOOKING_STORE_UNAVAILABLE"
	CodeTransitionFailed  = "BOOKING_TRANSITION_FAILED"
	CodeInternalInvariant = "BOOKING_INTERNAL_INVARIANT"
)

// HTTP statuses used by this package. Aliased so the domain layer does
// not import an HTTP framework for four constants.
const (
	StatusUnauthorized  = 401
	StatusForbidden     = 403
	StatusNotFound      = 404
	StatusConflict      = 409
	StatusUnprocessable = 422
	StatusInternal      = 500

	// StatusUnavailable is the fail-closed 503 for an unavailable dependency;
	// it is deliberately distinct from the internal-error 500 above.
	StatusUnavailable = 503
)

// deny403 builds an authorization denial. Reason is the audit reason
// code and is never surfaced to the caller (see APIError.Reason).
func deny403(code, reason, message string) *APIError {
	return &APIError{Status: StatusForbidden, Code: code, Message: message, Reason: reason}
}

// deny401 builds the single unauthenticated shape. It carries no audit
// payload by rule (401 never emits), which is why this constructor takes
// no reason code.
func deny401() *APIError {
	return &APIError{
		Status:  StatusUnauthorized,
		Code:    CodeAuthRequired,
		Message: "authentication is required",
	}
}

// notFound builds the existence-oracle-free 404. The message is
// identical for "absent" and "present in another tenant" on purpose:
// distinguishing them would turn the read endpoint into a tenant
// enumeration oracle.
func notFound() *APIError {
	return &APIError{
		Status:  StatusNotFound,
		Code:    CodeBookingNotFound,
		Message: "booking not found",
	}
}

// unprocessable builds a 422 for a well-formed-but-refused request.
func unprocessable(code, message string) *APIError {
	return &APIError{Status: StatusUnprocessable, Code: code, Message: message}
}

// unavailable builds the fail-closed 503-shaped failure used when the
// store cannot answer. It is deliberately 503 (not 500): the request was
// legitimate, the dependency is not.
func unavailable() *APIError {
	return &APIError{
		Status:  StatusUnavailable,
		Code:    CodeStoreUnavailable,
		Message: "booking data is temporarily unavailable",
	}
}
