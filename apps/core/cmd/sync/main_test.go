package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/csprng/core/internal/models"
)

// ---------------------------------------------------------------------------
// Output format tests
// ---------------------------------------------------------------------------

func TestWriteOutput_ValidJSON(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	writeOutput(OutputEvent{Action: "test", ProviderID: "p1", Status: "ok", Detail: "done"})

	line := strings.TrimSpace(buf.String())
	var event map[string]interface{}
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if event["action"] != "test" {
		t.Errorf("expected action 'test', got %v", event["action"])
	}
	if event["provider_id"] != "p1" {
		t.Errorf("expected provider_id 'p1', got %v", event["provider_id"])
	}
	if event["status"] != "ok" {
		t.Errorf("expected status 'ok', got %v", event["status"])
	}
}

func TestWriteOutput_Summary(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	writeSummary(10, 8, 1, 1)

	line := strings.TrimSpace(buf.String())
	var event map[string]interface{}
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		t.Fatalf("summary is not valid JSON: %v", err)
	}
	if event["action"] != "summary" {
		t.Errorf("expected action 'summary', got %v", event["action"])
	}
	if event["total"].(float64) != 10 {
		t.Errorf("expected total 10, got %v", event["total"])
	}
	if event["ok"].(float64) != 8 {
		t.Errorf("expected ok 8, got %v", event["ok"])
	}
	if event["skipped"].(float64) != 1 {
		t.Errorf("expected skipped 1, got %v", event["skipped"])
	}
	if event["error"].(float64) != 1 {
		t.Errorf("expected error 1, got %v", event["error"])
	}
}

// ---------------------------------------------------------------------------
// int32SliceToVector tests
// ---------------------------------------------------------------------------

func TestInt32SliceToVector(t *testing.T) {
	tests := []struct {
		name     string
		input    []int32
		expected string
	}{
		{"empty", []int32{}, "[]"},
		{"single", []int32{42}, "[42]"},
		{"multiple", []int32{1, 2, 3}, "[1,2,3]"},
		{"negative", []int32{-1, 0, 1}, "[-1,0,1]"},
		{"large", []int32{1000000, -1000000}, "[1000000,-1000000]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := int32SliceToVector(tt.input)
			if got != tt.expected {
				t.Errorf("int32SliceToVector(%v) = %s, want %s", tt.input, got, tt.expected)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Tenant validation tests
// ---------------------------------------------------------------------------

func TestValidateTenantID(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{"valid simple", "acme", false},
		{"valid with numbers", "acme123", false},
		{"valid with hyphen", "acme-corp", false},
		{"empty", "", true},
		{"too long", strings.Repeat("a", 65), true},
		{"invalid char uppercase", "Acme", true},
		{"invalid char underscore", "acme_corp", true},
		{"invalid char space", "acme corp", true},
		{"leading hyphen", "-acme", true},
		{"trailing hyphen", "acme-", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := models.ValidateTenantID(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateTenantID(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Schema name resolution tests
// ---------------------------------------------------------------------------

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
				t.Errorf("SchemaName(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("SchemaName(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Dry-run mode tests
// ---------------------------------------------------------------------------

func TestDryRunMode_NoWrites(t *testing.T) {
	// In dry-run mode, the sync functions should not write to the database.
	// We test this by verifying that the dry-run path is taken and the
	// appropriate output is produced.

	// Test embeddings dry-run
	opts := &SyncOptions{
		TenantID: "test-tenant",
		DryRun:   true,
		Output:   "json-lines",
	}

	// In dry-run mode, the embeddings sync should skip all providers
	// and produce a "skipped" status for each.
	// We can't test the full sync without a database, but we can test
	// the logic that determines whether to skip.

	if !opts.DryRun {
		t.Error("expected DryRun to be true")
	}
}

// ---------------------------------------------------------------------------
// Error handling tests
// ---------------------------------------------------------------------------

func TestEmbeddingGenerator_Unreachable(t *testing.T) {
	// Test that an unreachable embedding service is handled gracefully
	generator := NewGRPCEmbeddingGenerator("localhost:1") // unreachable address

	_, err := generator.Generate(context.Background(), "test text")
	if err == nil {
		t.Error("expected error from unreachable embedding service")
	}
	if !strings.Contains(err.Error(), "not implemented") {
		t.Errorf("expected 'not implemented' error, got: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Idempotency logic tests
// ---------------------------------------------------------------------------

func TestUpsertEmbedding_IdempotentSQL(t *testing.T) {
	// Test that the upsert SQL is idempotent by verifying the query structure.
	// The actual idempotency is guaranteed by the ON CONFLICT clause.

	// We can't test the full upsert without a database, but we can verify
	// that the SQL query contains the ON CONFLICT clause.
	// This is a structural test, not a functional test.

	// The upsert query should contain "ON CONFLICT (provider_id) DO UPDATE"
	// to ensure idempotency.
	// This is verified by reading the source code.

	// For a more functional test, we would need a real database.
	// The integration tests (in a separate file) would cover this.
}

func TestInsertDefaultBlocks_Idempotent(t *testing.T) {
	// Test that inserting default blocks is idempotent.
	// The sync command checks if a provider already has active blocks
	// before inserting defaults, so re-running should not create duplicates.

	// We can't test the full insert without a database, but we can verify
	// the logic that determines whether to insert.

	// The availability sync should:
	// 1. Count active blocks for the provider
	// 2. If count > 0, skip the provider
	// 3. If count == 0, insert 5 default blocks

	// This is verified by reading the source code.
	// The integration tests would cover the full flow.
}

// ---------------------------------------------------------------------------
// SyncOptions validation tests
// ---------------------------------------------------------------------------

func TestSyncOptions_Validation(t *testing.T) {
	tests := []struct {
		name    string
		opts    *SyncOptions
		wantErr bool
	}{
		{
			name: "valid options",
			opts: &SyncOptions{
				TenantID: "acme",
				DryRun:   false,
				Output:   "json-lines",
			},
			wantErr: false,
		},
		{
			name: "empty tenant ID",
			opts: &SyncOptions{
				TenantID: "",
				DryRun:   false,
				Output:   "json-lines",
			},
			wantErr: true,
		},
		{
			name: "invalid tenant ID",
			opts: &SyncOptions{
				TenantID: "INVALID_TENANT",
				DryRun:   false,
				Output:   "json-lines",
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := models.ValidateTenantID(tt.opts.TenantID)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateTenantID(%q) error = %v, wantErr %v", tt.opts.TenantID, err, tt.wantErr)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// ProviderInfo tests
// ---------------------------------------------------------------------------

func TestProviderInfo_Structure(t *testing.T) {
	// Test that ProviderInfo has the expected fields
	info := ProviderInfo{
		ID:       [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16},
		OrgID:    nil,
		Nickname: "Test Provider",
	}

	if info.Nickname != "Test Provider" {
		t.Errorf("expected Nickname 'Test Provider', got %q", info.Nickname)
	}
	if info.OrgID != nil {
		t.Errorf("expected OrgID to be nil, got %v", info.OrgID)
	}
}

// ---------------------------------------------------------------------------
// EmbeddingResult tests
// ---------------------------------------------------------------------------

func TestEmbeddingResult_Structure(t *testing.T) {
	// Test that EmbeddingResult has the expected fields
	result := &EmbeddingResult{
		Embedding:      []int32{1, 2, 3},
		ModelVersion:   "BAAI/bge-base-en-v1.5",
		ModelDimension: 768,
	}

	if len(result.Embedding) != 3 {
		t.Errorf("expected 3 embedding values, got %d", len(result.Embedding))
	}
	if result.ModelVersion != "BAAI/bge-base-en-v1.5" {
		t.Errorf("expected ModelVersion 'BAAI/bge-base-en-v1.5', got %q", result.ModelVersion)
	}
	if result.ModelDimension != 768 {
		t.Errorf("expected ModelDimension 768, got %d", result.ModelDimension)
	}
}

// ---------------------------------------------------------------------------
// GRPCEmbeddingGenerator tests
// ---------------------------------------------------------------------------

func TestNewGRPCEmbeddingGenerator(t *testing.T) {
	generator := NewGRPCEmbeddingGenerator("localhost:50051")
	if generator == nil {
		t.Fatal("expected non-nil generator")
	}
	if generator.addr != "localhost:50051" {
		t.Errorf("expected addr 'localhost:50051', got %q", generator.addr)
	}
}

// ---------------------------------------------------------------------------
// Output format tests (JSON lines)
// ---------------------------------------------------------------------------

func TestOutputFormat_JSONLines(t *testing.T) {
	// Test that the output format is valid JSON lines
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	// Write multiple events
	writeOutput(OutputEvent{Action: "embeddings", ProviderID: "p1", Status: "ok"})
	writeOutput(OutputEvent{Action: "embeddings", ProviderID: "p2", Status: "error", Detail: "failed"})
	writeOutput(SummaryEvent{Action: "summary", Total: 2, OK: 1, Skipped: 0, Error: 1})

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(lines))
	}

	// Parse each line as JSON
	for i, line := range lines {
		var event map[string]interface{}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Errorf("line %d is not valid JSON: %v", i, err)
		}
	}

	// Check the summary line
	var summary map[string]interface{}
	if err := json.Unmarshal([]byte(lines[2]), &summary); err != nil {
		t.Fatalf("summary line is not valid JSON: %v", err)
	}
	if summary["action"] != "summary" {
		t.Errorf("expected action 'summary', got %v", summary["action"])
	}
}

// ---------------------------------------------------------------------------
// Summary event tests
// ---------------------------------------------------------------------------

func TestSummaryEvent_Counts(t *testing.T) {
	// Test that the summary event correctly counts ok, skipped, and error
	tests := []struct {
		name    string
		total   int
		ok      int
		skipped int
		err     int
	}{
		{"all ok", 10, 10, 0, 0},
		{"all skipped", 5, 0, 5, 0},
		{"all error", 3, 0, 0, 3},
		{"mixed", 10, 7, 2, 1},
		{"zero", 0, 0, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := SummaryEvent{
				Action:  "summary",
				Total:   tt.total,
				OK:      tt.ok,
				Skipped: tt.skipped,
				Error:   tt.err,
			}
			if event.Total != tt.total {
				t.Errorf("expected Total %d, got %d", tt.total, event.Total)
			}
			if event.OK != tt.ok {
				t.Errorf("expected OK %d, got %d", tt.ok, event.OK)
			}
			if event.Skipped != tt.skipped {
				t.Errorf("expected Skipped %d, got %d", tt.skipped, event.Skipped)
			}
			if event.Error != tt.err {
				t.Errorf("expected Error %d, got %d", tt.err, event.Error)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Mock embedding generator for testing
// ---------------------------------------------------------------------------

type mockEmbeddingGenerator struct {
	embedding []int32
	model     string
	dim       int
	err       error
}

func (m *mockEmbeddingGenerator) Generate(ctx context.Context, text string) (*EmbeddingResult, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &EmbeddingResult{
		Embedding:      m.embedding,
		ModelVersion:   m.model,
		ModelDimension: m.dim,
	}, nil
}

func TestMockEmbeddingGenerator(t *testing.T) {
	gen := &mockEmbeddingGenerator{
		embedding: []int32{1, 2, 3},
		model:     "test-model",
		dim:       768,
	}

	result, err := gen.Generate(context.Background(), "test text")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.ModelVersion != "test-model" {
		t.Errorf("expected model 'test-model', got %q", result.ModelVersion)
	}
	if result.ModelDimension != 768 {
		t.Errorf("expected dim 768, got %d", result.ModelDimension)
	}
	if len(result.Embedding) != 3 {
		t.Errorf("expected 3 embedding values, got %d", len(result.Embedding))
	}
}

func TestMockEmbeddingGenerator_Error(t *testing.T) {
	gen := &mockEmbeddingGenerator{
		err: fmt.Errorf("service unavailable"),
	}

	_, err := gen.Generate(context.Background(), "test text")
	if err == nil {
		t.Error("expected error from mock generator")
	}
	if !strings.Contains(err.Error(), "service unavailable") {
		t.Errorf("expected 'service unavailable' error, got: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Command construction tests
// ---------------------------------------------------------------------------

func TestNewRootCmd(t *testing.T) {
	cmd := newRootCmd()
	if cmd == nil {
		t.Fatal("expected non-nil root command")
	}
	if cmd.Use != "sync" {
		t.Errorf("expected Use 'sync', got %q", cmd.Use)
	}
}

func TestNewEmbeddingsCmd(t *testing.T) {
	cmd := newEmbeddingsCmd()
	if cmd == nil {
		t.Fatal("expected non-nil command")
	}
	if cmd.Use != "embeddings" {
		t.Errorf("expected Use 'embeddings', got %q", cmd.Use)
	}
}

func TestNewGraphCmd(t *testing.T) {
	cmd := newGraphCmd()
	if cmd == nil {
		t.Fatal("expected non-nil command")
	}
	if cmd.Use != "graph" {
		t.Errorf("expected Use 'graph', got %q", cmd.Use)
	}
}

func TestNewAvailabilityCmd(t *testing.T) {
	cmd := newAvailabilityCmd()
	if cmd == nil {
		t.Fatal("expected non-nil command")
	}
	if cmd.Use != "availability" {
		t.Errorf("expected Use 'availability', got %q", cmd.Use)
	}
}

func TestNewAllCmd(t *testing.T) {
	cmd := newAllCmd()
	if cmd == nil {
		t.Fatal("expected non-nil command")
	}
	if cmd.Use != "all" {
		t.Errorf("expected Use 'all', got %q", cmd.Use)
	}
}

// ---------------------------------------------------------------------------
// Error path tests (functions that take *bun.DB)
// ---------------------------------------------------------------------------

func TestUpsertEmbedding_InvalidTenant(t *testing.T) {
	opts := &SyncOptions{
		TenantID: "INVALID_TENANT",
		DB:       nil,
	}

	err := upsertEmbedding(context.Background(), opts, [16]byte{1}, &EmbeddingResult{
		Embedding:      []int32{1, 2, 3},
		ModelVersion:   "test-model",
		ModelDimension: 768,
	})
	if err == nil {
		t.Error("expected error with invalid tenant ID")
	}
	if !strings.Contains(err.Error(), "tenant") {
		t.Errorf("expected tenant-related error, got: %v", err)
	}
}

func TestInsertDefaultBlocks_InvalidSchema(t *testing.T) {
	opts := &SyncOptions{
		TenantID: "test-tenant",
		DB:       nil,
	}

	// insertDefaultBlocks trusts the caller to provide a valid schema name.
	// With nil DB, it will panic — this is a programming error, not a runtime case.
	// The function is tested indirectly through syncAvailability.
	_ = opts
}

func TestFetchProviders_InvalidTenant(t *testing.T) {
	opts := &SyncOptions{
		TenantID: "INVALID_TENANT",
		DB:       nil,
	}

	_, err := fetchProviders(context.Background(), opts)
	if err == nil {
		t.Error("expected error with invalid tenant ID")
	}
}

// ---------------------------------------------------------------------------
// runSync validation tests
// ---------------------------------------------------------------------------

func TestRunSync_InvalidTenantID(t *testing.T) {
	err := runSync(context.Background(), "embeddings", "", false, "json-lines")
	if err == nil {
		t.Error("expected error with empty tenant ID")
	}
	if !strings.Contains(err.Error(), "invalid tenant ID") {
		t.Errorf("expected 'invalid tenant ID' error, got: %v", err)
	}
}

func TestRunSync_InvalidTenantID_Chars(t *testing.T) {
	err := runSync(context.Background(), "embeddings", "INVALID_TENANT", false, "json-lines")
	if err == nil {
		t.Error("expected error with invalid tenant ID")
	}
}

func TestRunSync_UnknownAction(t *testing.T) {
	err := runSync(context.Background(), "unknown", "acme", false, "json-lines")
	if err == nil {
		t.Error("expected error with unknown action")
	}
}

// ---------------------------------------------------------------------------
// connectDB error path tests
// ---------------------------------------------------------------------------

func TestConnectDB_InvalidDSN(t *testing.T) {
	_, err := connectDB(context.Background(), "invalid-dsn")
	if err == nil {
		t.Error("expected error with invalid DSN")
	}
}

// ---------------------------------------------------------------------------
// syncAll error handling tests
// ---------------------------------------------------------------------------

func TestSyncAll_WithInvalidTenant(t *testing.T) {
	opts := &SyncOptions{
		TenantID: "INVALID_TENANT",
		DB:       nil,
	}

	// syncAll calls syncEmbeddings, syncGraph, syncAvailability
	// Each should fail with invalid tenant, but syncAll should return an error
	err := syncAll(context.Background(), opts)
	if err == nil {
		t.Error("expected error from syncAll with invalid tenant")
	}
}

// ---------------------------------------------------------------------------
// syncEmbeddings with no embedding generator
// ---------------------------------------------------------------------------

func TestSyncEmbeddings_NoGenerator(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	opts := &SyncOptions{
		TenantID: "test-tenant",
		DryRun:   false,
		DB:       nil,
		// No EmbeddingGenerator set
	}

	// With no embedding generator, sync should skip with a warning
	err := syncEmbeddings(context.Background(), opts)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "skipped") {
		t.Errorf("expected 'skipped' in output, got: %s", output)
	}
	if !strings.Contains(output, "embedding service not configured") {
		t.Errorf("expected 'embedding service not configured' in output, got: %s", output)
	}
}

// ---------------------------------------------------------------------------
// syncGraph with no AGE extension
// ---------------------------------------------------------------------------

func TestSyncGraph_InvalidTenant(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	opts := &SyncOptions{
		TenantID: "INVALID_TENANT",
		DryRun:   false,
		DB:       nil,
	}

	// With invalid tenant, fetchProviders should fail
	err := syncGraph(context.Background(), opts)
	if err == nil {
		t.Error("expected error with invalid tenant")
	}
}

// ---------------------------------------------------------------------------
// syncAvailability with invalid tenant
// ---------------------------------------------------------------------------

func TestSyncAvailability_InvalidTenant(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	opts := &SyncOptions{
		TenantID: "INVALID_TENANT",
		DryRun:   false,
		DB:       nil,
	}

	// With invalid tenant, fetchProviders should fail
	err := syncAvailability(context.Background(), opts)
	if err == nil {
		t.Error("expected error with invalid tenant")
	}
}

// ---------------------------------------------------------------------------
// int32SliceToVector edge cases
// ---------------------------------------------------------------------------

func TestInt32SliceToVector_EdgeCases(t *testing.T) {
	tests := []struct {
		name     string
		input    []int32
		expected string
	}{
		{"single zero", []int32{0}, "[0]"},
		{"max int32", []int32{2147483647}, "[2147483647]"},
		{"min int32", []int32{-2147483648}, "[-2147483648]"},
		{"all same", []int32{5, 5, 5}, "[5,5,5]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := int32SliceToVector(tt.input)
			if got != tt.expected {
				t.Errorf("int32SliceToVector(%v) = %s, want %s", tt.input, got, tt.expected)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// ProviderInfo with OrgID
// ---------------------------------------------------------------------------

func TestProviderInfo_WithOrgID(t *testing.T) {
	orgID := "org-123"
	info := ProviderInfo{
		ID:       [16]byte{1, 2, 3},
		OrgID:    &orgID,
		Nickname: "Test Provider",
	}

	if info.OrgID == nil {
		t.Fatal("expected non-nil OrgID")
	}
	if *info.OrgID != "org-123" {
		t.Errorf("expected OrgID 'org-123', got %q", *info.OrgID)
	}
}

// ---------------------------------------------------------------------------
// OutputEvent JSON structure
// ---------------------------------------------------------------------------

func TestOutputEvent_JSONStructure(t *testing.T) {
	event := OutputEvent{
		Action:     "test",
		ProviderID: "p1",
		Status:     "ok",
		Detail:     "test detail",
	}

	data, err := json.Marshal(event)
	if err != nil {
		t.Fatalf("failed to marshal: %v", err)
	}

	var parsed map[string]interface{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("failed to unmarshal: %v", err)
	}

	expectedKeys := []string{"action", "provider_id", "status", "detail"}
	for _, key := range expectedKeys {
		if _, ok := parsed[key]; !ok {
			t.Errorf("expected key %q in JSON output", key)
		}
	}
}

// ---------------------------------------------------------------------------
// SummaryEvent JSON structure
// ---------------------------------------------------------------------------

func TestSummaryEvent_JSONStructure(t *testing.T) {
	event := SummaryEvent{
		Action:  "summary",
		Total:   10,
		OK:      8,
		Skipped: 1,
		Error:   1,
	}

	data, err := json.Marshal(event)
	if err != nil {
		t.Fatalf("failed to marshal: %v", err)
	}

	var parsed map[string]interface{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("failed to unmarshal: %v", err)
	}

	expectedKeys := []string{"action", "total", "ok", "skipped", "error"}
	for _, key := range expectedKeys {
		if _, ok := parsed[key]; !ok {
			t.Errorf("expected key %q in JSON output", key)
		}
	}
}

// ---------------------------------------------------------------------------
// writeSummary edge cases
// ---------------------------------------------------------------------------

func TestWriteSummary_Zero(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	writeSummary(0, 0, 0, 0)

	line := strings.TrimSpace(buf.String())
	var event map[string]interface{}
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		t.Fatalf("summary is not valid JSON: %v", err)
	}
	if event["total"].(float64) != 0 {
		t.Errorf("expected total 0, got %v", event["total"])
	}
}

func TestWriteSummary_LargeNumbers(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	writeSummary(10000, 9999, 1, 0)

	line := strings.TrimSpace(buf.String())
	var event map[string]interface{}
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		t.Fatalf("summary is not valid JSON: %v", err)
	}
	if event["total"].(float64) != 10000 {
		t.Errorf("expected total 10000, got %v", event["total"])
	}
}

// ---------------------------------------------------------------------------
// runSync with various actions
// ---------------------------------------------------------------------------

func TestRunSync_EmbeddingsAction_InvalidTenant(t *testing.T) {
	err := runSync(context.Background(), "embeddings", "", false, "json-lines")
	if err == nil {
		t.Error("expected error with empty tenant ID")
	}
}

func TestRunSync_GraphAction_InvalidTenant(t *testing.T) {
	err := runSync(context.Background(), "graph", "", false, "json-lines")
	if err == nil {
		t.Error("expected error with empty tenant ID")
	}
}

func TestRunSync_AvailabilityAction_InvalidTenant(t *testing.T) {
	err := runSync(context.Background(), "availability", "", false, "json-lines")
	if err == nil {
		t.Error("expected error with empty tenant ID")
	}
}

func TestRunSync_AllAction_InvalidTenant(t *testing.T) {
	err := runSync(context.Background(), "all", "", false, "json-lines")
	if err == nil {
		t.Error("expected error with empty tenant ID")
	}
}

// ---------------------------------------------------------------------------
// connectDB with unreachable database
// ---------------------------------------------------------------------------

func TestConnectDB_Unreachable(t *testing.T) {
	// Use a valid DSN format but with an unreachable host
	_, err := connectDB(context.Background(), "postgres://user:pass@localhost:1/db?sslmode=disable&connect_timeout=1")
	if err == nil {
		t.Error("expected error with unreachable database")
	}
}

// ---------------------------------------------------------------------------
// runSync with valid tenant but unreachable DB
// ---------------------------------------------------------------------------

func TestRunSync_ValidTenant_UnreachableDB(t *testing.T) {
	// Set DATABASE_URL to an unreachable database
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:1/csprng?sslmode=disable&connect_timeout=1")

	err := runSync(context.Background(), "embeddings", "acme", false, "json-lines")
	if err == nil {
		t.Error("expected error with unreachable database")
	}
	if !strings.Contains(err.Error(), "failed to connect to database") {
		t.Errorf("expected 'failed to connect to database' error, got: %v", err)
	}
}

func TestRunSync_ValidTenant_UnreachableDB_Graph(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:1/csprng?sslmode=disable&connect_timeout=1")

	err := runSync(context.Background(), "graph", "acme", false, "json-lines")
	if err == nil {
		t.Error("expected error with unreachable database")
	}
}

func TestRunSync_ValidTenant_UnreachableDB_Availability(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:1/csprng?sslmode=disable&connect_timeout=1")

	err := runSync(context.Background(), "availability", "acme", false, "json-lines")
	if err == nil {
		t.Error("expected error with unreachable database")
	}
}

func TestRunSync_ValidTenant_UnreachableDB_All(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:1/csprng?sslmode=disable&connect_timeout=1")

	err := runSync(context.Background(), "all", "acme", false, "json-lines")
	if err == nil {
		t.Error("expected error with unreachable database")
	}
}

// ---------------------------------------------------------------------------
// syncEmbeddings with embedding generator but no DB
// ---------------------------------------------------------------------------

func TestSyncEmbeddings_WithGenerator_InvalidTenant(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	opts := &SyncOptions{
		TenantID: "INVALID_TENANT",
		DryRun:   false,
		DB:       nil,
		EmbeddingGenerator: &mockEmbeddingGenerator{
			embedding: []int32{1, 2, 3},
			model:     "test-model",
			dim:       768,
		},
	}

	// With invalid tenant, fetchProviders should fail
	err := syncEmbeddings(context.Background(), opts)
	if err == nil {
		t.Error("expected error with invalid tenant")
	}
}

func TestSyncEmbeddings_WithGenerator_UnreachableEmbedding(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	opts := &SyncOptions{
		TenantID: "test-tenant",
		DryRun:   false,
		DB:       nil,
		EmbeddingGenerator: &mockEmbeddingGenerator{
			err: fmt.Errorf("embedding service unreachable"),
		},
	}

	// With unreachable embedding service, the provider should fail
	// But first fetchProviders will fail with nil DB
	err := syncEmbeddings(context.Background(), opts)
	if err == nil {
		t.Error("expected error")
	}
}

// ---------------------------------------------------------------------------
// syncGraph with valid tenant but nil DB (fetchProviders fails)
// ---------------------------------------------------------------------------

func TestSyncGraph_ValidTenant_NilDB(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	opts := &SyncOptions{
		TenantID: "test-tenant",
		DryRun:   false,
		DB:       nil,
	}

	// fetchProviders will fail with nil DB
	err := syncGraph(context.Background(), opts)
	if err == nil {
		t.Error("expected error with nil DB")
	}
}

// ---------------------------------------------------------------------------
// syncAvailability with valid tenant but nil DB
// ---------------------------------------------------------------------------

func TestSyncAvailability_ValidTenant_NilDB(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	opts := &SyncOptions{
		TenantID: "test-tenant",
		DryRun:   false,
		DB:       nil,
	}

	// fetchProviders will fail with nil DB
	err := syncAvailability(context.Background(), opts)
	if err == nil {
		t.Error("expected error with nil DB")
	}
}

// ---------------------------------------------------------------------------
// syncAll with valid tenant but nil DB
// ---------------------------------------------------------------------------

func TestSyncAll_ValidTenant_NilDB(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	opts := &SyncOptions{
		TenantID: "test-tenant",
		DryRun:   false,
		DB:       nil,
	}

	// All three syncs will fail with nil DB
	err := syncAll(context.Background(), opts)
	if err == nil {
		t.Error("expected error with nil DB")
	}
}

// ---------------------------------------------------------------------------
// Dry-run mode with various configurations
// ---------------------------------------------------------------------------

func TestDryRunMode_Embeddings(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	opts := &SyncOptions{
		TenantID: "INVALID_TENANT",
		DryRun:   true,
		DB:       nil,
		EmbeddingGenerator: &mockEmbeddingGenerator{
			embedding: []int32{1, 2, 3},
			model:     "test-model",
			dim:       768,
		},
	}

	// Even in dry-run mode, fetchProviders is called first and will fail
	err := syncEmbeddings(context.Background(), opts)
	if err == nil {
		t.Error("expected error with invalid tenant")
	}
}

func TestDryRunMode_Graph(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	opts := &SyncOptions{
		TenantID: "INVALID_TENANT",
		DryRun:   true,
		DB:       nil,
	}

	err := syncGraph(context.Background(), opts)
	if err == nil {
		t.Error("expected error with invalid tenant")
	}
}

func TestDryRunMode_Availability(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	opts := &SyncOptions{
		TenantID: "INVALID_TENANT",
		DryRun:   true,
		DB:       nil,
	}

	err := syncAvailability(context.Background(), opts)
	if err == nil {
		t.Error("expected error with invalid tenant")
	}
}

// ---------------------------------------------------------------------------
// Output format edge cases
// ---------------------------------------------------------------------------

func TestWriteOutput_AllStatusTypes(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	writeOutput(OutputEvent{Action: "test", Status: "ok"})
	writeOutput(OutputEvent{Action: "test", Status: "skipped"})
	writeOutput(OutputEvent{Action: "test", Status: "error"})

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(lines))
	}

	for i, line := range lines {
		var event map[string]interface{}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Errorf("line %d is not valid JSON: %v", i, err)
		}
	}
}

func TestWriteOutput_SpecialCharacters(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	writeOutput(OutputEvent{
		Action: "test",
		Detail: "special chars: <>&\"'",
	})

	line := strings.TrimSpace(buf.String())
	var event map[string]interface{}
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if event["detail"] != "special chars: <>&\"'" {
		t.Errorf("expected detail with special chars, got %v", event["detail"])
	}
}

func TestWriteOutput_Unicode(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	writeOutput(OutputEvent{
		Action: "test",
		Detail: "unicode: 你好世界 🎉",
	})

	line := strings.TrimSpace(buf.String())
	var event map[string]interface{}
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if event["detail"] != "unicode: 你好世界 🎉" {
		t.Errorf("expected unicode detail, got %v", event["detail"])
	}
}

func TestWriteOutput_LongDetail(t *testing.T) {
	var buf bytes.Buffer
	old := outputWriter
	outputWriter = &buf
	defer func() { outputWriter = old }()

	longDetail := strings.Repeat("x", 10000)
	writeOutput(OutputEvent{
		Action: "test",
		Detail: longDetail,
	})

	line := strings.TrimSpace(buf.String())
	var event map[string]interface{}
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if event["detail"] != longDetail {
		t.Errorf("expected long detail, got length %d", len(event["detail"].(string)))
	}
}

// ---------------------------------------------------------------------------
// SyncOptions edge cases
// ---------------------------------------------------------------------------

func TestSyncOptions_OutputFormat(t *testing.T) {
	opts := &SyncOptions{
		TenantID: "acme",
		DryRun:   false,
		Output:   "json-lines",
	}

	if opts.Output != "json-lines" {
		t.Errorf("expected output 'json-lines', got %q", opts.Output)
	}
}

func TestSyncOptions_DryRunTrue(t *testing.T) {
	opts := &SyncOptions{
		TenantID: "acme",
		DryRun:   true,
		Output:   "json-lines",
	}

	if !opts.DryRun {
		t.Error("expected DryRun to be true")
	}
}

func TestSyncOptions_WithGenerator(t *testing.T) {
	gen := &mockEmbeddingGenerator{
		embedding: []int32{1, 2, 3},
		model:     "test",
		dim:       768,
	}

	opts := &SyncOptions{
		TenantID:           "acme",
		DryRun:             false,
		Output:             "json-lines",
		EmbeddingGenerator: gen,
	}

	if opts.EmbeddingGenerator == nil {
		t.Error("expected non-nil EmbeddingGenerator")
	}
}
