// In-memory journey stores (TKT-049 Slice A).
//
// Test + local-dev backing for the store ports. All types are
// mutex-guarded and safe for concurrent use. The handler slice
// replaces these with a Bun adapter; service logic is unchanged.
package journey

import (
	"context"
	"sort"
	"sync"
	"time"
)

// MemTenantStore is an in-memory TenantStore.
type MemTenantStore struct {
	mu     sync.Mutex
	byID   map[string]*Tenant
	bySlug map[string]string // slug → id
}

// NewMemTenantStore returns an empty MemTenantStore.
func NewMemTenantStore() *MemTenantStore {
	return &MemTenantStore{byID: map[string]*Tenant{}, bySlug: map[string]string{}}
}

func cloneTenant(t *Tenant) *Tenant {
	if t == nil {
		return nil
	}
	cp := *t
	return &cp
}

// FindBySlug implements TenantStore.
func (m *MemTenantStore) FindBySlug(_ context.Context, slug string) (*Tenant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.bySlug[slug]
	if !ok {
		return nil, ErrTenantNotFound
	}
	return cloneTenant(m.byID[id]), nil
}

// FindByID implements TenantStore.
func (m *MemTenantStore) FindByID(_ context.Context, id string) (*Tenant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.byID[id]
	if !ok {
		return nil, ErrTenantNotFound
	}
	return cloneTenant(t), nil
}

// Insert implements TenantStore.
func (m *MemTenantStore) Insert(_ context.Context, t *Tenant) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, taken := m.bySlug[t.Slug]; taken {
		return ErrSlugTaken
	}
	if _, exists := m.byID[t.ID]; exists {
		return ErrSlugTaken
	}
	m.byID[t.ID] = cloneTenant(t)
	m.bySlug[t.Slug] = t.ID
	return nil
}

// Update implements TenantStore.
func (m *MemTenantStore) Update(_ context.Context, t *Tenant) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.byID[t.ID]
	if !ok {
		return ErrTenantNotFound
	}
	if t.Slug != cur.Slug {
		if other, taken := m.bySlug[t.Slug]; taken && other != t.ID {
			return ErrSlugTaken
		}
		delete(m.bySlug, cur.Slug)
		m.bySlug[t.Slug] = t.ID
	}
	m.byID[t.ID] = cloneTenant(t)
	return nil
}

// ListWizardStale implements TenantStore.
func (m *MemTenantStore) ListWizardStale(_ context.Context, cutoff time.Time) ([]*Tenant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Tenant
	for _, t := range m.byID {
		if t.Status == StatusWizardInProgress && t.CreatedAt.Before(cutoff) {
			out = append(out, cloneTenant(t))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

// MemInvitationStore is an in-memory InvitationStore.
type MemInvitationStore struct {
	mu   sync.Mutex
	rows map[string][]*Invitation // tenantID → invitations
}

// NewMemInvitationStore returns an empty MemInvitationStore.
func NewMemInvitationStore() *MemInvitationStore {
	return &MemInvitationStore{rows: map[string][]*Invitation{}}
}

// Insert implements InvitationStore.
func (m *MemInvitationStore) Insert(_ context.Context, inv *Invitation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *inv
	// TKT-128 P1 decrypt seam: fixtures inject mock encrypted_email so
	// invitation-send tests run against the decrypt-then-send path
	// (backfill-converged state) rather than the NULL fail-closed skip.
	// The fake ciphertext reversibly embeds the trimmed recipient
	// (`fake:<email>`) so the test decrypt seam (Service.DecryptEmail
	// in newFixture) resolves the exact SMTP recipient without a
	// plaintext fallback in service.go. Production (Bun adapter + real
	// Transit `pii-email` key) never sees this prefix.
	if cp.EncryptedEmail == nil {
		cp.EncryptedEmail = []byte("fake:" + cp.Email)
	}
	m.rows[inv.TenantID] = append(m.rows[inv.TenantID], &cp)
	return nil
}

func (m *MemInvitationStore) FindEncryptedEmail(_ context.Context, id string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, invs := range m.rows {
		for _, inv := range invs {
			if inv.ID == id {
				return inv.EncryptedEmail, nil
			}
		}
	}
	return nil, nil
}

// ListByTenant implements InvitationStore (newest first).
func (m *MemInvitationStore) ListByTenant(_ context.Context, tenantID string) ([]*Invitation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	src := m.rows[tenantID]
	out := make([]*Invitation, len(src))
	for i, inv := range src {
		cp := *inv
		out[i] = &cp
	}
	sort.Slice(out, func(i, j int) bool { return out[j].CreatedAt.Before(out[i].CreatedAt) })
	return out, nil
}

// MemIdempotencyStore is an in-memory IdempotencyStore.
type MemIdempotencyStore struct {
	mu   sync.Mutex
	recs map[string]*IdempotentRecord // op + "\x00" + key → record
}

// NewMemIdempotencyStore returns an empty MemIdempotencyStore.
func NewMemIdempotencyStore() *MemIdempotencyStore {
	return &MemIdempotencyStore{recs: map[string]*IdempotentRecord{}}
}

func idemmapKey(op, key string) string { return op + "\x00" + key }

// Load implements IdempotencyStore (nil, nil on miss).
func (m *MemIdempotencyStore) Load(_ context.Context, op, key string) (*IdempotentRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.recs[idemmapKey(op, key)]
	if !ok {
		return nil, nil
	}
	cp := *rec
	return &cp, nil
}

// Save implements IdempotencyStore (first-write-wins).
func (m *MemIdempotencyStore) Save(_ context.Context, rec *IdempotentRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := idemmapKey(rec.Op, rec.Key)
	if _, exists := m.recs[k]; exists {
		return nil
	}
	cp := *rec
	m.recs[k] = &cp
	return nil
}
