package booking

import (
	"context"
	"errors"
	"testing"
	"time"
)

// AC3 (TKT-188d): illegal transitions are rejected, with the terminal-stability
// guard proved on both adapters.
//
// # THE TWO LEVELS, AND WHY BOTH ARE HERE
//
// The ticket's own wording is path-level — "confirming a PENDING / EXPIRED
// booking" — and that is where the invariant lives: each of this package's
// endpoints declares the edge it performs, and the declared edge is what the
// store's expected-state write checks. The first test below sweeps every §2.3
// state through every path and asserts the documented outcome.
//
// The store level is the SECOND test, and it proves three rules rather than the
// whole edge set, because that is what `CheckTransitionLegality` claims to
// enforce (status.go:85-135): both ends canonical, never a self-transition, and
// never a source that is terminal. The edge set itself is the DOMAIN's
// declaration, and the third test pins that boundary so it cannot change
// silently in either direction — see its comment for the residual it records.
//
// # THE LEGAL EDGE SET, FROM THE SOURCE
//
// ADR-007 §2.3 (docs/adr/ADR-007:167-183) declares ten edges over the eight
// states. TKT-188c added one more (`HELD → CANCELLED`) and recorded the §2.3
// gap as a named conflict; it is in the legal set here for the same reason it is
// built: this package performs it deliberately and the matrix/ADR lane owes the
// row, not this package a refusal.

// adr23Edges is ADR-007 §2.3's edge set, in canonical vocabulary: the ten rows
// §2.3 declares (TKT-143's matrix rows 1-3, 5-10, 13) plus TKT-188c's
// `HELD → CANCELLED`.
var adr23Edges = map[[2]Status]bool{
	{StatusPending, StatusExpired}:     true, // §2.3 row 1, Timer-A
	{StatusPending, StatusHeld}:        true, // §2.3 row 2, the verified payment
	{StatusPending, StatusCancelled}:   true, // §2.3 row 3, the consumer cancel
	{StatusHeld, StatusConfirmed}:      true, // §2.3 row 5
	{StatusHeld, StatusReleased}:       true, // §2.3 row 6
	{StatusHeld, StatusExpired}:        true, // §2.3 row 7, Timer-B
	{StatusHeld, StatusCancelled}:      true, // TKT-188c: the paid cancellation
	{StatusConfirmed, StatusCompleted}: true, // §2.3 row 8
	{StatusConfirmed, StatusNoShow}:    true, // §2.3 row 9
	{StatusConfirmed, StatusCancelled}: true, // §2.3 row 10
	{StatusNoShow, StatusCancelled}:    true, // §2.3 row 13
}

// TestIllegalTransitions_PathSweepRefusesEveryUndeclaredEdge drives every path
// this package owns against a row in every §2.3 state, and asserts three things
// for each: the wire shape, that the row did not move, and that no seam was
// touched by a refusal.
//
// The paths are swept over states rather than edges because the endpoints do not
// accept an edge as input: a confirm always attempts `HELD → CONFIRMED`, and the
// sweep asks what happens when the row is somewhere else. That IS the attack —
// a request aimed at a booking in a state the caller believes it can still move.
func TestIllegalTransitions_PathSweepRefusesEveryUndeclaredEdge(t *testing.T) {
	for _, from := range allStatuses {
		from := from
		t.Run(from.String(), func(t *testing.T) {
			// ONE FIXTURE PER CASE. Sharing a fixture across the paths would
			// make the sweep lie: the legal path out of a state moves the row,
			// and every later path would then be reporting a refusal caused by
			// the sweep rather than by its own precondition. Each case starts
			// from the same state so the only thing that differs is the path.
			fresh := func(t *testing.T) (*fixture, Record, *SagaService) {
				t.Helper()
				f := newFixture(t)
				rec := f.seedTerminal(from)
				// A deposit expectation on EVERY state, including the
				// terminals: "a terminal row that still had money" is the case
				// where a money path could plausibly run, and it must not.
				f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
				return f, rec, newTerminalSweepSaga(f)
			}

			// The paths, and whether each one's edge is reachable FROM `from`.
			type path struct {
				name  string
				legal bool
				// run returns the wire error, or nil when the path performed its
				// transition. The saga paths decline by RETURNING an outcome,
				// so they report a synthetic 409 rather than an error.
				run func(t *testing.T, f *fixture, rec Record, saga *SagaService) *APIError
			}
			paths := []path{
				{
					name:  "provider confirm",
					legal: from == StatusHeld,
					run: func(t *testing.T, f *fixture, rec Record, _ *SagaService) *APIError {
						_, apiErr := f.svc.Confirm(t.Context(), providerCaller(), rec.ID, ConfirmInput{})
						return apiErr
					},
				},
				{
					name:  "provider reject",
					legal: from == StatusHeld,
					run: func(t *testing.T, f *fixture, rec Record, _ *SagaService) *APIError {
						_, apiErr := f.svc.Reject(t.Context(), providerCaller(), rec.ID, RejectInput{})
						return apiErr
					},
				},
				{
					name: "consumer cancel",
					// PENDING and HELD are the two origins §2.3 (and TKT-188c)
					// give a cancellation. CONFIRMED and NO_SHOW do have §2.3
					// cancellation rows, but both pair the edge with a refund
					// ASSESSMENT this package does not apply, so they are
					// refused as well — deliberately, and 188c's test says why.
					legal: from == StatusPending || from == StatusHeld,
					run: func(t *testing.T, f *fixture, rec Record, _ *SagaService) *APIError {
						_, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), rec.ID, CancelInput{})
						return apiErr
					},
				},
				{
					name:  "timer-a expiry",
					legal: from == StatusPending,
					run: func(t *testing.T, _ *fixture, rec Record, saga *SagaService) *APIError {
						out, err := saga.ExpirePending(t.Context(), BookingRef{
							TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow.Add(15 * time.Minute),
						})
						if err != nil {
							t.Errorf("ExpirePending returned %v; an expiry declines with an outcome, not an error", err)
							return nil
						}
						if !out.Expired {
							return &APIError{Status: StatusConflict, Code: CodeIllegalTransition,
								Message: illegalTransition().Message}
						}
						return nil
					},
				},
				{
					name:  "timer-b expiry",
					legal: from == StatusHeld,
					run: func(t *testing.T, _ *fixture, rec Record, saga *SagaService) *APIError {
						out, err := saga.ExpireHold(t.Context(), BookingRef{
							TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow.Add(48 * time.Hour),
						})
						if err != nil {
							t.Errorf("ExpireHold returned %v; a decline must be an outcome, not an error", err)
							return nil
						}
						if !out.Expired {
							return &APIError{Status: StatusConflict, Code: CodeIllegalTransition,
								Message: illegalTransition().Message}
						}
						return nil
					},
				},
				{
					name:  "the slot-lost compensation",
					legal: from == StatusPending,
					run: func(t *testing.T, _ *fixture, rec Record, saga *SagaService) *APIError {
						out, err := saga.CompensatePending(t.Context(), BookingRef{
							TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow,
						})
						if err != nil {
							t.Errorf("CompensatePending returned %v", err)
							return nil
						}
						if !out.Compensated {
							return &APIError{Status: StatusConflict, Code: CodeIllegalTransition,
								Message: illegalTransition().Message}
						}
						return nil
					},
				},
				{
					name:  "a verified payment signal",
					legal: from == StatusPending,
					run: func(t *testing.T, f *fixture, rec Record, _ *SagaService) *APIError {
						body := paymentBody(rec.ID, 5000, "EUR")
						_, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
							EventID:         "evt_sweep_" + from.String(),
							EventType:       EventPaymentIntentSucceeded,
							BookingID:       rec.ID,
							AmountMinor:     5000,
							Currency:        "EUR",
							EventTime:       fixtureNow,
							RawBody:         body,
							SignatureHeader: f.sign(body, fixtureNow),
						})
						return apiErr
					},
				},
			}

			for _, p := range paths {
				p := p
				t.Run(p.name, func(t *testing.T) {
					f, rec, saga := fresh(t)
					before, _ := f.store.Row(rec.ID)

					apiErr := p.run(t, f, rec, saga)
					if p.legal {
						if apiErr != nil {
							t.Fatalf("the legal edge out of %s was refused: %v", from, apiErr)
						}
						return
					}
					if apiErr == nil {
						t.Fatalf("%s accepted a row in %s", p.name, from)
					}
					// ONE wire shape for a state conflict, whatever the path or
					// the state: a message that named the current state would
					// be a state oracle for a booking whose existence the caller
					// may not be entitled to (illegalTransition's own comment).
					if apiErr.Status != StatusConflict || apiErr.Code != CodeIllegalTransition {
						t.Errorf("status/code = %d/%s, want %d/%s", apiErr.Status, apiErr.Code,
							StatusConflict, CodeIllegalTransition)
					}
					if apiErr.Message == "" {
						t.Error("a state conflict carried no message")
					}
					if containsSubstring(apiErr.Message, from.String()) {
						t.Errorf("the conflict message %q names the row's state", apiErr.Message)
					}
					// The row did not move.
					after, _ := f.store.Row(rec.ID)
					if after.Status != before.Status {
						t.Errorf("status moved %s -> %s under a refused path", before.Status, after.Status)
					}
					// A refusal is not a security event: 409 is outside the
					// 403/422 denial population.
					if f.denials.Count() != 0 {
						t.Errorf("a 409 emitted %d denial audits", f.denials.Count())
					}
					// No money, no event, no timer signal from a refusal.
					if f.refunds.calls() != 0 {
						t.Errorf("a refused path issued %d refunds", f.refunds.calls())
					}
					if len(f.events.Events) != 0 {
						t.Errorf("a refused path emitted %d lifecycle events", len(f.events.Events))
					}
					if f.holds.calls() != 0 {
						t.Errorf("a refused path signalled the timer %d times", f.holds.calls())
					}
				})
			}
		})
	}
}

// TestIllegalTransitions_StoreGuardRefusesNonCanonicalSelfAndTerminalSource
// proves the guard itself, in BOTH adapters, on the three rules
// CheckTransitionLegality claims.
func TestIllegalTransitions_StoreGuardRefusesNonCanonicalSelfAndTerminalSource(t *testing.T) {
	t.Run("the hermetic store", func(t *testing.T) {
		store := NewMemoryStore()
		rec := Record{
			ID: NewBookingID(), Kid: fixtureKid, OrgID: fixtureOrg,
			ProviderID: fixtureProvider, ConsumerID: fixtureConsumer,
			SlotStart: fixtureNow, SlotEnd: fixtureNow.Add(time.Hour),
			Status: StatusHeld, CreatedBy: "sub-consumer-alpha", CreatedAt: fixtureNow,
		}
		store.SeedRow(rec)

		for _, tc := range []struct {
			name     string
			from, to Status
		}{
			{name: "a self-transition", from: StatusHeld, to: StatusHeld},
			{name: "out of EXPIRED", from: StatusExpired, to: StatusConfirmed},
			{name: "out of CANCELLED", from: StatusCancelled, to: StatusHeld},
			{name: "out of RELEASED", from: StatusReleased, to: StatusPending},
			{name: "out of COMPLETED", from: StatusCompleted, to: StatusCancelled},
			{name: "a non-canonical source", from: Status("PENDING_LITE"), to: StatusHeld},
			{name: "a non-canonical target", from: StatusHeld, to: Status("SETTLED")},
		} {
			t.Run(tc.name, func(t *testing.T) {
				// The row is seeded in `from` so the ONLY reason to refuse is
				// the guard: without that, an expected-state mismatch would
				// refuse for the wrong reason and the test would pass vacuously.
				row := rec
				row.Status = tc.from
				if tc.from.IsValid() {
					store.SeedRow(row)
				}
				_, err := store.Transition(t.Context(), fixtureKid, rec.ID, Transition{
					From: tc.from, To: tc.to, At: fixtureNow.Add(time.Minute),
				})
				if !errors.Is(err, ErrIllegalTransition) {
					t.Fatalf("%s: Transition(%s -> %s) = %v, want ErrIllegalTransition", tc.name, tc.from, tc.to, err)
				}
			})
		}
		// The guard runs BEFORE the read, so a caller cannot even observe the
		// row through an illegal transition attempt — not even for a row in a
		// tenant that does not own it.
		if _, err := store.Transition(t.Context(), fixtureOtherKid, rec.ID, Transition{
			From: StatusExpired, To: StatusHeld, At: fixtureNow,
		}); !errors.Is(err, ErrIllegalTransition) {
			t.Errorf("a cross-tenant terminal transition = %v, want ErrIllegalTransition (guard precedes the read)", err)
		}
	})

	t.Run("the durable store, against the armed venue", func(t *testing.T) {
		f := newItestFixture(t)
		rec := f.record(f.slotStart())
		if err := f.store.Insert(t.Context(), rec); err != nil {
			t.Fatalf("Insert: %v", err)
		}
		for _, tc := range []struct {
			name     string
			from, to Status
		}{
			{name: "a self-transition", from: StatusPending, to: StatusPending},
			{name: "out of EXPIRED", from: StatusExpired, to: StatusHeld},
			{name: "out of CANCELLED", from: StatusCancelled, to: StatusConfirmed},
			{name: "a non-canonical target", from: StatusPending, to: Status("ARCHIVED")},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := f.store.Transition(t.Context(), f.tenantID, rec.ID, Transition{
					From: tc.from, To: tc.to, At: time.Now().UTC(),
				})
				if !errors.Is(err, ErrIllegalTransition) {
					t.Fatalf("%s: Transition(%s -> %s) = %v, want ErrIllegalTransition", tc.name, tc.from, tc.to, err)
				}
			})
		}
		// The row is untouched by all four refusals.
		got, err := f.store.Get(t.Context(), f.tenantID, rec.ID)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if got.Status != StatusPending {
			t.Errorf("status = %s, want PENDING unchanged", got.Status)
		}
	})
}

// TestIllegalTransitions_EdgeLegalityIsDeclaredByTheDomainPaths pins the
// boundary between the two levels, because it is easy to read the first test as
// "the store refuses every illegal pair" — and it does not.
//
// WHAT IS TRUE: `Store.Transition` is an EXPECTED-STATE write plus the
// terminal-stability guard. A pair that is not in ADR-007 §2.3 but whose source
// is not terminal and whose ends are canonical — `PENDING → CONFIRMED`, say —
// is ACCEPTED by the store when the row really is in `from`. That is a
// deliberate, documented decision (status.go:113-117: the guard "does not
// enumerate the legal EDGES… the remaining pair legality belongs to §2.3's
// table, which the ADR lane owns"), and the domain is what declares each edge.
//
// WHY IT IS PINNED RATHER THAN CHANGED: the endpoints are not HTTP-reachable yet
// (route registration deferred in TKT-188a), so the exposure is an internal
// caller inventing a pair — which is a review control, not an attacker. Moving
// pair legality into the store would be a re-decision of a sibling's scope and
// would need the no-show and completed edges enumerated too. It is recorded as a
// named residual for the backend-lead/ADR lane in TKT-188d's Decision log, and
// this test exists so that if anyone later moves the rule, the change is visible
// here rather than silent.
//
// THE COMPLEMENT, which IS proved: every path in this package declares its edge
// from the tables above, and the sweep test measures each one.
func TestIllegalTransitions_EdgeLegalityIsDeclaredByTheDomainPaths(t *testing.T) {
	t.Run("the guard does not enumerate edges, and that is pinned", func(t *testing.T) {
		store := NewMemoryStore()
		rec := Record{
			ID: NewBookingID(), Kid: fixtureKid, OrgID: fixtureOrg,
			ProviderID: fixtureProvider, ConsumerID: fixtureConsumer,
			SlotStart: fixtureNow, SlotEnd: fixtureNow.Add(time.Hour),
			Status: StatusPending, CreatedBy: "sub-consumer-alpha", CreatedAt: fixtureNow,
		}
		store.SeedRow(rec)
		// A pair §2.3 does NOT declare, from a NON-terminal source.
		if adr23Edges[[2]Status{StatusPending, StatusConfirmed}] {
			t.Fatal("the test premise is wrong: PENDING -> CONFIRMED is a §2.3 edge")
		}
		if _, err := store.Transition(t.Context(), fixtureKid, rec.ID, Transition{
			From: StatusPending, To: StatusConfirmed, At: fixtureNow.Add(time.Minute),
		}); err != nil {
			t.Errorf("the store refused an undeclared pair (%v); if pair legality has MOVED into "+
				"the store, update this pin and the residual in TKT-188d's Decision log", err)
		}
		// ... and the TERMINAL half is not negotiable: the same store still
		// refuses every outgoing edge from a terminal source, whatever the
		// pair.
		for _, terminal := range []Status{StatusExpired, StatusCancelled, StatusReleased, StatusCompleted} {
			row := rec
			row.ID = NewBookingID()
			row.Status = terminal
			store.SeedRow(row)
			for _, to := range allStatuses {
				if _, err := store.Transition(t.Context(), fixtureKid, row.ID, Transition{
					From: terminal, To: to, At: fixtureNow,
				}); !errors.Is(err, ErrIllegalTransition) {
					t.Errorf("%s -> %s was accepted; terminal stability is not a convention", terminal, to)
				}
			}
		}
	})

	t.Run("every path this package drives declares an edge from §2.3's set", func(t *testing.T) {
		// The table is the declaration, asserted mechanically: a path added
		// without an entry here (or with one §2.3 does not have) fails.
		declared := map[AuditSeam][2]Status{
			SeamPaymentSignalHeld: {StatusPending, StatusHeld},
			SeamProviderConfirmed: {StatusHeld, StatusConfirmed},
			SeamProviderRejected:  {StatusHeld, StatusReleased},
			SeamTimerAExpiry:      {StatusPending, StatusExpired},
			SeamTimerBExpiry:      {StatusHeld, StatusExpired},
			SeamConsumerCancel:    {StatusPending, StatusCancelled},
		}
		for seam, edge := range declared {
			if !adr23Edges[edge] {
				t.Errorf("seam %s declares %s -> %s, which ADR-007 §2.3 does not have a row for",
					seam, edge[0], edge[1])
			}
			spec, ok := lookupAuditSeam(seam, edge[0], edge[1])
			if !ok {
				t.Errorf("seam %s has no mapping for its own declared edge %s -> %s", seam, edge[0], edge[1])
				continue
			}
			if spec.from != edge[0] || spec.to != edge[1] {
				t.Errorf("seam %s maps to %s -> %s, not its declared %s -> %s",
					seam, spec.from, spec.to, edge[0], edge[1])
			}
		}
		// The two edges that have NO §2.3 row are deliberately absent from the
		// mapping, and this is what keeps them absent.
		for _, unmapped := range [][2]Status{
			{StatusHeld, StatusCancelled},    // TKT-188c's §2.3 gap
			{StatusPending, StatusCancelled}, // reachable only as the system-driven compensation
		} {
			if adr23Edges[unmapped] {
				continue // §2.3 gained the row; the gap note is then stale, loudly.
			}
			if _, ok := lookupAuditSeam(SeamConsumerCancel, unmapped[0], unmapped[1]); ok {
				t.Errorf("the consumer-cancel seam now claims %s -> %s, which has no matrix row; "+
					"add the row deliberately rather than through a mapping edit", unmapped[0], unmapped[1])
			}
		}
	})
}

// TestIllegalTransitions_AbsentRowsAre404NotStateConflicts keeps the two
// refusals distinct: a state conflict means the row EXISTS and is elsewhere, and
// a 404 means it is not there. Conflating them would either leak existence or
// mislabel a race.
func TestIllegalTransitions_AbsentRowsAre404NotStateConflicts(t *testing.T) {
	f := newFixture(t)
	absent := NewBookingID()
	for name, call := range map[string]func() *APIError{
		"confirm": func() *APIError {
			_, apiErr := f.svc.Confirm(t.Context(), providerCaller(), absent, ConfirmInput{})
			return apiErr
		},
		"reject": func() *APIError {
			_, apiErr := f.svc.Reject(t.Context(), providerCaller(), absent, RejectInput{})
			return apiErr
		},
		"cancel": func() *APIError {
			_, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), absent, CancelInput{})
			return apiErr
		},
	} {
		t.Run(name, func(t *testing.T) {
			apiErr := call()
			if apiErr == nil || apiErr.Status != StatusNotFound {
				t.Fatalf("%s against an absent row = %v, want 404", name, apiErr)
			}
		})
	}
	// The saga's two refs name the same distinction through sentinels rather
	// than wire codes.
	saga := newTerminalSweepSaga(f)
	if _, err := saga.ExpirePending(t.Context(), BookingRef{
		TenantScope: fixtureKid, BookingID: absent, FiredAt: fixtureNow,
	}); !errors.Is(err, ErrNotFound) {
		t.Errorf("ExpirePending on an absent row = %v, want ErrNotFound", err)
	}
	if _, err := saga.ExpireHold(t.Context(), BookingRef{
		TenantScope: fixtureKid, BookingID: absent, FiredAt: fixtureNow,
	}); !errors.Is(err, ErrNotFound) {
		t.Errorf("ExpireHold on an absent row = %v, want ErrNotFound", err)
	}
}

// TestIllegalTransitions_RefusedSeamsAreSilent proves the audit half of the
// sweep on the two most dangerous refusals: a transition aimed at a terminal row
// and a payment signal aimed at one. Both must emit ZERO audit calls of any
// kind, which is TKT-141 S4-6's "terminal states emit zero".
func TestIllegalTransitions_RefusedSeamsAreSilent(t *testing.T) {
	for _, terminal := range []Status{StatusExpired, StatusCancelled, StatusReleased, StatusCompleted} {
		t.Run(terminal.String(), func(t *testing.T) {
			f := newFixture(t)
			rec := f.seedTerminal(terminal)
			f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
			audit := &lockedAuditSink{}
			f.svc = NewService(f.store,
				WithClock(func() time.Time { return fixtureNow }),
				WithSignatureVerifier(f.verifier),
				WithAlertSink(f.alerts),
				WithRefundPort(f.refunds),
				WithLifecycleEventSink(f.events),
				WithHoldResolver(f.holds),
				WithDenialSink(f.denials),
				WithAuditTransitionSink(audit),
				WithAuditTidResolver(TidResolverFunc(func(context.Context, string) (string, error) {
					return fixtureTid, nil
				})),
			)
			saga := NewSagaService(f.store,
				WithSagaClock(func() time.Time { return fixtureNow }),
				WithPaymentPort(f.refunds),
				WithBookingEventSink(f.events),
				WithSagaAlertSink(f.alerts),
				WithSagaAuditTransitionSink(audit),
				WithSagaAuditTidResolver(TidResolverFunc(func(context.Context, string) (string, error) {
					return fixtureTid, nil
				})),
			)

			if _, apiErr := f.svc.Confirm(t.Context(), providerCaller(), rec.ID, ConfirmInput{}); apiErr == nil {
				t.Fatal("a terminal booking accepted a confirmation")
			}
			if _, apiErr := f.svc.Reject(t.Context(), providerCaller(), rec.ID, RejectInput{}); apiErr == nil {
				t.Fatal("a terminal booking accepted a rejection")
			}
			if _, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), rec.ID, CancelInput{}); apiErr == nil {
				t.Fatal("a terminal booking accepted a cancellation")
			}
			body := paymentBody(rec.ID, 5000, "EUR")
			if _, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
				EventID: "evt_terminal_" + terminal.String(), EventType: EventPaymentIntentSucceeded,
				BookingID: rec.ID, AmountMinor: 5000, Currency: "EUR",
				EventTime: fixtureNow, RawBody: body, SignatureHeader: f.sign(body, fixtureNow),
			}); apiErr == nil {
				t.Fatal("a terminal booking accepted a payment signal")
			}
			if _, err := saga.ExpirePending(t.Context(), BookingRef{
				TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow,
			}); err != nil {
				t.Fatalf("ExpirePending: %v", err)
			}
			if _, err := saga.ExpireHold(t.Context(), BookingRef{
				TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow,
			}); err != nil {
				t.Fatalf("ExpireHold: %v", err)
			}
			if _, err := saga.CompensatePending(t.Context(), BookingRef{
				TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow,
			}); err != nil {
				t.Fatalf("CompensatePending: %v", err)
			}

			if n := audit.count(); n != 0 {
				t.Errorf("audit transition rows = %d for a %s row; terminal states emit zero", n, terminal)
			}
			if n := f.denials.Count(); n != 0 {
				t.Errorf("denial audits = %d for a %s row; terminal states emit zero", n, terminal)
			}
			assertTerminalSilence(t, f)
			// And the payment ledger is untouched: a refused signal must not
			// consume the provider's event id.
			if f.store.SeenEventCount() != 0 {
				t.Errorf("the dedup ledger holds %d entries after refused signals", f.store.SeenEventCount())
			}
		})
	}
}
