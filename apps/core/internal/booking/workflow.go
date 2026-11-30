package booking

import (
	"context"
	"errors"
	"time"

	"github.com/csprng/core/internal/authz"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
)

// The ADR-007 §3.1 booking-creation workflow (TKT-188b), on Temporal.
//
// # TRANSPORT: Temporal, and that is a ruled constraint, not a preference
//
// ADR-007 §3 puts these workflows in the `csprng-saga` namespace, and the
// parent Scope says "timers build on Temporal per §3 until the
// Temporal-vs-NATS timer-home ruling lands (ADR-007:825, TKT-155d:74); no
// timer code on another transport without an architect ruling". Every delay
// in this file is therefore a Temporal timer. Nothing here uses
// time.After, time.Sleep, a goroutine, a random source, or an ambient clock:
// a Temporal workflow must be a deterministic function of its history, so
// the only clock it reads is workflow.Now, and the only waiting it does is a
// timer or a signal.
//
// # The two timers are one workflow and two compensations
//
// Timer-A: `PENDING → EXPIRED` at 15 minutes — slot released, NO refund.
// Timer-B: `HELD → EXPIRED` at 48 hours — FULL refund through the payment
// port, slot released.
//
// They are separate timers with separate delays, separate timer identities,
// separate activities, separate domain functions, and separate tests,
// because ADR-007 §2.3 gives the two edges different money effects: a
// PENDING booking holds no captured funds, a HELD one does. They share one
// workflow only so that the saga has a single owner for the booking's
// lifetime; the compensations are never reachable through one code path.
//
// # What the workflow does, in §3.1's order
//
//  1. CheckIdempotency  — a replay returns the original row and starts no
//     timer, writes no row, takes no lock.
//  2. ValidateSlot      — a taken slot fails the workflow with no
//     compensation (§3.1: "Slot taken → workflow fails,
//     no compensation needed").
//  3. ReserveSlot       — PENDING record + slot soft-lock, one winner.
//  4. TIMER-A (15 min)  — raced against the payment signal.
//     5a. payment signal   — the row is re-read; only an actually-HELD row
//     cancels Timer-A and starts TIMER-B (48 h).
//     5b. TIMER-A fires    — PENDING → EXPIRED, slot released, NO refund.
//  6. TIMER-B (48 h)    — raced against the hold-resolved signal.
//     7a. hold resolved    — Timer-B cancelled, workflow completes (the
//     confirm / reject / cancel paths signal here).
//     7b. TIMER-B fires    — HELD → EXPIRED, FULL refund, expiry event.
//
// # Why the workflow stays alive across Timer-B
//
// §3.1's pseudo-code returns as soon as the payment signal arrives, but the
// 48h confirmation timer IS the compensation that returns a paid booking's
// money, and a Temporal timer dies with the workflow that created it.
// Returning at HELD would delete Timer-B. So the workflow waits out the
// hold window and completes when the hold resolves (a sibling signals it)
// or expires (Timer-B fires).
//
// # Workflow ID
//
// `{tenant_id}:booking:create:{booking_id}` — §3.1 verbatim, built from the
// opaque tid (never a slug) and a server-minted booking id (never a user
// reference) per A6. Temporal dedupes on this id, so a retried create for
// one logical booking does not start a second saga.
//
// # Worker registration (production, for whoever wires this)
//
//	worker.Options{DisableRegistrationAliasing: true}
//	w.RegisterWorkflowWithOptions(booking.BookingCreationWorkflow,
//	    workflow.RegisterWorkflowOptions{Name: booking.WorkflowTypeCreate})
//	w.RegisterActivityWithOptions(&booking.CreationActivities{Saga: saga},
//	    activity.RegisterOptions{Name: "Booking"})
//
// RegisterBookingCreationWorker registers the booking creation saga's
// workflow and activity set on the provided worker. The caller supplies a
// SagaService wired with the domain layer's real ports. The worker MUST
// be created with worker.Options{DisableRegistrationAliasing: true} so the
// string-name activity registration resolves correctly against the
// ActivityXxx constants the workflow invokes by name.
func RegisterBookingCreationWorker(w worker.Registry, saga *SagaService) {
	w.RegisterWorkflowWithOptions(BookingCreationWorkflow,
		workflow.RegisterOptions{Name: WorkflowTypeCreate})
	w.RegisterActivityWithOptions(&CreationActivities{Saga: saga},
		activity.RegisterOptions{Name: ActivityNamePrefix})
}

// The `Name: "Booking"` prefix is what makes the registered activity names
// equal the ActivityXxx constants this workflow invokes by string.
// DisableRegistrationAliasing is REQUIRED alongside it: with aliasing on,
// the string name and the function reference are both registered and a
// deployed worker can answer an activity call with the wrong binding.
const (
	// WorkflowTypeCreate is the registered Temporal workflow type for the
	// creation saga; it matches §3.1's function name.
	WorkflowTypeCreate = "BookingCreation"

	// ActivityNamePrefix is the registration prefix that produces the
	// activity names below from CreationActivities' method names.
	ActivityNamePrefix = "Booking"
)

// Activity type names, as they appear in workflow history and on the wire.
// They are constants because the workflow invokes activities by string: a
// mismatch between the invoking constant and the registered name is a
// workflow that fails at runtime against a deployed worker.
const (
	ActivityCheckIdempotency  = ActivityNamePrefix + "CheckIdempotency"
	ActivityValidateSlot      = ActivityNamePrefix + "ValidateSlot"
	ActivityReserveSlot       = ActivityNamePrefix + "ReserveSlot"
	ActivityExpirePending     = ActivityNamePrefix + "ExpirePending"
	ActivityExpireHold        = ActivityNamePrefix + "ExpireHold"
	ActivityLoadHoldState     = ActivityNamePrefix + "LoadHoldState"
	ActivityCompensatePending = ActivityNamePrefix + "CompensatePending"
)

// Activity execution pins. Pinned rather than tuned ambiently, because the
// parent forbids a hardcoded value without a recorded decision row.
const (
	// ActivityTimeout is the per-attempt ceiling for every activity in
	// this workflow. Each does a handful of statements against the tenant
	// schema plus — for the hold expiry — one call to the payment port. A
	// minute is far above a healthy attempt and far below the point where a
	// stuck attempt is worth killing.
	ActivityTimeout = time.Minute

	// ActivityMaxAttempts bounds retries. Only the hold expiry is
	// idempotency-sensitive and it carries a namespaced idempotency key,
	// so retrying is safe; three attempts matches the frozen per-activity
	// budget the provisioning lane already uses (internal/journey
	// MaxActivityAttempts).
	ActivityMaxAttempts = 3
)

// Signal names. Both signals are re-verified against the store before they
// can move anything, because a signal is a message on a channel and only the
// store says what actually happened.
const (
	// SignalPaymentVerified is sent by the payment port lane AFTER the
	// CONFLICT-1 seam applied and verified a signal — never before, and
	// never by a client. The workflow does not trust it: it re-reads the
	// row and starts Timer-B only if the row really is HELD, so a forged
	// or replayed signal cannot buy the one timer that moves money.
	SignalPaymentVerified = "PaymentVerified"

	// SignalHoldResolved is sent by the confirm / cancel paths once the
	// hold stops being a hold (CONFIRMED, RELEASED, or CANCELLED). It
	// carries no money effect: it only cancels Timer-B, because the money
	// movement for those transitions belongs to the sibling slice that
	// owns them.
	SignalHoldResolved = "HoldResolved"

	// SignalTimerOverride is DEV-ONLY (TKT-156e): the noop payment
	// simulation sends it for ONE booking, immediately before
	// SignalPaymentVerified, to shorten that booking's two expiry timers to
	// DevTimerDuration. Production never sends it. The workflow accepts at
	// most one per run, only from its own tenant/booking identity, and only
	// while Timer-A is still running — repeated or foreign signals cannot
	// push the unpaid window forward.
	SignalTimerOverride = "TimerOverride"
)

// PaymentVerifiedSignal is the PaymentVerified payload: the opaque tenant
// scope, booking id, and provider event id. Nothing else.
//
// It deliberately does NOT carry an amount, a currency, a status, or a
// "succeeded" flag. The workflow learns what happened from the store, so a
// payload cannot assert a state by claiming to.
type PaymentVerifiedSignal struct {
	TenantScope string
	BookingID   string
	EventID     string
}

// HoldResolvedSignal is the HoldResolved payload: which state the hold
// reached. The state is informational — the store is still the authority,
// and the workflow reports whatever the store says.
type HoldResolvedSignal struct {
	TenantScope string
	BookingID   string
	Status      Status
}

// TimerOverrideSignal is the DEV-ONLY TimerOverride payload (TKT-156e). It
// carries no money effect and no client-supplied value: both durations are
// minted server-side by the dev orchestrator from DevTimerDuration. The
// workflow validates the tenant scope, booking id and both positive delays
// before honoring it, and accepts at most one per run. Production never
// sends this signal, so a production execution keeps the 15m/48h constants.
type TimerOverrideSignal struct {
	TenantScope string
	BookingID   string
	TimerADelay time.Duration
	TimerBDelay time.Duration
}

// CreationResult is the workflow's return value: what happened to the
// booking, in this package's vocabulary. Opaque ids, states, and the two
// money flags — no party, no amount, no key, no PII.
type CreationResult struct {
	BookingID string
	// Replayed reports an idempotent replay: the row already existed,
	// nothing was written, and no timer was started.
	Replayed bool
	// FinalStatus is the booking's state when the workflow completed.
	FinalStatus Status
	// Timer names which timer governed the completion (TimerNameA,
	// TimerNameB), empty for a replay.
	Timer string
	// SlotReleased / Refunded / RefundID are the compensation effects.
	// Refunded is only ever true for Timer-B.
	SlotReleased bool
	Refunded     bool
	RefundID     string
	// EventEmitted / EventPending carry the event seam's state out of the
	// workflow, so a caller can see a pending event instead of assuming a
	// delivered one.
	EventEmitted bool
	EventPending bool
	// Expired is true when a timer performed the terminal transition.
	Expired bool
	// IgnoredPaymentSignals counts payment signals that arrived while the
	// booking was not HELD — signals that were refused rather than
	// believed. It makes the refusal observable instead of silent.
	IgnoredPaymentSignals int
}

// Timer name constants for CreationResult.Timer.
const (
	TimerNameA = "timer-a"
	TimerNameB = "timer-b"
)

// Timer identity suffixes. They are derived from the workflow id so they are
// stable across retries and unique per booking, which is what makes them
// usable as the operator-visible timer identity and as the value an
// activity records.
const (
	// TimerSuffixPendingExpiry is Timer-A (PENDING → EXPIRED, 15 min).
	TimerSuffixPendingExpiry = ":pending-expiry"
	// TimerSuffixHoldExpiry is Timer-B (HELD → EXPIRED, 48 h).
	TimerSuffixHoldExpiry = ":hold-expiry"
)

// CreationWorkflowID builds ADR-007 §3.1's workflow ID:
// `{tenant_id}:booking:create:{booking_id}`.
//
// Both halves are validated as opaque references, and a tenant scope
// carrying the `:` separator is refused, so no value can forge another
// tenant's workflow identity (a kid of "a:booking:create:b" would otherwise
// produce the same id as a booking "b" in tenant "a"). See
// ValidateTenantScope for what the shape check can and cannot prove about
// slugs.
func CreationWorkflowID(kid, bookingID string) (string, error) {
	if err := ValidateTenantScope(kid); err != nil {
		return "", err
	}
	if err := ValidateOpaqueRef("booking id", bookingID, true); err != nil {
		return "", err
	}
	return kid + ":booking:create:" + bookingID, nil
}

// CreationTimerID returns the timer identity for one of the saga's timers:
// the workflow id plus the timer's suffix.
//
// CANCELLATION IN THIS SDK VERSION: go.temporal.io/sdk v1.49 cancels a
// timer by cancelling the workflow context the timer was created under
// (workflow.WithCancel), not by a CancelTimer command; this value is the
// timer Summary the SDK shows in the UI/CLI and the identity the expiry
// activity records. The two are separate concerns and both are pinned here
// so a future SDK swap knows which one is which.
func CreationTimerID(kid, bookingID, suffix string) (string, error) {
	base, err := CreationWorkflowID(kid, bookingID)
	if err != nil {
		return "", err
	}
	switch suffix {
	case TimerSuffixPendingExpiry, TimerSuffixHoldExpiry:
		return base + suffix, nil
	default:
		return "", errors.New("booking: unknown creation timer suffix")
	}
}

// WorkflowSignaller is the narrow Temporal client seam the confirm / reject /
// cancel paths use to stop Timer-B.
//
// IT IS DECLARED WITH THE SDK'S OWN SIGNATURE on purpose, so a
// `client.Client` satisfies it with no adapter at all (see the compile-time
// pin below) and production wiring cannot drift from what this package
// calls: workflow id, run id (empty = the current run), signal name, and one
// opaque payload. Anything wider — a full client — would let a transition
// path reach a workflow's money or its history from an endpoint handler.
type WorkflowSignaller interface {
	SignalWorkflow(ctx context.Context, workflowID string, runID string, signalName string, arg any) error
}

// compile-time pin: the Temporal client IS a WorkflowSignaller, so wiring is
// a constructor argument and not an adapter this package has to maintain.
var _ WorkflowSignaller = (client.Client)(nil)

// TemporalHoldResolver is the Temporal implementation of HoldResolver: it
// signals ADR-007 §3.1's hold-resolved signal to the creation workflow that
// owns Timer-B.
//
// IT IS A SIGNAL, NOT A CANCEL, and the difference is the point. As
// CreationTimerID records, this SDK version cancels a timer by cancelling the
// workflow context it was created under, so "the timer stopped" can only be
// observed by the workflow itself. The signal is how the workflow learns
// that a hold stopped being a hold; the workflow then cancels its own timer
// context and completes.
//
// The payload carries the reached state so the workflow's own log line and
// result are truthful, and the workflow re-reads the row regardless (phase B
// calls loadHoldState after the signal), so a forged or stale signal cannot
// start or stop anything money-related on its own.
type TemporalHoldResolver struct {
	client WorkflowSignaller
}

// NewTemporalHoldResolver builds the Temporal-backed timer seam. A nil client
// is retained and every call fails closed with ErrHoldResolverUnconfigured —
// which the caller reports as "the timer is still armed" rather than treating
// as a silent success.
func NewTemporalHoldResolver(c WorkflowSignaller) *TemporalHoldResolver {
	return &TemporalHoldResolver{client: c}
}

// ResolveHold implements HoldResolver.
func (r *TemporalHoldResolver) ResolveHold(ctx context.Context, ref HoldRef) error {
	if r == nil || r.client == nil {
		return ErrHoldResolverUnconfigured
	}
	if err := ref.Validate(); err != nil {
		return err
	}
	workflowID, err := CreationWorkflowID(ref.TenantScope, ref.BookingID)
	if err != nil {
		return err
	}
	// An empty run id targets the current run, and the workflow id is already
	// unique per booking (§3.1), so a replayed create cannot make this signal
	// land on a different run.
	return r.client.SignalWorkflow(ctx, workflowID, "", SignalHoldResolved, HoldResolvedSignal{
		TenantScope: ref.TenantScope,
		BookingID:   ref.BookingID,
		Status:      ref.Status,
	})
}

// BookingCreationWorkflow is the §3.1 creation saga.
//
// DETERMINISM: no wall clock, no randomness, no unsorted map iteration over
// a decision, no direct I/O. Every decision reads an activity result or
// workflow.Now; every wait is a timer or a signal.
//
// The money and the state machine live in the domain layer (saga.go), one
// activity away, so this file holds sequencing and timing only — which is
// also why the timer acceptance bars can be proven here and the money rules
// proven without Temporal at all.
func BookingCreationWorkflow(ctx workflow.Context, args CreationArgs) (CreationResult, error) {
	logger := workflow.GetLogger(ctx)

	// A malformed arg is a caller bug, not a saga failure: refuse before
	// any activity runs so nothing is written.
	if err := args.Validate(); err != nil {
		return CreationResult{}, temporal.NewNonRetryableApplicationError(
			"booking creation arguments are invalid", "invalid-args", err)
	}
	if _, err := CreationWorkflowID(args.TenantScope, args.BookingID); err != nil {
		return CreationResult{}, temporal.NewNonRetryableApplicationError(
			"booking creation identity is invalid", "invalid-workflow-id", err)
	}
	timerAID, err := CreationTimerID(args.TenantScope, args.BookingID, TimerSuffixPendingExpiry)
	if err != nil {
		return CreationResult{}, temporal.NewNonRetryableApplicationError(
			"timer identity is invalid", "invalid-timer-id", err)
	}
	timerBID, err := CreationTimerID(args.TenantScope, args.BookingID, TimerSuffixHoldExpiry)
	if err != nil {
		return CreationResult{}, temporal.NewNonRetryableApplicationError(
			"timer identity is invalid", "invalid-timer-id", err)
	}

	actx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: ActivityTimeout,
		RetryPolicy: &temporal.RetryPolicy{
			MaximumAttempts: ActivityMaxAttempts,
		},
	})

	// ---- §3.1 step 1: idempotency check -------------------------------
	var idem IdempotencyOutcome
	if err := workflow.ExecuteActivity(actx, ActivityCheckIdempotency, args).Get(actx, &idem); err != nil {
		return CreationResult{}, err
	}
	if idem.Exists {
		// A replay returns the original row and starts no timer. This is
		// also what stops a retried create from re-arming Timer-A over a
		// booking that is already paid.
		logger.Info("booking creation replayed",
			"booking_id", idem.BookingID, "status", string(idem.Status))
		return CreationResult{
			BookingID:   idem.BookingID,
			Replayed:    true,
			FinalStatus: idem.Status,
		}, nil
	}

	// ---- §3.1 step 2: slot validation (advisory) ----------------------
	var slot SlotCheck
	if err := workflow.ExecuteActivity(actx, ActivityValidateSlot, args).Get(actx, &slot); err != nil {
		// §3.1: a taken slot fails the workflow with NO compensation,
		// because nothing was written and no lock was taken.
		return CreationResult{}, err
	}
	if !slot.Available {
		return CreationResult{}, temporal.NewNonRetryableApplicationError(
			"slot is not available", ErrorTypeSlotUnavailable, ErrSlotUnavailable)
	}

	// ---- §3.1 steps 3+4: PENDING record + slot soft-lock ---------------
	var reservation Reservation
	if err := workflow.ExecuteActivity(actx, ActivityReserveSlot, args).Get(actx, &reservation); err != nil {
		if errors.Is(err, ErrSlotUnavailable) || isActivityError(err, ErrorTypeSlotUnavailable) {
			// The reservation is atomic, so nothing was written. The
			// compensation still runs: it is idempotent, it costs one
			// activity, and it is the path a store implementation that
			// splits the two writes needs.
			var comp Compensation
			compRef := BookingRef{
				TenantScope: args.TenantScope,
				BookingID:   args.BookingID,
				FiredAt:     workflow.Now(ctx),
			}
			if cErr := workflow.ExecuteActivity(actx, ActivityCompensatePending, compRef).Get(actx, &comp); cErr != nil {
				return CreationResult{}, errors.Join(
					temporal.NewNonRetryableApplicationError(
						"slot was taken concurrently", ErrorTypeSlotUnavailable, ErrSlotUnavailable),
					cErr)
			}
			logger.Info("lost the slot election",
				"booking_id", args.BookingID, "compensated", comp.Compensated)
			return CreationResult{}, temporal.NewNonRetryableApplicationError(
				"slot was taken concurrently", ErrorTypeSlotUnavailable, ErrSlotUnavailable)
		}
		return CreationResult{}, err
	}
	if reservation.Deduplicated {
		return CreationResult{
			BookingID:   reservation.BookingID,
			Replayed:    true,
			FinalStatus: reservation.Status,
		}, nil
	}

	result := CreationResult{BookingID: reservation.BookingID, FinalStatus: StatusPending, Timer: TimerNameA}
	hold, err := loadHoldState(actx, args)
	if err != nil {
		return CreationResult{}, err
	}

	// ---- Phase A: the PENDING window (Timer-A vs the payment signal) ----
	//
	// ONE timer for the whole phase. A signal that does not move the
	// booking sends the workflow back to waiting on the SAME timer, never a
	// freshly armed one: re-arming would let anyone who can signal the
	// workflow push the unpaid window forward forever, which is a hold
	// extension the state machine never approved. The ONE exception is the
	// dev-only TimerOverride signal (TKT-156e): a single identity-checked
	// re-arm sent by the dev payment simulation, never by production.
	paymentCh := workflow.GetSignalChannel(ctx, SignalPaymentVerified)
	overrideCh := workflow.GetSignalChannel(ctx, SignalTimerOverride)
	var (
		payment         PaymentVerifiedSignal
		holdA           HoldState
		overrideApplied bool
	)
	// applyDevOverride records one dev override for THIS booking. It never
	// arms a timer itself — the caller decides which timer is still live.
	applyDevOverride := func(ov TimerOverrideSignal) bool {
		if overrideApplied || ov.TenantScope != args.TenantScope ||
			ov.BookingID != args.BookingID || ov.TimerADelay <= 0 || ov.TimerBDelay <= 0 {
			logger.Warn("ignored an invalid dev timer override",
				"booking_id", args.BookingID, "reason", "identity-or-duration")
			return false
		}
		args.TimerADelay = ov.TimerADelay
		args.TimerBDelay = ov.TimerBDelay
		overrideApplied = true
		return true
	}
	// The production constants stay the default. A positive override is a
	// server-side dev input (never client-supplied) and only shortens a
	// timer; zero keeps the constant byte-identical in production.
	aDelay := TimerAPendingExpiry
	if args.TimerADelay > 0 {
		aDelay = args.TimerADelay
	}
	timerCtxA, cancelTimerA := workflow.WithCancel(ctx)
	timerA := workflow.NewTimerWithOptions(timerCtxA, aDelay, workflow.TimerOptions{Summary: timerAID})
	for {
		selector := workflow.NewSelector(ctx)
		selector.AddReceive(paymentCh, func(c workflow.ReceiveChannel, _ bool) {
			// The dev simulation sends TimerOverride first. Drain any queued
			// override here so Timer-B sees the short delay even if the
			// selector picked the payment branch first.
			for {
				var ov TimerOverrideSignal
				if !overrideCh.ReceiveAsync(&ov) {
					break
				}
				applyDevOverride(ov)
			}
			c.Receive(ctx, &payment)
		})
		var overrideReceived bool
		selector.AddReceive(overrideCh, func(c workflow.ReceiveChannel, _ bool) {
			var ov TimerOverrideSignal
			c.Receive(ctx, &ov)
			overrideReceived = applyDevOverride(ov)
		})
		selector.AddFuture(timerA, func(workflow.Future) {})
		selector.Select(ctx)

		if overrideReceived && !timerA.IsReady() {
			// Timer-A has not fired: re-arm it on the dev duration for THIS
			// booking only, once per run. Timer-B reads the same args when
			// the hold window opens. A fired timer is never rescued.
			cancelTimerA()
			timerCtxA, cancelTimerA = workflow.WithCancel(ctx)
			timerA = workflow.NewTimerWithOptions(timerCtxA, args.TimerADelay, workflow.TimerOptions{Summary: timerAID})
			logger.Info("dev timer override applied",
				"booking_id", args.BookingID,
				"timer_a", args.TimerADelay, "timer_b", args.TimerBDelay)
			continue
		}

		// Read the timer's state BEFORE anything can cancel it: cancelling
		// also makes the future ready, so an IsReady() read taken after a
		// cancel could not distinguish "fired" from "cancelled".
		fired := timerA.IsReady()

		holdA, err = loadHoldState(actx, args)
		if err != nil {
			cancelTimerA()
			return CreationResult{}, err
		}

		switch {
		case holdA.Status == StatusHeld:
			// The payment is real. Stop the unpaid-expiry clock: a
			// PENDING -> EXPIRED firing now would release a slot that is
			// held with money behind it.
			if !fired {
				cancelTimerA()
			}
			logger.Info("payment verified; timer-a stopped",
				"booking_id", args.BookingID, "status", string(holdA.Status))
			hold = holdA
			// fall through to phase B
			goto holdWindow

		case holdA.Status != StatusPending:
			// The booking already left PENDING by another path (a cancel, a
			// compensation, an expiry from a previous run). Expiry must
			// not overwrite it, and there is nothing left to wait for.
			cancelTimerA()
			result.FinalStatus = holdA.Status
			result.SlotReleased = !holdA.Status.OccupiesSlot()
			logger.Info("booking left the pending window by another path",
				"booking_id", args.BookingID, "status", string(holdA.Status))
			return result, nil

		case fired:
			// ---- TIMER-A: PENDING -> EXPIRED, slot released, NO refund ----
			var expired Expiry
			ref := BookingRef{
				TenantScope: args.TenantScope,
				BookingID:   args.BookingID,
				FiredAt:     workflow.Now(ctx),
				TimerID:     timerAID,
			}
			if err := workflow.ExecuteActivity(actx, ActivityExpirePending, ref).Get(actx, &expired); err != nil {
				return CreationResult{}, err
			}
			result.FinalStatus = StatusExpired
			result.Expired = expired.Expired
			result.SlotReleased = expired.SlotReleased
			result.EventEmitted = expired.EventEmitted
			result.EventPending = expired.EventPending
			logger.Info("timer-a expired a pending booking",
				"booking_id", args.BookingID, "expired", expired.Expired)
			return result, nil

		default:
			// A signal arrived that did not move the booking: refused, not
			// believed. Timer-A stays the only way out of this phase, on the
			// clock it was armed with, and the refusal is counted.
			result.IgnoredPaymentSignals++
			logger.Info("payment signal did not move the booking; still waiting on timer-a",
				"booking_id", args.BookingID, "status", string(holdA.Status))
		}
	}

holdWindow:
	// ---- Phase B: the HELD window (Timer-B vs the hold-resolved signal) --
	result.FinalStatus = hold.Status
	result.Timer = TimerNameB
	logger.Info("payment hold opened; timer-b armed",
		"booking_id", args.BookingID, "timer", timerBID)

	{
		bDelay := TimerBHoldExpiry
		if args.TimerBDelay > 0 {
			bDelay = args.TimerBDelay
		}
		timerCtx, cancelTimer := workflow.WithCancel(ctx)
		timerB := workflow.NewTimerWithOptions(timerCtx, bDelay, workflow.TimerOptions{Summary: timerBID})
		resolvedCh := workflow.GetSignalChannel(ctx, SignalHoldResolved)
		var resolved HoldResolvedSignal
		selector := workflow.NewSelector(ctx)
		selector.AddReceive(resolvedCh, func(c workflow.ReceiveChannel, _ bool) {
			c.Receive(ctx, &resolved)
		})
		selector.AddFuture(timerB, func(workflow.Future) {})
		selector.Select(ctx)
		fired := timerB.IsReady()

		hold, err = loadHoldState(actx, args)
		if err != nil {
			return CreationResult{}, err
		}

		if !fired {
			// The hold resolved (confirmed / released / cancelled) before
			// the window closed: stop the refund clock. A refund against a
			// confirmed booking is money out of the door.
			cancelTimer()
		}

		if fired && hold.Status == StatusHeld {
			// ---- TIMER-B: HELD → EXPIRED, FULL refund via the port ------
			var expired Expiry
			ref := BookingRef{
				TenantScope: args.TenantScope,
				BookingID:   args.BookingID,
				FiredAt:     workflow.Now(ctx),
				TimerID:     timerBID,
			}
			if err := workflow.ExecuteActivity(actx, ActivityExpireHold, ref).Get(actx, &expired); err != nil {
				// The refund did not succeed, so the row stays HELD and the
				// activity's retry budget is the recovery path. Failing the
				// workflow is the honest report: the hold is unresolved
				// and an operator must see it.
				return CreationResult{}, err
			}
			result.FinalStatus = StatusExpired
			result.Expired = expired.Expired
			result.SlotReleased = expired.SlotReleased
			result.Refunded = expired.Refunded
			result.RefundID = expired.RefundID
			result.EventEmitted = expired.EventEmitted
			result.EventPending = expired.EventPending
			logger.Info("timer-b expired a held booking",
				"booking_id", args.BookingID, "refunded", expired.Refunded)
			return result, nil
		}

		if !hold.Status.IsValid() {
			return CreationResult{}, temporal.NewNonRetryableApplicationError(
				"booking reached a state this workflow cannot name", "unknown-status", nil)
		}
		result.FinalStatus = hold.Status
		logger.Info("hold resolved before the window closed; timer-b stopped",
			"booking_id", args.BookingID, "status", string(hold.Status))
		return result, nil
	}
}

// loadHoldState is the workflow's single re-read helper, so every "what does
// the store say?" question is one activity call with one pinned timeout.
func loadHoldState(ctx workflow.Context, args CreationArgs) (HoldState, error) {
	var hold HoldState
	err := workflow.ExecuteActivity(ctx, ActivityLoadHoldState, BookingRef{
		TenantScope: args.TenantScope,
		BookingID:   args.BookingID,
		// BookingRef.Validate requires a fire time, and a read has none.
		// workflow.Now is the workflow's own deterministic clock, so this
		// is a real instant rather than wall time.
		FiredAt: workflow.Now(ctx),
	}).Get(ctx, &hold)
	return hold, err
}

// CreationActivities binds the domain layer to the workflow.
//
// The binding is the point of the type: the workflow never holds a
// SagaService, so it cannot reach the payment port, the event sink, or the
// store except through a recorded activity. A worker registers this value's
// methods; a test registers the same value against the Temporal test
// environment, which is what makes the timer acceptance bars runnable with
// no server and no venue.
type CreationActivities struct {
	Saga *SagaService
}

// Activity error type names. Temporal flattens a plain Go error returned by
// an activity into an ApplicationError whose type is the Go type name
// ("*errors.errorString"), which loses the sentinel identity a workflow
// branches on. Each domain refusal therefore crosses the boundary as a
// NON-RETRYABLE ApplicationError carrying a stable type string plus the
// original error as its cause — so `errors.Is` still works through the
// cause chain, and a refusal that cannot succeed on retry (a lost slot
// election, a missing money seam, an unknown state) does not burn the
// activity's attempt budget.
const (
	ErrorTypeSlotUnavailable      = "slot-unavailable"
	ErrorTypeSlotOffSchedule      = "slot-off-schedule"
	ErrorTypeTargetUnavailable    = "target-provider-unavailable"
	ErrorTypeRefundPortMissing    = "refund-port-unavailable"
	ErrorTypeDepositUnknown       = "deposit-expectation-unknown"
	ErrorTypeRefundAmountMismatch = "refund-amount-mismatch"
	ErrorTypeSagaUnavailable      = "saga-unavailable"
)

// activityError maps a domain refusal onto a Temporal-safe error. Anything
// unmapped is returned unchanged so an unexpected failure stays retryable.
func activityError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, ErrSlotUnavailable):
		return temporal.NewNonRetryableApplicationError(
			"slot is not available", ErrorTypeSlotUnavailable, err)
	case errors.Is(err, ErrSlotOffSchedule):
		return temporal.NewNonRetryableApplicationError(
			"requested slot is outside the provider schedule", ErrorTypeSlotOffSchedule, err)
	case errors.Is(err, ErrTargetProviderUnavailable):
		return temporal.NewNonRetryableApplicationError(
			"target provider is not bookable", ErrorTypeTargetUnavailable, err)
	case errors.Is(err, ErrRefundPortUnavailable):
		return temporal.NewNonRetryableApplicationError(
			"refund port is not configured", ErrorTypeRefundPortMissing, err)
	case errors.Is(err, ErrDepositUnknown):
		// The expectation can still arrive, so this one IS retryable: the
		// payment port lane owning the deposit column is the fix, and a
		// retry after it lands should succeed rather than needing a new
		// workflow run.
		return temporal.NewApplicationErrorWithCause(
			"no deposit expectation is established", ErrorTypeDepositUnknown, err)
	case errors.Is(err, ErrRefundAmountMismatch):
		// A provider that refunded a different amount is not going to
		// refund the right one on a retry, and retrying risks a second
		// partial refund.
		return temporal.NewNonRetryableApplicationError(
			"refund amount does not match the booking deposit", ErrorTypeRefundAmountMismatch, err)
	case errors.Is(err, ErrSagaUnavailable):
		// Retryable: the store being unreachable is exactly what a retry is
		// for.
		return temporal.NewApplicationErrorWithCause(
			"booking saga store is unavailable", ErrorTypeSagaUnavailable, err)
	default:
		return err
	}
}

// isActivityError reports whether err carries the given stable Temporal
// error type, whether it arrived as the sentinel itself (an in-process
// caller) or as a flattened ApplicationError from an activity.
func isActivityError(err error, errType string) bool {
	if err == nil {
		return false
	}
	var appErr *temporal.ApplicationError
	for e := err; e != nil; {
		if errors.As(e, &appErr) && appErr.Type() == errType {
			return true
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		e = u.Unwrap()
	}
	return false
}

// ActivityOptions returns the pinned activity options for this workflow, so
// a caller building options elsewhere gets the same values rather than a
// second copy of the timeouts.
func ActivityOptions() workflow.ActivityOptions {
	return workflow.ActivityOptions{
		StartToCloseTimeout: ActivityTimeout,
		RetryPolicy: &temporal.RetryPolicy{
			MaximumAttempts: ActivityMaxAttempts,
		},
	}
}

// CheckIdempotency implements ActivityCheckIdempotency.
func (a *CreationActivities) CheckIdempotency(ctx context.Context, args CreationArgs) (IdempotencyOutcome, error) {
	if a == nil || a.Saga == nil {
		return IdempotencyOutcome{}, activityError(ErrSagaUnavailable)
	}
	ctx = authz.WithTenantContext(ctx, &authz.TenantContext{TenantID: args.TenantScope})
	out, err := a.Saga.CheckIdempotency(ctx, args)
	return out, activityError(err)
}

// ValidateSlot implements ActivityValidateSlot.
func (a *CreationActivities) ValidateSlot(ctx context.Context, args CreationArgs) (SlotCheck, error) {
	if a == nil || a.Saga == nil {
		return SlotCheck{}, activityError(ErrSagaUnavailable)
	}
	ctx = authz.WithTenantContext(ctx, &authz.TenantContext{TenantID: args.TenantScope})
	out, err := a.Saga.ValidateSlot(ctx, args)
	return out, activityError(err)
}

// ReserveSlot implements ActivityReserveSlot.
func (a *CreationActivities) ReserveSlot(ctx context.Context, args CreationArgs) (Reservation, error) {
	if a == nil || a.Saga == nil {
		return Reservation{}, activityError(ErrSagaUnavailable)
	}
	ctx = authz.WithTenantContext(ctx, &authz.TenantContext{TenantID: args.TenantScope})
	out, err := a.Saga.ReserveSlot(ctx, args)
	return out, activityError(err)
}

// LoadHoldState implements ActivityLoadHoldState.
func (a *CreationActivities) LoadHoldState(ctx context.Context, ref BookingRef) (HoldState, error) {
	if a == nil || a.Saga == nil {
		return HoldState{}, activityError(ErrSagaUnavailable)
	}
	out, err := a.Saga.LoadHoldState(ctx, ref)
	return out, activityError(err)
}

// ExpirePending implements ActivityExpirePending — Timer-A's compensation.
func (a *CreationActivities) ExpirePending(ctx context.Context, ref BookingRef) (Expiry, error) {
	if a == nil || a.Saga == nil {
		return Expiry{}, activityError(ErrSagaUnavailable)
	}
	out, err := a.Saga.ExpirePending(ctx, ref)
	return out, activityError(err)
}

// ExpireHold implements ActivityExpireHold — Timer-B's compensation.
func (a *CreationActivities) ExpireHold(ctx context.Context, ref BookingRef) (Expiry, error) {
	if a == nil || a.Saga == nil {
		return Expiry{}, activityError(ErrSagaUnavailable)
	}
	out, err := a.Saga.ExpireHold(ctx, ref)
	return out, activityError(err)
}

// CompensatePending implements ActivityCompensatePending.
func (a *CreationActivities) CompensatePending(ctx context.Context, ref BookingRef) (Compensation, error) {
	if a == nil || a.Saga == nil {
		return Compensation{}, activityError(ErrSagaUnavailable)
	}
	out, err := a.Saga.CompensatePending(ctx, ref)
	return out, activityError(err)
}
