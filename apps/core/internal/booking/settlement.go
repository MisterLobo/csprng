package booking

import (
	"context"
	"errors"
	"fmt"
)

// The two seams every transition that ENDS A HOLD has to settle (TKT-188c).
//
// ADR-007 §2.3 does not describe a state write. It describes, in the
// "Actions" column, what else has to happen: a full refund, a released
// slot, a cancelled confirmation timer. Those effects are the reason this
// file exists, and they are the reason it exists ONCE:
//
//   - The MONEY seam is a single function, settleRefund, called by every
//     path that returns a booking's deposit: the provider reject, the
//     consumer cancel out of HELD, and Timer-B's hold expiry. Three copies
//     of a refund ordering is three chances to get the ordering wrong, and
//     the ordering (refund BEFORE the state write) is what keeps a failed
//     transition recoverable.
//   - The TIMER seam is a single function on the service, stopHoldTimer,
//     called by every path that ends a hold (confirm, reject, cancel out of
//     HELD). Timer-B is the only timer that moves money, so a hold that
//     resolves without stopping it is a refund against a booking that is
//     no longer a hold.
//
// # THE REFUND IDEMPOTENCY KEY IS PER DEPOSIT, NOT PER REASON
//
// This is the answer to the refund-before-transition race 188b flagged, and
// it is structural rather than defensive: there is ONE key per booking's
// deposit, whatever the reason. `RefundIdempotencyKey` deliberately does NOT
// encode the reason, so the hold expiry and a consumer cancel racing each
// other present the SAME key to the payment port. The port contract already
// requires idempotency on the key (see PaymentPort), so the second caller
// receives the FIRST caller's receipt with Applied=false and no money moves
// twice. Distinct reason-keyed strings would have made that race a
// double-refund, and nothing else in the engine could have caught it.
//
// The cost is stated rather than hidden: a second, LEGITIMATE refund
// against the same deposit (a partial refund under §5 policy, then the
// remainder) cannot be expressed without a second sequence in the key and a
// durable record of what has already been refunded. That durable record is
// the `payments` table, which has no migration yet and belongs to the
// payment-port owner lane. Until it exists, one key per deposit is the only
// safe choice: the alternative's failure mode is a silently swallowed
// refund.

// Refund reasons — stable machine codes carried on the event and in the
// payment provider's metadata. Never prose, never a payload value.
//
// SPELLING: these are hyphenated, matching the reasons 188b already ships
// (ReasonPendingExpiry, ReasonHoldExpiry, ReasonSlotLost). The audit
// emitter's `trigger` vocabulary (internal/audit) is a DIFFERENT closed set
// with underscores; whoever writes the signed adapter maps between them, and
// both sets are pinned by tests in their own packages rather than merged
// here.
const (
	// ReasonConsumerCancel is a consumer cancelling their own booking. The
	// money effect depends on the ORIGIN state, not on this code: out of
	// PENDING there is nothing to refund, out of HELD there is a full one.
	ReasonConsumerCancel = "consumer-cancelled"

	// ReasonProviderApproved is the provider confirming a hold.
	ReasonProviderApproved = "provider-approved"

	// ReasonProviderRejected is the provider rejecting a hold. §2.3 pairs
	// it with a full refund.
	ReasonProviderRejected = "provider-rejected"
)

// Cancellation reason classes written to bookings.cancel_reason. Closed on
// purpose: the column takes a code from this list and nothing else, so no
// caller text and no PII can reach it.
//
// The soft-lock-lost class is 188b's §3.1 step-4 compensation and is listed
// here so the whole vocabulary has one home; a consumer cancellation and a
// lost slot race are the same terminal state for very different reasons, and
// the row has to say which happened.
const (
	// ReasonCancelByConsumer is a consumer cancelling their own booking.
	ReasonCancelByConsumer = ReasonConsumerCancel
	// ReasonCancelSlotLost is the creation saga's soft-lock-loser
	// compensation (saga.go CompensatePending).
	ReasonCancelSlotLost = ReasonSlotLost
)

// cancelReasons is the closed set validateCancelReason checks against.
var cancelReasons = []string{
	ReasonCancelByConsumer,
	ReasonCancelSlotLost,
}

// ValidCancelReason reports whether reason is a cancellation reason code
// this package writes. It is exported so a caller building a row fixture (or
// a reconciler reading one) can ask the same question the write path asks.
func ValidCancelReason(reason string) bool {
	for _, known := range cancelReasons {
		if known == reason {
			return true
		}
	}
	return false
}

// Trigger tokens are the AUDIT vocabulary spelling of the same three
// reasons. They are named here so the mapping between the two closed sets is
// one line per reason instead of a lookup buried in an adapter, and they are
// pinned against internal/audit's closed list by a test in this package.
// They are never written to a row or an event.
const (
	TriggerConsumerCancelled = "consumer_cancelled"
	TriggerProviderApproved  = "provider_approved"
	TriggerProviderRejected  = "provider_rejected"
)

// Alert reason codes for the settlement seams. Named so a typo in one of
// them is a compile error rather than a silently unreachable operator page.
//
// `alertDepositUnknown` and `alertRefundAmountMismatch` are the two codes
// that are ALSO denial-audit reasons, and they are the same strings in both
// vocabularies rather than two spellings of one fact — see the refusal-reason
// block in service.go. One set, one meaning, two channels.
const (
	alertRefundPortUnavailable = "refund-port-unavailable"
	alertRefundFailed          = "refund-failed"
	alertRefundAmountMismatch  = "refund-amount-mismatch"
	alertDepositUnknown        = "deposit-expectation-unknown"
	alertHoldTimerUnavailable  = "hold-timer-unavailable"
	alertHoldTimerSignalFailed = "hold-timer-signal-failed"
	alertRefundTransitionLost  = "refund-settled-before-state-write"
	alertPaymentFailed         = "payment-failed"
)

// RefundSettlement is the outcome of ONE refund attempt against a
// booking's deposit.
//
// It exists as a value rather than a bool because the interesting outcomes
// are not binary: a REPLAY (the port recognised the key and issued nothing)
// is a success with different meaning from a fresh refund, and it is the
// normal answer when two paths race for the same deposit.
type RefundSettlement struct {
	// Refunded reports that the deposit is no longer held by the platform —
	// either because this call refunded it, or because an earlier call with
	// the same idempotency key did.
	Refunded bool
	// Replay reports that THIS call issued nothing: the port recognised
	// RefundRequest.IdempotencyKey and returned the original receipt. It is
	// a success, never an error (see RefundReceipt.Applied).
	Replay bool
	// RefundID is the provider's opaque refund id (A6: never rendered).
	RefundID string
	// Amount is what the provider reported, already asserted equal to what
	// was asked for.
	Amount Money
}

// settleRefund is the package's single money step: resolve nothing, decide
// nothing, verify the receipt, report what happened.
//
// It performs the refund of exactly req.Amount and REFUSES, in this order:
//
//   - no port wired → ErrRefundPortUnavailable (fail closed: settling a
//     paid booking with no money seam would strand the customer's funds);
//   - the port failed → the port's error, unchanged, so the caller's retry
//     policy still sees the real failure;
//   - the port reported a different amount or currency →
//     ErrRefundAmountMismatch, because a provider that did not refund what
//     it was asked for has not discharged the obligation and the caller
//     must not record it as discharged.
//
// notice is the alert channel. It is called on every refusal; a nil notice
// is survivable (the refusal already happened, so losing a page cannot turn
// a refusal into a settlement).
func settleRefund(ctx context.Context, port PaymentPort, req RefundRequest, notice func(string)) (RefundSettlement, error) {
	if port == nil {
		if notice != nil {
			notice(alertRefundPortUnavailable)
		}
		return RefundSettlement{}, ErrRefundPortUnavailable
	}
	receipt, err := port.Refund(ctx, req)
	if err != nil {
		if notice != nil {
			notice(alertRefundFailed)
		}
		return RefundSettlement{}, err
	}
	if receipt.Amount.AmountMinor != req.Amount.AmountMinor || !currenciesEqual(receipt.Amount.Currency, req.Amount.Currency) {
		if notice != nil {
			notice(alertRefundAmountMismatch)
		}
		return RefundSettlement{}, ErrRefundAmountMismatch
	}
	return RefundSettlement{
		Refunded: true,
		Replay:   !receipt.Applied,
		RefundID: receipt.RefundID,
		Amount:   receipt.Amount,
	}, nil
}

// resolveDeposit returns the booking's deposit expectation through the
// Store port (which is where the payment-port lane's DepositResolver lands).
//
// ErrDepositUnknown is a REFUSAL and never a zero amount: A1 applies the
// same rule in the other direction (an unknown expectation must not be
// assumed to match a payment), and a refund of an assumed-zero deposit is
// the same class of error. `payments` still has no migration, so this is
// the honest state of the durable store, not a gap in the rule.
func resolveDeposit(ctx context.Context, store Store, kid, bookingID string, notice func(string)) (Money, error) {
	deposit, err := store.ExpectedDeposit(ctx, kid, bookingID)
	if err != nil {
		if errors.Is(err, ErrDepositUnknown) && notice != nil {
			notice(alertDepositUnknown)
		}
		return Money{}, err
	}
	if deposit.AmountMinor <= 0 || deposit.Currency == "" {
		// A zero/empty expectation is the same fact as an absent one: there
		// is no amount to move. Refusing here keeps the refund amount a
		// resolved value, never a default.
		if notice != nil {
			notice(alertDepositUnknown)
		}
		return Money{}, ErrDepositUnknown
	}
	return deposit, nil
}

// RefundIdempotencyKey builds the stored refund key for a booking's
// deposit: `booking:{booking_id}:payment:deposit-refund`.
//
// It follows A1's payment namespace (`booking:{booking_id}:payment:{seq}`)
// and carries the same discipline: a booking id, never a consumer id, never
// a slug, never a PII-bearing value.
//
// THE REASON IS NOT IN THE KEY, and that is the whole point — see the file
// header. One deposit, one key, every path: the hold expiry and a consumer
// cancel racing each other cannot both move the money, because the port sees
// the same idempotency key twice and the second call is a replay.
//
// The slot holds a descriptive token where A1 writes `{seq}`, which is a
// deliberate reading of that placeholder rather than a violation of it: a
// numeric sequence implies a durable ledger of what has already been
// refunded, and that ledger is the unmigrated `payments` table. The first
// deposit refund is the only one this package can prove is safe, so it is
// the only one the key names.
func RefundIdempotencyKey(bookingID string) string {
	return "booking:" + bookingID + ":payment:deposit-refund"
}

// RefundRequestFor builds the refund ask for a booking's deposit. It is the
// single constructor so the key, the amount, and the reason cannot be mixed
// up between two callers that must agree on all three.
func RefundRequestFor(kid, bookingID string, deposit Money, reason string) RefundRequest {
	return RefundRequest{
		TenantScope:    kid,
		BookingID:      bookingID,
		IdempotencyKey: RefundIdempotencyKey(bookingID),
		Amount:         deposit,
		Reason:         reason,
	}
}

// HoldRef names one booking whose hold has stopped being a hold, so
// Timer-B can be stopped.
//
// It carries the reached state because the receiver logs it and the
// workflow reports it; it is the state machine's own vocabulary read back
// from the store, never a claim from a caller.
type HoldRef struct {
	TenantScope string
	BookingID   string
	Status      Status
}

// Validate checks the reference a timer-cancel carries. The booking id must
// be a uuid and the scope a bare opaque id for the same reason
// CreationWorkflowID checks them: both halves end up in a workflow identity,
// and a scope carrying the separator would let one tenant forge another's.
func (r HoldRef) Validate() error {
	if err := ValidateTenantScope(r.TenantScope); err != nil {
		return err
	}
	if err := ValidateOpaqueRef("booking id", r.BookingID, true); err != nil {
		return err
	}
	if !r.Status.IsValid() {
		return errors.New("booking: hold resolution names no canonical state")
	}
	return nil
}

// HoldResolver stops the ADR-007 §3.1 hold-expiry timer (Timer-B).
//
// WHY IT IS A PORT: Timer-B lives inside a Temporal workflow, and this
// package's transition paths are ordinary endpoint calls. Coupling a
// booking transition to a Temporal client would make every provider confirm
// require a workflow round trip. The seam is one call, it is optional, and
// the workflow-side implementation is workflow.go's TemporalHoldResolver.
//
// IT IS OPTIONAL AND ITS FAILURE IS NOT FATAL, which is a decision rather
// than an omission. Timer-B's own compensation re-reads the row before it
// refunds (SagaService.ExpireHold) and refuses to move money for anything
// that is not HELD, so a lost signal costs a timer firing and an alert, not a
// refund against a confirmed booking. Failing the confirm instead would
// report a lie: the row IS confirmed, and a client that retried would only
// get a 409 on an already-completed action.
type HoldResolver interface {
	// ResolveHold reports that the hold for ref reached ref.Status, which is
	// what cancels Timer-B.
	ResolveHold(ctx context.Context, ref HoldRef) error
}

// HoldResolverFunc adapts a function to HoldResolver.
type HoldResolverFunc func(ctx context.Context, ref HoldRef) error

// ResolveHold implements HoldResolver.
func (f HoldResolverFunc) ResolveHold(ctx context.Context, ref HoldRef) error {
	if f == nil {
		return ErrHoldResolverUnconfigured
	}
	return f(ctx, ref)
}

// ErrHoldResolverUnconfigured means no timer seam is wired. The transition
// still happens; the outcome reports the timer as pending and raises an
// alert, so the gap is visible rather than silent.
var ErrHoldResolverUnconfigured = errors.New("booking: hold timer resolver is not configured")

// HoldResolution is what the timer seam reported. Exactly one of Stopped /
// Pending is true on a normal run, and Pending is the honest answer for both
// "no resolver wired" and "the signal was refused".
type HoldResolution struct {
	// Stopped reports that Timer-B is cancelled: the hold no longer has a
	// refund clock running against it.
	Stopped bool
	// Pending reports that the timer could NOT be stopped and the caller
	// must treat Timer-B as still armed.
	Pending bool
}

// stopHoldTimer is the one place a terminal-with-no-hold transition reaches
// the timer seam.
//
// IT NEVER FAILS THE CALLER. The state write has already happened, and the
// two defences behind a lost signal are (a) Timer-B's own pre-read, which
// refuses to refund anything that is not HELD, and (b) the alert, which puts
// the gap in front of an operator. Refusing a completed confirm over a
// timer signal would be a worse lie than the one it prevents.
func (s *Service) stopHoldTimer(ctx context.Context, kid, bookingID string, status Status) HoldResolution {
	if s == nil {
		return HoldResolution{Pending: true}
	}
	ref := HoldRef{TenantScope: kid, BookingID: bookingID, Status: status}
	if s.holds == nil {
		s.alert(alertHoldTimerUnavailable)
		return HoldResolution{Pending: true}
	}
	if err := ref.Validate(); err != nil {
		s.alert(alertHoldTimerSignalFailed)
		return HoldResolution{Pending: true}
	}
	if err := s.holds.ResolveHold(ctx, ref); err != nil {
		s.alert(alertHoldTimerSignalFailed)
		return HoldResolution{Pending: true}
	}
	return HoldResolution{Stopped: true}
}

// validateCancelReason is the closed-vocabulary check for a stored
// cancellation reason class. It is called by the domain before a Transition
// is built, so an unrecognised code is a caller bug in this package rather
// than free text that reaches a column.
func validateCancelReason(reason string) error {
	if reason == "" {
		return errors.New("booking: a cancellation reason code is required")
	}
	for _, known := range cancelReasons {
		if known == reason {
			return nil
		}
	}
	return fmt.Errorf("booking: %q is not a cancellation reason code", reason)
}
