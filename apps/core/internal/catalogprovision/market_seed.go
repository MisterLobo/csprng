package catalogprovision

// TKT-316n Stage A — `cmd/provision-catalog seed --topology=market`:
// the additive, idempotent market catalogue backstop (ADR-041f D2
// amendment 2026-11-16 "Template seed path"; ADR-041f 2026-11-17
// SUPERSESSION rows pin the twelve ruled tokens; the seed bytes are the
// byte-equal twin of the 000052 migration seed).
//
// The seed is DB-only: it inserts exactly the twelve persona-grouped
// ruled tokens into public.market_template as ON CONFLICT DO NOTHING
// rows (type='plan', price_present=false, lifecycle='active'), never
// updates, never deletes, never retires, never flips price_present,
// never seeds a type='addon' row, never performs DDL of any kind, and
// never opens custody or Stripe. The 000052 migration seed remains
// authoritative; this binding is the additive backstop for venues
// where DDL arrived by AutoMigrate and the house chain never ran.
//
// Handle discipline (the 365g convention, reused by reference): each
// method opens its own lazy handle and closes it before returning; an
// empty DSN never dials — it fails closed before any handle is opened;
// a store error on any access is a fail-closed class-only error, never
// a value, never a raw driver string.
//
// Refusal classes minted here (exactly these; never a third):
//
//   - market_template_absent — public.market_template is absent
//     (to_regclass pre-flight probe, or pgcode 42P01 on a statement
//     failure) or the DSN is empty. Zero writes, zero DDL ever,
//     env-name sentinel only.
//   - store_error — any other store error on the probe or statement
//     path. Zero rows guaranteed by the single constant statement.
//
// Concurrency compatibility pin: two concurrent seeds serialize at the
// key PK arbiter — one inserts, the other no-ops (RowsAffected=0);
// neither deadlocks and neither takes a migrator lock.

import (
	"context"
	"database/sql"
)

const ClassMarketTemplateAbsent = "market_template_absent"

// marketSeedInsertSQL is the byte-equal twin of the 000052 migration
// seed (apps/core/migrations/000052_market_catalogue.up.sql — the
// INSERT INTO public.market_template statement), expressed as one
// constant single statement: twelve byte-equal closed-enum rows,
// type='plan', price_present=false, lifecycle='active',
// ON CONFLICT (key) DO NOTHING. No interpolation, no parameters, no
// thirteenth row, no type='addon' row, no value-class cell of any
// kind, never a true price_present.
const marketSeedInsertSQL = `INSERT INTO public.market_template (key, type, persona, lifecycle, price_present)
VALUES
    ('free',             'plan', 'universal', 'active', false),
    ('consumer-basic',   'plan', 'consumer',  'active', false),
    ('consumer-pro',     'plan', 'consumer',  'active', false),
    ('consumer-premium', 'plan', 'consumer',  'active', false),
    ('provider-basic',   'plan', 'provider',  'active', false),
    ('provider-pro',     'plan', 'provider',  'active', false),
    ('provider-premium', 'plan', 'provider',  'active', false),
    ('guardian-solo',    'plan', 'guardian',  'active', false),
    ('guardian-family',  'plan', 'guardian',  'active', false),
    ('org-starter',      'plan', 'org',       'active', false),
    ('org-team',         'plan', 'org',       'active', false),
    ('org-scale',        'plan', 'org',       'active', false)
ON CONFLICT (key) DO NOTHING`

// marketSeedProbeSQL is the read-only absence probe. It mints nothing
// and writes nothing; a SELECT-shaped probe only (any DDL-shaped text
// on this path is a defect).
const marketSeedProbeSQL = `SELECT to_regclass('public.market_template') IS NULL`

// MarketSeedResult carries the class/count-shaped outcome of one
// market seed run. Inserted is the single statement's RowsAffected
// (0 on a re-run or a fully-conflicted run — reported honestly as a
// no-op, never as failure).
type MarketSeedResult struct {
	Inserted int64
}

// classifyMarketSeedErr maps a statement/probe failure to a class-only
// error: 42P01 (undefined table) is market_template_absent; anything
// else is store_error. Raw driver text never leaves the boundary.
func classifyMarketSeedErr(err error) error {
	if pgCodeOf(err) == pgCodeUndefinedTable {
		return classError{class: ClassMarketTemplateAbsent}
	}
	return classError{class: ClassStoreError}
}

// SeedMarketTemplate is the additive, idempotent market catalogue
// backstop. It opens its own read-and-closed handles; an empty DSN
// never dials; the only statement it executes on the default path is
// the single constant marketSeedInsertSQL.
//
// Refusal precedence (pinned at dispatch, fail-closed, zero writes on
// every refusal path, in order):
//
//	(a) empty DSN                  ⇒ market_template_absent (no dial)
//	(b) public.market_template absent ⇒ market_template_absent
//	(c) any store error            ⇒ store_error (class-only)
func (s *PostgresStore) SeedMarketTemplate(ctx context.Context) (MarketSeedResult, error) {
	var out MarketSeedResult
	if s.dsn == "" {
		// Fail closed without dialing (the 365f empty-DSN discipline).
		return out, classError{class: ClassMarketTemplateAbsent}
	}
	sqldb, err := sql.Open("pgx", s.dsn) // lazy: no connection until first query
	if err != nil {
		return out, classError{class: ClassStoreError}
	}
	defer func() { _ = sqldb.Close() }()

	// Pre-flight read-only probe (b). A SELECT only — never DDL.
	var absent bool
	if err := sqldb.QueryRowContext(ctx, marketSeedProbeSQL).Scan(&absent); err != nil {
		return out, classifyMarketSeedErr(err)
	}
	if absent {
		return out, classError{class: ClassMarketTemplateAbsent}
	}

	// The additive backstop (single constant statement; key PK arbiter).
	res, err := sqldb.ExecContext(ctx, marketSeedInsertSQL)
	if err != nil {
		return out, classifyMarketSeedErr(err)
	}
	if affected, err := res.RowsAffected(); err == nil {
		out.Inserted = affected
	}
	return out, nil
}

// marketSeedAuditDrift maps a market-path refusal class to its mask-only
// drift-class token. Never a value cell, never a key, never a shape —
// additive token for the market path only; the SaaS drift mapping is
// untouched.
func MarketSeedAuditDrift(class string) string {
	switch class {
	case ClassMarketTemplateAbsent:
		return ClassMarketTemplateAbsent
	default:
		return ClassStoreError
	}
}
