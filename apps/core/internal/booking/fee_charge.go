package booking

import (
	"context"
	"errors"
	"math"
	"math/bits"
	"sync"

	"github.com/csprng/core/internal/feetypes"
	"github.com/csprng/core/internal/payments"
)

// D-F1 (landed product ruling, TKT-188f Decision log) pins the charge-time
// fee arithmetic on integer minor units. These are the two ADR-012f bounds;
// no new bound or wire form is invented here.
const (
	feeMaxFixedMinor        = int64(99999999999) // fixed: 0..99999999999 minor units
	feeMaxPercentHundredths = int64(10000)       // percent: 0..10000 hundredths of a percent
	feePercentScale         = int64(10000)
	feePercentRoundHalf     = int64(5000)
)

// Fee-charge refusals. These are INTERNAL sentinels: they are mapped onto the
// package's existing closed API code set by feeAPIError (no new denial class,
// R4), and their messages never carry a stored value or money (mask-only, R5).
var (
	// ErrFeeConfigUnavailable is a missing/unreadable persisted fee row.
	ErrFeeConfigUnavailable = errors.New("booking: fee configuration unavailable")
	// ErrFeeConfigInvalid is a stored config that fails the closed vocabularies
	// or the int64 bound at read time (R3: refuse, never default to zero fee).
	ErrFeeConfigInvalid = errors.New("booking: fee configuration invalid")
	// ErrChargeUnavailable is a missing or failing money seam.
	ErrChargeUnavailable = errors.New("booking: charge seam unavailable")
	// ErrChargeAmountOverflow is an overflow in the percent multiply/add.
	ErrChargeAmountOverflow = errors.New("booking: fee arithmetic overflow")
	// ErrChargeAuthorizationUnknown means capture was asked for a booking whose
	// fee-inclusive authorization this process does not hold (fail closed).
	ErrChargeAuthorizationUnknown = errors.New("booking: charge authorization unknown")
)

// feeAPIError maps a fee-charge refusal onto an EXISTING wire code. It is the
// single mapping so no fee path can mint a new denial class (R4).
func feeAPIError(err error) *APIError {
	switch {
	case errors.Is(err, ErrChargeUnavailable):
		// A missing or failing money seam is a dependency failure, not a
		// caller error: reuse the package's existing 503 shape.
		return unavailable()
	case errors.Is(err, ErrFeeConfigUnavailable), errors.Is(err, ErrFeeConfigInvalid),
		errors.Is(err, ErrChargeAuthorizationUnknown), errors.Is(err, ErrChargeAmountOverflow):
		// 422 validation refusal: the booking cannot be charged as configured.
		// Reuses CodeValidationFailed from the closed set.
		return unprocessable(CodeValidationFailed, "booking charge cannot be composed")
	default:
		return storeError(err)
	}
}

// ChargePort is the saga-side view of the universal payment port. It is a
// local, structural interface over the UNCHANGED payments.AuthorizeRequest /
// CaptureRequest types: both payments.StripePort (prod variant) and
// payments.DevFake (no-infra variant) satisfy it without any fee field being
// added to that package (R8). Fee composition lives here, not in the port.
type ChargePort interface {
	AuthorizeDeposit(ctx context.Context, req payments.AuthorizeRequest) (payments.AuthorizeResult, error)
	CaptureDeposit(ctx context.Context, req payments.CaptureRequest) (payments.CaptureResult, error)
}

// composeCharge is the single authority for D-F1 commission/surcharge ×
// percent/fixed arithmetic on integer minor units. No float crosses the money
// boundary; every multiply/add is overflow-checked and every refusal is a
// stable sentinel with no amount in its message.
//
//	fixed:   fee = V
//	percent: fee = (B*V + 5000) / 10000   (integer round-half-up)
//	surcharge: charge = B + fee           (booker bears the fee)
//	commission: charge = B                (tenant retains fee; no charge added)
func composeCharge(base Money, cfg feetypes.FeeConfig) (Money, int64, error) {
	if base.AmountMinor < 0 || base.Currency == "" {
		return Money{}, 0, ErrFeeConfigInvalid
	}
	if !cfg.Application.Valid() || !cfg.Kind.Valid() {
		return Money{}, 0, ErrFeeConfigInvalid
	}
	if cfg.Value < 0 {
		return Money{}, 0, ErrFeeConfigInvalid
	}

	var fee int64
	switch cfg.Kind {
	case feetypes.FeeKindFixed:
		if cfg.Value > feeMaxFixedMinor {
			return Money{}, 0, ErrFeeConfigInvalid
		}
		fee = cfg.Value
	case feetypes.FeeKindPercent:
		if cfg.Value > feeMaxPercentHundredths {
			return Money{}, 0, ErrFeeConfigInvalid
		}
		product, ok := mulNonNeg(base.AmountMinor, cfg.Value)
		if !ok {
			return Money{}, 0, ErrChargeAmountOverflow
		}
		rounded, ok := addNonNeg(product, feePercentRoundHalf)
		if !ok {
			return Money{}, 0, ErrChargeAmountOverflow
		}
		fee = rounded / feePercentScale
	}

	charge := base
	if cfg.Application == feetypes.FeeApplicationSurcharge {
		total, ok := addNonNeg(base.AmountMinor, fee)
		if !ok {
			return Money{}, 0, ErrChargeAmountOverflow
		}
		charge.AmountMinor = total
	}
	// Commission: the fee is the tenant's retained amount carved tenant-side;
	// it is added to NO charge and there is no platform fee (D-F1/D-F2).
	return charge, fee, nil
}

// mulNonNeg multiplies two non-negative int64 values, refusing on overflow.
func mulNonNeg(a, b int64) (int64, bool) {
	hi, lo := bits.Mul64(uint64(a), uint64(b))
	if hi != 0 {
		return 0, false
	}
	r := int64(lo)
	if r < 0 {
		return 0, false
	}
	return r, true
}

// addNonNeg adds two non-negative int64 values, refusing on overflow.
func addNonNeg(a, b int64) (int64, bool) {
	r, carry := bits.Add64(uint64(a), uint64(b), 0)
	if carry != 0 || r > math.MaxInt64 {
		return 0, false
	}
	return int64(r), true
}

type chargeKey struct {
	kid       string
	bookingID string
}

type authorizedCharge struct {
	paymentRef string
	amount     Money
}

// ChargeService holds the saga-side composition and the two-phase charge.
// It reads the base deposit and the persisted fee config through the Store
// seam in the booking's kid scope — never from a client payload — composes
// the fee-inclusive money once, authorizes it at create/PENDING, and captures
// the identical amount at the verified PENDING → HELD signal.
//
// The authorization ledger is in-memory: the durable payments table has no
// migration yet (see BunStore.ExpectedDeposit), so a process restart before
// capture is an honest fail-closed gap, not a fabricated zero-fee charge.
type ChargeService struct {
	store Store
	port  ChargePort
	mu    sync.Mutex
	auths map[chargeKey]authorizedCharge
}

// NewChargeService builds the charge seam over the store and port. nil inputs
// are retained and refuse at use time (fail closed), never panic.
func NewChargeService(store Store, port ChargePort) *ChargeService {
	return &ChargeService{store: store, port: port, auths: make(map[chargeKey]authorizedCharge)}
}

// captureIdempotencyKey mints a stable, PII-free key for the capture call.
func captureIdempotencyKey(bookingID string) string {
	return "deposit:" + bookingID + ":capture"
}

// Authorize composes the fee-inclusive money for a freshly reserved booking,
// authorizes it through the port, and persists the composed amount as the
// booking's ExpectedDeposit so A1 (payment.go) and refund settlement both see
// the fee-inclusive figure. It is idempotent per (kid, bookingID): a replay
// returns the already-composed amount without composing a second fee.
func (c *ChargeService) Authorize(ctx context.Context, kid, bookingID string) (Money, error) {
	if c == nil || c.store == nil || c.port == nil || kid == "" || bookingID == "" {
		return Money{}, ErrChargeUnavailable
	}
	key := chargeKey{kid: kid, bookingID: bookingID}

	// Replay guard: composition must happen exactly once per deposit, or a
	// retry would read back the composed amount as the base and double-charge.
	c.mu.Lock()
	if prior, ok := c.auths[key]; ok {
		c.mu.Unlock()
		return prior.amount, nil
	}
	c.mu.Unlock()

	// Base B comes from the server-resolved deposit in this tenant scope,
	// never from the request. Missing base is a refusal, not zero.
	base, err := c.store.ExpectedDeposit(ctx, kid, bookingID)
	if err != nil {
		return Money{}, err
	}
	cfg, err := c.store.FeeConfig(ctx, kid)
	if err != nil {
		return Money{}, err
	}
	charge, _, err := composeCharge(base, cfg)
	if err != nil {
		return Money{}, err
	}

	res, err := c.port.AuthorizeDeposit(ctx, payments.AuthorizeRequest{
		IdempotencyKey: payments.AuthIdempotencyKey(bookingID, 1),
		BookingRef:     bookingID,
		AmountMinor:    charge.AmountMinor,
		Currency:       charge.Currency,
	})
	if err != nil {
		// The provider error is never rendered: it may carry account data.
		return Money{}, ErrChargeUnavailable
	}
	if res.PaymentRef == "" {
		return Money{}, ErrChargeUnavailable
	}

	// Persist the fee-inclusive expectation BEFORE recording the authorization
	// so a reader can never see a captured amount with a base-only expectation.
	if err := c.store.SetExpectedDeposit(ctx, kid, bookingID, charge); err != nil {
		return Money{}, err
	}
	c.mu.Lock()
	c.auths[key] = authorizedCharge{paymentRef: res.PaymentRef, amount: charge}
	c.mu.Unlock()
	return charge, nil
}

// Capture realizes the identical fee-inclusive authorization at the verified
// PENDING → HELD transition. It refuses when no authorization is held, and it
// never accepts a caller-supplied amount — the amount is the one authorized.
func (c *ChargeService) Capture(ctx context.Context, kid, bookingID string) error {
	if c == nil || c.port == nil || kid == "" || bookingID == "" {
		return ErrChargeUnavailable
	}
	c.mu.Lock()
	auth, ok := c.auths[chargeKey{kid: kid, bookingID: bookingID}]
	c.mu.Unlock()
	if !ok {
		return ErrChargeAuthorizationUnknown
	}
	_, err := c.port.CaptureDeposit(ctx, payments.CaptureRequest{
		PaymentRef:     auth.paymentRef,
		AmountMinor:    auth.amount.AmountMinor,
		Currency:       auth.amount.Currency,
		IdempotencyKey: captureIdempotencyKey(bookingID),
	})
	if err != nil {
		return ErrChargeUnavailable
	}
	return nil
}
