package booking

import (
	"testing"
	"time"
)

// AC1: create persists a PENDING booking and a repeat create with the
// same idempotency key returns the original with no duplicate row.
func TestCreateBooking_Idempotent(t *testing.T) {
	t.Run("first create persists PENDING", func(t *testing.T) {
		f := newFixture(t)
		in := f.createInput()

		view, apiErr := f.svc.Create(t.Context(), consumerCaller(), in)
		if apiErr != nil {
			t.Fatalf("first create: unexpected error %v", apiErr)
		}
		if view.Status != StatusPending {
			t.Errorf("status = %q, want %q", view.Status, StatusPending)
		}
		if view.ID == "" {
			t.Error("created booking has no id")
		}
		if f.store.Count() != 1 {
			t.Fatalf("row count = %d, want 1", f.store.Count())
		}
		rec, ok := f.store.Row(view.ID)
		if !ok {
			t.Fatal("created booking is not in the store")
		}
		if rec.ConsumerID != fixtureConsumer {
			t.Errorf("consumer = %q, want the server-derived caller consumer %q", rec.ConsumerID, fixtureConsumer)
		}
		if rec.CreatedBy != "sub-consumer-alpha" {
			t.Errorf("createdBy = %q, want the server-derived caller sub", rec.CreatedBy)
		}
		if rec.OrgID != fixtureOrg {
			t.Errorf("org = %q, want the provider row's server-resolved org %q", rec.OrgID, fixtureOrg)
		}
		if rec.Kid != fixtureKid {
			t.Errorf("kid = %q, want %q", rec.Kid, fixtureKid)
		}
	})

	t.Run("stored key is namespaced and opaque", func(t *testing.T) {
		f := newFixture(t)
		in := f.createInput()
		view, apiErr := f.svc.Create(t.Context(), consumerCaller(), in)
		if apiErr != nil {
			t.Fatalf("create: %v", apiErr)
		}
		rec, _ := f.store.Row(view.ID)
		wantPrefix := IdempotencyNamespaceCreate + ":" + fixtureKid + ":"
		if len(rec.IdempotencyKey) <= len(wantPrefix) || rec.IdempotencyKey[:len(wantPrefix)] != wantPrefix {
			t.Errorf("stored key = %q, want the %q-namespaced form", rec.IdempotencyKey, wantPrefix)
		}
		if !containsAt(rec.IdempotencyKey[len(wantPrefix):], in.IdempotencyToken) {
			t.Errorf("stored key %q does not carry the client token", rec.IdempotencyKey)
		}
	})

	t.Run("repeat create returns the original with no duplicate row", func(t *testing.T) {
		f := newFixture(t)
		in := f.createInput()

		first, apiErr := f.svc.Create(t.Context(), consumerCaller(), in)
		if apiErr != nil {
			t.Fatalf("first create: %v", apiErr)
		}
		second, apiErr := f.svc.Create(t.Context(), consumerCaller(), in)
		if apiErr != nil {
			t.Fatalf("replay create: unexpected error %v", apiErr)
		}
		if second.ID != first.ID {
			t.Errorf("replay id = %q, want the original %q", second.ID, first.ID)
		}
		if second.Status != first.Status {
			t.Errorf("replay status = %q, want %q", second.Status, first.Status)
		}
		if second.CreatedAt != first.CreatedAt {
			t.Errorf("replay createdAt = %v, want the original %v", second.CreatedAt, first.CreatedAt)
		}
		if got := f.store.Count(); got != 1 {
			t.Errorf("row count after replay = %d, want 1", got)
		}
		if got := f.store.SeenEventCount(); got != 0 {
			t.Errorf("create wrote %d payment ledger entries, want 0", got)
		}
	})

	t.Run("replay by a different consumer is a conflict with no row leak", func(t *testing.T) {
		f := newFixture(t)
		in := f.createInput()
		first, apiErr := f.svc.Create(t.Context(), consumerCaller(), in)
		if apiErr != nil {
			t.Fatalf("first create: %v", apiErr)
		}
		view, apiErr := f.svc.Create(t.Context(), otherConsumerCaller(), in)
		if apiErr == nil {
			t.Fatalf("second consumer reusing the key succeeded with %+v", view)
		}
		if apiErr.Status != StatusConflict || apiErr.Code != CodeIdempotencyKeyConflict {
			t.Errorf("status/code = %d/%s, want %d/%s", apiErr.Status, apiErr.Code, StatusConflict, CodeIdempotencyKeyConflict)
		}
		if apiErr.Message == "" {
			t.Error("conflict carries no caller-safe message")
		}
		// The refusal must not carry the other consumer's row anywhere.
		if view.ID != "" || view.ConsumerID != "" || view.CreatedBy != "" {
			t.Errorf("refused create leaked a row: %+v", view)
		}
		if got := f.store.Count(); got != 1 {
			t.Errorf("row count = %d, want 1", got)
		}
		if first.ID == "" {
			t.Error("original booking lost its id")
		}
	})

	t.Run("same token in another tenant does not collide", func(t *testing.T) {
		f := newFixture(t)
		f.store.PutProvider(ProviderRef{ID: fixtureProvider, OrgID: fixtureOtherOrg, Active: true})
		in := f.createInput()

		first, apiErr := f.svc.Create(t.Context(), consumerCaller(), in)
		if apiErr != nil {
			t.Fatalf("tenant A create: %v", apiErr)
		}
		otherTenant := consumerCaller()
		otherTenant.Kid = fixtureOtherKid
		second, apiErr := f.svc.Create(t.Context(), otherTenant, in)
		if apiErr != nil {
			t.Fatalf("tenant B create: %v", apiErr)
		}
		if second.ID == first.ID {
			t.Error("two tenants sharing a token produced one booking")
		}
		if got := f.store.Count(); got != 2 {
			t.Errorf("row count = %d, want 2 (one per tenant)", got)
		}
	})

	t.Run("non-opaque tokens are refused before any store call", func(t *testing.T) {
		for name, token := range map[string]string{
			"email":        "consumer@example.com",
			"uuid":         "3f2504e0-4f89-41d3-9a0c-0305e82c3301",
			"too-short":    "test",
			"whitespace":   " abcdefghijklmnop",
			"dot-in-key":   "abcdefghijklmnop.",
			"unicode-arm":  "abcdefghijklmnopé",
			"colon-inject": "booking:create:tid-x",
		} {
			t.Run(name, func(t *testing.T) {
				f := newFixture(t)
				in := f.createInput()
				in.IdempotencyToken = token
				_, apiErr := f.svc.Create(t.Context(), consumerCaller(), in)
				if apiErr == nil {
					t.Fatal("non-opaque token was accepted")
				}
				if apiErr.Status != StatusUnprocessable || apiErr.Code != CodeIdempotencyKeyNotOpaque {
					t.Errorf("status/code = %d/%s, want %d/%s", apiErr.Status, apiErr.Code, StatusUnprocessable, CodeIdempotencyKeyNotOpaque)
				}
				if got := f.store.Count(); got != 0 {
					t.Errorf("a refused create wrote %d rows, want 0", got)
				}
			})
		}
	})

	t.Run("slot shape validation", func(t *testing.T) {
		cases := map[string]func(in *CreateInput){
			"zero-start":       func(in *CreateInput) { in.SlotStart = time.Time{} },
			"zero-end":         func(in *CreateInput) { in.SlotEnd = time.Time{} },
			"end-before-start": func(in *CreateInput) { in.SlotEnd = in.SlotStart.Add(-time.Hour) },
			"end-equals-start": func(in *CreateInput) { in.SlotEnd = in.SlotStart },
			"no-provider":      func(in *CreateInput) { in.ProviderID = "" },
			"over-max":         func(in *CreateInput) { in.MaxSlotDuration = time.Minute },
		}
		for name, mutate := range cases {
			t.Run(name, func(t *testing.T) {
				f := newFixture(t)
				in := f.createInput()
				mutate(&in)
				_, apiErr := f.svc.Create(t.Context(), consumerCaller(), in)
				if apiErr == nil {
					t.Fatal("invalid slot shape was accepted")
				}
				if apiErr.Status != StatusUnprocessable || apiErr.Code != CodeValidationFailed {
					t.Errorf("status/code = %d/%s, want %d/%s", apiErr.Status, apiErr.Code, StatusUnprocessable, CodeValidationFailed)
				}
				if got := f.store.Count(); got != 0 {
					t.Errorf("a refused create wrote %d rows, want 0", got)
				}
			})
		}
	})

	t.Run("unknown and inactive providers are refused", func(t *testing.T) {
		f := newFixture(t)

		in := f.createInput()
		in.ProviderID = "prov-does-not-exist"
		_, apiErr := f.svc.Create(t.Context(), consumerCaller(), in)
		if apiErr == nil || apiErr.Code != CodeProviderNotFound {
			t.Errorf("unknown provider: got %v, want %s", apiErr, CodeProviderNotFound)
		}

		in = f.createInput()
		in.ProviderID = fixtureInactive
		_, apiErr = f.svc.Create(t.Context(), consumerCaller(), in)
		if apiErr == nil || apiErr.Code != CodeProviderInactive {
			t.Errorf("inactive provider: got %v, want %s", apiErr, CodeProviderInactive)
		}
		if got := f.store.Count(); got != 0 {
			t.Errorf("refused creates wrote %d rows, want 0", got)
		}
	})

	t.Run("store failure fails closed", func(t *testing.T) {
		f := newFixture(t)
		f.store.SetError(errStoreDown)
		_, apiErr := f.svc.Create(t.Context(), consumerCaller(), f.createInput())
		if apiErr == nil {
			t.Fatal("create succeeded against a failing store")
		}
		if apiErr.Status != 503 {
			t.Errorf("status = %d, want 503", apiErr.Status)
		}
	})
}

// containsAt is a tiny helper: is sub a suffix of s? Kept local so the
// test asserts the namespaced key's exact shape without pulling in a
// string helper for one call.
func containsAt(s, sub string) bool {
	if len(sub) > len(s) {
		return false
	}
	return s[len(s)-len(sub):] == sub
}
