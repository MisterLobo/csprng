// Package providersync is the per-provider post-activation sync worker
// (TKT-331g): embedding generate+upsert and graph vertex+edge sync for
// one provider, extracted from the batch CLI in cmd/sync so both the
// batch CLI and the async provider-sync worker share one per-provider
// body. SyncProvider never marks outbox rows processed — the NATS relay
// (nats.go) owns all row marking. All collaborators are seams so the
// package is testable hermetically with fakes and no infra.
package providersync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/csprng/core/internal/graph"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// ErrProviderNotActive is the sentinel SyncProvider returns when the
// provider row is missing or its status is not 'active'. The consumer
// treats it as processed-no-retry.
var ErrProviderNotActive = errors.New("provider not active")

// ErrAgeUnavailable is the sentinel for a venue whose Apache AGE install
// cannot serve the graph package (moved from cmd/sync, which aliases
// it so its existing errors.Is checks keep passing).
var ErrAgeUnavailable = errors.New("age extension not available")

// MaxAttempts is the retry/dead-letter bound: at attempts >= MaxAttempts
// the consumer terms the message (dead-letter, MaxDeliver) and stops.
const MaxAttempts = 3

// ProviderInfo is the minimal provider row the sync needs.
type ProviderInfo struct {
	ID          uuid.UUID
	OrgID       *string
	DisplayName string
	Status      string
}

// EmbeddingGenerator generates an embedding for text. The interface is
// the one formerly in cmd/sync/main.go, moved here by the extraction.
type EmbeddingGenerator interface {
	Generate(ctx context.Context, text string) (*EmbeddingResult, error)
}

// EmbeddingResult is one generated embedding.
type EmbeddingResult struct {
	Embedding      []int32
	ModelVersion   string
	ModelDimension int
}

// EmbeddingItem is the providersync-local ingest datum, mirroring
// server.EmbeddingItem (internal/server/provider_embeddings_writer.go).
type EmbeddingItem struct {
	ProviderID   uuid.UUID
	Vector       []float32
	ModelVersion string
}

// PersistFunc persists embedding items through the TKT-106n seam. It is
// an adapter so this package never imports internal/server (which
// would force a full gRPC server into the worker and its tests).
type PersistFunc func(ctx context.Context, tenantID string, items []EmbeddingItem) (int, int, error)

// ProviderStore re-reads one provider row. A (nil, nil) result means
// the row does not exist.
type ProviderStore interface {
	GetProvider(ctx context.Context, tenantID string, providerID uuid.UUID) (*ProviderInfo, error)
}

// GraphSync inserts the provider vertex and its optional edge.
type GraphSync interface {
	InsertVertex(ctx context.Context, tenantID, label string, properties map[string]interface{}) error
	InsertEdge(ctx context.Context, tenantID, label, fromID, toID, idField string, properties map[string]interface{}) error
}

// AgeChecker reports whether Apache AGE can serve the graph package.
type AgeChecker interface {
	CheckAge(ctx context.Context) error
}

// GraphBatch prepares the per-tenant graph once per poll batch.
type GraphBatch interface {
	PrepareGraph(ctx context.Context, tenantID string) error
}

// Deps carries every collaborator SyncProvider and the consumer need.
// TenantID is the tenant the provider belongs to (the consumer builds
// per-tenant Deps from the message's tenant_id).
type Deps struct {
	TenantID     string
	Providers    ProviderStore
	Generator    EmbeddingGenerator
	Persist      PersistFunc
	Graph        GraphSync
	AgeChecker   AgeChecker
	GraphPrepare GraphBatch
	Outbox       OutboxStore
	BatchSize    int
}

func logLine(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, "providersync: "+format+"\n", args...)
}

// SyncProvider runs the embedding and graph legs for one provider.
// It returns nil on success or skip, ErrProviderNotActive when the
// provider is missing or not 'active', and any other error for the
// consumer to nack for redelivery. It never marks outbox rows — the
// relay (nats.go) owns produced-row marking, the consumer owns acking.
func SyncProvider(ctx context.Context, deps Deps, tenantID string, providerID uuid.UUID) error {
	if deps.Providers == nil {
		return errors.New("provider store is nil")
	}
	p, err := deps.Providers.GetProvider(ctx, tenantID, providerID)
	if err != nil {
		return fmt.Errorf("re-read provider %s: %w", providerID, err)
	}
	if p == nil || p.Status != "active" {
		return ErrProviderNotActive
	}

	// Embedding leg: a nil generator or a generate error skips only
	// this leg; a persist error is a leg error for the consumer.
	if _, err := SyncEmbedding(ctx, deps, tenantID, *p); err != nil {
		return err
	}

	// Graph leg: AGE unavailable skips only this leg.
	if deps.AgeChecker != nil {
		if err := deps.AgeChecker.CheckAge(ctx); err != nil {
			logLine("graph leg for provider %s skipped: AGE unavailable (%v)", providerID, err)
			return nil
		}
	}
	if err := SyncGraph(ctx, deps, tenantID, *p); err != nil {
		return err
	}
	return nil
}

// EmbeddingOutcome reports one provider's embedding leg result so
// callers that render output (cmd/sync) can map it without parsing.
type EmbeddingOutcome struct {
	Skipped        bool
	SkipDetail     string
	ModelVersion   string
	ModelDimension int
}

// SyncEmbedding generates one provider's embedding and persists it
// through the Persist adapter. A nil generator (truly unconfigured) or
// a generic generate error is a skip (nil error); an authentication
// failure (ErrEmbeddingAuth — token mint failed or P answered
// Unauthenticated) is a returned error so the consumer retries instead
// of silently dropping the embedding (TKT-340); a persist error is a
// returned error.
func SyncEmbedding(ctx context.Context, deps Deps, tenantID string, p ProviderInfo) (EmbeddingOutcome, error) {
	if deps.Generator == nil {
		logLine("embedding leg for provider %s skipped: embedding service not configured", p.ID)
		return EmbeddingOutcome{Skipped: true, SkipDetail: "embedding service not configured"}, nil
	}
	result, err := deps.Generator.Generate(ctx, p.DisplayName)
	if err != nil {
		if errors.Is(err, ErrEmbeddingAuth) {
			logLine("embedding leg for provider %s failed (auth): %v", p.ID, err)
			return EmbeddingOutcome{}, err
		}
		logLine("embedding leg for provider %s skipped: %v", p.ID, err)
		return EmbeddingOutcome{Skipped: true, SkipDetail: "embedding service error: " + err.Error()}, nil
	}
	if result == nil {
		return EmbeddingOutcome{}, fmt.Errorf("embedding leg for provider %s: generator returned nil result", p.ID)
	}
	if deps.Persist == nil {
		return EmbeddingOutcome{}, fmt.Errorf("embedding leg for provider %s: persist adapter is nil", p.ID)
	}
	items := []EmbeddingItem{{
		ProviderID:   p.ID,
		Vector:       int32SliceToFloat32(result.Embedding),
		ModelVersion: result.ModelVersion,
	}}
	if _, _, err := deps.Persist(ctx, tenantID, items); err != nil {
		return EmbeddingOutcome{}, fmt.Errorf("embedding persist for provider %s: %w", p.ID, err)
	}
	return EmbeddingOutcome{ModelVersion: result.ModelVersion, ModelDimension: result.ModelDimension}, nil
}

// SyncGraph inserts the provider vertex and, when the provider has an
// org, its BELONGS_TO edge. Errors name the failing statement so the
// batch CLI's per-provider detail strings stay byte-identical.
func SyncGraph(ctx context.Context, deps Deps, tenantID string, p ProviderInfo) error {
	if deps.Graph == nil {
		return fmt.Errorf("graph sync for provider %s: graph adapter is nil", p.ID)
	}
	if err := deps.Graph.InsertVertex(ctx, tenantID, graph.LabelProvider,
		map[string]interface{}{"provider_id": p.ID.String(), "tenant_id": tenantID}); err != nil {
		return fmt.Errorf("insert vertex failed: %w", err)
	}
	if p.OrgID != nil && *p.OrgID != "" {
		if err := deps.Graph.InsertEdge(ctx, tenantID, graph.EdgeBelongsTo,
			p.ID.String(), *p.OrgID, "provider_id",
			map[string]interface{}{"tenant_id": tenantID, "role": "member"}); err != nil {
			return fmt.Errorf("insert edge failed: %w", err)
		}
	}
	return nil
}

func int32SliceToFloat32(in []int32) []float32 {
	out := make([]float32, len(in))
	for i, v := range in {
		out[i] = float32(v)
	}
	return out
}

// ---------------------------------------------------------------------------
// Production Bun adapters (used by cmd/sync and the Core-service consumer)
// ---------------------------------------------------------------------------

// BunProviderStore re-reads providers over a tenant-scoped *bun.DB,
// selecting id, org_id, display_name, status from the tenant schema's
// providers table.
type BunProviderStore struct{ DB *bun.DB }

func (s BunProviderStore) GetProvider(ctx context.Context, tenantID string, providerID uuid.UUID) (*ProviderInfo, error) {
	if s.DB == nil {
		return nil, errors.New("database connection is nil")
	}
	schema, err := models.SchemaName(tenantID)
	if err != nil {
		return nil, err
	}
	query := fmt.Sprintf(
		"SELECT id, org_id, display_name, status FROM %s WHERE id = ?::uuid",
		quoteSchemaTable(schema, "providers"))
	var p ProviderInfo
	var orgID *string
	if err := s.DB.QueryRowContext(ctx, query, providerID.String()).Scan(&p.ID, &orgID, &p.DisplayName, &p.Status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	p.OrgID = orgID
	return &p, nil
}

// BunGraph adapts the graph package's functions to GraphSync.
type BunGraph struct{ DB *bun.DB }

func (g BunGraph) InsertVertex(ctx context.Context, tenantID, label string, properties map[string]interface{}) error {
	return graph.InsertVertex(ctx, g.DB, tenantID, label, properties)
}

func (g BunGraph) InsertEdge(ctx context.Context, tenantID, label, fromID, toID, idField string, properties map[string]interface{}) error {
	return graph.InsertEdge(ctx, g.DB, tenantID, label, fromID, toID, idField, properties)
}

// BunAgeChecker adapts CheckAgeExtension to AgeChecker.
type BunAgeChecker struct{ DB *bun.DB }

func (a BunAgeChecker) CheckAge(ctx context.Context) error {
	return CheckAgeExtension(ctx, a.DB)
}

// BunGraphPrepare adapts graph.CreateGraph + graph.EnsureSchema to
// GraphBatch (once per poll batch, never per provider).
type BunGraphPrepare struct{ DB *bun.DB }

func (g BunGraphPrepare) PrepareGraph(ctx context.Context, tenantID string) error {
	if err := graph.CreateGraph(ctx, g.DB, tenantID); err != nil {
		return fmt.Errorf("failed to create graph: %w", err)
	}
	if err := graph.EnsureSchema(ctx, g.DB, tenantID); err != nil {
		return fmt.Errorf("failed to ensure graph schema: %w", err)
	}
	return nil
}

// CheckAgeExtension reports whether Apache AGE can actually serve the
// graph package on this venue (moved from cmd/sync/main.go): the age
// extension installed in this database, and the role able to read
// ag_catalog.ag_graph.
func CheckAgeExtension(ctx context.Context, db *bun.DB) error {
	if db == nil {
		return errors.New("database connection is nil")
	}
	var installed bool
	if err := db.QueryRowContext(ctx,
		"SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'age')").Scan(&installed); err != nil {
		return fmt.Errorf("probe age extension: %w", err)
	}
	if !installed {
		return fmt.Errorf("%w: extension is not installed in this database", ErrAgeUnavailable)
	}
	var canReadRegistry bool
	if err := db.QueryRowContext(ctx,
		"SELECT has_table_privilege(current_user, 'ag_catalog.ag_graph', 'SELECT')").Scan(&canReadRegistry); err != nil {
		return fmt.Errorf("probe age registry privilege: %w", err)
	}
	if !canReadRegistry {
		return fmt.Errorf("%w: role cannot read ag_catalog.ag_graph", ErrAgeUnavailable)
	}
	return nil
}

func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

func quoteSchemaTable(schema, table string) string {
	return quoteIdent(schema) + "." + quoteIdent(table)
}
