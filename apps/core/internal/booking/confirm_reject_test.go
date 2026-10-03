package booking

import (
	"testing"
	"time"
)

// AC3: provider confirm transitions HELD → CONFIRMED for the owning
// provider in the same tenant scope.
func TestConfirm_HeldToConfirmed(t *testing.T) {
	t.Run("owning provider in the same tenant confirms", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()

		view, apiErr := f.svc.Confirm(t.Context(), providerCaller(), held.ID, ConfirmInput{})
		if apiErr != nil {
			t.Fatalf("confirm: unexpected error %v", apiErr)
		}
		if view.Status != StatusConfirmed {
			t.Errorf("status = %q, want %q", view.Status, StatusConfirmed)
		}
		if view.ConfirmedAt == nil {
			t.Fatal("confirmed_at was not stamped")
		}
		if !view.ConfirmedAt.Equal(fixtureNow) {
			t.Errorf("confirmed_at = %v, want the injected clock %v", view.ConfirmedAt, fixtureNow)
		}
		rec, _ := f.store.Row(held.ID)
		if rec.Status != StatusConfirmed {
			t.Errorf("stored status = %q, want %q", rec.Status, StatusConfirmed)
		}
		history := f.store.History()
		if len(history) != 1 {
			t.Fatalf("history holds %d entries, want 1", len(history))
		}
		if history[0].From != StatusHeld || history[0].To != StatusConfirmed {
			t.Errorf("history transition = %s→%s, want %s→%s", history[0].From, history[0].To, StatusHeld, StatusConfirmed)
		}
		// The actor attribution is server-derived from the authenticated
		// caller; no request field could have supplied it.
		if history[0].Actor != "sub-provider-alpha" {
			t.Errorf("transition actor = %q, want the caller's tenant-local sub", history[0].Actor)
		}
		// CONFIRMED is a booked session: it still occupies the slot, so
		// the provider's calendar stays blocked.
		if !view.SlotOccupied {
			t.Error("a CONFIRMED booking reported its slot free")
		}
	})

	t.Run("A3 cells refuse everyone but the owning provider", func(t *testing.T) {
		cases := []struct {
			name       string
			caller     func(held Record) Caller
			mutate     func(f *fixture, held Record)
			wantStatus int
			wantCode   string
			wantReason string
		}{
			{
				name:       "other provider in the same tenant",
				caller:     func(Record) Caller { return otherProviderCaller() },
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenNotOwningParty,
				wantReason: "not-owning-party",
			},
			{
				name:       "the booking's own consumer",
				caller:     func(Record) Caller { return consumerCaller() },
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenRole,
				wantReason: "role-denied",
			},
			{
				name: "an org admin of the provider's own org",
				caller: func(held Record) Caller {
					return Caller{
						Authenticated: true,
						Role:          RoleOrgAdmin,
						UserID:        "sub-org-admin",
						Kid:           fixtureKid,
						OrgID:         held.OrgID,
					}
				},
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenRole,
				wantReason: "role-denied",
			},
			{
				name:       "platform support",
				caller:     func(Record) Caller { return platformCaller() },
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenRole,
				wantReason: "role-denied",
			},
			{
				name:       "unauthenticated",
				caller:     func(Record) Caller { return Caller{} },
				wantStatus: StatusUnauthorized,
				wantCode:   CodeAuthRequired,
			},
			{
				name: "an unknown role",
				caller: func(Record) Caller {
					c := providerCaller()
					c.Role = Role("org:member")
					return c
				},
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenRole,
				wantReason: "role-denied",
			},
			{
				name: "provider with no server-derived provider id",
				caller: func(Record) Caller {
					c := providerCaller()
					c.ProviderID = ""
					return c
				},
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenNotOwningParty,
				wantReason: "not-owning-party",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				f := newFixture(t)
				held := f.seedHeld()
				caller := tc.caller(held)
				if tc.mutate != nil {
					tc.mutate(f, held)
				}

				view, apiErr := f.svc.Confirm(t.Context(), caller, held.ID, ConfirmInput{})
				if apiErr == nil {
					t.Fatalf("confirm succeeded with %+v", view)
				}
				if apiErr.Status != tc.wantStatus || apiErr.Code != tc.wantCode {
					t.Errorf("status/code = %d/%s, want %d/%s", apiErr.Status, apiErr.Code, tc.wantStatus, tc.wantCode)
				}
				if tc.wantReason != "" && apiErr.Reason != tc.wantReason {
					t.Errorf("reason = %q, want %q", apiErr.Reason, tc.wantReason)
				}
				if view.ID != "" || view.Status != "" {
					t.Errorf("refused confirm returned a view: %+v", view)
				}
				rec, _ := f.store.Row(held.ID)
				if rec.Status != StatusHeld {
					t.Errorf("status = %q after a refused confirm, want %q", rec.Status, StatusHeld)
				}
				if n := len(f.store.History()); n != 0 {
					t.Errorf("a refused confirm recorded %d transitions, want 0", n)
				}
			})
		}
	})

	t.Run("only a HELD booking confirms", func(t *testing.T) {
		// The illegal-transition regression SUITE is the adversarial
		// sibling's lane. What this slice owns is the guard itself: a
		// confirm against any other state must change nothing.
		for _, from := range []Status{
			StatusPending,
			StatusExpired,
			StatusCancelled,
			StatusReleased,
			StatusCompleted,
			StatusNoShow,
		} {
			t.Run(from.String(), func(t *testing.T) {
				f := newFixture(t)
				rec := Record{
					ID:         NewBookingID(),
					Kid:        fixtureKid,
					OrgID:      fixtureOrg,
					ProviderID: fixtureProvider,
					ConsumerID: fixtureConsumer,
					SlotStart:  fixtureNow.Add(time.Hour),
					SlotEnd:    fixtureNow.Add(2 * time.Hour),
					Status:     from,
					CreatedBy:  "sub-consumer-alpha",
					CreatedAt:  fixtureNow,
				}
				f.store.SeedRow(rec)

				_, apiErr := f.svc.Confirm(t.Context(), providerCaller(), rec.ID, ConfirmInput{})
				if apiErr == nil {
					t.Fatalf("confirm succeeded from %s", from)
				}
				if apiErr.Status != StatusConflict || apiErr.Code != CodeIllegalTransition {
					t.Errorf("status/code = %d/%s, want %d/%s", apiErr.Status, apiErr.Code, StatusConflict, CodeIllegalTransition)
				}
				got, _ := f.store.Row(rec.ID)
				if got.Status != from {
					t.Errorf("status = %q, want %q unchanged", got.Status, from)
				}
			})
		}
	})

	t.Run("unknown booking is a 404", func(t *testing.T) {
		f := newFixture(t)
		_, apiErr := f.svc.Confirm(t.Context(), providerCaller(), NewBookingID(), ConfirmInput{})
		if apiErr == nil || apiErr.Status != StatusNotFound || apiErr.Code != CodeBookingNotFound {
			t.Errorf("unknown booking: got %v, want %d/%s", apiErr, StatusNotFound, CodeBookingNotFound)
		}
		_, apiErr = f.svc.Confirm(t.Context(), providerCaller(), "  ", ConfirmInput{})
		if apiErr == nil || apiErr.Status != StatusNotFound {
			t.Errorf("blank booking id: got %v, want %d", apiErr, StatusNotFound)
		}
	})

	t.Run("store failure fails closed", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		f.store.SetError(errStoreDown)
		_, apiErr := f.svc.Confirm(t.Context(), providerCaller(), held.ID, ConfirmInput{})
		if apiErr == nil || apiErr.Status != 503 {
			t.Fatalf("store failure: got %v, want 503", apiErr)
		}
	})
}

// AC4: provider reject transitions HELD → RELEASED and frees the slot.
func TestReject_HeldToReleased(t *testing.T) {
	t.Run("owning provider rejects and the slot is free", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()

		view, apiErr := f.svc.Reject(t.Context(), providerCaller(), held.ID, RejectInput{})
		if apiErr != nil {
			t.Fatalf("reject: unexpected error %v", apiErr)
		}
		if view.Status != StatusReleased {
			t.Errorf("status = %q, want %q", view.Status, StatusReleased)
		}
		if !StatusReleased.IsTerminal() {
			t.Error("RELEASED is not terminal")
		}
		// The slot is freed by the state itself: the engine has no slots
		// table, so a slot is held exactly while some row occupies it.
		if view.SlotOccupied {
			t.Error("a RELEASED booking still reports its slot occupied")
		}
		if StatusReleased.OccupiesSlot() {
			t.Error("RELEASED must not occupy a slot")
		}
		rec, _ := f.store.Row(held.ID)
		if rec.Status != StatusReleased {
			t.Errorf("stored status = %q, want %q", rec.Status, StatusReleased)
		}
		history := f.store.History()
		if len(history) != 1 || history[0].From != StatusHeld || history[0].To != StatusReleased {
			t.Fatalf("history = %+v, want one %s→%s entry", history, StatusHeld, StatusReleased)
		}
		if history[0].Actor != "sub-provider-alpha" {
			t.Errorf("transition actor = %q, want the caller's tenant-local sub", history[0].Actor)
		}
	})

	t.Run("A3 cells refuse everyone but the owning provider", func(t *testing.T) {
		cases := []struct {
			name       string
			caller     func(held Record) Caller
			wantStatus int
			wantCode   string
		}{
			{
				name:       "other provider in the same tenant",
				caller:     func(Record) Caller { return otherProviderCaller() },
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenNotOwningParty,
			},
			{
				name:       "the booking's own consumer",
				caller:     func(Record) Caller { return consumerCaller() },
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenRole,
			},
			{
				name:       "org admin",
				caller:     func(Record) Caller { return orgAdminCaller() },
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenRole,
			},
			{
				name:       "unauthenticated",
				caller:     func(Record) Caller { return Caller{} },
				wantStatus: StatusUnauthorized,
				wantCode:   CodeAuthRequired,
			},
			{
				// A cross-tenant caller does not get a 403: the store
				// scope means the row is simply absent, and the 404 body
				// is identical to a genuinely absent booking. Answering
				// 403 here would be a tenant existence oracle.
				name:       "owning provider, other tenant",
				caller:     func(Record) Caller { return crossTenantProviderCaller() },
				wantStatus: StatusNotFound,
				wantCode:   CodeBookingNotFound,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				f := newFixture(t)
				held := f.seedHeld()
				_, apiErr := f.svc.Reject(t.Context(), tc.caller(held), held.ID, RejectInput{})
				if apiErr == nil {
					t.Fatal("reject succeeded for a non-owner")
				}
				if apiErr.Status != tc.wantStatus || apiErr.Code != tc.wantCode {
					t.Errorf("status/code = %d/%s, want %d/%s", apiErr.Status, apiErr.Code, tc.wantStatus, tc.wantCode)
				}
				rec, _ := f.store.Row(held.ID)
				if rec.Status != StatusHeld {
					t.Errorf("status = %q after a refused reject, want %q", rec.Status, StatusHeld)
				}
			})
		}
	})

	t.Run("only a HELD booking rejects", func(t *testing.T) {
		for _, from := range []Status{StatusPending, StatusConfirmed, StatusExpired, StatusCancelled, StatusReleased} {
			t.Run(from.String(), func(t *testing.T) {
				f := newFixture(t)
				rec := Record{
					ID:         NewBookingID(),
					Kid:        fixtureKid,
					OrgID:      fixtureOrg,
					ProviderID: fixtureProvider,
					ConsumerID: fixtureConsumer,
					SlotStart:  fixtureNow.Add(time.Hour),
					SlotEnd:    fixtureNow.Add(2 * time.Hour),
					Status:     from,
					CreatedBy:  "sub-consumer-alpha",
					CreatedAt:  fixtureNow,
				}
				f.store.SeedRow(rec)
				_, apiErr := f.svc.Reject(t.Context(), providerCaller(), rec.ID, RejectInput{})
				if apiErr == nil {
					t.Fatalf("reject succeeded from %s", from)
				}
				if apiErr.Status != StatusConflict || apiErr.Code != CodeIllegalTransition {
					t.Errorf("status/code = %d/%s, want %d/%s", apiErr.Status, apiErr.Code, StatusConflict, CodeIllegalTransition)
				}
				got, _ := f.store.Row(rec.ID)
				if got.Status != from {
					t.Errorf("status = %q, want %q unchanged", got.Status, from)
				}
			})
		}
	})

	t.Run("a rejected booking cannot be confirmed afterwards", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		if _, apiErr := f.svc.Reject(t.Context(), providerCaller(), held.ID, RejectInput{}); apiErr != nil {
			t.Fatalf("reject: %v", apiErr)
		}
		if _, apiErr := f.svc.Confirm(t.Context(), providerCaller(), held.ID, ConfirmInput{}); apiErr == nil {
			t.Fatal("a RELEASED booking was confirmed")
		}
		if n := len(f.store.History()); n != 1 {
			t.Errorf("history holds %d transitions, want 1 (RELEASED is terminal)", n)
		}
	})
}

func platformCaller() Caller {
	return Caller{
		Authenticated: true,
		Role:          RolePlatformAdmin,
		UserID:        "sub-platform",
		Kid:           fixtureKid,
	}
}

func orgAdminCaller() Caller {
	return Caller{
		Authenticated: true,
		Role:          RoleOrgAdmin,
		UserID:        "sub-org-admin",
		Kid:           fixtureKid,
		OrgID:         fixtureOrg,
	}
}
