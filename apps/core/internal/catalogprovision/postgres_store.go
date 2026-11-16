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

// PostgresStore is the concrete DB-backed binding of the two adopted
// seams — ManifestReader and PlansReader — over the migration-provisioned
// carriers (000051_plan_manifest for the manifest; 000050_plan_registry
// for the plan registry). It is the carrier's runtime half: built once
// per Check at process start (the boot gate opens a lazy connection,
// reads, closes) and adoptable by reference by the provisioner's close
// lane (TKT-365c) — never a second schema, never a re-declaration of
// either seam.
//
// This file imports no Stripe package and constructs no client; it is a
// pure bun reader over two public, value-free tables. Runtime queries
// follow migration-policy §4 (Bun over the pgx stdlib driver). Each
// method opens its own lazy handle and closes it before returning — the
// readiness path must never hold a pool, and a store error on either
// read is a fail-closed condition for the caller (the boot gate maps it
// to a refusal class; this type never decides).
//
// Value-free reads only: the projection scanned from public.plan_manifest
// is exactly (plan_key, digest, status, checked_at, expires_at) and from
// public.plans exactly (plan_key, status). No amount, currency, cadence,
// or price cell is ever selected, mapped, or logged here.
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
	sqldb, err := sql.Open("pgx", s.dsn) // lazy: no connection until first query
	if err != nil {
		return nil, nil, err
	}
	return bun.NewDB(sqldb, pgdialect.New()), sqldb, nil
}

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
