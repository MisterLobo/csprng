package booking

import (
	"context"
	"testing"
	"time"
)

// TKT-307a C-side widening (2026-11-23 unified-page ruling): the one
// bookings-list surface serves consumer, provider and independent. An
// independent carries the provider booking role via RoleFromAuthz, so its
// own-data scope is its ProviderID inside its own tenant schema (kid).
// Every case here is hermetic — no live venue is required.

func seedProviderListRow(f *fixture, id, kid, provider string, slotStart time.Time) Record {
	rec := Record{
		ID:             id,
		Kid:            kid,
		OrgID:          fixtureOrg,
		ProviderID:     provider,
		ConsumerID:     fixtureConsumer,
		SlotStart:      slotStart,
		SlotEnd:        slotStart.Add(time.Hour),
		Status:         StatusPending,
		CreatedBy:      "sub-provider",
		CreatedAt:      fixtureNow,
		IdempotencyKey: "booking:create:" + kid + ":" + id,
	}
	f.store.SeedRow(rec)
	return rec
}

func TestList_ProviderOwnOnly(t *testing.T) {
	f := newFixture(t)
	seedProviderListRow(f, "bk-prov-a1", fixtureKid, fixtureProvider, fixtureNow.Add(48*time.Hour))
	seedProviderListRow(f, "bk-prov-a2", fixtureKid, fixtureProvider, fixtureNow.Add(24*time.Hour))
	// Same tenant, another provider: never in this provider's own list.
	seedProviderListRow(f, "bk-prov-b1", fixtureKid, fixtureProvider2, fixtureNow.Add(72*time.Hour))
	// Another tenant, same provider id: the kid filter keeps it out.
	seedProviderListRow(f, "bk-prov-x1", fixtureOtherKid, fixtureProvider, fixtureNow.Add(96*time.Hour))

	views, next, apiErr := f.svc.List(t.Context(), providerCaller(), ListInput{PageSize: 50})
	if apiErr != nil {
		t.Fatalf("provider List: %v", apiErr)
	}
	if next != "" {
		t.Fatalf("next_cursor = %q, want empty on an exhausted page", next)
	}
	if len(views) != 2 {
		t.Fatalf("got %d views, want 2 own-provider rows only: %+v", len(views), views)
	}
	// slot_start DESC: a1 (48h) before a2 (24h).
	if views[0].ID != "bk-prov-a1" || views[1].ID != "bk-prov-a2" {
		t.Fatalf("order = %s,%s want bk-prov-a1,bk-prov-a2", views[0].ID, views[1].ID)
	}
	for _, v := range views {
		if v.ProviderID != fixtureProvider {
			t.Fatalf("view %s carries provider %q, want own provider", v.ID, v.ProviderID)
		}
		// viewOf grants the org key to the provider that owns the row.
		if v.OrgID != fixtureOrg {
			t.Fatalf("provider view %s lost its own org scope: %q", v.ID, v.OrgID)
		}
	}
}

func TestList_IndependentUsesOwnTenantSchemaScope(t *testing.T) {
	f := newFixture(t)
	// An independent actor arrives with the provider booking role (RoleFromAuthz
	// maps c.independent → provider) and lives in its own tenant schema
	// (ind_{provider_id}, ADR-004a), modeled here by a distinct kid.
	const indKid = "tid-ind-provider-x"
	const indProvider = "prov-ind-x"
	seedProviderListRow(f, "bk-ind-1", indKid, indProvider, fixtureNow.Add(24*time.Hour))
	seedProviderListRow(f, "bk-ind-2", indKid, indProvider, fixtureNow.Add(12*time.Hour))
	// The same provider id in another tenant's schema must not leak across.
	seedProviderListRow(f, "bk-ind-x", fixtureKid, indProvider, fixtureNow.Add(48*time.Hour))

	independent := Caller{
		Authenticated: true,
		Role:          RoleProvider,
		UserID:        "sub-ind-x",
		Kid:           indKid,
		ProviderID:    indProvider,
	}
	views, _, apiErr := f.svc.List(t.Context(), independent, ListInput{})
	if apiErr != nil {
		t.Fatalf("independent List: %v", apiErr)
	}
	if len(views) != 2 || views[0].ID != "bk-ind-1" || views[1].ID != "bk-ind-2" {
		t.Fatalf("independent list = %+v, want its own 2 rows in its own schema", views)
	}
}

// crossTenantListStore leaks a row from another tenant through the new
// provider path. A correct store never produces such a row; this double
// exists to prove the service's per-row AuthorizeRead is the backstop and
// that a kid mismatch is refused rather than rendered.
type crossTenantListStore struct {
	*MemoryStore
	row Record
}

func (s *crossTenantListStore) ListByProvider(_ context.Context, _, _, _ string, _ int) ([]Record, string, error) {
	return []Record{s.row}, "", nil
}

var _ Store = (*crossTenantListStore)(nil)

func TestList_CrossTenantMismatchDenies(t *testing.T) {
	leak := &crossTenantListStore{
		MemoryStore: NewMemoryStore(),
		row: Record{
			ID: "bk-leak", Kid: fixtureOtherKid, ProviderID: fixtureProvider,
			ConsumerID: fixtureConsumer, Status: StatusPending, SlotStart: fixtureNow,
		},
	}
	svc := NewService(leak)
	_, _, apiErr := svc.List(t.Context(), providerCaller(), ListInput{})
	if apiErr == nil || apiErr.Status != StatusForbidden || apiErr.Code != CodeForbiddenCrossTenant {
		t.Fatalf("cross-tenant list = %+v, want 403/%s", apiErr, CodeForbiddenCrossTenant)
	}
}

func TestList_ProviderCursorPaging(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < 5; i++ {
		seedProviderListRow(f, "bk-page-"+string(rune('a'+i)), fixtureKid, fixtureProvider, fixtureNow.Add(time.Duration(10+i)*time.Hour))
	}
	// Another provider's row sorts first by slot_start; it must not consume
	// a page slot on the owning provider's path.
	seedProviderListRow(f, "bk-page-other", fixtureKid, fixtureProvider2, fixtureNow.Add(200*time.Hour))

	page1, cursor, apiErr := f.svc.List(t.Context(), providerCaller(), ListInput{PageSize: 2})
	if apiErr != nil {
		t.Fatalf("page 1: %v", apiErr)
	}
	if len(page1) != 2 || page1[0].ID != "bk-page-e" || page1[1].ID != "bk-page-d" {
		t.Fatalf("page 1 = %+v, want bk-page-e,bk-page-d", page1)
	}
	if cursor == "" {
		t.Fatal("page 1 next_cursor is empty with 3 rows remaining")
	}

	page2, cursor2, apiErr := f.svc.List(t.Context(), providerCaller(), ListInput{Cursor: cursor, PageSize: 2})
	if apiErr != nil {
		t.Fatalf("page 2: %v", apiErr)
	}
	if len(page2) != 2 || page2[0].ID != "bk-page-c" || page2[1].ID != "bk-page-b" {
		t.Fatalf("page 2 = %+v, want bk-page-c,bk-page-b", page2)
	}

	page3, cursor3, apiErr := f.svc.List(t.Context(), providerCaller(), ListInput{Cursor: cursor2, PageSize: 2})
	if apiErr != nil {
		t.Fatalf("page 3: %v", apiErr)
	}
	if len(page3) != 1 || page3[0].ID != "bk-page-a" || cursor3 != "" {
		t.Fatalf("page 3 = %+v cursor %q, want bk-page-a and empty cursor", page3, cursor3)
	}
}

func TestList_ProviderEmptyIDYieldsEmptyList(t *testing.T) {
	f := newFixture(t)
	seedProviderListRow(f, "bk-prov-a1", fixtureKid, fixtureProvider, fixtureNow.Add(48*time.Hour))

	p := providerCaller()
	p.ProviderID = ""
	views, next, apiErr := f.svc.List(t.Context(), p, ListInput{})
	if apiErr != nil {
		t.Fatalf("empty-provider List: %v", apiErr)
	}
	if len(views) != 0 || next != "" {
		t.Fatalf("empty-provider list = %d rows, cursor %q; want 0 rows (never an unscoped scan)", len(views), next)
	}
}

func TestList_StoreProviderCursorAndClampSemantics(t *testing.T) {
	f := newFixture(t)
	// Same slot_start for two rows: id ASC breaks the tie deterministically.
	at := fixtureNow.Add(48 * time.Hour)
	seedProviderListRow(f, "bk-tie-b", fixtureKid, fixtureProvider, at)
	seedProviderListRow(f, "bk-tie-a", fixtureKid, fixtureProvider, at)
	seedProviderListRow(f, "bk-tie-other", fixtureKid, fixtureProvider2, at)

	rows, _, err := f.store.ListByProvider(t.Context(), fixtureKid, fixtureProvider, "", 0)
	if err != nil {
		t.Fatalf("ListByProvider: %v", err)
	}
	if len(rows) != 2 || rows[0].ID != "bk-tie-a" || rows[1].ID != "bk-tie-b" {
		t.Fatalf("tie order = %+v, want bk-tie-a,bk-tie-b", rows)
	}

	// A malformed cursor fails closed at the store, never a guessed page.
	if _, _, err := f.store.ListByProvider(t.Context(), fixtureKid, fixtureProvider, "!!!not-a-cursor", 10); err == nil {
		t.Fatal("malformed cursor returned no error")
	}
}
