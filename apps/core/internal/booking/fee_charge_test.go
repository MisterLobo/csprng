package booking

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/feetypes"
	"github.com/csprng/core/internal/payments"
)

// recordingChargePort is the no-infra ChargePort fake. It records every
// authorize/capture ask and is idempotent on the authorize key, so a replayed
// create cannot double-authorize. No network and no Stripe account.
type recordingChargePort struct {
	mu             sync.Mutex
	authorizations []payments.AuthorizeRequest
	captures       []payments.CaptureRequest
	authByKey      map[string]payments.AuthorizeResult
	authErr        error
	captureErr     error
}

func (p *recordingChargePort) AuthorizeDeposit(_ context.Context, req payments.AuthorizeRequest) (payments.AuthorizeResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.authErr != nil {
		return payments.AuthorizeResult{}, p.authErr
	}
	p.authorizations = append(p.authorizations, req)
	if p.authByKey == nil {
		p.authByKey = make(map[string]payments.AuthorizeResult)
	}
	if prior, ok := p.authByKey[req.IdempotencyKey]; ok {
		return prior, nil
	}
	res := payments.AuthorizeResult{
		PaymentRef:  "fake_pi_188f",
		Status:      "requires_capture",
		AmountMinor: req.AmountMinor,
		Currency:    req.Currency,
	}
	p.authByKey[req.IdempotencyKey] = res
	return res, nil
}

func (p *recordingChargePort) CaptureDeposit(_ context.Context, req payments.CaptureRequest) (payments.CaptureResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.captures = append(p.captures, req)
	if p.captureErr != nil {
		return payments.CaptureResult{}, p.captureErr
	}
	return payments.CaptureResult{
		PaymentRef:  req.PaymentRef,
		Status:      "captured",
		AmountMinor: req.AmountMinor,
		Currency:    req.Currency,
	}, nil
}

func (p *recordingChargePort) authorizeAsks() []payments.AuthorizeRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]payments.AuthorizeRequest(nil), p.authorizations...)
}

func (p *recordingChargePort) captureAsks() []payments.CaptureRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]payments.CaptureRequest(nil), p.captures...)
}

// feeFixture is the hermetic (no DSN, no Stripe) charge fixture. It proves
// config authority structurally: ChargeService.Authorize takes only a tenant
// scope and a booking id — the fee config lives in the store, never in the
// call, so no client-supplied fee can enter the composition.
type feeFixture struct {
	store    *MemoryStore
	port     *recordingChargePort
	charge   *ChargeService
	alerts   *recordingAlert
	verifier *HMACVerifier
}

func feeConfig(application feetypes.FeeApplication, kind feetypes.FeeKind, value int64) feetypes.FeeConfig {
	return feetypes.FeeConfig{Application: application, Kind: kind, Value: value}
}

func newFeeFixture(t *testing.T, cfg feetypes.FeeConfig, base Money) (*feeFixture, Record) {
	t.Helper()
	store := NewMemoryStore()
	store.PutProvider(ProviderRef{ID: fixtureProvider, OrgID: fixtureOrg, Active: true})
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
		IdempotencyKey: "booking:create:" + fixtureKid + ":fee-fixture",
	}
	store.SeedRow(rec)
	store.PutDeposit(rec.ID, base)
	store.PutFeeConfig(fixtureKid, cfg)
	verifier, err := NewHMACVerifier([]byte(fixtureSecret))
	if err != nil {
		t.Fatalf("NewHMACVerifier: %v", err)
	}
	port := &recordingChargePort{}
	charge := NewChargeService(store, port)
	return &feeFixture{
		store:    store,
		port:     port,
		charge:   charge,
		alerts:   &recordingAlert{},
		verifier: verifier,
	}, rec
}

// AC2 — fee read from persisted config at charge, fail-closed.
func TestChargeFee_ConfigAuthority(t *testing.T) {
	base := Money{AmountMinor: 20000, Currency: "EUR"}

	t.Run("commission percent reads stored config", func(t *testing.T) {
		f, rec := newFeeFixture(t, feeConfig(feetypes.FeeApplicationCommission, feetypes.FeeKindPercent, 1250), base)
		got, err := f.charge.Authorize(t.Context(), fixtureKid, rec.ID)
		if err != nil {
			t.Fatalf("Authorize: %v", err)
		}
		if got.AmountMinor != 20000 {
			t.Fatalf("commission charge = %d, want base 20000", got.AmountMinor)
		}
	})

	t.Run("surcharge fixed reads stored config", func(t *testing.T) {
		f, rec := newFeeFixture(t, feeConfig(feetypes.FeeApplicationSurcharge, feetypes.FeeKindFixed, 2500), base)
		got, err := f.charge.Authorize(t.Context(), fixtureKid, rec.ID)
		if err != nil {
			t.Fatalf("Authorize: %v", err)
		}
		if got.AmountMinor != 22500 {
			t.Fatalf("surcharge charge = %d, want 22500", got.AmountMinor)
		}
		// The composed amount is what A1/refund will read from the store.
		expected, err := f.store.ExpectedDeposit(t.Context(), fixtureKid, rec.ID)
		if err != nil || expected.AmountMinor != 22500 {
			t.Fatalf("ExpectedDeposit = %+v, %v; want fee-inclusive 22500", expected, err)
		}
		asks := f.port.authorizeAsks()
		if len(asks) != 1 || asks[0].AmountMinor != 22500 {
			t.Fatalf("authorize asks = %+v, want one composed 22500 ask", asks)
		}
	})

	t.Run("missing config row refuses", func(t *testing.T) {
		f, rec := newFeeFixture(t, feeConfig(feetypes.FeeApplicationSurcharge, feetypes.FeeKindFixed, 2500), base)
		// Remove the tenant's config: no row is not a zero-fee default.
		f.store.mu.Lock()
		delete(f.store.fees, fixtureKid)
		f.store.mu.Unlock()
		_, err := f.charge.Authorize(t.Context(), fixtureKid, rec.ID)
		if !errors.Is(err, ErrFeeConfigUnavailable) {
			t.Fatalf("missing config: got %v, want ErrFeeConfigUnavailable", err)
		}
	})

	t.Run("unknown application refuses", func(t *testing.T) {
		f, rec := newFeeFixture(t, feeConfig(feetypes.FeeApplication("bogus"), feetypes.FeeKindFixed, 2500), base)
		_, err := f.charge.Authorize(t.Context(), fixtureKid, rec.ID)
		if !errors.Is(err, ErrFeeConfigInvalid) {
			t.Fatalf("unknown application: got %v, want ErrFeeConfigInvalid", err)
		}
	})

	for _, tc := range []struct {
		name string
		cfg  feetypes.FeeConfig
	}{
		{"negative fixed refuses", feeConfig(feetypes.FeeApplicationSurcharge, feetypes.FeeKindFixed, -1)},
		{"over-bound fixed 100000000000 refuses", feeConfig(feetypes.FeeApplicationSurcharge, feetypes.FeeKindFixed, 100000000000)},
		{"percent over bound 10001 refuses", feeConfig(feetypes.FeeApplicationSurcharge, feetypes.FeeKindPercent, 10001)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, rec := newFeeFixture(t, tc.cfg, base)
			_, err := f.charge.Authorize(t.Context(), fixtureKid, rec.ID)
			if !errors.Is(err, ErrFeeConfigInvalid) {
				t.Fatalf("%s: got %v, want ErrFeeConfigInvalid", tc.name, err)
			}
		})
	}
}

// AC3 — one fee-bearing authority; D-F1 table on integer minor units.
func TestChargeFee_MathAuthority(t *testing.T) {
	cases := []struct {
		name       string
		base       Money
		cfg        feetypes.FeeConfig
		wantCharge int64
		wantFee    int64
	}{
		{
			name:       "fixed surcharge 20000+2500",
			base:       Money{AmountMinor: 20000, Currency: "EUR"},
			cfg:        feeConfig(feetypes.FeeApplicationSurcharge, feetypes.FeeKindFixed, 2500),
			wantCharge: 22500, wantFee: 2500,
		},
		{
			name:       "fixed commission 20000+2500",
			base:       Money{AmountMinor: 20000, Currency: "EUR"},
			cfg:        feeConfig(feetypes.FeeApplicationCommission, feetypes.FeeKindFixed, 2500),
			wantCharge: 20000, wantFee: 2500,
		},
		{
			// D-F1's tie case: (10004*1250+5000)/10000 = 1251 (round half up).
			name:       "percent surcharge tie 10004@1250",
			base:       Money{AmountMinor: 10004, Currency: "EUR"},
			cfg:        feeConfig(feetypes.FeeApplicationSurcharge, feetypes.FeeKindPercent, 1250),
			wantCharge: 11255, wantFee: 1251,
		},
		{
			// Formula (B*V+5000)/10000 with V=1250 (12.50%) gives 2500 on a
			// 20000 base — D-F1's illustrative "250" for this row is a
			// transcription error; the tie row above confirms the formula.
			name:       "percent surcharge 20000@1250",
			base:       Money{AmountMinor: 20000, Currency: "EUR"},
			cfg:        feeConfig(feetypes.FeeApplicationSurcharge, feetypes.FeeKindPercent, 1250),
			wantCharge: 22500, wantFee: 2500,
		},
		{
			name:       "percent commission 20000@1250",
			base:       Money{AmountMinor: 20000, Currency: "EUR"},
			cfg:        feeConfig(feetypes.FeeApplicationCommission, feetypes.FeeKindPercent, 1250),
			wantCharge: 20000, wantFee: 2500,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			charge, fee, err := composeCharge(tc.base, tc.cfg)
			if err != nil {
				t.Fatalf("composeCharge: %v", err)
			}
			if charge.AmountMinor != tc.wantCharge {
				t.Errorf("charge = %d, want %d", charge.AmountMinor, tc.wantCharge)
			}
			if fee != tc.wantFee {
				t.Errorf("fee = %d, want %d", fee, tc.wantFee)
			}
		})
	}
}

// AC4 — A1 amount assertion parity: the fee-inclusive ExpectedDeposit matches
// the verified signal so PENDING → HELD happens exactly once; a mismatched
// fee-adjusted amount transitions nothing and raises the existing alert.
func TestChargeFee_A1AssertionParity(t *testing.T) {
	t.Run("fee-inclusive signal transitions once and captures", func(t *testing.T) {
		cfg := feeConfig(feetypes.FeeApplicationSurcharge, feetypes.FeeKindFixed, 2500)
		f, rec := newFeeFixture(t, cfg, Money{AmountMinor: 20000, Currency: "EUR"})
		charge, err := f.charge.Authorize(t.Context(), fixtureKid, rec.ID)
		if err != nil {
			t.Fatalf("Authorize: %v", err)
		}
		svc := NewService(f.store,
			WithClock(func() time.Time { return fixtureNow }),
			WithSignatureVerifier(f.verifier),
			WithAlertSink(f.alerts),
			WithChargeService(f.charge),
		)
		body := paymentBody(rec.ID, charge.AmountMinor, charge.Currency)
		outcome, apiErr := svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
			EventID:         "evt_fee_parity_" + rec.ID,
			EventType:       EventPaymentIntentSucceeded,
			BookingID:       rec.ID,
			AmountMinor:     charge.AmountMinor,
			Currency:        charge.Currency,
			EventTime:       fixtureNow,
			RawBody:         body,
			SignatureHeader: f.verifier.Sign(body, fixtureNow),
		})
		if apiErr != nil {
			t.Fatalf("ApplyPaymentSignal: %v", apiErr)
		}
		if !outcome.Applied {
			t.Fatal("signal was not applied")
		}
		var held int
		for _, h := range f.store.History() {
			if h.From == StatusPending && h.To == StatusHeld {
				held++
			}
		}
		if held != 1 {
			t.Fatalf("PENDING→HELD transitions = %d, want 1", held)
		}
		caps := f.port.captureAsks()
		if len(caps) != 1 || caps[0].AmountMinor != charge.AmountMinor {
			t.Fatalf("capture asks = %+v, want one ask of %d", caps, charge.AmountMinor)
		}
		authorizeAsks := f.port.authorizeAsks()
		if len(authorizeAsks) != 1 || authorizeAsks[0].AmountMinor != caps[0].AmountMinor {
			t.Fatal("capture did not equal the authorized fee-inclusive amount")
		}
	})

	t.Run("mismatched fee-adjusted amount transitions nothing and alerts", func(t *testing.T) {
		cfg := feeConfig(feetypes.FeeApplicationSurcharge, feetypes.FeeKindFixed, 2500)
		f, rec := newFeeFixture(t, cfg, Money{AmountMinor: 20000, Currency: "EUR"})
		charge, err := f.charge.Authorize(t.Context(), fixtureKid, rec.ID)
		if err != nil {
			t.Fatalf("Authorize: %v", err)
		}
		svc := NewService(f.store,
			WithClock(func() time.Time { return fixtureNow }),
			WithSignatureVerifier(f.verifier),
			WithAlertSink(f.alerts),
			WithChargeService(f.charge),
		)
		badAmount := charge.AmountMinor + 1
		body := paymentBody(rec.ID, badAmount, charge.Currency)
		_, apiErr := svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
			EventID:         "evt_fee_mismatch_" + rec.ID,
			EventType:       EventPaymentIntentSucceeded,
			BookingID:       rec.ID,
			AmountMinor:     badAmount,
			Currency:        charge.Currency,
			EventTime:       fixtureNow,
			RawBody:         body,
			SignatureHeader: f.verifier.Sign(body, fixtureNow),
		})
		if apiErr == nil || apiErr.Code != CodeAmountMismatch {
			t.Fatalf("mismatch: got %v, want %s", apiErr, CodeAmountMismatch)
		}
		if len(f.store.History()) != 0 {
			t.Fatalf("mismatch transitioned the row: %+v", f.store.History())
		}
		if len(f.alerts.reasons) == 0 {
			t.Fatal("mismatch raised no alert")
		}
		if len(f.port.captureAsks()) != 0 {
			t.Fatal("a failed A1 assertion captured money")
		}
	})
}

// AC5 — refund parity under one per-deposit key. The three refund paths all
// read the fee-inclusive ExpectedDeposit the charge composed.
func TestChargeFee_RefundMirrorsCharge(t *testing.T) {
	cfg := feeConfig(feetypes.FeeApplicationSurcharge, feetypes.FeeKindFixed, 2500)
	// seedHeld() seeds a 5000-cent base; the surcharge makes 7500 the amount
	// the booker actually paid and therefore the amount every path refunds.
	const wantAmount int64 = 7500

	composeExpected := func(t *testing.T, store *MemoryStore, bookingID string) {
		t.Helper()
		base, err := store.ExpectedDeposit(t.Context(), fixtureKid, bookingID)
		if err != nil {
			t.Fatalf("base deposit: %v", err)
		}
		charge, _, err := composeCharge(base, cfg)
		if err != nil {
			t.Fatalf("compose: %v", err)
		}
		if err := store.SetExpectedDeposit(t.Context(), fixtureKid, bookingID, charge); err != nil {
			t.Fatalf("SetExpectedDeposit: %v", err)
		}
	}

	paths := []struct {
		name string
		run  func(t *testing.T, f *fixture, held Record)
	}{
		{
			name: "consumer cancel out of HELD",
			run: func(t *testing.T, f *fixture, held Record) {
				if _, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), held.ID, CancelInput{}); apiErr != nil {
					t.Fatalf("Cancel: %v", apiErr)
				}
			},
		},
		{
			name: "provider reject",
			run: func(t *testing.T, f *fixture, held Record) {
				if _, apiErr := f.svc.Reject(t.Context(), providerCaller(), held.ID, RejectInput{}); apiErr != nil {
					t.Fatalf("Reject: %v", apiErr)
				}
			},
		},
		{
			name: "Timer-B expiry",
			run: func(t *testing.T, f *fixture, held Record) {
				saga := NewSagaService(f.store,
					WithSagaClock(func() time.Time { return fixtureNow }),
					WithPaymentPort(f.refunds),
					WithSagaAlertSink(f.alerts),
				)
				out, err := saga.ExpireHold(t.Context(), BookingRef{
					TenantScope: fixtureKid, BookingID: held.ID,
					FiredAt: fixtureNow.Add(48 * time.Hour),
				})
				if err != nil {
					t.Fatalf("ExpireHold: %v", err)
				}
				if !out.Refunded && !out.Expired {
					t.Fatalf("expiry did not settle: %+v", out)
				}
			},
		},
	}

	for _, path := range paths {
		t.Run(path.name, func(t *testing.T) {
			f := newFixture(t)
			held := f.seedHeld()
			composeExpected(t, f.store, held.ID)
			path.run(t, f, held)
			if f.refunds.calls() != 1 {
				t.Fatalf("refund calls = %d, want 1", f.refunds.calls())
			}
			req := f.refunds.requests[0]
			if req.Amount.AmountMinor != wantAmount || req.Amount.Currency != "EUR" {
				t.Fatalf("refunded %+v, want fee-inclusive %d EUR", req.Amount, wantAmount)
			}
			if req.IdempotencyKey != RefundIdempotencyKey(held.ID) ||
				req.IdempotencyKey != "booking:"+held.ID+":payment:deposit-refund" {
				t.Fatalf("refund key = %q, want the single per-deposit key", req.IdempotencyKey)
			}
		})
	}

	t.Run("racing paths produce one refund receipt", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		composeExpected(t, f.store, held.ID)
		// Both paths present the SAME per-deposit key; the idempotent port
		// honours one receipt even though both call it.
		req := RefundRequestFor(fixtureKid, held.ID,
			Money{AmountMinor: wantAmount, Currency: "EUR"}, ReasonHoldExpiry)
		first, err := settleRefund(t.Context(), f.refunds, req, nil)
		if err != nil || !first.Refunded {
			t.Fatalf("first refund = %+v, %v", first, err)
		}
		second, err := settleRefund(t.Context(), f.refunds, req, nil)
		if err != nil || !second.Refunded {
			t.Fatalf("second refund = %+v, %v", second, err)
		}
		if second.Replay != true || f.refunds.honoured[req.IdempotencyKey].RefundID != first.RefundID {
			t.Fatal("the second path produced a distinct refund receipt")
		}
		if f.refunds.calls() != 2 || len(f.refunds.honoured) != 1 {
			t.Fatalf("two asks saw %d calls and %d honoured keys, want 2 and 1",
				f.refunds.calls(), len(f.refunds.honoured))
		}
	})
}

// AC6 — no new denial class and mask-only audit.
func TestChargeFee_DenialAndAuditMask(t *testing.T) {
	closed := map[string]bool{
		CodeValidationFailed: true, CodeStoreUnavailable: true, CodeDepositUnknown: true,
		CodeAmountMismatch: true, CodeCurrencyMismatch: true, CodeIllegalTransition: true,
		CodeInternalInvariant: true,
	}
	t.Run("fee refusals reuse existing codes", func(t *testing.T) {
		for _, cause := range []error{
			ErrFeeConfigUnavailable, ErrFeeConfigInvalid, ErrChargeUnavailable,
			ErrChargeAuthorizationUnknown, ErrChargeAmountOverflow,
		} {
			apiErr := feeAPIError(cause)
			if apiErr == nil || !closed[apiErr.Code] {
				t.Errorf("%v mapped to code %q, outside closed set", cause, codeOf(apiErr))
			}
		}
	})

	t.Run("no money or customer token in refusal records", func(t *testing.T) {
		_, _, err := composeCharge(
			Money{AmountMinor: 20000, Currency: "EUR"},
			feeConfig(feetypes.FeeApplicationSurcharge, feetypes.FeeKindFixed, 100000000000),
		)
		if err == nil {
			t.Fatal("over-bound config did not refuse")
		}
		mask := strings.ToLower(err.Error() + " " + feeAPIError(err).Message +
			" " + denialReasonChargeUnavailable + " " + denialReasonChargeCaptureFailed)
		for _, token := range []string{"fee_value", "fee_kind", "fee_application", "22500", "20000", "eur", "customer", "sub-"} {
			if strings.Contains(mask, token) {
				t.Errorf("refusal record leaked %q: %q", token, mask)
			}
		}
	})

	t.Run("wire and alert surfaces stay in closed vocabulary", func(t *testing.T) {
		f, _ := newFeeFixture(t, feeConfig(feetypes.FeeApplicationSurcharge, feetypes.FeeKindFixed, 2500),
			Money{AmountMinor: 20000, Currency: "EUR"})
		f.store.mu.Lock()
		delete(f.store.fees, fixtureKid)
		f.store.mu.Unlock()
		saga := NewSagaService(f.store,
			WithSagaClock(func() time.Time { return fixtureNow }),
			WithSagaChargeService(f.charge),
			WithSagaAlertSink(f.alerts),
		)
		token, err := NewIdempotencyToken()
		if err != nil {
			t.Fatal(err)
		}
		bid := NewBookingID()
		f.store.PutDeposit(bid, Money{AmountMinor: 20000, Currency: "EUR"})
		_, err = saga.ReserveSlot(t.Context(), CreationArgs{
			TenantScope: fixtureKid, BookingID: bid,
			ProviderID: fixtureProvider, ConsumerID: fixtureConsumer,
			CreatedBy: "sub-consumer-alpha",
			// A distinct window: the fixture already seeded a row at +24h..+25h.
			SlotStart: fixtureNow.Add(48 * time.Hour), SlotEnd: fixtureNow.Add(49 * time.Hour),
			IdempotencyToken: token, MaxSlotDuration: 4 * time.Hour,
		})
		if !errors.Is(err, ErrFeeConfigUnavailable) {
			t.Fatalf("ReserveSlot with no config: got %v, want ErrFeeConfigUnavailable", err)
		}
		if len(f.alerts.reasons) != 1 || f.alerts.reasons[0] != denialReasonChargeUnavailable {
			t.Fatalf("alert reasons = %v, want one %q", f.alerts.reasons, denialReasonChargeUnavailable)
		}
	})
}

func codeOf(e *APIError) string {
	if e == nil {
		return "<nil>"
	}
	return e.Code
}

// AC7 part — the no-infra fake refuses to boot under a production marker.
func TestChargeFee_FakeRefusesProdBoot(t *testing.T) {
	if _, err := payments.NewPortWithOptions("devfake", "prod", payments.WallClock(), []byte("secret")); err == nil {
		t.Fatal("devfake backend booted under APP_ENV=prod")
	}
	// The charge seam itself also fails closed with no store or port.
	cs := NewChargeService(nil, nil)
	if _, err := cs.Authorize(t.Context(), fixtureKid, NewBookingID()); !errors.Is(err, ErrChargeUnavailable) {
		t.Fatalf("nil charge seam authorized: %v", err)
	}
}

// AC7 part — the real adapter variant is constructible against a testmode
// fixture, and the durable store seam reads config behind the same port. No
// live key, no network call, no DB, no live money (D-F3 stays deferred).
func TestChargeFee_ProdVariantTestmodeFixture(t *testing.T) {
	port, err := payments.NewStripePort(payments.Credentials{
		APIKey:        "sk_test_188f_localfixture",
		WebhookSecret: "whsec_188f_localfixture",
		AccountRef:    "testmode-fixture-188f",
	})
	if err != nil {
		t.Fatalf("construct testmode StripePort: %v", err)
	}
	var cp ChargePort = port // real adapter satisfies the saga-side port
	if cp == nil {
		t.Fatal("nil ChargePort from testmode fixture")
	}

	want := feeConfig(feetypes.FeeApplicationSurcharge, feetypes.FeeKindPercent, 1250)
	store := NewBunStore(nil,
		WithFeeConfigResolver(func(_ context.Context, kid string) (feetypes.FeeConfig, error) {
			if kid != fixtureKid {
				return feetypes.FeeConfig{}, ErrFeeConfigUnavailable
			}
			return want, nil
		}),
		WithDepositWriter(func(context.Context, string, string, Money) error { return nil }),
	)
	got, err := store.FeeConfig(t.Context(), fixtureKid)
	if err != nil || got != want {
		t.Fatalf("prod store FeeConfig = %+v, %v; want %+v", got, err, want)
	}
	if err := store.SetExpectedDeposit(t.Context(), fixtureKid, NewBookingID(),
		Money{AmountMinor: 20250, Currency: "EUR"}); err != nil {
		t.Fatalf("prod store SetExpectedDeposit: %v", err)
	}
	// Composition over the real adapter + durable store seam is constructible
	// without a live call.
	if cs := NewChargeService(store, cp); cs == nil {
		t.Fatal("nil ChargeService over prod-variant seams")
	}
}
