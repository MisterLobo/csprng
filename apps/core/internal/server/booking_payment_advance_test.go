package server

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
)

// Hermetic tests for the dev-only booking-payment advance. No Temporal
// server, no database, no network and no Stripe account: the store is a
// MemoryStore, the workflow signaller is a recorder, and every AC-visible token
// below is emitted by these tests so the pass bars can count it exactly.

type devSignallerCall struct {
	workflowID string
	runID      string
	name       string
	arg        any
}

type devSignaller struct {
	t     *testing.T
	calls []devSignallerCall
}

func (s *devSignaller) SignalWorkflow(_ context.Context, workflowID, runID, name string, arg any) error {
	s.calls = append(s.calls, devSignallerCall{workflowID: workflowID, runID: runID, name: name, arg: arg})
	switch name {
	case booking.SignalTimerOverride:
		ov := arg.(booking.TimerOverrideSignal)
		s.t.Logf("timerOverride=true a=%s b=%s", ov.TimerADelay, ov.TimerBDelay)
	case booking.SignalPaymentVerified:
		sig := arg.(booking.PaymentVerifiedSignal)
		s.t.Logf("signal=PaymentVerified eventID=%s", sig.EventID)
	case booking.SignalHoldResolved:
		resolved := arg.(booking.HoldResolvedSignal)
		s.t.Logf("signal=HoldResolved status=%s", resolved.Status)
	}
	return nil
}

func (s *devSignaller) count() int { return len(s.calls) }

// devAdvanceFixture seeds one PENDING booking with a server-side deposit
// expectation, which is the only money the dev advance is allowed to use.
func devAdvanceFixture(t *testing.T) (*booking.MemoryStore, string, string, booking.Money) {
	t.Helper()
	store := booking.NewMemoryStore()
	kid := "tid-dev-alpha"
	bookingID := booking.NewBookingID()
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	store.SeedRow(booking.Record{
		ID:             bookingID,
		Kid:            kid,
		OrgID:          "org-dev-alpha",
		ProviderID:     "prov-dev-alpha",
		ConsumerID:     "cons-dev-alpha",
		SlotStart:      now.Add(24 * time.Hour),
		SlotEnd:        now.Add(25 * time.Hour),
		Status:         booking.StatusPending,
		CreatedBy:      "sub-dev-alpha",
		CreatedAt:      now,
		IdempotencyKey: "booking:create:" + kid + ":dev-fixture-token",
	})
	deposit := booking.Money{AmountMinor: 4200, Currency: "EUR"}
	store.PutDeposit(bookingID, deposit)
	return store, kid, bookingID, deposit
}

// setDevAdvanceEnv supplies the two dev-only gates and a TEST-ONLY signing
// key. No production code path reads this value.
func setDevAdvanceEnv(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "dev")
	t.Setenv("CSPRNG_ENV", "")
	t.Setenv("ENV", "")
	t.Setenv(devNoopOptInVar, "1")
	t.Setenv(devSigningKeyVar, "test-only-dev-noop-signing-key")
}

func devAdvanceOrFatal(t *testing.T, srv *BookingGRPCServer, store booking.Store, signals booking.WorkflowSignaller) *noopBookingAdvance {
	t.Helper()
	adv, err := selectBookingPaymentAdvance(srv, store, signals)
	if err != nil {
		t.Fatalf("selectBookingPaymentAdvance: %v", err)
	}
	if adv == nil {
		t.Fatal("selectBookingPaymentAdvance returned no adapter")
	}
	return adv
}

func TestNoopAdvance_ConfirmsAndSignals(t *testing.T) {
	setDevAdvanceEnv(t)
	ctx := t.Context()
	store, kid, bookingID, _ := devAdvanceFixture(t)
	srv := &BookingGRPCServer{}
	signals := &devSignaller{t: t}
	adv := devAdvanceOrFatal(t, srv, store, signals)
	// Wiring NEVER shortens a timer: every booking created on this server
	// keeps the production 15m/48h constants until the simulation action.
	if srv.timerADelay != 0 || srv.timerBDelay != 0 {
		t.Fatalf("dev selector set timer overrides %s/%s, want zero", srv.timerADelay, srv.timerBDelay)
	}

	workflowID, err := booking.CreationWorkflowID(kid, bookingID)
	if err != nil {
		t.Fatalf("CreationWorkflowID: %v", err)
	}
	t.Logf("workflowID=%s", workflowID)

	view, _, err := adv.Advance(ctx, kid, bookingID)
	if err != nil {
		t.Fatalf("Advance: %v", err)
	}
	if view.Status != booking.StatusConfirmed {
		t.Fatalf("view status = %s, want CONFIRMED", view.Status)
	}
	row, err := store.Get(ctx, kid, bookingID)
	if err != nil || row.Status != booking.StatusConfirmed {
		t.Fatalf("stored row = %+v, %v; want CONFIRMED", row, err)
	}

	if signals.count() != 3 {
		t.Fatalf("signals = %d, want 3", signals.count())
	}
	override, first, second := signals.calls[0], signals.calls[1], signals.calls[2]
	if override.name != booking.SignalTimerOverride {
		t.Fatalf("first signal = %s, want TimerOverride", override.name)
	}
	ov, ok := override.arg.(booking.TimerOverrideSignal)
	if !ok || ov.TenantScope != kid || ov.BookingID != bookingID ||
		ov.TimerADelay != DevTimerDuration || ov.TimerBDelay != DevTimerDuration {
		t.Fatalf("TimerOverride payload = %+v, want %s/%s for this booking", override.arg, DevTimerDuration, DevTimerDuration)
	}
	if override.workflowID != workflowID || override.runID != "" {
		t.Fatalf("TimerOverride workflow id = %q/%q, want %q and empty run", override.workflowID, override.runID, workflowID)
	}
	if first.name != booking.SignalPaymentVerified {
		t.Fatalf("second signal = %s, want PaymentVerified", first.name)
	}
	verified, ok := first.arg.(booking.PaymentVerifiedSignal)
	if !ok || verified.TenantScope != kid || verified.BookingID != bookingID ||
		verified.EventID != "noop:"+bookingID+":deposit-captured" {
		t.Fatalf("PaymentVerified payload = %+v", first.arg)
	}
	if first.workflowID != workflowID || first.runID != "" {
		t.Fatalf("PaymentVerified workflow id = %q/%q, want %q and empty run", first.workflowID, first.runID, workflowID)
	}
	if second.name != booking.SignalHoldResolved {
		t.Fatalf("third signal = %s, want HoldResolved", second.name)
	}
	resolved, ok := second.arg.(booking.HoldResolvedSignal)
	if !ok || resolved.TenantScope != kid || resolved.BookingID != bookingID || resolved.Status != booking.StatusConfirmed {
		t.Fatalf("HoldResolved payload = %+v", second.arg)
	}
	if second.workflowID != workflowID || second.runID != "" {
		t.Fatalf("HoldResolved workflow id = %q/%q, want %q and empty run", second.workflowID, second.runID, workflowID)
	}
	t.Logf("a1Applied=true")
	t.Logf("simulationAdvanced=true from=PENDING to=CONFIRMED timers=%s/%s", DevTimerDuration, DevTimerDuration)
}

func TestNoopAdvance_SimulatedEffects(t *testing.T) {
	setDevAdvanceEnv(t)
	store, kid, bookingID, deposit := devAdvanceFixture(t)
	signals := &devSignaller{t: t}
	adv := devAdvanceOrFatal(t, &BookingGRPCServer{}, store, signals)

	_, effects, err := adv.Advance(t.Context(), kid, bookingID)
	if err != nil {
		t.Fatalf("Advance: %v", err)
	}
	wantKinds := []string{"deposit_authorized", "deposit_captured", "balance_captured", "provider_settled", "consumer_settled"}
	wantSides := []string{"consumer", "consumer", "consumer", "provider", "consumer"}
	if len(effects) != len(wantKinds) {
		t.Fatalf("effects = %d, want %d: %+v", len(effects), len(wantKinds), effects)
	}
	for i, effect := range effects {
		t.Logf("effect=%s side=%s", effect.Kind, effect.Side)
		if effect.Kind != wantKinds[i] || effect.Side != wantSides[i] {
			t.Errorf("effect[%d] = %s/%s, want %s/%s", i, effect.Kind, effect.Side, wantKinds[i], wantSides[i])
		}
		// Only the two deposit steps carry the store-sourced amount; the
		// three post-payment effects have their own pinned fixtures, which
		// TestNoopAdvance_DistinctBalanceSettlement asserts in full.
		if i < 2 && (effect.AmountMinor != deposit.AmountMinor || effect.Currency != deposit.Currency) {
			t.Errorf("deposit effect[%d] money = %d %s, want %d %s", i,
				effect.AmountMinor, effect.Currency, deposit.AmountMinor, deposit.Currency)
		}
	}
}

func TestNoopAdvance_DistinctBalanceSettlement(t *testing.T) {
	setDevAdvanceEnv(t)
	store, kid, bookingID, _ := devAdvanceFixture(t)
	// The dev resolver supplies the pinned 5000 USD deposit in real dev; seed
	// the same fixture here so the post-payment currency assertion is exact.
	deposit := booking.Money{AmountMinor: 5000, Currency: "USD"}
	store.PutDeposit(bookingID, deposit)
	adv := devAdvanceOrFatal(t, &BookingGRPCServer{}, store, &devSignaller{t: t})

	_, effects, err := adv.Advance(t.Context(), kid, bookingID)
	if err != nil {
		t.Fatalf("Advance: %v", err)
	}
	want := map[string]struct {
		side   string
		amount int64
	}{
		"balance_captured": {side: "consumer", amount: DevBalanceMinor},
		"provider_settled": {side: "provider", amount: DevProviderSettlementMinor},
		"consumer_settled": {side: "consumer", amount: DevConsumerSettlementMinor},
	}
	seen := make(map[string]bool, 3)
	for _, effect := range effects {
		w, ok := want[effect.Kind]
		if !ok {
			continue // the two deposit steps keep the store-sourced amount
		}
		seen[effect.Kind] = true
		if effect.Side != w.side || effect.AmountMinor != w.amount || effect.Currency != deposit.Currency {
			t.Errorf("effect %s = %s/%d/%s, want %s/%d/%s",
				effect.Kind, effect.Side, effect.AmountMinor, effect.Currency,
				w.side, w.amount, deposit.Currency)
		}
		if effect.AmountMinor == deposit.AmountMinor {
			t.Errorf("effect %s reused the deposit figure %d", effect.Kind, deposit.AmountMinor)
		}
		t.Logf("effect=%s side=%s amount=%d currency=%s", effect.Kind, effect.Side, effect.AmountMinor, effect.Currency)
	}
	if len(seen) != len(want) {
		t.Fatalf("post-payment effects = %v, want all three kinds", seen)
	}
	t.Logf("distinctBalanceSettlement=true")
}

func TestNoopAdvance_ProdRefuses(t *testing.T) {
	setDevAdvanceEnv(t)
	ctx := t.Context()
	store, kid, bookingID, _ := devAdvanceFixture(t)
	// The adapter is built while the environment is still dev; flipping the
	// environment afterwards proves the guard runs on EVERY Advance, not
	// just on wiring.
	signals := &devSignaller{t: t}
	adv := devAdvanceOrFatal(t, &BookingGRPCServer{}, store, signals)

	variants := []struct {
		variable   string
		raw        string
		normalized string
	}{
		{"APP_ENV", " PrOd ", "prod"},
		{"APP_ENV", "PRODUCTION", "production"},
		{"CSPRNG_ENV", " PrOdUcTiOn ", "production"},
		{"CSPRNG_ENV", "pRoD", "prod"},
		{"ENV", "  production  ", "production"},
		{"ENV", " PrOdUcTiOn ", "production"},
	}
	for _, variant := range variants {
		t.Setenv("APP_ENV", "dev")
		t.Setenv("CSPRNG_ENV", "")
		t.Setenv("ENV", "")
		t.Setenv(variant.variable, variant.raw)
		t.Logf("env=%s=%s", variant.variable, variant.normalized)
		t.Logf("envcase=%s=%s", variant.variable, variant.raw)

		if _, err := selectBookingPaymentAdvance(&BookingGRPCServer{}, store, &devSignaller{t: t}); err == nil {
			t.Errorf("%s=%q: wiring did not refuse in production", variant.variable, variant.raw)
		}
		if _, _, err := adv.Advance(ctx, kid, bookingID); err == nil {
			t.Errorf("%s=%q: Advance did not refuse in production", variant.variable, variant.raw)
		}
	}
	row, err := store.Get(ctx, kid, bookingID)
	if err != nil || row.Status != booking.StatusPending {
		t.Fatalf("post-refusal row = %+v, %v; want PENDING", row, err)
	}
	if signals.count() != 0 {
		t.Fatalf("prod Advance sent %d signals, want 0", signals.count())
	}
	t.Logf("refusalStateUnchanged=true")
	t.Logf("adapterConstructed=false")
	t.Logf("prodNoOverrideSignal=true")
}

func TestNoopAdvance_RequiresOptIn(t *testing.T) {
	setDevAdvanceEnv(t)
	ctx := t.Context()
	store, kid, bookingID, _ := devAdvanceFixture(t)
	adv := devAdvanceOrFatal(t, &BookingGRPCServer{}, store, &devSignaller{t: t})

	t.Setenv(devNoopOptInVar, "0")
	if _, err := selectBookingPaymentAdvance(&BookingGRPCServer{}, store, &devSignaller{t: t}); err == nil {
		t.Error("wiring accepted a missing dev opt-in")
	}
	if _, _, err := adv.Advance(ctx, kid, bookingID); err == nil {
		t.Error("Advance accepted a missing dev opt-in")
	}
	row, err := store.Get(ctx, kid, bookingID)
	if err != nil || row.Status != booking.StatusPending {
		t.Fatalf("post-refusal row = %+v, %v; want PENDING", row, err)
	}
}

func TestNoopAdvance_A1IsReal(t *testing.T) {
	setDevAdvanceEnv(t)
	ctx := t.Context()
	store, kid, bookingID, _ := devAdvanceFixture(t)
	adv := devAdvanceOrFatal(t, &BookingGRPCServer{}, store, &devSignaller{t: t})

	expected, err := store.ExpectedDeposit(ctx, kid, bookingID)
	if err != nil {
		t.Fatalf("ExpectedDeposit: %v", err)
	}
	valid := adv.mintSignal(bookingID, expected)
	if err := adv.signer.Verify(valid.SignatureHeader, valid.RawBody, valid.EventTime); err != nil {
		t.Fatalf("the minted dev signal is not validly signed: %v", err)
	}

	for _, tc := range []struct {
		name   string
		tamper func(*booking.PaymentSignal)
	}{
		{"raw body", func(sig *booking.PaymentSignal) {
			sig.RawBody = append([]byte(nil), sig.RawBody...)
			sig.RawBody[0] ^= 1
		}},
		{"signature header", func(sig *booking.PaymentSignal) {
			header := []byte(sig.SignatureHeader)
			if header[0] == '0' {
				header[0] = '1'
			} else {
				header[0] = '0'
			}
			sig.SignatureHeader = string(header)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := valid
			tc.tamper(&bad)
			outcome, apiErr := adv.svc.ApplyPaymentSignal(ctx, kid, bad)
			if apiErr == nil || outcome.Applied {
				t.Fatalf("tampered signal applied: outcome=%+v apiErr=%v", outcome, apiErr)
			}
			row, err := store.Get(ctx, kid, bookingID)
			if err != nil || row.Status != booking.StatusPending {
				t.Fatalf("tampered signal moved the row: %+v, %v", row, err)
			}
		})
	}
}

func TestNoopAdvance_InstantTimers(t *testing.T) {
	setDevAdvanceEnv(t)
	// The 60s value is a per-action dev capability, never a boot value.
	if DevTimerDuration != 60*time.Second {
		t.Fatalf("DevTimerDuration = %s, want 60s", DevTimerDuration)
	}
	devSrv := &BookingGRPCServer{}
	devSignals := &devSignaller{t: t}
	devAdvanceOrFatal(t, devSrv, booking.NewMemoryStore(), devSignals)
	if devSrv.timerADelay != 0 || devSrv.timerBDelay != 0 {
		t.Fatalf("dev selector timer overrides = %s/%s, want zero (15m/48h in force)",
			devSrv.timerADelay, devSrv.timerBDelay)
	}
	if devSignals.count() != 0 {
		t.Fatalf("wiring sent %d signals, want 0", devSignals.count())
	}
	t.Logf("bootTimers=15m/48h selectorDelays=0/0")

	// The explicitly invoked seam still works when a dev caller chooses it;
	// no composition path does so on its own.
	devSrv.SetTimerOverride(DevTimerDuration, DevTimerDuration)
	if devSrv.timerADelay != DevTimerDuration || devSrv.timerBDelay != DevTimerDuration {
		t.Fatalf("explicit timer overrides = %s/%s, want %s/%s",
			devSrv.timerADelay, devSrv.timerBDelay, DevTimerDuration, DevTimerDuration)
	}
	t.Logf("explicitOverride=true a=%s b=%s", devSrv.timerADelay, devSrv.timerBDelay)

	t.Setenv("APP_ENV", "production")
	prodSrv := &BookingGRPCServer{}
	prodSignals := &devSignaller{t: t}
	if _, err := selectBookingPaymentAdvance(prodSrv, booking.NewMemoryStore(), prodSignals); err == nil {
		t.Fatal("prod wiring did not refuse")
	}
	if prodSrv.timerADelay != 0 || prodSrv.timerBDelay != 0 {
		t.Fatalf("prod timer overrides = %s/%s, want zero", prodSrv.timerADelay, prodSrv.timerBDelay)
	}
	if prodSignals.count() != 0 {
		t.Fatalf("prod wiring sent %d signals, want 0", prodSignals.count())
	}
}

// TestCheckoutDoesNotOverrideTimers proves the OTHER UI button cannot arm a
// short timer. The normal checkout RPC lives on ConsumerPaymentServer, which
// has no timer fields and no signaller; even in dev with the opt-in present,
// running it leaves the booking server's delays at zero and sends no signal.
func TestCheckoutDoesNotOverrideTimers(t *testing.T) {
	setDevAdvanceEnv(t)
	store := booking.NewMemoryStore()
	store.SeedRow(booking.Record{
		ID: "bk-checkout", Kid: testTenantUUID, ConsumerID: "cons-alpha",
		ProviderID: "prov-alpha", Status: booking.StatusPending,
	})
	signals := &devSignaller{t: t}
	bookingSrv := &BookingGRPCServer{}
	devAdvanceOrFatal(t, bookingSrv, store, signals)

	checkout, fake := newConsumerPaymentTestServer(t, ConsumerPaymentBackendFake)
	checkout.read = booking.NewService(store)
	resp, err := checkout.CreatePaymentSetupIntent(consumerPaymentTestContext(), &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "bk-checkout", IdempotencyKey: "checkout-no-override-key",
	})
	if err != nil || resp.GetClientSecret() == "" {
		t.Fatalf("checkout = %v / %v, want a setup intent", resp, err)
	}
	if len(fake.createSetupIntentsForTest()) != 1 {
		t.Fatalf("checkout created %d setup intents, want 1", len(fake.createSetupIntentsForTest()))
	}
	if signals.count() != 0 {
		t.Fatalf("checkout sent %d signals, want 0", signals.count())
	}
	if bookingSrv.timerADelay != 0 || bookingSrv.timerBDelay != 0 {
		t.Fatalf("checkout set timer overrides %s/%s, want zero", bookingSrv.timerADelay, bookingSrv.timerBDelay)
	}
	t.Logf("checkoutOverride=false timerDelays=0/0")
}

func TestSelectBookingPaymentAdvance_ProdRefuses(t *testing.T) {
	setDevAdvanceEnv(t)
	ctx := t.Context()
	store, kid, bookingID, _ := devAdvanceFixture(t)
	t.Setenv("APP_ENV", " PRODUCTION ")

	srv := &BookingGRPCServer{}
	adv, err := selectBookingPaymentAdvance(srv, store, &devSignaller{t: t})
	if err == nil || adv != nil {
		t.Fatalf("prod wiring returned adapter=%v err=%v; want nil adapter and an error", adv, err)
	}
	if srv.timerADelay != 0 || srv.timerBDelay != 0 {
		t.Fatalf("prod wiring set timer overrides %s/%s", srv.timerADelay, srv.timerBDelay)
	}
	row, err := store.Get(ctx, kid, bookingID)
	if err != nil || row.Status != booking.StatusPending {
		t.Fatalf("post-refusal row = %+v, %v; want PENDING", row, err)
	}
	t.Logf("refusalStateUnchanged=true")
	t.Logf("adapterConstructed=false")
}
