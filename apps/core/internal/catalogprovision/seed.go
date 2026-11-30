package catalogprovision

// TKT-365g — the additive, idempotent registry backstop seed
// (`cmd/provision-catalog seed`). The seed is DB-only: it inserts
// exactly the four paying-only closed-enum keys into public.plans as
// ON CONFLICT DO NOTHING rows (status='active', price_present=false,
// retired_at NULL), never updates, never deletes, never retires, never
// flips price_present=true, never touches the manifest carrier, never
// performs DDL of any class, never opens custody or Stripe, and never
// reads the policy artefact. The 000050 migration seed remains
// authoritative; this binding is the additive backstop for venues where
// DDL arrived by AutoMigrate and the house chain never ran.
//
// Concurrency compatibility pin: two concurrent seeds serialize at the
// plan_key PK arbiter — one inserts, the other no-ops
// (RowsAffected=0); neither deadlocks and neither takes a migrator
// lock. bun_migrations / schema_migrations_locks are never opened,
// never read, never written by this file.
//
// Handle discipline (the landed 365f convention, reused by reference):
// each method opens its own lazy handle and closes it before returning;
// an empty DSN never dials — it fails closed before any handle is
// opened; a store error on any access is a fail-closed class-only
// error, never a value, never a raw driver string.
//
// Refusal classes minted here (exactly these; never a third):
//
//   - plans_absent — public.plans is absent (to_regclass pre-flight
//     probe, or pgcode 42P01 on a statement failure) or the DSN is
//     empty. Zero writes, zero DDL ever, env-name sentinel only.
//   - store_error — any other store error on the probe or statement
//     path. Zero rows guaranteed by the single constant statement.
//   - seed_force — the operator-only revival path was requested without
//     BOTH guards (argv --force AND CSPRNG_CATALOG_SEED_FORCE_CONFIRM ==
//     YES_RESEED). Zero writes; refused before any statement executes.
//
// The two ruled audit drift-class tokens (never a third):
// seed_force_applied and seed_force_refused (AC10; mask-only).

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	ClassPlansAbsent = "plans_absent"
	ClassStoreError  = "store_error"
	ClassSeedForce   = "seed_force"
)

// Mask-only audit drift-class tokens admitted by the 2026-11-16 --force
// ruling. These ride the house StderrAuditSink line; never a third
// class, never a value-class cell.
const (
	SeedForceApplied = "seed_force_applied"
	SeedForceRefused = "seed_force_refused"
)

// SeedForceConfirmEnv is the env-name sentinel for the operator-only
// revival guard. It names the env, never a value; the ruled phrase is
// pinned by the dispatch (YES_RESEED).
const SeedForceConfirmEnv = "CSPRNG_CATALOG_SEED_FORCE_CONFIRM"

// SeedForceConfirmPhrase is the exact phrase the guard requires. Any
// absence/difference refuses by class seed_force before any statement.
const SeedForceConfirmPhrase = "YES_RESEED"

// seedInsertSQL is the byte-equal twin of the 000050 migration seed
// (apps/core/migrations/000050_plan_registry.up.sql:63-65), expressed as
// one constant single statement: four byte-equal closed-enum rows,
// status='active', price_present=false, retired_at omitted (NULL by
// omission), ON CONFLICT (plan_key) DO NOTHING. No interpolation, no
// parameters, no fifth row, no value cell.
const seedInsertSQL = `INSERT INTO public.plans (plan_key, status, price_present)
VALUES ('pro','active',false), ('scale','active',false), ('enterprise-monthly','active',false), ('enterprise-annual','active',false)
ON CONFLICT (plan_key) DO NOTHING`

// seedForceReviveSQL is the sole ruled destructive statement class
// (AC10): re-lift exactly the retired rows of the four pinned keys to
// seed-defaults — status='active', retired_at=NULL, price_present=FALSE.
// Exactly three cells, exactly four keys, never price_present=true,
// never the manifest carrier, never DDL.
const seedForceReviveSQL = `UPDATE public.plans SET status='active', retired_at=NULL, price_present=FALSE
WHERE plan_key IN ('pro','scale','enterprise-monthly','enterprise-annual') AND status='retired'`

// seedProbeSQL is the read-only absence probe. It mints nothing and
// writes nothing; a SELECT-shaped probe only (any DDL-shaped text on
// this path is a defect).
const seedProbeSQL = `SELECT to_regclass('public.plans') IS NULL`

// SeedRegistryResult carries the class/count-shaped outcome of one
// seed run. Inserted is the single statement's RowsAffected (0 on a
// re-run or a fully-conflicted run — reported honestly as a no-op,
// never as failure). Revived counts the rows re-lifted by the ruled
// --force path (0 on the default path).
type SeedRegistryResult struct {
	Inserted int64
	Revived  int64
}

// pgCodeOf extracts the SQLSTATE class from pgx's wire error. Anything
// else yields "".
func pgCodeOf(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

const pgCodeUndefinedTable = "42P01"

// classifySeedErr maps a statement/probe failure to a class-only
// error: 42P01 (undefined table) is plans_absent; anything else is
// store_error. Raw driver text never leaves the boundary.
func classifySeedErr(err error) error {
	if pgCodeOf(err) == pgCodeUndefinedTable {
		return classError{class: ClassPlansAbsent}
	}
	return classError{class: ClassStoreError}
}

// SeedRegistry is the additive, idempotent registry backstop. It opens
// its own read-and-closed handles; an empty DSN never dials; the only
// statements it executes are the two constants above; the only write
// on the default path is the INSERT.
//
// Refusal precedence (pinned at dispatch, fail-closed, zero writes on
// every refusal path, in order):
//
//	(a) empty DSN            ⇒ plans_absent (no dial; env-name sentinel only)
//	(b) public.plans absent  ⇒ plans_absent (read-only to_regclass probe, or 42P01)
//	(c) --force without the ruled phrase ⇒ seed_force (before any statement)
//	(d) any store error      ⇒ store_error (class-only)
//
// force is the argv half of the --force guard; forceConfirmed is the
// env-phrase half (CSPRNG_CATALOG_SEED_FORCE_CONFIRM == YES_RESEED).
// Both are mandatory before the revival statement executes; the default
// path (force=false) never touches the revival statement.
func (s *PostgresStore) SeedRegistry(ctx context.Context, force, forceConfirmed bool) (SeedRegistryResult, error) {
	var out SeedRegistryResult
	if s.dsn == "" {
		// Fail closed without dialing (the 365f empty-DSN discipline):
		// an unset DATABASE_URL never surfaces as a silent connection to
		// a default cluster. Same refusal class as the absent relation.
		return out, classError{class: ClassPlansAbsent}
	}
	sqldb, err := sql.Open("pgx", s.dsn) // lazy: no connection until first query
	if err != nil {
		return out, classError{class: ClassStoreError}
	}
	defer func() { _ = sqldb.Close() }()

	// Pre-flight read-only probe (b). A SELECT only — never DDL.
	var absent bool
	if err := sqldb.QueryRowContext(ctx, seedProbeSQL).Scan(&absent); err != nil {
		return out, classifySeedErr(err)
	}
	if absent {
		return out, classError{class: ClassPlansAbsent}
	}

	// Operator-only revival guard (c): argv --force without the ruled
	// env phrase refuses BEFORE any statement — zero writes, venue
	// byte-identical to its pre-state. plans_absent precedes this
	// guard (ruling 2026-11-16).
	if force && !forceConfirmed {
		return out, classError{class: ClassSeedForce}
	}

	// The additive backstop (single constant statement; PK arbiter).
	res, err := sqldb.ExecContext(ctx, seedInsertSQL)
	if err != nil {
		return out, classifySeedErr(err)
	}
	if affected, err := res.RowsAffected(); err == nil {
		out.Inserted = affected
	}

	// The ruled destructive path (AC10) — only with BOTH guards.
	if force && forceConfirmed {
		res, err := sqldb.ExecContext(ctx, seedForceReviveSQL)
		if err != nil {
			return out, classifySeedErr(err)
		}
		if affected, err := res.RowsAffected(); err == nil {
			out.Revived = affected
		}
	}
	return out, nil
}
