package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// NoopPort is an in-memory adapter of the existing PaymentPort seam. It
// models the deposit lifecycle with deterministic local state and makes ZERO
// outbound calls: there is no HTTP client, no provider SDK, no key and no
// credential field anywhere in this file. It is inert until a caller at the
// composition root constructs one, and this package never reads the
// environment.
//
// The closed status vocabulary is the one ADR-047 D4 pins for the port:
// requires_capture | captured | declined | refunded. AuthorizeDeposit and
// CaptureDeposit produce the first two here, RefundPayment produces the
// fourth. `declined` is the provider-mapped failure state; a dev port has no
// failed charge to simulate, so this adapter never fabricates it. Any status
// outside the vocabulary is an error, never a stored value.
type NoopPort struct {
	mu       sync.Mutex
	payments map[string]noopPayment
	// seen is the single idempotency ledger. For the four money verbs its
	// value is the payment ref minted by the first call with that key. For
	// webhook event ids its value is an encoded Transition, so a redelivery
	// returns the original result byte-for-byte rather than a fresh one.
	seen map[string]string
}

// noopPayment is one locally simulated payment. It carries money and opaque
// references only — no secret, key, credential, URL or client.
type noopPayment struct {
	PaymentRef  string
	Status      string
	AmountMinor int64
	Currency    string
}

var _ PaymentPort = (*NoopPort)(nil)

// NewNoopPort constructs an empty in-memory adapter.
func NewNoopPort() *NoopPort {
	return &NoopPort{
		payments: make(map[string]noopPayment),
		seen:     make(map[string]string),
	}
}

// AuthorizeDeposit records a manual-capture authorization and mints a local
// payment reference. A replay of the idempotency key resolves the SAME
// payment; it never creates a second authorization.
func (p *NoopPort) AuthorizeDeposit(_ context.Context, req AuthorizeRequest) (AuthorizeResult, error) {
	if p == nil {
		return AuthorizeResult{}, errors.New("payments: noop port is not constructed")
	}
	if err := RejectPAN(req.BookingRef, req.CustomerRef, req.IdempotencyKey); err != nil {
		return AuthorizeResult{}, err
	}
	key := strings.TrimSpace(req.IdempotencyKey)
	if key == "" {
		return AuthorizeResult{}, errors.New("payments: idempotency key is required")
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if ref, ok := p.seen[key]; ok {
		rec, found := p.payments[ref]
		if !found {
			return AuthorizeResult{}, ErrNotFound
		}
		return authorizeResultOf(rec), nil
	}
	ref := "noop_pi_" + req.BookingRef
	rec := noopPayment{
		PaymentRef:  ref,
		Status:      "requires_capture",
		AmountMinor: req.AmountMinor,
		Currency:    req.Currency,
	}
	p.payments[ref] = rec
	p.seen[key] = ref
	return authorizeResultOf(rec), nil
}

// CaptureDeposit requires a prior authorization and records `captured`. A
// replay returns the original ref and status; a capture against an unknown or
// already-settled payment is refused with no state change.
func (p *NoopPort) CaptureDeposit(_ context.Context, req CaptureRequest) (CaptureResult, error) {
	if p == nil {
		return CaptureResult{}, errors.New("payments: noop port is not constructed")
	}
	if err := RejectPAN(req.PaymentRef, req.IdempotencyKey); err != nil {
		return CaptureResult{}, err
	}
	key := strings.TrimSpace(req.IdempotencyKey)
	if key == "" {
		return CaptureResult{}, errors.New("payments: idempotency key is required")
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if ref, ok := p.seen[key]; ok {
		rec, found := p.payments[ref]
		if !found {
			return CaptureResult{}, ErrNotFound
		}
		return captureResultOf(rec), nil
	}
	rec, found := p.payments[req.PaymentRef]
	if !found {
		return CaptureResult{}, ErrNotFound
	}
	if rec.Status != "requires_capture" {
		return CaptureResult{}, fmt.Errorf("payments: payment is not capturable in status %s", rec.Status)
	}
	if rec.AmountMinor != req.AmountMinor || !strings.EqualFold(strings.TrimSpace(rec.Currency), strings.TrimSpace(req.Currency)) {
		return CaptureResult{}, ErrMismatch
	}
	rec.Status = "captured"
	p.payments[req.PaymentRef] = rec
	p.seen[key] = req.PaymentRef
	return captureResultOf(rec), nil
}

// RefundPayment requires a captured payment and records `refunded`. As with
// the other verbs, a replay resolves the same payment rather than refunding
// it twice.
func (p *NoopPort) RefundPayment(_ context.Context, req RefundRequest) (RefundResult, error) {
	if p == nil {
		return RefundResult{}, errors.New("payments: noop port is not constructed")
	}
	if err := RejectPAN(req.PaymentRef, req.IdempotencyKey); err != nil {
		return RefundResult{}, err
	}
	key := strings.TrimSpace(req.IdempotencyKey)
	if key == "" {
		return RefundResult{}, errors.New("payments: idempotency key is required")
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if ref, ok := p.seen[key]; ok {
		rec, found := p.payments[ref]
		if !found {
			return RefundResult{}, ErrNotFound
		}
		return refundResultOf(rec), nil
	}
	rec, found := p.payments[req.PaymentRef]
	if !found {
		return RefundResult{}, ErrNotFound
	}
	if rec.Status != "captured" {
		return RefundResult{}, fmt.Errorf("payments: payment is not refundable in status %s", rec.Status)
	}
	if rec.AmountMinor != req.AmountMinor || !strings.EqualFold(strings.TrimSpace(rec.Currency), strings.TrimSpace(req.Currency)) {
		return RefundResult{}, ErrMismatch
	}
	rec.Status = "refunded"
	p.payments[req.PaymentRef] = rec
	p.seen[key] = req.PaymentRef
	return refundResultOf(rec), nil
}

// Status returns the recorded state of a locally simulated payment. An
// unknown reference is an error, never a fabricated status.
func (p *NoopPort) Status(_ context.Context, req StatusRequest) (StatusResult, error) {
	if p == nil {
		return StatusResult{}, errors.New("payments: noop port is not constructed")
	}
	if err := RejectPAN(req.PaymentRef); err != nil {
		return StatusResult{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	rec, found := p.payments[req.PaymentRef]
	if !found {
		return StatusResult{}, ErrNotFound
	}
	return StatusResult{
		PaymentRef:  rec.PaymentRef,
		Status:      rec.Status,
		AmountMinor: rec.AmountMinor,
		Currency:    rec.Currency,
	}, nil
}

// IngestWebhook accepts exactly one event type — payment_intent.succeeded —
// and refuses every other type with ErrUnhandledWebhookEvent. There is no
// signature check because this adapter holds no secret: it is a dev-only
// simulator with no network input, and the booking domain's A1 verifier is
// the authority on real signals. A redelivered event id returns the original
// Transition.
func (p *NoopPort) IngestWebhook(_ context.Context, evt RawEvent) (Transition, error) {
	if p == nil {
		return Transition{}, errors.New("payments: noop port is not constructed")
	}
	if err := RejectPAN(evt.ID, evt.Type, string(evt.Payload)); err != nil {
		return Transition{}, err
	}
	if evt.Type != "payment_intent.succeeded" {
		return Transition{}, ErrUnhandledWebhookEvent
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if encoded, ok := p.seen[evt.ID]; ok {
		tr, err := decodeNoopTransition(encoded)
		if err != nil {
			return Transition{}, err
		}
		return tr, nil
	}
	tr := Transition{
		PaymentRef: noopEventPaymentRef(evt),
		FromStatus: "requires_capture",
		ToStatus:   "captured",
		At:         evt.Timestamp,
	}
	p.seen[evt.ID] = encodeNoopTransition(tr)
	return tr, nil
}

// noopEventPaymentRef reads an optional provider payment reference from the
// webhook payload. The dev signal body does not carry one, so the event id is
// the stable fallback; the transition is in-memory either way.
func noopEventPaymentRef(evt RawEvent) string {
	var envelope struct {
		PaymentIntent string `json:"payment_intent"`
		Data          struct {
			Object struct {
				ID            string `json:"id"`
				PaymentIntent string `json:"payment_intent"`
			} `json:"object"`
		} `json:"data"`
	}
	if json.Unmarshal(evt.Payload, &envelope) != nil {
		return evt.ID
	}
	for _, ref := range []string{envelope.PaymentIntent, envelope.Data.Object.PaymentIntent, envelope.Data.Object.ID} {
		if trimmed := strings.TrimSpace(ref); trimmed != "" {
			return trimmed
		}
	}
	return evt.ID
}

// The webhook ledger shares `seen` with the money verbs, so its values carry
// a prefix that a plain payment ref can never have. The prefix keeps a
// redelivery's Transition — including its timestamp — identical.
const noopTransitionPrefix = "tr|"

func encodeNoopTransition(tr Transition) string {
	return noopTransitionPrefix + strings.Join([]string{
		tr.PaymentRef, tr.FromStatus, tr.ToStatus, strconv.FormatInt(tr.At.UnixNano(), 10),
	}, "|")
}

func decodeNoopTransition(encoded string) (Transition, error) {
	if !strings.HasPrefix(encoded, noopTransitionPrefix) {
		return Transition{}, errors.New("payments: noop idempotency key is held by another operation")
	}
	parts := strings.Split(strings.TrimPrefix(encoded, noopTransitionPrefix), "|")
	if len(parts) != 4 {
		return Transition{}, errors.New("payments: malformed noop webhook ledger entry")
	}
	nano, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil {
		return Transition{}, errors.New("payments: malformed noop webhook ledger entry")
	}
	return Transition{
		PaymentRef: parts[0], FromStatus: parts[1], ToStatus: parts[2],
		At: time.Unix(0, nano).UTC(),
	}, nil
}

func authorizeResultOf(rec noopPayment) AuthorizeResult {
	return AuthorizeResult{
		PaymentRef: rec.PaymentRef, Status: rec.Status,
		AmountMinor: rec.AmountMinor, Currency: rec.Currency,
	}
}

func captureResultOf(rec noopPayment) CaptureResult {
	return CaptureResult{
		PaymentRef: rec.PaymentRef, Status: rec.Status,
		AmountMinor: rec.AmountMinor, Currency: rec.Currency,
	}
}

func refundResultOf(rec noopPayment) RefundResult {
	return RefundResult{
		RefundRef: "noop_re_" + rec.PaymentRef, PaymentRef: rec.PaymentRef,
		Status: rec.Status, AmountMinor: rec.AmountMinor, Currency: rec.Currency,
	}
}
