package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/jackc/pgx/v5"
	"github.com/spf13/cobra"
)

// ---------------------------------------------------------------------------
// Admin command tree
// ---------------------------------------------------------------------------

func newRootCmd() *cobra.Command {
	adminCmd := &cobra.Command{
		Use:   "admin",
		Short: "Administrative commands",
		Long: `Administrative operations for csprng/core.

Usage:
  admin key list            List all keys in OpenBao
  admin tenant create       Create a new tenant
  admin tenant rm <tid>     Remove a tenant and all its data
  admin tenant seed         Seed deterministic dev rows for a tenant
  admin tenant backfill-columns  Converge tenant schema columns to the model shape
  admin tenant automigrate       Converge one tenant schema via Bun AutoMigrate (dev)
  admin b1 grant            Grant B1 platform admin to a user
  admin b1 send-invite       Ensure and deliver a pending b2.org_admin invite email
  admin transit-backfill    Ensure the <slug>-market and <slug>-market-pub Transit purpose keys for existing tenants
  admin db stats            Show database connection stats
  admin db checkpoint       Force a WAL checkpoint`,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	// Key subcommands
	keyCmd := &cobra.Command{
		Use:   "key",
		Short: "Key management",
		Long:  "Manage keys in OpenBao",
	}
	keyListCmd := &cobra.Command{
		Use:   "list",
		Short: "List all keys in OpenBao",
		Run:   runAdminKeyList,
	}
	keyCmd.AddCommand(keyListCmd)
	adminCmd.AddCommand(keyCmd)

	// Tenant subcommands
	tenantCmd := &cobra.Command{
		Use:   "tenant",
		Short: "Tenant management",
		Long:  "Manage tenant schemas and data",
	}
	tenantCreateCmd := &cobra.Command{
		Use:   "create",
		Short: "Create a new tenant",
		Run:   runAdminTenantCreate,
	}
	tenantRmCmd := &cobra.Command{
		Use:   "rm [tenant-id]",
		Short: "Remove a tenant and all its data",
		Run:   runAdminTenantRm,
	}
	tenantCmd.AddCommand(tenantCreateCmd)
	tenantCmd.AddCommand(tenantRmCmd)
	tenantCmd.AddCommand(newSeedCmd())
	tenantCmd.AddCommand(newBackfillCmd())
	tenantCmd.AddCommand(newAutoMigrateCmd())
	adminCmd.AddCommand(tenantCmd)

	// DB subcommands
	dbCmd := &cobra.Command{
		Use:   "db",
		Short: "Database operations",
		Long:  "Database administration commands",
	}
	dbStatsCmd := &cobra.Command{
		Use:   "stats",
		Short: "Show database connection statistics",
		Run:   runAdminDBStats,
	}
	dbCheckpointCmd := &cobra.Command{
		Use:   "checkpoint",
		Short: "Force a WAL checkpoint",
		Run:   runAdminDBCheckpoint,
	}
	dbCmd.AddCommand(dbStatsCmd)
	dbCmd.AddCommand(dbCheckpointCmd)
	adminCmd.AddCommand(dbCmd)

	// B1 subcommands (operator-only, DB-direct; see b1.go)
	adminCmd.AddCommand(newB1Cmd())

	// Transit backfill (root-level one-shot operator verb; see transit_backfill.go)
	adminCmd.AddCommand(newTransitBackfillCmd())

	return adminCmd
}

// ---------------------------------------------------------------------------
// Key handlers
// ---------------------------------------------------------------------------

func runAdminKeyList(cmd *cobra.Command, args []string) {
	fmt.Println("listing keys in OpenBao...")

	// NOTE: the in-cluster OpenBao service serves the same TLS-only listener
	// as dev (8200 is HTTPS) — plaintext http:// dies as EOF (TKT-089).
	openbaoAddr := config.GetEnv("OPENBAO_ADDR", "https://openbao.csprng.svc:8200")
	url := openbaoAddr + "/v1/secret/metadata?list=true"

	req, err := newHTTPRequest("GET", url, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create request: %v\n", err)
		os.Exit(1)
	}

	resp, err := doHTTPRequest(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to list keys: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		fmt.Fprintf(os.Stderr, "OpenBao returned HTTP %d\n", resp.StatusCode)
		os.Exit(1)
	}

	fmt.Println("keys retrieved from OpenBao (placeholder — response parsing not implemented)")
}

// ---------------------------------------------------------------------------
// Tenant handlers
// ---------------------------------------------------------------------------

func runAdminTenantCreate(cmd *cobra.Command, args []string) {
	fmt.Println("creating tenant...")

	ctx := context.Background()
	url := config.GetEnv("DATABASE_URL", "postgres://csprng:csprng@postgresql.csprng.svc:5432/csprng")

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect to database: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	// Check if tenants table exists
	var exists bool
	err = conn.QueryRow(ctx, "SELECT EXISTS (SELECT FROM information_schema.tables WHERE table_name = 'tenants')").Scan(&exists)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to check tenants table: %v\n", err)
		os.Exit(1)
	}

	if !exists {
		fmt.Println("tenants table does not exist — creating it...")
		_, err = conn.Exec(ctx, `
			CREATE TABLE IF NOT EXISTS tenants (
				id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				name TEXT NOT NULL UNIQUE,
				schema_name TEXT NOT NULL UNIQUE,
				created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
			)
		`)
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed to create tenants table: %v\n", err)
			os.Exit(1)
		}
	}

	fmt.Println("tenant created (placeholder — name/schema not provided)")
}

func runAdminTenantRm(cmd *cobra.Command, args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: admin tenant rm [tenant-id]")
		os.Exit(1)
	}
	tid := args[0]
	fmt.Printf("removing tenant %s and all its data...\n", tid)

	ctx := context.Background()
	url := config.GetEnv("DATABASE_URL", "postgres://csprng:csprng@postgresql.csprng.svc:5432/csprng")

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect to database: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	// Get tenant schema name
	var schemaName string
	err = conn.QueryRow(ctx, "SELECT schema_name FROM tenants WHERE id = $1", tid).Scan(&schemaName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tenant not found: %v\n", err)
		os.Exit(1)
	}

	// Drop tenant schema
	_, err = conn.Exec(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schemaName))
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to drop schema: %v\n", err)
		os.Exit(1)
	}

	// Remove from tenants table
	_, err = conn.Exec(ctx, "DELETE FROM tenants WHERE id = $1", tid)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to remove tenant record: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("tenant %s removed (schema %s dropped)\n", tid, schemaName)
}

// ---------------------------------------------------------------------------
// DB handlers
// ---------------------------------------------------------------------------

func runAdminDBStats(cmd *cobra.Command, args []string) {
	fmt.Println("database statistics:")

	ctx := context.Background()
	url := config.GetEnv("DATABASE_URL", "postgres://csprng:csprng@postgresql.csprng.svc:5432/csprng")

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect to database: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	rows, err := conn.Query(ctx, `
		SELECT datname, numbackends, xact_commit, xact_rollback, blks_read, blks_hit, tup_returned, tup_fetched
		FROM pg_stat_database
		WHERE datname = current_database()
	`)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to query stats: %v\n", err)
		os.Exit(1)
	}
	defer rows.Close()

	fmt.Printf("  %-20s %-10s %-10s %-10s %-10s %-10s\n", "database", "backends", "commits", "rollbacks", "blks_read", "blks_hit")
	for rows.Next() {
		var datname string
		var numbackends, xact_commit, xact_rollback, blks_read, blks_hit int64
		var tup_returned, tup_fetched int64
		if err := rows.Scan(&datname, &numbackends, &xact_commit, &xact_rollback, &blks_read, &blks_hit, &tup_returned, &tup_fetched); err != nil {
			fmt.Fprintf(os.Stderr, "failed to scan row: %v\n", err)
			continue
		}
		fmt.Printf("  %-20s %-10d %-10d %-10d %-10d %-10d\n", datname, numbackends, xact_commit, xact_rollback, blks_read, blks_hit)
	}
}

func runAdminDBCheckpoint(cmd *cobra.Command, args []string) {
	fmt.Println("forcing WAL checkpoint...")

	ctx := context.Background()
	url := config.GetEnv("DATABASE_URL", "postgres://csprng:csprng@postgresql.csprng.svc:5432/csprng")

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect to database: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	_, err = conn.Exec(ctx, "SELECT pg_checkpoint()")
	if err != nil {
		fmt.Fprintf(os.Stderr, "checkpoint failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("WAL checkpoint completed")
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func newHTTPRequest(method, url string, body []byte) (*http.Request, error) {
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		return nil, err
	}
	if token := os.Getenv("OPENBAO_TOKEN"); token != "" {
		req.Header.Set("X-Vault-Token", token)
	}
	return req, nil
}

type httpRequest interface {
	Do(req *http.Request) (*http.Response, error)
}

func doHTTPRequest(req *http.Request) (*http.Response, error) {
	// OPENBAO_CACERT (when set) trusts the dev CA; unset keeps system roots.
	client, err := config.OpenBaoHTTPClient(5 * time.Second)
	if err != nil {
		return nil, err
	}
	return client.Do(req)
}
