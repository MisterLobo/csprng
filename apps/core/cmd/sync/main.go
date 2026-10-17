// Package main is the entry point for the csprng/core sync CLI.
//
// The sync command reconciles provider metadata across three derived stores:
// embeddings (pgvector), graph (Apache AGE), and availability blocks.
// It is idempotent: re-running updates stale data without duplicating rows.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/graph"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// OutputEvent represents a single JSON lines output event.
type OutputEvent struct {
	Action     string `json:"action"`
	ProviderID string `json:"provider_id,omitempty"`
	Status     string `json:"status"`
	Detail     string `json:"detail,omitempty"`
}

// SummaryEvent represents the summary JSON lines output event.
type SummaryEvent struct {
	Action  string `json:"action"`
	Total   int    `json:"total"`
	OK      int    `json:"ok"`
	Skipped int    `json:"skipped"`
	Error   int    `json:"error"`
}

// outputWriter is the destination for JSON lines output. It defaults to
// os.Stdout and can be overridden in tests.
var outputWriter io.Writer = os.Stdout

// SyncOptions holds the sync configuration.
type SyncOptions struct {
	TenantID string
	DryRun   bool
	Output   string
	DB       *bun.DB
	// EmbeddingGenerator is the embedding service client. If nil, embeddings
	// sync is skipped with a warning.
	EmbeddingGenerator EmbeddingGenerator
}

// EmbeddingGenerator abstracts the embedding generation service.
// The real implementation calls the P runtime (vLLM) via gRPC or HTTP.
type EmbeddingGenerator interface {
	// Generate produces an int8-quantized embedding vector for the given text.
	// Returns the embedding, model version, and model dimension.
	Generate(ctx context.Context, text string) (*EmbeddingResult, error)
}

// EmbeddingResult holds the generated embedding.
type EmbeddingResult struct {
	Embedding      []int32
	ModelVersion   string
	ModelDimension int
}

// ProviderInfo holds the minimal provider data needed for sync.
type ProviderInfo struct {
	ID       uuid.UUID
	OrgID    *string
	Nickname string
}

func main() {
	root := newRootCmd()
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	var (
		tenantID string
		dryRun   bool
		output   string
	)

	rootCmd := &cobra.Command{
		Use:   "sync",
		Short: "Sync provider metadata across stores",
		Long: `Sync provider metadata across embeddings, graph, and availability stores.

Usage:
  sync embeddings --tenant-id <tid>    Sync provider embeddings
  sync graph --tenant-id <tid>         Sync provider graph vertices
  sync availability --tenant-id <tid>  Sync default availability blocks
  sync all --tenant-id <tid>           Sync all three stores`,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	rootCmd.PersistentFlags().StringVar(&tenantID, "tenant-id", "", "Tenant ID (required)")
	rootCmd.PersistentFlags().BoolVar(&dryRun, "dry-run", false, "Preview changes without writing")
	rootCmd.PersistentFlags().StringVar(&output, "output", "json-lines", "Output format (json-lines)")

	rootCmd.MarkPersistentFlagRequired("tenant-id")

	rootCmd.AddCommand(newEmbeddingsCmd())
	rootCmd.AddCommand(newGraphCmd())
	rootCmd.AddCommand(newAvailabilityCmd())
	rootCmd.AddCommand(newAllCmd())

	// Store flags in the root command's context for subcommands to access
	rootCmd.RunE = func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	}
	_ = tenantID
	_ = dryRun
	_ = output

	return rootCmd
}

func newEmbeddingsCmd() *cobra.Command {
	var (
		tenantID string
		dryRun   bool
		output   string
	)
	cmd := &cobra.Command{
		Use:   "embeddings",
		Short: "Sync provider embeddings",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSync(cmd.Context(), "embeddings", tenantID, dryRun, output)
		},
	}
	cmd.Flags().StringVar(&tenantID, "tenant-id", "", "Tenant ID (required)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Preview changes without writing")
	cmd.Flags().StringVar(&output, "output", "json-lines", "Output format (json-lines)")
	cmd.MarkFlagRequired("tenant-id")
	return cmd
}

func newGraphCmd() *cobra.Command {
	var (
		tenantID string
		dryRun   bool
		output   string
	)
	cmd := &cobra.Command{
		Use:   "graph",
		Short: "Sync provider graph vertices",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSync(cmd.Context(), "graph", tenantID, dryRun, output)
		},
	}
	cmd.Flags().StringVar(&tenantID, "tenant-id", "", "Tenant ID (required)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Preview changes without writing")
	cmd.Flags().StringVar(&output, "output", "json-lines", "Output format (json-lines)")
	cmd.MarkFlagRequired("tenant-id")
	return cmd
}

func newAvailabilityCmd() *cobra.Command {
	var (
		tenantID string
		dryRun   bool
		output   string
	)
	cmd := &cobra.Command{
		Use:   "availability",
		Short: "Sync default availability blocks",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSync(cmd.Context(), "availability", tenantID, dryRun, output)
		},
	}
	cmd.Flags().StringVar(&tenantID, "tenant-id", "", "Tenant ID (required)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Preview changes without writing")
	cmd.Flags().StringVar(&output, "output", "json-lines", "Output format (json-lines)")
	cmd.MarkFlagRequired("tenant-id")
	return cmd
}

func newAllCmd() *cobra.Command {
	var (
		tenantID string
		dryRun   bool
		output   string
	)
	cmd := &cobra.Command{
		Use:   "all",
		Short: "Sync all three stores",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSync(cmd.Context(), "all", tenantID, dryRun, output)
		},
	}
	cmd.Flags().StringVar(&tenantID, "tenant-id", "", "Tenant ID (required)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Preview changes without writing")
	cmd.Flags().StringVar(&output, "output", "json-lines", "Output format (json-lines)")
	cmd.MarkFlagRequired("tenant-id")
	return cmd
}

func runSync(ctx context.Context, action, tenantID string, dryRun bool, output string) error {
	if err := models.ValidateTenantID(tenantID); err != nil {
		return fmt.Errorf("invalid tenant ID: %w", err)
	}

	dsn := config.GetEnv("DATABASE_URL", "postgres://csprng:csprng@localhost:5432/csprng?sslmode=disable")
	db, err := connectDB(ctx, dsn)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}
	defer db.Close()

	opts := &SyncOptions{
		TenantID: tenantID,
		DryRun:   dryRun,
		Output:   output,
		DB:       db,
	}

	// Create embedding generator if service address is configured
	if addr := config.GetEnv("CSPRNG_EMBEDDING_SERVICE_ADDR", ""); addr != "" {
		opts.EmbeddingGenerator = NewGRPCEmbeddingGenerator(addr)
	}

	var syncErr error
	switch action {
	case "embeddings":
		syncErr = syncEmbeddings(ctx, opts)
	case "graph":
		syncErr = syncGraph(ctx, opts)
	case "availability":
		syncErr = syncAvailability(ctx, opts)
	case "all":
		syncErr = syncAll(ctx, opts)
	default:
		return fmt.Errorf("unknown action: %s", action)
	}

	return syncErr
}

func connectDB(ctx context.Context, dsn string) (*bun.DB, error) {
	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	db := bun.NewDB(sqlDB, pgdialect.New())
	if err := db.PingContext(ctx); err != nil {
		return nil, err
	}
	return db, nil
}

func syncAll(ctx context.Context, opts *SyncOptions) error {
	var hasError bool
	if err := syncEmbeddings(ctx, opts); err != nil {
		hasError = true
	}
	if err := syncGraph(ctx, opts); err != nil {
		hasError = true
	}
	if err := syncAvailability(ctx, opts); err != nil {
		hasError = true
	}
	if hasError {
		return fmt.Errorf("one or more syncs failed")
	}
	return nil
}

// ---------------------------------------------------------------------------
// Embeddings sync
// ---------------------------------------------------------------------------

func syncEmbeddings(ctx context.Context, opts *SyncOptions) error {
	if opts.EmbeddingGenerator == nil {
		fmt.Fprintln(os.Stderr, "WARNING: CSPRNG_EMBEDDING_SERVICE_ADDR not set — skipping embeddings sync")
		writeOutput(OutputEvent{Action: "embeddings", Status: "skipped", Detail: "embedding service not configured"})
		writeSummary(0, 0, 1, 0)
		return nil
	}

	providers, err := fetchProviders(ctx, opts)
	if err != nil {
		return fmt.Errorf("failed to fetch providers: %w", err)
	}

	var okCount, skipCount, errCount int
	for _, p := range providers {
		result := OutputEvent{Action: "embeddings", ProviderID: p.ID.String()}

		if opts.DryRun {
			result.Status = "skipped"
			result.Detail = "dry-run mode"
			skipCount++
			writeOutput(result)
			continue
		}

		// Generate embedding from provider display name
		embResult, err := opts.EmbeddingGenerator.Generate(ctx, p.Nickname)
		if err != nil {
			result.Status = "error"
			result.Detail = fmt.Sprintf("embedding generation failed: %v", err)
			errCount++
			writeOutput(result)
			continue
		}

		// Upsert into provider_embeddings
		if err := upsertEmbedding(ctx, opts, p.ID, embResult); err != nil {
			result.Status = "error"
			result.Detail = fmt.Sprintf("upsert failed: %v", err)
			errCount++
			writeOutput(result)
			continue
		}

		result.Status = "ok"
		result.Detail = fmt.Sprintf("model=%s dim=%d", embResult.ModelVersion, embResult.ModelDimension)
		okCount++
		writeOutput(result)
	}

	writeSummary(len(providers), okCount, skipCount, errCount)
	if errCount > 0 {
		return fmt.Errorf("%d provider(s) failed embeddings sync", errCount)
	}
	return nil
}

func upsertEmbedding(ctx context.Context, opts *SyncOptions, providerID uuid.UUID, result *EmbeddingResult) error {
	schema, err := models.SchemaName(opts.TenantID)
	if err != nil {
		return err
	}

	if opts.DB == nil {
		return fmt.Errorf("database connection is nil")
	}
	quotedSchema := `"` + schema + `"`

	query := fmt.Sprintf(`
		INSERT INTO %s.provider_embeddings (provider_id, embedding, model_version, model_dimension, is_stale, created_at, updated_at)
		VALUES ($1, $2, $3, $4, false, now(), now())
		ON CONFLICT (provider_id) DO UPDATE SET
			embedding = EXCLUDED.embedding,
			model_version = EXCLUDED.model_version,
			model_dimension = EXCLUDED.model_dimension,
			is_stale = false,
			updated_at = now()
	`, quotedSchema)

	// Convert []int32 to pgvector format
	embeddingStr := int32SliceToVector(result.Embedding)

	_, err = opts.DB.ExecContext(ctx, query, providerID, embeddingStr, result.ModelVersion, result.ModelDimension)
	return err
}

// ---------------------------------------------------------------------------
// Graph sync
// ---------------------------------------------------------------------------

func syncGraph(ctx context.Context, opts *SyncOptions) error {
	providers, err := fetchProviders(ctx, opts)
	if err != nil {
		return fmt.Errorf("failed to fetch providers: %w", err)
	}

	// Check if Apache AGE extension is available
	if err := checkAgeExtension(ctx, opts); err != nil {
		fmt.Fprintf(os.Stderr, "WARNING: Apache AGE not available: %v — skipping graph sync\n", err)
		for _, p := range providers {
			writeOutput(OutputEvent{Action: "graph", ProviderID: p.ID.String(), Status: "skipped", Detail: "AGE not available"})
		}
		writeSummary(len(providers), 0, len(providers), 0)
		return nil
	}

	// Ensure the per-tenant graph and schema exist
	if !opts.DryRun {
		if err := graph.CreateGraph(ctx, opts.DB, opts.TenantID); err != nil {
			return fmt.Errorf("failed to create graph: %w", err)
		}
		if err := graph.EnsureSchema(ctx, opts.DB, opts.TenantID); err != nil {
			return fmt.Errorf("failed to ensure graph schema: %w", err)
		}
	}

	var okCount, skipCount, errCount int
	for _, p := range providers {
		result := OutputEvent{Action: "graph", ProviderID: p.ID.String()}

		if opts.DryRun {
			result.Status = "skipped"
			result.Detail = "dry-run mode"
			skipCount++
			writeOutput(result)
			continue
		}

		// Insert/update Provider vertex
		err := graph.InsertVertex(ctx, opts.DB, opts.TenantID, graph.LabelProvider,
			map[string]interface{}{"provider_id": p.ID.String(), "tenant_id": opts.TenantID})
		if err != nil {
			result.Status = "error"
			result.Detail = fmt.Sprintf("insert vertex failed: %v", err)
			errCount++
			writeOutput(result)
			continue
		}

		// Insert BELONGS_TO edge if provider has an org
		if p.OrgID != nil && *p.OrgID != "" {
			err = graph.InsertEdge(ctx, opts.DB, opts.TenantID, graph.EdgeBelongsTo,
				p.ID.String(), *p.OrgID, "provider_id",
				map[string]interface{}{"tenant_id": opts.TenantID, "role": "member"})
			if err != nil {
				result.Status = "error"
				result.Detail = fmt.Sprintf("insert edge failed: %v", err)
				errCount++
				writeOutput(result)
				continue
			}
		}

		result.Status = "ok"
		result.Detail = "vertex upserted"
		okCount++
		writeOutput(result)
	}

	writeSummary(len(providers), okCount, skipCount, errCount)
	if errCount > 0 {
		return fmt.Errorf("%d provider(s) failed graph sync", errCount)
	}
	return nil
}

func checkAgeExtension(ctx context.Context, opts *SyncOptions) error {
	if opts.DB == nil {
		return fmt.Errorf("database connection is nil")
	}

	var exists bool
	err := opts.DB.QueryRowContext(ctx,
		"SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'age')").Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("age extension not installed")
	}
	return nil
}

// ---------------------------------------------------------------------------
// Availability sync
// ---------------------------------------------------------------------------

func syncAvailability(ctx context.Context, opts *SyncOptions) error {
	providers, err := fetchProviders(ctx, opts)
	if err != nil {
		return fmt.Errorf("failed to fetch providers: %w", err)
	}

	schema, err := models.SchemaName(opts.TenantID)
	if err != nil {
		return err
	}
	quotedSchema := `"` + schema + `"`

	var okCount, skipCount, errCount int
	for _, p := range providers {
		result := OutputEvent{Action: "availability", ProviderID: p.ID.String()}

		// Count active blocks
		var blockCount int
		err := opts.DB.QueryRowContext(ctx,
			fmt.Sprintf("SELECT COUNT(*) FROM %s.availability_blocks WHERE provider_id = $1 AND is_active = TRUE", quotedSchema),
			p.ID).Scan(&blockCount)
		if err != nil {
			result.Status = "error"
			result.Detail = fmt.Sprintf("count blocks failed: %v", err)
			errCount++
			writeOutput(result)
			continue
		}

		if blockCount > 0 {
			result.Status = "skipped"
			result.Detail = fmt.Sprintf("provider already has %d active block(s)", blockCount)
			skipCount++
			writeOutput(result)
			continue
		}

		if opts.DryRun {
			result.Status = "skipped"
			result.Detail = "dry-run mode (would create 5 default blocks)"
			skipCount++
			writeOutput(result)
			continue
		}

		// Create 5 default blocks (Mon-Fri 09:00-17:00 UTC)
		if err := insertDefaultBlocks(ctx, opts, quotedSchema, p.ID); err != nil {
			result.Status = "error"
			result.Detail = fmt.Sprintf("insert blocks failed: %v", err)
			errCount++
			writeOutput(result)
			continue
		}

		result.Status = "ok"
		result.Detail = "created 5 default blocks (Mon-Fri 09:00-17:00 UTC)"
		okCount++
		writeOutput(result)
	}

	writeSummary(len(providers), okCount, skipCount, errCount)
	if errCount > 0 {
		return fmt.Errorf("%d provider(s) failed availability sync", errCount)
	}
	return nil
}

func insertDefaultBlocks(ctx context.Context, opts *SyncOptions, quotedSchema string, providerID uuid.UUID) error {
	if opts.DB == nil {
		return fmt.Errorf("database connection is nil")
	}

	query := fmt.Sprintf(`
		INSERT INTO %s.availability_blocks (provider_id, name, day_of_week, start_local, end_local, timezone, buffer_minutes, is_active, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, TRUE, now(), now())
	`, quotedSchema)

	for day := 0; day <= 4; day++ { // Monday=0 through Friday=4
		_, err := opts.DB.ExecContext(ctx, query,
			providerID, "Default (Mon–Fri 9–5)", day, "09:00:00", "17:00:00", "UTC", 0)
		if err != nil {
			return fmt.Errorf("insert block for day %d: %w", day, err)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Shared helpers
// ---------------------------------------------------------------------------

func fetchProviders(ctx context.Context, opts *SyncOptions) ([]ProviderInfo, error) {
	schema, err := models.SchemaName(opts.TenantID)
	if err != nil {
		return nil, err
	}

	if opts.DB == nil {
		return nil, fmt.Errorf("database connection is nil")
	}
	quotedSchema := `"` + schema + `"`

	rows, err := opts.DB.QueryContext(ctx, fmt.Sprintf(
		"SELECT id, org_id, display_name FROM %s.providers WHERE deleted_at IS NULL", quotedSchema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var providers []ProviderInfo
	for rows.Next() {
		var p ProviderInfo
		var orgID *string
		if err := rows.Scan(&p.ID, &orgID, &p.Nickname); err != nil {
			return nil, err
		}
		p.OrgID = orgID
		providers = append(providers, p)
	}
	return providers, rows.Err()
}

func writeOutput(event interface{}) {
	data, err := json.Marshal(event)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to marshal output: %v\n", err)
		return
	}
	fmt.Fprintln(outputWriter, string(data))
}

func writeSummary(total, ok, skipped, errCount int) {
	writeOutput(SummaryEvent{
		Action:  "summary",
		Total:   total,
		OK:      ok,
		Skipped: skipped,
		Error:   errCount,
	})
}

// int32SliceToVector converts a []int32 to a pgvector string format "[1,2,3,...]".
func int32SliceToVector(slice []int32) string {
	if len(slice) == 0 {
		return "[]"
	}
	// Build the string representation
	result := "["
	for i, v := range slice {
		if i > 0 {
			result += ","
		}
		result += fmt.Sprintf("%d", v)
	}
	result += "]"
	return result
}

// GRPCEmbeddingGenerator is a gRPC-based embedding generator.
type GRPCEmbeddingGenerator struct {
	addr string
}

// NewGRPCEmbeddingGenerator creates a new gRPC embedding generator.
func NewGRPCEmbeddingGenerator(addr string) *GRPCEmbeddingGenerator {
	return &GRPCEmbeddingGenerator{addr: addr}
}

// Generate calls the embedding service to generate an embedding.
// This is a placeholder implementation that will be replaced with a real
// gRPC client when the P runtime service is available.
func (g *GRPCEmbeddingGenerator) Generate(ctx context.Context, text string) (*EmbeddingResult, error) {
	// TODO: Implement gRPC call to the embedding service
	// For now, return a deterministic pseudo-embedding based on the text
	// This allows the sync command to be tested without the actual service
	return nil, fmt.Errorf("embedding service not implemented at address %s", g.addr)
}

// Ensure time is used (for potential future use)
var _ = time.Now
