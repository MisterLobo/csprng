package models

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"github.com/csprng/core/internal/testutil/ddlparity"
	"github.com/uptrace/bun"
)

// TKT-262: additive-column convergence for existing tenant schemas.
//
// Migration 000037 added the TKT-125r KEK-identity pair ONLY to
// tenant_template.users, while EnsureTenantSchema built tables via
// CREATE TABLE IF NOT EXISTS — a no-op for existing schemas — with no
// additive-column follow-up. Every tenant schema born before the 125r
// deploy therefore lacks both columns, and the 7-column store writer
// fails closed on all of them (SQLSTATE 42703).
//
// This file is the runtime half of the Go-first chain (migration-policy
// §1): the chain migration carries the template shape; this pass
// converges already-provisioned schemas to the model shape. No new
// model fields and no chain migration are owed here (000037 already
// landed model→SQL) — this is convergence, not evolution.
//
// Model-sourcing: the expected shape comes from ddlparity.FromBun over
// TenantModels() — the SAME call the
// TestTenantModelsParityWithTenantTemplate gate uses — so the runtime
// convergence target and the parity gate cannot drift. No hand-listed
// column pair exists anywhere in this file: the 125r pair converges
// because the models carry it, and the NEXT additive column converges
// with zero new code for the identical reason. The ADD COLUMN type
// spelling is ddlparity's normalized vocabulary (bytea, uuid, text,
// timestamptz, boolean, jsonb, ... — all valid bare Postgres type
// names); no second type vocabulary is invented here.

// tenantExpectedColumns builds the model-sourced column inventory for
// every TenantModels() table: table name → column name → contract.
// db is metadata substrate only (Bun table registry, reflection — no
// I/O), so either the outer handle or any same-dialect handle serves.
func tenantExpectedColumns(db *bun.DB) (map[string]map[string]ddlparity.Column, error) {
	expected := make(map[string]map[string]ddlparity.Column)
	for _, m := range TenantModels() {
		table, columns, err := ddlparity.FromBun(db, m)
		if err != nil {
			return nil, fmt.Errorf("tenant convergence inventory for %T: %w", m, err)
		}
		expected[table] = columns
	}
	return expected, nil
}

// tenantCatalogQuerier is the query surface ensureTenantColumns and
// TenantSchemaNeedsColumnConvergence share: *bun.DB and bun.Tx both
// carry QueryContext, so one probe serves the tx-scoped pass and the
// exported error-path trigger alike.
type tenantCatalogQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// tenantActualColumns reads the live column set for schema from
// information_schema: table name → column name → present. Ground truth
// from the server, never the driver — the TKT-090 lesson.
func tenantActualColumns(ctx context.Context, q tenantCatalogQuerier, schema string) (map[string]map[string]bool, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = ?`,
		schema)
	if err != nil {
		return nil, fmt.Errorf("list columns in %q: %w", schema, err)
	}
	defer rows.Close()
	actual := make(map[string]map[string]bool)
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			return nil, fmt.Errorf("scan columns in %q: %w", schema, err)
		}
		columns, ok := actual[table]
		if !ok {
			columns = make(map[string]bool)
			actual[table] = columns
		}
		columns[column] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate columns in %q: %w", schema, err)
	}
	return actual, nil
}

// tenantMissingColumns diffs the model inventory against the live
// catalog: for every TenantModels() table PRESENT in the schema, the
// sorted names of model columns the schema lacks. Tables absent from
// the schema are NOT reported here — a missing table is broken
// provisioning, not additive drift, and must stay loud (the trigger
// probe and this pass both refuse to paper over it: creation belongs
// to the CREATE TABLE loop above, never to a drift pass).
func tenantMissingColumns(expected map[string]map[string]ddlparity.Column, actual map[string]map[string]bool) map[string][]string {
	missing := make(map[string][]string)
	for table, columns := range expected {
		live, ok := actual[table]
		if !ok {
			continue
		}
		for column := range columns {
			if !live[column] {
				missing[table] = append(missing[table], column)
			}
		}
		if len(missing[table]) > 1 {
			sort.Strings(missing[table])
		}
	}
	return missing
}

// TenantSchemaNeedsColumnConvergence reports whether schema holds every
// TenantModels() table yet lacks at least one model column — the exact
// additive-drift shape this ticket converges, and ONLY that shape. A
// converged schema reports false (re-runs are no-ops by probe, not by
// luck); a schema with a missing TABLE reports false (broken
// provisioning stays loud on the request path — see the store/fetch
// legs' error-gated trigger).
//
// Error-path only: the legs call this after a statement already
// failed, so the happy path issues zero added statements. A probe
// failure itself reports (false, err) — the caller fails with its
// ORIGINAL error, never with a probe artifact.
func TenantSchemaNeedsColumnConvergence(ctx context.Context, db *bun.DB, schema string) (bool, error) {
	expected, err := tenantExpectedColumns(db)
	if err != nil {
		return false, err
	}
	actual, err := tenantActualColumns(ctx, db, schema)
	if err != nil {
		return false, err
	}
	for table := range tenantMissingColumns(expected, actual) {
		_ = table
		return true, nil
	}
	return false, nil
}

// EnsureTenantColumns converges the addressed tenant's existing
// tables to the model column shape — the column pass of
// EnsureTenantSchema, callable on its own. The request-path legs
// (TKT-262's error-gated trigger) call THIS, not the full
// EnsureTenantSchema, for three load-bearing reasons:
//
//   - Privilege: this pass needs only ALTER on the tenant's own
//     tables. The full pass additionally installs database extensions
//     (CREATE on the database — the NOSUPERUSER scratch venue proves
//     the gap: `vector` is uninstallable there, so the full pass
//     cannot run on it at all, while this pass converges fine).
//   - Decoupling: the full pass carries the TKT-154 UUID preflight,
//     which fails closed on unrelated data dirt. Dirt must keep
//     failing closed at provision/seed time — but it must not block
//     emergency column convergence for a live birth.
//   - Cost: the full pass replays CREATEs, preflight table scans,
//     and every registry on every trigger fire; this pass probes one
//     catalog view and issues one ALTER per missing column.
//
// Provision/seed paths keep calling EnsureTenantSchema (which runs
// this same pass inside its transaction), so both doors converge to
// the identical shape — one implementation, two callers.
//
// tenantID is the slug (SchemaName re-derives `tenant_<slug>`); an
// invalid id fails closed before any I/O, exactly like
// EnsureTenantSchema.
func EnsureTenantColumns(ctx context.Context, db *bun.DB, tenantID string) error {
	schema, err := SchemaName(tenantID)
	if err != nil {
		return fmt.Errorf("invalid tenant id %q: %w", tenantID, err)
	}
	quotedSchema := quoteIdent(schema)
	return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		return ensureTenantColumns(ctx, tx, db, schema, quotedSchema)
	})
}

// addTenantColumnSQL renders the idempotent-by-probe ADD COLUMN for one
// missing model column. col.Type is ddlparity's normalized spelling —
// a valid bare Postgres type name by construction (the parity gate
// compares it against the reviewed chain, so an unrenderable spelling
// fails there first). Nullability and DEFAULT mirror the model
// exactly: a missing column lands in its reviewed shape, never as a
// nullable approximation of a NOT NULL pin.
//
// PRIMARY KEY is deliberately NOT rendered: PK columns arrive with
// CREATE TABLE, so a missing PK column on a live table is a different
// defect class (broken DDL, not additive drift) that must fail closed
// rather than gain a second primary key via ALTER. Identifiers ride
// quoteIdent; the type/default spellings are code-defined (never user
// input), so interpolation is safe.
func addTenantColumnSQL(quotedSchema, table, column string, col ddlparity.Column) string {
	sql := "ALTER TABLE " + quotedSchema + "." + quoteIdent(table) +
		" ADD COLUMN " + quoteIdent(column) + " " + col.Type
	if !col.Nullable {
		sql += " NOT NULL"
	}
	if col.Default != "" {
		sql += " DEFAULT " + col.Default
	}
	return sql
}

// ensureTenantColumns adds every model column missing from the schema's
// existing tables, inside EnsureTenantSchema's transaction. It is the
// fourth registry-style follow-up (after the TKT-154 type conversion,
// beside the TKT-149 checks/indexes and TKT-213 exclusions): probed,
// additive, order-deterministic (sorted tables and columns), and a
// no-op on converged schemas. Existing columns are never retyped
// (TKT-154 owns retyping), never dropped, never backfilled — rows are
// preserved byte-for-byte, and a new column lands NULL (or its reviewed
// DEFAULT) exactly as the chain migration lays it for fresh schemas.
//
// The surrounding transaction already carries the TKT-154 local
// budgets (lock_timeout/statement_timeout, SET LOCAL at the conversion
// pass above), so a high-volume table's ADD COLUMN fails closed and
// retryable rather than wedging behind a lock.
func ensureTenantColumns(ctx context.Context, tx bun.Tx, db *bun.DB, schema, quotedSchema string) error {
	expected, err := tenantExpectedColumns(db)
	if err != nil {
		return err
	}
	actual, err := tenantActualColumns(ctx, tx, schema)
	if err != nil {
		return err
	}
	missing := tenantMissingColumns(expected, actual)
	tables := make([]string, 0, len(missing))
	for table := range missing {
		tables = append(tables, table)
	}
	sort.Strings(tables)
	for _, table := range tables {
		columns := expected[table]
		for _, column := range missing[table] {
			sql := addTenantColumnSQL(quotedSchema, table, column, columns[column])
			if _, err := tx.ExecContext(ctx, sql); err != nil {
				return fmt.Errorf("add column %s.%s.%s: %w", schema, table, column, err)
			}
		}
	}
	return nil
}
