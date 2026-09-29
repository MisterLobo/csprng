package authz

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/csprng/core/internal/db"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/resilience"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Bun-backed OPAQUE verifier-record repository (TKT-070 A-narrow).
//
// Production OpaqueRecordStore: every handler on the Core side
// consumes it; the InMemoryOpaqueRecordStore in records.go is the
// test double. Lives in authz (NOT models) per the TKT-052/TKT-053
// Decision logs: authz owns the store contract, models owns the
// Bun DTOs, and the mapping lives in mapping.go so the dependency
// direction stays single (authz → models).
//
// SQL strategy mirrors bun_repo.go: NewRaw statements, DTO scan
// targets, domain conversion at the boundary. Column-for-column
// alignment target is 000005_opaque_records.up.sql.

// SQL fragments. Package-level constants so tests can diff them
// against the migration and so a future schema change updates one
// place. The upsert mirrors AssignRole's re-enrollment semantics:
// re-enrolling a sub overwrites the record bytes + tenant while
// preserving created_at for the audit trail (the INSERT path sets
// both timestamps; ON CONFLICT refreshes updated_at only).
//
// TKT-127 user_id rule: the upsert SETs user_id from EXCLUDED but
// COALESCEs to the stored value when the write carries none —
// legacy record-only writes (which predate the FK) must never
// NULL out a backfilled or dual-written user_id. Dual-write rows
// always carry it, so convergence is monotonic: once set, only an
// explicit re-enrollment with a new uid moves it.
//
// TKT-141 S3b adds the other half of that monotonicity as a
// PRECONDITION rather than to the SQL: since the demotion, a
// tenant-less write can no longer carry a `user_id` at all
// (PutRecord's gate below, F2 clause (e)), so the COALESCE's stored
// side can only ever hold a PRE-demotion value — which is precisely
// the population 000027 erases on the tenant-bound rows and
// deliberately retains on the operator rows. The SQL itself is
// unchanged and the residual is named in PutRecord's doc.
const (
	selectOpaqueRecordSQL = `
SELECT sub, tenant_id, user_id, record, created_at, updated_at
FROM public.opaque_records
WHERE sub = ?
`

	upsertOpaqueRecordSQL = `
INSERT INTO public.opaque_records (sub, tenant_id, user_id, record, created_at, updated_at)
VALUES (?, ?, ?, ?, NOW(), NOW())
ON CONFLICT (sub) DO UPDATE
    SET tenant_id = EXCLUDED.tenant_id,
        user_id = COALESCE(EXCLUDED.user_id, public.opaque_records.user_id),
        record = EXCLUDED.record,
        updated_at = NOW()
RETURNING sub, tenant_id, user_id, record, created_at, updated_at
`

	// selectOpaqueRecordsByUserSQL is the TKT-127 phase-4 read
	// path: every row bound to one user_id (a user may hold
	// records in several scopes), deterministic ORDER BY sub so
	// the in-Go tenant gate picks the same row as the in-memory
	// double (which sorts identically).
	selectOpaqueRecordsByUserSQL = `
SELECT sub, tenant_id, user_id, record, created_at, updated_at
FROM public.opaque_records
WHERE user_id = ?
ORDER BY sub
`
)

// BunOpaqueRecordRepository satisfies OpaqueRecordStore against a
// *bun.DB. The DB handle is caller-owned (server.Run builds it
// once at startup); a nil handle fails every call closed rather
// than panicking at the first request.
type BunOpaqueRecordRepository struct {
	DB *bun.DB
}

// NewBunOpaqueRecordRepository returns a repository on db. A nil
// db panics (fail-fast at wiring, mirroring
// NewBunMembershipRepository) so a misconfigured server never
// serves found=false for every sub.
func NewBunOpaqueRecordRepository(db *bun.DB) *BunOpaqueRecordRepository {
	if db == nil {
		panic("authz: NewBunOpaqueRecordRepository requires a non-nil *bun.DB")
	}
	return &BunOpaqueRecordRepository{DB: db}
}

// Compile-time conformance: the Bun repo must satisfy the store
// contract. A future signature drift fails the build here.
var _ OpaqueRecordStore = (*BunOpaqueRecordRepository)(nil)

// Compile-time conformance: the Bun repo serves the TKT-127
// switched read path (UserIDRecordStore seam, see pii.go).
var _ UserIDRecordStore = (*BunOpaqueRecordRepository)(nil)

// recordRetry is the read/write retry shape for the record path.
// It mirrors the membership repo's resilience.Do envelope (4
// attempts, 100ms→2s backoff) so the two stores share one
// transient-failure posture; the record path is equally
// non-idempotent-safe (upsert is idempotent, select is read-only).
func recordRetry[R any](ctx context.Context, fn func() (R, error)) (R, error) {
	return resilience.Do(ctx, nil, &resilience.RetryConfig{
		MaxAttempts:     4,
		InitialInterval: 100 * time.Millisecond,
		MaxInterval:     2 * time.Second,
		Multiplier:      2.0,
	}, fn)
}

// GetRecord returns the record for sub, or ErrRecordNotFound when
// no row exists (sql.ErrNoRows → typed sentinel, mirroring
// GetMembership's collapse so the audit log never reveals which
// rows exist).
//
// Hexagonal boundary: Bun scans into the models.OpaqueRecord DTO;
// recordToDomain converts before return — the domain struct never
// touches the ORM layer.
func (r *BunOpaqueRecordRepository) GetRecord(ctx context.Context, sub string) (OpaqueRecord, error) {
	if r == nil || r.DB == nil {
		return OpaqueRecord{}, ErrRecordStoreUnavailable
	}
	if sub == "" || len(sub) > MaxSubLen {
		return OpaqueRecord{}, ErrInvalidSub
	}
	// TKT-129: the SELECT touches public.opaque_records
	// (RLS-protected) — RLS wrapper, fail-closed without scope.
	// The retry wraps the whole RLS tx (fresh tx per attempt);
	// see GetMemberships in bun_repo.go for the rationale.
	return recordRetry(ctx, func() (OpaqueRecord, error) {
		var row models.OpaqueRecord
		if err := db.RunInTxWithRLS(ctx, r.DB, nil, func(ctx context.Context, tx bun.Tx) error {
			return tx.NewRaw(selectOpaqueRecordSQL, sub).Scan(ctx, &row)
		}); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return OpaqueRecord{}, ErrRecordNotFound
			}
			return OpaqueRecord{}, fmt.Errorf("authz: get opaque record: %w", err)
		}
		return recordToDomain(row)
	})
}

// PutRecord upserts the record for sub. Empty sub / overlong sub /
// empty record bytes are rejected before the DB is touched (the
// SQL CHECKs would reject them; failing fast keeps the two impls
// agreeing without a round trip).
//
// THE WRITE GATE for the TKT-141 S3b demotion's forward invariant (F2
// clause (e), TKT-141:133): a record with no tenant that also names a
// `user_id` is refused HERE, before any SQL. This is the load-bearing
// placement — the callers currently leave `UserID` nil by construction
// (server/record_grpc.go states the invariant at the only
// request-driven construction site, and server/enrollment_wiring.go
// never mentions the field), but caller discipline is not a gate: a
// future construction site that sets the field would otherwise write
// the shape the demotion exists to erase, silently, and only a
// re-enumeration would notice. One check at the seam every write
// crosses turns that into a loud failure in every test that writes
// the shape.
//
// By ruling this cannot be a DB constraint, and the migration says so
// in both halves: a CHECK cannot see `b1_admins` (so "`tenant_id IS
// NULL` ⇒ operator" is a predicate a legacy row cannot satisfy without
// lying about its tenant, which would force the erasure to rewrite the
// tenant column — a data move ADR-025:67 forbids), the existing
// users-FK cannot be narrowed to the operator case declaratively (a
// partial operator FK needs a join plus a `revoked_at IS NULL`
// predicate `REFERENCES` cannot encode), and triggers are forbidden by
// ruling 3 (TKT-141:127). So the enforcement is this gate plus
// 000027's post-erasure assertion.
//
// NAMED RESIDUAL, not claimed fixed: the upsert below COALESCEs the
// column, so it is monotone — a re-enrollment can PRESERVE a stored
// `user_id` but can never create one. A compliant write over a
// pre-demotion row therefore cannot clear that row's legacy value.
// Erasing the legacy population is 000027's job (TKT-141 ruling 3,
// gate (c)), not this site's, and the SQL is left alone.
func (r *BunOpaqueRecordRepository) PutRecord(ctx context.Context, rec OpaqueRecord) error {
	if r == nil || r.DB == nil {
		return ErrRecordStoreUnavailable
	}
	if rec.Sub == "" || len(rec.Sub) > MaxSubLen {
		return ErrInvalidSub
	}
	if len(rec.Record) == 0 {
		return fmt.Errorf("%w: empty record bytes", ErrInvalidSub)
	}
	if tenantlessWithUserID(rec) {
		return ErrTenantlessRecordCarriesUserID
	}
	dto := recordFromDomain(rec)
	// TKT-129: the upsert touches public.opaque_records
	// (RLS-protected) — RLS wrapper, fail-closed without scope.
	_, err := recordRetry(ctx, func() (models.OpaqueRecord, error) {
		var out models.OpaqueRecord
		if err := db.RunInTxWithRLS(ctx, r.DB, nil, func(ctx context.Context, tx bun.Tx) error {
			return tx.NewRaw(upsertOpaqueRecordSQL, dto.Sub, recordTenantOrNil(dto.TenantID), recordUserOrNil(dto.UserID), dto.Record).Scan(ctx, &out)
		}); err != nil {
			return models.OpaqueRecord{}, fmt.Errorf("authz: put opaque record: %w", err)
		}
		return out, nil
	})
	return err
}

// GetRecordsByUserID returns every record bound to uid via the
// TKT-127 user_id FK (the UserIDRecordStore seam the phase-4
// read switch resolves through). Empty slice on miss — the
// resolver takes the dummy path; any query error fails closed.
// Rows scan through the models DTO + recordToDomain boundary
// like every other record read.
func (r *BunOpaqueRecordRepository) GetRecordsByUserID(ctx context.Context, uid uuid.UUID) ([]OpaqueRecord, error) {
	if r == nil || r.DB == nil {
		return nil, ErrRecordStoreUnavailable
	}
	if uid == uuid.Nil {
		return nil, ErrInvalidSub
	}
	// TKT-129: the SELECT touches public.opaque_records
	// (RLS-protected) — RLS wrapper, fail-closed without scope.
	return recordRetry(ctx, func() ([]OpaqueRecord, error) {
		var rows []models.OpaqueRecord
		if err := db.RunInTxWithRLS(ctx, r.DB, nil, func(ctx context.Context, tx bun.Tx) error {
			return tx.NewRaw(selectOpaqueRecordsByUserSQL, uid).Scan(ctx, &rows)
		}); err != nil {
			return nil, fmt.Errorf("authz: get opaque records by user: %w", err)
		}
		out := make([]OpaqueRecord, 0, len(rows))
		for _, row := range rows {
			rec, err := recordToDomain(row)
			if err != nil {
				return nil, err
			}
			out = append(out, rec)
		}
		return out, nil
	})
}

// recordTenantOrNil renders the nullable tenant column for the
// upsert args. Bun's NewRaw binds *uuid.UUID nil as NULL — the
// helper exists only to document that NULL is intentional (B1
// records), not an omitted argument.
func recordTenantOrNil(tid *uuid.UUID) any {
	if tid == nil {
		return nil
	}
	return *tid
}

// recordUserOrNil renders the nullable TKT-127 user_id column for
// the upsert args. Nil is intentional (B1 records, non-email
// subs, pre-dual-write rows) — and the upsert COALESCEs it to the
// stored value so legacy writes never clear a populated FK.
func recordUserOrNil(uid *uuid.UUID) any {
	if uid == nil {
		return nil
	}
	return *uid
}
