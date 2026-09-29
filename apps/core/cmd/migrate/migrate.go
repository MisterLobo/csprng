package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/csprng/core/internal/config"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/migrate"

	// Side-effect import: pgdriver registers itself as the "pg"
	// database/sql driver in its init() function. Without this
	// blank import, sql.Open("pg", dsn) fails with "unknown
	// driver". Bun's own examples use exactly this pattern.
	_ "github.com/uptrace/bun/driver/pgdriver"

	"github.com/spf13/cobra"
)

// ---------------------------------------------------------------------------
// Migration runner
// ---------------------------------------------------------------------------
//
// The runner is built on top of github.com/uptrace/bun/migrate. We chose
// Bun's migrator over golang-migrate/goose because:
//   - The runtime ORM is already Bun; using its migrate package keeps the
//     dependency footprint small.
//   - Bun's Migrator exposes MigrationsWithStatus, Init, Migrate, Rollback
//     and Lock/Unlock — every operation the CLI needs.
//   - The CLI can override the migrations table name via WithTableName
//     so we use schema_migrations (matching docs/architecture/table-schemas.md).
//
// Bun tracks applied migrations via an explicit bun_migrations table.
// Pre-creating that table in 000001_init.up.sql makes status/up/down work
// even on a database that has never opened a Bun handle before.

// migrationsTable is the SQL identifier of the applied-migrations table.
// It must match the table pre-created in 000001_init.up.sql so Bun's
// Migrator can read/write it.
const migrationsTable = "schema_migrations"

// defaultMigrationsDir is the working-directory-relative path the CLI
// uses when no explicit --migrations-dir flag is supplied.
const defaultMigrationsDir = "migrations"

// openDB opens a *bun.DB backed by pgdriver against the supplied
// DATABASE_URL. The connection is opened eagerly: any connect error is
// returned to the caller, which surfaces it as a CLI failure. The
// caller is responsible for db.Close().
func openDB(ctx context.Context, url string) (*bun.DB, error) {
	if url == "" {
		return nil, errors.New("DATABASE_URL is not set")
	}
	// Use sql.Open rather than sql.OpenDB + pgdriver.WithDSN because
	// WithDSN panics on a malformed DSN, while sql.Open defers the
	// parse to the first connection — and PingContext surfaces the
	// real error in a normal Go error return.
	sqldb, err := sql.Open("pg", url)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	if err := sqldb.PingContext(ctx); err != nil {
		_ = sqldb.Close()
		return nil, fmt.Errorf("connect: %w", err)
	}
	return bun.NewDB(sqldb, pgdialect.New()), nil
}

// loadMigrations returns a *migrate.Migrations populated from the given
// directory. We use Migrations.Discover with an os.DirFS so the file
// walker reads files from the local filesystem; the migrations package
// then groups *.up.sql / *.down.sql by their shared basename.
func loadMigrations(dir string) (*migrate.Migrations, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve migrations dir %q: %w", dir, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("stat migrations dir %q: %w", abs, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("migrations path %q is not a directory", abs)
	}
	ms := migrate.NewMigrations(
		migrate.WithMigrationsDirectory(abs),
	)
	if err := ms.Discover(os.DirFS(abs)); err != nil {
		return nil, fmt.Errorf("discover migrations in %q: %w", abs, err)
	}
	return ms, nil
}

// migrationsDir returns the directory the CLI should read migrations
// from. Order:
//  1. --migrations-dir flag, if set.
//  2. CSPRNG_MIGRATIONS_DIR env var, if set.
//  3. defaultMigrationsDir, relative to the current working directory.
//
// The flag lookup uses PersistentFlags() because the flag is declared
// on the root command; cmd.Flags() returns only local flags and would
// miss persistent ones until mergePersistentFlags has run during
// Execute. PersistentFlags() always returns the right value.
func migrationsDir(cmd *cobra.Command) string {
	if v, err := cmd.PersistentFlags().GetString("migrations-dir"); err == nil && v != "" {
		return v
	}
	if v := os.Getenv("CSPRNG_MIGRATIONS_DIR"); v != "" {
		return v
	}
	return defaultMigrationsDir
}

// newMigrator wires the *bun.DB and *migrate.Migrations into a Migrator
// with the table name overridden to schema_migrations. The Migrator is
// returned to the CLI command, which then calls Migrate / Rollback /
// MigrationsWithStatus on it.
//
// WithMarkAppliedOnSuccess(true) (TKT-174) makes the Migrator record a
// migration as applied only AFTER its Up statements succeed (and, on
// Rollback, drop the ledger row only after Down succeeds). The Bun
// default (false) marks applied BEFORE Up runs
// (migrator.go:211-233 in Bun v1.2.18), so a failing data conversion
// would leave a false "applied" ledger row that blocks every retry.
// See docs/tickets/TKT-174-migration-runner-safety.md.
func newMigrator(ctx context.Context, dir string) (*migrate.Migrator, *bun.DB, error) {
	cfg := config.LoadConfig()
	db, err := openDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, err
	}
	ms, err := loadMigrations(dir)
	if err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	m := migrate.NewMigrator(db, ms,
		migrate.WithTableName(migrationsTable),
		migrate.WithLocksTableName(migrationsTable+"_locks"),
		migrate.WithMarkAppliedOnSuccess(true),
	)
	if err := m.Init(ctx); err != nil {
		_ = db.Close()
		return nil, nil, fmt.Errorf("init migrator: %w", err)
	}
	return m, db, nil
}

// runMigrateUp applies all pending migrations. The function exits the
// process with a non-zero status on failure; the caller does not need
// to handle the error.
func runMigrateUp(cmd *cobra.Command, args []string) {
	ctx := context.Background()
	m, db, err := newMigrator(ctx, migrationsDir(cmd))
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate up: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = db.Close() }()

	group, err := m.Migrate(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate up: %v\n", err)
		os.Exit(1)
	}
	if group.IsZero() {
		fmt.Println("no pending migrations")
		return
	}
	fmt.Printf("applied %d migration(s):\n", len(group.Migrations))
	for _, mig := range group.Migrations {
		fmt.Printf("  + %s\n", mig.String())
	}
}

// runMigrateDown rolls back the last applied migration group. Per
// docs/house-rules.md we keep the surface minimal — single-step rollback
// is enough for dev iteration; multi-step rollback is a separate ticket.
func runMigrateDown(cmd *cobra.Command, args []string) {
	ctx := context.Background()
	m, db, err := newMigrator(ctx, migrationsDir(cmd))
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate down: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = db.Close() }()

	group, err := m.Rollback(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate down: %v\n", err)
		os.Exit(1)
	}
	if group.IsZero() {
		fmt.Println("nothing to roll back")
		return
	}
	fmt.Printf("rolled back %d migration(s):\n", len(group.Migrations))
	for _, mig := range group.Migrations {
		fmt.Printf("  - %s\n", mig.String())
	}
}

// runMigrateFresh drops every schema in the database and re-applies the
// migrations from scratch. The function is intentionally destructive
// and gated behind an explicit `fresh` subcommand — production hosts
// never reach this code path because the CLI is the only way to invoke
// it.
//
// We use the platform DB handle to enumerate user schemas (everything
// outside pg_catalog / information_schema / pg_toast and the standard
// Postgres internal schemas) and DROP SCHEMA ... CASCADE each one, then
// reset the migrations table.
func runMigrateFresh(cmd *cobra.Command, args []string) {
	ctx := context.Background()
	m, db, err := newMigrator(ctx, migrationsDir(cmd))
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate fresh: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = db.Close() }()

	if err := dropAllSchemas(ctx, db.DB); err != nil {
		fmt.Fprintf(os.Stderr, "migrate fresh: drop: %v\n", err)
		os.Exit(1)
	}

	// Reset the migrations table so the next Migrate call applies
	// every file in the directory.
	if err := m.Reset(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "migrate fresh: reset migrations table: %v\n", err)
		os.Exit(1)
	}

	group, err := m.Migrate(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate fresh: re-apply: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("fresh complete; applied %d migration(s):\n", len(group.Migrations))
	for _, mig := range group.Migrations {
		fmt.Printf("  + %s\n", mig.String())
	}
}

// runMigrateStatus prints applied vs pending migrations. The output is
// intentionally compact: applied migrations in chronological order,
// followed by pending migrations in the same order, each with the
// Bun-rendered name (e.g. `000001_init`).
func runMigrateStatus(cmd *cobra.Command, args []string) {
	ctx := context.Background()
	m, db, err := newMigrator(ctx, migrationsDir(cmd))
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate status: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = db.Close() }()

	ms, err := m.MigrationsWithStatus(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate status: %v\n", err)
		os.Exit(1)
	}

	applied := ms.Applied()
	pending := ms.Unapplied()

	fmt.Printf("applied (%d):\n", len(applied))
	if len(applied) == 0 {
		fmt.Println("  (none)")
	} else {
		for _, mig := range applied {
			fmt.Printf("  %s\t%s\n", mig.MigratedAt.Format("2006-01-02 15:04:05"), mig.String())
		}
	}

	fmt.Printf("\npending (%d):\n", len(pending))
	if len(pending) == 0 {
		fmt.Println("  (none)")
	} else {
		for _, mig := range pending {
			fmt.Printf("  -\t%s\n", mig.String())
		}
	}
}

// dropAllSchemas enumerates and drops every user-defined schema in the
// connected database. We deliberately leave pg_catalog, information_schema,
// pg_toast, pg_temp and the system schemas untouched.
func dropAllSchemas(ctx context.Context, sqldb *sql.DB) error {
	rows, err := sqldb.QueryContext(ctx, `
		SELECT n.nspname
		FROM pg_namespace n
		WHERE n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
		  AND n.nspname NOT LIKE 'pg_temp_%'
		  AND n.nspname NOT LIKE 'pg_%'
		ORDER BY n.nspname
	`)
	if err != nil {
		return fmt.Errorf("list schemas: %w", err)
	}
	defer rows.Close()

	var schemas []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return fmt.Errorf("scan schema: %w", err)
		}
		schemas = append(schemas, name)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate schemas: %w", err)
	}

	for _, s := range schemas {
		if _, err := sqldb.ExecContext(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %q CASCADE", s)); err != nil {
			return fmt.Errorf("drop schema %q: %w", s, err)
		}
	}
	return nil
}
