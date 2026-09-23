// Store seam for the seed package (mirrors the cmd/admin b1DB idiom):
// Run depends only on this small interface, so hermetic tests substitute an
// in-memory fake while the CLI passes the Bun-backed live implementation.
// No live infrastructure is required in tests.

package seed

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/provision"
)

// Store is the minimal persistence surface Run needs.
type Store interface {
	// ResolveTenantID maps --slug to the canonical public.tenants.id
	// UUID. All FK/membership writes key on the returned UUID, never on
	// the slug (TKT-049 freeze).
	ResolveTenantID(ctx context.Context, slug string) (uuid.UUID, error)
	// EnsureTenantSchema creates the tenant schema/tables idempotently
	// before any tenant-scoped write lands.
	EnsureTenantSchema(ctx context.Context, slug string) error
	InsertUsers(ctx context.Context, users []models.User) error
	InsertMemberships(ctx context.Context, memberships []models.Membership) error
	InsertProviders(ctx context.Context, providers []models.Provider) error
	InsertConsumers(ctx context.Context, consumers []models.Consumer) error
	InsertBookings(ctx context.Context, bookings []models.Booking) error
	InsertSessions(ctx context.Context, sessions []models.Session) error
	// CleanTenant removes previously seeded rows: tenant-scoped tables
	// first, then tenant-scoped membership rows, then orphaned synthetic
	// users. Opt-in destructive; see the method comment.
	CleanTenant(ctx context.Context, slug string, tenantID uuid.UUID) error
}

// parseSeedDSN extracts the DSN host for the prod guard. pgx.ParseConfig
// accepts the same URL and keyword/value shapes the Bun handle below takes,
// so the guard inspects exactly what the driver would dial.
func parseSeedDSN(dsn string) (string, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return "", err
	}
	return cfg.Host, nil
}

// BunStore is the live Store: Public serves public-schema rows (tenant
// lookup, users, memberships) and Tenant serves tenant-schema rows through
// a pool pinned to the tenant search_path (see models.NewTenantDB — the
// handle owns its pool, one pool per tenant, closed by Close).
type BunStore struct {
	Public *bun.DB
	Tenant *bun.DB
}

// OpenStore dials both handles for slug: the public handle over the
// config DSN (sql.Open pgx + Ping, the family-(b) path) and the
// tenant-scoped handle via models.NewTenantDB. The caller owns both pools
// and must Close the store.
func OpenStore(ctx context.Context, dsn, slug string) (*BunStore, error) {
	if err := provision.ValidateSlug(slug); err != nil {
		return nil, fmt.Errorf("seed: invalid slug %q: %w", slug, err)
	}
	// Schema-name pin (mirrors provision.tenantSchemaName): both namers
	// must agree on the schema for slug before any handle is opened, so a
	// future divergence fails loudly here instead of scattering rows.
	schema, err := models.SchemaName(slug)
	if err != nil {
		return nil, fmt.Errorf("seed: invalid slug %q: %w", slug, err)
	}
	if want := provision.SchemaNameForSlug(slug); schema != want {
		return nil, fmt.Errorf("seed: tenant schema drift: models resolves %q, provision expects %q", schema, want)
	}
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("seed: open database: %w", err)
	}
	public := bun.NewDB(sqldb, pgdialect.New())
	if err := public.PingContext(ctx); err != nil {
		_ = public.Close()
		return nil, fmt.Errorf("seed: failed to connect to database: %w", err)
	}
	tenant, err := models.NewTenantDB(dsn, slug)
	if err != nil {
		_ = public.Close()
		return nil, fmt.Errorf("seed: scope tenant handle: %w", err)
	}
	return &BunStore{Public: public, Tenant: tenant}, nil
}

// Close releases both pools: tenant first, then public.
func (s *BunStore) Close() error {
	var first error
	if s != nil && s.Tenant != nil {
		if err := s.Tenant.Close(); err != nil && first == nil {
			first = err
		}
	}
	if s != nil && s.Public != nil {
		if err := s.Public.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// ResolveTenantID reads the canonical tenants.id for slug through the Bun
// model (single-row select, no join-by-slug anywhere downstream).
func (s *BunStore) ResolveTenantID(ctx context.Context, slug string) (uuid.UUID, error) {
	if s == nil || s.Public == nil {
		return uuid.Nil, fmt.Errorf("seed: BunStore has no public handle")
	}
	var t models.Tenant
	if err := s.Public.NewSelect().Model(&t).Where("slug = ?", slug).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return uuid.Nil, fmt.Errorf("seed: tenant with slug %q not found: provision it before seeding", slug)
		}
		return uuid.Nil, fmt.Errorf("seed: resolve tenant %q: %w", slug, err)
	}
	if t.ID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("seed: tenant %q resolved to zero UUID (fail-closed)", slug)
	}
	return t.ID, nil
}

// EnsureTenantSchema converges the per-tenant tables idempotently (CREATE
// SCHEMA / CREATE TABLE IF NOT EXISTS inside). Runs before NewTenantDB
// writes so the scoped handle never touches a missing schema.
func (s *BunStore) EnsureTenantSchema(ctx context.Context, slug string) error {
	if s == nil || s.Public == nil {
		return fmt.Errorf("seed: BunStore has no public handle")
	}
	if err := models.EnsureTenantSchema(ctx, s.Public, slug); err != nil {
		return fmt.Errorf("seed: ensure tenant schema for %q: %w", slug, err)
	}
	return nil
}

// insertSeedRows writes one table's rows through the Bun model with a
// conflict no-op, so re-runs converge without duplicating (the
// BootstrapB1Admins idempotency shape, expressed through the model
// builder rather than a hand-written statement).
func insertSeedRows[T any](ctx context.Context, db *bun.DB, rows []T, table string) error {
	if len(rows) == 0 {
		return nil
	}
	if db == nil {
		return fmt.Errorf("seed: cannot write %s: nil handle", table)
	}
	if _, err := db.NewInsert().Model(&rows).On("CONFLICT DO NOTHING").Exec(ctx); err != nil {
		return fmt.Errorf("seed: write %s (%d rows): %w", table, len(rows), err)
	}
	return nil
}

func (s *BunStore) InsertUsers(ctx context.Context, users []models.User) error {
	if s == nil {
		return fmt.Errorf("seed: BunStore is nil")
	}
	return insertSeedRows(ctx, s.Public, users, "users")
}

func (s *BunStore) InsertMemberships(ctx context.Context, memberships []models.Membership) error {
	if s == nil {
		return fmt.Errorf("seed: BunStore is nil")
	}
	// Converge-only no-op (NOT the AssignRole revive): re-running the
	// seeder must never duplicate rows, and reviving a revoked seed grant
	// would need a hand-written conflict target this slice forbids — the
	// deviation is recorded in the TKT-160 decision log.
	return insertSeedRows(ctx, s.Public, memberships, "memberships")
}

func (s *BunStore) InsertProviders(ctx context.Context, providers []models.Provider) error {
	if s == nil {
		return fmt.Errorf("seed: BunStore is nil")
	}
	return insertSeedRows(ctx, s.Tenant, providers, "providers")
}

func (s *BunStore) InsertConsumers(ctx context.Context, consumers []models.Consumer) error {
	if s == nil {
		return fmt.Errorf("seed: BunStore is nil")
	}
	return insertSeedRows(ctx, s.Tenant, consumers, "consumers")
}

func (s *BunStore) InsertBookings(ctx context.Context, bookings []models.Booking) error {
	if s == nil {
		return fmt.Errorf("seed: BunStore is nil")
	}
	return insertSeedRows(ctx, s.Tenant, bookings, "bookings")
}

func (s *BunStore) InsertSessions(ctx context.Context, sessions []models.Session) error {
	if s == nil {
		return fmt.Errorf("seed: BunStore is nil")
	}
	return insertSeedRows(ctx, s.Tenant, sessions, "sessions")
}

// CleanTenant removes previously seeded rows for (slug, tenantID). The
// tenant tables go through the scoped handle's truncate builder;
// membership rows are global but carry tenant_id, so the removal stays
// scoped to this tenant; synthetic users (seed- email prefix) are reaped
// only when they hold no membership anywhere else, so a user shared with
// another tenant survives. Every step is builder-only — no hand-written
// statements.
func (s *BunStore) CleanTenant(ctx context.Context, slug string, tenantID uuid.UUID) error {
	if s == nil || s.Public == nil || s.Tenant == nil {
		return fmt.Errorf("seed: BunStore is missing a handle")
	}
	for _, m := range []any{
		(*models.Booking)(nil),
		(*models.Session)(nil),
		(*models.Provider)(nil),
		(*models.Consumer)(nil),
	} {
		if _, err := s.Tenant.NewTruncateTable().Model(m).Exec(ctx); err != nil {
			return fmt.Errorf("seed: clean tenant table %T: %w", m, err)
		}
	}
	if _, err := s.Public.NewDelete().Model((*models.Membership)(nil)).Where("tenant_id = ?", tenantID).Exec(ctx); err != nil {
		return fmt.Errorf("seed: clean memberships for tenant %s: %w", tenantID, err)
	}
	orphans := s.Public.NewSelect().Model((*models.Membership)(nil)).Column("user_id")
	if _, err := s.Public.NewDelete().Model((*models.User)(nil)).
		Where("email LIKE ?", SeedEmailPrefix+slug+"-%").
		Where("id NOT IN (?)", orphans).
		Exec(ctx); err != nil {
		return fmt.Errorf("seed: clean orphan seed users: %w", err)
	}
	return nil
}
