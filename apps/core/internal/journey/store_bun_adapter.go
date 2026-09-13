package journey

import (
	"context"
	"database/sql"
	"errors"

	"fmt"
	"strings"
	"time"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Bun adapter (TKT-084) — durable store replacement for memstore.
// Implements TenantStore, InvitationStore, IdempotencyStore
// via Bun (*bun.DB) against public.tenants, public.invitations,
// public.idempotency_records (000007 migration).

// BunTenantStore implements TenantStore backed by Bun.
type BunTenantStore struct{ db *bun.DB }

func NewBunTenantStore(db *bun.DB) *BunTenantStore {
	return &BunTenantStore{db: db}
}

func toDBTenant(t *Tenant) *models.TenantBun {
	return &models.TenantBun{
		ID:         uuid.MustParse(t.ID),
		Subdomain:  t.Subdomain,
		Slug:       t.Slug,
		Name:       t.Name,
		SchemaName: t.SchemaName,
		Status:     string(t.Status),
		Plan:       t.Plan,
		Industry:   t.Industry,
		Timezone:   t.Timezone,
		Currency:   t.Currency,
		Website:    t.Website,
		CreatedAt:  t.CreatedAt,
		UpdatedAt:  t.UpdatedAt,
	}
}

func fromDBTenant(dbT *models.TenantBun) *Tenant {
	return &Tenant{
		ID:         dbT.ID.String(),
		Slug:       dbT.Slug,
		Subdomain:  dbT.Subdomain,
		Name:       dbT.Name,
		SchemaName: dbT.SchemaName,
		Status:     TenantStatus(dbT.Status),
		Plan:       dbT.Plan,
		Industry:   dbT.Industry,
		Timezone:   dbT.Timezone,
		Currency:   dbT.Currency,
		Website:    dbT.Website,
		CreatedAt:  dbT.CreatedAt,
		UpdatedAt:  dbT.UpdatedAt,
	}
}

func (s *BunTenantStore) FindBySlug(ctx context.Context, slug string) (*Tenant, error) {
	dbT := new(models.TenantBun)
	err := s.db.NewSelect().Table("public.tenants").Model(dbT).Where("slug = ?", slug).Scan(ctx, dbT)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTenantNotFound
	}
	if err != nil {
		return nil, err
	}
	return fromDBTenant(dbT), nil
}

func (s *BunTenantStore) FindByID(ctx context.Context, id string) (*Tenant, error) {
	t := new(Tenant)
	err := s.db.NewSelect().Table("public.tenants").Where("id = ?", id).Scan(ctx, t)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTenantNotFound
	}
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (s *BunTenantStore) Insert(ctx context.Context, t *Tenant) error {
	if t == nil {
		return fmt.Errorf("bun adapter: tenant model is nil")
	}
	r, err := s.db.NewInsert().Model(t).Exec(ctx)
	if err != nil {
		fmt.Printf("[DEBUG] NewInsert failed: %v\n", err)
		msg := err.Error()
		if strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate") || strings.Contains(msg, "conflict") {
			return ErrSlugTaken
		}
		return err // real DB error — don't mask
	}
	i, err := r.RowsAffected()
	fmt.Printf("r.RowsAffected(): %v %v\n", i, err)
	// Assertion: verify the row actually exists in DB after insert (use adapter's FindBySlug)
	verifyT, verifyErr := s.FindBySlug(ctx, t.Slug)
	if verifyErr != nil || verifyT == nil || verifyT.ID == "" {
		fmt.Printf("bun adapter: insert assertion failed — row not found in DB after insert (slug=%s, err=%v)\n", t.Slug, verifyErr)
		return fmt.Errorf("bun adapter: insert assertion failed — row not found in DB after insert (slug=%s, err=%v)", t.Slug, verifyErr)
	}
	return nil
}

func (s *BunTenantStore) Update(ctx context.Context, t *Tenant) error {
	res, err := s.db.NewUpdate().Table("public.tenants").Model(t).WherePK().Exec(ctx)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return ErrTenantNotFound
	}
	return nil
}

func (s *BunTenantStore) ListWizardStale(ctx context.Context, cutoff time.Time) ([]*Tenant, error) {
	var list []*Tenant
	err := s.db.NewSelect().Table("public.tenants").Where("status = ?", StatusWizardInProgress).Where("created_at < ?", cutoff).Scan(ctx, &list)
	if err != nil {
		return nil, err
	}
	return list, nil
}

// BunInvitationStore implements InvitationStore backed by Bun.
type BunInvitationStore struct{ db *bun.DB }

func NewBunInvitationStore(db *bun.DB) *BunInvitationStore {
	return &BunInvitationStore{db: db}
}

func (s *BunInvitationStore) Insert(ctx context.Context, inv *Invitation) error {
	_, err := s.db.NewInsert().Table("public.invitations").Model(inv).Exec(ctx)
	return err
}

func (s *BunInvitationStore) ListByTenant(ctx context.Context, tenantID string) ([]*Invitation, error) {
	var list []*Invitation
	err := s.db.NewSelect().Table("public.invitations").Model(&list).Where("tenant_id = ?", tenantID).Order("created_at DESC").Scan(ctx)
	if err != nil {
		return nil, err
	}
	return list, nil
}

// BunIdempotencyStore implements IdempotencyStore backed by Bun.
type BunIdempotencyStore struct{ db *bun.DB }

func NewBunIdempotencyStore(db *bun.DB) *BunIdempotencyStore {
	return &BunIdempotencyStore{db: db}
}

func (s *BunIdempotencyStore) Load(ctx context.Context, op, key string) (*IdempotentRecord, error) {
	rec := new(IdempotentRecord)
	err := s.db.NewSelect().Table("public.idempotency_records").Model(rec).Where("op = ? AND key = ?", op, key).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil // first-time: no record
	}
	if err != nil {
		return nil, err
	}
	return rec, nil
}

func (s *BunIdempotencyStore) Save(ctx context.Context, rec *IdempotentRecord) error {
	_, err := s.db.NewInsert().Table("public.idempotency_records").Model(rec).On("CONFLICT DO NOTHING").Exec(ctx)
	return err
}

// Interface satisfaction (compile-time checks):
var _ TenantStore = (*BunTenantStore)(nil)
var _ InvitationStore = (*BunInvitationStore)(nil)
var _ IdempotencyStore = (*BunIdempotencyStore)(nil)
