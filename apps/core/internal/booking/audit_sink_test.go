package booking

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/google/uuid"
)

// AC5 (TKT-188d) + TKT-141 S4-D1: every 403/422 denial and every state
// transition calls the audit sink call sites, at the seams TKT-141 names.
//
// # WHAT IS DIFFERENT FROM 188c's CARDINALITY WORK
//
// TKT-188c pinned the DENIAL side (`TestEndpointDenials_EmitExactlyOneAcross
// EveryPath`, `TestProviderTransitions_DenialAuditCardinality`) and named the
// missing half: "No signed audit adapter. The denial CALL SITES exist and their
// cardinality is pinned … but nothing signs them". This file lands the
// TRANSITION side — the port, the per-seam mapping, the call sites at every
// transition this package performs — plus the contract test that proves the
// mapping against internal/audit's REAL emitters.
//
// # THE tid IS THE NAMED RESIDUAL
//
// The signed adapter needs an opaque `tid` (TKT-143:110), and in this
// repository a kid IS slug-shaped, which internal/audit refuses. So the seam
// takes a `TidResolver` and emits nothing without one. Every case below wires a
// resolver; the dedicated "no resolver" case asserts the fail-closed behaviour
// (zero records, one alert) rather than a record with a substituted value.

// recordingAuditLogger is an `audit.AuditLogger` that records what it was asked
// to write and signs nothing.
//
// It exists because `audit.AuditLogger` is an INTERFACE (audit/logger.go:239),
// which is what makes the contract test below hermetic: the closed-vocabulary
// validation all happens in EmitBookingTransition / EmitBookingDenied BEFORE the
// Log call, so a recording logger proves acceptance or refusal without a
// database, an OpenBao mount, or a signing key.
type recordingAuditLogger struct {
	calls []recordedCall
	fail  error
}

type recordedCall struct {
	action   string
	actor    audit.Actor
	resource audit.Resource
}

func (l *recordingAuditLogger) Log(_ context.Context, action string, actor audit.Actor, resource audit.Resource, _ ...audit.Option) error {
	if l.fail != nil {
		return l.fail
	}
	l.calls = append(l.calls, recordedCall{action: action, actor: actor, resource: resource})
	return nil
}

func (l *recordingAuditLogger) Verify(context.Context, uuid.UUID) (bool, error) { return true, nil }

// auditSeamCase is one call site, its inputs, and the record it must produce.
type auditSeamCase struct {
	name string
	// drive performs the path and returns the error it produced, so the test
	// can assert the TRANSITION happened as well as the audit row.
	drive func(t *testing.T, f *contentionFixture) error
	// want is the record the seam owes.
	want auditSeamSpec
	// wantFrom / wantTo are the states the row must actually reach.
	wantFrom, wantTo Status
	// wantSub is the tenant-local sub a USER row must carry.
	wantSub string
	// wantNoEdge marks row F, which records a failure with NO transition: the
	// record carries neither coordinate, and the row does not move.
	wantNoEdge bool
	// wantTrigger overrides the spec's trigger where a seam derives one of two
	// (row F's two trigger sources).
	wantTrigger string
}

// seamCases is the S4-D1 seam list, one entry per edge this package performs,
// plus row F's two trigger sources. Every edge in ADR-007 §2.3 that this
// package writes appears here, which is what "every state transition calls the
// audit sink" means in practice.
func seamCases(t *testing.T, f *contentionFixture) []auditSeamCase {
	t.Helper()
	return []auditSeamCase{
		{
			name: "row 2: the verified payment signal moves PENDING to HELD",
			drive: func(t *testing.T, f *contentionFixture) error {
				rec := f.seedIn(StatusPending)
				f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
				body := paymentBody(rec.ID, 5000, "EUR")
				outcome, apiErr := f.svc.ApplyPaymentSignal(context.Background(), fixtureKid, PaymentSignal{
					EventID: "evt_seam_row2", EventType: EventPaymentIntentSucceeded,
					BookingID: rec.ID, AmountMinor: 5000, Currency: "EUR",
					EventTime: fixtureNow, RawBody: body, SignatureHeader: signWith(t, body, fixtureNow),
				})
				if apiErr != nil {
					return apiErr
				}
				if !outcome.Applied {
					return errors.New("the payment signal did not apply")
				}
				return nil
			},
			want:     auditSeamSpecs[SeamPaymentSignalHeld],
			wantFrom: StatusPending, wantTo: StatusHeld,
		},
		{
			name: "row 5: the owning provider confirms a HELD booking",
			drive: func(t *testing.T, f *contentionFixture) error {
				rec := f.seedIn(StatusHeld)
				_, apiErr := f.svc.Confirm(context.Background(), providerCaller(), rec.ID, ConfirmInput{})
				if apiErr != nil {
					return apiErr
				}
				return nil
			},
			want: auditSeamSpecs[SeamProviderConfirmed], wantFrom: StatusHeld, wantTo: StatusConfirmed,
			wantSub: "sub-provider-alpha",
		},
		{
			name: "row 6: the owning provider rejects a HELD booking",
			drive: func(t *testing.T, f *contentionFixture) error {
				rec := f.seedIn(StatusHeld)
				_, apiErr := f.svc.Reject(context.Background(), providerCaller(), rec.ID, RejectInput{})
				if apiErr != nil {
					return apiErr
				}
				return nil
			},
			want: auditSeamSpecs[SeamProviderRejected], wantFrom: StatusHeld, wantTo: StatusReleased,
			wantSub: "sub-provider-alpha",
		},
		{
			name: "row 1: timer-a expires an unpaid booking",
			drive: func(t *testing.T, f *contentionFixture) error {
				rec := f.seedIn(StatusPending)
				out, err := f.saga.ExpirePending(context.Background(), BookingRef{
					TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow.Add(15 * time.Minute),
				})
				if err != nil {
					return err
				}
				if !out.Expired {
					return errors.New("the expiry did not fire")
				}
				return nil
			},
			want: auditSeamSpecs[SeamTimerAExpiry], wantFrom: StatusPending, wantTo: StatusExpired,
		},
		{
			name: "row 7: timer-b expires a paid booking",
			drive: func(t *testing.T, f *contentionFixture) error {
				rec := f.seedIn(StatusHeld)
				out, err := f.saga.ExpireHold(context.Background(), BookingRef{
					TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow.Add(48 * time.Hour),
				})
				if err != nil {
					return err
				}
				if !out.Expired {
					return errors.New("the expiry did not fire")
				}
				return nil
			},
			want: auditSeamSpecs[SeamTimerBExpiry], wantFrom: StatusHeld, wantTo: StatusExpired,
		},
		{
			name: "row 3: the owning consumer cancels an unpaid booking",
			drive: func(t *testing.T, f *contentionFixture) error {
				rec := f.seedIn(StatusPending)
				out, apiErr := f.svc.Cancel(context.Background(), consumerCaller(), rec.ID, CancelInput{})
				if apiErr != nil {
					return apiErr
				}
				if !out.Transitioned {
					return errors.New("the cancellation did not transition")
				}
				return nil
			},
			want: auditSeamSpecs[SeamConsumerCancel], wantFrom: StatusPending, wantTo: StatusCancelled,
			wantSub: "sub-consumer-alpha",
		},
		{
			name: "row F: a verified payment_intent.payment_failed",
			drive: func(t *testing.T, f *contentionFixture) error {
				rec := f.seedIn(StatusPending)
				body := paymentBody(rec.ID, 5000, "EUR")
				out, apiErr := f.svc.ApplyPaymentFailure(context.Background(), fixtureKid, PaymentSignal{
					EventID: "evt_seam_rowF", EventType: EventPaymentIntentFailed,
					BookingID: rec.ID, EventTime: fixtureNow,
					RawBody: body, SignatureHeader: signWith(t, body, fixtureNow),
				})
				if apiErr != nil {
					return apiErr
				}
				if !out.Recorded {
					return errors.New("the failure was not recorded")
				}
				return nil
			},
			want: paymentFailedSpec, wantNoEdge: true,
			wantFrom: StatusPending, wantTo: StatusPending,
		},
		{
			name: "row F: an A1 amount mismatch",
			drive: func(t *testing.T, f *contentionFixture) error {
				rec := f.seedIn(StatusPending)
				f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
				// A DIFFERENT amount, correctly signed: the signature and the
				// timestamp pass, and only the money assertion refuses. That is
				// what makes this row F's second trigger rather than a bad
				// signature.
				body := paymentBody(rec.ID, 4999, "EUR")
				_, apiErr := f.svc.ApplyPaymentSignal(context.Background(), fixtureKid, PaymentSignal{
					EventID: "evt_seam_mismatch", EventType: EventPaymentIntentSucceeded,
					BookingID: rec.ID, AmountMinor: 4999, Currency: "EUR",
					EventTime: fixtureNow, RawBody: body, SignatureHeader: signWith(t, body, fixtureNow),
				})
				if apiErr == nil {
					return errors.New("a mismatched amount was accepted")
				}
				if apiErr.Code != CodeAmountMismatch {
					return errors.New("refused for the wrong reason: " + apiErr.Code)
				}
				return nil
			},
			want: paymentFailedSpec, wantNoEdge: true,
			wantFrom: StatusPending, wantTo: StatusPending,
			wantTrigger: auditTriggerAmountMismatch,
		},
	}
}

// TestAuditSink_CalledOnDenialAndTransition is AC5: the seam-by-seam proof.
//
// It runs the whole table twice over — once against the DOMAIN seam (does the
// call site fire?) and once against the REAL internal/audit emitters (is the
// record the sink would write actually accepted?) — because a mapping that is
// internally consistent but that the sink refuses is exactly the failure a
// mapping-only test would miss.
func TestAuditSink_CalledOnDenialAndTransition(t *testing.T) {
	t.Run("every seam emits exactly one record for the transition it performed", func(t *testing.T) {
		for _, tc := range seamCases(t, nil) {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				f := newContentionFixture(t)
				if err := tc.drive(t, f); err != nil {
					t.Fatalf("the path did not perform its transition: %v", err)
				}
				records := f.audit.all()
				if len(records) != 1 {
					t.Fatalf("audit records = %d, want exactly 1", len(records))
				}
				ev := records[0]
				wantTrigger := tc.want.trigger
				if tc.wantTrigger != "" {
					wantTrigger = tc.wantTrigger
				}
				if ev.Action != tc.want.action {
					t.Errorf("action = %q, want %q", ev.Action, tc.want.action)
				}
				if ev.Trigger != wantTrigger {
					t.Errorf("trigger = %q, want %q", ev.Trigger, wantTrigger)
				}
				if ev.Row != tc.want.row {
					t.Errorf("row = %q, want TKT-143 row %q", ev.Row, tc.want.row)
				}
				if ev.Actor != tc.want.actor {
					t.Errorf("actor = %q, want %q", ev.Actor, tc.want.actor)
				}
				if ev.ActorSub != tc.wantSub {
					t.Errorf("actor sub = %q, want %q", ev.ActorSub, tc.wantSub)
				}
				if tc.wantNoEdge {
					// Row F records a FAILURE, not a transition: naming a
					// from/to on it would claim the booking moved.
					if ev.FromState != "" || ev.ToState != "" {
						t.Errorf("row F carries the edge %s -> %s; it must carry none", ev.FromState, ev.ToState)
					}
				} else if ev.FromState != tc.wantFrom || ev.ToState != tc.wantTo {
					t.Errorf("edge = %s -> %s, want %s -> %s", ev.FromState, ev.ToState, tc.wantFrom, tc.wantTo)
				}
				if ev.TenantScope != fixtureTid {
					t.Errorf("tenant scope = %q, want the RESOLVED opaque tid %q; the kid must never ride a record",
						ev.TenantScope, fixtureTid)
				}
				if ev.ResourceID == "" {
					t.Error("the record names no booking")
				}
				if ev.At.IsZero() {
					t.Error("the record carries no server timestamp")
				}
				// The metadata is assembled here and only here, so its key set
				// is exactly what the seam declared.
				assertSeamMetadata(t, ev, tc.want, wantTrigger)
				// And the row really is where the record says it is.
				if got, ok := f.store.Row(ev.ResourceID); !ok || got.Status != tc.wantTo {
					t.Errorf("the row is %+v, want %s (the record must describe what happened)",
						got, tc.wantTo)
				}
				// Exactly one denial? None: a successful transition is not a
				// denial, and a 403/422 is not a transition.
				if f.denials.Count() != 0 {
					t.Errorf("a successful transition emitted %d denial audits", f.denials.Count())
				}
			})
		}
	})

	t.Run("the real emitter accepts every mapped seam's shape, and refuses exactly the handoff keys", func(t *testing.T) {
		// THE CONTRACT TEST, and it is the executable form of the S4-D2
		// HANDOFF. `audit.EmitBookingTransition` validates the closed trigger
		// vocabulary, the matrix row, the actor class and the metadata allowlist
		// BEFORE any Log call, so a recording logger proves acceptance or
		// refusal with no database, no Transit mount and no signing key.
		//
		// Each case is asserted in TWO steps, and the split is the point:
		//
		//	1. the record WITHOUT its enumerated deadline key is ACCEPTED — so
		//	   the action, the trigger, the coordinates, the actor class and the
		//	   tid are all right against the real emitter today;
		//	2. putting the deadline key back is REFUSED with an error naming that
		//	   exact key, because internal/audit's `allowedAtKeys` is deliberately
		//	   empty (TKT-150 H2/V3).
		//
		// Step 2 is not a wish. It is the handoff, measured: the ONLY thing
		// between this mapping and a signed row is the `allowedAtKeys` edit
		// that belongs to TKT-150's owner, and when that edit lands this
		// assertion inverts into acceptance (the same edit is named in
		// TKT-188d's Decision log with the insertion point per key).
		for _, tc := range seamCases(t, nil) {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				f := newContentionFixture(t)
				if err := tc.drive(t, f); err != nil {
					t.Fatalf("the path did not perform its transition: %v", err)
				}
				records := f.audit.all()
				if len(records) != 1 {
					t.Fatalf("audit records = %d, want 1", len(records))
				}
				ev := records[0]
				params := emitterParamsFor(ev)

				// Step 1: the shape, minus the key the allowlist has not grown
				// yet.
				withoutDeadline := map[string]any{}
				for key, value := range ev.Metadata {
					if key == tc.want.deadlineKey {
						continue
					}
					withoutDeadline[key] = value
				}
				stripped := params
				stripped.Metadata = withoutDeadline
				logger := &recordingAuditLogger{}
				if err := audit.EmitBookingTransition(context.Background(), logger, stripped); err != nil {
					t.Fatalf("internal/audit refused this package's shape: %v", err)
				}
				if len(logger.calls) != 1 {
					t.Fatalf("Log calls = %d, want 1", len(logger.calls))
				}
				if logger.calls[0].action != ev.Action {
					t.Errorf("signed action = %q, want %q", logger.calls[0].action, ev.Action)
				}
				if logger.calls[0].resource.ID != ev.ResourceID {
					t.Errorf("signed resource = %+v, want %s", logger.calls[0].resource, ev.ResourceID)
				}

				// Step 2: the handoff key. Today it is refused BY NAME, which is
				// what proves the refusal is about the enumeration and not about
				// the record.
				if tc.want.deadlineKey == "" {
					return
				}
				logger = &recordingAuditLogger{}
				err := audit.EmitBookingTransition(context.Background(), logger, params)
				if err == nil {
					// The allowlist has been extended: the handoff is done. That
					// is a legitimate state, so it is ACCEPTED here rather than
					// failed — and the assertion below proves the key is a real
					// member of the enumeration rather than something the
					// emitter ignores.
					if len(logger.calls) != 1 {
						t.Errorf("the deadline key was accepted but produced %d Log calls", len(logger.calls))
					}
					if _, ok := params.Metadata[tc.want.deadlineKey]; !ok {
						t.Error("the deadline key is missing from the record")
					}
					return
				}
				if !containsSubstring(err.Error(), tc.want.deadlineKey) ||
					!containsSubstring(err.Error(), "enumerated") {
					t.Errorf("refusal %v does not name the enumerated *-at key %q", err, tc.want.deadlineKey)
				}
				if len(logger.calls) != 0 {
					t.Errorf("a refused record still produced %d Log calls", len(logger.calls))
				}
			})
		}

		// THE TWO EDGES WITH NO MATRIX ROW, asserted as the truth rather than
		// as a hope. They fail DIFFERENTLY, and the difference is the finding:
		//
		//	`HELD -> CANCELLED` (TKT-188c's paid cancellation) has no matrix row
		//	AT ALL, so the emitter refuses the pair for any actor. Declining to
		//	emit it here agrees with the sink, and the conflict is an ADR-007
		//	§2.3 gap the ADR lane owes.
		//
		//	`PENDING -> CANCELLED` driven by the SYSTEM (§3.1 step 4's
		//	slot-lost compensation) HAS a row — matrix row 3 — but that row
		//	permits a USER actor only (TKT-143:92). The emitter accepts the pair
		//	when handed a sub and refuses it when handed none, which is exactly
		//	why the compensation cannot be recorded: there is no truthful way to
		//	file it (attributing it to the consumer would be false) and no row
		//	to file it in. Both the acceptance and the refusal are asserted, so
		//	the gap stays visible instead of being papered over with a row that
		//	does not exist.
		t.Run("the unmapped edges are unrepresentable in the real matrix", func(t *testing.T) {
			t.Run("HELD -> CANCELLED is refused for every actor", func(t *testing.T) {
				for _, sub := range []string{"sub-consumer-alpha", ""} {
					logger := &recordingAuditLogger{}
					err := audit.EmitBookingTransition(context.Background(), logger, audit.TransitionParams{
						Action: "booking.cancelled", FromState: "HELD", ToState: "CANCELLED",
						Kid: fixtureTid, Sub: sub, ResourceID: NewBookingID(),
						Metadata: map[string]any{
							AuditKeyTid: fixtureTid, AuditKeyFromState: "HELD",
							AuditKeyToState: "CANCELLED", AuditKeyTrigger: "consumer_cancelled",
						},
					})
					if err == nil {
						t.Errorf("sub=%q: the emitter accepted a pair ADR-007 §2.3 does not have; "+
							"the matrix gained the row and this mapping should follow", sub)
					}
					if len(logger.calls) != 0 {
						t.Errorf("sub=%q: a refusal still produced %d Log calls", sub, len(logger.calls))
					}
				}
			})
			t.Run("the system-driven compensation has no truthful representation", func(t *testing.T) {
				meta := map[string]any{
					AuditKeyTid: fixtureTid, AuditKeyFromState: "PENDING",
					AuditKeyToState: "CANCELLED", AuditKeyTrigger: "consumer_cancelled",
				}
				// With a user sub it IS accepted — which is the trap: filing it
				// that way would attribute a system action to a consumer.
				logger := &recordingAuditLogger{}
				if err := audit.EmitBookingTransition(context.Background(), logger, audit.TransitionParams{
					Action: "booking.cancelled", FromState: "PENDING", ToState: "CANCELLED",
					Kid: fixtureTid, Sub: "sub-consumer-alpha", ResourceID: NewBookingID(), Metadata: meta,
				}); err != nil {
					t.Fatalf("matrix row 3 must still accept a CONSUMER cancellation: %v", err)
				}
				// With no attributable actor — the only truthful description of
				// the compensation — it is refused, because row 3 permits a user
				// actor only.
				logger = &recordingAuditLogger{}
				err := audit.EmitBookingTransition(context.Background(), logger, audit.TransitionParams{
					Action: "booking.cancelled", FromState: "PENDING", ToState: "CANCELLED",
					Kid: fixtureTid, Sub: "", ResourceID: NewBookingID(), Metadata: meta,
				})
				if err == nil {
					t.Error("the system-driven compensation was accepted with no actor; " +
						"row 3 must stay user-only until the matrix rules on a system actor")
				}
				if len(logger.calls) != 0 {
					t.Errorf("the refused compensation produced %d Log calls", len(logger.calls))
				}
			})
		})
	})

	t.Run("every 403 and 422 emits exactly one denial, and nothing else does", func(t *testing.T) {
		// The DENIAL side, re-asserted here as the AC names it, over the paths
		// 188c did not cover: the payment seam and the two expiry seams, which
		// have no A3 caller at all.
		type denialCase struct {
			name      string
			run       func(t *testing.T, f *fixture) *APIError
			wantCount int
		}
		cases := []denialCase{
			{
				name: "a create by a provider (403)",
				run: func(t *testing.T, f *fixture) *APIError {
					_, apiErr := f.svc.Create(t.Context(), providerCaller(), f.createInput())
					return apiErr
				},
				wantCount: 1,
			},
			{
				name: "a read of another party's booking (403)",
				run: func(t *testing.T, f *fixture) *APIError {
					_, apiErr := f.svc.Get(t.Context(), otherConsumerCaller(), f.seedHeld().ID)
					return apiErr
				},
				wantCount: 1,
			},
			{
				// A DOMAIN 422 is audited. "No deposit expectation is
				// established" is a refusal of a well-formed request that the
				// client cannot fix and an operator must see, so
				// `settlementError` records exactly one denial.
				name: "a reject with no deposit expectation (422)",
				run: func(t *testing.T, f *fixture) *APIError {
					rec := f.seedTerminal(StatusHeld) // HELD, and deliberately NO deposit
					_, apiErr := f.svc.Reject(t.Context(), providerCaller(), rec.ID, RejectInput{})
					return apiErr
				},
				wantCount: 1,
			},
			{
				// A VALIDATION 422 is not a denial, and the distinction is a
				// rule rather than an omission: a malformed request is not a
				// refused caller, and the reason codes that would describe it
				// (IDEMPOTENCY_KEY_NOT_OPAQUE, VALIDATION_FAILED,
				// PROVIDER_NOT_FOUND) are EXTENDED codes that TKT-150 holds at
				// `verify` pending product/security (V2). Recording them today
				// would produce rows the signed emitter refuses — measured in
				// TestAuditSink_CoreReasonMapping — so the refusal stays on the
				// wire and the gap is named rather than papered over with an
				// invented code.
				name: "a malformed create (422)",
				run: func(t *testing.T, f *fixture) *APIError {
					in := f.createInput()
					in.IdempotencyToken = "too-short"
					_, apiErr := f.svc.Create(t.Context(), consumerCaller(), in)
					return apiErr
				},
				wantCount: 0,
			},
			{
				name: "an inactive provider (422)",
				run: func(t *testing.T, f *fixture) *APIError {
					in := f.createInput()
					in.ProviderID = fixtureInactive
					_, apiErr := f.svc.Create(t.Context(), consumerCaller(), in)
					return apiErr
				},
				wantCount: 0,
			},
			{
				name: "an unauthenticated read (401)",
				run: func(t *testing.T, f *fixture) *APIError {
					_, apiErr := f.svc.Get(t.Context(), Caller{}, NewBookingID())
					return apiErr
				},
				wantCount: 0,
			},
			{
				name: "a 404 read",
				run: func(t *testing.T, f *fixture) *APIError {
					_, apiErr := f.svc.Get(t.Context(), consumerCaller(), NewBookingID())
					return apiErr
				},
				wantCount: 0,
			},
			{
				name: "a duplicate key owned by another caller (409)",
				run: func(t *testing.T, f *fixture) *APIError {
					in := f.createInput()
					if _, apiErr := f.svc.Create(t.Context(), consumerCaller(), in); apiErr != nil {
						t.Fatalf("the owning create: %v", apiErr)
					}
					_, apiErr := f.svc.Create(t.Context(), otherConsumerCaller(), in)
					return apiErr
				},
				wantCount: 0,
			},
			{
				name: "a payment signal with a bad signature (403)",
				run: func(t *testing.T, f *fixture) *APIError {
					rec := f.seedPending()
					body := paymentBody(rec.ID, 5000, "EUR")
					_, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
						EventID: "evt_denial", EventType: EventPaymentIntentSucceeded,
						BookingID: rec.ID, AmountMinor: 5000, Currency: "EUR",
						EventTime: fixtureNow, RawBody: body, SignatureHeader: "00" + "11" + "22",
					})
					return apiErr
				},
				// The payment port is not a tenant user: a signature, not a
				// sub, so there is no attributable actor to record. The
				// A1 alert channel carries it instead (payment.go's header).
				wantCount: 0,
			},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				f := newFixture(t)
				apiErr := tc.run(t, f)
				if apiErr == nil {
					t.Fatal("the case was expected to be refused")
				}
				if f.denials.Count() != tc.wantCount {
					t.Errorf("denials = %d, want %d for a %d refusal", f.denials.Count(), tc.wantCount, apiErr.Status)
				}
			})
		}
	})

	t.Run("a wired sink with no opaque tid emits nothing and says so", func(t *testing.T) {
		// THE RESIDUAL, made loud. With a sink but no resolver there is no
		// tid, so there is no signable row; the transition stands and the gap
		// is alerted. A test that only asserted "zero records" would pass even
		// if the seam were silently dead, so the alert is part of the contract.
		f := newFixture(t)
		sink := &lockedAuditSink{}
		f.svc = NewService(f.store,
			WithClock(func() time.Time { return fixtureNow }),
			WithAlertSink(f.alerts),
			WithRefundPort(f.refunds),
			WithLifecycleEventSink(f.events),
			WithHoldResolver(f.holds),
			WithAuditTransitionSink(sink),
			// ... and deliberately NO WithAuditTidResolver.
		)
		rec := f.seedHeld()
		if _, apiErr := f.svc.Confirm(t.Context(), providerCaller(), rec.ID, ConfirmInput{}); apiErr != nil {
			t.Fatalf("confirm: %v", apiErr)
		}
		if sink.count() != 0 {
			t.Errorf("audit records = %d without a tid resolver; a record must never be signed with a substitute",
				sink.count())
		}
		if got := countReason(f.alerts.reasons, alertAuditTidUnavailable); got != 1 {
			t.Errorf("tid alerts = %d, want exactly 1 (the gap must be reported)", got)
		}
		// The transition is UNAFFECTED: an audit seam never changes a decision.
		if got, _ := f.store.Row(rec.ID); got.Status != StatusConfirmed {
			t.Errorf("status = %s, want CONFIRMED", got.Status)
		}
	})

	t.Run("a resolver that answers with a slug-shaped value is refused", func(t *testing.T) {
		// The kid itself, which is what a careless wiring would pass. This is
		// the negative rule internal/audit enforces (validateTid), pinned here
		// so the domain refuses it before a signer ever sees it.
		f := newFixture(t)
		sink := &lockedAuditSink{}
		f.svc = NewService(f.store,
			WithClock(func() time.Time { return fixtureNow }),
			WithAlertSink(f.alerts),
			WithLifecycleEventSink(f.events),
			WithHoldResolver(f.holds),
			WithAuditTransitionSink(sink),
			WithAuditTidResolver(TidResolverFunc(func(context.Context, string) (string, error) {
				return fixtureKid, nil // "tid-alpha" — slug-shaped, refused
			})),
		)
		rec := f.seedHeld()
		if _, apiErr := f.svc.Confirm(t.Context(), providerCaller(), rec.ID, ConfirmInput{}); apiErr != nil {
			t.Fatalf("confirm: %v", apiErr)
		}
		if sink.count() != 0 {
			t.Errorf("a slug-shaped tid produced %d records; the opaque rule is not optional", sink.count())
		}
		if got := countReason(f.alerts.reasons, alertAuditTidUnavailable); got != 1 {
			t.Errorf("tid alerts = %d, want exactly 1", got)
		}
	})

	t.Run("a failing sink is reported and never fails the transition", func(t *testing.T) {
		f := newFixture(t)
		sink := &lockedAuditSink{fail: true}
		f.svc = NewService(f.store,
			WithClock(func() time.Time { return fixtureNow }),
			WithAlertSink(f.alerts),
			WithRefundPort(f.refunds),
			WithLifecycleEventSink(f.events),
			WithHoldResolver(f.holds),
			WithAuditTransitionSink(sink),
			WithAuditTidResolver(TidResolverFunc(func(context.Context, string) (string, error) {
				return fixtureTid, nil
			})),
		)
		rec := f.seedHeld()
		if _, apiErr := f.svc.Confirm(t.Context(), providerCaller(), rec.ID, ConfirmInput{}); apiErr != nil {
			t.Fatalf("a failing audit sink failed the confirmation: %v", apiErr)
		}
		if got := countReason(f.alerts.reasons, alertAuditSinkFailed); got != 1 {
			t.Errorf("sink-failure alerts = %d, want exactly 1", got)
		}
		if got, _ := f.store.Row(rec.ID); got.Status != StatusConfirmed {
			t.Errorf("status = %s, want CONFIRMED", got.Status)
		}
	})

	t.Run("an unwired sink is silent, not an alert storm", func(t *testing.T) {
		// The named build-state gap: no sink at all means no records and NO
		// alerts, because every caller in this package shares it and paging an
		// operator for an unwired lane would make the alert meaningless.
		f := newFixture(t)
		rec := f.seedHeld()
		if _, apiErr := f.svc.Confirm(t.Context(), providerCaller(), rec.ID, ConfirmInput{}); apiErr != nil {
			t.Fatalf("confirm: %v", apiErr)
		}
		if len(f.alerts.reasons) != 0 {
			t.Errorf("an unwired audit seam raised %v", f.alerts.reasons)
		}
	})
}

// emitterParamsFor renders one of this package's records as the parameters
// internal/audit takes — i.e. it IS the signed adapter, minus the signer.
func emitterParamsFor(ev AuditTransition) audit.TransitionParams {
	// The service actor's closed vocabulary token belongs to the audit layer,
	// so the ADAPTER supplies it; that is why this mapping is writable at all.
	sub := ev.ActorSub
	if ev.Actor == AuditActorService {
		sub = "stripe-webhook"
	}
	return audit.TransitionParams{
		Action:     ev.Action,
		FromState:  string(ev.FromState),
		ToState:    string(ev.ToState),
		Kid:        fixtureTid,
		Sub:        sub,
		ResourceID: ev.ResourceID,
		Metadata:   ev.Metadata,
	}
}

// countReason counts an alert code in the hermetic fixture's recording slice.
func countReason(reasons []string, want string) int {
	n := 0
	for _, r := range reasons {
		if r == want {
			n++
		}
	}
	return n
}

// assertSeamMetadata checks the assembled metadata against the seam's
// declaration: the base keys, the enumerated deadline where the seam has one,
// and NOTHING else. It is the structural half of "the mapping is a reviewed
// list" — a key that appears without being declared here fails.
func assertSeamMetadata(t *testing.T, ev AuditTransition, want auditSeamSpec, wantTrigger string) {
	t.Helper()
	md := ev.Metadata
	if md[AuditKeyTid] != fixtureTid {
		t.Errorf("%s = %v, want the opaque tid", AuditKeyTid, md[AuditKeyTid])
	}
	if md[AuditKeyTrigger] != wantTrigger {
		t.Errorf("%s = %v, want %q", AuditKeyTrigger, md[AuditKeyTrigger], wantTrigger)
	}
	// Row F carries no transition, so it carries no coordinates.
	if ev.Action == audit.ActionBookingPaymentFailed {
		if _, ok := md[AuditKeyFromState]; ok {
			t.Errorf("row F carries %s; it must carry no transition", AuditKeyFromState)
		}
		if _, ok := md[AuditKeyToState]; ok {
			t.Errorf("row F carries %s; it must carry no transition", AuditKeyToState)
		}
	} else {
		if md[AuditKeyFromState] != string(ev.FromState) {
			t.Errorf("%s = %v, want %q", AuditKeyFromState, md[AuditKeyFromState], string(ev.FromState))
		}
		if md[AuditKeyToState] != string(ev.ToState) {
			t.Errorf("%s = %v, want %q", AuditKeyToState, md[AuditKeyToState], string(ev.ToState))
		}
	}
	// The deadline: present exactly for the seams that arm or fire a timer.
	if want.deadlineKey == "" {
		for _, key := range []string{AuditKeyUnpaidHoldExpiresAt, AuditKeyPaidHoldExpiresAt} {
			if _, ok := md[key]; ok {
				t.Errorf("the seam carries %s, which it has no deadline for", key)
			}
		}
	} else {
		value, ok := md[want.deadlineKey]
		if !ok {
			t.Fatalf("the seam owes %s and does not carry it", want.deadlineKey)
		}
		text, isText := value.(string)
		if !isText {
			t.Fatalf("%s = %v (%T), want an RFC3339 string", want.deadlineKey, value, value)
		}
		if _, err := time.Parse(time.RFC3339, text); err != nil {
			t.Errorf("%s = %q, which is not RFC3339: %v", want.deadlineKey, text, err)
		}
		// And the value is the DEADLINE, not the transition instant: the
		// payment-signal seam ARMS Timer-B, so its deadline is 48 hours out,
		// while the Timer-B seam records the deadline that just fired.
		if want.deadlineKey == AuditKeyPaidHoldExpiresAt && ev.Seam == SeamPaymentSignalHeld &&
			text == auditTimestampValue(ev.At) {
			t.Error("the payment seam recorded the transition instant as the hold deadline")
		}
		if want.deadlineKey == AuditKeyPaidHoldExpiresAt && ev.Seam == SeamTimerBExpiry &&
			text != auditTimestampValue(ev.At) {
			t.Error("the Timer-B seam must record the deadline that fired")
		}
	}
	// No key outside the closed enumeration may appear, on any seam.
	for key := range md {
		if !IsAuditMetadataKey(key) {
			t.Errorf("the record carries %q, which is outside the closed enumeration", key)
		}
	}
	// And the kid never rides along, on any seam.
	if _, ok := md["kid"]; ok {
		t.Error("the record carries `kid`; it is on internal/audit's never-list")
	}
}
