// Package payments defines the payment provider port and its selection rules.
package payments

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// PaymentPort is the provider seam for money movement.
type PaymentPort interface {
	AuthorizeDeposit(ctx context.Context, req AuthorizeRequest) (AuthorizeResult, error)
	CaptureDeposit(ctx context.Context, req CaptureRequest) (CaptureResult, error)
	RefundPayment(ctx context.Context, req RefundRequest) (RefundResult, error)
	Status(ctx context.Context, req StatusRequest) (StatusResult, error)
	IngestWebhook(ctx context.Context, evt RawEvent) (Transition, error)
}

// AuthorizeRequest creates a deposit authorization. IdempotencyKey is minted
// by the caller as deposit:{booking_id}:{seq}.
type AuthorizeRequest struct {
	IdempotencyKey string
	BookingRef     string
	AmountMinor    int64
	Currency       string
	CustomerRef    string
}

// AuthorizeResult is the outcome of an authorization.
type AuthorizeResult struct {
	PaymentRef  string
	Status      string
	AmountMinor int64
	Currency    string
}

// CaptureRequest captures a previously authorized deposit.
type CaptureRequest struct {
	PaymentRef     string
	AmountMinor    int64
	Currency       string
	IdempotencyKey string
}

// CaptureResult is the outcome of a capture.
type CaptureResult struct {
	PaymentRef  string
	Status      string
	AmountMinor int64
	Currency    string
}

// RefundRequest refunds a captured payment.
type RefundRequest struct {
	PaymentRef     string
	AmountMinor    int64
	Currency       string
	Reason         string
	IdempotencyKey string
}

// RefundResult is the outcome of a refund.
type RefundResult struct {
	RefundRef   string
	PaymentRef  string
	Status      string
	AmountMinor int64
	Currency    string
}

// StatusRequest queries the current state of a payment.
type StatusRequest struct {
	PaymentRef string
}

// StatusResult is the current state of a payment.
type StatusResult struct {
	PaymentRef  string
	Status      string
	AmountMinor int64
	Currency    string
}

// RawEvent is an unparsed webhook delivery.
type RawEvent struct {
	ID        string
	Type      string
	Payload   []byte
	Timestamp time.Time
	Signature string
}

// Transition records one applied webhook state change.
type Transition struct {
	PaymentRef string
	FromStatus string
	ToStatus   string
	At         time.Time
}

// Clock abstracts time for timer travel in tests.
type Clock interface {
	Now() time.Time
	Advance(d time.Duration)
}

type wallClock struct{}

func (wallClock) Now() time.Time          { return time.Now() }
func (wallClock) Advance(d time.Duration) {}

// WallClock returns a Clock backed by the wall clock; Advance is a no-op.
func WallClock() Clock { return wallClock{} }

// ErrPANRejected is returned when input contains PAN-shaped data.
var ErrPANRejected = errors.New("payments: PAN-shaped data rejected")

// ErrMismatch is returned when amount or currency differs from the authorized values.
var ErrMismatch = errors.New("payments: amount or currency mismatch")

// ErrNotFound is returned when a payment reference is unknown.
var ErrNotFound = errors.New("payments: payment not found")

// AuthIdempotencyKey mints the caller-side authorize key: deposit:{booking_id}:{seq}.
func AuthIdempotencyKey(bookingID string, seq int) string {
	return fmt.Sprintf("deposit:%s:%d", bookingID, seq)
}

// RefundIdempotencyKey builds a refund key: refund:{payment_ref}:{seq}.
func RefundIdempotencyKey(paymentRef string, seq int) string {
	return fmt.Sprintf("refund:%s:%d", paymentRef, seq)
}

// BookingRefundIdempotencyKey mirrors booking settlement's fixed refund slot:
// booking:{booking_id}:payment:deposit-refund.
func BookingRefundIdempotencyKey(bookingID string) string {
	return fmt.Sprintf("booking:%s:payment:deposit-refund", bookingID)
}

// luhnValid reports whether digits pass the Luhn check.
func luhnValid(digits string) bool {
	sum := 0
	alt := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if alt {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		alt = !alt
	}
	return len(digits) > 0 && sum%10 == 0
}

// ContainsPAN reports whether s carries a 13 to 19 digit run passing Luhn.
func ContainsPAN(s string) bool {
	run := 0
	start := 0
	for i := 0; i <= len(s); i++ {
		if i < len(s) && s[i] >= '0' && s[i] <= '9' {
			if run == 0 {
				start = i
			}
			run++
			continue
		}
		if run >= 13 && run <= 19 && luhnValid(s[start:start+run]) {
			return true
		}
		run = 0
	}
	return false
}

// RejectPAN scans fields for PAN-shaped data and fails closed without echoing it.
func RejectPAN(fields ...string) error {
	for _, f := range fields {
		if ContainsPAN(f) {
			return ErrPANRejected
		}
	}
	return nil
}

// newDevFakeBackend is registered by devfake.go via init; nil in prod builds.
var newDevFakeBackend func(clock Clock, secret []byte) PaymentPort

// NewPort selects a backend from PAYMENTS_BACKEND and refuses to boot on
// missing or unknown values, or on any non-stripe value when APP_ENV=prod.
func NewPort() (PaymentPort, error) {
	backend := os.Getenv("PAYMENTS_BACKEND")
	appEnv := os.Getenv("APP_ENV")
	secret := os.Getenv("PAYMENTS_WEBHOOK_SECRET")
	var clock Clock = WallClock()
	return newPort(backend, appEnv, clock, []byte(secret))
}

// NewPortWithOptions selects a backend deterministically for tests.
func NewPortWithOptions(backend, appEnv string, clock Clock, secret []byte) (PaymentPort, error) {
	if clock == nil {
		clock = WallClock()
	}
	return newPort(backend, appEnv, clock, secret)
}

func newPort(backend, appEnv string, clock Clock, secret []byte) (PaymentPort, error) {
	if strings.TrimSpace(backend) == "" {
		return nil, errors.New("refusing to boot: PAYMENTS_BACKEND is not set")
	}
	backend = strings.TrimSpace(backend)
	if appEnv == "prod" && backend != "stripe" {
		return nil, fmt.Errorf("refusing to boot: %s backend is not allowed when APP_ENV=prod", backend)
	}
	switch backend {
	case "devfake":
		if newDevFakeBackend == nil {
			return nil, errors.New("refusing to boot: devfake backend is not compiled in")
		}
		if len(secret) == 0 {
			secret = []byte("devfake-webhook-secret")
		}
		return newDevFakeBackend(clock, secret), nil
	case "stripe":
		return nil, errors.New("refusing to boot: stripe backend requires NewStripePort(Credentials)")
	default:
		return nil, fmt.Errorf("refusing to boot: unknown PAYMENTS_BACKEND %q", backend)
	}
}
