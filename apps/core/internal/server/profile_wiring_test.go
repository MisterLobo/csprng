package server

import (
	"context"
	"errors"
	"testing"

	"github.com/csprng/core/internal/authz"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// TKT-050b hermetic tests for the production ProfileStore selection
// (profile_wiring.go). No database: the opener is a stub, and the
// router's failure mode (open error) is the assertion.

// TestResolveProfileStoreInjectedWins pins that an injected store is
// returned untouched in every environment.
func TestResolveProfileStoreInjectedWins(t *testing.T) {
	injected := authz.NewInMemoryProfileStore()
	for _, env := range []string{"development", "production", "test"} {
		got, err := resolveProfileStore(injected, false, env, nil)
		if err != nil {
			t.Fatalf("env %q: %v", env, err)
		}
		if got != injected {
			t.Fatalf("env %q: injected store not returned", env)
		}
	}
}

// TestResolveProfileStoreNoDBDevBootsNil pins the no-infra dev/test
// mode: no database, non-production → nil store, no error (consumers
// fail closed downstream).
func TestResolveProfileStoreNoDBDevBootsNil(t *testing.T) {
	got, err := resolveProfileStore(nil, false, "development", nil)
	if err != nil {
		t.Fatalf("dev no-db: %v", err)
	}
	if got != nil {
		t.Fatalf("dev no-db: got %T, want nil", got)
	}
}

// TestResolveProfileStoreNoDBProductionRefused pins the criterion-D
// production gate: no database in production is a boot error, never a
// silent nil (or worse, an in-memory stand-in).
func TestResolveProfileStoreNoDBProductionRefused(t *testing.T) {
	for _, env := range []string{"production", "prod", "staging"} {
		if _, err := resolveProfileStore(nil, false, env, nil); err == nil {
			t.Fatalf("env %q: expected refusal, got nil error", env)
		}
	}
}

// TestResolveProfileStoreWithDBBuildsRouter pins that a configured
// database selects the production router (and that a nil opener with
// a configured database is a loud error, not a silent nil).
func TestResolveProfileStoreWithDBBuildsRouter(t *testing.T) {
	open := func(tenantID string) (*bun.DB, error) {
		return nil, errors.New("stub opener")
	}
	got, err := resolveProfileStore(nil, true, "development", open)
	if err != nil {
		t.Fatalf("with-db: %v", err)
	}
	if got == nil {
		t.Fatal("with-db: got nil store, want router")
	}
	if _, err := resolveProfileStore(nil, true, "development", nil); err == nil {
		t.Fatal("with-db nil opener: expected error, got nil")
	}
}

// TestProfileStoreRouterFailsClosedOnOpenError pins that the router
// never falls back: an opener failure surfaces as an error on both
// seam methods.
func TestProfileStoreRouterFailsClosedOnOpenError(t *testing.T) {
	router := newProfileStore(func(tenantID string) (*bun.DB, error) {
		return nil, errors.New("stub opener failure")
	})
	if err := router.Upsert(context.Background(), "tenant-a", authz.ProviderProfile{ProviderID: uuid.New()}); err == nil {
		t.Fatal("Upsert with failing opener: expected error, got nil")
	}
	if _, err := router.Get(context.Background(), "tenant-a", uuid.New()); err == nil {
		t.Fatal("Get with failing opener: expected error, got nil")
	}
}
