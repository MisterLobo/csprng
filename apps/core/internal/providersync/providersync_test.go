package providersync

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Fakes (hermetic — no infra, no venue)
// ---------------------------------------------------------------------------

type fakeProviderStore struct {
	providers map[uuid.UUID]*ProviderInfo
	err       error
}

func (f *fakeProviderStore) GetProvider(_ context.Context, _ string, id uuid.UUID) (*ProviderInfo, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.providers[id], nil
}

type fakeGenerator struct {
	result *EmbeddingResult
	err    error
	calls  int
}

func (f *fakeGenerator) Generate(_ context.Context, _ string) (*EmbeddingResult, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.result, nil
}

type fakePersist struct {
	records [][]EmbeddingItem
	err     error
}

func (f *fakePersist) call(_ context.Context, _ string, items []EmbeddingItem) (int, int, error) {
	if f.err != nil {
		return 0, 0, f.err
	}
	f.records = append(f.records, items)
	return len(items), 0, nil
}

type fakeGraph struct {
	vertices  int
	edges     int
	vertexErr error
	edgeErr   error
}

func (f *fakeGraph) InsertVertex(_ context.Context, _, _ string, _ map[string]interface{}) error {
	if f.vertexErr != nil {
		return f.vertexErr
	}
	f.vertices++
	return nil
}

func (f *fakeGraph) InsertEdge(_ context.Context, _, _, _, _, _ string, _ map[string]interface{}) error {
	if f.edgeErr != nil {
		return f.edgeErr
	}
	f.edges++
	return nil
}

type fakeAgeChecker struct{ err error }

func (f *fakeAgeChecker) CheckAge(_ context.Context) error { return f.err }

type fakeGraphPrepare struct {
	calls int
	err   error
}

func (f *fakeGraphPrepare) PrepareGraph(_ context.Context, _ string) error {
	f.calls++
	return f.err
}

type fakeOutbox struct {
	rows       []OutboxRow
	processed  map[uuid.UUID]bool
	failures   map[uuid.UUID]int32
	deadLetter map[uuid.UUID]bool
}

func newFakeOutbox(rows ...OutboxRow) *fakeOutbox {
	return &fakeOutbox{
		rows:       rows,
		processed:  map[uuid.UUID]bool{},
		failures:   map[uuid.UUID]int32{},
		deadLetter: map[uuid.UUID]bool{},
	}
}

func (f *fakeOutbox) ListPending(_ context.Context, _ string, _ int) ([]OutboxRow, error) {
	var out []OutboxRow
	for _, r := range f.rows {
		if !f.processed[r.ID] && !f.deadLetter[r.ID] {
			r.Attempts = f.failures[r.ID]
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeOutbox) MarkProcessed(_ context.Context, id uuid.UUID) error {
	f.processed[id] = true
	return nil
}

func (f *fakeOutbox) RecordFailure(_ context.Context, id uuid.UUID, attempts int32, _ string, deadLetter bool) error {
	f.failures[id] = attempts
	if deadLetter {
		f.deadLetter[id] = true
		f.processed[id] = true
	}
	return nil
}

func testProviderID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse("11111111-1111-4111-8111-111111111111")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func activeProvider(t *testing.T) *ProviderInfo {
	t.Helper()
	orgID := "org-1"
	return &ProviderInfo{ID: testProviderID(t), OrgID: &orgID, DisplayName: "Alice", Status: "active"}
}

func goodGenerator() *fakeGenerator {
	vec := make([]int32, 768)
	for i := range vec {
		vec[i] = int32(i % 100)
	}
	return &fakeGenerator{result: &EmbeddingResult{Embedding: vec, ModelVersion: "m1", ModelDimension: 768}}
}

func baseDeps(t *testing.T) (Deps, *fakePersist, *fakeGraph) {
	t.Helper()
	persist := &fakePersist{}
	graph := &fakeGraph{}
	deps := Deps{
		TenantID:     "acme",
		Providers:    &fakeProviderStore{providers: map[uuid.UUID]*ProviderInfo{testProviderID(t): activeProvider(t)}},
		Generator:    goodGenerator(),
		Persist:      persist.call,
		Graph:        graph,
		AgeChecker:   &fakeAgeChecker{},
		GraphPrepare: &fakeGraphPrepare{},
		Outbox:       newFakeOutbox(),
	}
	return deps, persist, graph
}

func TestSyncProviderActiveSyncsBothLegs(t *testing.T) {
	ctx := context.Background()
	deps, persist, graph := baseDeps(t)

	if err := SyncProvider(ctx, deps, "acme", testProviderID(t)); err != nil {
		t.Fatalf("SyncProvider: %v", err)
	}
	if graph.vertices != 1 || graph.edges != 1 {
		t.Fatalf("expected 1 vertex + 1 edge, got %d vertices %d edges", graph.vertices, graph.edges)
	}
	if len(persist.records) != 1 || len(persist.records[0]) != 1 {
		t.Fatalf("expected one persist call with one item, got %d calls", len(persist.records))
	}
	item := persist.records[0][0]
	if item.ProviderID != testProviderID(t) || len(item.Vector) != 768 || item.ModelVersion != "m1" {
		t.Fatalf("unexpected persisted item: %+v", item)
	}
	if item.Vector[42] != 42 {
		t.Fatalf("int32→float32 conversion wrong at [42]: %v", item.Vector[42])
	}
}

func TestSyncProviderRerunIsIdempotent(t *testing.T) {
	ctx := context.Background()
	deps, _, graph := baseDeps(t)
	for i := 0; i < 2; i++ {
		if err := SyncProvider(ctx, deps, "acme", testProviderID(t)); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
	}
	if graph.vertices != 2 {
		t.Fatalf("expected 2 vertex upserts across reruns, got %d", graph.vertices)
	}
}

func TestSyncProviderSkipsNonActive(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		p    *ProviderInfo
	}{
		{"pending", &ProviderInfo{ID: testProviderID(t), DisplayName: "Alice", Status: "pending"}},
		{"suspended", &ProviderInfo{ID: testProviderID(t), DisplayName: "Alice", Status: "suspended"}},
		{"missing", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps, _, graph := baseDeps(t)
			deps.Providers = &fakeProviderStore{providers: map[uuid.UUID]*ProviderInfo{}}
			if tc.p != nil {
				deps.Providers.(*fakeProviderStore).providers[testProviderID(t)] = tc.p
			}
			if err := SyncProvider(ctx, deps, "acme", testProviderID(t)); !errors.Is(err, ErrProviderNotActive) {
				t.Fatalf("expected ErrProviderNotActive, got %v", err)
			}
			if graph.vertices != 0 || graph.edges != 0 {
				t.Fatalf("non-active provider must not write graph: %+v", graph)
			}
		})
	}
}

func TestSyncProviderEmbeddingFailureStillSyncsGraph(t *testing.T) {
	ctx := context.Background()
	deps, _, graph := baseDeps(t)
	deps.Generator = &fakeGenerator{err: errors.New("embedding service down")}

	if err := SyncProvider(ctx, deps, "acme", testProviderID(t)); err != nil {
		t.Fatalf("embedding failure must not fail the sync: %v", err)
	}
	if graph.vertices != 1 {
		t.Fatalf("graph leg must still run, vertices=%d", graph.vertices)
	}
}

// TKT-340: an authentication failure is not a skip. SyncEmbedding must
// return the ErrEmbeddingAuth error (consumer nack/retry/term) while a
// generic generate error still skips-and-logs with a nil error.
func TestSyncEmbeddingPropagatesAuthError(t *testing.T) {
	ctx := context.Background()
	p := ProviderInfo{ID: testProviderID(t), DisplayName: "Alice Tutor", Status: "active"}

	t.Run("auth error propagates", func(t *testing.T) {
		deps, _, _ := baseDeps(t)
		deps.Generator = &fakeGenerator{err: ErrEmbeddingAuth}
		outcome, err := SyncEmbedding(ctx, deps, "acme", p)
		if !errors.Is(err, ErrEmbeddingAuth) {
			t.Fatalf("err = %v, want ErrEmbeddingAuth", err)
		}
		if outcome.Skipped {
			t.Fatal("auth failure must not report Skipped")
		}
	})

	t.Run("generic error still skips", func(t *testing.T) {
		deps, _, _ := baseDeps(t)
		deps.Generator = &fakeGenerator{err: errors.New("embedding service down")}
		outcome, err := SyncEmbedding(ctx, deps, "acme", p)
		if err != nil {
			t.Fatalf("generic generate error must skip, not fail: %v", err)
		}
		if !outcome.Skipped {
			t.Fatal("generic generate error must report Skipped")
		}
	})

	t.Run("nil generator still skips (truly unconfigured)", func(t *testing.T) {
		deps, _, _ := baseDeps(t)
		deps.Generator = nil
		outcome, err := SyncEmbedding(ctx, deps, "acme", p)
		if err != nil {
			t.Fatalf("nil generator must skip, not fail: %v", err)
		}
		if !outcome.Skipped || outcome.SkipDetail != "embedding service not configured" {
			t.Fatalf("outcome = %+v, want skipped not-configured", outcome)
		}
	})
}
