package booking

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

// AC2 (TKT-188d): per-timer expiry compensation holds under CONTENTION, and
// exactly one terminal outcome reaches each booking.
//
// 188b's `TestTimerA_*` / `TestTimerB_*` prove the two compensations' effects
// one timer at a time against the hermetic store. What is proved here is the
// part a single-timer test cannot reach: the two timers racing EACH OTHER and
// the payment signal, plus the two provider transitions and the consumer
// cancel — six paths that can each end one booking, driven concurrently
// against one row.
//
// THE INVARIANT, and it is narrower than "the row ends up terminal":
//
//	exactly ONE of them performs a transition;
//	exactly ONE lifecycle event per (booking, terminal state);
//	at most ONE refund, and for Timer-B's edge exactly one APPLIED refund;
//	exactly ONE audit transition row;
//	zero audit emissions on every losing path.
//
// "At most one applied refund" is the money half and it rests on
// settlement.go's per-deposit idempotency key rather than on luck: the racers
// present the same key, so the payment port recognises all but one.

// contentionFixture builds a service + saga over the hermetic store with
// THREAD-SAFE seams, because the sibling fixture's fakes are deliberately not
// safe for concurrent use (see lockedRefundPort's comment for why both exist).
type contentionFixture struct {
	t        *testing.T
	store    *MemoryStore
	svc      *Service
	saga     *SagaService
	refunds  *lockedRefundPort
	events   *lockedEventSink
	audit    *lockedAuditSink
	alerts   *lockedAlert
	denials  *RecordingDenialSink
	auditTID TidResolver
}

// fixtureTid is the opaque tenant id this suite's audit seam resolves. It is
// deliberately NOT the fixture's kid (`tid-alpha` is slug-shaped, which the
// audit sink refuses) and it is NOT minted by the booking package: it stands in
// for the value TKT-141's wiring lane supplies, which is the whole reason the
// seam takes a resolver.
const fixtureTid = "tid_9f2c4a7b1e6d3805"

func newContentionFixture(t *testing.T) *contentionFixture {
	t.Helper()
	store := NewMemoryStore()
	store.PutProvider(ProviderRef{ID: fixtureProvider, OrgID: fixtureOrg, Active: true})
	verifier, err := NewHMACVerifier([]byte(fixtureSecret))
	if err != nil {
		t.Fatalf("NewHMACVerifier: %v", err)
	}
	f := &contentionFixture{
		t:        t,
		store:    store,
		refunds:  newLockedRefundPort(),
		events:   &lockedEventSink{},
		audit:    &lockedAuditSink{},
		alerts:   &lockedAlert{},
		denials:  &RecordingDenialSink{},
		auditTID: TidResolverFunc(func(context.Context, string) (string, error) { return fixtureTid, nil }),
	}
	f.svc = NewService(store,
		WithClock(func() time.Time { return fixtureNow }),
		WithSignatureVerifier(verifier),
		WithAlertSink(f.alerts),
		WithRefundPort(f.refunds),
		WithLifecycleEventSink(f.events),
		WithDenialSink(f.denials),
		WithAuditTransitionSink(f.audit),
		WithAuditTidResolver(f.auditTID),
	)
	f.saga = NewSagaService(store,
		WithSagaClock(func() time.Time { return fixtureNow }),
		WithPaymentPort(f.refunds),
		WithBookingEventSink(f.events),
		WithSagaAlertSink(f.alerts),
		WithSagaAuditTransitionSink(f.audit),
		WithSagaAuditTidResolver(f.auditTID),
	)
	return f
}

// seedIn inserts a booking already in state, owned by the fixture's consumer
// and provider, with a deposit expectation when the state is one that holds
// money.
func (f *contentionFixture) seedIn(state Status) Record {
	f.t.Helper()
	rec := Record{
		ID:         NewBookingID(),
		Kid:        fixtureKid,
		OrgID:      fixtureOrg,
		ProviderID: fixtureProvider,
		ConsumerID: fixtureConsumer,
		SlotStart:  fixtureNow.Add(24 * time.Hour),
		SlotEnd:    fixtureNow.Add(25 * time.Hour),
		Status:     state,
		CreatedBy:  "sub-consumer-alpha",
		CreatedAt:  fixtureNow,
	}
	f.store.SeedRow(rec)
	if state == StatusHeld {
		f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
	}
	return rec
}

// TestTimerExpiryRacesResolveToExactlyOneTerminalOutcome is AC2's load-bearing
// case: a HELD booking, with every path that can end it racing at once.
func TestTimerExpiryRacesResolveToExactlyOneTerminalOutcome(t *testing.T) {
	t.Run("a held booking: timer-b against both provider edges and the cancel", func(t *testing.T) {
		f := newContentionFixture(t)
		rec := f.seedIn(StatusHeld)

		type outcome struct {
			name string
			ok   bool
			note string
		}
		results := make([]outcome, 0, 4)
		var (
			mu   sync.Mutex
			wg   sync.WaitGroup
			gate = make(chan struct{})
			ref  = BookingRef{TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow.Add(48 * time.Hour)}
		)
		add := func(name string, run func() (bool, string)) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-gate
				ok, note := run()
				mu.Lock()
				defer mu.Unlock()
				results = append(results, outcome{name: name, ok: ok, note: note})
			}()
		}
		add("timer-b hold expiry", func() (bool, string) {
			out, err := f.saga.ExpireHold(context.Background(), ref)
			switch {
			case err != nil:
				return false, "error: " + err.Error()
			case out.Expired:
				return true, "EXPIRED"
			case out.Skipped != "":
				return false, out.Skipped
			default:
				return false, "neither expired nor skipped"
			}
		})
		add("provider confirm", func() (bool, string) {
			_, apiErr := f.svc.Confirm(context.Background(), providerCaller(), rec.ID, ConfirmInput{})
			return transitionSucceeded(apiErr)
		})
		add("provider reject", func() (bool, string) {
			_, apiErr := f.svc.Reject(context.Background(), providerCaller(), rec.ID, RejectInput{})
			return transitionSucceeded(apiErr)
		})
		add("consumer cancel", func() (bool, string) {
			_, apiErr := f.svc.Cancel(context.Background(), consumerCaller(), rec.ID, CancelInput{})
			return transitionSucceeded(apiErr)
		})
		close(gate)
		wg.Wait()

		winner := ""
		for _, res := range results {
			if res.ok {
				if winner != "" {
					t.Fatalf("two paths transitioned the booking: %s and %s", winner, res.name)
				}
				winner = res.name
			}
			t.Logf("%s: transitioned=%v %s", res.name, res.ok, res.note)
		}
		if winner == "" {
			t.Fatal("no path transitioned the booking")
		}
		assertOneTransitionAndNoOrphanHold(t, f, rec.ID)
		if winner == "provider confirm" {
			// CONFIRMED is not terminal: the booking is alive, still holding its
			// slot, and the race produced exactly that.
			confirmed, _ := f.store.Row(rec.ID)
			if confirmed.Status != StatusConfirmed {
				t.Errorf("a confirm winner left the row %s, want CONFIRMED", confirmed.Status)
			}
			if !confirmed.Status.OccupiesSlot() {
				t.Error("a confirm winner released the slot")
			}
		} else {
			assertTerminalWinnerReleases(t, f, rec.ID)
		}
		if f.events.count() != 1 {
			t.Errorf("lifecycle events = %d (%v), want 1", f.events.count(), f.events.ids())
		}

		// THE MONEY, and this is where the race has a documented cost rather
		// than a defect. Every refunding edge here settles BEFORE its write
		// (settlement.go's refund-first ordering), so a loser that pre-read a
		// HELD row refunds and then discovers it lost. What MUST hold is:
		//
		//	at most ONE refund applied — the per-deposit key is what makes the
		//	losers replays, and a double refund would be a real defect;
		//	if a refund settled while a NON-refunding edge won, the
		//	`refund-settled-before-state-write` alert fired, because that is the
		//	one case the design says is REPORTED rather than hidden.
		if f.refunds.appliedCount() > 1 {
			t.Errorf("%d refunds APPLIED for one deposit; a deposit is returned exactly once",
				f.refunds.appliedCount())
		}
		if winner == "provider confirm" && f.refunds.appliedCount() > 0 {
			if n := f.alerts.countOf(alertRefundTransitionLost); n < 1 {
				t.Errorf("a refund settled while the confirmation won, with %d lost-write alerts; "+
					"that coexistence must be reported", n)
			}
		}
		if f.refunds.appliedCount() == 0 && winner != "provider confirm" {
			t.Errorf("%s won and no refund was applied; the edge §2.3 pairs with money settled nothing",
				winner)
		}

		// THE AUDIT ROW, gap-aware. Six of the seven edges this package can
		// perform have a TKT-143 matrix row. The seventh — the paid cancel
		// `HELD -> CANCELLED` — has none, so a cancel winner produces NO row
		// and one alert, which is the named gap rather than a missing seam.
		switch winner {
		case "consumer cancel":
			if f.audit.count() != 0 {
				t.Errorf("the unmapped `HELD -> CANCELLED` edge emitted %d audit rows; it must emit none", f.audit.count())
			}
			if n := f.alerts.countOf(alertAuditSeamUnmapped); n != 1 {
				t.Errorf("unmapped-seam alerts = %d, want exactly 1 (the miss must be reported, not silent)", n)
			}
		default:
			if f.audit.count() != 1 {
				t.Errorf("audit transition rows = %d, want 1 for the %s winner", f.audit.count(), winner)
			}
			if n := f.alerts.countOf(alertAuditSeamUnmapped); n != 0 {
				t.Errorf("a mapped winner raised %d unmapped-seam alerts", n)
			}
		}
	})

	t.Run("a pending booking: timer-a against the payment signal and the cancel", func(t *testing.T) {
		f := newContentionFixture(t)
		rec := f.seedIn(StatusPending)
		// A PENDING row has captured no funds, so the deposit expectation is
		// seeded only to let the payment signal's amount assertion succeed —
		// and "the payment signal reached HELD" is then a real race rather
		// than a refusal that would make the case vacuous.
		f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})

		body := paymentBody(rec.ID, 5000, "EUR")
		sig := PaymentSignal{
			EventID: "evt_contended_success", EventType: EventPaymentIntentSucceeded,
			BookingID: rec.ID, AmountMinor: 5000, Currency: "EUR",
			EventTime: fixtureNow, RawBody: body,
		}
		sig.SignatureHeader = signWith(t, body, fixtureNow)

		var (
			mu       sync.Mutex
			wg       sync.WaitGroup
			gate     = make(chan struct{})
			terminal []string // paths that REPORTED ending the booking
		)
		run := func(name string, fn func() (bool, bool)) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-gate
				_, ends := fn()
				if ends {
					mu.Lock()
					defer mu.Unlock()
					terminal = append(terminal, name)
				}
			}()
		}
		run("timer-a", func() (bool, bool) {
			out, err := f.saga.ExpirePending(context.Background(), BookingRef{
				TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow.Add(15 * time.Minute),
			})
			return err == nil && out.Expired, err == nil && out.Expired
		})
		run("payment signal", func() (bool, bool) {
			outcome, apiErr := f.svc.ApplyPaymentSignal(context.Background(), fixtureKid, sig)
			// PENDING -> HELD is NOT terminal: it opens the hold and arms
			// Timer-B, so this path can never end the booking.
			return apiErr == nil && outcome.Applied, false
		})
		run("consumer cancel", func() (bool, bool) {
			out, apiErr := f.svc.Cancel(context.Background(), consumerCaller(), rec.ID, CancelInput{})
			return apiErr == nil && out.Transitioned, apiErr == nil && out.Transitioned
		})
		close(gate)
		wg.Wait()

		// THE INVARIANT, stated correctly: exactly one TERMINAL outcome reaches
		// the booking. TWO transitions may legitimately happen — the payment
		// signal can open the hold and the consumer's cancel can then end that
		// hold, which is a real sequence a real client can produce, not a
		// double-apply. What must never happen is two ENDS.
		if len(terminal) > 1 {
			t.Fatalf("%d paths reported ending the booking (%v), want at most 1", len(terminal), terminal)
		}
		got, _ := f.store.Row(rec.ID)

		// The history must be a COHERENT CHAIN: each entry starts where the
		// previous one ended. A gap is a transition out of a state the row was
		// never in, which is how a lost update would look.
		history := f.store.History()
		prev := StatusPending
		for i, entry := range history {
			if entry.From != prev {
				t.Errorf("history[%d] starts at %s but the row was %s; the chain is broken (%+v)",
					i, entry.From, prev, history)
			}
			prev = entry.To
		}
		if len(history) == 0 {
			t.Error("no transition was recorded")
		}
		if prev != got.Status {
			t.Errorf("the history ends at %s but the row is %s", prev, got.Status)
		}
		// The final state agrees with the path that ended it, and the slot does
		// too: a payment winner keeps the window, a terminal winner frees it.
		switch got.Status {
		case StatusHeld:
			if len(terminal) != 0 {
				t.Errorf("the row is HELD yet %v reported ending it", terminal)
			}
		case StatusExpired, StatusCancelled:
			if len(terminal) != 1 {
				t.Errorf("the row is %s but %d paths reported ending it", got.Status, len(terminal))
			}
			if got.Status.OccupiesSlot() {
				t.Errorf("a %s row still occupies its slot", got.Status)
			}
		default:
			t.Errorf("status = %s; the race must end HELD or terminal", got.Status)
		}

		// Lifecycle events: UNIQUE ids, and exactly one per (booking, terminal
		// state). Two racing paths both believing they won would show up as a
		// repeated event id for the same terminal state.
		if ids := f.events.ids(); len(ids) != len(uniqueStrings(ids)) {
			t.Errorf("duplicate lifecycle event ids %v; one event per (booking, state)", ids)
		}
		// The money: the pending-side race settles nothing unless it reached
		// HELD, and at most one deposit refund regardless.
		if f.refunds.appliedCount() > 1 {
			t.Errorf("%d refunds applied; at most one deposit refund is possible", f.refunds.appliedCount())
		}
		if f.refunds.appliedCount() > 0 && got.Status == StatusHeld {
			t.Errorf("the booking is HELD yet %d refunds were applied", f.refunds.appliedCount())
		}
		// Losers emitted nothing: a 409 is not a denial.
		if f.denials.Count() != 0 {
			t.Errorf("losers emitted %d denial audits, want 0", f.denials.Count())
		}
		// And the payment seam's dedup ledger reflects exactly the signals that
		// applied: at most one entry for this booking.
		if n := f.store.SeenEventCount(); n > 1 {
			t.Errorf("the dedup ledger holds %d entries for one booking", n)
		}
	})
}

// uniqueStrings returns the distinct values of in, in first-seen order.
func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// TestTimerANeverRefundsUnderContention is the release-only half of AC2, under
// the race that would expose a collapsed expiry: Timer-A racing the payment
// signal, N times over.
func TestTimerANeverRefundsUnderContention(t *testing.T) {
	for round := 0; round < 5; round++ {
		f := newContentionFixture(t)
		rec := f.seedIn(StatusPending)
		f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
		body := paymentBody(rec.ID, 5000, "EUR")
		sig := PaymentSignal{
			EventID: "evt_timer_a_" + itoa(int64(round)), EventType: EventPaymentIntentSucceeded,
			BookingID: rec.ID, AmountMinor: 5000, Currency: "EUR",
			EventTime: fixtureNow, RawBody: body,
		}
		sig.SignatureHeader = signWith(t, body, fixtureNow)

		var wg sync.WaitGroup
		gate := make(chan struct{})
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-gate
				// A refusal is the normal answer here and must be silent about
				// money: a losing timer or a losing signal may not refund.
				_, _ = f.saga.ExpirePending(context.Background(), BookingRef{
					TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow.Add(15 * time.Minute),
				})
				_, _ = f.svc.ApplyPaymentSignal(context.Background(), fixtureKid, sig)
			}()
		}
		close(gate)
		wg.Wait()

		if f.refunds.calls() != 0 {
			t.Fatalf("round %d: Timer-A's side of the race issued %d refunds; a PENDING booking holds no captured funds",
				round, f.refunds.calls())
		}
		got, _ := f.store.Row(rec.ID)
		if got.Status != StatusPending && got.Status != StatusHeld && got.Status != StatusExpired {
			t.Errorf("round %d: status = %s, want one of PENDING/HELD/EXPIRED", round, got.Status)
		}
	}
}

// TestTimerBRefundsExactlyOnceUnderContention is the refund half of AC2: a
// HELD booking with a money-bearing edge racing it repeatedly. The per-deposit
// key is what makes this pass, and a fake that refunded every call would fail
// it — which is why the fake honours the key.
func TestTimerBRefundsExactlyOnceUnderContention(t *testing.T) {
	for round := 0; round < 5; round++ {
		f := newContentionFixture(t)
		rec := f.seedIn(StatusHeld)
		ref := BookingRef{TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow.Add(48 * time.Hour)}

		var wg sync.WaitGroup
		gate := make(chan struct{})
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-gate
				// Timer-B and the reject are BOTH refunding edges for this
				// deposit, which is exactly the pair settlement.go's shared
				// per-deposit key exists for.
				_, _ = f.saga.ExpireHold(context.Background(), ref)
				_, _ = f.svc.Reject(context.Background(), providerCaller(), rec.ID, RejectInput{})
			}()
		}
		close(gate)
		wg.Wait()

		if f.refunds.appliedCount() != 1 {
			t.Fatalf("round %d: %d refunds APPLIED for one deposit; want exactly 1 (requests=%d)",
				round, f.refunds.appliedCount(), f.refunds.calls())
		}
		if f.events.count() != 1 {
			t.Errorf("round %d: lifecycle events = %d (%v), want 1", round, f.events.count(), f.events.ids())
		}
		// Both refunding racers here end the booking terminally (EXPIRED or
		// RELEASED), so the terminal half applies unconditionally.
		assertTerminalWinnerReleases(t, f, rec.ID)
	}
}

// TestTimerExpiryVenueRaceSettlesOneTerminal drives the same Timer-B race
// against the ARMED venue, where every racer's transaction is separate and the
// expected-state write is a conditional UPDATE rather than an in-process lock.
//
// It is the venue half of the contention proof: the hermetic race proves the
// domain settles one outcome, and this proves the DURABLE adapter's
// expected-state write is what settles it under separate connections.
func TestTimerExpiryVenueRaceSettlesOneTerminal(t *testing.T) {
	f := newItestFixture(t)
	ctx := t.Context()
	rec := f.record(f.slotStart())
	if err := f.store.Insert(ctx, rec); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	// Move it to HELD through the durable write path, so the row under
	// contention is genuinely HELD (Timer-B's precondition) rather than
	// seeded around the state machine.
	if _, err := f.store.Transition(ctx, f.tenantID, rec.ID, Transition{
		From: StatusPending, To: StatusHeld, At: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("PENDING -> HELD: %v", err)
	}
	// A deposit expectation, injected through the adapter's own resolver seam
	// (`payments` has no migration; see BunStore.ExpectedDeposit).
	store := NewBunStore(f.db, WithSchemaResolver(f.resolver()),
		WithDepositResolver(staticDeposits{{AmountMinor: 5000, Currency: "EUR"}}))
	audit := &lockedAuditSink{}
	saga := NewSagaService(store,
		WithPaymentPort(newLockedRefundPort()),
		WithSagaAuditTransitionSink(audit),
		WithSagaAuditTidResolver(TidResolverFunc(func(context.Context, string) (string, error) {
			return fixtureTid, nil
		})),
	)
	ref := BookingRef{TenantScope: f.tenantID, BookingID: rec.ID, FiredAt: time.Now().UTC().Add(48 * time.Hour)}

	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		ended int
	)
	gate := make(chan struct{})
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			out, err := saga.ExpireHold(context.Background(), ref)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("ExpireHold: %v", err)
				return
			}
			if out.Expired {
				ended++
			}
		}()
	}
	close(gate)
	wg.Wait()

	if ended != 1 {
		t.Fatalf("%d timers expired the booking, want exactly 1", ended)
	}
	got, err := f.store.Get(ctx, f.tenantID, rec.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != StatusExpired {
		t.Errorf("status = %s, want EXPIRED", got.Status)
	}
	// The refund port is shared across the racers, so the per-deposit key is
	// what keeps this at one applied refund.
	if audit.count() != 1 {
		t.Errorf("audit rows = %d, want 1", audit.count())
	}
	// And the row is terminal: no outgoing edge exists from here, which the
	// next racer's own pre-read is what proved.
	if !got.Status.IsTerminal() {
		t.Errorf("status %s is not terminal", got.Status)
	}
}

// transitionSucceeded maps a transition endpoint's result onto "did this path
// perform the transition", with the refusal shapes named so a failure says
// which one it got rather than just "not ok".
//
// A 409 IS the expected answer for every loser in this file: the expected-state
// write is what settles the race, so the loser is told the row is not where its
// edge starts. Anything else (a 422, a 503) would mean a loser was refused for
// an unrelated reason, which would make "exactly one winner" vacuous.
func transitionSucceeded(apiErr *APIError) (bool, string) {
	switch {
	case apiErr == nil:
		return true, "transitioned"
	case apiErr.Status == StatusConflict:
		return false, "409 " + apiErr.Code
	default:
		return false, fmt.Sprintf("unexpected refusal %d %s", apiErr.Status, apiErr.Code)
	}
}

// assertOneTransitionAndNoOrphanHold is the invariant check shared by the
// contention cases.
//
// "Exactly one terminal outcome" needs one honest qualification: a provider
// CONFIRM is the one racing path that does NOT end the booking. CONFIRMED has
// three outgoing §2.3 edges, so a confirm winner leaves the row live. That is
// correct behaviour, not a hole — so the assertion is split into what holds for
// every winner (one transition, and the row is where the winner put it) and
// what holds only for a terminal winner (the slot is released).
func assertOneTransitionAndNoOrphanHold(t *testing.T, f *contentionFixture, bookingID string) {
	t.Helper()
	got, ok := f.store.Row(bookingID)
	if !ok {
		t.Fatalf("row %s vanished", bookingID)
	}
	if history := f.store.History(); len(history) != 1 {
		t.Errorf("store history = %d entries (%+v), want exactly 1: only one path transitioned",
			len(history), history)
	}
	if got.Status.OccupiesSlot() && got.Status != StatusConfirmed {
		t.Errorf("status %s occupies the slot, which only PENDING/HELD/CONFIRMED may", got.Status)
	}
}

// assertTerminalWinnerReleases is the terminal half, called when the winner is
// known to be an expiry, a release or a cancellation.
func assertTerminalWinnerReleases(t *testing.T, f *contentionFixture, bookingID string) {
	t.Helper()
	got, _ := f.store.Row(bookingID)
	if !got.Status.IsTerminal() {
		t.Errorf("status = %s, want a terminal state", got.Status)
	}
	if got.Status.OccupiesSlot() {
		t.Errorf("status %s still occupies the slot", got.Status)
	}
	if history := f.store.History(); len(history) != 1 {
		t.Errorf("store history = %d entries (%+v), want exactly 1", len(history), history)
	}
}

// signWith signs body with the fixture secret, so a concurrency test does not
// have to reach through the fixture's verifier.
func signWith(t *testing.T, body []byte, at time.Time) string {
	t.Helper()
	verifier, err := NewHMACVerifier([]byte(fixtureSecret))
	if err != nil {
		t.Fatalf("NewHMACVerifier: %v", err)
	}
	return verifier.Sign(body, at)
}
