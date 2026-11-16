package catalogprovision

import (
	"context"
	"database/sql"
	"fmt"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/models"
)

// PostgresStore is the concrete DB-backed binding of the four seams —
// ManifestReader, ManifestWriter, PlansReader and PresenceWriter — over
// the migration-provisioned carriers (000051_plan_manifest for the
// manifest; 000050_plan_registry for the plan registry). It is the
// carrier's runtime half: built once per Check at process start (the
// boot gate opens a lazy connection, reads, closes) and adoptable by
// reference by the provisioner's composition (the deploy-time wiring) —
// never a second schema, never a re-declaration of any seam.
//
// This file imports no Stripe package and constructs no client; it is a
// pure bun binding over two public, value-free tables. Runtime queries
// follow migration-policy §4 (Bun over the pgx stdlib driver). Each
// method opens its own lazy handle and closes it before returning — the
// readiness path must never hold a pool, and a store error on any
// access is a fail-closed condition for the caller (the boot gate maps
// it to a refusal class; this type never decides).
//
// Value-free reads only: the projection scanned from public.plan_manifest
// is exactly (plan_key, digest, status, checked_at, expires_at) and from
// public.plans exactly (plan_key, status). No amount, currency, cadence,
// or price cell is ever selected, mapped, logged, or written here. The
// two write paths are exactly: PutManifest (the carrier's upsert, the
// provisioner's post-verify persist) and SetPricePresent (the one-way,
// true-only flip over public.plans — the ONLY price_present=true writer
// anywhere on the platform; never a flip-down edge, never any other
// caller). An empty DSN never dials: every method refuses fail-closed
// before opening a handle (a zero-config deploy stays honestly refused,
// never an accidental connection to a default cluster).
type PostgresStore struct {
	dsn string
}

// NewPostgresStore returns the binding for dsn (a postgres DSN). The
// connection is opened lazily per call; nothing is dialed at
// construction.
func NewPostgresStore(dsn string) *PostgresStore {
	return &PostgresStore{dsn: dsn}
}

func (s *PostgresStore) open() (*bun.DB, *sql.DB, error) {
	if s.dsn == "" {
		// Fail closed without dialing: an unset DATABASE_URL must never
		// surface as a silent connection to a default cluster (pgx would
		// otherwise fall back to localhost:5432 with ambient credentials).
		// The caller maps this to a refusal class; no handle is opened.
		return nil, nil, errStoreDSNUnset
	}
	sqldb, err := sql.Open("pgx", s.dsn) // lazy: no connection until first query
	if err != nil {
		return nil, nil, err
	}
	return bun.NewDB(sqldb, pgdialect.New()), sqldb, nil
}

// errStoreDSNUnset is the class-only refusal for an unset DSN. It carries
// an env NAME, never a value.
var errStoreDSNUnset = fmt.Errorf("DATABASE_URL is not set")

// ListManifest implements ManifestReader: every row in
// public.plan_manifest, ordered by plan_key. Sentinel rows (NULL digest,
// status='unverified') are returned as-is — the gate, not this reader,
// decides what a sentinel means. A scan error is returned verbatim for
// the caller to map to a refusal class.
func (s *PostgresStore) ListManifest(ctx context.Context) ([]ManifestEntry, error) {
	db, sqldb, err := s.open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = sqldb.Close() }()
	defer func() { _ = db.Close() }()

	var rows []models.PlanManifest
	if err := db.NewSelect().Model(&rows).Order("plan_key ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]ManifestEntry, 0, len(rows))
	for i := range rows {
		r := rows[i]
		e := ManifestEntry{
			PlanKey: r.PlanKey,
			Digest:  r.Digest,
			Status:  r.Status,
		}
		if r.CheckedAt != nil {
			e.CheckedAt = *r.CheckedAt
		}
		if r.ExpiresAt != nil {
			e.ExpiresAt = *r.ExpiresAt
		}
		out = append(out, e)
	}
	return out, nil
}

// ListSellableKeys implements PlansReader: the byte-equal non-retired
// plan registry. `active` rows are sellable; `retired` rows are skipped;
// ANY other status is a fail-closed error for the caller (never a
// silently dropped row). Keys are returned in plan_key order.
func (s *PostgresStore) ListSellableKeys(ctx context.Context) ([]PlanRow, error) {
	db, sqldb, err := s.open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = sqldb.Close() }()
	defer func() { _ = db.Close() }()

	var rows []models.Plan
	if err := db.NewSelect().Model(&rows).Column("plan_key", "status").Order("plan_key ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]PlanRow, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		switch r.Status {
		case "active":
			out = append(out, PlanRow{PlanKey: r.PlanKey, Status: r.Status})
		case planStatusRetired:
			// retired rows are skipped, never sellable
		default:
			// Fail closed: an unrecognised lifecycle cell is
			// undecidable — the caller refuses, never serves.
			return nil, fmt.Errorf("plans registry carries an unrecognised status cell")
		}
	}
	return out, nil
}

// PutManifest implements ManifestWriter: the provisioner's post-verify
// persist, and the ONLY writer of non-sentinel rows in public.plan_manifest.
// It upserts exactly the seam's ManifestEntry onto the landed 000051 pair
// (byte-frozen for this binding — zero DDL):
//
//	INSERT ... ON CONFLICT (plan_key) DO UPDATE SET digest, status, checked_at, expires_at
//
// with status='verified' ONLY (the seam's only written status; sentinel
// rows are migration-provisioned, never this binding's output), the column
// mapping Entry.CheckedAt→checked_at and Entry.ExpiresAt→expires_at (the
// byte-mirror of the landed ManifestEntry and the landed DDL), and NO
// verified_at cell (the seam and the DDL mint none). Nothing but the five
// pinned cells (plan_key, digest, status, checked_at, expires_at) is ever
// written — never an amount, a currency, an id, or a tenant cell.
//
// Fail-closed refusals BEFORE any handle is opened (never a silent no-op,
// never a partial write): a non-'verified' status, a non-closed-enum
// plan_key, or an empty digest is refused with a class-only error. The
// caller (the engine) maps any error to ClassManifestWrite.
func (s *PostgresStore) PutManifest(ctx context.Context, entry ManifestEntry) error {
	if entry.Status != ManifestStatusVerified {
		// The only status this binding may persist is 'verified'.
		return failClass(ClassManifestWrite)
	}
	if !isClosedEnumKey(entry.PlanKey) {
		// Registry drift guard: a manifest row for an off-enum key is an
		// integrity failure, never a row.
		return failClass(ClassManifestWrite)
	}
	if entry.Digest == "" {
		// A 'verified' row with no digest is a sentinel in disguise; the
		// carrier's contract requires a real digest on every verified row.
		return failClass(ClassManifestWrite)
	}
	db, sqldb, err := s.open()
	if err != nil {
		return classError{class: ClassManifestWrite}
	}
	defer func() { _ = sqldb.Close() }()
	defer func() { _ = db.Close() }()

	checkedAt := entry.CheckedAt
	expiresAt := entry.ExpiresAt
	row := &models.PlanManifest{
		PlanKey:   entry.PlanKey,
		Digest:    entry.Digest,
		Status:    ManifestStatusVerified,
		CheckedAt: &checkedAt,
		ExpiresAt: &expiresAt,
	}
	_, err = db.NewInsert().
		Model(row).
		Column("plan_key", "digest", "status", "checked_at", "expires_at").
		On("CONFLICT (plan_key) DO UPDATE").
		Set("digest = EXCLUDED.digest").
		Set("status = EXCLUDED.status").
		Set("checked_at = EXCLUDED.checked_at").
		Set("expires_at = EXCLUDED.expires_at").
		Exec(ctx)
	if err != nil {
		// Class-only: the store error class is manifest_write; the raw
		// error text never leaves the binding boundary.
		return classError{class: ClassManifestWrite}
	}
	return nil
}

// SetPricePresent implements PresenceWriter: the one-way, true-only flip
// over public.plans — the ONLY write of price_present=true anywhere on the
// platform, and the only caller is the provisioner's post-verify phase 3
// (provision.go, after phases 1–2 complete).
//
//	single-row UPDATE public.plans SET price_present = true WHERE plan_key = ?
//
// keyed on the closed-enum plan_key. present=false is REFUSED BY CLASS and
// writes NOTHING — the flip-down edge exists nowhere, and this binding must
// not mint it. An unknown key (zero rows affected), a non-closed-enum key,
// or a store error is a class-only error, never a silent no-op, never a
// flip of any other row. No other writer exists: migration, boot, the
// reconciler, and humans have no write path through this binding.
func (s *PostgresStore) SetPricePresent(ctx context.Context, planKey string, present bool) error {
	if !present {
		// The flip-down edge does not exist. Refused by class, writes
		// nothing, no handle opened.
		return failClass(ClassFlipWrite)
	}
	if !isClosedEnumKey(planKey) {
		// Unknown / off-enum key: refused before any handle is opened.
		return failClass(ClassFlipWrite)
	}
	db, sqldb, err := s.open()
	if err != nil {
		return classError{class: ClassFlipWrite}
	}
	defer func() { _ = sqldb.Close() }()
	defer func() { _ = db.Close() }()

	res, err := db.NewUpdate().
		Model((*models.Plan)(nil)).
		Column("price_present").
		Set("price_present = TRUE").
		Where("plan_key = ?", planKey).
		Exec(ctx)
	if err != nil {
		return classError{class: ClassFlipWrite}
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return classError{class: ClassFlipWrite}
	}
	if affected != 1 {
		// Zero rows affected: the key is unknown to the registry (or the
		// row vanished) — never a silent no-op, never a broader update.
		return classError{class: ClassFlipWrite}
	}
	return nil
}
