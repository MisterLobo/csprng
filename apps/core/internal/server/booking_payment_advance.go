package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/csprng/core/internal/booking"
	"github.com/csprng/core/internal/payments"
)

// Dev-only booking-payment advance. This file is the composition-root seam
// that simulates the Stripe-originated Steps 4-8 of the creation saga with
// ZERO network hops: it mints a locally signed PaymentSignal, drives the
// unchanged A1 path into HELD, signals the real Temporal workflow, calls the
// unchanged Service.Confirm into CONFIRMED, and signals the workflow again to
// cancel Timer-B. It never touches a booking row directly and introduces no
// new port, no domain method and no wire surface.
//
// Both the wiring selector and every Advance call refuse in production and
// require an explicit opt-in outside production. The dev signing key is read
// only AFTER those gates pass, so a production boot never even looks at it.

const (
	// DevTimerDuration is the DEV SIMULATION's per-action override, carried
	// by booking.TimerOverrideSignal from noopBookingAdvance.Advance to the
	// running creation workflow immediately before SignalPaymentVerified.
	// It is NEVER applied by composition: selectBookingPaymentAdvance leaves
	// every created booking on the production 15m/48h constants until a
	// consumer explicitly clicks "Simulate Payment". A literal zero would
	// let Timer-A win its selector before the signal arrives, so the dev
	// value is non-zero; production never sends the signal at all.
	DevTimerDuration = 60 * time.Second

	// Dev-only in-memory effect fixtures. The deposit steps keep using the
	// store-sourced expectation; only the three post-payment effects carry
	// these distinct minor-unit amounts. Provider settlement is the deposit
	// fixture less a fixed 200 dev fee; consumer settlement is deposit plus
	// balance less the same fee. No port verb, provider call or schema.
	DevBalanceMinor = 10000

	DevProviderSettlementMinor = 4800

	DevConsumerSettlementMinor = 14800

	devNoopOptInVar   = "CSPRNG_BOOKING_PAYMENT_NOOP"
	devSigningKeyVar  = "CSPRNG_BOOKING_NOOP_SIGNING_KEY"
	devEffectConsumer = "consumer"
	devEffectProvider = "provider"
)

var (
	errNoopProdRefused        = errors.New("booking payment advance: dev noop adapter is refused in production")
	errNoopOptInRequired      = errors.New("booking payment advance: CSPRNG_BOOKING_PAYMENT_NOOP=1 is required")
	errNoopSigningKeyRequired = errors.New("booking payment advance: CSPRNG_BOOKING_NOOP_SIGNING_KEY is required")
	errNoopNotWired           = errors.New("booking payment advance: orchestrator dependencies are not wired")
)

// isProdBookingPaymentEnv is the fail-closed environment predicate. Any of
// the three conventional env vars naming prod or production — trimmed and
// case-insensitive — refuses the dev seam. The trim is load-bearing:
// APP_ENV=" PrOd " is a production environment, not an opt-in.
func isProdBookingPaymentEnv() bool {
	for _, name := range []string{"APP_ENV", "CSPRNG_ENV", "ENV"} {
		value := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
		if value == "prod" || value == "production" {
			return true
		}
	}
	return false
}

// checkBookingPaymentNoopGate runs BOTH halves of R3: production always
// refuses, and every other environment must explicitly opt in.
func checkBookingPaymentNoopGate() error {
	if isProdBookingPaymentEnv() {
		return errNoopProdRefused
	}
	if strings.TrimSpace(os.Getenv(devNoopOptInVar)) != "1" {
		return errNoopOptInRequired
	}
	return nil
}

// SetTimerOverride injects the dev timer durations into the gRPC server.
// Declared here — not in booking_grpc.go — so the wire handler holds only
// the two fields. It is an EXPLICIT, dev-only seam: composition no longer
// calls it. The per-action simulation override travels through
// booking.TimerOverrideSignal on the existing WorkflowSignaller instead.
func (s *BookingGRPCServer) SetTimerOverride(a, b time.Duration) {
	if s == nil {
		return
	}
	s.timerADelay = a
	s.timerBDelay = b
}

// SetBookingPaymentAdvance installs the dev-only advance orchestrator on the
// gRPC server (TKT-156f). Declared here — next to the selector that builds it
// and like SetTimerOverride — so production composition is the only caller.
// A nil s or a nil adapter is a no-op; the handler still fails closed on a nil
// carrier even if the environment gate is bypassed.
func (s *BookingGRPCServer) SetBookingPaymentAdvance(a *noopBookingAdvance) {
	if s == nil {
		return
	}
	s.advance = a
}

// SimulatedEffect is one in-memory settlement effect of a dev advance.
// Kind is one of the five closed R6 kinds; Side is "provider" or "consumer".
type SimulatedEffect struct {
	Kind        string
	Side        string
	AmountMinor int64
	Currency    string
}

// noopBookingAdvance is a concrete dev-only orchestrator. There is no
// interface for it: its only behavior is the dev sequencing below, and an
// interface here would be unused generality.
type noopBookingAdvance struct {
	port    *payments.NoopPort
	svc     *booking.Service
	store   booking.Store
	signer  *booking.HMACVerifier
	now     func() time.Time
	signals booking.WorkflowSignaller
	mu      sync.Mutex
	effects []SimulatedEffect
}

// selectBookingPaymentAdvance is the single composition-root gate. It is
// called from RunWithDeps at the booking gRPC server construction. On refusal
// it builds NO adapter. On success it wires one HMACVerifier into both the
// dev Service and the orchestrator. It NEVER shortens a timer: the 60s
// override belongs to the "Simulate payment" action and is sent only from
// Advance, for that one booking, through booking.TimerOverrideSignal. The
// srv argument stays in the pinned signature but is deliberately untouched.
func selectBookingPaymentAdvance(srv *BookingGRPCServer, store booking.Store, signals booking.WorkflowSignaller) (*noopBookingAdvance, error) {
	// The production check runs FIRST: a production boot never reads the
	// dev signing key, and never arms a short timer.
	if err := checkBookingPaymentNoopGate(); err != nil {
		return nil, err
	}
	key := os.Getenv(devSigningKeyVar)
	if strings.TrimSpace(key) == "" {
		return nil, errNoopSigningKeyRequired
	}
	verifier, err := booking.NewHMACVerifier([]byte(key))
	if err != nil {
		return nil, err
	}
	now := time.Now
	svc := booking.NewService(store,
		booking.WithClock(now),
		booking.WithSignatureVerifier(verifier),
	)
	adv := &noopBookingAdvance{
		port:    payments.NewNoopPort(),
		svc:     svc,
		store:   store,
		signer:  verifier,
		now:     now,
		signals: signals,
	}
	return adv, nil
}

// Advance simulates booking-payment Steps 4-8 for one PENDING booking. It is
// fail-closed at every step: the gate is re-checked on EVERY call, the money
// and identity come from the server-side row, and the real A1 path must apply
// exactly once before any signal is sent.
func (a *noopBookingAdvance) Advance(ctx context.Context, kid string, bookingID string) (booking.View, []SimulatedEffect, error) {
	if a == nil {
		return booking.View{}, nil, errNoopNotWired
	}
	if err := checkBookingPaymentNoopGate(); err != nil {
		return booking.View{}, nil, err
	}
	if a.port == nil || a.svc == nil || a.store == nil || a.signer == nil || a.now == nil || a.signals == nil {
		return booking.View{}, nil, errNoopNotWired
	}

	// 2. All money comes from the server-side deposit expectation. The row
	// read supplies the provider identity Confirm will need; no caller value
	// can choose either.
	expected, err := a.store.ExpectedDeposit(ctx, kid, bookingID)
	if err != nil {
		return booking.View{}, nil, fmt.Errorf("booking payment advance: deposit expectation: %w", err)
	}
	row, err := a.store.Get(ctx, kid, bookingID)
	if err != nil {
		return booking.View{}, nil, fmt.Errorf("booking payment advance: booking row: %w", err)
	}

	// 3-4. Simulated deposit authorization and capture on the noop port.
	auth, err := a.port.AuthorizeDeposit(ctx, payments.AuthorizeRequest{
		IdempotencyKey: payments.AuthIdempotencyKey(bookingID, 1),
		BookingRef:     bookingID,
		AmountMinor:    expected.AmountMinor,
		Currency:       expected.Currency,
	})
	if err != nil {
		return booking.View{}, nil, fmt.Errorf("booking payment advance: authorize: %w", err)
	}
	a.appendEffect(SimulatedEffect{
		Kind: "deposit_authorized", Side: devEffectConsumer,
		AmountMinor: expected.AmountMinor, Currency: expected.Currency,
	})
	if _, err := a.port.CaptureDeposit(ctx, payments.CaptureRequest{
		PaymentRef:     auth.PaymentRef,
		AmountMinor:    expected.AmountMinor,
		Currency:       expected.Currency,
		IdempotencyKey: "noop-capture:" + bookingID,
	}); err != nil {
		return booking.View{}, nil, fmt.Errorf("booking payment advance: capture: %w", err)
	}
	a.appendEffect(SimulatedEffect{
		Kind: "deposit_captured", Side: devEffectConsumer,
		AmountMinor: expected.AmountMinor, Currency: expected.Currency,
	})

	// 5-6. Mint a validly signed dev signal and drive the REAL A1 path.
	// Signature, timestamp tolerance, dedup, amount assertion, fee capture
	// (when wired) and the expected-state write all run unchanged.
	sig := a.mintSignal(bookingID, expected)
	outcome, apiErr := a.svc.ApplyPaymentSignal(ctx, kid, sig)
	if apiErr != nil {
		return booking.View{}, nil, fmt.Errorf("booking payment advance: A1 refused the payment signal: %s", apiErr.Message)
	}
	if !outcome.Applied || outcome.Duplicate {
		return booking.View{}, nil, errors.New("booking payment advance: A1 did not apply a fresh signal")
	}
	a.appendEffect(SimulatedEffect{
		Kind: "balance_captured", Side: devEffectConsumer,
		AmountMinor: DevBalanceMinor, Currency: expected.Currency,
	})

	// 8. Derive the workflow ID with the existing helper and signal the
	// workflow that payment really was verified. The workflow re-reads the
	// row; it never trusts this payload as evidence of state.
	workflowID, err := booking.CreationWorkflowID(kid, bookingID)
	if err != nil {
		return booking.View{}, nil, fmt.Errorf("booking payment advance: workflow identity: %w", err)
	}

	// 8a. DEV-ONLY per-action timer override. Sent to the ALREADY RUNNING
	// workflow before PaymentVerified so it can cancel/re-arm Timer-A at 60s
	// and use the same 60s when Timer-B opens. Production never reaches this
	// code: the gate at the top of Advance refuses first, so no short timer
	// can be armed in prod and no normal booking is affected.
	if err := a.signals.SignalWorkflow(ctx, workflowID, "", booking.SignalTimerOverride, booking.TimerOverrideSignal{
		TenantScope: kid, BookingID: bookingID,
		TimerADelay: DevTimerDuration, TimerBDelay: DevTimerDuration,
	}); err != nil {
		return booking.View{}, nil, fmt.Errorf("booking payment advance: TimerOverride signal: %w", err)
	}
	if err := a.signals.SignalWorkflow(ctx, workflowID, "", booking.SignalPaymentVerified, booking.PaymentVerifiedSignal{
		TenantScope: kid, BookingID: bookingID, EventID: sig.EventID,
	}); err != nil {
		return booking.View{}, nil, fmt.Errorf("booking payment advance: PaymentVerified signal: %w", err)
	}

	// 9. Both sides of the simulated settlement are local facts only.
	a.appendEffect(SimulatedEffect{
		Kind: "provider_settled", Side: devEffectProvider,
		AmountMinor: DevProviderSettlementMinor, Currency: expected.Currency,
	})
	a.appendEffect(SimulatedEffect{
		Kind: "consumer_settled", Side: devEffectConsumer,
		AmountMinor: DevConsumerSettlementMinor, Currency: expected.Currency,
	})

	// 10. Confirm as the OWNING provider, derived from the server-side row:
	// baseDeny needs an authenticated attributable actor and
	// AuthorizeProviderTransition needs RoleProvider, Kid == row.Kid and
	// ProviderID == row.ProviderID. No client input can substitute for it.
	caller := booking.Caller{
		Authenticated: true,
		Role:          booking.RoleProvider,
		UserID:        row.ProviderID,
		Kid:           kid,
		ProviderID:    row.ProviderID,
	}
	if _, apiErr := a.svc.Confirm(ctx, caller, bookingID, booking.ConfirmInput{}); apiErr != nil {
		return booking.View{}, nil, fmt.Errorf("booking payment advance: Confirm refused: %s", apiErr.Message)
	}

	// 11. The hold is over; tell the workflow so Timer-B is cancelled and
	// never fires a refund against a confirmed booking.
	if err := a.signals.SignalWorkflow(ctx, workflowID, "", booking.SignalHoldResolved, booking.HoldResolvedSignal{
		TenantScope: kid, BookingID: bookingID, Status: booking.StatusConfirmed,
	}); err != nil {
		return booking.View{}, nil, fmt.Errorf("booking payment advance: HoldResolved signal: %w", err)
	}

	// 12. Re-read through the real service so the returned view reflects the
	// row's terminal state, not an assumption about the signals just sent.
	view, apiErr := a.svc.Get(ctx, caller, bookingID)
	if apiErr != nil {
		return booking.View{}, nil, fmt.Errorf("booking payment advance: final read: %s", apiErr.Message)
	}
	return view, a.snapshotEffects(), nil
}

// mintSignal builds the exact payload the dev emitter signs. Amount and
// currency come from the store; the caller invents neither, and there is no
// "succeeded" flag to set. Kept as a method so A1 tampering tests exercise
// the very same bytes the orchestrator produces.
func (a *noopBookingAdvance) mintSignal(bookingID string, expected booking.Money) booking.PaymentSignal {
	eventID := "noop:" + bookingID + ":deposit-captured"
	eventType := "payment_intent.succeeded"
	eventTime := a.now()
	body := []byte(fmt.Sprintf(`{"id":%q,"type":%q,"amount":%d,"currency":%q}`, eventID, eventType, expected.AmountMinor, expected.Currency))
	return booking.PaymentSignal{
		EventID:         eventID,
		EventType:       eventType,
		BookingID:       bookingID,
		AmountMinor:     expected.AmountMinor,
		Currency:        expected.Currency,
		EventTime:       eventTime,
		RawBody:         body,
		SignatureHeader: a.signer.Sign(body, eventTime),
	}
}

func (a *noopBookingAdvance) appendEffect(effect SimulatedEffect) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.effects = append(a.effects, effect)
}

func (a *noopBookingAdvance) snapshotEffects() []SimulatedEffect {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]SimulatedEffect, len(a.effects))
	copy(out, a.effects)
	return out
}
