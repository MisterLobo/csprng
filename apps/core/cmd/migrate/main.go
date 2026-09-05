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
  migrate fresh  Drop all tables and re-apply all migrations
  migrate status Show migration status`,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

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
		Short: "Drop all tables and re-apply all migrations",
		Run:   runMigrateFresh,
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "Show migration status",
		Run:   runMigrateStatus,
	})

	return cmd
}
