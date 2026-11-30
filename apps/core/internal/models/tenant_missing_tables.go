package models

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/csprng/core/internal/testutil/ddlparity"
	"github.com/uptrace/bun"
)

// TKT-262b: missing-table convergence for existing tenant schemas.
//
// TKT-262's column pass (tenant_column_convergence.go) deliberately
// skips tables absent from the schema — a missing table was treated
// as broken provisioning, not additive drift. That invariant stays
// on the request path (TenantSchemaNeedsColumnConvergence reports
// false for a missing table, so a trigger fire never papers over
// broken provisioning). The operator backfill door is the one
// caller that may create them: a tenant born before a
// table-adding chain migration (orgs — TKT-317, the identity
// tables — TKT-141, provider_embeddings — TKT-106b) otherwise
// fails at runtime with 42P01 until the full birth path
// (EnsureTenantSchema) runs, and that path needs CREATE on the
// database (extensions) plus the TKT-154 preflight — privileges
// the operator convergence posture does not hold.
//
// This pass is the lean table half, composed by internal/backfill
// alongside EnsureTenantColumns:
//
//   - Privilege: CREATE on the tenant schema + ALTER/CREATE on
//     the tenant's own tables. It issues NO CREATE EXTENSION
//     (extensions are probed/reported by error wording only —
//     installation stays with EnsureTenantSchema /
//     EnsureDatabaseExtensions) and never runs as superuser.
//   - Decoupling: no TKT-154 retype preflight — unrelated data
//     dirt must not block table creation.
//   - Scope: a missing SCHEMA is not created here (broken
//     provisioning stays loud); only missing tables inside an
//     existing schema are in scope.
//
// Model-sourcing: the expected table set comes from
// tenantExpectedColumns (ddlparity.FromBun over TenantModels()) —
// the same inventory the column pass diffs — so the table target
// and the column target cannot drift. No hand-listed table names
// exist in this file.
//
// Creation order is sorted by table name (deterministic, the
// ensureTenantColumns ordering). There are no inline cross-table
// REFERENCES in the tenant models — every FK rides the
// tenantExtraForeignKeys registry, applied after ALL tables
// exist — so sorted creation cannot break a same-schema
// reference. Registries then apply in EnsureTenantSchema order
// (checks, indexes, exclusions, FKs), schema-wide: all four are
// idempotent (pg_constraint probe / IF NOT EXISTS), so
// schema-wide application is equally safe as created-only and
// additionally converges registry drift on pre-existing tables.
// Re-runs are no-ops; existing rows are preserved.

// tenantActualTables reads the live BASE TABLE set for schema
// from information_schema.tables — the table half of the same
// catalog ground truth tenantActualColumns reads.
func tenantActualTables(ctx context.Context, q tenantCatalogQuerier, schema string) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT table_name FROM information_schema.tables WHERE table_schema = ? AND table_type = 'BASE TABLE'`,
		schema)
	if err != nil {
		return nil, fmt.Errorf("list tables in %q: %w", schema, err)
	}
	defer rows.Close()
	actual := make(map[string]bool)
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			return nil, fmt.Errorf("scan tables in %q: %w", schema, err)
		}
		actual[table] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tables in %q: %w", schema, err)
	}
	return actual, nil
}

// TenantMissingTables returns the sorted names of
// TenantModels() tables absent from schema — the dry-run probe
// for the backfill door. A converged schema returns an empty
// (non-nil) slice. Error-path only, like
// TenantSchemaNeedsColumnConvergence: it issues catalog reads
// and never writes.
func TenantMissingTables(ctx context.Context, db *bun.DB, schema string) ([]string, error) {
	expected, err := tenantExpectedColumns(db)
	if err != nil {
		return nil, err
	}
	actual, err := tenantActualTables(ctx, db, schema)
	if err != nil {
		return nil, err
	}
	return tenantMissingTableNames(expected, actual), nil
}

// tenantMissingTableNames is the pure diff behind
// TenantMissingTables, shared with the pass below so probe and
// creation can never disagree about what is missing.
func tenantMissingTableNames(expected map[string]map[string]ddlparity.Column, actual map[string]bool) []string {
	missing := make([]string, 0, len(expected))
	for table := range expected {
		if !actual[table] {
			missing = append(missing, table)
		}
	}
	sort.Strings(missing)
	return missing
}

// EnsureTenantMissingTables creates every TenantModels() table
// missing from the addressed tenant's EXISTING schema and
// applies the tag-inexpressible registries (checks, indexes,
// exclusions, FKs) in EnsureTenantSchema order. It is the table
// half of the operator backfill (TKT-262b); the column half is
// EnsureTenantColumns, composed by the caller.
//
// tenantID is the slug (SchemaName re-derives tenant_<slug>); an
// invalid id fails closed before any I/O, exactly like
// EnsureTenantSchema and EnsureTenantColumns. A schema that does
// not exist fails closed naming the schema — creating the schema
// itself is provision-time work, never convergence work.
func EnsureTenantMissingTables(ctx context.Context, db *bun.DB, tenantID string) error {
	schema, err := SchemaName(tenantID)
	if err != nil {
		return fmt.Errorf("invalid tenant id %q: %w", tenantID, err)
	}
	quotedSchema := quoteIdent(schema)
	return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		return ensureTenantMissingTables(ctx, tx, db, schema, quotedSchema)
	})
}

// wrapTenantExtensionErr rewrites an extension-dependent failure
// so the operator sees the missing extension and the privilege
// that installs it, instead of an opaque operator-class or
// type-does-not-exist error at the ALTER. Mirrors the
// ensureTenantExtensions error wording. Non-extension errors
// pass through unchanged.
func wrapTenantExtensionErr(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, `"vector"`), strings.Contains(msg, "vector does not exist"), strings.Contains(msg, "vector("):
		return fmt.Errorf("tenant table pass needs extension %q (needs CREATE on this database): %w", "vector", err)
	case strings.Contains(msg, "btree_gist"), strings.Contains(msg, "uuid_ops"), strings.Contains(msg, "gist"):
		return fmt.Errorf("tenant table pass needs extension %q (needs CREATE on this database): %w", "btree_gist", err)
	default:
		return err
	}
}

// ensureTenantMissingTables is the transaction body of
// EnsureTenantMissingTables. It mirrors EnsureTenantSchema's
// table loop (same qualifiedTenantTable rendering, same
// NewCreateTable().IfNotExists() shape) minus the schema
// creation, the extension install, and the TKT-154 preflight.
func ensureTenantMissingTables(ctx context.Context, tx bun.Tx, db *bun.DB, schema, quotedSchema string) error {
	var n int
	if err := tx.QueryRowContext(ctx,
		`SELECT count(*) FROM information_schema.schemata WHERE schema_name = ?`, schema).Scan(&n); err != nil {
		return fmt.Errorf("probe schema %q: %w", schema, err)
	}
	if n == 0 {
		return fmt.Errorf("tenant schema %q does not exist (missing schema is broken provisioning, not convergence drift)", schema)
	}

	expected, err := tenantExpectedColumns(db)
	if err != nil {
		return err
	}
	actual, err := tenantActualTables(ctx, tx, schema)
	if err != nil {
		return err
	}
	missing := tenantMissingTableNames(expected, actual)

	// Table name → model, so creation reuses the exact
	// TenantModels() entries EnsureTenantSchema renders.
	modelsByTable := make(map[string]any, len(expected))
	for _, m := range TenantModels() {
		qualified, err := qualifiedTenantTable(db, quotedSchema, m)
		if err != nil {
			return err
		}
		// qualified is `"schema"."table"`; the table name is
		// the last quoted segment.
		table := qualified[strings.LastIndex(qualified, ".")+1:]
		table = strings.Trim(table, `"`)
		modelsByTable[table] = m
	}

	// Sorted creation order (tenantMissingTableNames already
	// sorts); FKs/exclusions that reference a same-schema table
	// apply only after every table exists, per the registries
	// below.
	for _, table := range missing {
		m, ok := modelsByTable[table]
		if !ok {
			return fmt.Errorf("tenant table %q has no model (inventory drift)", table)
		}
		qualified, err := qualifiedTenantTable(db, quotedSchema, m)
		if err != nil {
			return err
		}
		if _, err := tx.NewCreateTable().Model(m).ModelTableExpr(qualified).IfNotExists().Exec(ctx); err != nil {
			return wrapTenantExtensionErr(fmt.Errorf("create table %q in %q: %w", table, schema, err))
		}
	}

	// Tag-inexpressible registries, schema-wide, in
	// EnsureTenantSchema order. All four are idempotent
	// (pg_constraint probe / IF NOT EXISTS), so schema-wide
	// application converges registry drift on pre-existing
	// tables too and re-runs are no-ops. Extensions are NEVER
	// installed here — a missing vector/btree_gist surfaces as
	// a wrapped, diagnosable error naming the extension.
	if err := ensureTenantChecks(ctx, tx, schema, quotedSchema); err != nil {
		return wrapTenantExtensionErr(err)
	}
	if err := ensureTenantIndexes(ctx, tx, schema, quotedSchema); err != nil {
		return wrapTenantExtensionErr(err)
	}
	if err := ensureTenantExclusions(ctx, tx, schema, quotedSchema); err != nil {
		return wrapTenantExtensionErr(err)
	}
	if err := ensureTenantForeignKeys(ctx, tx, schema, quotedSchema); err != nil {
		return wrapTenantExtensionErr(err)
	}
	return nil
}
