package main

import (
	"context"
	"fmt"
	"os"

	"github.com/csprng/core/internal/config"
	"github.com/jackc/pgx/v5"
	"github.com/spf13/cobra"
)

// ---------------------------------------------------------------------------
// Migration runner
// ---------------------------------------------------------------------------

func runMigrateUp(cmd *cobra.Command, args []string) {
	ctx := context.Background()
	url := config.LoadConfig().DatabaseURL

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	fmt.Println("applying migrations...")

	// TODO: wire real migration runner (e.g. golang-migrate, goose, or sqlx)
	// Placeholder until migration tool is chosen.
	_ = conn
	fmt.Println("migrations applied (placeholder — runner not yet integrated)")
}

func runMigrateDown(cmd *cobra.Command, args []string) {
	ctx := context.Background()
	url := config.LoadConfig().DatabaseURL

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	fmt.Println("rolling back last migration...")

	_ = conn
	fmt.Println("rollback complete (placeholder — runner not yet integrated)")
}

func runMigrateFresh(cmd *cobra.Command, args []string) {
	ctx := context.Background()
	url := config.LoadConfig().DatabaseURL

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	fmt.Println("dropping all tables...")

	_ = conn
	fmt.Println("tables dropped. running all migrations...")
	fmt.Println("fresh migration complete (placeholder)")
}

func runMigrateStatus(cmd *cobra.Command, args []string) {
	ctx := context.Background()
	url := config.LoadConfig().DatabaseURL

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	fmt.Println("migration status:")
	fmt.Println("  [placeholder] no migration table found")

	_ = conn
}
