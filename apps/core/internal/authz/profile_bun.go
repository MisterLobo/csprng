package authz

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// ErrProfileNotFound is returned by the durable ProfileStore when the
// provider row does not exist in the store's tenant schema. It is the
// Bun store's not-found sentinel (the in-memory store returns its own
// errors.New — it is test-only surface, not a contract).
var ErrProfileNotFound = errors.New("authz: profile not found")

// BunProfileStore is the production ProfileStore (TKT-050b): the
// tenant-scoped profile read/write over the providers table's profile
// columns (display_name, bio, avatar_url, service_types, timezone).
//
// The store is BOUND to one tenant: db is the tenant DB handle from
// models.NewTenantDB(dsn, tenantID), so the tenant schema IS the
// isolation boundary — no tenant_id predicate, no shared table. The
// bound tenantID is asserted on every call (fail closed on mismatch);
// a caller holding the wrong handle cannot read or write another
// tenant's profile through this store.
//
// Upsert is UPDATE-only, following the established provider-row writer
// precedent (BunProviderKeysWriter): the provider row is created by
// the journey, never by a profile write, because a bare insert would
// have to fabricate the slug (NOT NULL UNIQUE) and status. An Upsert
// against a missing provider row returns ErrProfileNotFound (zero rows
// affected) rather than inventing identity fields.
type BunProfileStore struct {
	db       *bun.DB
	tenantID string
}

// NewBunProfileStore wires the durable store for one tenant. db is the
// tenant DB handle (models.NewTenantDB) and tenantID the tenant it is
// bound to; both are required, so a misconfigured wiring fails at
// construction rather than at the first profile call.
func NewBunProfileStore(db *bun.DB, tenantID string) *BunProfileStore {
	if db == nil {
		panic("authz: NewBunProfileStore requires a non-nil *bun.DB")
	}
	if tenantID == "" {
		panic("authz: NewBunProfileStore requires a non-empty tenantID")
	}
	return &BunProfileStore{db: db, tenantID: tenantID}
}

// Compile-time conformance: the Bun store satisfies the ProfileStore
// seam. A signature drift fails the build here.
var _ ProfileStore = (*BunProfileStore)(nil)

// profileColumns is the explicit column list every statement carries —
// never SELECT *, never a whole-row write (house rules; a whole-row
// update would clobber key/schedule columns this seam does not own).
// service_types is written separately via Set (see Upsert): Bun
// appends a []byte value as bytea, which Postgres stores in a jsonb
// column as a base64-quoted JSON string instead of the JSON document —
// a string parameter is the only correct wire form.
// session_price_minor rides the same explicit list (TKT-293k): a nil pointer
// writes SQL NULL (unset), a pointer-to-0 writes 0 (free) — the two states
// stay distinct in both store modes.
var profileColumns = []string{"display_name", "bio", "avatar_url", "timezone", "session_price_minor"}

// checkScope fails closed before touching the database when the store
// is unwired or the call's tenant does not match the bound tenant.
func (s *BunProfileStore) checkScope(tenantID string, providerID uuid.UUID) error {
	if s == nil || s.db == nil {
		return errors.New("authz: no profile store")
	}
	if tenantID == "" || tenantID != s.tenantID || providerID == uuid.Nil {
		return errors.New("authz: invalid profile scope")
	}
	return nil
}

// Upsert implements ProfileStore: writes the five profile fields onto
// the provider row with an explicit column list. ServiceTypes is
// JSON-encoded in Go (the column is JSONB, the Credentials idiom — no
// text[] precedent in the models package). A missing provider row is
// ErrProfileNotFound (zero rows affected), never a fabricated insert.
func (s *BunProfileStore) Upsert(ctx context.Context, tenantID string, profile ProviderProfile) error {
	if err := s.checkScope(tenantID, profile.ProviderID); err != nil {
		return err
	}
	serviceTypes := profile.ServiceTypes
	if serviceTypes == nil {
		serviceTypes = []string{}
	}
	encoded, err := json.Marshal(serviceTypes)
	if err != nil {
		return fmt.Errorf("authz: encode service types: %w", err)
	}
	var row models.Provider
	row.ID = profile.ProviderID
	row.DisplayName = profile.DisplayName
	row.Bio = profile.Bio
	row.AvatarURL = profile.Avatar
	row.Timezone = profile.Timezone
	row.SessionPriceMinor = profile.SessionPriceMinor
	res, err := s.db.NewUpdate().Model(&row).
		Column(profileColumns...).
		Set("service_types = ?", string(encoded)).
		Where("id = ?", profile.ProviderID).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("authz: upsert provider profile: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("authz: upsert provider profile rows: %w", err)
	}
	if affected == 0 {
		return ErrProfileNotFound
	}
	return nil
}

// Get implements ProfileStore: reads the five profile fields back with
// an explicit column list. A missing provider row is
// ErrProfileNotFound; a row with unset columns returns the profile
// with zero values (completeness is TKT-103's predicate, not this
// store's).
func (s *BunProfileStore) Get(ctx context.Context, tenantID string, providerID uuid.UUID) (ProviderProfile, error) {
	if err := s.checkScope(tenantID, providerID); err != nil {
		return ProviderProfile{}, err
	}
	var row models.Provider
	selectColumns := append([]string{"id"}, profileColumns...)
	selectColumns = append(selectColumns, "service_types")
	err := s.db.NewSelect().Model(&row).
		Column(selectColumns...).
		Where("id = ?", providerID).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ProviderProfile{}, ErrProfileNotFound
		}
		return ProviderProfile{}, fmt.Errorf("authz: get provider profile: %w", err)
	}
	profile := ProviderProfile{
		ProviderID:        row.ID,
		DisplayName:       row.DisplayName,
		Bio:               row.Bio,
		Avatar:            row.AvatarURL,
		Timezone:          row.Timezone,
		SessionPriceMinor: row.SessionPriceMinor,
	}
	if len(row.ServiceTypes) > 0 {
		var serviceTypes []string
		if err := json.Unmarshal(row.ServiceTypes, &serviceTypes); err != nil {
			return ProviderProfile{}, fmt.Errorf("authz: decode service types: %w", err)
		}
		profile.ServiceTypes = serviceTypes
	}
	return profile, nil
}
