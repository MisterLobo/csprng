package availability

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/uptrace/bun"
)

// BunStore is the production read adapter. Every call derives the tenant
// schema from the authenticated TenantContext, validates it through
// models.SchemaName, and sets it as the first statement in a transaction.
//
// Entity keys are UUID end to end on the database seam (TKT-148's closed
// ruling, executed by TKT-154). Every provider-key predicate carries a parsed
// uuid.UUID and compares UUID to UUID with no ::text cast, so a
// provider-leading predicate can use providers_pkey / the provider-leading
// secondary indexes instead of degrading to a sequential scan over a
// ::text-penalised expression. Bun v1.2.18 inlines `?` arguments as quoted
// literals rather than emitting bind placeholders, so ParseEntityKey is also
// what guarantees the inlined literal is a well-formed uuid constant.
//
// Mixed-version compatibility (recorded in TKT-153's decision log): TKT-154
// converts a tenant's whole entity-key column set inside one transaction and
// refuses to convert at all when the preflight finds malformed, duplicate, or
// orphan keys, so a tenant is uniformly TEXT or uniformly UUID. Both shapes
// evaluate natively here — text = text and uuid = uuid are both legal
// comparisons, and pgx decodes either into the typed row fields — so the
// cast-free statements serve converged and not-yet-converged tenants alike.
// The one shape that cannot work is a partially converged tenant, which
// PostgreSQL rejects; ErrProviderKeyTypeUnconverged names that condition
// instead of letting a bare driver error escape.
type BunStore struct {
	DB *bun.DB
}

// NewBunStore constructs a database-backed store. A nil DB is retained
// and fails closed on use rather than panicking in a request.
func NewBunStore(db *bun.DB) *BunStore { return &BunStore{DB: db} }

const (
	// maxScheduleRows bounds every read that can contribute to slot
	// generation. The queries fetch one sentinel row beyond the limit;
	// crossing it fails closed instead of silently returning a partial
	// schedule. This is deliberately an interim availability-slice guard,
	// not a schema or product limit.
	maxScheduleRows = 10_000
	maxScheduleScan = maxScheduleRows + 1

	// Provider keys are carried as parsed uuid.UUID values and compared
	// natively. Casting either side to ::text made the predicate
	// non-indexable (an index on providers.id cannot answer
	// p.id::text = <text>), which is exactly the full-scan path TKT-154's
	// Index Only Scan proof was meant to retire.
	providerQuery = `
SELECT p.id, p.org_id,
       COALESCE(ps.slot_duration_minutes, 60) AS slot_duration_minutes,
       COALESCE(ps.timezone, 'UTC') AS timezone
FROM providers AS p
LEFT JOIN provider_settings AS ps ON ps.provider_id = p.id
WHERE p.id = ?
LIMIT 1`

	blocksQuery = `
SELECT id, provider_id, name, day_of_week, start_local, end_local, timezone, buffer_minutes, is_active
FROM availability_blocks
WHERE provider_id = ? AND is_active = TRUE
ORDER BY day_of_week, start_local, id
LIMIT ?`

	blockQuery = `
SELECT b.id, b.provider_id, b.name, b.day_of_week, b.start_local, b.end_local,
       b.timezone, b.buffer_minutes, b.is_active, p.org_id
FROM availability_blocks AS b
JOIN providers AS p ON p.id = b.provider_id
WHERE b.id = ?
LIMIT 1`

	overridesQuery = `
SELECT id, provider_id, start_date, end_date, start_local, end_local, timezone, is_blocking, reason
FROM availability_overrides
WHERE provider_id = ? AND start_date <= ? AND end_date >= ?
ORDER BY start_date, start_local, id
LIMIT ?`

	bookingsQuery = `
SELECT provider_id, slot_start, slot_end, status, idempotency_key
FROM bookings
WHERE provider_id = ? AND slot_start < ? AND slot_end > ?
ORDER BY slot_start, slot_end
LIMIT ?`

	overrideQuery = `
SELECT o.id, o.provider_id, o.start_date, o.end_date, o.start_local, o.end_local,
       o.timezone, o.is_blocking, o.reason, p.org_id
FROM availability_overrides AS o
JOIN providers AS p ON p.id = o.provider_id
WHERE o.id = ?
LIMIT 1`
)

// bunProviderRow and friends receive entity keys as uuid.UUID. The domain
// and wire layers keep strings (TKT-148 permits strings only at the API
// boundary), so every mapping below converts with .String() at that seam.
// Receiving a native uuid column directly is what lets the statements above
// drop the ::text select-list cast without reintroducing an opaque string
// scan; pgx also decodes a legacy TEXT key into this field, so the same row
// type serves a not-yet-converged tenant.
type bunProviderRow struct {
	ID                  uuid.UUID
	OrgID               sql.NullString
	SlotDurationMinutes int32
	Timezone            string
}

type bunBlockRow struct {
	ID            uuid.UUID
	ProviderID    uuid.UUID
	Name          string
	DayOfWeek     int16
	StartLocal    string
	EndLocal      string
	Timezone      string
	BufferMinutes int32
	IsActive      bool
	OrgID         sql.NullString
}

type bunOverrideRow struct {
	ID         uuid.UUID
	ProviderID uuid.UUID
	// DATE is scanned as time.Time deliberately. The pgx stdlib driver
	// returns PostgreSQL DATE values as time.Time; scanning into a Go
	// string makes Bun's formatter expose RFC3339Nano text, which cannot
	// match GenerateSlots' YYYY-MM-DD keys.
	StartDate  time.Time
	EndDate    time.Time
	StartLocal sql.NullString
	EndLocal   sql.NullString
	Timezone   string
	IsBlocking bool
	Reason     sql.NullString
}

type bunBookingRow struct {
	ProviderID     uuid.UUID
	SlotStart      time.Time
	SlotEnd        time.Time
	Status         string
	IdempotencyKey sql.NullString
}

type bunOverrideWithOrgRow struct {
	ID         uuid.UUID
	ProviderID uuid.UUID
	// Keep the raw driver representation through the organization join;
	// only the store mapping converts DATE to the calendar contract.
	StartDate  time.Time
	EndDate    time.Time
	StartLocal sql.NullString
	EndLocal   sql.NullString
	Timezone   string
	IsBlocking bool
	Reason     sql.NullString
	OrgID      sql.NullString
}

// ResolveProvider implements Store.
func (s *BunStore) ResolveProvider(ctx context.Context, providerID string) (Provider, error) {
	if s == nil || s.DB == nil {
		return Provider{}, ErrStoreUnavailable
	}
	providerKey, err := ParseEntityKey(providerID)
	if err != nil {
		return Provider{}, ErrProviderNotFound
	}
	var result Provider
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		var row bunProviderRow
		if err := tx.NewRaw(providerQuery, providerKey).Scan(ctx, &row); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrProviderNotFound
			}
			return err
		}
		result = Provider{
			ID:                  row.ID.String(),
			Kid:                 tenantIDFromContext(ctx),
			OrgID:               row.OrgID.String,
			Timezone:            row.Timezone,
			SlotDurationMinutes: int(row.SlotDurationMinutes),
		}
		return nil
	})
	if err != nil {
		return Provider{}, mapStoreError(err)
	}
	return result, nil
}

// LoadSchedule implements Store. The metadata and all schedule inputs are
// loaded through loadScheduleTx, which is also used by the caller-aware
// snapshot seam below.
func (s *BunStore) LoadSchedule(ctx context.Context, providerID string, start, end time.Time) (Schedule, error) {
	if s == nil || s.DB == nil {
		return Schedule{}, ErrStoreUnavailable
	}
	providerKey, err := ParseEntityKey(providerID)
	if err != nil {
		return Schedule{}, ErrProviderNotFound
	}
	var result Schedule
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		var err error
		result, err = s.loadScheduleTx(ctx, tx, providerKey, start, end)
		return err
	})
	if err != nil {
		return Schedule{}, mapStoreError(err)
	}
	return result, nil
}

// LoadScheduleWithCaller resolves privileged caller ownership and reads the
// provider plus schedule rows while the same REPEATABLE READ transaction is
// open. QueryService uses this method instead of resolving the caller in a
// separate store call.
func (s *BunStore) LoadScheduleWithCaller(ctx context.Context, providerID string, start, end time.Time, caller Caller, resolver IdentityResolver) (Schedule, Caller, error) {
	if s == nil || s.DB == nil {
		return Schedule{}, caller, ErrStoreUnavailable
	}
	providerKey, err := ParseEntityKey(providerID)
	if err != nil {
		return Schedule{}, caller, ErrProviderNotFound
	}
	var (
		result   Schedule
		resolved = caller
	)
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		var err error
		resolved, err = resolveCallerInSnapshot(ctx, tx, caller, resolver)
		if err != nil {
			return err
		}
		result, err = s.loadScheduleTx(ctx, tx, providerKey, start, end)
		return err
	})
	if err != nil {
		return Schedule{}, resolved, mapStoreError(err)
	}
	return result, resolved, nil
}

func (s *BunStore) loadScheduleTx(ctx context.Context, tx bun.Tx, providerKey uuid.UUID, start, end time.Time) (Schedule, error) {
	var result Schedule
	var providerRow bunProviderRow
	if err := tx.NewRaw(providerQuery, providerKey).Scan(ctx, &providerRow); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Schedule{}, ErrProviderNotFound
		}
		return Schedule{}, err
	}
	result.Provider = Provider{
		ID:                  providerRow.ID.String(),
		Kid:                 tenantIDFromContext(ctx),
		OrgID:               providerRow.OrgID.String,
		Timezone:            providerRow.Timezone,
		SlotDurationMinutes: int(providerRow.SlotDurationMinutes),
	}

	var blockRows []bunBlockRow
	if err := tx.NewRaw(blocksQuery, providerKey, maxScheduleScan).Scan(ctx, &blockRows); err != nil {
		return Schedule{}, err
	}
	if len(blockRows) > maxScheduleRows {
		return Schedule{}, ErrScheduleTooLarge
	}
	for _, row := range blockRows {
		result.Blocks = append(result.Blocks, Block{
			ID:            row.ID.String(),
			ProviderID:    row.ProviderID.String(),
			Name:          row.Name,
			DayOfWeek:     int(row.DayOfWeek),
			StartLocal:    row.StartLocal,
			EndLocal:      row.EndLocal,
			Timezone:      row.Timezone,
			BufferMinutes: int(row.BufferMinutes),
			IsActive:      row.IsActive,
		})
	}

	var overrideRows []bunOverrideRow
	if err := tx.NewRaw(overridesQuery, providerKey, end.Format("2006-01-02"), start.Format("2006-01-02"), maxScheduleScan).Scan(ctx, &overrideRows); err != nil {
		return Schedule{}, err
	}
	if len(overrideRows) > maxScheduleRows {
		return Schedule{}, ErrScheduleTooLarge
	}
	for _, row := range overrideRows {
		result.Overrides = append(result.Overrides, overrideFromRow(row))
	}

	var bookingRows []bunBookingRow
	if err := tx.NewRaw(bookingsQuery, providerKey, end, start, maxScheduleScan).Scan(ctx, &bookingRows); err != nil {
		return Schedule{}, err
	}
	if len(bookingRows) > maxScheduleRows {
		return Schedule{}, ErrScheduleTooLarge
	}
	for _, row := range bookingRows {
		result.Bookings = append(result.Bookings, BookingMarker{
			ProviderID: row.ProviderID.String(),
			Start:      row.SlotStart,
			End:        row.SlotEnd,
			Status:     row.Status,
			HoldID:     row.IdempotencyKey.String,
		})
	}
	return result, nil
}

// ReadBlock implements BlockReader.
func (s *BunStore) ReadBlock(ctx context.Context, blockID string) (BlockRecord, error) {
	if s == nil || s.DB == nil {
		return BlockRecord{}, ErrStoreUnavailable
	}
	blockKey, err := ParseEntityKey(blockID)
	if err != nil {
		return BlockRecord{}, ErrBlockNotFound
	}
	var result BlockRecord
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		var err error
		result, err = s.readBlockTx(ctx, tx, blockKey)
		return err
	})
	if err != nil {
		return BlockRecord{}, mapStoreError(err)
	}
	return result, nil
}

// ReadBlockWithCaller resolves the caller and reads the block/provider join
// in the same REPEATABLE READ transaction.
func (s *BunStore) ReadBlockWithCaller(ctx context.Context, blockID string, caller Caller, resolver IdentityResolver) (BlockRecord, Caller, error) {
	if s == nil || s.DB == nil {
		return BlockRecord{}, caller, ErrStoreUnavailable
	}
	blockKey, err := ParseEntityKey(blockID)
	if err != nil {
		return BlockRecord{}, caller, ErrBlockNotFound
	}
	var (
		result   BlockRecord
		resolved = caller
	)
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		var err error
		resolved, err = resolveCallerInSnapshot(ctx, tx, caller, resolver)
		if err != nil {
			return err
		}
		result, err = s.readBlockTx(ctx, tx, blockKey)
		return err
	})
	if err != nil {
		return BlockRecord{}, resolved, mapStoreError(err)
	}
	return result, resolved, nil
}

func (s *BunStore) readBlockTx(ctx context.Context, tx bun.Tx, blockKey uuid.UUID) (BlockRecord, error) {
	var row bunBlockRow
	if err := tx.NewRaw(blockQuery, blockKey).Scan(ctx, &row); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return BlockRecord{}, ErrBlockNotFound
		}
		return BlockRecord{}, err
	}
	return BlockRecord{
		Block: Block{
			ID: row.ID.String(), ProviderID: row.ProviderID.String(), Name: row.Name,
			DayOfWeek: int(row.DayOfWeek), StartLocal: row.StartLocal,
			EndLocal: row.EndLocal, Timezone: row.Timezone,
			BufferMinutes: int(row.BufferMinutes), IsActive: row.IsActive,
		},
		Provider: Provider{ID: row.ProviderID.String(), Kid: tenantIDFromContext(ctx), OrgID: row.OrgID.String},
	}, nil
}

// ReadOverride implements Store.
func (s *BunStore) ReadOverride(ctx context.Context, overrideID string) (OverrideRecord, error) {
	if s == nil || s.DB == nil {
		return OverrideRecord{}, ErrStoreUnavailable
	}
	overrideKey, err := ParseEntityKey(overrideID)
	if err != nil {
		return OverrideRecord{}, ErrOverrideNotFound
	}
	var result OverrideRecord
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		var err error
		result, err = s.readOverrideTx(ctx, tx, overrideKey)
		return err
	})
	if err != nil {
		return OverrideRecord{}, mapStoreError(err)
	}
	return result, nil
}

// ReadOverrideWithCaller resolves the caller and reads the private override
// plus its provider ownership join in one transaction snapshot.
func (s *BunStore) ReadOverrideWithCaller(ctx context.Context, overrideID string, caller Caller, resolver IdentityResolver) (OverrideRecord, Caller, error) {
	if s == nil || s.DB == nil {
		return OverrideRecord{}, caller, ErrStoreUnavailable
	}
	overrideKey, err := ParseEntityKey(overrideID)
	if err != nil {
		return OverrideRecord{}, caller, ErrOverrideNotFound
	}
	var (
		result   OverrideRecord
		resolved = caller
	)
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		var err error
		resolved, err = resolveCallerInSnapshot(ctx, tx, caller, resolver)
		if err != nil {
			return err
		}
		result, err = s.readOverrideTx(ctx, tx, overrideKey)
		return err
	})
	if err != nil {
		return OverrideRecord{}, resolved, mapStoreError(err)
	}
	return result, resolved, nil
}

func (s *BunStore) readOverrideTx(ctx context.Context, tx bun.Tx, overrideKey uuid.UUID) (OverrideRecord, error) {
	var row bunOverrideWithOrgRow
	if err := tx.NewRaw(overrideQuery, overrideKey).Scan(ctx, &row); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return OverrideRecord{}, ErrOverrideNotFound
		}
		return OverrideRecord{}, err
	}
	return OverrideRecord{
		Override: overrideFromRow(bunOverrideRow{
			ID: row.ID, ProviderID: row.ProviderID, StartDate: row.StartDate, EndDate: row.EndDate,
			StartLocal: row.StartLocal, EndLocal: row.EndLocal, Timezone: row.Timezone,
			IsBlocking: row.IsBlocking, Reason: row.Reason,
		}),
		Provider: Provider{
			ID:    row.ProviderID.String(),
			Kid:   tenantIDFromContext(ctx),
			OrgID: row.OrgID.String,
		},
	}, nil
}

func (s *BunStore) withTenant(ctx context.Context, fn func(context.Context, bun.Tx) error) error {
	tenantID := tenantIDFromContext(ctx)
	if tenantID == "" {
		return ErrStoreUnavailable
	}
	schema, err := models.SchemaName(tenantID)
	if err != nil {
		return err
	}
	// REPEATABLE READ makes the provider metadata, caller identity, and
	// every schedule row share one PostgreSQL snapshot. Under READ
	// COMMITTED a concurrent ownership update can be observed between
	// statements in this transaction, which would recreate the
	// authorization TOCTOU this adapter is meant to prevent.
	txOptions := &sql.TxOptions{Isolation: sql.LevelRepeatableRead}
	return s.DB.RunInTx(ctx, txOptions, func(ctx context.Context, tx bun.Tx) error {
		// Bound a single tenant read independently of caller context
		// deadlines. The row caps below bound result materialization; the
		// statement timeout bounds scans/sorts that could otherwise run
		// before the cap is observed.
		if _, err := tx.ExecContext(ctx, "SET LOCAL statement_timeout = '2s'"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "SET LOCAL search_path TO "+quoteIdentifier(schema)); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

func tenantIDFromContext(ctx context.Context) string {
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil {
		return ""
	}
	return tc.TenantID
}

func quoteIdentifier(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

func overrideFromRow(row bunOverrideRow) Override {
	out := Override{
		ID:         row.ID.String(),
		ProviderID: row.ProviderID.String(),
		StartDate:  databaseDateString(row.StartDate),
		EndDate:    databaseDateString(row.EndDate),
		Timezone:   row.Timezone,
		IsBlocking: row.IsBlocking,
	}
	if row.StartLocal.Valid {
		value := row.StartLocal.String
		out.StartLocal = &value
	}
	if row.EndLocal.Valid {
		value := row.EndLocal.String
		out.EndLocal = &value
	}
	if row.Reason.Valid {
		value := row.Reason.String
		out.Reason = &value
	}
	return out
}

// databaseDateString converts the driver's DATE representation to the
// calendar key consumed by GenerateSlots. DATE has no timezone semantics;
// formatting the time's calendar components avoids converting a midnight
// value across the process timezone.
func databaseDateString(value time.Time) string {
	return value.Format("2006-01-02")
}

// ErrProviderKeyTypeUnconverged names the one tenant shape the cast-free
// statements cannot serve. TKT-154 converts a tenant's whole entity-key
// column set inside a single transaction and refuses to convert at all when
// its preflight finds malformed, duplicate, or orphan keys, so a converged
// tenant is uuid = uuid and an unconverged tenant is text = text — both are
// legal comparisons here. A tenant holding *both* shapes (some provider-key
// columns already UUID, others still TEXT) makes PostgreSQL reject the
// comparison (SQLSTATE 42883, undefined_function) or a key (22P02). That
// state is not reachable through the landed conversion path; if a future
// one converges columns independently, this sentinel makes the condition
// diagnosable instead of surfacing a bare driver string. It is wrapped in
// ErrStoreUnavailable so the endpoint contract is unchanged.
var ErrProviderKeyTypeUnconverged = errors.New("availability: tenant provider keys are not uniformly uuid")

func mapStoreError(err error) error {
	if errors.Is(err, ErrProviderNotFound) || errors.Is(err, ErrOverrideNotFound) || errors.Is(err, ErrBlockNotFound) || errors.Is(err, ErrStoreUnavailable) || errors.Is(err, ErrScheduleTooLarge) || errors.Is(err, ErrSnapshotIdentityUnavailable) {
		return err
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "42883" || pgErr.Code == "22P02") {
		return fmt.Errorf("%w: %w: %v", ErrStoreUnavailable, ErrProviderKeyTypeUnconverged, pgErr.Message)
	}
	return fmt.Errorf("%w: %v", ErrStoreUnavailable, err)
}

var _ Store = (*BunStore)(nil)
var _ BlockReader = (*BunStore)(nil)
var _ ScheduleSnapshotStore = (*BunStore)(nil)
var _ OverrideSnapshotStore = (*BunStore)(nil)
var _ BlockSnapshotStore = (*BunStore)(nil)
