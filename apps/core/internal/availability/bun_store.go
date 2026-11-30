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

// ScopeResolver resolves an authenticated tenant id into the tenant
// ROW's own scope: the schema name and the slug the row carries.
//
// The seam exists because a tenant-scoped resource is named by the
// tenant's SLUG (tenant_<slug>, graph_tenant_<slug>) while the
// authenticated identity is the tenant's UUID (TKT-291). The resolver
// is the ONE place that knows how the two meet, and the row is the
// authority: the returned SchemaName and Slug are the row's own values,
// never a name re-derived from the id.
//
// A nil resolver, a resolver error, or an EMPTY SchemaName is a
// fail-closed condition for this package: the store returns
// ErrStoreUnavailable rather than reading a schema that may not exist.
type ScopeResolver func(ctx context.Context, tenantID string) (authz.TenantResolution, error)

// BunStore is the production read adapter. Every call resolves the
// tenant's schema through the injected ScopeResolver and sets it as the
// first statement in a transaction.
//
// The resolution is read-only and comes from the tenant directory (the
// row that owns the schema name), so the store never derives a schema
// from an id — the derivation is what made a UUID tenant id address a
// schema that does not exist (TKT-291).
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

	// Resolver resolves the authenticated tenant id into the tenant
	// row's own schema name. It is required: a store without one fails
	// closed on every read.
	Resolver ScopeResolver
}

// NewBunStore constructs a database-backed store. A nil DB is retained
// and fails closed on use rather than panicking in a request; a nil
// resolver likewise fails closed, because the tenant's schema cannot be
// named without it.
func NewBunStore(db *bun.DB, resolver ScopeResolver) *BunStore {
	return &BunStore{DB: db, Resolver: resolver}
}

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

// withTenant opens the tenant-scoped transaction every read runs in.
//
// The schema comes from the RESOLVED tenant row (TKT-291), verbatim: the
// row owns its schema name, and a divergent-but-non-empty value is used
// as it is — the store never "fixes up" a row. A name is never derived
// from the tenant id: a UUID tenant id addresses a schema that does not
// exist, and the read then fails deep inside PostgreSQL instead of at
// the boundary.
//
// Fail-closed (TKT-291): a nil resolver, a resolver error, or an EMPTY
// schema name yields ErrStoreUnavailable — the store's existing
// contract, which the engine maps to its degraded result.
func (s *BunStore) withTenant(ctx context.Context, fn func(context.Context, bun.Tx) error) error {
	tenantID := tenantIDFromContext(ctx)
	if tenantID == "" {
		return ErrStoreUnavailable
	}
	if s.Resolver == nil {
		return ErrStoreUnavailable
	}
	scope, err := s.Resolver(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("%w: resolve tenant scope: %v", ErrStoreUnavailable, err)
	}
	schema := scope.SchemaName
	if schema == "" {
		return fmt.Errorf("%w: resolved tenant scope carries no schema name", ErrStoreUnavailable)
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
	if errors.Is(err, ErrProviderNotFound) || errors.Is(err, ErrOverrideNotFound) || errors.Is(err, ErrBlockNotFound) || errors.Is(err, ErrSettingsNotFound) || errors.Is(err, ErrStoreUnavailable) || errors.Is(err, ErrScheduleTooLarge) || errors.Is(err, ErrSnapshotIdentityUnavailable) {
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
var _ BlockWriter = (*BunStore)(nil)
var _ OverrideWriter = (*BunStore)(nil)
var _ SettingsWriter = (*BunStore)(nil)
var _ SettingsReader = (*BunStore)(nil)
var _ SubjectProviderResolver = (*BunStore)(nil)

// --- TKT-293b write ports -------------------------------------------------

// checkWriteScope enforces CheckWriteScope against the tenant the
// handle was opened for: the caller's tenant must equal the
// resource's tenant (the tenant row backing this handle).
func checkWriteScope(ctx context.Context, callerTenant string) error {
	if err := CheckWriteScope(callerTenant, tenantIDFromContext(ctx)); err != nil {
		return err
	}
	return nil
}

// validateOverrideShape validates an override's calendar dates and
// timezone, then validates its local-time window through
// ValidateAvailabilityBlock (the ticket's named validator): a
// full-day override (nil times) skips the window check.
func validateOverrideShape(o Override, slotDurationMinutes int) error {
	if _, err := parseCalendarDate(o.StartDate, time.UTC); err != nil {
		return validationErrorf("invalid start_date %q", o.StartDate)
	}
	if _, err := parseCalendarDate(o.EndDate, time.UTC); err != nil {
		return validationErrorf("invalid end_date %q", o.EndDate)
	}
	if o.EndDate < o.StartDate {
		return validationErrorf("end_date must not precede start_date")
	}
	if _, err := time.LoadLocation(o.Timezone); err != nil || strings.TrimSpace(o.Timezone) == "" {
		return validationErrorf("invalid timezone %q", o.Timezone)
	}
	if o.StartLocal != nil || o.EndLocal != nil {
		if o.StartLocal == nil || o.EndLocal == nil {
			return validationErrorf("start_local and end_local must both be set or both be unset")
		}
		if err := ValidateAvailabilityBlock(models.AvailabilityBlock{
			DayOfWeek:  0,
			StartLocal: *o.StartLocal,
			EndLocal:   *o.EndLocal,
			Timezone:   o.Timezone,
		}, slotDurationMinutes); err != nil {
			return &ValidationError{Msg: err.Error()}
		}
	}
	return nil
}

func (s *BunStore) InsertBlock(ctx context.Context, callerTenant string, block Block, slotDurationMinutes int) (Block, error) {
	if s == nil || s.DB == nil {
		return Block{}, ErrStoreUnavailable
	}
	if err := checkWriteScope(ctx, callerTenant); err != nil {
		return Block{}, err
	}
	if err := ValidateBlock(block, slotDurationMinutes); err != nil {
		return Block{}, &ValidationError{Msg: err.Error()}
	}
	providerKey, err := ParseEntityKey(block.ProviderID)
	if err != nil {
		return Block{}, validationErrorf("invalid provider id")
	}
	row := &models.AvailabilityBlock{
		ProviderID:    providerKey,
		Name:          block.Name,
		DayOfWeek:     int16(block.DayOfWeek),
		StartLocal:    block.StartLocal,
		EndLocal:      block.EndLocal,
		Timezone:      block.Timezone,
		BufferMinutes: int32(block.BufferMinutes),
		IsActive:      block.IsActive,
	}
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.NewInsert().Model(row).Exec(ctx)
		return err
	})
	if err != nil {
		return Block{}, mapStoreError(err)
	}
	block.ID = row.ID.String()
	return block, nil
}

func (s *BunStore) UpdateBlock(ctx context.Context, callerTenant, providerID string, block Block, slotDurationMinutes int) (Block, error) {
	if s == nil || s.DB == nil {
		return Block{}, ErrStoreUnavailable
	}
	if err := checkWriteScope(ctx, callerTenant); err != nil {
		return Block{}, err
	}
	if err := ValidateBlock(block, slotDurationMinutes); err != nil {
		return Block{}, &ValidationError{Msg: err.Error()}
	}
	blockKey, err := ParseEntityKey(block.ID)
	if err != nil {
		return Block{}, ErrBlockNotFound
	}
	providerKey, err := ParseEntityKey(providerID)
	if err != nil {
		return Block{}, ErrBlockNotFound
	}
	row := &models.AvailabilityBlock{
		ID:            blockKey,
		ProviderID:    providerKey,
		Name:          block.Name,
		DayOfWeek:     int16(block.DayOfWeek),
		StartLocal:    block.StartLocal,
		EndLocal:      block.EndLocal,
		Timezone:      block.Timezone,
		BufferMinutes: int32(block.BufferMinutes),
		IsActive:      block.IsActive,
	}
	var affected int64
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewUpdate().Model(row).
			Where("id = ? AND provider_id = ?", blockKey, providerKey).Exec(ctx)
		if err != nil {
			return err
		}
		affected, err = res.RowsAffected()
		return err
	})
	if err != nil {
		return Block{}, mapStoreError(err)
	}
	if affected == 0 {
		return Block{}, ErrBlockNotFound
	}
	return block, nil
}

func (s *BunStore) DeleteBlock(ctx context.Context, callerTenant, providerID, blockID string) error {
	if s == nil || s.DB == nil {
		return ErrStoreUnavailable
	}
	if err := checkWriteScope(ctx, callerTenant); err != nil {
		return err
	}
	blockKey, err := ParseEntityKey(blockID)
	if err != nil {
		return ErrBlockNotFound
	}
	providerKey, err := ParseEntityKey(providerID)
	if err != nil {
		return ErrBlockNotFound
	}
	var affected int64
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewDelete().Model((*models.AvailabilityBlock)(nil)).
			Where("id = ? AND provider_id = ?", blockKey, providerKey).Exec(ctx)
		if err != nil {
			return err
		}
		affected, err = res.RowsAffected()
		return err
	})
	if err != nil {
		return mapStoreError(err)
	}
	if affected == 0 {
		return ErrBlockNotFound
	}
	return nil
}

func (s *BunStore) InsertOverride(ctx context.Context, callerTenant string, override Override, slotDurationMinutes int) (Override, error) {
	if s == nil || s.DB == nil {
		return Override{}, ErrStoreUnavailable
	}
	if err := checkWriteScope(ctx, callerTenant); err != nil {
		return Override{}, err
	}
	if err := validateOverrideShape(override, slotDurationMinutes); err != nil {
		return Override{}, err
	}
	providerKey, err := ParseEntityKey(override.ProviderID)
	if err != nil {
		return Override{}, validationErrorf("invalid provider id")
	}
	row := &models.AvailabilityOverride{
		ProviderID: providerKey,
		StartDate:  override.StartDate,
		EndDate:    override.EndDate,
		StartLocal: override.StartLocal,
		EndLocal:   override.EndLocal,
		Timezone:   override.Timezone,
		IsBlocking: override.IsBlocking,
		Reason:     override.Reason,
	}
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.NewInsert().Model(row).Exec(ctx)
		return err
	})
	if err != nil {
		return Override{}, mapStoreError(err)
	}
	override.ID = row.ID.String()
	return override, nil
}

func (s *BunStore) UpdateOverride(ctx context.Context, callerTenant, providerID string, override Override, slotDurationMinutes int) (Override, error) {
	if s == nil || s.DB == nil {
		return Override{}, ErrStoreUnavailable
	}
	if err := checkWriteScope(ctx, callerTenant); err != nil {
		return Override{}, err
	}
	if err := validateOverrideShape(override, slotDurationMinutes); err != nil {
		return Override{}, err
	}
	overrideKey, err := ParseEntityKey(override.ID)
	if err != nil {
		return Override{}, ErrOverrideNotFound
	}
	providerKey, err := ParseEntityKey(providerID)
	if err != nil {
		return Override{}, ErrOverrideNotFound
	}
	row := &models.AvailabilityOverride{
		ID:         overrideKey,
		ProviderID: providerKey,
		StartDate:  override.StartDate,
		EndDate:    override.EndDate,
		StartLocal: override.StartLocal,
		EndLocal:   override.EndLocal,
		Timezone:   override.Timezone,
		IsBlocking: override.IsBlocking,
		Reason:     override.Reason,
	}
	var affected int64
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewUpdate().Model(row).
			Where("id = ? AND provider_id = ?", overrideKey, providerKey).Exec(ctx)
		if err != nil {
			return err
		}
		affected, err = res.RowsAffected()
		return err
	})
	if err != nil {
		return Override{}, mapStoreError(err)
	}
	if affected == 0 {
		return Override{}, ErrOverrideNotFound
	}
	return override, nil
}

func (s *BunStore) DeleteOverride(ctx context.Context, callerTenant, providerID, overrideID string) error {
	if s == nil || s.DB == nil {
		return ErrStoreUnavailable
	}
	if err := checkWriteScope(ctx, callerTenant); err != nil {
		return err
	}
	overrideKey, err := ParseEntityKey(overrideID)
	if err != nil {
		return ErrOverrideNotFound
	}
	providerKey, err := ParseEntityKey(providerID)
	if err != nil {
		return ErrOverrideNotFound
	}
	var affected int64
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewDelete().Model((*models.AvailabilityOverride)(nil)).
			Where("id = ? AND provider_id = ?", overrideKey, providerKey).Exec(ctx)
		if err != nil {
			return err
		}
		affected, err = res.RowsAffected()
		return err
	})
	if err != nil {
		return mapStoreError(err)
	}
	if affected == 0 {
		return ErrOverrideNotFound
	}
	return nil
}

// GetSettings implements SettingsReader.
func (s *BunStore) GetSettings(ctx context.Context, providerID string) (Settings, error) {
	if s == nil || s.DB == nil {
		return Settings{}, ErrStoreUnavailable
	}
	providerKey, err := ParseEntityKey(providerID)
	if err != nil {
		return Settings{}, ErrSettingsNotFound
	}
	var result Settings
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		var row models.ProviderSettings
		if err := tx.NewSelect().Model(&row).Where("provider_id = ?", providerKey).Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrSettingsNotFound
			}
			return err
		}
		result = Settings{
			ProviderID:                   row.ProviderID.String(),
			SlotDurationMinutes:          int(row.SlotDurationMinutes),
			BookingPendingTimeoutMinutes: int(row.BookingPendingTimeoutMinutes),
			ConfirmationTimeoutHours:     int(row.ConfirmationTimeoutHours),
			Timezone:                     row.Timezone,
		}
		return nil
	})
	if err != nil {
		return Settings{}, mapStoreError(err)
	}
	return result, nil
}

// PutSettings implements SettingsWriter: an upsert of the
// tenant-scoped provider_settings row, gated by CheckWriteScope.
func (s *BunStore) PutSettings(ctx context.Context, callerTenant string, settings Settings) (Settings, error) {
	if s == nil || s.DB == nil {
		return Settings{}, ErrStoreUnavailable
	}
	if err := checkWriteScope(ctx, callerTenant); err != nil {
		return Settings{}, err
	}
	if settings.SlotDurationMinutes <= 0 {
		return Settings{}, validationErrorf("slot_duration_minutes must be positive")
	}
	if _, err := time.LoadLocation(settings.Timezone); err != nil || strings.TrimSpace(settings.Timezone) == "" {
		return Settings{}, validationErrorf("invalid timezone %q", settings.Timezone)
	}
	providerKey, err := ParseEntityKey(settings.ProviderID)
	if err != nil {
		return Settings{}, validationErrorf("invalid provider id")
	}
	row := &models.ProviderSettings{
		ProviderID:                   providerKey,
		SlotDurationMinutes:          int32(settings.SlotDurationMinutes),
		BookingPendingTimeoutMinutes: int32(settings.BookingPendingTimeoutMinutes),
		ConfirmationTimeoutHours:     int32(settings.ConfirmationTimeoutHours),
		Timezone:                     settings.Timezone,
	}
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewUpdate().Model(row).
			Where("provider_id = ?", providerKey).Exec(ctx)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			_, err := tx.NewInsert().Model(row).Exec(ctx)
			return err
		}
		return nil
	})
	if err != nil {
		return Settings{}, mapStoreError(err)
	}
	settings.ProviderID = providerKey.String()
	return settings, nil
}

// ResolveProviderBySubject implements SubjectProviderResolver: the
// landed FetchWrappedKeys rule — WHERE user_id = subject, tenant
// handle only, generic miss when absent.
func (s *BunStore) ResolveProviderBySubject(ctx context.Context, subject string) (Provider, error) {
	if s == nil || s.DB == nil {
		return Provider{}, ErrStoreUnavailable
	}
	subjectKey, err := ParseEntityKey(subject)
	if err != nil {
		return Provider{}, ErrProviderNotFound
	}
	var result Provider
	err = s.withTenant(ctx, func(ctx context.Context, tx bun.Tx) error {
		var row bunProviderRow
		if err := tx.NewRaw(providerBySubjectQuery, subjectKey).Scan(ctx, &row); err != nil {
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

const providerBySubjectQuery = `
SELECT p.id, p.org_id,
       COALESCE(ps.slot_duration_minutes, 60) AS slot_duration_minutes,
       COALESCE(ps.timezone, 'UTC') AS timezone
FROM providers AS p
LEFT JOIN provider_settings AS ps ON ps.provider_id = p.id
WHERE p.user_id = ?
LIMIT 1`
