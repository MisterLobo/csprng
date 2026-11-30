package booking

import (
	"testing"
	"time"
)

// TKT-307a: Service.List + Store.ListByConsumer (memory-backed hermetic
// cases; the durable adapter is proved on the armed venue).

func seedListRow(f *fixture, id string, kid, consumer string, slotStart time.Time) Record {
	rec := Record{
		ID:             id,
		Kid:            kid,
		OrgID:          fixtureOrg,
		ProviderID:     fixtureProvider,
		ConsumerID:     consumer,
		SlotStart:      slotStart,
		SlotEnd:        slotStart.Add(time.Hour),
		Status:         StatusPending,
		CreatedBy:      "sub-consumer-alpha",
		CreatedAt:      fixtureNow,
		IdempotencyKey: "booking:create:" + kid + ":" + id,
	}
	f.store.SeedRow(rec)
	return rec
}

func TestList_OwnOnly(t *testing.T) {
	f := newFixture(t)
	seedListRow(f, "bk-list-a1", fixtureKid, fixtureConsumer, fixtureNow.Add(48*time.Hour))
	seedListRow(f, "bk-list-a2", fixtureKid, fixtureConsumer, fixtureNow.Add(24*time.Hour))
	// Another consumer in the same tenant, and another tenant's row:
	// neither may appear.
	seedListRow(f, "bk-list-b1", fixtureKid, fixtureConsumer2, fixtureNow.Add(72*time.Hour))
	seedListRow(f, "bk-list-x1", fixtureOtherKid, fixtureConsumer, fixtureNow.Add(96*time.Hour))

	views, next, apiErr := f.svc.List(t.Context(), consumerCaller(), ListInput{PageSize: 50})
	if apiErr != nil {
		t.Fatalf("List: %v", apiErr)
	}
	if next != "" {
		t.Fatalf("next_cursor = %q, want empty on an exhausted page", next)
	}
	if len(views) != 2 {
		t.Fatalf("got %d views, want 2 own rows only: %+v", len(views), views)
	}
	// slot_start DESC: a1 (48h) before a2 (24h).
	if views[0].ID != "bk-list-a1" || views[1].ID != "bk-list-a2" {
		t.Fatalf("order = %s,%s want bk-list-a1,bk-list-a2", views[0].ID, views[1].ID)
	}
	for _, v := range views {
		if v.ConsumerID != fixtureConsumer {
			t.Fatalf("view %s carries consumer %q", v.ID, v.ConsumerID)
		}
		if v.OrgID != "" {
			t.Fatalf("consumer view %s leaks org_id %q (other-party omission)", v.ID, v.OrgID)
		}
	}
}

func TestList_EmptyConsumerYieldsEmptyList(t *testing.T) {
	f := newFixture(t)
	seedListRow(f, "bk-list-a1", fixtureKid, fixtureConsumer, fixtureNow.Add(48*time.Hour))

	anon := consumerCaller()
	anon.ConsumerID = ""
	views, next, apiErr := f.svc.List(t.Context(), anon, ListInput{})
	if apiErr != nil {
		t.Fatalf("List: %v", apiErr)
	}
	if len(views) != 0 || next != "" {
		t.Fatalf("empty-consumer list = %d rows, cursor %q; want 0 rows (never an unscoped scan)", len(views), next)
	}
}

func TestList_RoleDenied(t *testing.T) {
	f := newFixture(t)
	seedListRow(f, "bk-list-a1", fixtureKid, fixtureConsumer, fixtureNow.Add(48*time.Hour))

	// TKT-307a widening 2026-11-23: provider (and independent, which carries
	// the provider booking role) is now a C-side list actor and is proved on
	// the allowed path in list_cside_test.go. Only B-side roles stay denied.
	for name, caller := range map[string]Caller{
		"org admin":      {Authenticated: true, Role: RoleOrgAdmin, UserID: "sub-org", Kid: fixtureKid, OrgID: fixtureOrg},
		"platform admin": {Authenticated: true, Role: RolePlatformAdmin, UserID: "sub-plat", Kid: fixtureKid},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, apiErr := f.svc.List(t.Context(), caller, ListInput{}); apiErr == nil || apiErr.Status != StatusForbidden {
				t.Fatalf("role list: got %v, want 403", apiErr)
			}
		})
	}

	t.Run("unauthenticated is 401", func(t *testing.T) {
		if _, _, apiErr := f.svc.List(t.Context(), Caller{}, ListInput{}); apiErr == nil || apiErr.Status != StatusUnauthorized {
			t.Fatalf("unauthenticated list: got %v, want 401", apiErr)
		}
	})
}

func TestList_CursorPaging(t *testing.T) {
	f := newFixture(t)
	// Five rows, distinct slot starts; ids ascend with time so the
	// id tiebreak is not what orders them here.
	for i := 0; i < 5; i++ {
		seedListRow(f, "bk-page-"+string(rune('a'+i)), fixtureKid, fixtureConsumer, fixtureNow.Add(time.Duration(10+i)*time.Hour))
	}

	// Page 1: latest two.
	page1, cursor, apiErr := f.svc.List(t.Context(), consumerCaller(), ListInput{PageSize: 2})
	if apiErr != nil {
		t.Fatalf("page 1: %v", apiErr)
	}
	if len(page1) != 2 || page1[0].ID != "bk-page-e" || page1[1].ID != "bk-page-d" {
		t.Fatalf("page 1 = %+v, want bk-page-e,bk-page-d", page1)
	}
	if cursor == "" {
		t.Fatal("page 1 next_cursor is empty with 3 rows remaining")
	}

	// Page 2 via cursor.
	page2, cursor2, apiErr := f.svc.List(t.Context(), consumerCaller(), ListInput{Cursor: cursor, PageSize: 2})
	if apiErr != nil {
		t.Fatalf("page 2: %v", apiErr)
	}
	if len(page2) != 2 || page2[0].ID != "bk-page-c" || page2[1].ID != "bk-page-b" {
		t.Fatalf("page 2 = %+v, want bk-page-c,bk-page-b", page2)
	}

	// Page 3: last row, exhausted cursor.
	page3, cursor3, apiErr := f.svc.List(t.Context(), consumerCaller(), ListInput{Cursor: cursor2, PageSize: 2})
	if apiErr != nil {
		t.Fatalf("page 3: %v", apiErr)
	}
	if len(page3) != 1 || page3[0].ID != "bk-page-a" || cursor3 != "" {
		t.Fatalf("page 3 = %+v cursor %q, want bk-page-a and empty cursor", page3, cursor3)
	}
}

func TestList_StoreCursorAndClampSemantics(t *testing.T) {
	f := newFixture(t)
	// Same slot_start for two rows: id ASC breaks the tie deterministically.
	at := fixtureNow.Add(48 * time.Hour)
	seedListRow(f, "bk-tie-b", fixtureKid, fixtureConsumer, at)
	seedListRow(f, "bk-tie-a", fixtureKid, fixtureConsumer, at)

	rows, _, err := f.store.ListByConsumer(t.Context(), fixtureKid, fixtureConsumer, "", 0)
	if err != nil {
		t.Fatalf("ListByConsumer: %v", err)
	}
	if len(rows) != 2 || rows[0].ID != "bk-tie-a" || rows[1].ID != "bk-tie-b" {
		t.Fatalf("tie order = %+v, want bk-tie-a,bk-tie-b", rows)
	}

	// Oversized page size clamps at the service, never an error.
	if _, _, apiErr := f.svc.List(t.Context(), consumerCaller(), ListInput{PageSize: 500}); apiErr != nil {
		t.Fatalf("oversized page size: %v", apiErr)
	}

	// A malformed cursor fails closed at the store, never a guessed page.
	if _, _, err := f.store.ListByConsumer(t.Context(), fixtureKid, fixtureConsumer, "!!!not-a-cursor", 10); err == nil {
		t.Fatal("malformed cursor returned no error")
	}
}
