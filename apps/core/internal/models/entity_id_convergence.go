package models

import (
	"context"
	"fmt"
	"strings"

	"github.com/uptrace/bun"
)

// TenantEntityIDTypeConversions is the single Go inventory for the
// TKT-148 TEXT/UUID -> UUID convergence. The versioned template migration
// transcribes these table/column pairs, and EnsureTenantSchema applies the
// same conversion to exactly one tenant per call. It never iterates every
// tenant and never invokes AutoMigrate across schemas.
var TenantEntityIDTypeConversions = []struct {
	Table  string
	Column string
	Unique bool
}{
	{Table: "bookings", Column: "provider_id"},
	{Table: "bookings", Column: "consumer_id"},
	{Table: "sessions", Column: "provider_id"},
	{Table: "sessions", Column: "consumer_id"},
	{Table: "providers", Column: "id", Unique: true},
	{Table: "consumers", Column: "id", Unique: true},
	{Table: "availability_blocks", Column: "provider_id"},
	{Table: "availability_overrides", Column: "provider_id"},
	{Table: "provider_settings", Column: "provider_id", Unique: true},
}

type tenantEntityReference struct {
	Table        string
	Column       string
	TargetTable  string
	TargetColumn string
}

var tenantEntityReferences = []tenantEntityReference{
	{Table: "bookings", Column: "provider_id", TargetTable: "providers", TargetColumn: "id"},
	{Table: "bookings", Column: "consumer_id", TargetTable: "consumers", TargetColumn: "id"},
	{Table: "sessions", Column: "booking_id", TargetTable: "bookings", TargetColumn: "id"},
	{Table: "sessions", Column: "provider_id", TargetTable: "providers", TargetColumn: "id"},
	{Table: "sessions", Column: "consumer_id", TargetTable: "consumers", TargetColumn: "id"},
	{Table: "provider_schedules", Column: "provider_id", TargetTable: "providers", TargetColumn: "id"},
	{Table: "availability_blocks", Column: "provider_id", TargetTable: "providers", TargetColumn: "id"},
	{Table: "availability_overrides", Column: "provider_id", TargetTable: "providers", TargetColumn: "id"},
	{Table: "provider_settings", Column: "provider_id", TargetTable: "providers", TargetColumn: "id"},
	{Table: "providers", Column: "default_schedule_id", TargetTable: "provider_schedules", TargetColumn: "id"},
	// TKT-208b: the ruled tenant-local party linkage (TKT-208a Q1) —
	// consumers.user_id / providers.user_id → users.id, logical-only
	// (no SQL FK; the parity gate fails any REFERENCES clause). The
	// orphan preflight below enforces referential integrity at
	// EnsureTenantSchema time; NULLs are skipped by its
	// `IS NOT NULL` predicate, so unlinked party rows stay legal.
	{Table: "consumers", Column: "user_id", TargetTable: "users", TargetColumn: "id"},
	{Table: "providers", Column: "user_id", TargetTable: "users", TargetColumn: "id"},
}

// ensureTenantEntityIDTypes converts one tenant's legacy textual entity
// keys after a fail-closed preflight. A malformed value, semantic duplicate,
// or orphan returns an error before any ALTER runs; the surrounding
// EnsureTenantSchema transaction rolls back all work. The error deliberately
// requires a reviewed identity-reconciliation/backfill ticket rather than
// inventing, coercing, or deleting an identity.
func ensureTenantEntityIDTypes(ctx context.Context, tx bun.Tx, schema, quotedSchema string) error {
	// A valid but high-volume table can still require a long preflight scan
	// or table rewrite. These local budgets make that rollout condition fail
	// closed and retryable instead of creating an unbounded lock/rewrite
	// incident. A timeout rolls the transaction back; it is not permission to
	// batch or discard rows inside this slice.
	if _, err := tx.ExecContext(ctx, "SET LOCAL lock_timeout = '5s'"); err != nil {
		return fmt.Errorf("set tenant UUID conversion lock timeout: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "SET LOCAL statement_timeout = '5min'"); err != nil {
		return fmt.Errorf("set tenant UUID conversion statement timeout: %w", err)
	}
	if err := preflightTenantEntityIDTypes(ctx, tx, schema, quotedSchema); err != nil {
		return err
	}

	for _, conversion := range TenantEntityIDTypeConversions {
		dataType, err := tenantColumnDataType(ctx, tx, schema, conversion.Table, conversion.Column)
		if err != nil {
			return err
		}
		if dataType == "uuid" {
			continue
		}
		sql := "ALTER TABLE " + quotedSchema + "." + quoteIdent(conversion.Table) +
			" ALTER COLUMN " + quoteIdent(conversion.Column) +
			" TYPE UUID USING " + quoteIdent(conversion.Column) + "::uuid"
		if _, err := tx.ExecContext(ctx, sql); err != nil {
			return fmt.Errorf("convert %s.%s.%s to UUID: %w", schema, conversion.Table, conversion.Column, err)
		}
	}
	// The historical template declared provider/consumer IDs without the
	// Bun model default. Set only future-write defaults; existing identities
	// are never rewritten.
	for _, table := range []string{"providers", "consumers"} {
		sql := "ALTER TABLE " + quotedSchema + "." + quoteIdent(table) +
			" ALTER COLUMN id SET DEFAULT gen_random_uuid()"
		if _, err := tx.ExecContext(ctx, sql); err != nil {
			return fmt.Errorf("set %s.%s.id UUID default: %w", schema, table, err)
		}
	}
	return nil
}

func preflightTenantEntityIDTypes(ctx context.Context, tx bun.Tx, schema, quotedSchema string) error {
	var problems []string
	for _, conversion := range TenantEntityIDTypeConversions {
		dataType, err := tenantColumnDataType(ctx, tx, schema, conversion.Table, conversion.Column)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		if dataType == "uuid" {
			continue
		}
		if dataType != "text" && dataType != "character varying" {
			problems = append(problems, fmt.Sprintf("%s.%s has unsupported source type %s", conversion.Table, conversion.Column, dataType))
			continue
		}

		qualifiedTable := quotedSchema + "." + quoteIdent(conversion.Table)
		quotedColumn := quoteIdent(conversion.Column)
		var invalid int
		// pg_input_is_valid is non-throwing and PostgreSQL 18 is the
		// accepted runtime (ADR-003). It detects every value that the
		// subsequent ::uuid would reject without taking an ALTER lock.
		if err := tx.QueryRowContext(ctx,
			"SELECT count(*) FROM "+qualifiedTable+
				" WHERE "+quotedColumn+" IS NOT NULL AND NOT pg_input_is_valid("+quotedColumn+"::text, 'uuid')",
		).Scan(&invalid); err != nil {
			return fmt.Errorf("preflight UUID values for %s.%s.%s: %w", schema, conversion.Table, conversion.Column, err)
		}
		if invalid > 0 {
			problems = append(problems, fmt.Sprintf("%s.%s has %d non-UUID value(s)", conversion.Table, conversion.Column, invalid))
			continue
		}

		if conversion.Unique {
			var duplicateGroups int
			// Invalid values were rejected above, so this cast is safe and
			// catches distinct TEXT spellings (for example case variants)
			// that PostgreSQL would normalize to the same UUID.
			if err := tx.QueryRowContext(ctx,
				"SELECT count(*) FROM (SELECT "+quotedColumn+"::uuid AS id FROM "+qualifiedTable+
					" WHERE "+quotedColumn+" IS NOT NULL GROUP BY "+quotedColumn+"::uuid HAVING count(*) > 1) AS duplicates",
			).Scan(&duplicateGroups); err != nil {
				return fmt.Errorf("preflight UUID uniqueness for %s.%s.%s: %w", schema, conversion.Table, conversion.Column, err)
			}
			if duplicateGroups > 0 {
				problems = append(problems, fmt.Sprintf("%s.%s has %d duplicate UUID group(s) after normalization", conversion.Table, conversion.Column, duplicateGroups))
			}
		}
	}

	for _, ref := range tenantEntityReferences {
		childExists, err := tenantColumnExists(ctx, tx, schema, ref.Table, ref.Column)
		if err != nil {
			return err
		}
		parentExists, err := tenantColumnExists(ctx, tx, schema, ref.TargetTable, ref.TargetColumn)
		if err != nil {
			return err
		}
		if !childExists || !parentExists {
			continue
		}

		// This is an offline rollout check, not a request-path predicate.
		// Cast-to-text keeps it non-throwing while both source columns can
		// still be TEXT or UUID; lower() avoids treating case variants of
		// the same UUID as orphans. Production request queries must use native
		// UUID joins.
		var orphans int
		query := "SELECT count(*) FROM " + quotedSchema + "." + quoteIdent(ref.Table) + " AS child" +
			" LEFT JOIN " + quotedSchema + "." + quoteIdent(ref.TargetTable) + " AS parent" +
			" ON lower(parent." + quoteIdent(ref.TargetColumn) + "::text) = lower(child." + quoteIdent(ref.Column) + "::text)" +
			" WHERE child." + quoteIdent(ref.Column) + " IS NOT NULL AND parent." + quoteIdent(ref.TargetColumn) + " IS NULL"
		if err := tx.QueryRowContext(ctx, query).Scan(&orphans); err != nil {
			return fmt.Errorf("preflight orphan %s.%s -> %s.%s in %s: %w", ref.Table, ref.Column, ref.TargetTable, ref.TargetColumn, schema, err)
		}
		if orphans > 0 {
			problems = append(problems, fmt.Sprintf("%s.%s has %d orphan(s) targeting %s.%s", ref.Table, ref.Column, orphans, ref.TargetTable, ref.TargetColumn))
		}
	}

	// A schedule can exist but belong to a different provider. Preserve that
	// as a reconciliation finding rather than silently repairing identity.
	providerScheduleIDExists, err := tenantColumnExists(ctx, tx, schema, "providers", "default_schedule_id")
	if err != nil {
		return err
	}
	scheduleProviderExists, err := tenantColumnExists(ctx, tx, schema, "provider_schedules", "provider_id")
	if err != nil {
		return err
	}
	if providerScheduleIDExists && scheduleProviderExists {
		var mismatched int
		if err := tx.QueryRowContext(ctx,
			"SELECT count(*) FROM "+quotedSchema+".providers AS p"+
				" JOIN "+quotedSchema+".provider_schedules AS ps ON ps.id = p.default_schedule_id"+
				" WHERE lower(ps.provider_id::text) <> lower(p.id::text)",
		).Scan(&mismatched); err != nil {
			return fmt.Errorf("preflight provider default schedule ownership in %s: %w", schema, err)
		}
		if mismatched > 0 {
			problems = append(problems, fmt.Sprintf("providers.default_schedule_id has %d cross-provider schedule reference(s)", mismatched))
		}
	}

	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf(
		"entity ID preflight failed for tenant %s: %s; open a reviewed identity-reconciliation/backfill ticket; no rows changed",
		schema, strings.Join(problems, "; "),
	)
}

func tenantColumnDataType(ctx context.Context, tx bun.Tx, schema, table, column string) (string, error) {
	var dataType string
	err := tx.QueryRowContext(ctx,
		`SELECT data_type FROM information_schema.columns
		 WHERE table_schema = ? AND table_name = ? AND column_name = ?`,
		schema, table, column,
	).Scan(&dataType)
	if err != nil {
		return "", fmt.Errorf("inspect %s.%s.%s column type: %w", schema, table, column, err)
	}
	return dataType, nil
}

func tenantColumnExists(ctx context.Context, tx bun.Tx, schema, table, column string) (bool, error) {
	var exists bool
	if err := tx.QueryRowContext(ctx,
		`SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_schema = ? AND table_name = ? AND column_name = ?
		)`, schema, table, column,
	).Scan(&exists); err != nil {
		return false, fmt.Errorf("inspect %s.%s.%s: %w", schema, table, column, err)
	}
	return exists, nil
}
