// Journey store ports (TKT-049 Slice A).
//
// The Service depends on these interfaces — never on a concrete DB —
// so Slice A is fully unit-testable (see memstore.go) and the later
// handler slice can bind a Bun-backed adapter without touching
// service logic. Slug is a lookup key at the boundary only: stores
// resolve it to the canonical tenants.id row.
package journey

import (
	"context"
	"errors"
	"time"

	"github.com/uptrace/bun"
)

// ErrTenantNotFound is returned by stores when no row matches.
var ErrTenantNotFound = errors.New("journey: tenant not found")

// ErrSlugTaken is returned by stores on slug UNIQUE violation.
var ErrSlugTaken = errors.New("journey: slug taken")

// TenantStore persists Tenant rows keyed by canonical id, with a
// slug lookup for boundary resolution.
type TenantStore interface {
	// FindBySlug resolves the {slug} URL segment to the row.
	FindBySlug(ctx context.Context, slug string) (*Tenant, error)
	// FindByID loads the canonical row.
	FindByID(ctx context.Context, id string) (*Tenant, error)
	// Insert creates a wizard_in_progress reservation row.
	// Returns ErrSlugTaken on slug conflict.
	Insert(ctx context.Context, t *Tenant) error
	// Update persists a row mutation. Returns ErrTenantNotFound
	// when the id is unknown, ErrSlugTaken on slug conflict.
	Update(ctx context.Context, t *Tenant) error
	// ListWizardStale returns wizard_in_progress rows created
	// before cutoff for the abandonment reap.
	ListWizardStale(ctx context.Context, cutoff time.Time) ([]*Tenant, error)
}

// InvitationStore persists Invitation rows keyed by tenant id.
type InvitationStore interface {
	// Insert creates a pending invitation. The Token field must be
	// populated by the caller (the Service mints it).
	Insert(ctx context.Context, inv *Invitation) error
	// FindEncryptedEmail returns the L3 AES-GCM ciphertext for the
	// invitation row identified by id. NULL/empty result means the
	// row has not yet been backfilled (encrypted_email IS NULL).
	FindEncryptedEmail(ctx context.Context, id string) ([]byte, error)

	// ListByTenant returns every invitation for the tenant id,
	// newest first.
	ListByTenant(ctx context.Context, tenantID string) ([]*Invitation, error)
}

// IdempotentRecord is a stored POST outcome for Idempotency-Key
// replay: the original success body re-served with HTTP 200.
type IdempotentRecord struct {
	bun.BaseModel `bun:"table:public.idempotency_records"`

	Op        string    `bun:"op,notnull"`
	Key       string    `bun:"key,notnull"`
	Status    int       `bun:"status,notnull"`
	Body      []byte    `bun:"body,notnull"`
	CreatedAt time.Time `bun:"created_at,notnull,default:now()"`
}

// IdempotencyStore keeps POST outcomes keyed by (op, key).
// Save is first-write-wins: a repeat Save for an existing
// (op, key) keeps the original record.
type IdempotencyStore interface {
	Load(ctx context.Context, op, key string) (*IdempotentRecord, error)
	Save(ctx context.Context, rec *IdempotentRecord) error
}
