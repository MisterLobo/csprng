package availability

import (
	"context"
	"testing"
)

func TestAvailabilityOverrideBlockingVacationRoundTrip(t *testing.T) {
	store := NewMemoryStore()
	store.PutProvider(Provider{ID: "p1", Timezone: "UTC"})
	rec := OverrideRecord{
		Override: Override{
			ID:         "o1",
			ProviderID: "p1",
			StartDate:  "2026-10-14",
			EndDate:    "2026-10-14",
			Timezone:   "UTC",
			IsBlocking: true,
		},
		Provider: Provider{ID: "p1", Timezone: "UTC"},
	}
	store.PutOverride(rec)
	got, err := store.ReadOverride(context.Background(), "o1")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Override.IsBlocking {
		t.Fatal("blocking expected")
	}
}

func TestAvailabilityOverrideNonBlockingExtraRoundTrip(t *testing.T) {
	store := NewMemoryStore()
	store.PutProvider(Provider{ID: "p1", Timezone: "UTC"})
	rec := OverrideRecord{
		Override: Override{
			ID:         "o2",
			ProviderID: "p1",
			StartDate:  "2026-10-14",
			EndDate:    "2026-10-14",
			Timezone:   "UTC",
			IsBlocking: false,
		},
		Provider: Provider{ID: "p1", Timezone: "UTC"},
	}
	store.PutOverride(rec)
	got, err := store.ReadOverride(context.Background(), "o2")
	if err != nil {
		t.Fatal(err)
	}
	if got.Override.IsBlocking {
		t.Fatal("non-blocking expected")
	}
}