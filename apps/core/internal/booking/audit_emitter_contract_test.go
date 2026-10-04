package booking

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/google/uuid"
)

// TKT-141 S4-D1 (the emitter half): the contract test for the PRODUCTION
// pair (`SignedAuditTransitionSink` + `OpaqueTidResolver`) wired through the
// REAL service/saga paths.
//
// # WHAT THIS PROVES, AND HOW
//
// Each hooked seam is driven through its production call site with the
// production options (`ProductionServiceAudit` / `ProductionSagaAudit`) and
// the REAL `audit.EmitBookingTransition` behind a recording `audit.AuditLogger`
// (the interface, so no DB and no Transit — the closed-vocabulary validation
// all happens before the Log call). Per seam it asserts:
//
//   - the transition happened (the audit seam never invents one);
//   - EXACTLY ONE signed record (cardinality — the R-1 inversion: emitted,
//     not skipped-and-alerted, so zero `audit-tid-unavailable` and zero
//     `audit-sink-failed` alerts);
//   - the right row/action/trigger/actor-class/coords/opaque-tid.
//
// Two things the recorder CANNOT see, and where they are proven instead:
// `audit.Option` closes over unexported state, so metadata contents are
// asserted on the pure rendering (`TransitionParamsFor`) with the same inputs,
// while the Log call itself proves the metadata passed the emitter's closed
// validation — a refused key or value means no Log call and a sink-failed
// alert, which the per-seam asserts would catch. The chain is stated, not
// assumed: mapping values here, emitter acceptance there.
//
// # WHAT IS DELIBERATELY NOT HERE
//
// Row-8 (quorum-completer) and row-13 (human-approver) are NOT APPLICABLE
// (TKT-188d seam table): no seam exists for either, so no case invents one.
// The two BLOCKED edges (`HELD → CANCELLED`, the system-driven compensation)
// stay refused-and-alerted per R-2 and are not driven. Denial metadata keeps
// the TKT-143 semantics (opaque tid only, never a trigger) — untouched by
// this file, which covers transitions only.

// emitterContractLogger is an `audit.AuditLogger` that records the signed
// call it was asked to make and signs nothing. It records action/actor/
// resource — the parts of the Log call visible outside the audit package —
// while metadata acceptance is proven by the call happening at all (the
// emitter validates fully before Log) and metadata VALUES by the pure
// rendering tests below.
type emitterContractLogger struct {
	calls []emitterContractCall
	fail  error
}

type emitterContractCall struct {
	action   string
	actor    audit.Actor
	resource audit.Resource
}

func (l *emitterContractLogger) Log(_ context.Context, action string, actor audit.Actor, resource audit.Resource, _ ...audit.Option) error {
	if l.fail != nil {
		return l.fail
	}
	l.calls = append(l.calls, emitterContractCall{action: action, actor: actor, resource: resource})
	return nil
}

func (l *emitterContractLogger) Verify(context.Context, uuid.UUID) (bool, error) {
	return true, nil
}

// emitterContractFixture wires the REAL service and saga paths with the
// PRODUCTION emitter half — the signed adapter plus the derived-tid resolver
// — behind a recording logger. No fake sink, no fixture tid: the tid on every
// record is what `OpaqueTidResolver` derives for the fixture scope, which is
// what makes this a proof about the deployed shape.
type emitterContractFixture struct {
	t      *testing.T
	svc    *Service
	saga   *SagaService
	store  *MemoryStore
	logger *emitterContractLogger
	alerts *recordingAlert
}

func newEmitterContractFixture(t *testing.T) *emitterContractFixture {
	t.Helper()
	base := newFixture(t)
	logger := &emitterContractLogger{}
	base.svc = NewService(base.store,
		WithClock(func() time.Time { return fixtureNow }),
		WithSignatureVerifier(base.verifier),
		WithAlertSink(base.alerts),
		WithRefundPort(base.refunds),
		WithLifecycleEventSink(base.events),
		WithHoldResolver(base.holds),
		WithDenialSink(base.denials),
	)
	for _, opt := range ProductionServiceAudit(logger) {
		opt(base.svc)
	}
	saga := NewSagaService(base.store,
		WithSagaClock(func() time.Time { return fixtureNow }),
		WithPaymentPort(base.refunds),
		WithBookingEventSink(base.events),
		WithSagaAlertSink(base.alerts),
	)
	for _, opt := range ProductionSagaAudit(logger) {
		opt(saga)
	}
	return &emitterContractFixture{
		t: t, svc: base.svc, saga: saga,
		store: base.store, logger: logger, alerts: base.alerts,
	}
}

// actorHashFor re-derives the documented actor construction
// (`audit/emitter.go` ResolveBookingActorID: hex(sha256(kid + \x00 + sub)))
// WITHOUT calling into the audit package, so the expectation is independent
// of the code under test rather than a second spelling of it.
func actorHashFor(kid, sub string) string {
	sum := sha256.Sum256([]byte(kid + "\x00" + sub))
	return hex.EncodeToString(sum[:])
}

// emitterContractCase is one hooked seam: how to drive it, and the signed
// record it owes through the real adapter.
type emitterContractCase struct {
	name string
	// drive performs the production path and returns the booking id plus the
	// tenant-local sub a USER row must attribute (empty for service/system).
	drive func(t *testing.T, f *emitterContractFixture) (bookingID, sub string)
	// wantAction / wantActor name the matrix row the seam files under. The
	// row's trigger and coords are asserted on the pure rendering (below),
	// whose inputs are the same seam table — the emission test proves the
	// same seams' records pass the REAL emitter, which refuses a wrong
	// trigger, a slug tid, or a held-aside leak before Log.
	wantAction string
	wantActor  audit.ActorType
}

func TestEmitterContract_SixSeamsEmitOneSignedRecord(t *testing.T) {
	cases := []emitterContractCase{
		{
			name: "row 2: the verified payment signal moves PENDING to HELD",
			drive: func(t *testing.T, f *emitterContractFixture) (string, string) {
				t.Helper()
				rec := f.storeSeedPending(t)
				f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
				body := paymentBody(rec.ID, 5000, "EUR")
				outcome, apiErr := f.svc.ApplyPaymentSignal(context.Background(), fixtureKid, PaymentSignal{
					EventID: "evt_contract_row2", EventType: EventPaymentIntentSucceeded,
					BookingID: rec.ID, AmountMinor: 5000, Currency: "EUR",
					EventTime: fixtureNow, RawBody: body, SignatureHeader: signWith(t, body, fixtureNow),
				})
				if apiErr != nil {
					t.Fatalf("ApplyPaymentSignal: %v", apiErr)
				}
				if !outcome.Applied {
					t.Fatal("the payment signal did not apply")
				}
				return rec.ID, ""
			},
			wantAction: audit.ActionBookingHeld, wantActor: audit.ActorTypeService,
		},
		{
			name: "row 5: the owning provider confirms a HELD booking",
			drive: func(t *testing.T, f *emitterContractFixture) (string, string) {
				t.Helper()
				rec := f.storeSeedHeld(t)
				if _, apiErr := f.svc.Confirm(t.Context(), providerCaller(), rec.ID, ConfirmInput{}); apiErr != nil {
					t.Fatalf("Confirm: %v", apiErr)
				}
				return rec.ID, providerCaller().UserID
			},
			wantAction: audit.ActionBookingConfirmed, wantActor: audit.ActorTypeUser,
		},
		{
			name: "row 6: the owning provider rejects a HELD booking",
			drive: func(t *testing.T, f *emitterContractFixture) (string, string) {
				t.Helper()
				rec := f.storeSeedHeld(t)
				if _, apiErr := f.svc.Reject(t.Context(), providerCaller(), rec.ID, RejectInput{}); apiErr != nil {
					t.Fatalf("Reject: %v", apiErr)
				}
				return rec.ID, providerCaller().UserID
			},
			wantAction: audit.ActionBookingReleased, wantActor: audit.ActorTypeUser,
		},
		{
			name: "row 1: Timer-A expires a PENDING booking",
			drive: func(t *testing.T, f *emitterContractFixture) (string, string) {
				t.Helper()
				rec := f.storeSeedPending(t)
				out, err := f.saga.ExpirePending(t.Context(), BookingRef{
					TenantScope: fixtureKid, BookingID: rec.ID,
					FiredAt: fixtureNow.Add(15 * time.Minute),
				})
				if err != nil {
					t.Fatalf("ExpirePending: %v", err)
				}
				if !out.Expired {
					t.Fatalf("outcome = %+v, want the expiry to transition", out)
				}
				return rec.ID, ""
			},
			wantAction: audit.ActionBookingExpired, wantActor: audit.ActorTypeSystem,
		},
		{
			name: "row 7: Timer-B expires a HELD booking",
			drive: func(t *testing.T, f *emitterContractFixture) (string, string) {
				t.Helper()
				rec := f.storeSeedHeld(t)
				out, err := f.saga.ExpireHold(t.Context(), BookingRef{
					TenantScope: fixtureKid, BookingID: rec.ID,
					FiredAt: fixtureNow.Add(48 * time.Hour),
				})
				if err != nil {
					t.Fatalf("ExpireHold: %v", err)
				}
				if !out.Expired {
					t.Fatalf("outcome = %+v, want the expiry to transition", out)
				}
				return rec.ID, ""
			},
			wantAction: audit.ActionBookingExpired, wantActor: audit.ActorTypeSystem,
		},
		{
			name: "row 3: the owning consumer cancels a PENDING booking",
			drive: func(t *testing.T, f *emitterContractFixture) (string, string) {
				t.Helper()
				rec := f.storeSeedPending(t)
				out, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), rec.ID, CancelInput{})
				if apiErr != nil {
					t.Fatalf("Cancel: %v", apiErr)
				}
				if !out.Transitioned {
					t.Fatal("the cancel did not transition")
				}
				return rec.ID, out.CancelledBy
			},
			wantAction: audit.ActionBookingCancelled, wantActor: audit.ActorTypeUser,
		},
		{
			name: "row F: a verified payment failure records with the failure trigger",
			drive: func(t *testing.T, f *emitterContractFixture) (string, string) {
				t.Helper()
				rec := f.storeSeedPending(t)
				body := paymentFailureBody(rec.ID)
				out, apiErr := f.svc.ApplyPaymentFailure(t.Context(), fixtureKid, PaymentSignal{
					EventID:         "evt_contract_fail",
					EventType:       EventPaymentIntentFailed,
					BookingID:       rec.ID,
					EventTime:       fixtureNow,
					RawBody:         body,
					SignatureHeader: signWith(t, body, fixtureNow),
				})
				if apiErr != nil {
					t.Fatalf("ApplyPaymentFailure: %v", apiErr)
				}
				if !out.Recorded {
					t.Fatal("the failure was not recorded")
				}
				return rec.ID, ""
			},
			wantAction: audit.ActionBookingPaymentFailed, wantActor: audit.ActorTypeService,
		},
		{
			name: "row F: an amount mismatch records with the mismatch trigger",
			drive: func(t *testing.T, f *emitterContractFixture) (string, string) {
				t.Helper()
				rec := f.storeSeedPending(t)
				f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
				body := paymentBody(rec.ID, 4000, "EUR")
				_, apiErr := f.svc.ApplyPaymentSignal(context.Background(), fixtureKid, PaymentSignal{
					EventID: "evt_contract_mismatch", EventType: EventPaymentIntentSucceeded,
					BookingID: rec.ID, AmountMinor: 4000, Currency: "EUR",
					EventTime: fixtureNow, RawBody: body, SignatureHeader: signWith(t, body, fixtureNow),
				})
				if apiErr == nil {
					t.Fatal("a mismatched amount applied; want a 422 refusal")
				}
				return rec.ID, ""
			},
			wantAction: audit.ActionBookingPaymentFailed, wantActor: audit.ActorTypeService,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			// FRESH fixture per case: sharing one made the sweep lie (the
			// legal path moves the row), per the illegal-transition sweep.
			f := newEmitterContractFixture(t)
			bookingID, sub := tc.drive(t, f)

			// THE R-1 INVERSION: exactly one signed record, and the two
			// skip/failure alerts ABSENT. Before this slice the same seams
			// produced zero records plus one `audit-tid-unavailable` alert;
			// a case that asserted only "one call" would pass on a sink that
			// also alerted, so the silence is part of the contract. (Row-F
			// mismatch/failure raise their OWN domain alerts — amount
			// mismatch, payment failed — which are expected and not
			// asserted here; only the audit-seam failure codes must be
			// absent.)
			if got := len(f.logger.calls); got != 1 {
				t.Fatalf("signed records = %d, want exactly 1", got)
			}
			for _, reason := range f.alerts.reasons {
				if reason == alertAuditTidUnavailable || reason == alertAuditSinkFailed {
					t.Fatalf("audit-seam failure alert %q raised on a wired production seam", reason)
				}
			}

			call := f.logger.calls[0]
			if call.action != tc.wantAction {
				t.Errorf("action = %q, want %q", call.action, tc.wantAction)
			}
			if call.actor.Type != tc.wantActor {
				t.Errorf("actor type = %q, want %q", call.actor.Type, tc.wantActor)
			}
			wantActorID := ""
			switch tc.wantActor {
			case audit.ActorTypeUser:
				if sub == "" {
					t.Fatal("a user row was driven without a tenant-local sub")
				}
				// Kid-scoped by construction: the hash binds the
				// SERVER-DERIVED scope, not the tid, so one human's actor
				// differs per tenancy (S4-2).
				wantActorID = actorHashFor(fixtureKid, sub)
			case audit.ActorTypeService:
				wantActorID = serviceActorSub
			}
			if call.actor.ID != wantActorID {
				t.Errorf("actor id = %q, want %q", call.actor.ID, wantActorID)
			}
			if call.resource.Type != "booking" || call.resource.ID != bookingID {
				t.Errorf("resource = %+v, want booking %q", call.resource, bookingID)
			}

			// The metadata half is proven on the pure rendering with the
			// same seam inputs (below), and its EMITTER acceptance is proven
			// by this very call: the emitter validates fully before Log, so
			// a refused key, a slug tid, or a wrong trigger would have meant
			// zero calls plus one `audit-sink-failed` alert — both asserted
			// absent above. The deadline seams (rows 1, 2, 7) are the sharp
			// end of that proof: their records carry a `*-at` deadline key
			// into the REAL emitter (R-3 is landed, the allowlist names it),
			// so this call passing proves the deadline rides the signed row.
		})
	}
}

// storeSeedPending / storeSeedHeld seed through the shared fixture's helpers
// on this fixture's store. They exist because the seed helpers live on
// *fixture while this contract drives its own service/saga pair.
func (f *emitterContractFixture) storeSeedPending(t *testing.T) Record {
	t.Helper()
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
		IdempotencyKey: "booking:create:" + fixtureKid + ":contractpending" + NewBookingID(),
	}
	f.store.SeedRow(rec)
	return rec
}

func (f *emitterContractFixture) storeSeedHeld(t *testing.T) Record {
	t.Helper()
	rec := Record{
		ID:             NewBookingID(),
		Kid:            fixtureKid,
		OrgID:          fixtureOrg,
		ProviderID:     fixtureProvider,
		ConsumerID:     fixtureConsumer,
		SlotStart:      fixtureNow.Add(24 * time.Hour),
		SlotEnd:        fixtureNow.Add(25 * time.Hour),
		Status:         StatusHeld,
		CreatedBy:      "sub-consumer-alpha",
		CreatedAt:      fixtureNow,
		IdempotencyKey: "booking:create:" + fixtureKid + ":contractheld" + NewBookingID(),
	}
	f.store.SeedRow(rec)
	f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
	return rec
}

// TestEmitterContract_MappingCarriesRowTriggerCoordsAndOpaqueTid asserts the
// metadata VALUES the recorder cannot see: the pure rendering carries the
// right row/action/trigger/coords/opaque-tid for every hooked seam, the
// deadline key rides exactly on the seams that own a deadline (with the
// deadline value, not the transition instant), and the kid never rides
// metadata. Together with the emission test above — which proves the same
// seams' records pass the REAL emitter — this closes the chain: values here,
// acceptance there.
func TestEmitterContract_MappingCarriesRowTriggerCoordsAndOpaqueTid(t *testing.T) {
	tid, err := OpaqueTidForKid(fixtureKid)
	if err != nil {
		t.Fatalf("OpaqueTidForKid: %v", err)
	}
	seams := []struct {
		seam            AuditSeam
		from, to        Status
		sub             string
		rowFTrigger     string
		wantAction      string
		wantTrigger     string
		wantDeadlineKey string
	}{
		{SeamPaymentSignalHeld, StatusPending, StatusHeld, "", "", "booking.held", "payment_intent.succeeded", AuditKeyPaidHoldExpiresAt},
		{SeamProviderConfirmed, StatusHeld, StatusConfirmed, "sub-provider-alpha", "", "booking.confirmed", "provider_approved", ""},
		{SeamProviderRejected, StatusHeld, StatusReleased, "sub-provider-alpha", "", "booking.released", "provider_rejected", ""},
		{SeamTimerAExpiry, StatusPending, StatusExpired, "", "", "booking.expired", "pending_timeout", AuditKeyUnpaidHoldExpiresAt},
		{SeamTimerBExpiry, StatusHeld, StatusExpired, "", "", "booking.expired", "confirmation_timeout", AuditKeyPaidHoldExpiresAt},
		{SeamConsumerCancel, StatusPending, StatusCancelled, "sub-consumer-alpha", "", "booking.cancelled", "consumer_cancelled", ""},
		{SeamPaymentFailed, "", "", "", "payment_intent.payment_failed", "booking.payment_failed", "payment_intent.payment_failed", ""},
		{SeamPaymentFailed, "", "", "", "amount_mismatch", "booking.payment_failed", "amount_mismatch", ""},
	}
	for _, tc := range seams {
		tc := tc
		name := string(tc.seam) + "/" + tc.wantTrigger
		t.Run(name, func(t *testing.T) {
			call := auditCall{
				seam: tc.seam, bookingID: "bk-contract-1", scope: fixtureKid,
				from: tc.from, to: tc.to, at: fixtureNow,
				sub: tc.sub, rowFTrigger: tc.rowFTrigger, tid: tid,
			}
			assembled, err := auditTransitionFor(call)
			if err != nil {
				t.Fatalf("auditTransitionFor: %v", err)
			}
			if assembled.Kid != fixtureKid {
				t.Errorf("Kid = %q, want the server-derived scope", assembled.Kid)
			}
			params, err := TransitionParamsFor(assembled)
			if err != nil {
				t.Fatalf("TransitionParamsFor: %v", err)
			}
			if params.Action != tc.wantAction {
				t.Errorf("action = %q, want %q", params.Action, tc.wantAction)
			}
			if params.Kid != fixtureKid {
				t.Errorf("kid = %q, want the server-derived scope", params.Kid)
			}
			if params.ResourceID != "bk-contract-1" {
				t.Errorf("resource = %q, want the booking id", params.ResourceID)
			}
			md := params.Metadata
			if md[AuditKeyTid] != tid {
				t.Errorf("tid = %v, want the opaque tid", md[AuditKeyTid])
			}
			if md[AuditKeyTrigger] != tc.wantTrigger {
				t.Errorf("trigger = %v, want %q", md[AuditKeyTrigger], tc.wantTrigger)
			}
			if tc.seam == SeamPaymentFailed {
				if _, ok := md[AuditKeyFromState]; ok {
					t.Errorf("row F carries %s; it must carry no transition", AuditKeyFromState)
				}
				if _, ok := md[AuditKeyToState]; ok {
					t.Errorf("row F carries %s; it must carry no transition", AuditKeyToState)
				}
			} else {
				if md[AuditKeyFromState] != tc.from.String() || md[AuditKeyToState] != tc.to.String() {
					t.Errorf("coords = %v/%v, want %s/%s",
						md[AuditKeyFromState], md[AuditKeyToState], tc.from, tc.to)
				}
			}
			// The kid never rides metadata, on any seam.
			for key := range md {
				if key == "kid" || key == "tenant_slug" || key == "tenant_id" {
					t.Errorf("metadata carries %q; authority fields are top-level only", key)
				}
			}
			// The deadline rides exactly on the seams that own one, and its
			// VALUE is the deadline, not the transition instant: the
			// payment-signal seam ARMS Timer-B (48 hours out), while the
			// timer seams record the deadline that just fired.
			if tc.wantDeadlineKey == "" {
				for _, key := range []string{AuditKeyUnpaidHoldExpiresAt, AuditKeyPaidHoldExpiresAt} {
					if _, ok := md[key]; ok {
						t.Errorf("the seam carries %s, which it has no deadline for", key)
					}
				}
			} else {
				value, ok := md[tc.wantDeadlineKey]
				if !ok {
					t.Fatalf("the seam owes %s and does not carry it", tc.wantDeadlineKey)
				}
				text, isText := value.(string)
				if !isText {
					t.Fatalf("%s = %v (%T), want an RFC3339 string", tc.wantDeadlineKey, value, value)
				}
				if _, err := time.Parse(time.RFC3339, text); err != nil {
					t.Errorf("%s = %q, which is not RFC3339: %v", tc.wantDeadlineKey, text, err)
				}
				var wantInstant string
				if tc.seam == SeamPaymentSignalHeld {
					wantInstant = fixtureNow.Add(TimerBHoldExpiry).UTC().Format(time.RFC3339)
					if text == auditTimestampValue(fixtureNow) {
						t.Error("the payment seam recorded the transition instant as the hold deadline")
					}
				} else {
					wantInstant = auditTimestampValue(fixtureNow)
				}
				if text != wantInstant {
					t.Errorf("%s = %q, want the deadline %q", tc.wantDeadlineKey, text, wantInstant)
				}
			}
			// Actor rendering: user rows carry the tenant-local sub, service
			// rows the closed token, system rows nothing.
			switch {
			case tc.seam == SeamPaymentSignalHeld || tc.seam == SeamPaymentFailed:
				if params.Sub != serviceActorSub {
					t.Errorf("service sub = %q, want the closed token", params.Sub)
				}
			case tc.sub != "":
				if params.Sub != tc.sub {
					t.Errorf("sub = %q, want the tenant-local sub", params.Sub)
				}
			case params.Sub != "":
				t.Errorf("system sub = %q, want empty", params.Sub)
			}
		})
	}
}

// TestEmitterContract_AssembledKeysAreExactlyTheClosedSix pins the union of
// metadata keys the adapter forwards across every hooked seam (both row-F
// triggers included) to the closed set: tid, from/to_state, trigger, and the
// two timer deadline keys. A seventh key is a test failure here AND an
// emitter refusal in production (unknown-key-reject, no partial write), so
// the closed set cannot drift on one side only. The emission test above
// proves the same keys pass the REAL emitter — R-3 is landed, and this is
// the executable form of that fact from the booking side.
func TestEmitterContract_AssembledKeysAreExactlyTheClosedSix(t *testing.T) {
	tid, err := OpaqueTidForKid(fixtureKid)
	if err != nil {
		t.Fatalf("OpaqueTidForKid: %v", err)
	}
	union := map[string]struct{}{}
	collect := func(assembled AuditTransition) {
		t.Helper()
		params, err := TransitionParamsFor(assembled)
		if err != nil {
			t.Fatalf("TransitionParamsFor: %v", err)
		}
		for key := range params.Metadata {
			if !IsAuditMetadataKey(key) {
				t.Errorf("forwarded key %q is outside the closed enumeration", key)
			}
			if auditKeyIsForbidden(key) {
				t.Errorf("forwarded key %q is on the mirrored never-list", key)
			}
			union[key] = struct{}{}
		}
	}
	for seam, spec := range auditSeamSpecs {
		call := auditCall{
			seam: seam, bookingID: "bk-contract-union", scope: fixtureKid,
			from: spec.from, to: spec.to, at: fixtureNow, tid: tid,
		}
		if spec.actor == AuditActorUser {
			call.sub = "sub-contract"
		}
		assembled, err := auditTransitionFor(call)
		if err != nil {
			t.Fatalf("auditTransitionFor(%s): %v", seam, err)
		}
		collect(assembled)
	}
	for _, trigger := range []string{"payment_intent.payment_failed", "amount_mismatch"} {
		assembled, err := auditTransitionFor(auditCall{
			seam: SeamPaymentFailed, bookingID: "bk-contract-union",
			scope: fixtureKid, at: fixtureNow, rowFTrigger: trigger, tid: tid,
		})
		if err != nil {
			t.Fatalf("auditTransitionFor(row F): %v", err)
		}
		collect(assembled)
	}
	want := []string{
		AuditKeyTid, AuditKeyFromState, AuditKeyToState, AuditKeyTrigger,
		AuditKeyPaidHoldExpiresAt, AuditKeyUnpaidHoldExpiresAt,
	}
	if len(union) != len(want) {
		t.Fatalf("forwarded-key union = %v, want %v", keysOf(union), want)
	}
	for _, key := range want {
		if _, ok := union[key]; !ok {
			t.Fatalf("forwarded-key union = %v, want %v", keysOf(union), want)
		}
	}
	if !equalStrings(AuditAtKeys(), []string{
		AuditKeyPaidHoldExpiresAt,
		AuditKeySampleWindowEndAt, AuditKeySampleWindowStartAt, AuditKeySampledAt,
		AuditKeyUnpaidHoldExpiresAt,
	}) {
		t.Error("the closed *-at enumeration moved without updating the contract pin")
	}
}

func keysOf(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for key := range set {
		out = append(out, key)
	}
	return out
}

// TestOpaqueTidResolver_ShapeStabilityAndScope pins the production tid source:
// S4-4-shaped, stable per scope, distinct per tenant, fail-closed on empty,
// and incapable of returning a slug or a global sub (no sub enters it).
func TestOpaqueTidResolver_ShapeStabilityAndScope(t *testing.T) {
	shape := regexp.MustCompile(`^tid_[A-Za-z0-9]{16,128}$`)
	t.Run("the derived tid is S4-4-shaped and opaque", func(t *testing.T) {
		tid, err := OpaqueTidForKid(fixtureKid)
		if err != nil {
			t.Fatalf("OpaqueTidForKid: %v", err)
		}
		if !shape.MatchString(tid) {
			t.Errorf("tid = %q, want ^tid_[A-Za-z0-9]{16,128}$", tid)
		}
		if !IsOpaqueTid(tid) {
			t.Errorf("tid = %q is not opaque by the seam's own rule", tid)
		}
		if tid == fixtureKid {
			t.Error("the resolver returned the scope itself; a kid is slug-shaped and refused")
		}
	})
	t.Run("one scope always resolves to the same tid", func(t *testing.T) {
		first, err := OpaqueTidForKid(fixtureKid)
		if err != nil {
			t.Fatalf("OpaqueTidForKid: %v", err)
		}
		for i := 0; i < 5; i++ {
			again, err := OpaqueTidForKid(fixtureKid)
			if err != nil {
				t.Fatalf("OpaqueTidForKid: %v", err)
			}
			if again != first {
				t.Fatalf("tid moved between calls: %q vs %q", first, again)
			}
		}
	})
	t.Run("distinct scopes resolve to distinct tids", func(t *testing.T) {
		a, err := OpaqueTidForKid(fixtureKid)
		if err != nil {
			t.Fatalf("OpaqueTidForKid: %v", err)
		}
		b, err := OpaqueTidForKid(fixtureOtherKid)
		if err != nil {
			t.Fatalf("OpaqueTidForKid: %v", err)
		}
		if a == b {
			t.Error("two tenants share a tid; audit rows would misattribute")
		}
	})
	t.Run("an empty scope fails closed", func(t *testing.T) {
		for _, kid := range []string{"", "   "} {
			if _, err := OpaqueTidForKid(kid); !errors.Is(err, ErrAuditTidUnavailable) {
				t.Errorf("kid %q: err = %v, want ErrAuditTidUnavailable", kid, err)
			}
		}
		var r TidResolver = OpaqueTidResolver{}
		if _, err := r.TidForKid(t.Context(), ""); !errors.Is(err, ErrAuditTidUnavailable) {
			t.Errorf("TidForKid(empty): err = %v, want ErrAuditTidUnavailable", err)
		}
	})
	t.Run("the output cannot carry a global sub", func(t *testing.T) {
		// The resolver takes a scope and nothing else — there is no sub
		// parameter to leak. Asserted on the output anyway, so a future
		// signature change that smuggles identity in fails here.
		for _, kid := range []string{fixtureKid, "user@example.com", "550e8400-e29b-41d4-a716-446655440000"} {
			tid, err := OpaqueTidForKid(kid)
			if err != nil {
				t.Fatalf("OpaqueTidForKid(%q): %v", kid, err)
			}
			if !shape.MatchString(tid) {
				t.Errorf("tid = %q for kid %q, want the S4-4 shape", tid, kid)
			}
		}
	})
}

// TestSignedAdapter_FailsClosed pins the adapter's own refusals: a missing
// logger, a missing booking id, and a missing scope all return errors (which
// the seam turns into the `audit-sink-failed` / `audit-tid-unavailable`
// alerts) instead of emitting a partial record.
func TestSignedAdapter_FailsClosed(t *testing.T) {
	t.Run("a nil logger is a wiring fault, not a silent drop", func(t *testing.T) {
		var sink *SignedAuditTransitionSink
		if err := sink.RecordAuditTransition(AuditTransition{}); err == nil {
			t.Error("nil sink accepted a record")
		}
		sink = &SignedAuditTransitionSink{}
		if err := sink.RecordAuditTransition(AuditTransition{}); err == nil {
			t.Error("nil-logger sink accepted a record")
		}
	})
	t.Run("a record without a booking id or a scope is refused", func(t *testing.T) {
		logger := &emitterContractLogger{}
		sink := &SignedAuditTransitionSink{Logger: logger}
		tid, err := OpaqueTidForKid(fixtureKid)
		if err != nil {
			t.Fatalf("OpaqueTidForKid: %v", err)
		}
		if err := sink.RecordAuditTransition(AuditTransition{Kid: fixtureKid, TenantScope: tid}); err == nil {
			t.Error("booking-less record accepted")
		}
		if err := sink.RecordAuditTransition(AuditTransition{ResourceID: "bk-x", TenantScope: tid}); err == nil {
			t.Error("scopeless record accepted")
		}
		if len(logger.calls) != 0 {
			t.Errorf("refused records produced %d Log calls", len(logger.calls))
		}
	})
	t.Run("an emitter refusal surfaces as an error", func(t *testing.T) {
		// A failing logger stands in for any downstream refusal (a signing
		// outage, a shed store): the adapter reports it so the seam alerts,
		// and the transition that already landed is untouched.
		logger := &emitterContractLogger{fail: errors.New("boom")}
		sink := &SignedAuditTransitionSink{Logger: logger}
		tid, err := OpaqueTidForKid(fixtureKid)
		if err != nil {
			t.Fatalf("OpaqueTidForKid: %v", err)
		}
		assembled, err := auditTransitionFor(auditCall{
			seam: SeamConsumerCancel, bookingID: "bk-refused",
			scope: fixtureKid, from: StatusPending, to: StatusCancelled,
			at: fixtureNow, sub: "sub-consumer-alpha", tid: tid,
		})
		if err != nil {
			t.Fatalf("auditTransitionFor: %v", err)
		}
		if err := sink.RecordAuditTransition(assembled); err == nil {
			t.Error("a refused Log call returned nil")
		}
	})
}

// equalStrings lives in audit_meta_keys_test.go and is reused here: the
// closed-set pins compare sorted slices element-wise in both files.
