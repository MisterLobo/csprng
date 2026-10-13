package authz

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestProviderProfileUpsertIsTenantScoped(t *testing.T) {
	store := NewInMemoryProfileStore()
	pid := uuid.New()
	profile := ProviderProfile{ProviderID: pid, DisplayName: "Name", Bio: "Bio", Avatar: "av", ServiceTypes: []string{"s"}, Timezone: "UTC"}
	if err := store.Upsert(context.Background(), "tenant-a", profile); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(context.Background(), "tenant-b", pid); err == nil {
		t.Fatal("cross-tenant read allowed")
	}
}

func TestProviderProfileReloadRoundTrip(t *testing.T) {
	store := NewInMemoryProfileStore()
	pid := uuid.New()
	profile := ProviderProfile{ProviderID: pid, DisplayName: "Name", Bio: "Bio", Avatar: "av", ServiceTypes: []string{"s"}, Timezone: "UTC"}
	if err := store.Upsert(context.Background(), "tenant-a", profile); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(context.Background(), "tenant-a", pid)
	if err != nil {
		t.Fatal(err)
	}
	if got.DisplayName != profile.DisplayName || got.Bio != profile.Bio || got.Avatar != profile.Avatar || got.Timezone != profile.Timezone {
		t.Fatalf("round trip mismatch: %+v vs %+v", got, profile)
	}
}