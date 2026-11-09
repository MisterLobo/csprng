// Package main is the entry point for the csprng/core provider-sync
// worker (TKT-331g): the async post-activation embedding + graph sync
// that drains tenant.provider_activation_outbox.
//
// The worker polls the outbox across every active tenant (multi-tenant
// discovery, modelled on cmd/audit-relay), runs providersync.PollOnce
// per tenant, and marks rows processed / dead-letters failures. A
// failure never reaches provider registration — this binary has no
// registration caller.
package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/providersync"
	"github.com/csprng/core/internal/server"
	"github.com/spf13/cobra"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	// Registers the "pgx" database/sql driver.
	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	// embeddingDimension is the only vector width the ingest seam
	// accepts (ADR-019 D1, bge-base-en-v1.5 at 768 dims).
	embeddingDimension = 768

	defaultEmbeddingTimeout   = 30 * time.Second
	maxEmbeddingResponseBytes = 1 << 20
	defaultPollInterval       = 5 * time.Second
	tenantDiscoveryQuery      = "SELECT slug FROM public.tenants WHERE status = 'active' AND deleted_at IS NULL ORDER BY created_at, slug"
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
		Use:   "provider-sync",
		Short: "Async post-activation provider embedding+graph sync worker",
		Long: `Drain tenant.provider_activation_outbox across active tenants and run
the per-provider embedding + graph sync for each activated provider
(TKT-331g). Failures are retried to a dead-letter at 3 attempts and
never reach provider registration.`,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE:          runWorker,
	}
	cmd.Flags().Int("batch", 100, "Max outbox rows per tenant per poll cycle")
	interval := defaultPollInterval
	if v := strings.TrimSpace(config.GetEnv("PROVIDER_SYNC_POLL_INTERVAL", "")); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			interval = d
		}
	}
	cmd.Flags().Duration("interval", interval, "Poll interval (env PROVIDER_SYNC_POLL_INTERVAL)")
	return cmd
}

// discoverTenantSlugs returns every active tenant slug, oldest first.
func discoverTenantSlugs(ctx context.Context, db *bun.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, tenantDiscoveryQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var slugs []string
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return nil, err
		}
		slugs = append(slugs, slug)
	}
	return slugs, rows.Err()
}

func runWorker(cmd *cobra.Command, args []string) error {
	batch, _ := cmd.Flags().GetInt("batch")
	interval, _ := cmd.Flags().GetDuration("interval")

	cfg := config.LoadConfig()
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	publicDB, err := connectDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect public db: %w", err)
	}
	defer publicDB.Close()

	// TenantDBOpener: slug is the tenant id (models.SchemaName).
	opener := func(tenantID string) (*bun.DB, error) {
		return models.NewTenantDB(cfg.DatabaseURL, tenantID)
	}

	// Persist adapter onto the TKT-106n seam (PersistEmbeddings).
	// providersync never imports internal/server, so the adapter lives
	// here in the binary.
	retrieval := &server.SemanticRetrievalGRPCServer{TenantDBOpener: opener}
	persist := func(ctx context.Context, tenantID string, items []providersync.EmbeddingItem) (int, int, error) {
		serverItems := make([]server.EmbeddingItem, 0, len(items))
		for _, it := range items {
			serverItems = append(serverItems, server.EmbeddingItem{
				ProviderID:   it.ProviderID,
				Vector:       it.Vector,
				ModelVersion: it.ModelVersion,
			})
		}
		return retrieval.PersistEmbeddings(ctx, tenantID, serverItems)
	}

	var generator providersync.EmbeddingGenerator
	if addr := strings.TrimSpace(config.GetEnv("CSPRNG_EMBEDDING_SERVICE_ADDR", "")); addr != "" {
		generator = NewHTTPEmbeddingGenerator(addr)
	} else {
		fmt.Fprintln(os.Stderr, "provider-sync: WARNING: CSPRNG_EMBEDDING_SERVICE_ADDR not set — embedding leg will skip")
	}

	fmt.Printf("provider-sync: starting (batch=%d interval=%s)\n", batch, interval)
	for {
		slugs, err := discoverTenantSlugs(ctx, publicDB)
		if err != nil {
			fmt.Fprintf(os.Stderr, "provider-sync: tenant discovery failed: %v\n", err)
		} else {
			for _, slug := range slugs {
				if err := pollTenant(ctx, cfg.DatabaseURL, slug, batch, generator, persist); err != nil {
					fmt.Fprintf(os.Stderr, "provider-sync: tenant %s: %v\n", slug, err)
				}
			}
		}
		select {
		case <-ctx.Done():
			fmt.Println("provider-sync: shutting down")
			return nil
		case <-time.After(interval):
		}
	}
}

func pollTenant(ctx context.Context, databaseURL, slug string, batch int, generator providersync.EmbeddingGenerator, persist providersync.PersistFunc) error {
	tdb, err := models.NewTenantDB(databaseURL, slug)
	if err != nil {
		return err
	}
	defer tdb.Close()

	deps := providersync.Deps{
		TenantID:     slug,
		Providers:    providersync.BunProviderStore{DB: tdb},
		Generator:    generator,
		Persist:      persist,
		Graph:        providersync.BunGraph{DB: tdb},
		AgeChecker:   providersync.BunAgeChecker{DB: tdb},
		GraphPrepare: providersync.BunGraphPrepare{DB: tdb},
		Outbox:       providersync.BunOutboxStore{DB: tdb},
		BatchSize:    batch,
	}
	n, err := providersync.PollOnce(ctx, deps)
	if err != nil {
		return err
	}
	if n > 0 {
		fmt.Printf("provider-sync: tenant %s: handled %d row(s)\n", slug, n)
	}
	return nil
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

// ---------------------------------------------------------------------------
// Embedding service client (binary-local transport, mirroring cmd/sync's
// HTTPEmbeddingGenerator contract: POST {addr}/v1/embeddings, int8
// quantization in the same space). The per-provider generate+upsert
// body lives in providersync; the transport stays in the binary so
// cmd/sync (TKT-271's CLI surface) is untouched.
// ---------------------------------------------------------------------------

type HTTPEmbeddingGenerator struct {
	addr   string
	client *http.Client
}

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

var _ providersync.EmbeddingGenerator = (*HTTPEmbeddingGenerator)(nil)

func (g *HTTPEmbeddingGenerator) Generate(ctx context.Context, text string) (*providersync.EmbeddingResult, error) {
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("embedding input is blank")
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
		return nil, fmt.Errorf("embedding service returned no data")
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

	return &providersync.EmbeddingResult{
		Embedding:      quantizeToInt8(datum.Embedding),
		ModelVersion:   modelVersion,
		ModelDimension: len(datum.Embedding),
	}, nil
}

// quantizeToInt8 applies the same per-vector symmetric int8
// quantization as the registration-side writer, so a vector produced
// by either path lives in the same space.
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
