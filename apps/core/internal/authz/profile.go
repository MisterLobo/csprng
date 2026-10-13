package authz

import (
	"context"
	"errors"
	"sync"

	"github.com/google/uuid"
)

// ProviderProfile is the tenant-scoped provider profile (display name,
// bio, avatar, service types, timezone). It is stored separately from the
// Provider key/storage rows and never carries a self-asserted
// visibility/bookability flag.
type ProviderProfile struct {
	ProviderID   uuid.UUID
	DisplayName  string
	Bio          string
	Avatar       string
	ServiceTypes []string
	Timezone     string
}

// ProfileStore is the tenant-scoped profile persistence seam.
type ProfileStore interface {
	Upsert(ctx context.Context, tenantID string, profile ProviderProfile) error
	Get(ctx context.Context, tenantID string, providerID uuid.UUID) (ProviderProfile, error)
}

type inMemoryProfileStore struct {
	mu   sync.Mutex
	data map[string]ProviderProfile
}

// NewInMemoryProfileStore returns an empty tenant-scoped profile store.
func NewInMemoryProfileStore() ProfileStore {
	return &inMemoryProfileStore{data: make(map[string]ProviderProfile)}
}

func (s *inMemoryProfileStore) key(tenantID string, providerID uuid.UUID) string {
	return tenantID + "\x00" + providerID.String()
}

func (s *inMemoryProfileStore) Upsert(_ context.Context, tenantID string, profile ProviderProfile) error {
	if s == nil {
		return errors.New("authz: no profile store")
	}
	if tenantID == "" || profile.ProviderID == uuid.Nil {
		return errors.New("authz: invalid profile scope")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[s.key(tenantID, profile.ProviderID)] = profile
	return nil
}

func (s *inMemoryProfileStore) Get(_ context.Context, tenantID string, providerID uuid.UUID) (ProviderProfile, error) {
	if s == nil {
		return ProviderProfile{}, errors.New("authz: no profile store")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.data[s.key(tenantID, providerID)]
	if !ok {
		return ProviderProfile{}, errors.New("authz: profile not found")
	}
	return v, nil
}