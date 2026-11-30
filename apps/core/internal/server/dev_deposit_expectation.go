package server

import (
	"context"
	"sync"

	"github.com/csprng/core/internal/booking"
)

// devDepositExpectation is a dev-only DepositResolver and deposit writer for
// the durable booking store. It is installed only behind the existing
// checkBookingPaymentNoopGate dev gate: the production composition never
// constructs or reads it. A fixed fixture answers A1's amount assertion
// because dev has no runtime price source, and the very same store-sourced
// value is minted into the payment signal.
type devDepositExpectation struct {
	mu      sync.Mutex
	amounts map[string]booking.Money
}

// NewDevDepositExpectation builds an empty dev expectation. Entries are keyed
// by kid + ":" + bookingID; an absent key answers with the documented
// 5000-minor-unit USD fixture rather than a caller-supplied amount.
func NewDevDepositExpectation() *devDepositExpectation {
	return &devDepositExpectation{amounts: make(map[string]booking.Money)}
}

// ExpectedDeposit implements booking.DepositResolver. A nil receiver or an
// absent override fails closed / returns the fixed dev fixture respectively;
// no amount is ever invented by A1 itself.
func (d *devDepositExpectation) ExpectedDeposit(_ context.Context, kid, bookingID string) (booking.Money, error) {
	if d == nil {
		return booking.Money{}, booking.ErrDepositUnknown
	}
	key := kid + ":" + bookingID
	d.mu.Lock()
	m, ok := d.amounts[key]
	d.mu.Unlock()
	if !ok {
		return booking.Money{AmountMinor: 5000, Currency: "USD"}, nil
	}
	return m, nil
}

// Set implements the booking deposit-writer seam. It is server-side only:
// no wire path reaches it. The mutex makes concurrent overrides deterministic.
func (d *devDepositExpectation) Set(_ context.Context, kid, bookingID string, m booking.Money) error {
	if d == nil {
		return booking.ErrChargeUnavailable
	}
	key := kid + ":" + bookingID
	d.mu.Lock()
	if d.amounts == nil {
		d.amounts = make(map[string]booking.Money)
	}
	d.amounts[key] = m
	d.mu.Unlock()
	return nil
}
