// admin tenant automigrate — operator CLI for converging ONE tenant
// schema to the tenant model shape via Bun AutoMigrate (TKT-329).
//
// Why this door exists: AutoMigrate runs in dev (CSPRNG_AUTO_MIGRATE=1
// on core serve) but there was no operator door to run it against one
// tenant on demand. The tenant boundary is the schema: the handle is
// built only via the models tenant-handle constructor and the migrator
// only registers the tenant model set under its schema-name option, so
// the run is scoped to exactly one schema and never touches public.
//
// Safety shape (migration-policy §1/§5):
//   - one tenant only — no --all mode. Iterating AutoMigrate across
//     tenants is the rejected anti-pattern (O(tenants) per restart);
//     EnsureTenantSchema / backfill-columns own the all-tenant path.
//   - dev-gated: ENV=production refuses unless --allow-prod. AutoMigrate
//     is dev-only; prod uses versioned SQL via core migrate up. Never run
//     this in CI/staging/prod.
//   - --dry-run probes via models.TenantMissingTables and prints the
//     plan without writing; the migrator is never invoked.
//   - the migrator writes generated *_auto.{up,down}.sql to an ephemeral
//     temp dir (TKT-086), never into the source tree, and this command
//     never generates versioned migrations.
//   - first-run convergence: the run is guaranteed to converge an
//     absent/partial schema. Re-runs on a converged schema are NOT
//     guaranteed no-ops — vendored bun plans spurious ALTERs there
//     (e.g. `SET DEFAULT []`) and a rerun may fail exit 1. Use
//     --dry-run (already-converged) or backfill-columns to check a
//     converged schema instead of re-running automigrate.
//
// Exit codes: 0 = complete; 1 = runtime failure; 2 = usage error
// (missing --slug, invalid slug, or production refusal).
package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"

	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/models"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/spf13/cobra"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/migrate"
)

// autoMigrateOptions is the parsed flag set for one automigrate run.
type autoMigrateOptions struct {
	slug      string
	dryRun    bool
	allowProd bool
}

// newAutoMigrateCmd builds the `admin tenant automigrate` command.
func newAutoMigrateCmd() *cobra.Command {
	automigrateCmd := &cobra.Command{
		Use:   "automigrate",
		Short: "Converge one tenant schema to the model shape via Bun AutoMigrate",
		Long: `Converge ONE tenant schema (tenant_<slug>) to the tenant model
shape via Bun AutoMigrate.

One-tenant-only by design: there is no --all mode. Iterating
AutoMigrate across every tenant is the rejected anti-pattern
(migration-policy §5 — O(tenants) per run); EnsureTenantSchema and
backfill-columns own the all-tenant path.

Dev-gated: with ENV=production this command refuses to run unless
--allow-prod is passed. AutoMigrate is a dev-only convenience; in
production schema changes ship as versioned SQL applied by
core migrate up. Never run this in CI, staging, or prod. This
command never generates versioned migrations.

--dry-run probes the schema and prints the plan (missing tables)
without writing. First-run convergence: this command is guaranteed
to converge an absent/partial schema. It is NOT idempotent on a
converged schema — do not re-run automigrate there. The vendored
bun diff plans spurious ALTERs on converged schemas for this model
set (e.g. SET DEFAULT [], which is invalid SQL), so a rerun on a
converged schema may fail exit 1. To check whether a schema is
already converged, use --dry-run (prints already-converged) or
admin tenant backfill-columns instead of re-running automigrate.

Exit codes: 0 = complete; 1 = runtime failure; 2 = usage error
(missing --slug, invalid slug, or production refusal).

Examples:
  admin tenant automigrate --slug acme
  admin tenant automigrate --slug acme --dry-run`,
		Run: runAdminTenantAutomigrate,
	}
	automigrateCmd.Flags().String("slug", "", "Tenant slug (required; one tenant only)")
	automigrateCmd.Flags().Bool("dry-run", false, "Probe and print the plan without writing")
	automigrateCmd.Flags().Bool("allow-prod", false, "Permit running with ENV=production (break-glass only; AutoMigrate is dev-only)")
	return automigrateCmd
}

// validateAutoMigrateOptions checks the flags before any I/O: the
// slug is required and must be a well-formed tenant identifier.
func validateAutoMigrateOptions(opts autoMigrateOptions) error {
	if opts.slug == "" {
		return fmt.Errorf("--slug is required")
	}
	if err := models.ValidateTenantID(opts.slug); err != nil {
		return fmt.Errorf("invalid --slug %q: %w", opts.slug, err)
	}
	return nil
}

// guardAutoMigrateDeployEnv refuses to automigrate when the deployment
// environment is production unless --allow-prod was given (same shape
// as seed.GuardDeployEnv). Fail-closed: only the exact "production"
// value triggers the refusal.
func guardAutoMigrateDeployEnv(env string, allowProd bool) error {
	if allowProd {
		return nil
	}
	if env == "production" {
		return fmt.Errorf("refusing to run automigrate with ENV=production without --allow-prod")
	}
	return nil
}

// tenantSchemaDialect is a pgdialect that reports the tenant schema as
// its default schema. The tenant models are declared without a schema
// qualifier, so bun resolves their table schema from the dialect's
// default (public for the stock pgdialect). The migrator's model
// inspector filters models whose table schema does not equal the
// schema-name option, so with the stock dialect every tenant model is
// filtered out, the plan is empty, and a migrate run silently does
// nothing while reporting success. Reporting the tenant schema here
// aligns the model registry with the schema-name option so the
// migrator actually plans the tenant tables.
type tenantSchemaDialect struct {
	*pgdialect.Dialect
	schema string
}

// DefaultSchema returns the tenant schema this dialect is bound to.
func (d tenantSchemaDialect) DefaultSchema() string { return d.schema }

// openAutoMigrateDB opens the handle the migrator runs on: same pgx
// startup search_path discipline as the schema-scoped handle, with
// public appended so extension-provided types (pgvector's vector)
// and other public-schema types resolve. Tables are still qualified
// by the migrator's schema-name option, so the public fallback is
// type resolution only, never a write target. Caller must Close it.
func openAutoMigrateDB(dsn, schema string) (*bun.DB, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = make(map[string]string)
	}
	cfg.RuntimeParams["search_path"] = schema + ",public"
	sqldb := sql.OpenDB(stdlib.GetConnector(*cfg))
	return bun.NewDB(sqldb, tenantSchemaDialect{Dialect: pgdialect.New(), schema: schema}), nil
}

func runAdminTenantAutomigrate(cmd *cobra.Command, _ []string) {
	slug, _ := cmd.Flags().GetString("slug")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	allowProd, _ := cmd.Flags().GetBool("allow-prod")
	opts := autoMigrateOptions{slug: slug, dryRun: dryRun, allowProd: allowProd}

	// Hermetic validation first: flag errors fail before any I/O.
	if err := validateAutoMigrateOptions(opts); err != nil {
		fmt.Fprintf(os.Stderr, "automigrate failed: %v\n", err)
		os.Exit(2)
	}

	cfg := config.LoadConfig()
	if err := guardAutoMigrateDeployEnv(cfg.Env, opts.allowProd); err != nil {
		fmt.Fprintf(os.Stderr, "automigrate failed: %v\n", err)
		os.Exit(2)
	}

	schema, err := models.SchemaName(slug)
	if err != nil {
		fmt.Fprintf(os.Stderr, "automigrate failed: %v\n", err)
		os.Exit(1)
	}
	if cfg.DatabaseURL == "" {
		fmt.Fprintln(os.Stderr, "automigrate failed: DATABASE_URL is not set")
		os.Exit(1)
	}

	tenantDB, err := models.NewTenantDB(cfg.DatabaseURL, slug)
	if err != nil {
		fmt.Fprintf(os.Stderr, "automigrate failed: %v\n", err)
		os.Exit(1)
	}
	defer tenantDB.Close()

	ctx := context.Background()
	if err := tenantDB.PingContext(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "automigrate failed: failed to connect to database: %v\n", err)
		os.Exit(1)
	}

	if opts.dryRun {
		missing, err := models.TenantMissingTables(ctx, tenantDB, schema)
		if err != nil {
			fmt.Fprintf(os.Stderr, "automigrate failed: %v\n", err)
			os.Exit(1)
		}
		if len(missing) == 0 {
			fmt.Printf("automigrate dry-run: schema=%s already-converged\n", schema)
		} else {
			fmt.Printf("automigrate dry-run: schema=%s missing-tables=%s\n", schema, strings.Join(missing, ","))
		}
		return
	}

	// Ephemeral scratch dir for bun's generated *_auto.{up,down}.sql
	// files (TKT-086): the Migrator tracks applied state in the DB,
	// so the files are not needed after apply and must never land in
	// the source tree.
	autoDir, err := os.MkdirTemp("", "csprng-automigrate-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "automigrate failed: %v\n", err)
		os.Exit(1)
	}
	defer os.RemoveAll(autoDir)

	// The schema must exist before the migrator plans against it:
	// table creation in a nonexistent schema fails, and the migrator
	// does not create schemas. The schema name is derived from the
	// validated slug (safe alphabet only), so %q quoting is exact.
	if _, err := tenantDB.ExecContext(ctx, fmt.Sprintf("CREATE SCHEMA IF NOT EXISTS %q", schema)); err != nil {
		fmt.Fprintf(os.Stderr, "automigrate failed: %v\n", err)
		os.Exit(1)
	}

	migrateDB, err := openAutoMigrateDB(cfg.DatabaseURL, schema)
	if err != nil {
		fmt.Fprintf(os.Stderr, "automigrate failed: %v\n", err)
		os.Exit(1)
	}
	defer migrateDB.Close()

	am, err := migrate.NewAutoMigrator(migrateDB,
		migrate.WithSchemaName(schema),
		migrate.WithModel(models.TenantModels()...),
		migrate.WithMigrationsDirectoryAuto(autoDir),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "automigrate failed: %v\n", err)
		os.Exit(1)
	}
	if _, err := am.Migrate(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "automigrate failed: %v\n", err)
		os.Exit(1)
	}
	// Fail closed: a migrate that leaves tables missing must not
	// report success (the migrator reports an empty plan as success,
	// so "done" is only true once the probe agrees).
	missing, err := models.TenantMissingTables(ctx, tenantDB, schema)
	if err != nil {
		fmt.Fprintf(os.Stderr, "automigrate failed: %v\n", err)
		os.Exit(1)
	}
	if len(missing) != 0 {
		fmt.Fprintf(os.Stderr, "automigrate failed: schema=%s still missing tables=%s\n", schema, strings.Join(missing, ","))
		os.Exit(1)
	}
	fmt.Printf("automigrate done: schema=%s\n", schema)
}
