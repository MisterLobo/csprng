//go:build devfake

package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DelayedDelay is the declared fake:delayed: delivery delay.
const DelayedDelay = 24 * time.Hour

// FakeClock is a mutable test clock.
type FakeClock struct {
	mu  sync.Mutex
	now time.Time
}

// NewFakeClock returns a FakeClock pinned at t.
func NewFakeClock(t time.Time) *FakeClock { return &FakeClock{now: t} }

// Now returns the current fake time.
func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance travels the fake clock forward by d.
func (c *FakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type fakePayment struct {
	ref         string
	bookingRef  string
	amountMinor int64
	currency    string
	status      string
	scenario    string
	availableAt time.Time
	refundSeq   int
	refundRefs  map[string]string // idempotencyKey -> refundRef
}

// DevFake is the deterministic in-memory dev-fake.
type DevFake struct {
	mu        sync.Mutex
	clock     Clock
	secret    []byte
	payments  map[string]*fakePayment
	byKey     map[string]string // idempotencyKey -> paymentRef
	seenEv    map[string]Transition
	counter   int
	refundCtr int
}

// NewDevFake builds a deterministic dev-fake.
func NewDevFake(clock Clock, secret []byte) *DevFake {
	if clock == nil {
		clock = WallClock()
	}
	return &DevFake{
		clock:    clock,
		secret:   secret,
		payments: make(map[string]*fakePayment),
		byKey:    make(map[string]string),
		seenEv:   make(map[string]Transition),
	}
}

func init() {
	newDevFakeBackend = func(clock Clock, secret []byte) PaymentPort {
		return NewDevFake(clock, secret)
	}
}

func scenarioOf(bookingRef string) string {
	for _, p := range []string{"fake:success:", "fake:decline:", "fake:dispute:", "fake:delayed:"} {
		if strings.HasPrefix(bookingRef, p) {
			return p
		}
	}
	return "fake:success:"
}

func (f *DevFake) AuthorizeDeposit(_ context.Context, req AuthorizeRequest) (AuthorizeResult, error) {
	if err := RejectPAN(req.BookingRef, req.CustomerRef, req.IdempotencyKey); err != nil {
		return AuthorizeResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if ref, ok := f.byKey[req.IdempotencyKey]; ok && req.IdempotencyKey != "" {
		p := f.payments[ref]
		// Idempotent replay: same key returns the original payment.
		p.status = f.matureLocked(p)
		return AuthorizeResult{PaymentRef: p.ref, Status: p.status, AmountMinor: p.amountMinor, Currency: p.currency}, nil
	}
	f.counter++
	ref := fmt.Sprintf("fake_pi_%06d", f.counter)
	scenario := scenarioOf(req.BookingRef)
	status := "requires_capture"
	var availableAt time.Time
	switch scenario {
	case "fake:decline:":
		status = "declined"
	case "fake:dispute:":
		status = "requires_capture"
	case "fake:delayed:":
		status = "pending"
		availableAt = f.clock.Now().Add(DelayedDelay)
	}
	p := &fakePayment{
		ref: ref, bookingRef: req.BookingRef, amountMinor: req.AmountMinor,
		currency: req.Currency, status: status, scenario: scenario,
		availableAt: availableAt, refundRefs: make(map[string]string),
	}
	f.payments[ref] = p
	if req.IdempotencyKey != "" {
		f.byKey[req.IdempotencyKey] = ref
	}
	return AuthorizeResult{PaymentRef: ref, Status: status, AmountMinor: req.AmountMinor, Currency: req.Currency}, nil
}

// matureLocked flips pending delayed payments once the clock passes the delay.
func (f *DevFake) matureLocked(p *fakePayment) string {
	if p.status == "pending" && !f.clock.Now().Before(p.availableAt) {
		p.status = "requires_capture"
	}
	return p.status
}

func (f *DevFake) CaptureDeposit(_ context.Context, req CaptureRequest) (CaptureResult, error) {
	if err := RejectPAN(req.PaymentRef, req.IdempotencyKey); err != nil {
		return CaptureResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.payments[req.PaymentRef]
	if !ok {
		return CaptureResult{}, ErrNotFound
	}
	if req.AmountMinor != p.amountMinor || req.Currency != p.currency {
		return CaptureResult{}, ErrMismatch
	}
	if f.matureLocked(p) == "pending" {
		return CaptureResult{}, errors.New("payments: delayed payment not yet deliverable")
	}
	if p.status == "declined" {
		return CaptureResult{}, errors.New("payments: payment declined")
	}
	p.status = "captured"
	return CaptureResult{PaymentRef: p.ref, Status: p.status, AmountMinor: p.amountMinor, Currency: p.currency}, nil
}

func (f *DevFake) RefundPayment(_ context.Context, req RefundRequest) (RefundResult, error) {
	if err := RejectPAN(req.PaymentRef, req.Reason, req.IdempotencyKey); err != nil {
		return RefundResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.payments[req.PaymentRef]
	if !ok {
		return RefundResult{}, ErrNotFound
	}
	if req.AmountMinor != p.amountMinor || req.Currency != p.currency {
		return RefundResult{}, ErrMismatch
	}
	if p.status != "captured" && p.status != "refunded" {
		return RefundResult{}, errors.New("payments: payment not refundable in current status")
	}
	if req.IdempotencyKey != "" {
		if rr, ok := p.refundRefs[req.IdempotencyKey]; ok {
			return RefundResult{RefundRef: rr, PaymentRef: p.ref, Status: p.status, AmountMinor: p.amountMinor, Currency: p.currency}, nil
		}
	}
	f.refundCtr++
	rr := fmt.Sprintf("fake_re_%06d", f.refundCtr)
	if req.IdempotencyKey != "" {
		p.refundRefs[req.IdempotencyKey] = rr
	}
	p.status = "refunded"
	return RefundResult{RefundRef: rr, PaymentRef: p.ref, Status: p.status, AmountMinor: p.amountMinor, Currency: p.currency}, nil
}

func (f *DevFake) Status(_ context.Context, req StatusRequest) (StatusResult, error) {
	if err := RejectPAN(req.PaymentRef); err != nil {
		return StatusResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.payments[req.PaymentRef]
	if !ok {
		return StatusResult{}, ErrNotFound
	}
	return StatusResult{PaymentRef: p.ref, Status: f.matureLocked(p), AmountMinor: p.amountMinor, Currency: p.currency}, nil
}

type webhookPayload struct {
	PaymentRef string `json:"payment_ref"`
	ToStatus   string `json:"to_status"`
}

func (f *DevFake) verify(evt RawEvent) error {
	if evt.Timestamp.IsZero() {
		return errors.New("payments: missing event timestamp")
	}
	age := f.clock.Now().Sub(evt.Timestamp)
	if age < 0 {
		age = -age
	}
	if age > 300*time.Second {
		return errors.New("payments: event timestamp outside tolerance")
	}
	mac := hmac.New(sha256.New, f.secret)
	mac.Write([]byte(strconv.FormatInt(evt.Timestamp.Unix(), 10) + "." + string(evt.Payload)))
	expected := hex.EncodeToString(mac.Sum(nil))
	got, err := hex.DecodeString(evt.Signature)
	if err != nil {
		return errors.New("payments: invalid webhook signature")
	}
	want, _ := hex.DecodeString(expected)
	if !hmac.Equal(got, want) {
		return errors.New("payments: invalid webhook signature")
	}
	return nil
}

func (f *DevFake) IngestWebhook(_ context.Context, evt RawEvent) (Transition, error) {
	if err := RejectPAN(evt.ID, evt.Type, string(evt.Payload)); err != nil {
		return Transition{}, err
	}
	// verify-first: no state is touched before this passes.
	if err := f.verify(evt); err != nil {
		return Transition{}, err
	}
	// assert: parse the transition payload.
	var wp webhookPayload
	if err := json.Unmarshal(evt.Payload, &wp); err != nil || wp.PaymentRef == "" || wp.ToStatus == "" {
		return Transition{}, errors.New("payments: malformed webhook payload")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	// dedup: a redelivery returns the original Transition untouched.
	if prev, ok := f.seenEv[evt.ID]; ok {
		return prev, nil
	}
	p, ok := f.payments[wp.PaymentRef]
	if !ok {
		return Transition{}, ErrNotFound
	}
	// transition
	from := f.matureLocked(p)
	p.status = wp.ToStatus
	tr := Transition{PaymentRef: p.ref, FromStatus: from, ToStatus: wp.ToStatus, At: f.clock.Now()}
	f.seenEv[evt.ID] = tr
	return tr, nil
}
