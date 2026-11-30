package journey

import (
	"context"
	"database/sql"
	"errors"

	"fmt"
	"strings"
	"time"

	"github.com/csprng/core/internal/db"
	"github.com/csprng/core/internal/feetypes"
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

// tenantIDToUUID converts a Tenant's string ID to uuid.UUID. When the
// string is already a UUID, it parses directly; otherwise it generates
// a deterministic UUID v5 from the string (namespace=name, data=id),
// so non-UUID test identifiers like "test-integ-001" round-trip
// through the UUID-valued DB column without collision.
func tenantIDToUUID(id string) uuid.UUID {
	if u, err := uuid.Parse(id); err == nil {
		return u
	}
	return uuid.NewSHA1(uuid.Nil, []byte(id))
}

func toDBTenant(t *Tenant) *models.Tenant {
	return &models.Tenant{
		ID:                 tenantIDToUUID(t.ID),
		Subdomain:          t.Subdomain,
		Slug:               t.Slug,
		Name:               t.Name,
		SchemaName:         t.SchemaName,
		Status:             string(t.Status),
		Plan:               t.Plan,
		Class:              t.Class,
		Industry:           t.Industry,
		IndustrySource:     t.IndustrySource,
		RequirementList:    t.RequirementList,
		Timezone:           t.Timezone,
		Currency:           t.Currency,
		Website:            t.Website,
		AdminEmail:         t.AdminEmail,
		CreatedAt:          t.CreatedAt,
		UpdatedAt:          t.UpdatedAt,
		SubscriptionID:     t.SubscriptionID,
		SubscriptionStatus: t.SubscriptionStatus,
		PaymentMethodID:    t.PaymentMethodID,
		Fee: feetypes.FeeConfig{
			Application: feetypes.FeeApplication(orDefault(t.FeeApplication, defaultFeeApplication)),
			Kind:        feetypes.FeeKind(orDefault(t.FeeKind, defaultFeeKind)),
			Value:       t.FeeValue,
		},
	}
}

// bunTenantModel unwraps the canonical Tenant row from a TenantBun scan
// row. The registered model embeds the value; tolerate a pointer embed as
// well so the TKT-383 binding fix is independent of the embed shape.
func bunTenantModel(dbT *models.TenantBun) *models.Tenant {
	if m, ok := any(dbT.Tenant).(*models.Tenant); ok {
		return m
	}
	if m, ok := any(dbT.Tenant).(models.Tenant); ok {
		return &m
	}
	return new(models.Tenant)
}

func fromDBTenant(dbT *models.Tenant) *Tenant {
	return &Tenant{
		ID:                 dbT.ID.String(),
		Slug:               dbT.Slug,
		Subdomain:          dbT.Subdomain,
		Name:               dbT.Name,
		SchemaName:         dbT.SchemaName,
		Status:             TenantStatus(dbT.Status),
		Plan:               dbT.Plan,
		Class:              dbT.Class,
		Industry:           dbT.Industry,
		IndustrySource:     dbT.IndustrySource,
		RequirementList:    dbT.RequirementList,
		Timezone:           dbT.Timezone,
		Currency:           dbT.Currency,
		Website:            dbT.Website,
		AdminEmail:         dbT.AdminEmail,
		CreatedAt:          dbT.CreatedAt,
		UpdatedAt:          dbT.UpdatedAt,
		SubscriptionID:     dbT.SubscriptionID,
		SubscriptionStatus: dbT.SubscriptionStatus,
		PaymentMethodID:    dbT.PaymentMethodID,
		FeeApplication:     orDefault(string(dbT.Fee.Application), defaultFeeApplication),
		FeeKind:            orDefault(string(dbT.Fee.Kind), defaultFeeKind),
		FeeValue:           dbT.Fee.Value,
	}
}

func (s *BunTenantStore) FindBySlug(ctx context.Context, slug string) (*Tenant, error) {
	// TKT-383: bind TenantBun so the model's Bun alias is `tenant_bun`,
	// matching the qualifier on the lookup column. Binding models.Tenant
	// (alias `tenant`) with a `tenant_bun.*` predicate is 42P01.
	dbT := new(models.TenantBun)
	// Use tenant_bun alias to avoid ambiguous column references when
	// bun auto-joins the model's table with the explicit Table() target.
	err := s.db.NewSelect().Table("public.tenants").Model(dbT).Where("tenant_bun.slug = ?", slug).Scan(ctx, dbT)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTenantNotFound
	}
	if err != nil {
		return nil, err
	}
	return fromDBTenant(bunTenantModel(dbT)), nil
}

func (s *BunTenantStore) FindByID(ctx context.Context, id string) (*Tenant, error) {
	// TKT-383: TenantBun binds alias `tenant_bun` for the qualified predicate.
	dbT := new(models.TenantBun)
	err := s.db.NewSelect().Table("public.tenants").Model(dbT).Where("tenant_bun.id = ?", tenantIDToUUID(id)).Scan(ctx, dbT)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTenantNotFound
	}
	if err != nil {
		return nil, err
	}
	return fromDBTenant(bunTenantModel(dbT)), nil
}

func (s *BunTenantStore) Insert(ctx context.Context, t *Tenant) error {
	if t == nil {
		return fmt.Errorf("bun adapter: tenant model is nil")
	}
	dbT := toDBTenant(t)
	r, err := s.db.NewInsert().Model(dbT).Exec(ctx)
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
	dbT := toDBTenant(t)
	res, err := s.db.NewUpdate().Model(dbT).WherePK().Exec(ctx)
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
	err := s.db.NewSelect().Table("public.tenants").Where("tenant_bun.status = ?", StatusWizardInProgress).Where("tenant_bun.created_at < ?", cutoff).Scan(ctx, &list)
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
	// TKT-129: public.invitations is RLS-protected — the INSERT runs
	// inside RunInTxWithRLS (RLS context first-in-tx, fail-closed
	// with ErrNoRLSTenantContext when ctx carries no tenant scope).
	dbInv := &models.InvitationBun{
		ID:        inv.ID,
		TenantID:  inv.TenantID,
		Email:     inv.Email,
		Role:      inv.Role,
		Token:     inv.Token,
		ExpiresAt: inv.ExpiresAt,
		CreatedAt: inv.CreatedAt,
		// TKT-128 GAP-3: pass-through only — preserve caller-supplied
		// EmailLookup + EncryptedEmail into the new cols. No Transit
		// compute here (compute stays in authz enrollment/backfill).
		// nil/empty maps to NULL via `nullzero` tags on InvitationBun.
		EncryptedEmail: inv.EncryptedEmail,
		EmailLookup:    inv.EmailLookup,
	}
	return db.RunInTxWithRLS(ctx, s.db, nil, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.NewInsert().Model(dbInv).Exec(ctx)
		return err
	})
}

func (s *BunInvitationStore) FindEncryptedEmail(ctx context.Context, id string) ([]byte, error) {
	var dbInv models.InvitationBun
	err := db.RunInTxWithRLS(ctx, s.db, nil, func(ctx context.Context, tx bun.Tx) error {
		return tx.NewSelect().Model(&dbInv).
			Where("id = ?", id).
			Scan(ctx)
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return dbInv.EncryptedEmail, nil
}

func (s *BunInvitationStore) ListByTenant(ctx context.Context, tenantID string) ([]*Invitation, error) {
	// TKT-129: public.invitations is RLS-protected — same wrapper as
	// Insert; the app-level tenant_id filter stays as defense in
	// depth under the RLS policy.
	var dbList []*models.InvitationBun
	if err := db.RunInTxWithRLS(ctx, s.db, nil, func(ctx context.Context, tx bun.Tx) error {
		return tx.NewSelect().Model(&dbList).
			Where("tenant_id = ?", tenantID).
			Order("created_at DESC").
			Scan(ctx)
	}); err != nil {
		return nil, err
	}
	list := make([]*Invitation, len(dbList))
	for i, dbInv := range dbList {
		list[i] = &Invitation{
			ID:        dbInv.ID,
			TenantID:  dbInv.TenantID,
			Email:     dbInv.Email,
			Role:      dbInv.Role,
			Token:     dbInv.Token,
			ExpiresAt: dbInv.ExpiresAt,
			CreatedAt: dbInv.CreatedAt,
			// TKT-128 GAP-5: project new cols into domain so callers
			// see backfill/dual-write state. SMTP path (FindEncryptedEmail
			// + decryptEmail + fail-closed) untouched.
			EncryptedEmail: dbInv.EncryptedEmail,
			EmailLookup:    dbInv.EmailLookup,
		}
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
	// IdempotentRecord has bun.BaseModel with table:public.idempotency_records.
	// Use Model() only (the model carries the table tag) — combining
	// .Table() with .Model() creates a self-join that makes column
	// references ambiguous.
	err := s.db.NewSelect().Model(rec).Where("op = ? AND key = ?", op, key).Scan(ctx, rec)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil // first-time: no record
	}
	if err != nil {
		return nil, err
	}
	return rec, nil
}

func (s *BunIdempotencyStore) Save(ctx context.Context, rec *IdempotentRecord) error {
	// Use the model's table tag directly; no Table() call (ambiguous self-join).
	_, err := s.db.NewInsert().Model(rec).On("CONFLICT DO NOTHING").Exec(ctx)
	return err
}

// Interface satisfaction (compile-time checks):
var _ TenantStore = (*BunTenantStore)(nil)
var _ InvitationStore = (*BunInvitationStore)(nil)
var _ IdempotencyStore = (*BunIdempotencyStore)(nil)
