// admin tenant seed — operator CLI for deterministic dev seeding.
//
// A developer tool only: it materialises a synthetic relational graph
// (users → memberships → providers/consumers → bookings → sessions) for an
// already-provisioned tenant slug through the internal/seed package. The
// handler here is thin by design (flag parsing, guards, dial, print) — all
// generation and persistence lives in internal/seed behind the Store seam.
//
// Safety shape:
//   - --slug is required and validated before any I/O.
//   - The prod guard (seed.GuardDeployEnv + seed.GuardDatabaseURL) runs
//     before dialling: non-loopback databases and ENV=production refuse
//     unless --allow-non-dev (or CSPRNG_ALLOW_SEED=1) is passed.
//   - --dry-run (or CSPRNG_SEED_DRYRUN=1) resolves and plans only.
//   - --clean is opt-in destructive and never the default; without it all
//     writes are conflict no-ops, so re-runs converge.
//   - The effective seed prints on every run: replay with --seed.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/seed"
	"github.com/spf13/cobra"
)

// newSeedCmd builds the `admin tenant seed` command (mirrors the b1 grant
// flag/handler idiom: flags declared here, logic in the seed package).
func newSeedCmd() *cobra.Command {
	seedCmd := &cobra.Command{
		Use:   "seed",
		Short: "Seed deterministic dev rows for a tenant",
		Long: `Seed deterministic synthetic dev rows for an already-provisioned tenant (dev tool only).

Builds users, memberships, providers, consumers, bookings, and sessions
through Bun models — re-runnable via conflict no-ops — with deterministic
replay: the effective seed prints on every run, and re-running with the
same --seed produces the identical plan.

Safety: refuses non-dev databases (anything but a loopback DATABASE_URL,
or ENV=production) unless --allow-non-dev is passed. --dry-run
(or CSPRNG_SEED_DRYRUN=1) prints the plan and counts without writing.
--clean removes previously seeded rows first (opt-in destructive).

Examples:
  admin tenant seed --slug acme --count 10
  admin tenant seed --slug acme --count 50 --seed 12345
  admin tenant seed --slug acme --dry-run
  admin tenant seed --slug acme --clean`,
		Run: runAdminTenantSeed,
	}
	seedCmd.Flags().String("slug", "", "Tenant slug (required; must already be provisioned)")
	seedCmd.Flags().Int("count", 10, "Rows to generate per seeded table")
	seedCmd.Flags().Int64("seed", 0, "Deterministic seed (0 = time-based; the effective seed prints for replay)")
	seedCmd.Flags().Bool("dry-run", false, "Print the plan and counts without writing (also CSPRNG_SEED_DRYRUN=1)")
	seedCmd.Flags().Bool("clean", false, "Remove previously seeded rows first (opt-in destructive, default false)")
	seedCmd.Flags().Bool("allow-non-dev", false, "Permit seeding a non-loopback database (also CSPRNG_ALLOW_SEED=1)")
	return seedCmd
}

func runAdminTenantSeed(cmd *cobra.Command, _ []string) {
	slug, _ := cmd.Flags().GetString("slug")
	count, _ := cmd.Flags().GetInt("count")
	seedVal, _ := cmd.Flags().GetInt64("seed")
	dryFlag, _ := cmd.Flags().GetBool("dry-run")
	clean, _ := cmd.Flags().GetBool("clean")
	allowFlag, _ := cmd.Flags().GetBool("allow-non-dev")

	dryRun := seed.EffectiveDryRun(dryFlag)
	allowNonDev := seed.EffectiveAllowNonDev(allowFlag)

	// Hermetic validation first: flag errors fail before any I/O.
	if err := seed.ValidateOptions(seed.Options{Slug: slug, Count: count}); err != nil {
		fmt.Fprintf(os.Stderr, "seed failed: %v\n", err)
		os.Exit(1)
	}

	cfg := config.LoadConfig()
	if err := seed.GuardDeployEnv(cfg.Env, allowNonDev); err != nil {
		fmt.Fprintf(os.Stderr, "seed failed: %v\n", err)
		os.Exit(1)
	}
	if err := seed.GuardDatabaseURL(cfg.DatabaseURL, allowNonDev); err != nil {
		fmt.Fprintf(os.Stderr, "seed failed: %v\n", err)
		os.Exit(1)
	}

	ctx := context.Background()
	store, err := seed.OpenStore(ctx, cfg.DatabaseURL, slug)
	if err != nil {
		fmt.Fprintf(os.Stderr, "seed failed: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	summary, err := seed.Run(ctx, store, seed.Options{
		Slug: slug, Count: count, Seed: seedVal, DryRun: dryRun, Clean: clean,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "seed failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("seed effective seed=%d (replay with --seed %d)\n", summary.Seed, summary.Seed)
	fmt.Println(summary.String())
}
