package booking

import (
	"context"
	"testing"
	"time"
)

// Shared fixtures. Every test drives the service through the same
// hermetic seam: an in-memory store, a fixed clock, and an HMAC
// verifier whose secret lives only in this file.

const (
	fixtureKid       = "tid-alpha"
	fixtureOtherKid  = "tid-beta"
	fixtureOrg       = "org-alpha"
	fixtureOtherOrg  = "org-beta"
	fixtureProvider  = "prov-alpha"
	fixtureProvider2 = "prov-beta"
	fixtureInactive  = "prov-inactive"

	fixtureConsumer  = "cons-alpha"
	fixtureConsumer2 = "cons-beta"

	fixtureSecret = "fixture-only-payment-secret"
)

var fixtureNow = time.Date(2026, 10, 4, 9, 0, 0, 0, time.UTC)

// consumerCaller is the consumer of fixtureProvider in fixtureKid.
func consumerCaller() Caller {
	return Caller{
		Authenticated: true,
		Role:          RoleConsumer,
		UserID:        "sub-consumer-alpha",
		Kid:           fixtureKid,
		ConsumerID:    fixtureConsumer,
	}
}

// otherConsumerCaller is a second consumer in the same tenant — the
// "another consumer, same tenant" case for the idempotency dedupe.
func otherConsumerCaller() Caller {
	return Caller{
		Authenticated: true,
		Role:          RoleConsumer,
		UserID:        "sub-consumer-beta",
		Kid:           fixtureKid,
		ConsumerID:    fixtureConsumer2,
	}
}

// providerCaller owns fixtureProvider in fixtureKid.
func providerCaller() Caller {
	return Caller{
		Authenticated: true,
		Role:          RoleProvider,
		UserID:        "sub-provider-alpha",
		Kid:           fixtureKid,
		ProviderID:    fixtureProvider,
		OrgID:         fixtureOrg,
	}
}

// otherProviderCaller owns fixtureProvider2 in fixtureKid — same tenant,
// different provider. The "not the owning provider" case.
func otherProviderCaller() Caller {
	return Caller{
		Authenticated: true,
		Role:          RoleProvider,
		UserID:        "sub-provider-beta",
		Kid:           fixtureKid,
		ProviderID:    fixtureProvider2,
		OrgID:         fixtureOtherOrg,
	}
}

// crossTenantProviderCaller is the owning provider of a booking in a
// DIFFERENT tenant. It proves the tenant-scope cell fires before any
// ownership comparison, which is why its booking belongs to another kid.
func crossTenantProviderCaller() Caller {
	return Caller{
		Authenticated: true,
		Role:          RoleProvider,
		UserID:        "sub-provider-other-tenant",
		Kid:           fixtureOtherKid,
		ProviderID:    fixtureProvider,
		OrgID:         fixtureOtherOrg,
	}
}

type fixture struct {
	t        *testing.T
	svc      *Service
	store    *MemoryStore
	verifier *HMACVerifier
	alerts   *recordingAlert
	// The settlement seams, added by TKT-188c when the confirm / reject /
	// cancel paths stopped being state writes only. They are wired into the
	// shared fixture rather than per-test so that "which seam was touched,
	// and how many times" is assertable everywhere without re-declaring the
	// wiring — including the assertions that a path touched NONE of them.
	refunds *recordingRefundPort
	events  *RecordingEventSink
	holds   *recordingHoldResolver
	denials *RecordingDenialSink
}

// recordingRefundPort is a payment port fake that behaves like a real one on
// the axis this package depends on: it is IDEMPOTENT ON THE IDEMPOTENCY KEY.
// A second call with a key it has already honoured returns the ORIGINAL
// receipt with Applied=false, which is what makes the per-deposit refund key
// (settlement.go) observable instead of theoretical — a fake that refunded
// every call would let a double-refund pass.
type recordingRefundPort struct {
	// requests records every RefundRequest in order, including replays.
	requests []RefundRequest
	// err, when set, makes every refund fail.
	err error
	// receipt, when set, overrides the receipt shape.
	receipt *RefundReceipt
	// honoured maps an idempotency key to the receipt it produced, so a
	// replay is reported as a replay rather than as a second refund.
	honoured map[string]RefundReceipt
}

func (p *recordingRefundPort) Refund(_ context.Context, req RefundRequest) (RefundReceipt, error) {
	if p == nil {
		return RefundReceipt{}, ErrRefundPortUnavailable
	}
	p.requests = append(p.requests, req)
	if p.err != nil {
		return RefundReceipt{}, p.err
	}
	if p.receipt != nil {
		return *p.receipt, nil
	}
	if p.honoured == nil {
		p.honoured = make(map[string]RefundReceipt)
	}
	if prior, ok := p.honoured[req.IdempotencyKey]; ok {
		prior.Applied = false
		return prior, nil
	}
	out := RefundReceipt{
		RefundID: "re_" + req.BookingID,
		Amount:   req.Amount,
		Applied:  true,
	}
	p.honoured[req.IdempotencyKey] = out
	return out, nil
}

// calls is how many refund requests the port saw, replays included.
func (p *recordingRefundPort) calls() int { return len(p.requests) }

// recordingHoldResolver is the Timer-B seam fake: it records every
// hold-resolution attempt and can be made to fail, which is how the tests
// prove that a lost signal is reported rather than swallowed.
type recordingHoldResolver struct {
	refs []HoldRef
	err  error
}

func (r *recordingHoldResolver) ResolveHold(_ context.Context, ref HoldRef) error {
	if r == nil {
		return ErrHoldResolverUnconfigured
	}
	r.refs = append(r.refs, ref)
	return r.err
}

// calls is how many hold resolutions were attempted.
func (r *recordingHoldResolver) calls() int { return len(r.refs) }

type recordingAlert struct {
	reasons []string
}

func (r *recordingAlert) PaymentMismatch(reason string) {
	r.reasons = append(r.reasons, reason)
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	store := NewMemoryStore()
	store.PutProvider(ProviderRef{ID: fixtureProvider, OrgID: fixtureOrg, Active: true})
	store.PutProvider(ProviderRef{ID: fixtureProvider2, OrgID: fixtureOtherOrg, Active: true})
	store.PutProvider(ProviderRef{ID: fixtureInactive, OrgID: fixtureOrg, Active: false})
	verifier, err := NewHMACVerifier([]byte(fixtureSecret))
	if err != nil {
		t.Fatalf("NewHMACVerifier: %v", err)
	}
	f := &fixture{
		t:        t,
		store:    store,
		verifier: verifier,
		alerts:   &recordingAlert{},
		refunds:  &recordingRefundPort{},
		events:   &RecordingEventSink{},
		holds:    &recordingHoldResolver{},
		denials:  &RecordingDenialSink{},
	}
	f.svc = NewService(store,
		WithClock(func() time.Time { return fixtureNow }),
		WithSignatureVerifier(verifier),
		WithAlertSink(f.alerts),
		WithRefundPort(f.refunds),
		WithLifecycleEventSink(f.events),
		WithHoldResolver(f.holds),
		WithDenialSink(f.denials),
	)
	return f
}

// createInput builds a valid create request with a fresh opaque token.
func (f *fixture) createInput() CreateInput {
	f.t.Helper()
	token, err := NewIdempotencyToken()
	if err != nil {
		f.t.Fatalf("NewIdempotencyToken: %v", err)
	}
	return CreateInput{
		IdempotencyToken: token,
		ProviderID:       fixtureProvider,
		SlotStart:        fixtureNow.Add(24 * time.Hour),
		SlotEnd:          fixtureNow.Add(24*time.Hour + 60*time.Minute),
	}
}

// create drives a successful create and fails the test if it does not.
func (f *fixture) create(c Caller) View {
	f.t.Helper()
	view, apiErr := f.svc.Create(f.t.Context(), c, f.createInput())
	if apiErr != nil {
		f.t.Fatalf("Create: unexpected error %v", apiErr)
	}
	return view
}

// seedHeld inserts a HELD booking owned by fixtureProvider /
// fixtureConsumer in fixtureKid, with a 5000-EUR-cent deposit.
func (f *fixture) seedHeld() Record {
	f.t.Helper()
	rec := Record{
		ID:             NewBookingID(),
		Kid:            fixtureKid,
		OrgID:          fixtureOrg,
		ProviderID:     fixtureProvider,
		ConsumerID:     fixtureConsumer,
		SlotStart:      fixtureNow.Add(24 * time.Hour),
		SlotEnd:        fixtureNow.Add(25 * time.Hour),
		Status:         StatusHeld,
		CreatedBy:      "sub-consumer-alpha",
		CreatedAt:      fixtureNow,
		IdempotencyKey: "booking:create:" + fixtureKid + ":seededheldfixturetoken",
	}
	f.store.SeedRow(rec)
	f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
	return rec
}

// seedPending inserts a PENDING booking owned by fixtureProvider /
// fixtureConsumer in fixtureKid, with NO deposit expectation.
//
// The absence of a deposit is the point: a PENDING booking has captured no
// funds, so the cancel-out-of-PENDING assertions that "no refund is issued"
// are meaningful rather than vacuous — there is nothing to refund even if a
// path wrongly tried.
func (f *fixture) seedPending() Record {
	f.t.Helper()
	rec := Record{
		ID:             NewBookingID(),
		Kid:            fixtureKid,
		OrgID:          fixtureOrg,
		ProviderID:     fixtureProvider,
		ConsumerID:     fixtureConsumer,
		SlotStart:      fixtureNow.Add(24 * time.Hour),
		SlotEnd:        fixtureNow.Add(25 * time.Hour),
		Status:         StatusPending,
		CreatedBy:      "sub-consumer-alpha",
		CreatedAt:      fixtureNow,
		IdempotencyKey: "booking:create:" + fixtureKid + ":seededpendingfixturetoken",
	}
	f.store.SeedRow(rec)
	return rec
}

// sign returns a valid signature header for body at t.
func (f *fixture) sign(body []byte, t time.Time) string {
	return f.verifier.Sign(body, t)
}

// paymentBody is the exact signed bytes for a signal.
func paymentBody(bookingID string, amount int64, currency string) []byte {
	return []byte("event=payment_intent.succeeded;booking=" + bookingID +
		";amount=" + itoa(amount) + ";currency=" + currency)
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	pos := len(buf)
	for v > 0 {
		pos--
		buf[pos] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		pos--
		buf[pos] = '-'
	}
	return string(buf[pos:])
}
