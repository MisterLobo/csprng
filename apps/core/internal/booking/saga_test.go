package booking

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// Hermetic tests for the creation saga's domain layer (saga.go +
// saga_store.go). No Temporal, no database, no wall clock: the timers'
// Temporal-level behaviour lives in timer_workflow_test.go, and the durable
// adapter in bun_store_test.go.
//
// The shared fixture builds the saga over MemoryStore with every seam
// visible, because most of what is worth proving here is about WHICH seam
// was touched and how many times: a refund that happened once, an event
// that was emitted, a port that was never called.

type sagaFixture struct {
	t     *testing.T
	saga  *SagaService
	store *MemoryStore
	// refunds records every RefundRequest the saga issued, in order.
	refunds []RefundRequest
	// refundErr, when set, makes every refund fail.
	refundErr error
	// refundReceipt overrides the receipt shape (for the mismatch cases).
	refundReceipt *RefundReceipt
	events        *RecordingEventSink
	eventErr      error
	alerts        *recordingAlert
	// slotCalls counts the ADVISORY availability reads.
	slotCalls int
	// slotAvailable, when set, overrides the advisory read.
	slotAvailable *bool
	slotErr       error
}

func newSagaFixture(t *testing.T) *sagaFixture {
	t.Helper()
	f := &sagaFixture{t: t, store: NewMemoryStore(), events: &RecordingEventSink{}, alerts: &recordingAlert{}}
	f.store.PutProvider(ProviderRef{ID: fixtureProvider, OrgID: fixtureOrg, Active: true})
	f.store.PutDeposit("deposit-none", Money{})
	f.saga = NewSagaService(
		f.store,
		WithSagaClock(func() time.Time { return fixtureNow }),
		WithPaymentPort(RefundPortFunc(f.refund)),
		WithBookingEventSink(f.sink()),
		WithSagaAlertSink(f.alerts),
		WithSlotChecker(SlotCheckerFunc(f.checkSlot)),
	)
	return f
}

// refund is the fake payment port. It records the request and answers with
// the requested amount unless a test overrode the receipt or set an error.
func (f *sagaFixture) refund(_ context.Context, req RefundRequest) (RefundReceipt, error) {
	f.refunds = append(f.refunds, req)
	if f.refundErr != nil {
		return RefundReceipt{}, f.refundErr
	}
	if f.refundReceipt != nil {
		return *f.refundReceipt, nil
	}
	return RefundReceipt{
		RefundID: "re_" + req.BookingID,
		Amount:   req.Amount,
		Applied:  true,
	}, nil
}

// sink is the fake event sink, wired through a func so a test can flip the
// sink error after construction.
func (f *sagaFixture) sink() BookingEventSink {
	return EmitBookingEventFunc(func(_ context.Context, ev BookingEvent) error {
		if f.eventErr != nil {
			return f.eventErr
		}
		return f.events.EmitBookingEvent(context.Background(), ev)
	})
}

// checkSlot is the injected advisory availability check.
func (f *sagaFixture) checkSlot(_ context.Context, ref SlotRef) (SlotOutcome, error) {
	f.slotCalls++
	if f.slotErr != nil {
		return SlotOutcomeUnspecified, f.slotErr
	}
	if f.slotAvailable != nil {
		if *f.slotAvailable {
			return SlotOutcomeAvailable, nil
		}
		return SlotOutcomeOccupied, nil
	}
	_, found, err := f.store.FindSlotConflict(context.Background(), ref.TenantScope, ref.ProviderID, ref.Start, ref.End)
	if err != nil {
		return SlotOutcomeUnspecified, err
	}
	if found {
		return SlotOutcomeOccupied, nil
	}
	return SlotOutcomeAvailable, nil
}

// args builds a valid CreationArgs for the fixture's consumer/provider.
func (f *sagaFixture) args() CreationArgs {
	f.t.Helper()
	token, err := NewIdempotencyToken()
	if err != nil {
		f.t.Fatalf("NewIdempotencyToken: %v", err)
	}
	return CreationArgs{
		TenantScope:      fixtureKid,
		BookingID:        NewBookingID(),
		ProviderID:       fixtureProvider,
		ConsumerID:       fixtureConsumer,
		CreatedBy:        "sub-consumer-alpha",
		SlotStart:        fixtureNow.Add(24 * time.Hour),
		SlotEnd:          fixtureNow.Add(25 * time.Hour),
		IdempotencyToken: token,
		MaxSlotDuration:  4 * time.Hour,
	}
}

// reserve drives steps 1-3 and fails the test if the reservation does not
// land, returning the args used so a test can keep driving the saga.
func (f *sagaFixture) reserve() CreationArgs {
	f.t.Helper()
	in := f.args()
	res, err := f.saga.ReserveSlot(f.t.Context(), in)
	if err != nil {
		f.t.Fatalf("ReserveSlot: %v", err)
	}
	if !res.SlotHeld {
		f.t.Fatalf("ReserveSlot did not take the slot lock: %+v", res)
	}
	return in
}

// ref builds an expiry reference for a booking.
func (f *sagaFixture) ref(in CreationArgs, firedAt time.Time) BookingRef {
	return BookingRef{TenantScope: in.TenantScope, BookingID: in.BookingID, FiredAt: firedAt}
}

// hold drives a reservation all the way to HELD through the CONFLICT-1
// payment seam — never through a direct state write, because there is no
// direct write available and that is the point.
func (f *sagaFixture) hold(t *testing.T) CreationArgs {
	t.Helper()
	in := f.reserve()
	f.store.PutDeposit(in.BookingID, Money{AmountMinor: 5000, Currency: "EUR"})
	verifier, err := NewHMACVerifier([]byte(fixtureSecret))
	if err != nil {
		t.Fatalf("NewHMACVerifier: %v", err)
	}
	svc := NewService(f.store, WithClock(func() time.Time { return fixtureNow }), WithSignatureVerifier(verifier))
	body := paymentBody(in.BookingID, 5000, "EUR")
	outcome, apiErr := svc.ApplyPaymentSignal(f.t.Context(), in.TenantScope, PaymentSignal{
		EventID:         "evt_" + in.BookingID,
		EventType:       EventPaymentIntentSucceeded,
		BookingID:       in.BookingID,
		AmountMinor:     5000,
		Currency:        "EUR",
		EventTime:       fixtureNow,
		RawBody:         body,
		SignatureHeader: verifier.Sign(body, fixtureNow),
	})
	if apiErr != nil {
		t.Fatalf("ApplyPaymentSignal: %v", apiErr)
	}
	if !outcome.Applied {
		t.Fatalf("payment signal did not apply: %+v", outcome)
	}
	return in
}

// ---------------------------------------------------------------------------
// Boundary validation and the Temporal payload rule (A2 / CONFLICT-2)
// ---------------------------------------------------------------------------

// TestCreationArgs_CarryOpaqueIDsOnly is the structural half of CONFLICT-2.
// §3.1's pseudo-code structs are illustrative plaintext debt (A2), so the
// type that crosses Temporal is walked by reflection and must contain only
// opaque references, a time window, and a duration: no struct, no slice, no
// map, and no field whose name reads like PII. A future "just add the email
// so the notification can address it" fails here.
func TestCreationArgs_CarryOpaqueIDsOnly(t *testing.T) {
	t.Run("no container or blob fields", func(t *testing.T) {
		typ := reflect.TypeOf(CreationArgs{})
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			switch field.Type {
			case reflect.TypeOf(time.Time{}):
				continue // the slot window; not a container
			}
			switch field.Type.Kind() {
			case reflect.String:
			case reflect.Int64:
			default:
				t.Errorf("CreationArgs.%s is %s; Temporal args carry opaque scalars only", field.Name, field.Type)
			}
		}
	})

	t.Run("no pii-shaped field names", func(t *testing.T) {
		// The Phase-0 PII column home is TBD and owned by the TKT-125
		// Phase-0 builder, so this list is a DENYLIST of shapes a PII
		// field would take, not an anticipation of the columns.
		deny := []string{
			"email", "phone", "name", "address", "birth", "dob", "ssn",
			"national", "idcard", "id_card", "display", "title", "nickname",
			"contact", "note", "message", "bio", "gender", "locale",
			// "token" is NOT denied: IdempotencyToken is an opaque
			// client-generated value validated by its own shape rules.
			// What must never cross is a secret or key MATERIAL.
			"secret", "password", "passphrase", "key_material", "raw_body", "body",
		}
		for _, bound := range temporalBoundTypes() {
			typ := reflect.TypeOf(bound)
			for i := 0; i < typ.NumField(); i++ {
				name := strings.ToLower(typ.Field(i).Name)
				for _, bad := range deny {
					if strings.Contains(name, bad) {
						t.Errorf("%s.%s looks like a PII or secret-material field",
							typ.Name(), typ.Field(i).Name)
					}
				}
			}
		}
	})

	t.Run("every temporal payload field is a known name", func(t *testing.T) {
		// An allowlist, so a new field is a deliberate act rather than a
		// side effect of struct reuse.
		allowed := map[string]bool{
			"TenantScope": true, "BookingID": true, "ProviderID": true,
			"ConsumerID": true, "CreatedBy": true, "SlotStart": true,
			"SlotEnd": true, "IdempotencyToken": true, "MaxSlotDuration": true,
			"TimerADelay": true, "TimerBDelay": true,
			"TenantScope2": true, "TimerID": true, "FiredAt": true,
			"EventID": true, "Exists": true, "Status": true, "BookingID2": true,
			"Available": true, "ConflictBookingID": true, "Deduplicated": true,
			"SlotHeld": true, "SlotReleased": true, "Refunded": true,
			"RefundID": true, "EventEmitted": true, "EventPending": true,
			"Expired": true, "AlreadyTerminal": true, "From": true, "To": true,
			"Skipped": true, "Compensated": true, "Absent": true,
			"DepositKnown": true,
			"Outcome":      true,
		}
		for _, bound := range temporalBoundTypes() {
			typ := reflect.TypeOf(bound)
			for i := 0; i < typ.NumField(); i++ {
				name := typ.Field(i).Name
				if !allowed[name] {
					t.Errorf("%s.%s is not on the Temporal payload allowlist", typ.Name(), name)
				}
			}
		}
	})
}

// TestCreationArgsValidate_RejectsNegativeTimerOverride pins R9's negative
// boundary: the two optional timer overrides may be zero (production
// constants) or positive (dev), never negative. A zero-valued override is
// accepted so production args stay unchanged.
func TestCreationArgsValidate_RejectsNegativeTimerOverride(t *testing.T) {
	f := newSagaFixture(t)
	for _, tc := range []struct {
		name   string
		mutate func(*CreationArgs)
	}{
		{"timer A negative", func(in *CreationArgs) { in.TimerADelay = -time.Second }},
		{"timer B negative", func(in *CreationArgs) { in.TimerBDelay = -time.Second }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := f.args()
			tc.mutate(&in)
			if err := in.Validate(); err == nil {
				t.Fatalf("Validate accepted a negative timer override: %+v", in)
			}
		})
	}
	base := f.args()
	if err := base.Validate(); err != nil {
		t.Fatalf("Validate rejected zero-valued overrides: %v", err)
	}
	base.TimerADelay, base.TimerBDelay = time.Second, time.Second
	if err := base.Validate(); err != nil {
		t.Fatalf("Validate rejected positive overrides: %v", err)
	}
}

// temporalBoundTypes is the registry of every type that crosses a Temporal
// boundary in this slice: the workflow arg, each activity's arg, and each
// activity's result. Adding a Temporal-bound type means adding it here,
// which is the reviewable act the allowlist test depends on.
func temporalBoundTypes() []any {
	return []any{
		CreationArgs{}, BookingRef{},
		IdempotencyOutcome{}, SlotCheck{}, Reservation{}, Expiry{},
		Compensation{}, HoldState{},
		PaymentVerifiedSignal{}, HoldResolvedSignal{},
	}
}

func TestCreationArgsValidate(t *testing.T) {
	base := func() CreationArgs {
		token, err := NewIdempotencyToken()
		if err != nil {
			t.Fatalf("NewIdempotencyToken: %v", err)
		}
		return CreationArgs{
			TenantScope:      fixtureKid,
			BookingID:        NewBookingID(),
			ProviderID:       fixtureProvider,
			ConsumerID:       fixtureConsumer,
			CreatedBy:        "sub-consumer-alpha",
			SlotStart:        fixtureNow,
			SlotEnd:          fixtureNow.Add(time.Hour),
			IdempotencyToken: token,
			MaxSlotDuration:  2 * time.Hour,
		}
	}
	if err := base().Validate(); err != nil {
		t.Fatalf("valid args rejected: %v", err)
	}

	cases := []struct {
		name    string
		mutate  func(*CreationArgs)
		wantErr string
	}{
		{"empty tenant scope", func(a *CreationArgs) { a.TenantScope = "" }, "tenant scope is empty"},
		{"tenant scope with the id separator", func(a *CreationArgs) { a.TenantScope = "tid:alpha" }, "invalid character"},
		{"tenant scope that is a hostname", func(a *CreationArgs) { a.TenantScope = "alpha.example.com" }, "invalid character"},
		{"tenant scope that is an email", func(a *CreationArgs) { a.TenantScope = "a@b.com" }, "invalid character"},
		{"tenant scope with a path", func(a *CreationArgs) { a.TenantScope = "../../etc" }, "invalid character"},
		{"tenant scope too long", func(a *CreationArgs) { a.TenantScope = strings.Repeat("a", 65) }, "exceeds 64 bytes"},
		{"booking id that is not a uuid", func(a *CreationArgs) { a.BookingID = "booking-1" }, "must be a uuid"},
		{"empty provider id", func(a *CreationArgs) { a.ProviderID = "" }, "provider id is empty"},
		{"provider id with a separator", func(a *CreationArgs) { a.ProviderID = "prov:1" }, "invalid character"},
		{"empty created by", func(a *CreationArgs) { a.CreatedBy = "" }, "created-by is empty"},
		{"zero slot start", func(a *CreationArgs) { a.SlotStart = time.Time{} }, "slot start and end are required"},
		{"reversed window", func(a *CreationArgs) { a.SlotEnd = a.SlotStart.Add(-time.Minute) }, "must be after"},
		{"unbounded duration", func(a *CreationArgs) { a.MaxSlotDuration = 0 }, "maximum slot duration bound is required"},
		{"window beyond the bound", func(a *CreationArgs) { a.SlotEnd = a.SlotStart.Add(9 * time.Hour) }, "exceeds the maximum bookable duration"},
		{"short idempotency token", func(a *CreationArgs) { a.IdempotencyToken = "abc" }, "must be 16-128 characters"},
		{"identity-shaped token", func(a *CreationArgs) { a.IdempotencyToken = "someone@example.com" }, "outside [A-Za-z0-9_-]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base()
			tc.mutate(&in)
			err := in.Validate()
			if err == nil {
				t.Fatalf("Validate accepted %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate error = %v, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Step 1: idempotency check
// ---------------------------------------------------------------------------

func TestSagaCheckIdempotency(t *testing.T) {
	t.Run("first create reports no existing row", func(t *testing.T) {
		f := newSagaFixture(t)
		out, err := f.saga.CheckIdempotency(t.Context(), f.args())
		if err != nil {
			t.Fatalf("CheckIdempotency: %v", err)
		}
		if out.Exists || out.BookingID != "" {
			t.Fatalf("fresh create reported an existing row: %+v", out)
		}
	})

	t.Run("a repeat create resolves to the original row", func(t *testing.T) {
		f := newSagaFixture(t)
		first := f.reserve()
		replay := f.args()
		replay.IdempotencyToken = first.IdempotencyToken
		replay.BookingID = NewBookingID() // a retry mints a new id; the key is the identity
		out, err := f.saga.CheckIdempotency(t.Context(), replay)
		if err != nil {
			t.Fatalf("CheckIdempotency: %v", err)
		}
		if !out.Exists || out.BookingID != first.BookingID {
			t.Fatalf("replay did not resolve to the original: %+v (want %s)", out, first.BookingID)
		}
		if out.Status != StatusPending {
			t.Fatalf("replay status = %s, want PENDING", out.Status)
		}
		if f.store.Count() != 1 {
			t.Fatalf("a replay created a second row: %d rows", f.store.Count())
		}
	})

	t.Run("another consumer's token is not a replay", func(t *testing.T) {
		f := newSagaFixture(t)
		first := f.reserve()
		other := f.args()
		other.ConsumerID = fixtureConsumer2
		other.CreatedBy = "sub-consumer-beta"
		other.IdempotencyToken = first.IdempotencyToken
		other.BookingID = NewBookingID()
		if _, err := f.saga.CheckIdempotency(t.Context(), other); !errors.Is(err, ErrIdempotencyKeyOwnedByOtherCaller) {
			t.Fatalf("another consumer's token resolved to %s's row: %v", fixtureConsumer, err)
		}
		if first.BookingID == "" {
			t.Fatal("fixture did not reserve")
		}
	})

	t.Run("the same token in another tenant is a different key", func(t *testing.T) {
		f := newSagaFixture(t)
		shared := f.args()
		if _, err := f.saga.ReserveSlot(t.Context(), shared); err != nil {
			t.Fatalf("ReserveSlot: %v", err)
		}
		otherTenant := f.args()
		otherTenant.TenantScope = fixtureOtherKid
		otherTenant.IdempotencyToken = shared.IdempotencyToken
		otherTenant.BookingID = NewBookingID()
		out, err := f.saga.CheckIdempotency(t.Context(), otherTenant)
		if err != nil {
			t.Fatalf("CheckIdempotency: %v", err)
		}
		if out.Exists {
			t.Fatalf("a namespaced key crossed tenants: %+v", out)
		}
	})
}

// ---------------------------------------------------------------------------
// Step 2: slot validation (advisory)
// ---------------------------------------------------------------------------

func TestSagaValidateSlot(t *testing.T) {
	t.Run("a free slot is available", func(t *testing.T) {
		f := newSagaFixture(t)
		out, err := f.saga.ValidateSlot(t.Context(), f.args())
		if err != nil || !out.Available {
			t.Fatalf("ValidateSlot = %+v, %v; want available", out, err)
		}
		if f.store.Count() != 0 {
			t.Fatal("the advisory check wrote a row")
		}
	})

	t.Run("an occupied slot is refused without writing", func(t *testing.T) {
		f := newSagaFixture(t)
		holder := f.reserve()
		taken := f.args()
		taken.IdempotencyToken = mustToken(t)
		_, err := f.saga.ValidateSlot(t.Context(), taken)
		if !errors.Is(err, ErrSlotUnavailable) {
			t.Fatalf("ValidateSlot error = %v, want ErrSlotUnavailable", err)
		}
		if f.store.Count() != 1 {
			t.Fatalf("a refused slot check created a row: %d rows", f.store.Count())
		}
		_ = holder
	})

	t.Run("back-to-back windows do not conflict", func(t *testing.T) {
		f := newSagaFixture(t)
		first := f.args()
		if _, err := f.saga.ReserveSlot(t.Context(), first); err != nil {
			t.Fatalf("ReserveSlot: %v", err)
		}
		adjacent := f.args()
		adjacent.IdempotencyToken = mustToken(t)
		adjacent.BookingID = NewBookingID()
		adjacent.SlotStart = first.SlotEnd
		adjacent.SlotEnd = first.SlotEnd.Add(time.Hour)
		out, err := f.saga.ValidateSlot(t.Context(), adjacent)
		if err != nil || !out.Available {
			t.Fatalf("adjacent window = %+v, %v; want available (half-open overlap)", out, err)
		}
	})

	t.Run("a store failure is not reported as unavailable", func(t *testing.T) {
		f := newSagaFixture(t)
		f.slotErr = errors.New("slot store is down")
		if _, err := f.saga.ValidateSlot(t.Context(), f.args()); err == nil || errors.Is(err, ErrSlotUnavailable) {
			t.Fatalf("a store failure was reported as an occupied slot: %v", err)
		}
	})
}

func mustToken(t *testing.T) string {
	t.Helper()
	token, err := NewIdempotencyToken()
	if err != nil {
		t.Fatalf("NewIdempotencyToken: %v", err)
	}
	return token
}

// ---------------------------------------------------------------------------
// Steps 3+4: atomic PENDING record + single-winner soft-lock
// ---------------------------------------------------------------------------

func TestSagaReserveSlotElectsOneWinner(t *testing.T) {
	f := newSagaFixture(t)

	// Racers for ONE window at ONE provider: the even ones share consumer
	// alpha's token (so a second one dedupes onto the first), the odd ones
	// are consumer beta with its own token. Every racer wants the same
	// slot, so at most one row may exist and at most one caller may hold
	// the lock.
	alpha := f.args()
	beta := f.args()
	beta.ConsumerID = fixtureConsumer2
	beta.CreatedBy = "sub-consumer-beta"

	const racers = 8
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		winners = map[string]Reservation{}
		dedupes []Reservation
		losers  int
	)
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			in := alpha
			if i%2 == 1 {
				in = beta
			}
			res, err := f.saga.ReserveSlot(context.Background(), in)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil && res.SlotHeld:
				winners[res.BookingID] = res
			case err == nil && res.Deduplicated:
				dedupes = append(dedupes, res)
			case errors.Is(err, ErrSlotUnavailable):
				losers++
			default:
				t.Errorf("racer %d: unexpected outcome %+v, %v", i, res, err)
			}
		}(i)
	}
	wg.Wait()

	if len(winners) != 1 {
		t.Fatalf("%d winners for one slot: %v", len(winners), winners)
	}
	if got := f.store.Count(); got != 1 {
		t.Fatalf("%d rows exist for one slot; the soft-lock elected more than one winner", got)
	}
	winnerID := reservationID(winners)
	if winnerID == "" {
		t.Fatal("the winner's reservation carried no booking id")
	}
	// A dedupe must resolve onto the SAME row: two rows for one logical
	// create is the double-submit bug the idempotency key exists to stop.
	for _, d := range dedupes {
		if d.BookingID != winnerID {
			t.Fatalf("a dedupe resolved to %s while the winner is %s", d.BookingID, winnerID)
		}
		if d.SlotHeld {
			t.Fatalf("a dedupe claimed the slot lock: %+v", d)
		}
	}
	// Every racer either won, deduped onto the winner, or was told the slot
	// was taken — and the losers own nothing: one row, and it is the
	// winner's.
	if _, found, err := f.store.FindSlotConflict(t.Context(), fixtureKid, fixtureProvider, alpha.SlotStart, alpha.SlotEnd); err != nil || !found {
		t.Fatalf("the winner's row does not occupy the slot: found=%v err=%v", found, err)
	}
	_ = losers
}

// reservationID returns the single winner's booking id from the winner map.
func reservationID(winners map[string]Reservation) string {
	for id := range winners {
		return id
	}
	return ""
}

func TestSagaReserveSlotDedupe(t *testing.T) {
	f := newSagaFixture(t)
	first := f.reserve()

	replay := f.args()
	replay.IdempotencyToken = first.IdempotencyToken
	replay.BookingID = NewBookingID()
	res, err := f.saga.ReserveSlot(t.Context(), replay)
	if err != nil {
		t.Fatalf("ReserveSlot replay: %v", err)
	}
	if !res.Deduplicated || res.BookingID != first.BookingID || res.SlotHeld {
		t.Fatalf("replay outcome = %+v, want a dedupe onto %s with no new lock", res, first.BookingID)
	}
	if f.store.Count() != 1 {
		t.Fatalf("a replay wrote a second row: %d rows", f.store.Count())
	}
}

func TestSagaReserveSlotRefusesUnbookableTarget(t *testing.T) {
	f := newSagaFixture(t)
	f.store.PutProvider(ProviderRef{ID: fixtureInactive, OrgID: fixtureOrg, Active: false})
	for _, providerID := range []string{fixtureInactive, "prov-unknown"} {
		in := f.args()
		in.ProviderID = providerID
		in.IdempotencyToken = mustToken(t)
		if _, err := f.saga.ReserveSlot(t.Context(), in); !errors.Is(err, ErrTargetProviderUnavailable) {
			t.Fatalf("provider %s: ReserveSlot error = %v, want ErrTargetProviderUnavailable", providerID, err)
		}
	}
	if f.store.Count() != 0 {
		t.Fatalf("an unbookable target wrote a row: %d rows", f.store.Count())
	}
}

// ---------------------------------------------------------------------------
// Timer-A's compensation (no refund) — domain level
// ---------------------------------------------------------------------------

func TestSagaExpirePendingReleasesSlotWithoutRefund(t *testing.T) {
	f := newSagaFixture(t)
	in := f.reserve()
	firedAt := fixtureNow.Add(TimerAPendingExpiry)

	out, err := f.saga.ExpirePending(t.Context(), f.ref(in, firedAt))
	if err != nil {
		t.Fatalf("ExpirePending: %v", err)
	}
	if !out.Expired || out.From != StatusPending || out.To != StatusExpired {
		t.Fatalf("outcome = %+v, want PENDING -> EXPIRED", out)
	}
	if !out.SlotReleased {
		t.Fatal("EXPIRED must not occupy the slot")
	}
	if len(f.refunds) != 0 {
		t.Fatalf("Timer-A issued %d refunds; a PENDING booking holds no captured funds", len(f.refunds))
	}
	if out.Refunded || out.RefundID != "" {
		t.Fatalf("Timer-A reported a refund: %+v", out)
	}
	if !out.EventEmitted || out.EventPending {
		t.Fatalf("Timer-A event state = emitted:%v pending:%v", out.EventEmitted, out.EventPending)
	}
	if got := f.events.Types(); len(got) != 1 || got[0] != EventBookingExpired {
		t.Fatalf("events = %v, want one %s", got, EventBookingExpired)
	}
	ev := f.events.Events[0]
	if ev.Reason != ReasonPendingExpiry || ev.Refunded || ev.TenantScope != fixtureKid {
		t.Fatalf("expiry event = %+v", ev)
	}
	if ev.EventID != BookingExpiredEventID(in.BookingID) {
		t.Fatalf("event id = %q, want %q", ev.EventID, BookingExpiredEventID(in.BookingID))
	}

	// The slot is bookable again: the advisory read now finds no occupant.
	outcome, err := f.checkSlot(t.Context(), SlotRef{
		TenantScope: fixtureKid, ProviderID: fixtureProvider,
		Start: in.SlotStart, End: in.SlotEnd,
	})
	if err != nil || outcome != SlotOutcomeAvailable {
		t.Fatalf("slot still occupied after expiry: outcome=%v err=%v", outcome, err)
	}
	// And the state machine says the same thing.
	rec, ok := f.store.Row(in.BookingID)
	if !ok || rec.Status != StatusExpired || rec.Status.OccupiesSlot() {
		t.Fatalf("row = %+v, want EXPIRED and not occupying", rec)
	}
}

func TestSagaExpirePendingIsIdempotent(t *testing.T) {
	f := newSagaFixture(t)
	in := f.reserve()
	firedAt := fixtureNow.Add(TimerAPendingExpiry)

	if _, err := f.saga.ExpirePending(t.Context(), f.ref(in, firedAt)); err != nil {
		t.Fatalf("ExpirePending: %v", err)
	}
	second, err := f.saga.ExpirePending(t.Context(), f.ref(in, firedAt.Add(time.Minute)))
	if err != nil {
		t.Fatalf("ExpirePending retry: %v", err)
	}
	if !second.AlreadyTerminal || second.Expired {
		t.Fatalf("a retry re-expired: %+v", second)
	}
	if !second.SlotReleased {
		t.Fatal("the retry lost the slot-release report")
	}
	if len(f.refunds) != 0 {
		t.Fatalf("a Timer-A retry issued %d refunds", len(f.refunds))
	}
}

func TestSagaExpirePendingSkipsTerminalStates(t *testing.T) {
	f := newSagaFixture(t)
	in := f.reserve()
	if _, err := f.saga.CompensatePending(t.Context(), f.ref(in, fixtureNow)); err != nil {
		t.Fatalf("CompensatePending: %v", err)
	}
	out, err := f.saga.ExpirePending(t.Context(), f.ref(in, fixtureNow.Add(TimerAPendingExpiry)))
	if err != nil {
		t.Fatalf("ExpirePending: %v", err)
	}
	if out.Expired {
		t.Fatal("expiry overwrote a terminal state")
	}
	if out.Skipped == "" {
		t.Fatalf("the skip was not reported: %+v", out)
	}
	if len(f.events.Events) != 1 || f.events.Events[0].Type != EventBookingCancelled {
		t.Fatalf("expiry emitted an event for a skipped transition: %v", f.events.Types())
	}
}

// ---------------------------------------------------------------------------
// Timer-B's compensation (full refund) — domain level
// ---------------------------------------------------------------------------

func TestSagaExpireHoldRefundsThroughThePort(t *testing.T) {
	f := newSagaFixture(t)
	in := f.hold(t)
	firedAt := fixtureNow.Add(TimerBHoldExpiry)

	out, err := f.saga.ExpireHold(t.Context(), f.ref(in, firedAt))
	if err != nil {
		t.Fatalf("ExpireHold: %v", err)
	}
	if !out.Expired || out.From != StatusHeld || out.To != StatusExpired {
		t.Fatalf("outcome = %+v, want HELD -> EXPIRED", out)
	}
	if !out.Refunded || out.RefundID == "" {
		t.Fatalf("Timer-B did not report a refund: %+v", out)
	}
	if !out.SlotReleased {
		t.Fatal("EXPIRED must not occupy the slot")
	}
	if len(f.refunds) != 1 {
		t.Fatalf("refund calls = %d, want exactly 1", len(f.refunds))
	}
	req := f.refunds[0]
	if req.Amount.AmountMinor != 5000 || req.Amount.Currency != "EUR" {
		t.Fatalf("refund amount = %+v, want the full 5000 EUR-cent deposit", req.Amount)
	}
	if req.IdempotencyKey != RefundIdempotencyKey(in.BookingID) {
		t.Fatalf("refund idempotency key = %q, want %q", req.IdempotencyKey, RefundIdempotencyKey(in.BookingID))
	}
	if req.Reason != ReasonHoldExpiry || req.TenantScope != fixtureKid {
		t.Fatalf("refund request = %+v", req)
	}
	if got := f.events.Types(); len(got) != 1 || got[0] != EventBookingExpired {
		t.Fatalf("events = %v, want one %s", got, EventBookingExpired)
	}
	ev := f.events.Events[0]
	if !ev.Refunded || ev.Reason != ReasonHoldExpiry || !ev.SlotReleased {
		t.Fatalf("expiry event = %+v, want refunded + hold-expiry", ev)
	}
}

func TestSagaExpireHoldRefusesWithoutAPaymentPort(t *testing.T) {
	f := newSagaFixture(t)
	in := f.hold(t)
	// A saga with no money seam at all: the expiry must refuse rather than
	// expire a paid booking whose refund nobody issued.
	bare := NewSagaService(f.store,
		WithSagaClock(func() time.Time { return fixtureNow }),
		WithBookingEventSink(f.sink()),
	)
	if _, err := bare.ExpireHold(t.Context(), f.ref(in, fixtureNow.Add(TimerBHoldExpiry))); !errors.Is(err, ErrRefundPortUnavailable) {
		t.Fatalf("ExpireHold without a port = %v, want ErrRefundPortUnavailable", err)
	}
	rec, ok := f.store.Row(in.BookingID)
	if !ok || rec.Status != StatusHeld {
		t.Fatalf("row = %+v, want it still HELD", rec)
	}
	if len(f.events.Events) != 0 {
		t.Fatalf("a refused hold expiry emitted %v", f.events.Types())
	}
}

func TestSagaExpireHoldKeepsTheHoldWhenTheRefundFails(t *testing.T) {
	f := newSagaFixture(t)
	in := f.hold(t)
	f.refundErr = errors.New("payment provider is unreachable")

	if _, err := f.saga.ExpireHold(t.Context(), f.ref(in, fixtureNow.Add(TimerBHoldExpiry))); err == nil {
		t.Fatal("ExpireHold reported success after a failed refund")
	}
	rec, ok := f.store.Row(in.BookingID)
	if !ok || rec.Status != StatusHeld || !rec.Status.OccupiesSlot() {
		t.Fatalf("row = %+v, want it still HELD and holding its slot", rec)
	}
	if len(f.events.Events) != 0 {
		t.Fatalf("a failed refund emitted an expiry event: %v", f.events.Types())
	}
	if !containsReason(f.alerts.reasons, "refund-failed") {
		t.Fatalf("alerts = %v, want a refund-failed notice", f.alerts.reasons)
	}
}

func TestSagaExpireHoldRefusesAnUnknownDeposit(t *testing.T) {
	t.Run("a booking that is not HELD is skipped, not refunded", func(t *testing.T) {
		f := newSagaFixture(t)
		in := f.reserve()
		out, err := f.saga.ExpireHold(t.Context(), f.ref(in, fixtureNow.Add(TimerBHoldExpiry)))
		if err != nil {
			t.Fatalf("ExpireHold on a PENDING booking: %v", err)
		}
		if out.Expired || out.Refunded || out.Skipped == "" {
			t.Fatalf("outcome = %+v, want a reported skip", out)
		}
		if len(f.refunds) != 0 {
			t.Fatalf("a refund was attempted for a booking that is not HELD: %d calls", len(f.refunds))
		}
	})

	t.Run("a HELD booking with no deposit expectation refuses", func(t *testing.T) {
		f := newSagaFixture(t)
		held := f.hold(t)
		// Drop the expectation the CONFLICT-1 path needed: the refund
		// amount is now unknown, and guessing it is exactly the fail-open
		// A1 forbids.
		f.store.deposits = map[string]Money{}
		if _, err := f.saga.ExpireHold(t.Context(), f.ref(held, fixtureNow.Add(TimerBHoldExpiry))); !errors.Is(err, ErrDepositUnknown) {
			t.Fatalf("ExpireHold = %v, want ErrDepositUnknown", err)
		}
		if len(f.refunds) != 0 {
			t.Fatalf("a refund was attempted without a known amount: %d calls", len(f.refunds))
		}
		rec, _ := f.store.Row(held.BookingID)
		if rec.Status != StatusHeld {
			t.Fatalf("row = %s, want it still HELD", rec.Status)
		}
		if !containsReason(f.alerts.reasons, "deposit-expectation-unknown") {
			t.Fatalf("alerts = %v", f.alerts.reasons)
		}
	})
}

func TestSagaExpireHoldRefusesAMismatchedRefund(t *testing.T) {
	f := newSagaFixture(t)
	in := f.hold(t)
	f.refundReceipt = &RefundReceipt{
		RefundID: "re_partial",
		Amount:   Money{AmountMinor: 100, Currency: "EUR"},
		Applied:  true,
	}
	if _, err := f.saga.ExpireHold(t.Context(), f.ref(in, fixtureNow.Add(TimerBHoldExpiry))); !errors.Is(err, ErrRefundAmountMismatch) {
		t.Fatalf("ExpireHold = %v, want ErrRefundAmountMismatch", err)
	}
	rec, ok := f.store.Row(in.BookingID)
	if !ok || rec.Status != StatusHeld {
		t.Fatalf("row = %+v, want it still HELD after a partial refund", rec)
	}
	if !containsReason(f.alerts.reasons, "refund-amount-mismatch") {
		t.Fatalf("alerts = %v", f.alerts.reasons)
	}
}

func TestSagaExpireHoldIsIdempotent(t *testing.T) {
	f := newSagaFixture(t)
	in := f.hold(t)
	firedAt := fixtureNow.Add(TimerBHoldExpiry)

	if _, err := f.saga.ExpireHold(t.Context(), f.ref(in, firedAt)); err != nil {
		t.Fatalf("ExpireHold: %v", err)
	}
	again, err := f.saga.ExpireHold(t.Context(), f.ref(in, firedAt.Add(time.Minute)))
	if err != nil {
		t.Fatalf("ExpireHold retry: %v", err)
	}
	if !again.AlreadyTerminal || again.Expired {
		t.Fatalf("a retry re-expired a hold: %+v", again)
	}
	// The pre-read refuses a second refund before the port is reached: the
	// row is EXPIRED, not HELD.
	if len(f.refunds) != 1 {
		t.Fatalf("refund calls = %d, want exactly 1 (the retry must not pay twice)", len(f.refunds))
	}
}

// ---------------------------------------------------------------------------
// §3.1 step 4 compensation
// ---------------------------------------------------------------------------

func TestSagaCompensatePending(t *testing.T) {
	t.Run("releases the slot and records a terminal state", func(t *testing.T) {
		f := newSagaFixture(t)
		in := f.reserve()
		out, err := f.saga.CompensatePending(t.Context(), f.ref(in, fixtureNow))
		if err != nil {
			t.Fatalf("CompensatePending: %v", err)
		}
		if !out.Compensated || out.From != StatusPending || out.To != StatusCancelled {
			t.Fatalf("outcome = %+v, want PENDING -> CANCELLED", out)
		}
		if !out.SlotReleased {
			t.Fatal("the loser's slot was not released")
		}
		rec, ok := f.store.Row(in.BookingID)
		if !ok || rec.Status != StatusCancelled || !rec.Status.IsTerminal() {
			t.Fatalf("row = %+v, want a terminal CANCELLED", rec)
		}
		if got := f.events.Types(); len(got) != 1 || got[0] != EventBookingCancelled {
			t.Fatalf("events = %v, want one %s", got, EventBookingCancelled)
		}
		if f.events.Events[0].Reason != ReasonSlotLost {
			t.Fatalf("compensation event reason = %q, want %q", f.events.Events[0].Reason, ReasonSlotLost)
		}
		if len(f.refunds) != 0 {
			t.Fatalf("the compensation issued %d refunds", len(f.refunds))
		}
	})

	t.Run("an absent row is an idempotent no-op", func(t *testing.T) {
		f := newSagaFixture(t)
		in := f.args()
		out, err := f.saga.CompensatePending(t.Context(), f.ref(in, fixtureNow))
		if err != nil {
			t.Fatalf("CompensatePending: %v", err)
		}
		if !out.Absent || out.Compensated || !out.SlotReleased {
			t.Fatalf("outcome = %+v, want an idempotent no-op", out)
		}
		if len(f.events.Events) != 0 {
			t.Fatalf("an absent row emitted %v", f.events.Types())
		}
	})

	t.Run("an already-terminal row is not re-compensated", func(t *testing.T) {
		f := newSagaFixture(t)
		in := f.reserve()
		if _, err := f.saga.ExpirePending(t.Context(), f.ref(in, fixtureNow)); err != nil {
			t.Fatalf("ExpirePending: %v", err)
		}
		out, err := f.saga.CompensatePending(t.Context(), f.ref(in, fixtureNow.Add(time.Second)))
		if err != nil {
			t.Fatalf("CompensatePending: %v", err)
		}
		if out.Compensated || !out.AlreadyTerminal {
			t.Fatalf("outcome = %+v, want already-terminal", out)
		}
		rec, _ := f.store.Row(in.BookingID)
		if rec.Status != StatusExpired {
			t.Fatalf("row = %s, want EXPIRED (the compensation must not overwrite it)", rec.Status)
		}
	})
}

// ---------------------------------------------------------------------------
// Fail-closed and reporting behaviour
// ---------------------------------------------------------------------------

func TestSagaFailsClosedWithoutAStore(t *testing.T) {
	s := NewSagaService(nil)
	ctx := context.Background()
	in := CreationArgs{}
	if _, err := s.CheckIdempotency(ctx, in); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("CheckIdempotency = %v", err)
	}
	if _, err := s.ValidateSlot(ctx, in); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("ValidateSlot = %v", err)
	}
	if _, err := s.ReserveSlot(ctx, in); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("ReserveSlot = %v", err)
	}
	ref := BookingRef{}
	if _, err := s.ExpirePending(ctx, ref); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("ExpirePending = %v", err)
	}
	if _, err := s.ExpireHold(ctx, ref); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("ExpireHold = %v", err)
	}
	if _, err := s.CompensatePending(ctx, ref); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("CompensatePending = %v", err)
	}
	if _, err := s.LoadHoldState(ctx, ref); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("LoadHoldState = %v", err)
	}
}

func TestSagaExpiryRequiresAFireTime(t *testing.T) {
	f := newSagaFixture(t)
	in := f.reserve()
	ref := BookingRef{TenantScope: in.TenantScope, BookingID: in.BookingID}
	if _, err := f.saga.ExpirePending(t.Context(), ref); err == nil {
		t.Fatal("an expiry with no fire time was accepted")
	}
	if _, err := f.saga.ExpireHold(t.Context(), ref); err == nil {
		t.Fatal("a hold expiry with no fire time was accepted")
	}
}

func TestSagaReportsAMissingEventSink(t *testing.T) {
	f := newSagaFixture(t)
	in := f.reserve()
	bare := NewSagaService(f.store, WithSagaClock(func() time.Time { return fixtureNow }))
	out, err := bare.ExpirePending(t.Context(), f.ref(in, fixtureNow.Add(TimerAPendingExpiry)))
	if err != nil {
		t.Fatalf("ExpirePending: %v", err)
	}
	if !out.Expired || out.EventEmitted || !out.EventPending {
		t.Fatalf("outcome = %+v, want the expiry done and the event reported pending", out)
	}
}

func TestSagaReportsAFailingEventSink(t *testing.T) {
	f := newSagaFixture(t)
	in := f.reserve()
	f.eventErr = errors.New("event bus is down")
	out, err := f.saga.ExpirePending(t.Context(), f.ref(in, fixtureNow.Add(TimerAPendingExpiry)))
	if err != nil {
		t.Fatalf("ExpirePending: %v", err)
	}
	if out.EventEmitted || !out.EventPending {
		t.Fatalf("outcome = %+v, want the event failure reported", out)
	}
	// The row is still EXPIRED: a dead notification bus must not resurrect
	// the hold, and the retry path is the reconciler's.
	rec, _ := f.store.Row(in.BookingID)
	if rec.Status != StatusExpired {
		t.Fatalf("row = %s, want EXPIRED", rec.Status)
	}
}

// TestSagaCrossTenantExpiryRefuses is the tenant-isolation cell for the
// timers: a booking id from another tenant is simply not there.
func TestSagaCrossTenantExpiryRefuses(t *testing.T) {
	f := newSagaFixture(t)
	in := f.reserve()
	other := f.ref(in, fixtureNow.Add(TimerAPendingExpiry))
	other.TenantScope = fixtureOtherKid
	if _, err := f.saga.ExpirePending(t.Context(), other); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ExpirePending across tenants = %v, want ErrNotFound", err)
	}
	rec, _ := f.store.Row(in.BookingID)
	if rec.Status != StatusPending {
		t.Fatalf("a cross-tenant expiry moved the row: %s", rec.Status)
	}
}

func TestSagaLoadHoldState(t *testing.T) {
	f := newSagaFixture(t)
	in := f.hold(t)
	state, err := f.saga.LoadHoldState(t.Context(), f.ref(in, fixtureNow))
	if err != nil {
		t.Fatalf("LoadHoldState: %v", err)
	}
	if state.Status != StatusHeld || !state.DepositKnown || state.BookingID != in.BookingID {
		t.Fatalf("state = %+v, want HELD with a known deposit", state)
	}

	pending := f.args()
	if _, err := f.saga.LoadHoldState(t.Context(), f.ref(pending, fixtureNow)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("LoadHoldState on an unwritten booking = %v, want ErrNotFound", err)
	}
}

// TestSagaStoreSlotConflict covers the fake's own conflict derivation, which
// every slot assertion in this file leans on.
func TestSagaStoreSlotConflict(t *testing.T) {
	store := NewMemoryStore()
	start := fixtureNow
	end := start.Add(time.Hour)

	// Nothing yet.
	if _, found, err := store.FindSlotConflict(context.Background(), fixtureKid, fixtureProvider, start, end); err != nil || found {
		t.Fatalf("empty store conflict = found:%v err:%v", found, err)
	}

	store.SeedRow(Record{
		ID: "11111111-1111-4111-8111-111111111111", Kid: fixtureKid,
		ProviderID: fixtureProvider, Status: StatusPending,
		SlotStart: start, SlotEnd: end,
	})
	id, found, err := store.FindSlotConflict(context.Background(), fixtureKid, fixtureProvider, start.Add(30*time.Minute), end.Add(time.Hour))
	if err != nil || !found || id == "" {
		t.Fatalf("overlapping window conflict = %q found:%v err:%v", id, found, err)
	}
	// Another tenant never sees it.
	if _, found, _ := store.FindSlotConflict(context.Background(), fixtureOtherKid, fixtureProvider, start, end); found {
		t.Fatal("a slot conflict crossed tenants")
	}
	// Another provider never sees it.
	if _, found, _ := store.FindSlotConflict(context.Background(), fixtureKid, fixtureProvider2, start, end); found {
		t.Fatal("a slot conflict crossed providers")
	}
	// A non-occupying row holds nothing.
	store.SeedRow(Record{
		ID: "22222222-2222-4222-8222-222222222222", Kid: fixtureKid,
		ProviderID: fixtureProvider, Status: StatusExpired,
		SlotStart: start, SlotEnd: end,
	})
	if _, found, err := store.FindSlotConflict(context.Background(), fixtureKid, fixtureProvider, start.Add(30*time.Minute), end.Add(time.Hour)); err != nil {
		t.Fatalf("FindSlotConflict: %v", err)
	} else if !found {
		t.Fatal("the PENDING row stopped occupying the slot after another row expired")
	}
}

func TestValidateReserveOutcomeRefusesImpossibleOutcomes(t *testing.T) {
	id := NewBookingID()
	cases := []ReserveOutcome{
		{Deduplicated: true, SlotUnavailable: true, BookingID: id},
		{SlotUnavailable: true, BookingID: id},
		{},
		{BookingID: "not-a-uuid"},
	}
	for _, out := range cases {
		if err := validateReserveOutcome(out); err == nil {
			t.Errorf("validateReserveOutcome accepted %+v", out)
		}
	}
	if err := validateReserveOutcome(ReserveOutcome{BookingID: id}); err != nil {
		t.Errorf("validateReserveOutcome rejected a valid outcome: %v", err)
	}
	if err := validateReserveOutcome(ReserveOutcome{Deduplicated: true, BookingID: id}); err != nil {
		t.Errorf("validateReserveOutcome rejected a dedupe: %v", err)
	}
	if err := validateReserveOutcome(ReserveOutcome{SlotUnavailable: true}); err != nil {
		t.Errorf("validateReserveOutcome rejected a lost election: %v", err)
	}
}

func containsReason(reasons []string, want string) bool {
	for _, r := range reasons {
		if r == want {
			return true
		}
	}
	return false
}
