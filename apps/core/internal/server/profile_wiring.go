package server

import (
	"context"
	"fmt"

	"github.com/csprng/core/internal/authz"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// TKT-050b production wiring for the durable ProfileStore.
//
// Deep seam note: authz.NewBunProfileStore is bound to ONE tenant
// handle (the tenant schema IS the isolation boundary), but the
// ProfileStore interface addresses tenants per call. The router below
// is the bridge: it opens the tenant handle through the server's
// tenantDBOpener (directory-resolved schema, never derived) and
// delegates to a freshly bound Bun store, closing the handle after
// the call — the same open-per-call shape ProviderReadGRPCServer uses
// for its tenant reads.

// profileStoreRouter is the production ProfileStore: every call opens
// a tenant-scoped handle, delegates to a bound BunProfileStore, and
// closes the handle. Open failures fail closed (error) — the router
// never falls back to the in-memory store, which is test-only surface.
type profileStoreRouter struct {
	open func(tenantID string) (*bun.DB, error)
}

func newProfileStore(open func(tenantID string) (*bun.DB, error)) authz.ProfileStore {
	return &profileStoreRouter{open: open}
}

// Compile-time conformance: the router satisfies the ProfileStore seam.
var _ authz.ProfileStore = (*profileStoreRouter)(nil)

func (r *profileStoreRouter) withBoundStore(tenantID string, fn func(store *authz.BunProfileStore) error) error {
	if r == nil || r.open == nil {
		return fmt.Errorf("server: profile store is not wired")
	}
	handle, err := r.open(tenantID)
	if err != nil {
		return fmt.Errorf("server: open tenant handle for profile store: %w", err)
	}
	if handle == nil {
		return fmt.Errorf("server: open tenant handle for profile store returned nil")
	}
	defer func() { _ = handle.Close() }()
	return fn(authz.NewBunProfileStore(handle, tenantID))
}

func (r *profileStoreRouter) Upsert(ctx context.Context, tenantID string, profile authz.ProviderProfile) error {
	return r.withBoundStore(tenantID, func(store *authz.BunProfileStore) error {
		return store.Upsert(ctx, tenantID, profile)
	})
}

func (r *profileStoreRouter) Get(ctx context.Context, tenantID string, providerID uuid.UUID) (authz.ProviderProfile, error) {
	var profile authz.ProviderProfile
	err := r.withBoundStore(tenantID, func(store *authz.BunProfileStore) error {
		got, err := store.Get(ctx, tenantID, providerID)
		if err != nil {
			return err
		}
		profile = got
		return nil
	})
	if err != nil {
		return authz.ProviderProfile{}, err
	}
	return profile, nil
}

// resolveProfileStore selects the ProfileStore for this boot
// (production-grade criterion D — two modes, dev fail-closed against
// production):
//   - an injected store (tests, hermetic wiring) wins outright;
//   - with a database available, the production router over the
//     tenant opener is built (durable, tenant-scoped);
//   - with NO database, development/test boots with a nil store
//     (consumers fail closed — the in-memory store is never
//     constructed on this path, so it can never serve production
//     traffic), while a PRODUCTION boot without a database-backed
//     store is an error: RunWithDeps refuses it loudly rather than
//     running a profile surface with no durable home.
func resolveProfileStore(injected authz.ProfileStore, dbAvailable bool, environment string, open func(tenantID string) (*bun.DB, error)) (authz.ProfileStore, error) {
	if injected != nil {
		return injected, nil
	}
	if !dbAvailable {
		if isProductionEnvironment(environment) {
			return nil, fmt.Errorf("profile persistence requires a database in production (no durable ProfileStore)")
		}
		return nil, nil
	}
	if open == nil {
		return nil, fmt.Errorf("profile store requires a tenant handle opener when a database is configured")
	}
	return newProfileStore(open), nil
}
