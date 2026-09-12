// Package main is the entry point for the csprng/core provision-slug CLI.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/provision"
	"github.com/spf13/cobra"
)

// ---------------------------------------------------------------------------
// Root command
// ---------------------------------------------------------------------------

func main() {
	root := newRootCmd()
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "provision-slug",
		Short: "Provision all infrastructure resources for a tenant subdomain",
		Long: `Provision all infrastructure resources for a given tenant subdomain.

This includes:
   - Temporal namespace
   - Postgres schema (tenant_<slug>)
   - OpenBao transit secret path
   - Valkey key prefix
   - tenants table registry row (subdomain + slug + schema_name)

All operations are idempotent — re-running is safe.`,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	cmd.Flags().String("slug", "", "Tenant subdomain slug (required)")
	cmd.MarkFlagRequired("slug")

	cmd.Run = runProvision

	return cmd
}

// ---------------------------------------------------------------------------
// Provision handler (thin CLI translator over the provision service)
// ---------------------------------------------------------------------------

func runProvision(cmd *cobra.Command, args []string) {
	slug, _ := cmd.Flags().GetString("slug")
	if err := validateSlug(slug); err != nil {
		fmt.Fprintf(os.Stderr, "invalid slug: %v\n", err)
		os.Exit(1)
	}

	cfg := config.LoadConfig()
	ctx := context.Background()

	provisioner := provision.NewDefaultProvisioner(
		cfg.DatabaseURL,
		cfg.OpenBaoAddr,
		cfg.ValkeyAddr,
		config.GetEnv("TEMPORAL_ADDR", "localhost:7233"),
	)

	fmt.Printf("Provisioning slug: %s\n", slug)

	res, err := provisioner.Provision(ctx, provision.TenantSpec{Slug: slug})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	fmt.Printf("  ✓ Temporal namespace %q created/verified\n", res.Slug)
	fmt.Printf("  ✓ Postgres schema %q created/verified\n", res.Schema)
	fmt.Printf("  ✓ OpenBao transit path %q created/verified\n", res.TransitPath)
	fmt.Printf("  ✓ Valkey prefix %q verified\n", res.ValkeyPrefix)
	fmt.Printf("  ✓ tenants table registry updated for %q (subdomain + slug)\n", res.Slug)

	fmt.Println("\nProvisioning complete.")
}

// ---------------------------------------------------------------------------
// Slug validation (delegates to the provision service)
// ---------------------------------------------------------------------------

func validateSlug(slug string) error {
	return provision.ValidateSlug(slug)
}
