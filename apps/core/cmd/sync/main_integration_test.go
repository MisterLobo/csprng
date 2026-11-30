package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/graph"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Integration tests run against the sanctioned scratch venue (pgtest, port
// 15432). They SKIP — never fail — when the venue is unreachable, so the
// unit tests stay green without it:
//
//	CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable \
//	  go test ./cmd/sync/... -v -run Integration
//
// Each test owns a private tenant schema (tenant_<derived-slug>) and drops
// it on cleanup, so parallel lanes cannot collide and a rerun starts clean.

// integrationVenueDefault is the sanctioned scratch venue with its
// credential REDACTED, mirroring graph/isolation_test.go's
// sanctionedVenueDSN. It names host and database for the operator; the
// password must come from CSPRNG_RLS_TEST_DATABASE_URL. An unredacted
// default would commit a credential, and with the redaction in place an
// unset env var fails to authenticate and the suite skips (never fails).
const integrationVenueDefault = "postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable"

// integrationVenue opens the sanctioned venue, skipping when it is
// unreachable. Port 5432 is refused outright: it is the durable cluster,
// where an integration assertion proves nothing about the scratch path.
func integrationVenue(t *testing.T) *bun.DB {
	t.Helper()

	dsn := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if dsn == "" {
		dsn = integrationVenueDefault
	}
	if !strings.Contains(dsn, ":15432") {
		t.Skipf("refusing non-15432 venue %q: the scratch venue lives on port 15432", dsn)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	db, err := connectDB(ctx, dsn)
	if err != nil {
		t.Skipf("pgtest venue unreachable (%v) — probe port 15432 before concluding the venue is down", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// integrationTenantID derives a slug-shaped tenant id from the test name.
func integrationTenantID(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	for _, r := range strings.ToLower(t.Name()) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	id := strings.Trim(b.String(), "-")
	if len(id) > 48 {
		id = strings.Trim(id[:48], "-")
	}
	if err := models.ValidateTenantID(id); err != nil {
		t.Fatalf("derived tenant id %q is not slug-shaped: %v", id, err)
	}
	return id
}

// integrationFixture is a private tenant schema with two seeded providers.
type integrationFixture struct {
	DB       *bun.DB
	TenantID string
	Schema   string
	WithOrg  uuid.UUID
	NoOrg    uuid.UUID
}

func setupIntegrationTenant(t *testing.T) *integrationFixture {
	t.Helper()
	db := integrationVenue(t)
	ctx := context.Background()

	tenantID := integrationTenantID(t)
	schema, err := models.SchemaName(tenantID)
	if err != nil {
		t.Fatalf("schema name: %v", err)
	}

	// Clean slate: a previous interrupted run may have left the schema.
	if _, err := db.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+quoteIdent(schema)+" CASCADE"); err != nil {
		t.Fatalf("drop stale schema: %v", err)
	}
	if err := models.EnsureTenantSchema(ctx, db, tenantID); err != nil {
		t.Fatalf("materialise tenant schema %q (needs pgvector on the venue): %v", schema, err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		dropGraphBestEffort(cleanupCtx, db, tenantID)
		if _, err := db.ExecContext(cleanupCtx, "DROP SCHEMA IF EXISTS "+quoteIdent(schema)+" CASCADE"); err != nil {
			t.Logf("cleanup: drop schema %q: %v", schema, err)
		}
	})

	// Reassert the column set the sync depends on, so a schema drift here
	// fails loudly instead of surfacing as SQLSTATE 42703 inside a sync.
	assertProviderColumns(ctx, t, db, schema)

	f := &integrationFixture{DB: db, TenantID: tenantID, Schema: schema}
	f.NoOrg = seedProvider(ctx, t, db, schema, "sync-noorg", "Sync Integration No Org", nil)
	// TKT-317's providers.org_id FK (providers_org_id_fk) requires the
	// referenced orgs row to exist before the provider row; seed it
	// first or the with-org provider insert fails with SQLSTATE 23503.
	if _, err := db.ExecContext(ctx,
		"INSERT INTO "+quoteSchemaTable(schema, "orgs")+" (id) VALUES (?) ON CONFLICT (id) DO NOTHING",
		"org-sync-1"); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	f.WithOrg = seedProvider(ctx, t, db, schema, "sync-withorg", "Sync Integration With Org", ptr("org-sync-1"))
	return f
}

func ptr[T any](v T) *T { return &v }

// assertProviderColumns proves the fetchProviders column list exists and
// that no deleted_at column does — the exact defect TKT-271 fixes.
func assertProviderColumns(ctx context.Context, t *testing.T, db *bun.DB, schema string) {
	t.Helper()
	rows, err := db.QueryContext(ctx,
		"SELECT column_name FROM information_schema.columns WHERE table_schema = ? AND table_name = 'providers'", schema)
	if err != nil {
		t.Fatalf("read providers columns: %v", err)
	}
	defer rows.Close()

	have := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan column name: %v", err)
		}
		have[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate columns: %v", err)
	}

	for _, col := range []string{"id", "org_id", "display_name", "created_at"} {
		if !have[col] {
			t.Errorf("providers is missing the column %q the sync selects", col)
		}
	}
	if have["deleted_at"] {
		t.Errorf("providers grew a deleted_at column — revisit the fetchProviders filter removal")
	}
}

func seedProvider(ctx context.Context, t *testing.T, db *bun.DB, schema, slug, displayName string, orgID *string) uuid.UUID {
	t.Helper()
	query := "INSERT INTO " + quoteSchemaTable(schema, "providers") +
		" (slug, org_id, display_name, status, kyc_status) VALUES (?, ?, ?, 'active', 'verified') RETURNING id"
	var id uuid.UUID
	if err := db.NewRaw(query, slug, orgID, displayName).Scan(ctx, &id); err != nil {
		t.Fatalf("seed provider %q: %v", slug, err)
	}
	return id
}

// dropGraphBestEffort removes the per-tenant named graph when AGE is
// usable. Every failure is swallowed: the graph is best-effort state and
// the venue may not have a functional AGE install at all.
func dropGraphBestEffort(ctx context.Context, db *bun.DB, tenantID string) {
	var installed bool
	if err := db.QueryRowContext(ctx,
		"SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'age')").Scan(&installed); err != nil || !installed {
		return
	}
	var canRead bool
	if err := db.QueryRowContext(ctx,
		"SELECT has_table_privilege(current_user, 'ag_catalog.ag_graph', 'SELECT')").Scan(&canRead); err != nil || !canRead {
		return
	}
	_, _ = db.ExecContext(ctx, "SELECT ag_catalog.drop_graph(?, true)", graph.GraphName(tenantID))
}

func countRows(ctx context.Context, t *testing.T, db *bun.DB, table, schema, where string) int {
	t.Helper()
	query := "SELECT COUNT(*) FROM " + quoteSchemaTable(schema, table)
	if where != "" {
		query += " WHERE " + where
	}
	var n int
	if err := db.NewRaw(query).Scan(ctx, &n); err != nil {
		t.Fatalf("count %s.%s: %v", schema, table, err)
	}
	return n
}

// ---------------------------------------------------------------------------
// Availability (AC4, AC5)
// ---------------------------------------------------------------------------

func TestIntegration_AvailabilityCreatesDefaultsThenIsIdempotent(t *testing.T) {
	f := setupIntegrationTenant(t)
	ctx := context.Background()
	buf := captureOutput(t)

	opts := &SyncOptions{TenantID: f.TenantID, Output: outputJSONLines, DB: f.DB}
	if err := syncAvailability(ctx, opts); err != nil {
		t.Fatalf("first syncAvailability: %v", err)
	}

	s := summaryOf(t, buf)
	if s["total"].(float64) != 2 || s["ok"].(float64) != 2 || s["error"].(float64) != 0 {
		t.Fatalf("unexpected first-run summary: %v", s)
	}
	for _, e := range parseEvents(t, buf)[:2] {
		if e["status"] != statusOK {
			t.Errorf("expected ok, got %v", e)
		}
	}

	// AC4: 5 default blocks per provider.
	if n := countRows(ctx, t, f.DB, "availability_blocks", f.Schema, ""); n != 10 {
		t.Fatalf("expected 10 default blocks (5 per provider), got %d", n)
	}
	for _, providerID := range []uuid.UUID{f.NoOrg, f.WithOrg} {
		var days []int
		rows, err := f.DB.QueryContext(ctx,
			"SELECT day_of_week FROM "+quoteSchemaTable(f.Schema, "availability_blocks")+
				" WHERE provider_id = ?::uuid ORDER BY day_of_week", providerID.String())
		if err != nil {
			t.Fatalf("read block days: %v", err)
		}
		for rows.Next() {
			var d int
			if err := rows.Scan(&d); err != nil {
				t.Fatalf("scan day: %v", err)
			}
			days = append(days, d)
		}
		rows.Close()
		if fmt.Sprint(days) != "[0 1 2 3 4]" {
			t.Errorf("provider %s: expected Mon-Fri (0..4), got %v", providerID, days)
		}
	}

	// AC5: a re-run creates nothing.
	buf.Reset()
	if err := syncAvailability(ctx, opts); err != nil {
		t.Fatalf("second syncAvailability: %v", err)
	}
	if s := summaryOf(t, buf); s["skipped"].(float64) != 2 || s["ok"].(float64) != 0 {
		t.Errorf("unexpected second-run summary: %v", s)
	}
	if n := countRows(ctx, t, f.DB, "availability_blocks", f.Schema, ""); n != 10 {
		t.Errorf("re-run must not create blocks; count is now %d", n)
	}
}

func TestIntegration_AvailabilityDryRunWritesNothing(t *testing.T) {
	f := setupIntegrationTenant(t)
	ctx := context.Background()
	buf := captureOutput(t)

	opts := &SyncOptions{TenantID: f.TenantID, DryRun: true, Output: outputJSONLines, DB: f.DB}
	if err := syncAvailability(ctx, opts); err != nil {
		t.Fatalf("dry-run syncAvailability: %v", err)
	}
	for _, e := range parseEvents(t, buf)[:2] {
		if e["status"] != statusSkipped {
			t.Errorf("expected skipped in dry-run, got %v", e)
		}
	}
	if n := countRows(ctx, t, f.DB, "availability_blocks", f.Schema, ""); n != 0 {
		t.Errorf("dry-run must write no blocks, found %d", n)
	}
}

// ---------------------------------------------------------------------------
// Graph (AC2, AC3, AC6, AC7) — behaviour follows AGE availability
// ---------------------------------------------------------------------------

func TestIntegration_GraphMatchesVenueAgeAvailability(t *testing.T) {
	f := setupIntegrationTenant(t)
	ctx := context.Background()
	buf := captureOutput(t)

	opts := &SyncOptions{TenantID: f.TenantID, Output: outputJSONLines, DB: f.DB}
	ageErr := checkAgeExtension(ctx, opts)

	if err := syncGraph(ctx, opts); err != nil {
		t.Fatalf("syncGraph: %v", err)
	}
	events := parseEvents(t, buf)
	if len(events) != 3 {
		t.Fatalf("expected 2 provider lines + summary, got %d: %v", len(events), events)
	}
	for _, e := range events[:2] {
		if ageErr == nil {
			if e["status"] != statusOK {
				t.Errorf("AGE is usable, so the graph sync must report ok: %v", e)
			}
		} else {
			if e["status"] != statusSkipped || !strings.Contains(e["detail"].(string), "AGE not available") {
				t.Errorf("AGE is unusable (%v), so the provider must be skipped: %v", ageErr, e)
			}
		}
	}

	// AC3 (idempotency): the second run must not add vertices when AGE works.
	if ageErr == nil {
		buf.Reset()
		if err := syncGraph(ctx, opts); err != nil {
			t.Fatalf("second syncGraph: %v", err)
		}
		for _, e := range parseEvents(t, buf)[:2] {
			if e["status"] != statusOK {
				t.Errorf("a re-run must stay ok (MERGE is idempotent): %v", e)
			}
		}
	}
}

func TestIntegration_GraphDryRunWritesNothing(t *testing.T) {
	f := setupIntegrationTenant(t)
	ctx := context.Background()
	buf := captureOutput(t)

	opts := &SyncOptions{TenantID: f.TenantID, DryRun: true, Output: outputJSONLines, DB: f.DB}
	if err := syncGraph(ctx, opts); err != nil {
		t.Fatalf("dry-run syncGraph: %v", err)
	}
	for _, e := range parseEvents(t, buf)[:2] {
		if e["status"] != statusSkipped {
			t.Errorf("expected skipped, got %v", e)
		}
	}
}

// ---------------------------------------------------------------------------
// Embeddings (AC8) — real upsert against the venue, via a stub service
// ---------------------------------------------------------------------------

// stubEmbeddingService stands in for the OpenAI-compatible embedding
// service (apps/ai/src/embedding_service.py) so the sync's HTTP client and
// its provider_embeddings write are exercised end to end.
func stubEmbeddingService(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			http.NotFound(w, r)
			return
		}
		vector := make([]float64, embeddingDimension)
		for i := range vector {
			vector[i] = float64(i%13) / 13.0
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"object": "list",
			"model":  "BAAI/bge-base-en-v1.5",
			"data": []map[string]interface{}{
				{"object": "embedding", "index": 0, "embedding": vector, "model_version": "bge-base-en-v1.5@deadbeef"},
			},
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestIntegration_EmbeddingsUpsertIsIdempotent(t *testing.T) {
	f := setupIntegrationTenant(t)
	ctx := context.Background()
	buf := captureOutput(t)

	srv := stubEmbeddingService(t)
	opts := &SyncOptions{
		TenantID:           f.TenantID,
		Output:             outputJSONLines,
		DB:                 f.DB,
		EmbeddingGenerator: NewHTTPEmbeddingGenerator(srv.URL),
	}

	if err := syncEmbeddings(ctx, opts); err != nil {
		t.Fatalf("first syncEmbeddings: %v", err)
	}
	if s := summaryOf(t, buf); s["ok"].(float64) != 2 || s["error"].(float64) != 0 {
		t.Fatalf("unexpected first-run summary: %v", s)
	}
	if n := countRows(ctx, t, f.DB, "provider_embeddings", f.Schema, ""); n != 2 {
		t.Fatalf("expected 2 embedding rows, got %d", n)
	}

	var modelVersion string
	var dimension int
	if err := f.DB.NewRaw(
		"SELECT model_version, model_dimension FROM "+quoteSchemaTable(f.Schema, "provider_embeddings")+
			" WHERE provider_id = ?::uuid", f.NoOrg.String()).Scan(ctx, &modelVersion, &dimension); err != nil {
		t.Fatalf("read stored embedding: %v", err)
	}
	if modelVersion != "bge-base-en-v1.5@deadbeef" {
		t.Errorf("expected the service's model_version stamp, got %q", modelVersion)
	}
	if dimension != embeddingDimension {
		t.Errorf("expected dimension %d, got %d", embeddingDimension, dimension)
	}

	// Re-run: UPDATE in place, never a duplicate row.
	buf.Reset()
	if err := syncEmbeddings(ctx, opts); err != nil {
		t.Fatalf("second syncEmbeddings: %v", err)
	}
	if s := summaryOf(t, buf); s["ok"].(float64) != 2 {
		t.Errorf("unexpected second-run summary: %v", s)
	}
	if n := countRows(ctx, t, f.DB, "provider_embeddings", f.Schema, ""); n != 2 {
		t.Errorf("re-run must update in place; row count is now %d", n)
	}
}

func TestIntegration_EmbeddingsWithoutServiceSkipsEveryProvider(t *testing.T) {
	f := setupIntegrationTenant(t)
	buf := captureOutput(t)

	// AC8: no CSPRNG_EMBEDDING_SERVICE_ADDR => no generator => skipped each.
	opts := &SyncOptions{TenantID: f.TenantID, Output: outputJSONLines, DB: f.DB}
	if err := syncEmbeddings(context.Background(), opts); err != nil {
		t.Fatalf("syncEmbeddings without a service must not fail: %v", err)
	}
	for _, e := range parseEvents(t, buf)[:2] {
		if e["status"] != statusSkipped {
			t.Errorf("expected skipped, got %v", e)
		}
	}
	if n := countRows(context.Background(), t, f.DB, "provider_embeddings", f.Schema, ""); n != 0 {
		t.Errorf("no embeddings should be written without a service, found %d", n)
	}
}

// ---------------------------------------------------------------------------
// sync all (AC6)
// ---------------------------------------------------------------------------

func TestIntegration_SyncAllRunsEveryStore(t *testing.T) {
	f := setupIntegrationTenant(t)
	buf := captureOutput(t)

	opts := &SyncOptions{TenantID: f.TenantID, Output: outputJSONLines, DB: f.DB}
	if err := syncAll(context.Background(), opts); err != nil {
		t.Fatalf("syncAll: %v", err)
	}

	actions := map[string]int{}
	summaries := 0
	for _, e := range parseEvents(t, buf) {
		if e["action"] == actionSummary {
			summaries++
			continue
		}
		actions[e["action"].(string)]++
	}
	for _, want := range []string{actionEmbeddings, actionGraph, actionAvailability} {
		if actions[want] != 2 {
			t.Errorf("expected 2 %s lines, got %d", want, actions[want])
		}
	}
	if summaries != 3 {
		t.Errorf("expected one summary per store, got %d", summaries)
	}
}

// ---------------------------------------------------------------------------
// End-to-end: the real CLI path (runSync) against the venue
// ---------------------------------------------------------------------------

func TestIntegration_RunSyncEndToEnd(t *testing.T) {
	f := setupIntegrationTenant(t)
	buf := captureOutput(t)

	t.Setenv("DATABASE_URL", integrationDSN(t))
	t.Setenv("CSPRNG_EMBEDDING_SERVICE_ADDR", "")

	if err := runSync(context.Background(), actionAvailability, f.TenantID, false, outputJSONLines); err != nil {
		t.Fatalf("runSync availability: %v", err)
	}
	s := summaryOf(t, buf)
	if s["total"].(float64) != 2 || s["ok"].(float64) != 2 {
		t.Errorf("unexpected summary through runSync: %v", s)
	}
}

func integrationDSN(t *testing.T) string {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if dsn == "" {
		return integrationVenueDefault
	}
	return dsn
}

// Guard: the fixture's JSON output must be line-delimited objects, not one
// blob — the operator contract the ticket fixes.
func TestIntegration_OutputIsJSONLines(t *testing.T) {
	f := setupIntegrationTenant(t)
	buf := captureOutput(t)

	opts := &SyncOptions{TenantID: f.TenantID, Output: outputJSONLines, DB: f.DB}
	if err := syncAvailability(context.Background(), opts); err != nil {
		t.Fatalf("syncAvailability: %v", err)
	}
	if bytes.Count(buf.Bytes(), []byte("\n")) != 3 {
		t.Errorf("expected 3 newline-terminated lines, got %q", buf.String())
	}
}
