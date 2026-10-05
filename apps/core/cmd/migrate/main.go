// Package main is the entry point for the csprng/core migrate CLI.
package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

func main() {
	root := newRootCmd()
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "migrate",
		Short: "csprng/core database migrations",
		Long: `Database migration commands for csprng/core.

Usage:
  migrate up     Apply all pending migrations
  migrate down   Roll back the last migration
  migrate fresh  Drop all schemas and re-apply all migrations
  migrate status Show migration status
  migrate one <name>     Apply exactly the next pending migration
  migrate up-to <name>   Apply pending migrations up to and including <name>

All subcommands read DATABASE_URL from the environment (or .env via the
core config loader) and apply migrations from the migrations directory.
The directory defaults to ./migrations relative to the working
directory; override with --migrations-dir or CSPRNG_MIGRATIONS_DIR.`,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	cmd.PersistentFlags().String("migrations-dir", "",
		"Directory containing *.up.sql / *.down.sql migration files (default: ./migrations)")

	cmd.AddCommand(&cobra.Command{
		Use:   "up",
		Short: "Apply all pending migrations",
		Run:   runMigrateUp,
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "down",
		Short: "Roll back the last applied migration",
		Run:   runMigrateDown,
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "fresh",
		Short: "Drop all schemas and re-apply all migrations",
		Run:   runMigrateFresh,
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "Show migration status",
		Run:   runMigrateStatus,
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "one <name>",
		Short: "Apply exactly the next pending migration by name",
		Args:  cobra.ExactArgs(1),
		Run:   runMigrateOne,
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "up-to <name>",
		Short: "Apply pending migrations up to and including the named one",
		Args:  cobra.ExactArgs(1),
		Run:   runMigrateUpTo,
	})

	return cmd
}
