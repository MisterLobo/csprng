// Package main is the entry point for the csprng/core sync CLI.
//
// The sync command reconciles provider metadata across three derived stores:
// embeddings (pgvector), graph (Apache AGE), and availability blocks.
// It is idempotent: re-running updates stale data without duplicating rows.
package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/graph"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/providersync"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	// Registers the "pgx" database/sql driver that connectDB opens.
	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	// embeddingDimension is the only vector width provider_embeddings
	// accepts. ADR-019 D1 pins BAAI/bge-base-en-v1.5 at 768 dims and
	// migration 000038 moves the column to vector(768) to match; a vector
	// of any other width is refused before it can poison the index.
	embeddingDimension = 768

	// outputJSONLines is the only --output format the CLI emits.
	outputJSONLines = "json-lines"

	// defaultEmbeddingTimeout bounds one embedding service round trip.
	defaultEmbeddingTimeout = 30 * time.Second

	// maxEmbeddingResponseBytes bounds what is read from the embedding
	// service so a hostile or broken peer cannot exhaust memory.
	maxEmbeddingResponseBytes = 1 << 20

	actionEmbeddings   = "embeddings"
	actionGraph        = "graph"
	actionAvailability = "availability"
	actionSummary      = "summary"

	statusOK      = "ok"
	statusSkipped = "skipped"
	statusError   = "error"
)

// errAgeUnavailable is the sentinel for a venue whose Apache AGE install
// cannot serve the graph package. It aliases the providersync sentinel
// the extracted checkAgeExtension now delegates to, so existing
// errors.Is checks keep passing by identity.
var errAgeUnavailable = providersync.ErrAgeUnavailable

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
// The CLI's active implementation calls the embedding gRPC seam
// (searchv1.EmbeddingService.EmbedQuery via providersync.GRPCEmbeddingGenerator),
// matching the provider.activated consumer; the legacy HTTP client
// (HTTPEmbeddingGenerator) is retained for other callers but is no
// longer wired into this command. Moved into providersync by the
// TKT-331g extraction; this alias keeps every existing reference
// (SyncOptions, tests) compiling against the one canonical interface.
type EmbeddingGenerator = providersync.EmbeddingGenerator

// EmbeddingResult holds the generated embedding (providersync-owned
// since the TKT-331g extraction; aliased here for existing callers).
type EmbeddingResult = providersync.EmbeddingResult

// ProviderInfo holds the minimal provider data needed for sync.
//
// DisplayName is providers.display_name — the only human label the table
// carries (there is no name/description column). Status is
// providers.status (added by the TKT-331g extraction for the worker's
// active-gate re-read); the batch CLI never emits it, so its output is
// unchanged.
type ProviderInfo struct {
	ID          uuid.UUID
	OrgID       *string
	DisplayName string
	Status      string
}

func main() {
	root := newRootCmd()
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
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
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}

	// Global flags: declared once on the root and inherited by every
	// subcommand, so the flag surface cannot drift between them.
	rootCmd.PersistentFlags().String("tenant-id", "", "Tenant ID (required)")
	rootCmd.PersistentFlags().Bool("dry-run", false, "Preview changes without writing")
	rootCmd.PersistentFlags().String("output", outputJSONLines, "Output format (json-lines)")

	rootCmd.AddCommand(newEmbeddingsCmd())
	rootCmd.AddCommand(newGraphCmd())
	rootCmd.AddCommand(newAvailabilityCmd())
	rootCmd.AddCommand(newAllCmd())

	return rootCmd
}

// newSyncSubCmd builds one subcommand. The flags are inherited from the
// root's persistent set; the subcommand only reads them.
func newSyncSubCmd(action, short string) *cobra.Command {
	return &cobra.Command{
		Use:   action,
		Short: short,
		RunE: func(cmd *cobra.Command, args []string) error {
			tenantID, err := cmd.Flags().GetString("tenant-id")
			if err != nil {
				return err
			}
			dryRun, err := cmd.Flags().GetBool("dry-run")
			if err != nil {
				return err
			}
			output, err := cmd.Flags().GetString("output")
			if err != nil {
				return err
			}
			if strings.TrimSpace(tenantID) == "" {
				return fmt.Errorf("required flag %q not set", "tenant-id")
			}
			return runSync(cmd.Context(), action, tenantID, dryRun, output)
		},
	}
}

func newEmbeddingsCmd() *cobra.Command {
	return newSyncSubCmd(actionEmbeddings, "Sync provider embeddings")
}

func newGraphCmd() *cobra.Command {
	return newSyncSubCmd(actionGraph, "Sync provider graph vertices")
}

func newAvailabilityCmd() *cobra.Command {
	return newSyncSubCmd(actionAvailability, "Sync default availability blocks")
}

func newAllCmd() *cobra.Command {
	return newSyncSubCmd("all", "Sync all three stores")
}

// resolveOutputFormat validates --output. Only json-lines exists today; an
// unset value means the default rather than an error.
func resolveOutputFormat(output string) (string, error) {
	switch strings.TrimSpace(output) {
	case "", outputJSONLines:
		return outputJSONLines, nil
	default:
		return "", fmt.Errorf("unsupported output format %q (supported: %s)", output, outputJSONLines)
	}
}

func runSync(ctx context.Context, action, tenantID string, dryRun bool, output string) error {
	if err := models.ValidateTenantID(tenantID); err != nil {
		return fmt.Errorf("invalid tenant ID: %w", err)
	}

	format, err := resolveOutputFormat(output)
	if err != nil {
		return err
	}

	// Resolve the handler before touching the database: an unknown action
	// is a usage error and must not depend on the venue being reachable.
	var run func(context.Context, *SyncOptions) error
	switch action {
	case actionEmbeddings:
		run = syncEmbeddings
	case actionGraph:
		run = syncGraph
	case actionAvailability:
		run = syncAvailability
	case "all":
		run = syncAll
	default:
		return fmt.Errorf("unknown action: %s", action)
	}

	dsn := config.GetEnv("DATABASE_URL", "postgres://csprng:***@localhost:5432/csprng?sslmode=disable")
	db, err := connectDB(ctx, dsn)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}
	defer db.Close()

	opts := &SyncOptions{
		TenantID: tenantID,
		DryRun:   dryRun,
		Output:   format,
		DB:       db,
	}

	// TKT-391: the embedding leg calls the embedding gRPC seam, matching
	// the provider.activated consumer — never the legacy HTTP client.
	// The dial is lazy, so an unreachable service is a Generate-time
	// error; an unusable mint config fails loudly here instead.
	if addr := strings.TrimSpace(config.GetEnv("CSPRNG_EMBEDDING_SERVICE_ADDR", "")); addr != "" {
		gen, closeConn, err := newGRPCEmbeddingGenerator(ctx, addr)
		if err != nil {
			return fmt.Errorf("embedding service configuration: %w", err)
		}
		defer closeConn()
		opts.EmbeddingGenerator = gen
	}

	return run(ctx, opts)
}

func connectDB(ctx context.Context, dsn string) (*bun.DB, error) {
	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	db := bun.NewDB(sqlDB, pgdialect.New())
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func syncAll(ctx context.Context, opts *SyncOptions) error {
	var hasError bool
	for _, step := range []struct {
		name string
		fn   func(context.Context, *SyncOptions) error
	}{
		{actionEmbeddings, syncEmbeddings},
		{actionGraph, syncGraph},
		{actionAvailability, syncAvailability},
	} {
		if err := step.fn(ctx, opts); err != nil {
			fmt.Fprintf(os.Stderr, "WARNING: %s sync failed: %v\n", step.name, err)
			hasError = true
		}
	}
	if hasError {
		return errors.New("one or more syncs failed")
	}
	return nil
}

// ---------------------------------------------------------------------------
// Embeddings sync
// ---------------------------------------------------------------------------

func syncEmbeddings(ctx context.Context, opts *SyncOptions) error {
	providers, err := fetchProviders(ctx, opts)
	if err != nil {
		return fmt.Errorf("failed to fetch providers: %w", err)
	}

	// Graceful degradation: with no embedding service configured every
	// provider is reported as skipped, one line each, and the command
	// succeeds (AC8).
	if opts.EmbeddingGenerator == nil {
		fmt.Fprintln(os.Stderr, "WARNING: CSPRNG_EMBEDDING_SERVICE_ADDR not set — skipping embeddings sync")
		for _, p := range providers {
			writeOutput(OutputEvent{
				Action:     actionEmbeddings,
				ProviderID: p.ID.String(),
				Status:     statusSkipped,
				Detail:     "embedding service not configured",
			})
		}
		writeSummary(len(providers), 0, len(providers), 0)
		return nil
	}

	var okCount, skipCount, errCount int
	for _, p := range providers {
		result := OutputEvent{Action: actionEmbeddings, ProviderID: p.ID.String()}

		if opts.DryRun {
			result.Status = statusSkipped
			result.Detail = "dry-run mode"
			skipCount++
			writeOutput(result)
			continue
		}

		// Per-provider body extracted to providersync (TKT-331g):
		// generate (skips on service failure) + persist through the
		// local upsertEmbedding adapter. Output mapping unchanged.
		outcome, legErr := providersync.SyncEmbedding(ctx, providersync.Deps{
			TenantID:  opts.TenantID,
			Generator: opts.EmbeddingGenerator,
			Persist:   syncPersistAdapter(opts),
		}, opts.TenantID, toSyncProviderInfo(p))
		if legErr != nil {
			result.Status = statusError
			result.Detail = fmt.Sprintf("upsert failed: %v", legErr)
			errCount++
			writeOutput(result)
			continue
		}
		if outcome.Skipped {
			result.Status = statusSkipped
			result.Detail = outcome.SkipDetail
			skipCount++
			writeOutput(result)
			continue
		}

		result.Status = statusOK
		result.Detail = fmt.Sprintf("model=%s dim=%d", outcome.ModelVersion, outcome.ModelDimension)
		okCount++
		writeOutput(result)
	}

	writeSummary(len(providers), okCount, skipCount, errCount)
	if errCount > 0 {
		return fmt.Errorf("%d provider(s) failed embeddings sync", errCount)
	}
	return nil
}

// upsertEmbedding writes one provider's vector into provider_embeddings.
//
// provider_embeddings carries no unique constraint on provider_id —
// 000032 creates it with PRIMARY KEY (id) alone — so `ON CONFLICT
// (provider_id)` is not a legal conflict target (SQLSTATE 42P10). The
// registration-side writer (TKT-106n, internal/server/
// provider_embeddings_writer.go storeEmbeddings) upserts by
// UPDATE-then-INSERT keyed on provider_id; this mirrors that writer so
// both paths agree and a re-run updates in place instead of duplicating.
//
// The vector literal is cast explicitly (`?::public.vector`): pgvector's
// `vector` type lives in the public schema, and the tenant schema's
// search_path does not resolve it.
func upsertEmbedding(ctx context.Context, opts *SyncOptions, providerID uuid.UUID, result *EmbeddingResult) error {
	schema, err := models.SchemaName(opts.TenantID)
	if err != nil {
		return err
	}
	if opts.DB == nil {
		return errors.New("database connection is nil")
	}
	if result == nil {
		return errors.New("embedding result is nil")
	}
	if len(result.Embedding) != embeddingDimension {
		return fmt.Errorf("embedding for provider %s has %d dimensions, want %d",
			providerID, len(result.Embedding), embeddingDimension)
	}

	table := quoteSchemaTable(schema, "provider_embeddings")
	literal := int32SliceToVector(result.Embedding)

	res, err := opts.DB.NewRaw(
		"UPDATE "+table+
			" SET embedding = ?::public.vector, model_version = ?, model_dimension = ?, is_stale = false, updated_at = now()"+
			" WHERE provider_id = ?::uuid",
		literal, result.ModelVersion, result.ModelDimension, providerID.String(),
	).Exec(ctx)
	if err != nil {
		return err
	}
	if affected, aerr := res.RowsAffected(); aerr == nil && affected > 0 {
		return nil
	}

	_, err = opts.DB.NewRaw(
		"INSERT INTO "+table+
			" (provider_id, embedding, model_version, model_dimension, is_stale, created_at, updated_at)"+
			" VALUES (?::uuid, ?::public.vector, ?, ?, false, now(), now())",
		providerID.String(), literal, result.ModelVersion, result.ModelDimension,
	).Exec(ctx)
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

	// Apache AGE is optional: on a venue that does not have a usable AGE
	// install, every provider is reported skipped and the command succeeds.
	if ageErr := checkAgeExtension(ctx, opts); ageErr != nil {
		fmt.Fprintf(os.Stderr, "WARNING: Apache AGE unavailable (%v) — skipping graph sync\n", ageErr)
		for _, p := range providers {
			writeOutput(OutputEvent{
				Action:     actionGraph,
				ProviderID: p.ID.String(),
				Status:     statusSkipped,
				Detail:     "AGE not available: " + ageErr.Error(),
			})
		}
		writeSummary(len(providers), 0, len(providers), 0)
		return nil
	}

	// Ensure the per-tenant graph and schema exist. Dry-run writes nothing.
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
		result := OutputEvent{Action: actionGraph, ProviderID: p.ID.String()}

		if opts.DryRun {
			result.Status = statusSkipped
			result.Detail = "dry-run mode"
			skipCount++
			writeOutput(result)
			continue
		}

		// Per-provider body extracted to providersync (TKT-331g):
		// vertex upsert + optional BELONGS_TO edge. The error text
		// names the failing statement ("insert vertex failed: …" /
		// "insert edge failed: …"), so detail output is unchanged.
		if err := providersync.SyncGraph(ctx, providersync.Deps{
			TenantID: opts.TenantID,
			Graph:    providersync.BunGraph{DB: opts.DB},
		}, opts.TenantID, toSyncProviderInfo(p)); err != nil {
			result.Status = statusError
			result.Detail = err.Error()
			errCount++
			writeOutput(result)
			continue
		}

		result.Status = statusOK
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

// checkAgeExtension reports whether Apache AGE can actually serve the graph
// package on this venue. Two conditions, both necessary:
//
//  1. the `age` extension is installed in this database (pg_extension is
//     database-scoped, so the extension can exist on the cluster and still
//     be absent here);
//  2. the role can read ag_catalog.ag_graph — the graph registry that
//     graph.CreateGraph and graph.DropGraph consult before deciding whether
//     a named graph already exists.
//
// "Installed" is not "usable": a venue can carry the extension while its
// AGE build is incompatible (create_graph fails on the graphid_ops operator
// class) or the role lacks the registry grant. Both shapes make every graph
// call fail at the first statement, so they are part of availability rather
// than something to discover mid-sync.
//
// Moved to providersync by the TKT-331g extraction; this wrapper keeps
// the existing signature (and the errAgeUnavailable identity via the
// alias above).
func checkAgeExtension(ctx context.Context, opts *SyncOptions) error {
	return providersync.CheckAgeExtension(ctx, opts.DB)
}

// toSyncProviderInfo maps the batch CLI's ProviderInfo onto the
// providersync twin (identical fields; the CLI type stays local so
// TKT-271's surface does not move).
func toSyncProviderInfo(p ProviderInfo) providersync.ProviderInfo {
	return providersync.ProviderInfo{
		ID:          p.ID,
		OrgID:       p.OrgID,
		DisplayName: p.DisplayName,
		Status:      p.Status,
	}
}

// syncPersistAdapter adapts the local upsertEmbedding writer onto the
// providersync Persist seam, so the extracted embedding leg persists
// through the exact same UPDATE-then-INSERT statements the CLI has
// always issued (byte-identical behaviour). The []float32 → []int32
// round-trip is exact: Generate always returns int8-quantized values
// in [-128, 127], which float32 represents exactly.
func syncPersistAdapter(opts *SyncOptions) providersync.PersistFunc {
	return func(ctx context.Context, _ string, items []providersync.EmbeddingItem) (int, int, error) {
		stored := 0
		for _, it := range items {
			vec := make([]int32, len(it.Vector))
			for i, v := range it.Vector {
				vec[i] = int32(v)
			}
			err := upsertEmbedding(ctx, opts, it.ProviderID, &EmbeddingResult{
				Embedding:      vec,
				ModelVersion:   it.ModelVersion,
				ModelDimension: len(it.Vector),
			})
			if err != nil {
				return stored, 0, err
			}
			stored++
		}
		return stored, 0, nil
	}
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

	var okCount, skipCount, errCount int
	for _, p := range providers {
		result := OutputEvent{Action: actionAvailability, ProviderID: p.ID.String()}

		blockCount, countErr := countActiveBlocks(ctx, opts, schema, p.ID)
		if countErr != nil {
			result.Status = statusError
			result.Detail = fmt.Sprintf("count blocks failed: %v", countErr)
			errCount++
			writeOutput(result)
			continue
		}

		if blockCount > 0 {
			result.Status = statusSkipped
			result.Detail = fmt.Sprintf("provider already has %d active block(s)", blockCount)
			skipCount++
			writeOutput(result)
			continue
		}

		if opts.DryRun {
			result.Status = statusSkipped
			result.Detail = "dry-run mode (would create 5 default blocks)"
			skipCount++
			writeOutput(result)
			continue
		}

		// Create 5 default blocks (Mon-Fri 09:00-17:00 UTC).
		if err := insertDefaultBlocks(ctx, opts, schema, p.ID); err != nil {
			result.Status = statusError
			result.Detail = fmt.Sprintf("insert blocks failed: %v", err)
			errCount++
			writeOutput(result)
			continue
		}

		result.Status = statusOK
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

// countActiveBlocks returns the number of active availability blocks the
// provider already has. A non-zero count means the provider is configured
// and the sync leaves it alone (the idempotency guarantee).
func countActiveBlocks(ctx context.Context, opts *SyncOptions, schema string, providerID uuid.UUID) (int, error) {
	if opts.DB == nil {
		return 0, errors.New("database connection is nil")
	}
	query := fmt.Sprintf(
		"SELECT COUNT(*) FROM %s WHERE provider_id = ?::uuid AND is_active = TRUE",
		quoteSchemaTable(schema, "availability_blocks"))
	var count int
	if err := opts.DB.NewRaw(query, providerID.String()).Scan(ctx, &count); err != nil {
		return 0, err
	}
	return count, nil
}

// insertDefaultBlocks creates the Mon-Fri 09:00-17:00 UTC default for a
// provider that has no active blocks (day_of_week 0=Monday .. 4=Friday).
func insertDefaultBlocks(ctx context.Context, opts *SyncOptions, schema string, providerID uuid.UUID) error {
	if opts.DB == nil {
		return errors.New("database connection is nil")
	}
	table := quoteSchemaTable(schema, "availability_blocks")
	query := "INSERT INTO " + table +
		" (provider_id, name, day_of_week, start_local, end_local, timezone, buffer_minutes, is_active, created_at, updated_at)" +
		" VALUES (?::uuid, ?, ?, ?, ?, ?, ?, TRUE, now(), now())"

	for day := 0; day <= 4; day++ { // Monday=0 through Friday=4
		if _, err := opts.DB.NewRaw(query,
			providerID.String(), "Default (Mon–Fri 9–5)", day, "09:00:00", "17:00:00", "UTC", 0).Exec(ctx); err != nil {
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
		return nil, errors.New("database connection is nil")
	}

	// providers has exactly these columns — there is no deleted_at and no
	// name/description column, so no soft-delete filter can be applied
	// (SQLSTATE 42703 otherwise). `status` rides along for the
	// providersync active-gate re-read (TKT-331g); it is never emitted
	// in CLI output.
	query := fmt.Sprintf(
		"SELECT id, org_id, display_name, status FROM %s ORDER BY created_at, id",
		quoteSchemaTable(schema, "providers"))

	rows, err := opts.DB.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var providers []ProviderInfo
	for rows.Next() {
		var p ProviderInfo
		var orgID *string
		if err := rows.Scan(&p.ID, &orgID, &p.DisplayName, &p.Status); err != nil {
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
		Action:  actionSummary,
		Total:   total,
		OK:      ok,
		Skipped: skipped,
		Error:   errCount,
	})
}

// quoteIdent quotes a Postgres identifier.
func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// quoteSchemaTable renders a schema-qualified, double-quoted table name.
// schema has already passed models.SchemaName's slug validation; quoting is
// defence in depth, not the primary guard.
func quoteSchemaTable(schema, table string) string {
	return quoteIdent(schema) + "." + quoteIdent(table)
}

// int32SliceToVector converts a []int32 to a pgvector string format "[1,2,3,...]".
func int32SliceToVector(slice []int32) string {
	if len(slice) == 0 {
		return "[]"
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, v := range slice {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%d", v)
	}
	b.WriteByte(']')
	return b.String()
}

// quantizeToInt8 applies the same per-vector symmetric int8 quantization
// the registration-side writer uses (internal/server/
// provider_embeddings_writer.go quantizeEmbedding), so a vector produced by
// either path lives in the same space.
func quantizeToInt8(vec []float64) []int32 {
	q := make([]int32, len(vec))
	var maxAbs float64
	for _, x := range vec {
		if a := math.Abs(x); a > maxAbs {
			maxAbs = a
		}
	}
	if maxAbs == 0 {
		return q
	}
	scale := maxAbs / 127.0
	for i, x := range vec {
		v := x / scale
		if v > 127 {
			v = 127
		}
		if v < -128 {
			v = -128
		}
		q[i] = int32(math.Round(v))
	}
	return q
}

// ---------------------------------------------------------------------------
// Embedding service client
// ---------------------------------------------------------------------------

// HTTPEmbeddingGenerator calls the OpenAI-compatible embedding service at
// POST {addr}/v1/embeddings.
//
// Retained for callers that still speak HTTP; cmd/sync no longer uses it
// (TKT-391): the CLI now calls searchv1.EmbeddingService.EmbedQuery via
// providersync.GRPCEmbeddingGenerator, as the provider.activated consumer
// does. The service returns float vectors stamped with the model_version
// the staleness flag keys on; this client quantizes them to int8 exactly
// as the registration writer does.
type HTTPEmbeddingGenerator struct {
	addr   string
	client *http.Client
}

// NewHTTPEmbeddingGenerator creates a client for the embedding service.
func NewHTTPEmbeddingGenerator(addr string) *HTTPEmbeddingGenerator {
	return &HTTPEmbeddingGenerator{
		addr:   strings.TrimRight(strings.TrimSpace(addr), "/"),
		client: &http.Client{Timeout: defaultEmbeddingTimeout},
	}
}

type embeddingRequest struct {
	Model          string `json:"model,omitempty"`
	Input          string `json:"input"`
	EncodingFormat string `json:"encoding_format"`
}

type embeddingDatum struct {
	Index        int       `json:"index"`
	Embedding    []float64 `json:"embedding"`
	ModelVersion string    `json:"model_version"`
}

type embeddingResponse struct {
	Data  []embeddingDatum `json:"data"`
	Model string           `json:"model"`
}

// Generate produces an int8-quantized embedding for text.
func (g *HTTPEmbeddingGenerator) Generate(ctx context.Context, text string) (*EmbeddingResult, error) {
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("embedding input is blank")
	}

	body, err := json.Marshal(embeddingRequest{Input: text, EncodingFormat: "float"})
	if err != nil {
		return nil, fmt.Errorf("marshal embedding request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.addr+"/v1/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build embedding request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := g.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embedding service %s unreachable: %w", g.addr, err)
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxEmbeddingResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read embedding response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("embedding service returned HTTP %d: %.200s", resp.StatusCode, string(payload))
	}

	var parsed embeddingResponse
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return nil, fmt.Errorf("embedding service response is not valid JSON: %w", err)
	}
	if len(parsed.Data) == 0 {
		return nil, errors.New("embedding service returned no data")
	}

	datum := parsed.Data[0]
	if len(datum.Embedding) != embeddingDimension {
		return nil, fmt.Errorf("embedding service returned %d dimensions, want %d",
			len(datum.Embedding), embeddingDimension)
	}

	modelVersion := datum.ModelVersion
	if strings.TrimSpace(modelVersion) == "" {
		modelVersion = parsed.Model
	}

	return &EmbeddingResult{
		Embedding:      quantizeToInt8(datum.Embedding),
		ModelVersion:   modelVersion,
		ModelDimension: len(datum.Embedding),
	}, nil
}
