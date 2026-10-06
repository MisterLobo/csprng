package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/csprng/core/internal/config"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/migrate"

	// Side-effect import: pgx's stdlib package registers itself as
	// the "pgx" database/sql driver in its init(). Without this blank
	// import, opening the "pgx" driver fails with "unknown driver".
	//
	// Why pgx and not Bun's pgdriver: pgdriver refuses to finish a
	// connection whose SERVER reports anything other than
	// client_encoding=UTF8 with standard_conforming_strings=on. The
	// check is checkParameterStatus
	// (pgdriver@v1.2.18/proto.go:1140-1166, the comparison at
	// :1162-1163, the error value at error.go:79), called from the
	// startup-message loop on every parameterStatusMsg
	// (proto.go:181-195): it walks the ParameterStatus payload the
	// server sends back and returns errRequiresParameter on a
	// mismatch. So it is a SERVER-RESPONSE gate, not a DSN check —
	// and that is measurable, because a bare DSN carrying no
	// parameters at all produces the IDENTICAL refusal. (There is a
	// second, unrelated check at driver.go:139-148 that does read the
	// DSN's own params, but it only fires when a param is explicitly
	// set to a wrong value, so a bare DSN cannot trip it.)
	//
	// Every database in this repo's local clusters reports
	// server_encoding SQL_ASCII, so `cmd/migrate` could not run the
	// committed chain here at all; lanes worked around it with a
	// pgx-stdio route (TKT-218b) rather than through the sanctioned
	// CLI. pgx's stdlib driver has no such gate, and it serves this
	// posture correctly — measured: the server grants the
	// client_encoding=UTF8 request against its SQL_ASCII encoding and a
	// non-ASCII literal round-trips byte- and rune-exact.
	//
	// That request is load-bearing, not decorative: pgx does NOT
	// default the session to UTF8, so a bare DSN lands the session on
	// the server's SQL_ASCII. config.LoadConfig's default DSN carries
	// client_encoding=UTF8 and must keep carrying it.
	//
	// TRADED AWAY, NOT SATISFIED: pgdriver's gate guards a real
	// limitation — Bun's pgdriver cannot correctly handle a non-UTF8
	// client encoding. This runner therefore no longer refuses a
	// non-UTF8 database it used to refuse. That is acceptable for a
	// DDL runner against an ASCII-compatible database, and the
	// caller-visible change is deliberate: `migrate up` now works on
	// these clusters instead of erroring. A future caller that relied
	// on `cmd/migrate` refusing a non-UTF8 database has lost that
	// check, not gained a passing one.
	_ "github.com/jackc/pgx/v5/stdlib"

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

// openDB opens a *bun.DB backed by pgx's database/sql driver against the
// supplied DATABASE_URL. The connection is opened eagerly: any connect error
// is returned to the caller, which surfaces it as a CLI failure. The caller
// is responsible for db.Close().
func openDB(ctx context.Context, url string) (*bun.DB, error) {
	if url == "" {
		return nil, errors.New("DATABASE_URL is not set")
	}
	// Use sql.Open rather than sql.OpenDB + a connector because the
	// connector panics on a malformed DSN, while sql.Open defers the
	// parse to the first connection — and PingContext surfaces the
	// real error in a normal Go error return.
	sqldb, err := sql.Open("pgx", url)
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
// The flag lookup uses cmd.Flags(): cobra merges every parent's
// persistent flags into cmd.Flags() inside ParseFlags (command.go
// mergePersistentFlags, called from ParseFlags at flag-parse time), so
// the subcommand's Flags() hold the root's --migrations-dir. The
// pre-TKT-231 code read it off cmd.PersistentFlags(), which for a
// subcommand only ever holds flags declared persistent *on that
// subcommand* — the root's flag was invisible there, silently falling
// through to CSPRNG_MIGRATIONS_DIR and then ./migrations.
func migrationsDir(cmd *cobra.Command) string {
	if v, err := cmd.Flags().GetString("migrations-dir"); err == nil && v != "" {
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
	m, err := newMigratorWith(ctx, db, ms)
	if err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	return m, db, nil
}

// newMigratorWith wires an already-built *migrate.Migrations into a
// Migrator with the same table-name and mark-applied-on-success options
// as the full-chain path, so scoped runs record identical bun_migrations
// rows. Used by `one`/`up-to` to run a filtered subset through the same
// Migrator path as `up` — never a raw SQL route.
func newMigratorWith(ctx context.Context, db *bun.DB, ms *migrate.Migrations) (*migrate.Migrator, error) {
	m := migrate.NewMigrator(db, ms,
		migrate.WithTableName(migrationsTable),
		migrate.WithLocksTableName(migrationsTable+"_locks"),
		migrate.WithMarkAppliedOnSuccess(true),
	)
	if err := m.Init(ctx); err != nil {
		return nil, fmt.Errorf("init migrator: %w", err)
	}
	return m, nil
}

// resolveMigrationName maps a user-supplied name onto the migration whose
// file it identifies. Accepted forms: the Bun name ("000014"), the full
// manifest basename ("000014_pii_column_cleanup"), or either with the
// ".up.sql"/".down.sql" suffix. Matching by file order only — ledger
// names are synthesized (<timestamp>_public_auto) and cannot be used for
// the ordering guard.
func resolveMigrationName(ms migrate.MigrationSlice, arg string) (*migrate.Migration, error) {
	arg = strings.TrimSuffix(arg, ".up.sql")
	arg = strings.TrimSuffix(arg, ".down.sql")
	for i := range ms {
		m := &ms[i]
		if m.Name == arg || m.Name+"_"+m.Comment == arg || m.Comment == arg {
			return m, nil
		}
	}
	return nil, fmt.Errorf("no migration named %q in the migrations directory", arg)
}

// pendingInOrder returns the unapplied migrations in file order.
func pendingInOrder(ctx context.Context, m *migrate.Migrator) (migrate.MigrationSlice, error) {
	ms, err := m.MigrationsWithStatus(ctx)
	if err != nil {
		return nil, err
	}
	return ms.Unapplied(), nil
}

// subsetMigrations builds a Migrations set containing exactly the picked
// migrations (which keep their discovered order), for running a filtered
// group through the shared Migrator.
func subsetMigrations(picked migrate.MigrationSlice) *migrate.Migrations {
	subset := migrate.NewMigrations()
	for i := range picked {
		subset.Add(picked[i])
	}
	return subset
}

// sortedWithStatus returns every migration (applied or pending) with its
// ledger ID/MigratedAt filled in, in file order.
func sortedWithStatus(ctx context.Context, m *migrate.Migrator) (migrate.MigrationSlice, error) {
	return m.MigrationsWithStatus(ctx)
}

// runMigrateOne applies exactly one migration, and only if it is the
// next pending one in file order. Scoped application without the
// ordering guard would fork the chain — "000027 applied" would then
// mean a chain nobody ran. Ledger rows are identical to what `up`
// would record.
func runMigrateOne(cmd *cobra.Command, args []string) {
	ctx := context.Background()
	m, db, err := newMigrator(ctx, migrationsDir(cmd))
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate one: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = db.Close() }()

	all, err := sortedWithStatus(ctx, m)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate one: %v\n", err)
		os.Exit(1)
	}
	target, err := resolveMigrationName(all, args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate one: %v\n", err)
		os.Exit(1)
	}
	if target.ID > 0 {
		fmt.Fprintf(os.Stderr, "migrate one: %q is already applied\n", args[0])
		os.Exit(1)
	}
	pending, err := pendingInOrder(ctx, m)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate one: %v\n", err)
		os.Exit(1)
	}
	if len(pending) == 0 {
		fmt.Fprintln(os.Stderr, "migrate one: no pending migrations")
		os.Exit(1)
	}
	if pending[0].Name != target.Name {
		fmt.Fprintf(os.Stderr, "migrate one: refusing to apply %q — it is not the next pending migration (next pending: %q); the chain must be applied in file order\n", args[0], pending[0].Name+"_"+pending[0].Comment)
		os.Exit(1)
	}

	subset := subsetMigrations(migrate.MigrationSlice{*target})
	sm, err := newMigratorWith(ctx, db, subset)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate one: %v\n", err)
		os.Exit(1)
	}
	group, err := sm.Migrate(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate one: %v\n", err)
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

// runMigrateUpTo applies pending migrations in file order, stopping
// after the named one. The same ordering guarantee as `up` holds:
// everything strictly before the target in the pending sequence is
// applied first. Ledger rows are identical in shape to `up`'s.
func runMigrateUpTo(cmd *cobra.Command, args []string) {
	ctx := context.Background()
	m, db, err := newMigrator(ctx, migrationsDir(cmd))
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate up-to: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = db.Close() }()

	all, err := sortedWithStatus(ctx, m)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate up-to: %v\n", err)
		os.Exit(1)
	}
	target, err := resolveMigrationName(all, args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate up-to: %v\n", err)
		os.Exit(1)
	}
	if target.ID > 0 {
		fmt.Fprintf(os.Stderr, "migrate up-to: %q is already applied; nothing to do\n", args[0])
		os.Exit(1)
	}
	pending, err := pendingInOrder(ctx, m)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate up-to: %v\n", err)
		os.Exit(1)
	}
	var prefix migrate.MigrationSlice
	for i := range pending {
		prefix = append(prefix, pending[i])
		if pending[i].Name == target.Name {
			break
		}
	}
	if len(prefix) == 0 || prefix[len(prefix)-1].Name != target.Name {
		fmt.Fprintf(os.Stderr, "migrate up-to: %q is not pending\n", args[0])
		os.Exit(1)
	}

	subset := subsetMigrations(prefix)
	sm, err := newMigratorWith(ctx, db, subset)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate up-to: %v\n", err)
		os.Exit(1)
	}
	group, err := sm.Migrate(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate up-to: %v\n", err)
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

	// dropAllSchemas removes the public schema itself, so without this the
	// next statement — m.Reset — cannot create schema_migrations anywhere
	// ("no schema has been selected to create in", SQLSTATE 3F000). Recreate
	// public before re-applying; 000001 recreates tenant_template.
	if _, err := db.DB.ExecContext(ctx, "CREATE SCHEMA IF NOT EXISTS public"); err != nil {
		fmt.Fprintf(os.Stderr, "migrate fresh: recreate public schema: %v\n", err)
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
