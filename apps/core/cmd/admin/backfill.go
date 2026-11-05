// admin tenant backfill-columns — operator CLI for converging an
// existing tenant schema (or every tenant schema) to the model
// column shape.
//
// The handler here is thin by design (flag parsing, validation,
// dial, exit codes) — the loop lives in internal/backfill, and the
// convergence itself is the single models pass
// (models.EnsureTenantColumns, with the models probe for --dry-run).
// No DDL is rendered here.
//
// Exit codes: 0 = complete (every addressed tenant converged, or
// dry-run printed); 1 = runtime failure; 2 = usage error (neither
// --slug nor --all, both given, or an invalid/unresolvable slug).
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"

	"github.com/csprng/core/internal/backfill"
	"github.com/csprng/core/internal/config"
	"github.com/spf13/cobra"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// newBackfillCmd builds the `admin tenant backfill-columns` command.
func newBackfillCmd() *cobra.Command {
	backfillCmd := &cobra.Command{
		Use:   "backfill-columns",
		Short: "Converge tenant schema columns to the model shape",
		Long: `Converge existing tenant schemas to the model column shape.

Runs the models additive-column pass (models.EnsureTenantColumns)
for one tenant (--slug) or every tenant in public.tenants (--all).
Idempotent: re-runs report already-converged and change nothing.

--dry-run probes and prints the plan without writing. --all
continues past a failing tenant, prints the summary, and exits 1
if any tenant failed.

Exit codes: 0 = complete; 1 = runtime failure; 2 = usage error.

Examples:
  admin tenant backfill-columns --slug acme
  admin tenant backfill-columns --all --dry-run`,
		Run: runAdminTenantBackfillColumns,
	}
	backfillCmd.Flags().String("slug", "", "Tenant slug (exactly one of --slug/--all)")
	backfillCmd.Flags().Bool("all", false, "Address every tenant in public.tenants (exactly one of --slug/--all)")
	backfillCmd.Flags().Bool("dry-run", false, "Probe and print the plan without writing")
	return backfillCmd
}

func runAdminTenantBackfillColumns(cmd *cobra.Command, _ []string) {
	slug, _ := cmd.Flags().GetString("slug")
	all, _ := cmd.Flags().GetBool("all")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	opts := backfill.Options{Slug: slug, All: all, DryRun: dryRun}

	// Hermetic validation first: flag errors fail before any I/O.
	if err := backfill.Validate(opts); err != nil {
		fmt.Fprintf(os.Stderr, "backfill failed: %v\n", err)
		os.Exit(2)
	}

	cfg := config.LoadConfig()
	ctx := context.Background()
	db, err := openBackfillDB(ctx, cfg.DatabaseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backfill failed: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	if _, err := backfill.Run(ctx, db, opts, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "backfill failed: %v\n", err)
		if errors.Is(err, backfill.ErrUsage) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

// openBackfillDB opens the admin handle from the config DSN with the
// same pgx-stdlib construction as seed.OpenStore / cmd/migrate
// (sql.Open("pgx", dsn) + bun.NewDB over pgdialect).
func openBackfillDB(ctx context.Context, dsn string) (*bun.DB, error) {
	if dsn == "" {
		return nil, fmt.Errorf("backfill: DATABASE_URL is not set")
	}
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("backfill: open database: %w", err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("backfill: failed to connect to database: %w", err)
	}
	return db, nil
}
