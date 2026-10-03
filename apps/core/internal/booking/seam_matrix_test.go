package booking

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/csprng/core/internal/audit"
)

// TKT-141 S4-D1 names eight seams. Five of them are booking-flow seams and are
// wired (audit_sink_test.go's table). This file records what happened to the
// other three, WITH evidence, rather than inventing a path for them or dropping
// them silently — because "the matrix has a row and this package has no path to
// it" is a finding, and a finding with no test becomes an assumption.
//
//	row 8  CONFIRMED -> COMPLETED, quorum-completer + corroborator metadata
//	row 13 NO_SHOW -> CANCELLED, the human-approver branch
//	row F  the payment-failure trigger SOURCE
//
// The first two are multi-party / live-session seams from TKT-143's matrix
// (TKT-157's territory); the third IS a booking-flow seam and is wired, with
// its two trigger sources derived rather than defaulted.

// TestSeamMatrix_Row8QuorumCompleterIsNotABookingFlowSeam records row 8 as
// NOT APPLICABLE to the booking flow, with three pieces of evidence rather than
// an assertion of absence.
func TestSeamMatrix_Row8QuorumCompleterIsNotABookingFlowSeam(t *testing.T) {
	t.Run("this package declares no edge into COMPLETED", func(t *testing.T) {
		// EVIDENCE 1 — the mapping table. Every seam declares its edge, and
		// none of them targets COMPLETED. This is the whole mapping, so it
		// cannot be incomplete.
		for seam, spec := range auditSeamSpecs {
			if spec.to == StatusCompleted || spec.from == StatusCompleted {
				t.Errorf("seam %s declares an edge touching COMPLETED (%s -> %s); "+
					"row 8 is a session-completion seam, not a booking-creation one",
					seam, spec.from, spec.to)
			}
		}
		// Row 8 has no seam at all, which is the honest representation of
		// "this package does not write that state".
		if _, ok := auditSeamSpecs[SeamProviderConfirmed]; !ok {
			t.Fatal("the mapping table is empty, which would make every case above vacuous")
		}
	})

	t.Run("the lifecycle-event vocabulary has no name for it either", func(t *testing.T) {
		// EVIDENCE 2 — the SECOND mapping in this package. `transitionEventName`
		// maps a reached state to the event name a consumer matches on, and it
		// returns the empty string for a state it does not write. COMPLETED and
		// NO_SHOW are both unmapped, which is the second, independent signal
		// that no path in this package ends a booking in either state.
		for _, state := range []Status{StatusCompleted, StatusNoShow} {
			if name := transitionEventName(state); name != "" {
				t.Errorf("transitionEventName(%s) = %q; no path in this package writes that state",
					state, name)
			}
		}
		if transitionEventName(StatusConfirmed) == "" {
			t.Fatal("transitionEventName(CONFIRMED) is unmapped, so the check above would be vacuous")
		}
	})

	t.Run("the state machine still knows the state, and keeps it terminal", func(t *testing.T) {
		// EVIDENCE 3 — and the reason this is a DEFERRAL rather than a gap.
		// COMPLETED is in the closed vocabulary and is terminal, so the engine
		// can hold such a row, refuse an outgoing edge from it, and never write
		// one. TKT-143's row 14 is a no-emit row, which is consistent.
		if !StatusCompleted.IsValid() {
			t.Error("COMPLETED left the canonical vocabulary; a partial enum is what caused the pre-2026-10-03 drift")
		}
		if !StatusCompleted.IsTerminal() {
			t.Error("COMPLETED is not terminal, so the guard would allow an outgoing edge from it")
		}
		// And every domain path refuses to move a COMPLETED row out: the sweep
		// in illegal_transitions_test.go measures that, and this is the same
		// rule from the state machine's side.
		if err := CheckTransitionLegality(StatusCompleted, StatusCancelled); err == nil {
			t.Error("CheckTransitionLegality allowed an edge out of COMPLETED")
		}
	})

	t.Run("the corroborator metadata has no home here, and none was invented", func(t *testing.T) {
		// Row 8's corroborator is an opaque id of the SECOND joiner — a
		// multi-party concept (ADR-007 A7 defers multi-party; TKT-157 owns the
		// seams). Naming a key for it here would be inventing a PII-adjacent
		// identity field on a surface that has no participants: A7 enforces
		// N=1 and this package's CreationArgs says so structurally.
		for _, key := range AuditMetadataKeys() {
			if containsSubstring(key, "corrobor") || containsSubstring(key, "joiner") ||
				containsSubstring(key, "participant") || containsSubstring(key, "attendee") {
				t.Errorf("%q names a multi-party concept; row 8's corroborator belongs to TKT-157's "+
					"1-N seam, not to the booking creation flow", key)
			}
		}
		if StatusCompleted.OccupiesSlot() {
			t.Error("COMPLETED occupies the slot; §2.3 gives the post-session states no occupancy")
		}
	})
}

// TestSeamMatrix_Row13HumanApproverBranchIsNotABookingFlowSeam records row 13 as
// NOT APPLICABLE, with the same three-fold evidence. The load-bearing part is
// that this package REFUSES the edge rather than half-implementing it: a
// cancellation out of NO_SHOW would need a refund assessment this package does
// not own (§5 policy).
func TestSeamMatrix_Row13HumanApproverBranchIsNotABookingFlowSeam(t *testing.T) {
	t.Run("the cancel path refuses a NO_SHOW row, in code", func(t *testing.T) {
		// EVIDENCE 1 — the refusal is explicit, not incidental. `Cancel`'s
		// dispatch names NO_SHOW in the branch that refuses both it and
		// CONFIRMED, with the reason inline: §2.3 gives both a cancellation
		// edge, and both pair it with a refund ASSESSMENT this package does not
		// apply. So the human-approver branch has no partial implementation to
		// wire an audit row onto.
		f := newFixture(t)
		rec := f.seedTerminal(StatusNoShow)
		f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
		audit := &lockedAuditSink{}
		f.svc = NewService(f.store,
			WithClock(func() time.Time { return fixtureNow }),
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
		out, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), rec.ID, CancelInput{})
		if apiErr == nil {
			t.Fatalf("a NO_SHOW booking was cancelled: %+v", out)
		}
		if apiErr.Status != StatusConflict {
			t.Errorf("status = %d, want 409", apiErr.Status)
		}
		// Nothing was touched, and nothing was emitted — including no audit row
		// that would imply a cancellation happened.
		if audit.count() != 0 || f.denials.Count() != 0 || f.refunds.calls() != 0 || len(f.events.Events) != 0 {
			t.Errorf("a refused NO_SHOW cancellation touched a seam: audit=%d denials=%d refunds=%d events=%d",
				audit.count(), f.denials.Count(), f.refunds.calls(), len(f.events.Events))
		}
	})

	t.Run("no seam maps the NO_SHOW edge, in either direction", func(t *testing.T) {
		// EVIDENCE 2 — the mapping table, which is exhaustive.
		for seam, spec := range auditSeamSpecs {
			if spec.from == StatusNoShow || spec.to == StatusNoShow {
				t.Errorf("seam %s touches NO_SHOW (%s -> %s); the no-show lane owns it",
					seam, spec.from, spec.to)
			}
		}
		// And asking the mapping for row 13's edge yields nothing, rather than
		// something plausible.
		if _, ok := lookupAuditSeam(SeamConsumerCancel, StatusNoShow, StatusCancelled); ok {
			t.Error("the consumer-cancel seam claims NO_SHOW -> CANCELLED")
		}
	})

	t.Run("no human-approver vocabulary was invented here", func(t *testing.T) {
		// EVIDENCE 3 — the human-approver branch's distinguishing facts are an
		// APPROVER IDENTITY and a system-vs-human actor choice. Neither has a
		// key in the enumeration, and adding one would be inventing: the
		// approver is a tenant-local sub (an identity, which rides the record's
		// actor and never metadata) and the auto/human choice rides the actor
		// class this package already emits.
		for _, key := range AuditMetadataKeys() {
			if containsSubstring(key, "approver") || containsSubstring(key, "approved_by") {
				t.Errorf("%q names a human approver; A3 makes that an actor, not metadata", key)
			}
		}
		// The actor classes this package can emit are the three the matrix uses
		// and no more, so a future approver row plugs into an existing kind
		// rather than a new vocabulary.
		for _, spec := range auditSeamSpecs {
			switch spec.actor {
			case AuditActorUser, AuditActorService, AuditActorSystem:
			default:
				t.Errorf("seam %s declares actor %q, which is not one of the matrix's three kinds",
					spec.row, spec.actor)
			}
		}
	})
}

// TestSeamMatrix_RowFTriggerSourceIsDerived pins the seam that IS a booking-flow
// seam: matrix row F's trigger is DERIVED from which refusal it was, and the two
// triggers name two different facts.
//
// It matters because the alternative — one default trigger — would file an
// amount mismatch as a provider-reported failure, which is precisely the
// distinction an operator reads row F for.
func TestSeamMatrix_RowFTriggerSourceIsDerived(t *testing.T) {
	t.Run("the two row-F triggers are both reachable and neither is the default", func(t *testing.T) {
		// A verified failure event → the provider-reported trigger.
		f := newContentionFixture(t)
		rec := f.seedIn(StatusPending)
		body := paymentBody(rec.ID, 5000, "EUR")
		if _, err := f.svc.ApplyPaymentFailure(t.Context(), fixtureKid, PaymentSignal{
			EventID: "evt_rowf_source_failed", EventType: EventPaymentIntentFailed,
			BookingID: rec.ID, EventTime: fixtureNow, RawBody: body,
			SignatureHeader: signWith(t, body, fixtureNow),
		}); err != nil {
			t.Fatalf("ApplyPaymentFailure: %v", err)
		}
		records := f.audit.all()
		if len(records) != 1 || records[0].Trigger != auditTriggerPaymentFailed {
			t.Fatalf("a verified failure recorded %+v, want one row with trigger %q",
				records, auditTriggerPaymentFailed)
		}

		// A verified signal whose money disagrees → the mismatch trigger, from
		// the SAME seam and the same action.
		f2 := newContentionFixture(t)
		rec2 := f2.seedIn(StatusPending)
		f2.store.PutDeposit(rec2.ID, Money{AmountMinor: 5000, Currency: "EUR"})
		body2 := paymentBody(rec2.ID, 1, "EUR")
		if _, apiErr := f2.svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
			EventID: "evt_rowf_source_mismatch", EventType: EventPaymentIntentSucceeded,
			BookingID: rec2.ID, AmountMinor: 1, Currency: "EUR",
			EventTime: fixtureNow, RawBody: body2, SignatureHeader: signWith(t, body2, fixtureNow),
		}); apiErr == nil {
			t.Fatal("a mismatched amount was accepted")
		}
		records = f2.audit.all()
		if len(records) != 1 || records[0].Trigger != auditTriggerAmountMismatch {
			t.Fatalf("an amount mismatch recorded %+v, want one row with trigger %q",
				records, auditTriggerAmountMismatch)
		}
		// Same action, same row: only the trigger distinguishes them, which is
		// what makes the derivation load-bearing.
		if records[0].Action != audit.ActionBookingPaymentFailed {
			t.Errorf("action = %q, want %q", records[0].Action, audit.ActionBookingPaymentFailed)
		}
	})

	t.Run("an UNAUTHENTICATED failure records nothing", func(t *testing.T) {
		// The third possible "failure" is a forgery, and it must not be filed as
		// a payment failure: the signal never became authenticated, so there is
		// no provider statement to record. It is refused before the seam.
		f := newContentionFixture(t)
		rec := f.seedIn(StatusPending)
		body := paymentBody(rec.ID, 5000, "EUR")
		_, apiErr := f.svc.ApplyPaymentFailure(t.Context(), fixtureKid, PaymentSignal{
			EventID: "evt_rowf_source_forged", EventType: EventPaymentIntentFailed,
			BookingID: rec.ID, EventTime: fixtureNow, RawBody: body,
			SignatureHeader: "0011ff",
		})
		if apiErr == nil {
			t.Fatal("an unsigned failure signal was accepted")
		}
		if f.audit.count() != 0 {
			t.Errorf("a forged failure produced %d audit rows; an unauthenticated signal is not a provider statement",
				f.audit.count())
		}
		if f.store.SeenEventCount() != 0 {
			t.Error("a forged failure wrote the dedup ledger")
		}
	})

	t.Run("a MISSING deposit expectation is not a payment failure", func(t *testing.T) {
		// The fourth case, and the one most likely to be mis-filed: no
		// expectation is a PLATFORM-side gap (this server cannot state what
		// was expected), not something the provider reported. There is no row-F
		// trigger for it, so it must stay alert-only.
		f := newContentionFixture(t)
		rec := f.seedIn(StatusPending) // no deposit seeded
		body := paymentBody(rec.ID, 5000, "EUR")
		_, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
			EventID: "evt_rowf_source_no_deposit", EventType: EventPaymentIntentSucceeded,
			BookingID: rec.ID, AmountMinor: 5000, Currency: "EUR",
			EventTime: fixtureNow, RawBody: body, SignatureHeader: signWith(t, body, fixtureNow),
		})
		if apiErr == nil {
			t.Fatal("a signal was accepted with no deposit expectation")
		}
		if f.audit.count() != 0 {
			t.Errorf("an absent deposit expectation produced %d audit rows; it is not a provider statement",
				f.audit.count())
		}
		if f.alerts.countOf(denialReasonDepositUnknown) != 1 {
			t.Errorf("deposit-unknown alerts = %d, want exactly 1", f.alerts.countOf(denialReasonDepositUnknown))
		}
	})

	t.Run("a DUPLICATE failure records nothing", func(t *testing.T) {
		// A provider retry is the same fact, and a second row would make the
		// failure count depend on retry behaviour.
		f := newContentionFixture(t)
		rec := f.seedIn(StatusPending)
		body := paymentBody(rec.ID, 5000, "EUR")
		sig := PaymentSignal{
			EventID: "evt_rowf_source_retry", EventType: EventPaymentIntentFailed,
			BookingID: rec.ID, EventTime: fixtureNow, RawBody: body,
			SignatureHeader: signWith(t, body, fixtureNow),
		}
		if _, err := f.svc.ApplyPaymentFailure(t.Context(), fixtureKid, sig); err != nil {
			t.Fatalf("first delivery: %v", err)
		}
		out, err := f.svc.ApplyPaymentFailure(t.Context(), fixtureKid, sig)
		if err != nil {
			t.Fatalf("provider retry: %v", err)
		}
		if !out.Duplicate {
			t.Error("the retry was not reported as a duplicate")
		}
		if f.audit.count() != 1 {
			t.Errorf("a provider retry produced %d audit rows in total, want 1", f.audit.count())
		}
	})

	t.Run("a currency mismatch uses the mismatch trigger too", func(t *testing.T) {
		// The currency half of A1's assertion is the same FACT as the amount
		// half — the money disagrees — so it must not fall through to the
		// provider-reported trigger.
		f := newContentionFixture(t)
		rec := f.seedIn(StatusPending)
		f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
		body := paymentBody(rec.ID, 5000, "GBP")
		if _, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
			EventID: "evt_rowf_source_currency", EventType: EventPaymentIntentSucceeded,
			BookingID: rec.ID, AmountMinor: 5000, Currency: "GBP",
			EventTime: fixtureNow, RawBody: body, SignatureHeader: signWith(t, body, fixtureNow),
		}); apiErr == nil {
			t.Fatal("a currency mismatch was accepted")
		}
		records := f.audit.all()
		if len(records) != 1 || records[0].Trigger != auditTriggerAmountMismatch {
			t.Fatalf("a currency mismatch recorded %+v, want one row with trigger %q",
				records, auditTriggerAmountMismatch)
		}
	})
}

// TestSeamMatrix_CancelledByForgedIsMappedAndStructurallyUnreachable covers the
// eighth S4-D1 item: `cancelledby-forged` server derivation.
//
// The code IS a core-4 audit reason, and ADR-007 A3 makes `cancelledBy`
// server-derived. This package's enforcement is STRUCTURAL: no request type
// carries an actor field (188a's forbiddenRequestFields pins the absence) and
// `ServerDerivedCanceller`'s entire input surface is the authenticated Caller.
// So there is no call site that can raise `cancelledby-forged` — which is the
// strongest form of the guarantee, and it is proved here rather than asserted.
func TestSeamMatrix_CancelledByForgedIsMappedAndStructurallyUnreachable(t *testing.T) {
	t.Run("the code is a mappable core-4 reason", func(t *testing.T) {
		// Measured against the real emitter: if this ever stops being a core-4
		// code, a future forgery detector would have nowhere to file its row and
		// this test says so at the moment it happens.
		logger := &recordingAuditLogger{}
		if err := auditEmitDenied(logger, "cancelledby-forged"); err != nil {
			t.Errorf("internal/audit no longer accepts cancelledby-forged: %v", err)
		}
		if len(logger.calls) != 1 {
			t.Errorf("Log calls = %d, want 1", len(logger.calls))
		}
	})

	t.Run("no path in this package can raise it", func(t *testing.T) {
		// Every caller of ServerDerivedCanceller, and what they do with the
		// result: it becomes the transition's Actor and the outcome's
		// CancelledBy. Nothing branches on a REQUEST field, so there is no
		// "was this canceller forged?" question to answer here.
		seen := 0
		for _, caller := range []Caller{consumerCaller(), otherConsumerCaller(), providerCaller()} {
			got, err := ServerDerivedCanceller(caller)
			if err != nil {
				t.Errorf("ServerDerivedCanceller: %v", err)
				continue
			}
			if got != caller.UserID {
				t.Errorf("canceller = %q, want the authenticated sub %q", got, caller.UserID)
			}
			seen++
		}
		if seen != 3 {
			t.Errorf("only %d of 3 callers produced a canceller; the check above would be vacuous", seen)
		}
		// The structural half, from 188a's own pins: no REQUEST type has a field
		// that could carry an actor. This test does not re-derive it — it
		// asserts the types the derivation's input surface depends on still
		// carry no such field, so a future edit that adds one fails HERE too.
		for _, req := range requestTypes {
			assertNoAuthorityField(t, req)
		}
	})

	t.Run("the derivation refuses an unattributable caller", func(t *testing.T) {
		// The one caller shape that COULD produce a forged attribution is a
		// caller with no attributable identity, and it is refused rather than
		// recorded with an empty actor.
		for name, caller := range map[string]Caller{
			"unauthenticated": {},
			"no sub":          withoutUser(consumerCaller()),
			"no tenant scope": withoutKid(consumerCaller()),
		} {
			if got, err := ServerDerivedCanceller(caller); err == nil {
				t.Errorf("%s: ServerDerivedCanceller returned %q, want a refusal", name, got)
			}
		}
	})
}

// auditEmitDenied is the signed-adapter call for a denial row, so the seam tests
// can measure a reason code against the real emitter without repeating the
// parameter list.
func auditEmitDenied(logger *recordingAuditLogger, reason string) error {
	return audit.EmitBookingDenied(context.Background(), logger, audit.DenialParams{
		Kid: fixtureTid, Sub: "sub-consumer-alpha", ResourceID: NewBookingID(),
		Reason: reason, Metadata: map[string]any{"tid": fixtureTid},
	})
}

// assertNoAuthorityField is the reflection guard over a request type, reusing
// 188a's own denylist so the two tests cannot diverge on what counts as an
// authority field.
func assertNoAuthorityField(t *testing.T, req any) {
	t.Helper()
	rt := reflect.TypeOf(req)
	for i := 0; i < rt.NumField(); i++ {
		field := rt.Field(i)
		normalized := normalizeFieldName(field.Name)
		for _, banned := range forbiddenAuthorityFields {
			if normalized == banned {
				t.Errorf("request type %s carries the authority field %q", rt.Name(), field.Name)
			}
		}
	}
}
