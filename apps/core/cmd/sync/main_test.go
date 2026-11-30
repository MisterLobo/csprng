package main

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// ---------------------------------------------------------------------------
// Hermetic fake driver
//
// The sync package's unit tests must run without a live Postgres (the
// integration tests in main_integration_test.go cover the venue). This
// driver answers the handful of statement shapes the sync functions issue
// and records every statement, so both SQL shape and control flow are
// assertable in-process. It mirrors the in-repo fake-driver precedent
// (internal/db/fakedriver_test.go, internal/authz/bun_repo_test.go) but
// returns canned rows rather than only recording.
// ---------------------------------------------------------------------------

type fakeProviderRow struct {
	ID          string
	OrgID       string // empty = NULL
	DisplayName string
	Status      string // empty = "active" (the shape fetchProviders now scans)
}

type fakeSyncState struct {
	mu sync.Mutex

	queries []string
	execs   []string

	providers     []fakeProviderRow
	ageInstalled  bool
	ageUsable     bool
	graphExists   bool
	blockCounts   map[string]int
	updateAffects map[string]int64

	// execErrOn makes any Exec whose statement contains this substring fail.
	execErrOn string
	// queryErrOn makes any Query whose statement contains this substring fail.
	queryErrOn string
}

func newFakeSyncState() *fakeSyncState {
	return &fakeSyncState{
		blockCounts:   map[string]int{},
		updateAffects: map[string]int64{},
	}
}

func (s *fakeSyncState) recordQuery(q string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queries = append(s.queries, q)
}

func (s *fakeSyncState) recordExec(q string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.execs = append(s.execs, q)
}

func (s *fakeSyncState) snapshotQueries() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.queries))
	copy(out, s.queries)
	return out
}

func (s *fakeSyncState) snapshotExecs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.execs))
	copy(out, s.execs)
	return out
}

// newFakeSyncDB returns a *bun.DB backed by the fake driver.
func newFakeSyncDB(t *testing.T, st *fakeSyncState) *bun.DB {
	t.Helper()
	db := bun.NewDB(sql.OpenDB(&fakeSyncConnector{state: st}), pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	return db
}

type fakeSyncConnector struct{ state *fakeSyncState }

func (c *fakeSyncConnector) Connect(context.Context) (driver.Conn, error) {
	return &fakeSyncConn{state: c.state}, nil
}
func (c *fakeSyncConnector) Driver() driver.Driver { return fakeSyncDriver{} }

type fakeSyncDriver struct{}

func (fakeSyncDriver) Open(string) (driver.Conn, error) {
	return &fakeSyncConn{state: newFakeSyncState()}, nil
}

type fakeSyncConn struct{ state *fakeSyncState }

func (c *fakeSyncConn) Prepare(query string) (driver.Stmt, error) {
	return nil, errors.New("fakeSyncConn: Prepare is not supported; use Exec/Query")
}
func (c *fakeSyncConn) Close() error              { return nil }
func (c *fakeSyncConn) Begin() (driver.Tx, error) { return fakeSyncTx{}, nil }

func (c *fakeSyncConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	c.state.recordExec(query)
	lower := strings.ToLower(query)
	if c.state.execErrOn != "" && strings.Contains(lower, strings.ToLower(c.state.execErrOn)) {
		return nil, fmt.Errorf("fake exec failure on %q", c.state.execErrOn)
	}
	switch {
	case strings.Contains(lower, "update") && strings.Contains(lower, "provider_embeddings"):
		return fakeSyncResult{rowsAffected: c.state.updateAffects[extractUUID(query)]}, nil
	default:
		return fakeSyncResult{rowsAffected: 1}, nil
	}
}

func (c *fakeSyncConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	c.state.recordQuery(query)
	lower := strings.ToLower(query)
	if c.state.queryErrOn != "" && strings.Contains(lower, strings.ToLower(c.state.queryErrOn)) {
		return nil, fmt.Errorf("fake query failure on %q", c.state.queryErrOn)
	}
	switch {
	case strings.Contains(lower, "pg_extension"):
		return &fakeSyncRows{cols: []string{"exists"}, rows: [][]driver.Value{{c.state.ageInstalled}}}, nil
	case strings.Contains(lower, "has_table_privilege"):
		return &fakeSyncRows{cols: []string{"priv"}, rows: [][]driver.Value{{c.state.ageUsable}}}, nil
	case strings.Contains(lower, "ag_catalog.ag_graph"):
		return &fakeSyncRows{cols: []string{"exists"}, rows: [][]driver.Value{{c.state.graphExists}}}, nil
	case strings.Contains(lower, "display_name"):
		return &fakeSyncRows{cols: []string{"id", "org_id", "display_name", "status"}, rows: providerValues(c.state.providers)}, nil
	case strings.Contains(lower, "count(*)") && strings.Contains(lower, "availability_blocks"):
		return &fakeSyncRows{cols: []string{"count"}, rows: [][]driver.Value{{int64(c.state.blockCounts[extractUUID(query)])}}}, nil
	default:
		return &fakeSyncRows{}, nil
	}
}

func providerValues(rows []fakeProviderRow) [][]driver.Value {
	out := make([][]driver.Value, 0, len(rows))
	for _, r := range rows {
		var org driver.Value
		if r.OrgID != "" {
			org = r.OrgID
		}
		status := r.Status
		if status == "" {
			status = "active"
		}
		out = append(out, []driver.Value{r.ID, org, r.DisplayName, status})
	}
	return out
}

var uuidPattern = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

func extractUUID(query string) string { return uuidPattern.FindString(query) }

type fakeSyncResult struct{ rowsAffected int64 }

func (r fakeSyncResult) LastInsertId() (int64, error) { return 0, nil }
func (r fakeSyncResult) RowsAffected() (int64, error) { return r.rowsAffected, nil }

type fakeSyncRows struct {
	cols []string
	rows [][]driver.Value
	i    int
}

func (r *fakeSyncRows) Columns() []string { return r.cols }
func (r *fakeSyncRows) Close() error      { return nil }
func (r *fakeSyncRows) Next(dest []driver.Value) error {
	if r.i >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.i])
	r.i++
	return nil
}

type fakeSyncTx struct{}

func (fakeSyncTx) Commit() error   { return nil }
func (fakeSyncTx) Rollback() error { return nil }

// ---------------------------------------------------------------------------
// Test fixtures
// ---------------------------------------------------------------------------

// captureOutput redirects the JSON-lines writer into a buffer for the
// duration of the test.
func captureOutput(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	t.Cleanup(func() { outputWriter = old })
	return &buf
}

// parseEvents decodes JSON-lines output into a slice of generic maps.
func parseEvents(t *testing.T, buf *bytes.Buffer) []map[string]interface{} {
	t.Helper()
	trimmed := strings.TrimSpace(buf.String())
	if trimmed == "" {
		return nil
	}
	lines := strings.Split(trimmed, "\n")
	out := make([]map[string]interface{}, 0, len(lines))
	for i, line := range lines {
		var event map[string]interface{}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("line %d is not valid JSON: %v (%s)", i, err, line)
		}
		out = append(out, event)
	}
	return out
}

// summaryOf returns the trailing summary event of a run.
func summaryOf(t *testing.T, buf *bytes.Buffer) map[string]interface{} {
	t.Helper()
	events := parseEvents(t, buf)
	if len(events) == 0 {
		t.Fatal("no output produced")
	}
	last := events[len(events)-1]
	if last["action"] != actionSummary {
		t.Fatalf("last event is not a summary: %v", last)
	}
	return last
}

func mustUUID(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	if err != nil {
		t.Fatalf("bad uuid %q: %v", s, err)
	}
	return id
}

const (
	testProviderA = "11111111-1111-4111-8111-111111111111"
	testProviderB = "22222222-2222-4222-8222-222222222222"
)

func twoProviders() []fakeProviderRow {
	return []fakeProviderRow{
		{ID: testProviderA, OrgID: "", DisplayName: "Alice"},
		{ID: testProviderB, OrgID: "org-1", DisplayName: "Bob"},
	}
}

type mockEmbeddingGenerator struct {
	embedding []int32
	model     string
	dim       int
	err       error

	calls    int
	lastText string
}

func (m *mockEmbeddingGenerator) Generate(_ context.Context, text string) (*EmbeddingResult, error) {
	m.calls++
	m.lastText = text
	if m.err != nil {
		return nil, m.err
	}
	return &EmbeddingResult{Embedding: m.embedding, ModelVersion: m.model, ModelDimension: m.dim}, nil
}

func goodVector() []int32 {
	v := make([]int32, embeddingDimension)
	for i := range v {
		v[i] = int32(i % 100)
	}
	return v
}

// ---------------------------------------------------------------------------
// fetchProviders
// ---------------------------------------------------------------------------

func TestFetchProviders_SQLHasNoDeletedAtAndUsesDisplayName(t *testing.T) {
	st := newFakeSyncState()
	st.providers = twoProviders()
	db := newFakeSyncDB(t, st)

	opts := &SyncOptions{TenantID: "acme", DB: db}
	providers, err := fetchProviders(context.Background(), opts)
	if err != nil {
		t.Fatalf("fetchProviders: %v", err)
	}
	if len(providers) != 2 {
		t.Fatalf("expected 2 providers, got %d", len(providers))
	}
	if providers[0].DisplayName != "Alice" || providers[1].DisplayName != "Bob" {
		t.Errorf("display names not carried: %+v", providers)
	}
	if providers[0].OrgID != nil {
		t.Errorf("provider A should have a NULL org, got %v", *providers[0].OrgID)
	}
	if providers[1].OrgID == nil || *providers[1].OrgID != "org-1" {
		t.Errorf("provider B org not carried: %+v", providers[1].OrgID)
	}

	queries := st.snapshotQueries()
	if len(queries) != 1 {
		t.Fatalf("expected 1 query, got %d: %v", len(queries), queries)
	}
	q := queries[0]
	if strings.Contains(q, "deleted_at") {
		t.Errorf("providers has no deleted_at column, but the query filters on it: %s", q)
	}
	if !strings.Contains(q, "display_name") {
		t.Errorf("query must select display_name: %s", q)
	}
	if strings.Contains(q, "description") {
		t.Errorf("query selects a column providers does not have: %s", q)
	}
	// Whole-word `name` only: `display_name` legitimately contains the
	// substring "name" (and even "name," now that status follows it),
	// so a bare Contains would false-positive on the pinned column.
	if regexp.MustCompile(`\bname\b`).MatchString(q) {
		t.Errorf("query selects a column providers does not have: %s", q)
	}
	if !strings.Contains(q, `"tenant_acme"."providers"`) {
		t.Errorf("query must be schema-qualified: %s", q)
	}
}

func TestFetchProviders_NilDB(t *testing.T) {
	_, err := fetchProviders(context.Background(), &SyncOptions{TenantID: "acme"})
	if err == nil {
		t.Fatal("expected an error with a nil DB")
	}
}

func TestFetchProviders_InvalidTenant(t *testing.T) {
	_, err := fetchProviders(context.Background(), &SyncOptions{TenantID: "INVALID_TENANT", DB: newFakeSyncDB(t, newFakeSyncState())})
	if err == nil {
		t.Fatal("expected an error with an invalid tenant id")
	}
}

func TestFetchProviders_QueryError(t *testing.T) {
	st := newFakeSyncState()
	st.queryErrOn = "display_name"
	_, err := fetchProviders(context.Background(), &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st)})
	if err == nil {
		t.Fatal("expected the driver error to surface")
	}
}

// ---------------------------------------------------------------------------
// upsertEmbedding
// ---------------------------------------------------------------------------

func TestUpsertEmbedding_UpdatePathDoesNotInsert(t *testing.T) {
	st := newFakeSyncState()
	st.updateAffects[testProviderA] = 1
	db := newFakeSyncDB(t, st)

	opts := &SyncOptions{TenantID: "acme", DB: db}
	err := upsertEmbedding(context.Background(), opts, mustUUID(t, testProviderA),
		&EmbeddingResult{Embedding: goodVector(), ModelVersion: "bge@sha", ModelDimension: embeddingDimension})
	if err != nil {
		t.Fatalf("upsertEmbedding: %v", err)
	}

	execs := st.snapshotExecs()
	if len(execs) != 1 {
		t.Fatalf("expected only the UPDATE, got %d statements: %v", len(execs), execs)
	}
	if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(execs[0])), "UPDATE") {
		t.Errorf("expected an UPDATE, got: %s", execs[0])
	}
	if strings.Contains(execs[0], "ON CONFLICT") {
		t.Errorf("provider_embeddings has no unique constraint on provider_id; ON CONFLICT must not appear: %s", execs[0])
	}
	if !strings.Contains(execs[0], "?::public.vector") && !strings.Contains(execs[0], "::public.vector") {
		t.Errorf("the vector literal must be cast to public.vector: %s", execs[0])
	}
}

func TestUpsertEmbedding_InsertPathWhenNoRowMatched(t *testing.T) {
	st := newFakeSyncState() // updateAffects empty => UPDATE affects 0 rows
	db := newFakeSyncDB(t, st)

	opts := &SyncOptions{TenantID: "acme", DB: db}
	if err := upsertEmbedding(context.Background(), opts, mustUUID(t, testProviderA),
		&EmbeddingResult{Embedding: goodVector(), ModelVersion: "bge@sha", ModelDimension: embeddingDimension}); err != nil {
		t.Fatalf("upsertEmbedding: %v", err)
	}

	execs := st.snapshotExecs()
	if len(execs) != 2 {
		t.Fatalf("expected UPDATE then INSERT, got %d statements: %v", len(execs), execs)
	}
	if !strings.HasPrefix(strings.ToUpper(execs[1]), "INSERT INTO") {
		t.Errorf("expected the second statement to be an INSERT, got: %s", execs[1])
	}
}

func TestUpsertEmbedding_RejectsWrongDimension(t *testing.T) {
	opts := &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, newFakeSyncState())}
	err := upsertEmbedding(context.Background(), opts, mustUUID(t, testProviderA),
		&EmbeddingResult{Embedding: []int32{1, 2, 3}, ModelVersion: "m", ModelDimension: 3})
	if err == nil || !strings.Contains(err.Error(), "dimensions") {
		t.Fatalf("expected a dimension error, got %v", err)
	}
}

func TestUpsertEmbedding_Errors(t *testing.T) {
	valid := &EmbeddingResult{Embedding: goodVector(), ModelVersion: "m", ModelDimension: embeddingDimension}

	if err := upsertEmbedding(context.Background(), &SyncOptions{TenantID: "INVALID_TENANT", DB: newFakeSyncDB(t, newFakeSyncState())}, mustUUID(t, testProviderA), valid); err == nil {
		t.Error("expected an invalid-tenant error")
	}
	if err := upsertEmbedding(context.Background(), &SyncOptions{TenantID: "acme"}, mustUUID(t, testProviderA), valid); err == nil {
		t.Error("expected a nil-DB error")
	}
	if err := upsertEmbedding(context.Background(), &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, newFakeSyncState())}, mustUUID(t, testProviderA), nil); err == nil {
		t.Error("expected a nil-result error")
	}

	st := newFakeSyncState()
	st.execErrOn = "provider_embeddings"
	if err := upsertEmbedding(context.Background(), &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st)}, mustUUID(t, testProviderA), valid); err == nil {
		t.Error("expected the driver error to surface")
	}
}

// ---------------------------------------------------------------------------
// syncEmbeddings
// ---------------------------------------------------------------------------

func TestSyncEmbeddings_NoGeneratorSkipsEveryProvider(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()

	opts := &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st)}
	if err := syncEmbeddings(context.Background(), opts); err != nil {
		t.Fatalf("syncEmbeddings: %v", err)
	}

	events := parseEvents(t, buf)
	if len(events) != 3 {
		t.Fatalf("expected 2 provider lines + summary, got %d: %v", len(events), events)
	}
	for _, e := range events[:2] {
		if e["status"] != statusSkipped {
			t.Errorf("expected status skipped, got %v", e["status"])
		}
		if e["action"] != actionEmbeddings {
			t.Errorf("expected action embeddings, got %v", e["action"])
		}
		if e["detail"] != "embedding service not configured" {
			t.Errorf("unexpected detail: %v", e["detail"])
		}
	}
	s := summaryOf(t, buf)
	if s["total"].(float64) != 2 || s["skipped"].(float64) != 2 || s["ok"].(float64) != 0 || s["error"].(float64) != 0 {
		t.Errorf("unexpected summary: %v", s)
	}
	if len(st.snapshotExecs()) != 0 {
		t.Errorf("no writes expected, got %v", st.snapshotExecs())
	}
}

func TestSyncEmbeddings_GeneratorErrorSkipsProvider(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()

	gen := &mockEmbeddingGenerator{err: errors.New("service unavailable")}
	opts := &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st), EmbeddingGenerator: gen}
	if err := syncEmbeddings(context.Background(), opts); err != nil {
		t.Fatalf("an unreachable embedding service must not fail the run: %v", err)
	}
	if gen.calls != 2 {
		t.Errorf("expected 2 generate calls, got %d", gen.calls)
	}
	events := parseEvents(t, buf)
	for _, e := range events[:2] {
		if e["status"] != statusSkipped {
			t.Errorf("expected skipped, got %v", e["status"])
		}
		if !strings.Contains(e["detail"].(string), "service unavailable") {
			t.Errorf("detail should carry the failure: %v", e["detail"])
		}
	}
	if s := summaryOf(t, buf); s["skipped"].(float64) != 2 {
		t.Errorf("unexpected summary: %v", s)
	}
}

func TestSyncEmbeddings_SuccessWritesBothProviders(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()
	st.updateAffects[testProviderA] = 1
	st.updateAffects[testProviderB] = 1

	gen := &mockEmbeddingGenerator{embedding: goodVector(), model: "bge@sha", dim: embeddingDimension}
	opts := &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st), EmbeddingGenerator: gen}
	if err := syncEmbeddings(context.Background(), opts); err != nil {
		t.Fatalf("syncEmbeddings: %v", err)
	}
	if gen.lastText != "Bob" {
		t.Errorf("expected the display name to be embedded, got %q", gen.lastText)
	}
	s := summaryOf(t, buf)
	if s["ok"].(float64) != 2 {
		t.Errorf("unexpected summary: %v", s)
	}
	for _, e := range parseEvents(t, buf)[:2] {
		if e["status"] != statusOK {
			t.Errorf("expected ok, got %v", e["status"])
		}
		if !strings.Contains(e["detail"].(string), "bge@sha") {
			t.Errorf("detail should name the model: %v", e["detail"])
		}
	}
}

func TestSyncEmbeddings_DryRunWritesNothing(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()

	gen := &mockEmbeddingGenerator{embedding: goodVector(), model: "m", dim: embeddingDimension}
	opts := &SyncOptions{TenantID: "acme", DryRun: true, DB: newFakeSyncDB(t, st), EmbeddingGenerator: gen}
	if err := syncEmbeddings(context.Background(), opts); err != nil {
		t.Fatalf("syncEmbeddings: %v", err)
	}
	if gen.calls != 0 {
		t.Errorf("dry-run must not call the embedding service, got %d calls", gen.calls)
	}
	if execs := st.snapshotExecs(); len(execs) != 0 {
		t.Errorf("dry-run must write nothing, got %v", execs)
	}
	for _, e := range parseEvents(t, buf)[:2] {
		if e["status"] != statusSkipped || e["detail"] != "dry-run mode" {
			t.Errorf("unexpected dry-run event: %v", e)
		}
	}
}

func TestSyncEmbeddings_UpsertFailureIsReported(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()
	st.execErrOn = "provider_embeddings"

	gen := &mockEmbeddingGenerator{embedding: goodVector(), model: "m", dim: embeddingDimension}
	opts := &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st), EmbeddingGenerator: gen}
	err := syncEmbeddings(context.Background(), opts)
	if err == nil {
		t.Fatal("expected an error when every upsert fails")
	}
	if !strings.Contains(err.Error(), "failed embeddings sync") {
		t.Errorf("unexpected error: %v", err)
	}
	for _, e := range parseEvents(t, buf)[:2] {
		if e["status"] != statusError {
			t.Errorf("expected error status, got %v", e["status"])
		}
	}
	if s := summaryOf(t, buf); s["error"].(float64) != 2 {
		t.Errorf("unexpected summary: %v", s)
	}
}

func TestSyncEmbeddings_FetchFailure(t *testing.T) {
	captureOutput(t)
	if err := syncEmbeddings(context.Background(), &SyncOptions{TenantID: "INVALID_TENANT"}); err == nil {
		t.Fatal("expected an error for an invalid tenant")
	}
}

// ---------------------------------------------------------------------------
// checkAgeExtension / syncGraph
// ---------------------------------------------------------------------------

func TestCheckAgeExtension(t *testing.T) {
	if err := checkAgeExtension(context.Background(), &SyncOptions{TenantID: "acme"}); err == nil {
		t.Error("expected a nil-DB error")
	}

	st := newFakeSyncState()
	st.ageInstalled = false
	err := checkAgeExtension(context.Background(), &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st)})
	if !errors.Is(err, errAgeUnavailable) {
		t.Errorf("expected errAgeUnavailable for a missing extension, got %v", err)
	}

	st = newFakeSyncState()
	st.ageInstalled = true
	st.ageUsable = false
	err = checkAgeExtension(context.Background(), &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st)})
	if !errors.Is(err, errAgeUnavailable) {
		t.Errorf("expected errAgeUnavailable when the registry is unreadable, got %v", err)
	}

	st = newFakeSyncState()
	st.ageInstalled = true
	st.ageUsable = true
	if err := checkAgeExtension(context.Background(), &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st)}); err != nil {
		t.Errorf("expected AGE to be usable, got %v", err)
	}
}

func TestSyncGraph_SkipsWhenAgeUnavailable(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()
	st.ageInstalled = true
	st.ageUsable = false

	opts := &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st)}
	if err := syncGraph(context.Background(), opts); err != nil {
		t.Fatalf("a venue without a usable AGE must not fail the run: %v", err)
	}
	events := parseEvents(t, buf)
	if len(events) != 3 {
		t.Fatalf("expected 2 provider lines + summary, got %d", len(events))
	}
	for _, e := range events[:2] {
		if e["status"] != statusSkipped || !strings.Contains(e["detail"].(string), "AGE not available") {
			t.Errorf("unexpected event: %v", e)
		}
	}
	if s := summaryOf(t, buf); s["skipped"].(float64) != 2 {
		t.Errorf("unexpected summary: %v", s)
	}
	if len(st.snapshotExecs()) != 0 {
		t.Errorf("no graph writes expected, got %v", st.snapshotExecs())
	}
}

func TestSyncGraph_WritesVerticesAndEdge(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()
	st.ageInstalled = true
	st.ageUsable = true

	opts := &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st)}
	if err := syncGraph(context.Background(), opts); err != nil {
		t.Fatalf("syncGraph: %v", err)
	}
	s := summaryOf(t, buf)
	if s["ok"].(float64) != 2 || s["error"].(float64) != 0 {
		t.Errorf("unexpected summary: %v", s)
	}

	var vertices, edges int
	for _, e := range st.snapshotExecs() {
		if strings.Contains(e, "MERGE (v:Provider") {
			vertices++
		}
		// Only the real edge carries the bound edge variable; the schema
		// bootstrap creates a bare label (`CREATE ()-[:BELONGS_TO]->()`).
		if strings.Contains(e, "[e:BELONGS_TO") {
			edges++
		}
	}
	if vertices != 2 {
		t.Errorf("expected 2 MERGE statements, got %d", vertices)
	}
	if edges != 1 {
		t.Errorf("expected exactly 1 BELONGS_TO edge (only provider B has an org), got %d", edges)
	}
}

func TestSyncGraph_DryRunWritesNothing(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()
	st.ageInstalled = true
	st.ageUsable = true

	opts := &SyncOptions{TenantID: "acme", DryRun: true, DB: newFakeSyncDB(t, st)}
	if err := syncGraph(context.Background(), opts); err != nil {
		t.Fatalf("syncGraph: %v", err)
	}
	if execs := st.snapshotExecs(); len(execs) != 0 {
		t.Errorf("dry-run must write nothing, got %v", execs)
	}
	for _, e := range parseEvents(t, buf)[:2] {
		if e["status"] != statusSkipped {
			t.Errorf("expected skipped, got %v", e["status"])
		}
	}
}

func TestSyncGraph_CreateGraphFailure(t *testing.T) {
	captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()
	st.ageInstalled = true
	st.ageUsable = true
	st.queryErrOn = "from ag_catalog.ag_graph"

	err := syncGraph(context.Background(), &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st)})
	if err == nil || !strings.Contains(err.Error(), "failed to create graph") {
		t.Fatalf("expected a create-graph failure, got %v", err)
	}
}

func TestSyncGraph_FetchFailure(t *testing.T) {
	captureOutput(t)
	if err := syncGraph(context.Background(), &SyncOptions{TenantID: "INVALID_TENANT"}); err == nil {
		t.Fatal("expected an error for an invalid tenant")
	}
}

// ---------------------------------------------------------------------------
// syncAvailability
// ---------------------------------------------------------------------------

func TestSyncAvailability_CreatesFiveDefaultBlocks(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()

	opts := &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st)}
	if err := syncAvailability(context.Background(), opts); err != nil {
		t.Fatalf("syncAvailability: %v", err)
	}

	s := summaryOf(t, buf)
	if s["ok"].(float64) != 2 {
		t.Errorf("unexpected summary: %v", s)
	}

	inserts := 0
	days := map[string]bool{}
	for _, e := range st.snapshotExecs() {
		if !strings.Contains(e, "INSERT INTO") || !strings.Contains(e, "availability_blocks") {
			continue
		}
		inserts++
		for _, d := range []string{", 0, ", ", 1, ", ", 2, ", ", 3, ", ", 4, "} {
			if strings.Contains(e, d) {
				days[d] = true
			}
		}
		if !strings.Contains(e, "09:00:00") || !strings.Contains(e, "17:00:00") {
			t.Errorf("default block must be 09:00-17:00: %s", e)
		}
		if !strings.Contains(e, "UTC") {
			t.Errorf("default block must be UTC: %s", e)
		}
	}
	if inserts != 10 {
		t.Errorf("expected 5 blocks per provider (10 inserts), got %d", inserts)
	}
	if len(days) != 5 {
		t.Errorf("expected all five weekdays to be covered, saw %d", len(days))
	}
}

func TestSyncAvailability_SkipsProvidersWithBlocks(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()
	st.blockCounts[testProviderA] = 5

	opts := &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st)}
	if err := syncAvailability(context.Background(), opts); err != nil {
		t.Fatalf("syncAvailability: %v", err)
	}
	s := summaryOf(t, buf)
	if s["ok"].(float64) != 1 || s["skipped"].(float64) != 1 {
		t.Errorf("unexpected summary: %v", s)
	}
	for _, e := range parseEvents(t, buf) {
		if e["provider_id"] == testProviderA && !strings.Contains(e["detail"].(string), "already has 5") {
			t.Errorf("unexpected detail for the configured provider: %v", e["detail"])
		}
	}
	// Only provider B gets blocks.
	inserts := 0
	for _, e := range st.snapshotExecs() {
		if strings.Contains(e, "INSERT INTO") {
			inserts++
		}
	}
	if inserts != 5 {
		t.Errorf("expected 5 inserts for the unconfigured provider, got %d", inserts)
	}
}

func TestSyncAvailability_DryRunWritesNothing(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()

	opts := &SyncOptions{TenantID: "acme", DryRun: true, DB: newFakeSyncDB(t, st)}
	if err := syncAvailability(context.Background(), opts); err != nil {
		t.Fatalf("syncAvailability: %v", err)
	}
	if execs := st.snapshotExecs(); len(execs) != 0 {
		t.Errorf("dry-run must write nothing, got %v", execs)
	}
	for _, e := range parseEvents(t, buf)[:2] {
		if e["status"] != statusSkipped || !strings.Contains(e["detail"].(string), "dry-run") {
			t.Errorf("unexpected dry-run event: %v", e)
		}
	}
}

func TestSyncAvailability_CountFailureIsReported(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()
	st.queryErrOn = "count(*)"

	err := syncAvailability(context.Background(), &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st)})
	if err == nil || !strings.Contains(err.Error(), "failed availability sync") {
		t.Fatalf("expected a failure, got %v", err)
	}
	if s := summaryOf(t, buf); s["error"].(float64) != 2 {
		t.Errorf("unexpected summary: %v", s)
	}
}

func TestSyncAvailability_InsertFailureIsReported(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()
	st.execErrOn = "INSERT INTO"

	err := syncAvailability(context.Background(), &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st)})
	if err == nil || !strings.Contains(err.Error(), "failed availability sync") {
		t.Fatalf("expected a failure, got %v", err)
	}
	if s := summaryOf(t, buf); s["error"].(float64) != 2 {
		t.Errorf("unexpected summary: %v", s)
	}
}

func TestCountActiveBlocks_NilDB(t *testing.T) {
	if _, err := countActiveBlocks(context.Background(), &SyncOptions{TenantID: "acme"}, "tenant_acme", uuid.Nil); err == nil {
		t.Fatal("expected a nil-DB error")
	}
}

func TestInsertDefaultBlocks_NilDB(t *testing.T) {
	if err := insertDefaultBlocks(context.Background(), &SyncOptions{TenantID: "acme"}, "tenant_acme", uuid.Nil); err == nil {
		t.Fatal("expected a nil-DB error")
	}
}

// ---------------------------------------------------------------------------
// syncAll
// ---------------------------------------------------------------------------

func TestSyncAll_RunsEveryStepInOrder(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()
	st.ageInstalled = true
	st.ageUsable = true

	opts := &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st)}
	if err := syncAll(context.Background(), opts); err != nil {
		t.Fatalf("syncAll: %v", err)
	}

	seen := map[string]int{}
	for _, e := range parseEvents(t, buf) {
		if e["action"] == actionSummary {
			continue
		}
		seen[e["action"].(string)]++
	}
	for _, action := range []string{actionEmbeddings, actionGraph, actionAvailability} {
		if seen[action] != 2 {
			t.Errorf("expected 2 %s lines, got %d", action, seen[action])
		}
	}
}

func TestSyncAll_ReportsFailure(t *testing.T) {
	captureOutput(t)
	opts := &SyncOptions{TenantID: "acme"} // nil DB: every step fails
	err := syncAll(context.Background(), opts)
	if err == nil || !strings.Contains(err.Error(), "one or more syncs failed") {
		t.Fatalf("expected a combined failure, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// runSync
// ---------------------------------------------------------------------------

func TestRunSync_InvalidTenantID(t *testing.T) {
	for _, tenant := range []string{"", "INVALID_TENANT", "Acme"} {
		err := runSync(context.Background(), actionEmbeddings, tenant, false, outputJSONLines)
		if err == nil || !strings.Contains(err.Error(), "invalid tenant ID") {
			t.Errorf("tenant %q: expected an invalid tenant error, got %v", tenant, err)
		}
	}
}

func TestRunSync_UnknownAction(t *testing.T) {
	err := runSync(context.Background(), "unknown", "acme", false, outputJSONLines)
	if err == nil || !strings.Contains(err.Error(), "unknown action") {
		t.Fatalf("expected an unknown-action error, got %v", err)
	}
}

func TestRunSync_UnsupportedOutput(t *testing.T) {
	err := runSync(context.Background(), actionEmbeddings, "acme", false, "yaml")
	if err == nil || !strings.Contains(err.Error(), "unsupported output format") {
		t.Fatalf("expected an unsupported-output error, got %v", err)
	}
}

func TestRunSync_UnreachableDatabase(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:1/csprng?sslmode=disable&connect_timeout=1")
	for _, action := range []string{actionEmbeddings, actionGraph, actionAvailability, "all"} {
		err := runSync(context.Background(), action, "acme", false, outputJSONLines)
		if err == nil || !strings.Contains(err.Error(), "failed to connect to database") {
			t.Errorf("action %q: expected a connect error, got %v", action, err)
		}
	}
}

func TestConnectDB_InvalidDSN(t *testing.T) {
	if _, err := connectDB(context.Background(), "invalid-dsn"); err == nil {
		t.Fatal("expected an error with an invalid DSN")
	}
}

func TestConnectDB_Unreachable(t *testing.T) {
	if _, err := connectDB(context.Background(), "postgres://user:pass@localhost:1/db?sslmode=disable&connect_timeout=1"); err == nil {
		t.Fatal("expected an error with an unreachable database")
	}
}

// ---------------------------------------------------------------------------
// resolveOutputFormat / commands
// ---------------------------------------------------------------------------

func TestResolveOutputFormat(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", outputJSONLines, false},
		{"json-lines", outputJSONLines, false},
		{" json-lines ", outputJSONLines, false},
		{"yaml", "", true},
		{"json", "", true},
	}
	for _, tt := range tests {
		got, err := resolveOutputFormat(tt.in)
		if (err != nil) != tt.wantErr {
			t.Errorf("resolveOutputFormat(%q) error = %v, wantErr %v", tt.in, err, tt.wantErr)
			continue
		}
		if got != tt.want {
			t.Errorf("resolveOutputFormat(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestNewRootCmd(t *testing.T) {
	cmd := newRootCmd()
	if cmd == nil {
		t.Fatal("expected a non-nil root command")
	}
	if cmd.Use != "sync" {
		t.Errorf("expected Use 'sync', got %q", cmd.Use)
	}
	for _, flag := range []string{"tenant-id", "dry-run", "output"} {
		if cmd.PersistentFlags().Lookup(flag) == nil {
			t.Errorf("expected the global flag %q to be declared on the root", flag)
		}
	}
	want := map[string]bool{"embeddings": false, "graph": false, "availability": false, "all": false}
	for _, sub := range cmd.Commands() {
		if _, ok := want[sub.Use]; ok {
			want[sub.Use] = true
		}
	}
	for name, found := range want {
		if !found {
			t.Errorf("expected subcommand %q to be registered", name)
		}
	}
}

func TestSubcommandsInheritGlobalFlags(t *testing.T) {
	for _, sub := range []struct {
		cmd  string
		make func() *cobra.Command
	}{
		{"embeddings", newEmbeddingsCmd},
		{"graph", newGraphCmd},
		{"availability", newAvailabilityCmd},
		{"all", newAllCmd},
	} {
		got := sub.make()
		if got.Use != sub.cmd {
			t.Errorf("expected Use %q, got %q", sub.cmd, got.Use)
		}
		root := newRootCmd()
		root.AddCommand(got)
		target, _, err := root.Find([]string{sub.cmd})
		if err != nil {
			t.Fatalf("%s: find: %v", sub.cmd, err)
		}
		for _, flag := range []string{"tenant-id", "dry-run", "output"} {
			if target.InheritedFlags().Lookup(flag) == nil {
				t.Errorf("%s: expected the global flag %q to be inherited", sub.cmd, flag)
			}
		}
	}
}

func TestSubcommandRequiresTenantID(t *testing.T) {
	root := newRootCmd()
	root.SetArgs([]string{"graph"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "tenant-id") {
		t.Fatalf("expected a missing-tenant-id error, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// HTTPEmbeddingGenerator
// ---------------------------------------------------------------------------

func floatVector(seed float64) []float64 {
	v := make([]float64, embeddingDimension)
	for i := range v {
		v[i] = (float64(i%17) - 8) * seed
	}
	return v
}

func embeddingServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func TestHTTPEmbeddingGenerator_Success(t *testing.T) {
	var gotPath string
	var gotBody map[string]interface{}
	srv := embeddingServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"object": "list",
			"model":  "BAAI/bge-base-en-v1.5",
			"data": []map[string]interface{}{
				{"object": "embedding", "index": 0, "embedding": floatVector(0.01), "model_version": "bge-base-en-v1.5@abc123"},
			},
		})
	})

	gen := NewHTTPEmbeddingGenerator(srv.URL)
	result, err := gen.Generate(context.Background(), "a provider service description")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if gotPath != "/v1/embeddings" {
		t.Errorf("expected POST /v1/embeddings, got %s", gotPath)
	}
	if gotBody["encoding_format"] != "float" {
		t.Errorf("the service only serves float vectors, got %v", gotBody["encoding_format"])
	}
	if gotBody["input"] != "a provider service description" {
		t.Errorf("unexpected input: %v", gotBody["input"])
	}
	if result.ModelVersion != "bge-base-en-v1.5@abc123" {
		t.Errorf("expected the datum's model_version, got %q", result.ModelVersion)
	}
	if result.ModelDimension != embeddingDimension || len(result.Embedding) != embeddingDimension {
		t.Errorf("expected a %d-dim vector, got %d", embeddingDimension, len(result.Embedding))
	}
}

func TestHTTPEmbeddingGenerator_ModelVersionFallback(t *testing.T) {
	srv := embeddingServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"model": "BAAI/bge-base-en-v1.5",
			"data":  []map[string]interface{}{{"index": 0, "embedding": floatVector(0.5)}},
		})
	})
	result, err := NewHTTPEmbeddingGenerator(srv.URL).Generate(context.Background(), "text")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if result.ModelVersion != "BAAI/bge-base-en-v1.5" {
		t.Errorf("expected the envelope model as fallback, got %q", result.ModelVersion)
	}
}

func TestHTTPEmbeddingGenerator_TrailingSlashTolerated(t *testing.T) {
	srv := embeddingServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"data": []map[string]interface{}{{"index": 0, "embedding": floatVector(0.2), "model_version": "m"}},
		})
	})
	if _, err := NewHTTPEmbeddingGenerator(srv.URL+"/").Generate(context.Background(), "text"); err != nil {
		t.Fatalf("Generate: %v", err)
	}
}

func TestHTTPEmbeddingGenerator_Errors(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		addr    string
		input   string
		want    string
	}{
		{
			name:  "blank input",
			input: "   ",
			want:  "blank",
		},
		{
			name:  "non-200",
			input: "text",
			want:  "HTTP 503",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":{"message":"model not loaded"}}`))
			},
		},
		{
			name:  "invalid json",
			input: "text",
			want:  "not valid JSON",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("not json"))
			},
		},
		{
			name:  "no data",
			input: "text",
			want:  "no data",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": []interface{}{}})
			},
		},
		{
			name:  "wrong dimension",
			input: "text",
			want:  "dimensions",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"data": []map[string]interface{}{{"index": 0, "embedding": []float64{1, 2, 3}}},
				})
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			addr := tt.addr
			if tt.handler != nil {
				addr = embeddingServer(t, tt.handler).URL
			}
			if addr == "" {
				addr = "http://127.0.0.1:1"
			}
			_, err := NewHTTPEmbeddingGenerator(addr).Generate(context.Background(), tt.input)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected an error containing %q, got %v", tt.want, err)
			}
		})
	}
}

func TestHTTPEmbeddingGenerator_Unreachable(t *testing.T) {
	gen := NewHTTPEmbeddingGenerator("http://127.0.0.1:1")
	_, err := gen.Generate(context.Background(), "text")
	if err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("expected an unreachable error, got %v", err)
	}
}

func TestNewHTTPEmbeddingGenerator_TrimsAddress(t *testing.T) {
	gen := NewHTTPEmbeddingGenerator("  http://localhost:9000/  ")
	if gen.addr != "http://localhost:9000" {
		t.Errorf("expected the trailing slash to be trimmed, got %q", gen.addr)
	}
	if gen.client == nil || gen.client.Timeout != defaultEmbeddingTimeout {
		t.Errorf("expected a configured client with the default timeout")
	}
}

// ---------------------------------------------------------------------------
// quantizeToInt8
// ---------------------------------------------------------------------------

func TestQuantizeToInt8(t *testing.T) {
	if got := quantizeToInt8(nil); len(got) != 0 {
		t.Errorf("expected an empty vector, got %v", got)
	}
	if got := quantizeToInt8([]float64{0, 0, 0}); len(got) != 3 || got[0] != 0 {
		t.Errorf("all-zero input must quantize to zeros, got %v", got)
	}

	got := quantizeToInt8([]float64{1.0, -1.0, 0.5})
	if got[0] != 127 {
		t.Errorf("max magnitude must map to 127, got %d", got[0])
	}
	if got[1] != -127 {
		t.Errorf("min magnitude must map to -127, got %d", got[1])
	}
	if got[2] != 64 {
		t.Errorf("half magnitude must map to ~64, got %d", got[2])
	}

	// Clamping: a value beyond the scale cannot exceed the int8 range.
	clamped := quantizeToInt8([]float64{1.0, 1.0})
	for _, v := range clamped {
		if v > 127 || v < -128 {
			t.Errorf("quantized value out of int8 range: %d", v)
		}
	}
}

// ---------------------------------------------------------------------------
// Output format
// ---------------------------------------------------------------------------

func TestWriteOutput_ValidJSON(t *testing.T) {
	buf := captureOutput(t)
	writeOutput(OutputEvent{Action: "test", ProviderID: "p1", Status: statusOK, Detail: "done"})

	var event map[string]interface{}
	if err := json.Unmarshal([]byte(strings.TrimSpace(buf.String())), &event); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if event["action"] != "test" || event["provider_id"] != "p1" || event["status"] != statusOK {
		t.Errorf("unexpected event: %v", event)
	}
}

func TestWriteOutput_OmitsEmptyFields(t *testing.T) {
	buf := captureOutput(t)
	writeOutput(OutputEvent{Action: "test", Status: statusOK})
	line := strings.TrimSpace(buf.String())
	if strings.Contains(line, "provider_id") || strings.Contains(line, "detail") {
		t.Errorf("empty optional fields must be omitted: %s", line)
	}
}

func TestWriteSummary(t *testing.T) {
	buf := captureOutput(t)
	writeSummary(10, 8, 1, 1)
	var event map[string]interface{}
	if err := json.Unmarshal([]byte(strings.TrimSpace(buf.String())), &event); err != nil {
		t.Fatalf("summary is not valid JSON: %v", err)
	}
	if event["action"] != actionSummary {
		t.Errorf("expected the summary action, got %v", event["action"])
	}
	for key, want := range map[string]float64{"total": 10, "ok": 8, "skipped": 1, "error": 1} {
		if event[key].(float64) != want {
			t.Errorf("expected %s=%v, got %v", key, want, event[key])
		}
	}
}

func TestOutputFormat_JSONLines(t *testing.T) {
	buf := captureOutput(t)
	writeOutput(OutputEvent{Action: actionEmbeddings, ProviderID: "p1", Status: statusOK})
	writeOutput(OutputEvent{Action: actionEmbeddings, ProviderID: "p2", Status: statusError, Detail: "failed"})
	writeSummary(2, 1, 0, 1)

	events := parseEvents(t, buf)
	if len(events) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(events))
	}
	if events[2]["action"] != actionSummary {
		t.Errorf("expected the last line to be the summary")
	}
}

func TestWriteOutput_UnicodeAndSpecialCharacters(t *testing.T) {
	buf := captureOutput(t)
	detail := "unicode: 你好世界 🎉 <>&\"'"
	writeOutput(OutputEvent{Action: "test", Detail: detail})

	var event map[string]interface{}
	if err := json.Unmarshal([]byte(strings.TrimSpace(buf.String())), &event); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if event["detail"] != detail {
		t.Errorf("detail round-trip failed: %v", event["detail"])
	}
}

func TestOutputEvent_JSONKeys(t *testing.T) {
	data, err := json.Marshal(OutputEvent{Action: "a", ProviderID: "p", Status: "s", Detail: "d"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"action", "provider_id", "status", "detail"} {
		if _, ok := parsed[key]; !ok {
			t.Errorf("expected key %q", key)
		}
	}
}

func TestSummaryEvent_JSONKeys(t *testing.T) {
	data, err := json.Marshal(SummaryEvent{Action: actionSummary, Total: 1, OK: 1})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"action", "total", "ok", "skipped", "error"} {
		if _, ok := parsed[key]; !ok {
			t.Errorf("expected key %q", key)
		}
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func TestInt32SliceToVector(t *testing.T) {
	tests := []struct {
		name     string
		input    []int32
		expected string
	}{
		{"nil", nil, "[]"},
		{"empty", []int32{}, "[]"},
		{"single", []int32{42}, "[42]"},
		{"multiple", []int32{1, 2, 3}, "[1,2,3]"},
		{"negative", []int32{-1, 0, 1}, "[-1,0,1]"},
		{"max int32", []int32{2147483647}, "[2147483647]"},
		{"min int32", []int32{-2147483648}, "[-2147483648]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := int32SliceToVector(tt.input); got != tt.expected {
				t.Errorf("int32SliceToVector(%v) = %s, want %s", tt.input, got, tt.expected)
			}
		})
	}
}

func TestQuoteSchemaTable(t *testing.T) {
	if got := quoteSchemaTable("tenant_acme", "providers"); got != `"tenant_acme"."providers"` {
		t.Errorf("unexpected qualified name: %s", got)
	}
	if got := quoteIdent(`we"ird`); got != `"we""ird"` {
		t.Errorf("quoteIdent must escape embedded quotes, got %s", got)
	}
}

func TestValidateTenantID(t *testing.T) {
	tests := []struct {
		input   string
		wantErr bool
	}{
		{"acme", false},
		{"acme123", false},
		{"acme-corp", false},
		{"", true},
		{strings.Repeat("a", 65), true},
		{"Acme", true},
		{"acme_corp", true},
		{"acme corp", true},
		{"-acme", true},
		{"acme-", true},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if err := models.ValidateTenantID(tt.input); (err != nil) != tt.wantErr {
				t.Errorf("ValidateTenantID(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
		})
	}
}

func TestSchemaName(t *testing.T) {
	tests := []struct {
		input   string
		want    string
		wantErr bool
	}{
		{"acme", "tenant_acme", false},
		{"acme123", "tenant_acme123", false},
		{"acme-corp", "tenant_acme-corp", false},
		{"", "", true},
		{"Acme", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := models.SchemaName(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("SchemaName(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("SchemaName(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestProviderInfo_Structure(t *testing.T) {
	orgID := "org-123"
	info := ProviderInfo{ID: mustUUID(t, testProviderA), OrgID: &orgID, DisplayName: "Test Provider"}
	if info.DisplayName != "Test Provider" {
		t.Errorf("unexpected display name: %q", info.DisplayName)
	}
	if info.OrgID == nil || *info.OrgID != orgID {
		t.Errorf("unexpected org: %v", info.OrgID)
	}
}

func TestEmbeddingResult_Structure(t *testing.T) {
	result := &EmbeddingResult{Embedding: []int32{1, 2, 3}, ModelVersion: "BAAI/bge-base-en-v1.5", ModelDimension: 768}
	if len(result.Embedding) != 3 || result.ModelVersion != "BAAI/bge-base-en-v1.5" || result.ModelDimension != 768 {
		t.Errorf("unexpected result: %+v", result)
	}
}

func TestSyncOptions_Defaults(t *testing.T) {
	opts := &SyncOptions{TenantID: "acme", Output: outputJSONLines}
	if opts.DryRun {
		t.Error("dry-run must default to false")
	}
	if opts.Output != outputJSONLines {
		t.Errorf("unexpected output: %q", opts.Output)
	}
	if opts.EmbeddingGenerator != nil {
		t.Error("no generator must be configured by default")
	}
}

func TestFakeDriverExtractUUID(t *testing.T) {
	q := `SELECT COUNT(*) FROM "tenant_acme"."availability_blocks" WHERE provider_id = '` + testProviderA + `'::uuid`
	if got := extractUUID(q); got != testProviderA {
		t.Errorf("expected %s, got %s", testProviderA, got)
	}
	if got := extractUUID("no uuid here"); got != "" {
		t.Errorf("expected no match, got %s", got)
	}
}
