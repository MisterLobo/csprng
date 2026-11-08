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
//   - idempotent: re-runs on a converged schema are no-ops.
//
// Exit codes: 0 = complete; 1 = runtime failure; 2 = usage error
// (missing --slug, invalid slug, or production refusal).
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/models"
	"github.com/spf13/cobra"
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
without writing. Idempotent: re-runs on a converged schema are
no-ops and print the schema name.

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

	am, err := migrate.NewAutoMigrator(tenantDB,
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
	fmt.Printf("automigrate done: schema=%s\n", schema)
}
