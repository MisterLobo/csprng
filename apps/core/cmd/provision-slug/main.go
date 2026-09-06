// Package main is the entry point for the csprng/core provision-slug CLI.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/jackc/pgx/v5"
	"github.com/spf13/cobra"
	"github.com/valyala/fasthttp"
)

var (
	slugRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}[a-z0-9]$|^[a-z0-9]$`)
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
  - tenants table subdomain column update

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
// Provision handler
// ---------------------------------------------------------------------------

func runProvision(cmd *cobra.Command, args []string) {
	slug, _ := cmd.Flags().GetString("slug")
	if err := validateSlug(slug); err != nil {
		fmt.Fprintf(os.Stderr, "invalid slug: %v\n", err)
		os.Exit(1)
	}

	cfg := config.LoadConfig()
	ctx := context.Background()

	fmt.Printf("Provisioning slug: %s\n", slug)

	// 1. Temporal namespace
	if err := provisionTemporal(ctx, slug, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "temporal: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  ✓ Temporal namespace %q created/verified\n", slug)

	// 2. Postgres schema
	if err := provisionPostgresSchema(ctx, cfg.DatabaseURL, slug); err != nil {
		fmt.Fprintf(os.Stderr, "postgres: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  ✓ Postgres schema %q created/verified\n", "tenant_"+slug)

	// 3. OpenBao transit path
	if err := provisionOpenBaoTransit(cfg.OpenBaoAddr, slug); err != nil {
		fmt.Fprintf(os.Stderr, "openbao: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  ✓ OpenBao transit path %q created/verified\n", slug+"/transit/keys")

	// 4. Valkey prefix
	if err := provisionValkeyPrefix(cfg.ValkeyAddr, slug); err != nil {
		fmt.Fprintf(os.Stderr, "valkey: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  ✓ Valkey prefix %q verified\n", slug+":")

	// 5. Tenants table subdomain update
	if err := updateTenantsSubdomain(ctx, cfg.DatabaseURL, slug); err != nil {
		fmt.Fprintf(os.Stderr, "tenants table: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  ✓ tenants table subdomain updated for %q\n", slug)

	fmt.Println("\nProvisioning complete.")
}

// ---------------------------------------------------------------------------
// Slug validation
// ---------------------------------------------------------------------------

func validateSlug(slug string) error {
	if slug == "" {
		return fmt.Errorf("slug cannot be empty")
	}
	if len(slug) < 1 || len(slug) > 64 {
		return fmt.Errorf("slug must be 1-64 characters")
	}
	if !slugRegex.MatchString(slug) {
		return fmt.Errorf("slug must be alphanumeric with hyphens, start/end with alphanumeric")
	}
	return nil
}

// ---------------------------------------------------------------------------
// Temporal namespace provisioning
// ---------------------------------------------------------------------------

func provisionTemporal(ctx context.Context, slug string, cfg *config.Config) error {
	// Use default Temporal frontend address from env or standard local dev address
	temporalAddr := config.GetEnv("TEMPORAL_ADDR", "localhost:7233")

	// Check if namespace exists via HTTP API
	checkURL := fmt.Sprintf("http://%s/namespaces/%s", temporalAddr, slug)
	req, err := http.NewRequestWithContext(ctx, "GET", checkURL, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("check namespace: %w", err)
	}
	resp.Body.Close()

	// If we get 200, namespace exists - we're idempotent
	if resp.StatusCode == 200 {
		return nil
	}

	// If not 404, something unexpected happened
	if resp.StatusCode != 404 {
		return fmt.Errorf("unexpected response checking namespace: HTTP %d", resp.StatusCode)
	}

	// Create namespace via HTTP API
	createURL := fmt.Sprintf("http://%s/namespaces/%s", temporalAddr, slug)
	createReqBody := fmt.Sprintf(`{"name": "%s", "description": "Namespace for tenant %s"}`, slug, slug)
	createReq, err := http.NewRequestWithContext(ctx, "POST", createURL, strings.NewReader(createReqBody))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	createReq.Header.Set("Content-Type", "application/json")

	createResp, err := client.Do(createReq)
	if err != nil {
		return fmt.Errorf("create namespace: %w", err)
	}
	defer createResp.Body.Close()

	if createResp.StatusCode >= 400 && createResp.StatusCode != 409 {
		return fmt.Errorf("create namespace: HTTP %d", createResp.StatusCode)
	}
	// 409 Conflict means namespace already exists - that's fine for idempotency

	return nil
}

// ---------------------------------------------------------------------------
// Postgres schema provisioning
// ---------------------------------------------------------------------------

func provisionPostgresSchema(ctx context.Context, databaseURL, slug string) error {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close(ctx)

	schemaName := "tenant_" + slug

	// CREATE SCHEMA IF NOT EXISTS is idempotent
	_, err = conn.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS "+schemaName)
	if err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// OpenBao transit path provisioning
// ---------------------------------------------------------------------------

func provisionOpenBaoTransit(addr, slug string) error {
	openbaoToken := os.Getenv("OPENBAO_TOKEN")
	if openbaoToken == "" {
		return fmt.Errorf("OPENBAO_TOKEN environment variable not set")
	}

	// Check if transit path exists by trying to read the key
	checkURL := fmt.Sprintf("%s/v1/%s/transit/keys/%s", addr, slug, slug)
	req, err := http.NewRequest("GET", checkURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Vault-Token", openbaoToken)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("check transit path: %w", err)
	}
	resp.Body.Close()

	// If we get a 200, path exists — we're idempotent
	if resp.StatusCode == 200 {
		return nil
	}

	// If 404, we need to create it
	if resp.StatusCode != 404 {
		return fmt.Errorf("unexpected response checking transit path: HTTP %d", resp.StatusCode)
	}

	// Create the transit key path
	createURL := fmt.Sprintf("%s/v1/%s/transit/keys/%s", addr, slug, slug)
	createReq, err := http.NewRequest("POST", createURL, nil)
	if err != nil {
		return err
	}
	createReq.Header.Set("X-Vault-Token", openbaoToken)

	createResp, err := client.Do(createReq)
	if err != nil {
		return fmt.Errorf("create transit path: %w", err)
	}
	defer createResp.Body.Close()

	if createResp.StatusCode >= 400 {
		return fmt.Errorf("create transit path: HTTP %d", createResp.StatusCode)
	}

	return nil
}

// ---------------------------------------------------------------------------
// Valkey prefix provisioning
// ---------------------------------------------------------------------------

func provisionValkeyPrefix(addr, slug string) error {
	// Use a connection test with PING and SET to verify Valkey connectivity
	mc := &fasthttp.HostClient{
		Addr:         addr,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 5 * time.Second,
	}

	// Build a raw RESP command: PING
	// Valkey uses RESP protocol - we send PING to verify connectivity
	req := fasthttp.AcquireRequest()
	resp := fasthttp.AcquireResponse()
	defer fasthttp.ReleaseRequest(req)
	defer fasthttp.ReleaseResponse(resp)

	req.Header.SetMethod("POST")
	req.SetRequestURI("/")

	// RESP command: PING
	// *1\r\n$4\r\nPING\r\n
	req.SetBody([]byte("*1\r\n$4\r\nPING\r\n"))

	err := mc.Do(req, resp)
	if err != nil {
		return fmt.Errorf("connect to valkey: %w", err)
	}

	if resp.StatusCode() != 200 {
		return fmt.Errorf("valkey: HTTP %d", resp.StatusCode())
	}

	// Additionally, set a key with the prefix to mark provisioning
	// SET <slug>:provisioned 1
	setReq := fasthttp.AcquireRequest()
	setResp := fasthttp.AcquireResponse()
	defer fasthttp.ReleaseRequest(setReq)
	defer fasthttp.ReleaseResponse(setResp)

	setReq.Header.SetMethod("POST")
	setReq.SetRequestURI("/")
	// RESP: SET <slug>:provisioned 1
	// *3\r\n$3\r\nSET\r\n$<len(slug)+13>\r\n<slug>:provisioned\r\n$1\r\n1\r\n
	setKey := slug + ":provisioned"
	setReq.SetBody([]byte(fmt.Sprintf("*3\r\n$3\r\nSET\r\n$%d\r\n%s\r\n$1\r\n1\r\n", len(setKey), setKey)))

	err = mc.Do(setReq, setResp)
	if err != nil {
		return fmt.Errorf("set prefix key: %w", err)
	}

	if setResp.StatusCode() != 200 {
		return fmt.Errorf("set prefix key: HTTP %d", setResp.StatusCode())
	}

	return nil
}

// ---------------------------------------------------------------------------
// Tenants table subdomain update
// ---------------------------------------------------------------------------

func updateTenantsSubdomain(ctx context.Context, databaseURL, slug string) error {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close(ctx)

	// Ensure tenants table exists
	var exists bool
	err = conn.QueryRow(ctx, "SELECT EXISTS (SELECT FROM information_schema.tables WHERE table_name = 'tenants')").Scan(&exists)
	if err != nil {
		return fmt.Errorf("check tenants table: %w", err)
	}

	if !exists {
		// Create minimal tenants table with subdomain column
		_, err = conn.Exec(ctx, `
			CREATE TABLE IF NOT EXISTS tenants (
				id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				subdomain TEXT UNIQUE,
				name TEXT NOT NULL,
				created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
			)
		`)
		if err != nil {
			return fmt.Errorf("create tenants table: %w", err)
		}
	}

	// Insert or update subdomain
	// Since we don't have the tenant ID here, we create a placeholder entry
	// The subdomain column is unique, so this is effectively an upsert by subdomain
	_, err = conn.Exec(ctx, `
		INSERT INTO tenants (subdomain, name)
		VALUES ($1, $1)
		ON CONFLICT (subdomain) DO UPDATE SET
			updated_at = NOW()
	`, slug)
	if err != nil {
		return fmt.Errorf("upsert subdomain: %w", err)
	}

	return nil
}
