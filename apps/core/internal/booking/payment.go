package booking

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The verified payment signal — ADR-007 accepted appendix A1, made
// binding by the parent's CONFLICT-1.
//
// CONFLICT-1 in one line: a dev-fake `payment_received` SHALL NOT bypass
// A1 verification. Signature + timestamp tolerance + dedup on event.id +
// amount/currency assertion, ALL of it, before any PENDING → HELD
// mutation. There is deliberately no other path into HELD in this
// package — no test helper, no "trusted" flag, no internal setter — so a
// bypass cannot be added later without failing the structure of this
// file.
//
// What IS here is a fake-friendly seam, not a payment client: the payment
// port owner lane mints the signal, and this package only decides whether
// it may mutate a booking. Live money movement is out of scope (parent
// Scope), so nothing here charges, refunds, or contacts a provider.

// Payment event types (A1). A1 supersedes §2.3's `charge.succeeded`
// shorthand with the PaymentIntent lifecycle. Only the type that moves a
// booking is handled; anything else is refused fail-closed rather than
// acknowledged, because an acknowledged-but-ignored signal is a silently
// dropped event.
const (
	// EventPaymentIntentSucceeded is the only signal this slice acts on:
	// PENDING → HELD.
	EventPaymentIntentSucceeded = "payment_intent.succeeded"
	// EventPaymentIntentFailed is named here so the refusal is explicit
	// rather than accidental. Its state effect (what a failed payment
	// does to the PENDING hold) belongs to the creation-saga sibling,
	// which owns the hold lifecycle; 188a refuses it with 422 instead of
	// guessing.
	EventPaymentIntentFailed = "payment_intent.payment_failed"
)

// DefaultSignatureTolerance is the accepted skew between a signal's own
// timestamp and the server clock.
//
// PINNED, not defaulted: the parent forbids hardcoded values without a
// dated decision row, so the value and its reasoning are recorded in the
// TKT-188a Decision log (2026-10-04). It is the payment provider's own
// documented default replay window, which is the only defensible choice
// available before the payment-port owner pins its provider: a tighter
// window rejects legitimate signals across clock skew, and a looser one
// widens the replay window A1 exists to close. It is injectable
// (WithSignatureTolerance) so the port owner can retune it without a
// code change here, and a non-positive value is ignored rather than
// disabling the check.
const DefaultSignatureTolerance = 5 * time.Minute

// PaymentSignal is the untrusted payload of a payment webhook.
//
// It carries opaque ids and money only. There is no PII field, and none
// may be added: the payload crosses a trust boundary (and, once the saga
// exists, lands in a workflow history), so A2 applies to it exactly as it
// applies to Temporal args.
type PaymentSignal struct {
	// EventID is the provider's event id — opaque, and the dedup key.
	EventID string
	// EventType is one of the enumerated event names above.
	EventType string
	// BookingID is the opaque booking this signal refers to.
	BookingID string
	// AmountMinor / Currency are what the provider says it charged.
	AmountMinor int64
	Currency    string
	// EventTime is the provider's own timestamp; it is what the
	// tolerance check compares against the server clock.
	EventTime time.Time
	// RawBody is the exact signed bytes. Verification runs over these,
	// never over a re-serialization of the parsed struct — a canonical
	// re-encode would let a valid signature ride a different payload.
	RawBody []byte
	// SignatureHeader is the provider's signature header value.
	SignatureHeader string
}

// PaymentOutcome is the result of a verified payment signal.
type PaymentOutcome struct {
	// Applied is true only when this call performed the PENDING → HELD
	// transition. A duplicate event, an already-HELD booking, and every
	// refusal all report false.
	Applied bool
	// Duplicate is true when the event id was already in the dedup
	// ledger, i.e. this is a provider retry of an already-applied event.
	Duplicate bool
	// Booking is the booking's state after the call. It is returned on a
	// duplicate (so a retrying provider sees the true state) and on
	// success; on a refusal the caller gets an *APIError instead.
	Booking View
}

// SignatureVerifier decides whether a signal is authentic.
//
// It is a port, not an implementation decision this slice gets to have
// forever: the payment-port owner lane supplies the provider scheme. The
// contract that matters here is negative — a Service with NO verifier
// refuses every payment signal, so a missing dependency can never degrade
// into an unverified mutation.
type SignatureVerifier interface {
	// Verify authenticates sig over body at t. Implementations MUST use a
	// constant-time comparison and MUST NOT log the secret, the body, or
	// the signature.
	Verify(sig string, body []byte, t time.Time) error
}

// Alert receives the A1 "mismatch → no transition + alert" notice.
//
// The alert is part of A1's obligation, not decoration: an amount or
// currency mismatch is a signal that something upstream is wrong, and it
// must be visible even though the booking correctly did not move.
type Alert interface {
	// PaymentMismatch reports a refused signal. reason is a stable code,
	// never a payload: no event id, no amount, no body.
	PaymentMismatch(reason string)
}

// AlertFunc adapts a function to Alert.
type AlertFunc func(reason string)

// PaymentMismatch implements Alert.
func (f AlertFunc) PaymentMismatch(reason string) {
	if f != nil {
		f(reason)
	}
}

// HMACVerifier is the reference SignatureVerifier: HMAC-SHA256 over
// `{unixSeconds}.{body}`, hex encoded, compared in constant time.
//
// It exists so the verify-before-mutate ordering is provable end to end
// with no provider account: a test signs with the same helper and a
// tampered byte fails. The payment-port owner lane replaces it with the
// provider's scheme (same interface, same ordering); if the provider's
// scheme is not HMAC-SHA256, this type goes away and nothing else in
// this package changes.
//
// The secret is held as a []byte and is never rendered, never compared
// as a string, and never included in an error.
type HMACVerifier struct {
	secret []byte
}

// NewHMACVerifier returns a verifier over secret. An empty secret is
// refused: an HMAC with an empty key authenticates nothing, and a
// verifier that accepts one would make every signal "valid".
func NewHMACVerifier(secret []byte) (*HMACVerifier, error) {
	if len(secret) == 0 {
		return nil, errors.New("booking: payment signature secret is empty")
	}
	key := make([]byte, len(secret))
	copy(key, secret)
	return &HMACVerifier{secret: key}, nil
}

// Sign returns the header value this verifier accepts for body at t. It
// exists for the producer side (a fake emitter in tests, and eventually
// the payment port); a verifier that cannot produce its own signature
// cannot be tested without a second implementation of the same scheme.
func (v *HMACVerifier) Sign(body []byte, t time.Time) string {
	if v == nil {
		return ""
	}
	mac := hmac.New(sha256.New, v.secret)
	fmt.Fprintf(mac, "%d.", t.Unix())
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// Verify implements SignatureVerifier.
func (v *HMACVerifier) Verify(sig string, body []byte, t time.Time) error {
	if v == nil || len(v.secret) == 0 {
		return errors.New("booking: payment signature verifier is not configured")
	}
	if strings.TrimSpace(sig) == "" {
		return errors.New("booking: payment signature header is empty")
	}
	provided, err := hex.DecodeString(strings.TrimSpace(sig))
	if err != nil {
		return errors.New("booking: payment signature header is not hex")
	}
	mac := hmac.New(sha256.New, v.secret)
	fmt.Fprintf(mac, "%d.", t.Unix())
	mac.Write(body)
	expected := mac.Sum(nil)
	if subtle.ConstantTimeCompare(provided, expected) != 1 {
		return errors.New("booking: payment signature does not match")
	}
	return nil
}

// ApplyPaymentSignal is the CONFLICT-1 endpoint: a payment signal may
// move PENDING → HELD only after ALL FOUR checks pass, in A1's order.
//
//	signature → timestamp tolerance → event.id dedup → amount/currency
//	assertion → transition
//
// Every refusal returns before any mutation, so "mismatch transitions
// nothing" is a property of the control flow rather than of a rollback.
// The order is A1's and each step is load-bearing:
//
//   - signature before tolerance, because an unsigned timestamp is not
//     evidence of anything and must not steer the replay window;
//   - tolerance before dedup, so a stale replay is refused as stale
//     rather than silently absorbed as a duplicate;
//   - dedup before the amount assertion, because a duplicate has already
//     been asserted once and must not re-alert;
//   - assertion last, immediately before the only write in this
//     function.
//
// kid is the tenant scope, supplied by the edge from the tenant-scoped
// endpoint-secret mapping — NEVER from the payload. A webhook body is
// attacker-controlled input; if the body chose its own tenant scope, the
// amount assertion would be compared against another tenant's deposit.
//
// No A3 caller check applies here: this is not a tenant user. The
// authentication IS the signature, and the ownership check is that the
// named booking exists in the supplied tenant scope.
func (s *Service) ApplyPaymentSignal(ctx context.Context, kid string, sig PaymentSignal) (PaymentOutcome, *APIError) {
	if s == nil || s.store == nil {
		return PaymentOutcome{}, unavailable()
	}
	if strings.TrimSpace(kid) == "" {
		return PaymentOutcome{}, unprocessable(CodePaymentEventID, "tenant scope is required")
	}
	if strings.TrimSpace(sig.EventID) == "" {
		return PaymentOutcome{}, unprocessable(CodePaymentEventID, "payment event id is required")
	}
	if strings.TrimSpace(sig.BookingID) == "" {
		return PaymentOutcome{}, unprocessable(CodeValidationFailed, "payment event names no booking")
	}

	// 0. Event-type allowlist. Fail closed on anything outside it,
	// including A1's payment_failed, whose state effect belongs to the
	// creation-saga sibling.
	switch sig.EventType {
	case EventPaymentIntentSucceeded:
	case EventPaymentIntentFailed:
		return PaymentOutcome{}, unprocessable(CodeUnsupportedEvent,
			"this payment event type has no transition on this endpoint")
	default:
		return PaymentOutcome{}, unprocessable(CodeUnsupportedEvent,
			"payment event type is not recognised")
	}

	// 1. Signature.
	if s.verifier == nil {
		// Fail closed: with no verifier nothing can be authenticated,
		// so nothing may mutate. This is the structural half of
		// CONFLICT-1 — the "just trust it" path does not exist.
		return PaymentOutcome{}, deny403(CodePaymentSignature, "signature-verifier-unconfigured",
			"payment signals cannot be verified")
	}
	if sig.EventTime.IsZero() {
		return PaymentOutcome{}, unprocessable(CodePaymentTimestamp, "payment event timestamp is required")
	}
	if err := s.verifier.Verify(sig.SignatureHeader, sig.RawBody, sig.EventTime); err != nil {
		return PaymentOutcome{}, deny403(CodePaymentSignature, "signature-invalid",
			"payment signal signature is not valid")
	}

	// 2. Timestamp tolerance, against the server clock (not the
	// payload's): a signal from outside the window is refused whether it
	// is stale or implausibly far in the future.
	now := s.clock()
	skew := now.Sub(sig.EventTime)
	if skew < 0 {
		skew = -skew
	}
	if skew > s.tolerance {
		return PaymentOutcome{}, deny403(CodePaymentTimestamp, "timestamp-outside-tolerance",
			"payment signal timestamp is outside the accepted window")
	}

	// 3. Dedup on event.id. A provider retry of an already-applied event
	// is a success no-op, answered with the booking's true state.
	seen, err := s.store.SeenPaymentEvent(ctx, kid, sig.EventID)
	if err != nil {
		return PaymentOutcome{}, storeError(err)
	}
	if seen {
		rec, getErr := s.store.Get(ctx, kid, sig.BookingID)
		if getErr != nil {
			return PaymentOutcome{}, storeError(getErr)
		}
		return PaymentOutcome{Duplicate: true, Booking: viewOf(rec)}, nil
	}

	// 4. Amount and currency assertion against the SERVER-RESOLVED
	// deposit for this booking. Absent expectation is a refusal, never
	// "assume it matches".
	expected, err := s.store.ExpectedDeposit(ctx, kid, sig.BookingID)
	if err != nil {
		if errors.Is(err, ErrDepositUnknown) {
			s.alert("deposit-expectation-unknown")
			return PaymentOutcome{}, unprocessable(CodeDepositUnknown,
				"no deposit expectation is established for this booking")
		}
		return PaymentOutcome{}, storeError(err)
	}
	if expected.AmountMinor != sig.AmountMinor {
		s.alert("amount-mismatch")
		return PaymentOutcome{}, unprocessable(CodeAmountMismatch,
			"payment amount does not match the booking deposit")
	}
	if !currenciesEqual(expected.Currency, sig.Currency) {
		s.alert("currency-mismatch")
		return PaymentOutcome{}, unprocessable(CodeCurrencyMismatch,
			"payment currency does not match the booking deposit")
	}

	// 5. The only mutation in this file. Expected-state, so a second
	// signal that slipped past dedup (a genuine concurrency race, which
	// the adversarial sibling proves) cannot double-apply: it finds the
	// row no longer PENDING.
	updated, err := s.store.Transition(ctx, kid, sig.BookingID, Transition{
		From: StatusPending,
		To:   StatusHeld,
		At:   now,
		// Actor stays empty: the driver is the payment port, not a tenant
		// user, and an audit row must never attribute it to one.
	})
	if err != nil {
		if errors.Is(err, ErrIllegalTransition) {
			return PaymentOutcome{}, &APIError{
				Status:  StatusConflict,
				Code:    CodeIllegalTransition,
				Message: "booking is not awaiting payment",
				Reason:  "illegal-transition",
			}
		}
		return PaymentOutcome{}, storeError(err)
	}
	if err := s.store.MarkPaymentEvent(ctx, kid, sig.EventID, sig.BookingID); err != nil {
		// The transition landed but the ledger write failed. Reporting a
		// success would let a provider retry, and the retry would find
		// the row already HELD — so the failure is reported honestly and
		// the operator sees it. The reverse order (ledger first) would
		// instead risk a ledger entry for a transition that never
		// happened, which is the worse of the two: it would silently
		// swallow the real event forever.
		return PaymentOutcome{}, storeError(err)
	}
	return PaymentOutcome{Applied: true, Booking: viewOf(updated)}, nil
}

// alert reports an A1 mismatch notice. A nil sink is safe: the refusal
// already happened, so losing the notice cannot turn a refusal into a
// mutation.
func (s *Service) alert(reason string) {
	if s == nil || s.alerts == nil {
		return
	}
	s.alerts.PaymentMismatch(reason)
}

// currenciesEqual compares ISO-4217 codes case-insensitively. A payment
// provider may report "eur" where the deposit is stored "EUR"; that is a
// spelling difference, not a currency difference, and refusing it would
// strand a paid booking in PENDING.
func currenciesEqual(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
