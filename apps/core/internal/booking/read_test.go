package booking

import (
	"testing"
	"time"
)

// The read endpoint. The parent's read-view ISOLATION PROOFS (own-only
// under adversarial conditions, other-party key omission, platform read
// audit-logging end to end) belong to the adversarial/authZ sibling; what
// this slice owns is the boundary cell plus the shape of the response.
func TestGet_OwnBooking(t *testing.T) {
	t.Run("the owning consumer reads its own booking", func(t *testing.T) {
		f := newFixture(t)
		view := f.create(consumerCaller())

		got, apiErr := f.svc.Get(t.Context(), consumerCaller(), view.ID)
		if apiErr != nil {
			t.Fatalf("get: unexpected error %v", apiErr)
		}
		if got.ID != view.ID || got.Status != StatusPending {
			t.Errorf("read = %+v, want the created booking %s", got, view.ID)
		}
		if got.SlotOccupied != StatusPending.OccupiesSlot() {
			t.Errorf("slotOccupied = %v, want %v", got.SlotOccupied, StatusPending.OccupiesSlot())
		}
		if got.ReadAudit {
			t.Error("a consumer's own read is not an audit-logged platform read")
		}
	})

	t.Run("an envelope-bearing booking projects its envelope", func(t *testing.T) {
		f := newFixture(t)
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
			IdempotencyKey: "booking:create:" + fixtureKid + ":envelopefixturetoken",
			// Envelope columns (store.go L1 fields), seeded bytes.
			EnvelopeBookingID:                    "env-booking-1",
			CiphertextEphemeral:                  []byte("ct-eph-seeded"),
			CiphertextEphemeralNonce:             []byte("nonce-eph-12"),
			DHSalt:                               []byte("dh-salt-seeded-32-bytes-xxxxxxx"),
			EphemeralConsumerPubkey:              []byte("eph-pubkey-seeded-32-bytes-xxxxx"),
			CiphertextLT:                         []byte("ct-lt-seeded"),
			CiphertextLTNonce:                    []byte("nonce-lt-12x"),
			EphemeralConsumerWrappedPrivkey:      []byte("wrapped-priv-seeded"),
			EphemeralConsumerWrappedPrivkeyNonce: []byte("nonce-wrap-12"),
		}
		f.store.SeedRow(rec)

		got, apiErr := f.svc.Get(t.Context(), consumerCaller(), rec.ID)
		if apiErr != nil {
			t.Fatalf("get: unexpected error %v", apiErr)
		}
		if got.Envelope == nil {
			t.Fatal("got.Envelope = nil, want the seeded envelope")
		}
		if got.Envelope.BookingID != "env-booking-1" {
			t.Errorf("got.Envelope.BookingID = %q, want %q", got.Envelope.BookingID, "env-booking-1")
		}
		if string(got.Envelope.CiphertextEphemeral) != "ct-eph-seeded" {
			t.Errorf("got.Envelope.CiphertextEphemeral = %q, want seeded bytes", got.Envelope.CiphertextEphemeral)
		}
		if string(got.Envelope.DHSalt) != "dh-salt-seeded-32-bytes-xxxxxxx" {
			t.Errorf("got.Envelope.DHSalt = %q, want seeded bytes", got.Envelope.DHSalt)
		}
		if string(got.Envelope.EphemeralConsumerWrappedPrivkey) != "wrapped-priv-seeded" {
			t.Errorf("got.Envelope.EphemeralConsumerWrappedPrivkey = %q, want seeded bytes", got.Envelope.EphemeralConsumerWrappedPrivkey)
		}
	})

	t.Run("the owning provider reads the same booking", func(t *testing.T) {
		f := newFixture(t)
		view := f.create(consumerCaller())
		if _, apiErr := f.svc.Get(t.Context(), providerCaller(), view.ID); apiErr != nil {
			t.Fatalf("owning provider read: %v", apiErr)
		}
	})

	t.Run("a platform same-tenant read is flagged for audit-logging", func(t *testing.T) {
		f := newFixture(t)
		view := f.create(consumerCaller())
		got, apiErr := f.svc.Get(t.Context(), platformCaller(), view.ID)
		if apiErr != nil {
			t.Fatalf("platform read: %v", apiErr)
		}
		if !got.ReadAudit {
			t.Error("a platform same-tenant read is not flagged ReadAudit")
		}
	})

	t.Run("non-owners are refused", func(t *testing.T) {
		for name, caller := range map[string]Caller{
			"another consumer": otherConsumerCaller(),
			"another provider": otherProviderCaller(),
			"unauthenticated":  {},
		} {
			t.Run(name, func(t *testing.T) {
				f := newFixture(t)
				view := f.create(consumerCaller())
				got, apiErr := f.svc.Get(t.Context(), caller, view.ID)
				if apiErr == nil {
					t.Fatalf("read succeeded with %+v", got)
				}
				if got.ID != "" {
					t.Errorf("refused read returned %+v", got)
				}
				if apiErr.Status != StatusForbidden && apiErr.Status != StatusUnauthorized {
					t.Errorf("status = %d, want 403 or 401", apiErr.Status)
				}
			})
		}
	})

	t.Run("another tenant gets the same 404 as an absent booking", func(t *testing.T) {
		f := newFixture(t)
		view := f.create(consumerCaller())

		foreign := crossTenantProviderCaller()
		absent, _ := f.svc.Get(t.Context(), foreign, view.ID)
		absentAPI := mustGetError(t, f, foreign, view.ID)

		missing := NewBookingID()
		missingAPI := mustGetError(t, f, foreign, missing)

		if absentAPI.Status != StatusNotFound || missingAPI.Status != StatusNotFound {
			t.Errorf("statuses = %d and %d, want %d for both", absentAPI.Status, missingAPI.Status, StatusNotFound)
		}
		if absentAPI.Code != missingAPI.Code || absentAPI.Message != missingAPI.Message {
			t.Errorf("cross-tenant 404 differs from absent 404: %+v vs %+v", absentAPI, missingAPI)
		}
		if absent.ID != "" {
			t.Errorf("cross-tenant read returned %+v", absent)
		}
	})

	t.Run("blank and unknown ids", func(t *testing.T) {
		f := newFixture(t)
		for _, id := range []string{"", "   "} {
			if _, apiErr := f.svc.Get(t.Context(), consumerCaller(), id); apiErr == nil || apiErr.Status != StatusNotFound {
				t.Errorf("blank id: got %v, want 404", apiErr)
			}
		}
		if _, apiErr := f.svc.Get(t.Context(), consumerCaller(), NewBookingID()); apiErr == nil || apiErr.Status != StatusNotFound {
			t.Errorf("unknown id: got %v, want 404", apiErr)
		}
	})

	t.Run("store failure fails closed", func(t *testing.T) {
		f := newFixture(t)
		view := f.create(consumerCaller())
		f.store.SetError(errStoreDown)
		if _, apiErr := f.svc.Get(t.Context(), consumerCaller(), view.ID); apiErr == nil || apiErr.Status != 503 {
			t.Fatalf("store failure: got %v, want 503", apiErr)
		}
	})
}

func TestService_FailClosedConstruction(t *testing.T) {
	t.Run("nil store refuses every operation", func(t *testing.T) {
		svc := NewService(nil)
		ops := map[string]func() *APIError{
			"create": func() *APIError {
				in := CreateInput{
					IdempotencyToken: "abcdefghijklmnopqrstuvwxyz012345",
					ProviderID:       fixtureProvider,
					SlotStart:        fixtureNow,
					SlotEnd:          fixtureNow.Add(time.Hour),
				}
				_, err := svc.Create(t.Context(), consumerCaller(), in)
				return err
			},
			"get": func() *APIError {
				_, err := svc.Get(t.Context(), consumerCaller(), "bk-1")
				return err
			},
			"confirm": func() *APIError {
				_, err := svc.Confirm(t.Context(), providerCaller(), "bk-1", ConfirmInput{})
				return err
			},
			"reject": func() *APIError {
				_, err := svc.Reject(t.Context(), providerCaller(), "bk-1", RejectInput{})
				return err
			},
			"payment signal": func() *APIError {
				_, err := svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{EventID: "evt_1"})
				return err
			},
		}
		for name, op := range ops {
			if apiErr := op(); apiErr == nil || apiErr.Status != 503 {
				t.Errorf("%s with no store: got %v, want 503", name, apiErr)
			}
		}
	})

	t.Run("a nil Service refuses rather than panicking", func(t *testing.T) {
		var svc *Service
		if _, apiErr := svc.Get(t.Context(), consumerCaller(), "bk-1"); apiErr == nil {
			t.Error("nil service Get returned no error")
		}
		if _, apiErr := svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{EventID: "evt_1"}); apiErr == nil {
			t.Error("nil service ApplyPaymentSignal returned no error")
		}
		// The clock and alert helpers are nil-safe too.
		svc.alert("no-panic")
		if svc.clock().IsZero() {
			t.Error("nil service clock returned the zero time")
		}
	})

	t.Run("options that would disable a check are ignored", func(t *testing.T) {
		svc := NewService(nil,
			WithClock(nil),
			WithSignatureTolerance(0),
			WithSignatureTolerance(-time.Second),
			nil,
		)
		if svc.now == nil {
			t.Error("nil clock installed")
		}
		if svc.tolerance != DefaultSignatureTolerance {
			t.Errorf("tolerance = %v, want the pinned default %v", svc.tolerance, DefaultSignatureTolerance)
		}
	})
}

func TestMemoryStore_Seams(t *testing.T) {
	t.Run("reset clears rows and history but keeps fixtures", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		f.store.Reset()
		if f.store.Count() != 0 || len(f.store.History()) != 0 {
			t.Fatalf("after reset: rows=%d history=%d, want 0/0", f.store.Count(), len(f.store.History()))
		}
		if _, apiErr := f.svc.Confirm(t.Context(), providerCaller(), held.ID, ConfirmInput{}); apiErr == nil || apiErr.Status != StatusNotFound {
			t.Errorf("confirm after reset: got %v, want 404", apiErr)
		}
		// Seeded providers survive: they are fixtures, not state.
		if _, err := f.store.ResolveProvider(t.Context(), fixtureKid, fixtureProvider); err != nil {
			t.Errorf("provider fixture lost after reset: %v", err)
		}
	})

	t.Run("insert refuses a duplicate id and a duplicate key", func(t *testing.T) {
		store := NewMemoryStore()
		rec := Record{ID: "bk-1", Kid: fixtureKid, IdempotencyKey: "k1"}
		if err := store.Insert(t.Context(), rec); err != nil {
			t.Fatalf("first insert: %v", err)
		}
		if err := store.Insert(t.Context(), rec); err == nil {
			t.Error("duplicate id accepted")
		}
		other := Record{ID: "bk-2", Kid: fixtureKid, IdempotencyKey: "k1"}
		if err := store.Insert(t.Context(), other); err == nil {
			t.Error("duplicate key accepted")
		}
	})

	t.Run("ledger entries are tenant-scoped", func(t *testing.T) {
		store := NewMemoryStore()
		if err := store.MarkPaymentEvent(t.Context(), fixtureKid, "evt_1", "bk-1"); err != nil {
			t.Fatalf("MarkPaymentEvent: %v", err)
		}
		if seen, err := store.SeenPaymentEvent(t.Context(), fixtureKid, "evt_1"); err != nil || !seen {
			t.Errorf("same tenant: seen=%v err=%v, want true/nil", seen, err)
		}
		if seen, err := store.SeenPaymentEvent(t.Context(), fixtureOtherKid, "evt_1"); err != nil || seen {
			t.Errorf("other tenant: seen=%v err=%v, want false/nil", seen, err)
		}
		if _, err := store.SeenPaymentEvent(t.Context(), "", "evt_1"); err == nil {
			t.Error("an unscoped ledger read was allowed")
		}
	})

	t.Run("nil store is inert, not a panic", func(t *testing.T) {
		var store *MemoryStore
		store.SetError(errStoreDown)
		store.PutProvider(ProviderRef{ID: fixtureProvider})
		store.PutDeposit("bk-1", Money{})
		store.SeedRow(Record{ID: "bk-1"})
		if store.Count() != 0 || store.LastActor() != "" || store.SeenEventCount() != 0 {
			t.Error("nil store reported state")
		}
		if _, ok := store.Row("bk-1"); ok {
			t.Error("nil store returned a row")
		}
		store.Reset()
		if len(store.History()) != 0 {
			t.Error("nil store returned history")
		}
	})
}

// mustGetError asserts that a read fails and returns the error.
func mustGetError(t *testing.T, f *fixture, c Caller, id string) *APIError {
	t.Helper()
	_, apiErr := f.svc.Get(t.Context(), c, id)
	if apiErr == nil {
		t.Fatalf("read of %s unexpectedly succeeded", id)
	}
	return apiErr
}
