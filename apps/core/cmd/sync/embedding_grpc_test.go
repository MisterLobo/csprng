package main

// TKT-391 hermetic fixtures for the embedding gRPC transport (no live
// venue, no 5432 mutation): a fake searchv1.EmbeddingServiceClient proves
// the RPC is called with the display name in SubjectTags, the bearer is
// attached, the response vector/model map to an EmbeddingItem, and an
// Unauthenticated reply is an auth error rather than a silent skip.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/csprng/core/internal/authz"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/providersync"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// fakeEmbeddingServiceClient is the in-process EmbedQuery seam. It records
// every request's subject tags and outgoing bearer, and returns either a
// canned response or a canned error. No network, no service, no credentials.
type fakeEmbeddingServiceClient struct {
	mu      sync.Mutex
	calls   []*searchv1.EmbedQueryRequest
	bearers []string
	resp    *searchv1.EmbedQueryResponse
	err     error
}

func (f *fakeEmbeddingServiceClient) EmbedQuery(ctx context.Context, in *searchv1.EmbedQueryRequest, _ ...grpc.CallOption) (*searchv1.EmbedQueryResponse, error) {
	md, _ := metadata.FromOutgoingContext(ctx)
	bearer := ""
	if vals := md.Get("authorization"); len(vals) > 0 {
		bearer = vals[0]
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, in)
	f.bearers = append(f.bearers, bearer)
	return f.resp, f.err
}

// snapshot returns the embedded subject tags and the authorization headers
// in call order.
func (f *fakeEmbeddingServiceClient) snapshot() ([]string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tags := make([]string, 0, len(f.calls))
	for _, c := range f.calls {
		if env := c.GetEnvelope(); env != nil {
			tags = append(tags, env.GetSubjectTags()...)
		}
	}
	return tags, append([]string(nil), f.bearers...)
}

func staticBearer(token string) func(context.Context) (string, error) {
	return func(context.Context) (string, error) { return token, nil }
}

func grpcResponse(model string, vec []float32) *searchv1.EmbedQueryResponse {
	return &searchv1.EmbedQueryResponse{Embedding: vec, ModelVersion: model}
}

func grpcGoodVector(model string) *searchv1.EmbedQueryResponse {
	vec := make([]float32, embeddingDimension)
	for i := range vec {
		vec[i] = float32(i%100) / 100.0
	}
	return grpcResponse(model, vec)
}

// capturePersist is the Persist seam that records the EmbeddingItems the
// embedding leg hands to storage.
type capturePersist struct {
	items []providersync.EmbeddingItem
}

func (c *capturePersist) persist(_ context.Context, _ string, items []providersync.EmbeddingItem) (int, int, error) {
	c.items = append(c.items, items...)
	return len(items), 0, nil
}

// ---------------------------------------------------------------------------
// The CLI embedding leg drives the RPC, not HTTP
// ---------------------------------------------------------------------------

func TestSyncEmbeddings_GRPCSeamEndToEnd(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()
	st.updateAffects[testProviderA] = 1
	st.updateAffects[testProviderB] = 1

	fake := &fakeEmbeddingServiceClient{resp: grpcGoodVector("grpc-model@sha")}
	gen := &providersync.GRPCEmbeddingGenerator{Client: fake, TokenProvider: staticBearer("unit-token")}
	opts := &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st), EmbeddingGenerator: gen}

	if err := syncEmbeddings(context.Background(), opts); err != nil {
		t.Fatalf("syncEmbeddings: %v", err)
	}

	// One EmbedQuery per provider, carrying the display name as the sole
	// subject tag and an authorization bearer on the outgoing context.
	tags, bearers := fake.snapshot()
	if want := []string{"Alice", "Bob"}; len(tags) != len(want) {
		t.Fatalf("subject tags = %v, want %v", tags, want)
	} else {
		for i := range want {
			if tags[i] != want[i] {
				t.Errorf("subject tag[%d] = %q, want %q", i, tags[i], want[i])
			}
		}
	}
	if len(bearers) != 2 {
		t.Fatalf("EmbedQuery called %d times, want 2", len(bearers))
	}
	for i, b := range bearers {
		if b != "Bearer unit-token" {
			t.Errorf("call[%d] authorization = %q, want a bearer", i, b)
		}
	}

	events := parseEvents(t, buf)
	if len(events) != 3 {
		t.Fatalf("expected 2 provider lines + summary, got %d: %v", len(events), events)
	}
	for _, e := range events[:2] {
		if e["status"] != statusOK {
			t.Errorf("expected ok, got %v", e["status"])
		}
		if !strings.Contains(fmt.Sprint(e["detail"]), "grpc-model@sha") {
			t.Errorf("detail should name the gRPC model: %v", e["detail"])
		}
	}
	if execs := st.snapshotExecs(); len(execs) != 2 {
		t.Errorf("expected 2 embedding upserts, got %v", execs)
	}
}

func TestSyncEmbeddings_GRPCUnauthenticatedIsError(t *testing.T) {
	buf := captureOutput(t)
	st := newFakeSyncState()
	st.providers = twoProviders()

	fake := &fakeEmbeddingServiceClient{err: status.Error(codes.Unauthenticated, "denied")}
	gen := &providersync.GRPCEmbeddingGenerator{Client: fake, TokenProvider: staticBearer("unit-token")}
	opts := &SyncOptions{TenantID: "acme", DB: newFakeSyncDB(t, st), EmbeddingGenerator: gen}

	if err := syncEmbeddings(context.Background(), opts); err == nil {
		t.Fatal("Unauthenticated must surface as an error, not a silent skip")
	}
	for _, e := range parseEvents(t, buf)[:2] {
		if e["status"] != statusError {
			t.Errorf("expected error, got %v", e["status"])
		}
		if !strings.Contains(fmt.Sprint(e["detail"]), "auth") {
			t.Errorf("detail should name the auth failure: %v", e["detail"])
		}
	}
	if s := summaryOf(t, buf); s["error"].(float64) != 2 {
		t.Errorf("unexpected summary: %v", s)
	}
	if execs := st.snapshotExecs(); len(execs) != 0 {
		t.Errorf("no upserts expected on auth failure, got %v", execs)
	}
}

// ---------------------------------------------------------------------------
// Response → EmbeddingItem mapping and auth-error identity
// ---------------------------------------------------------------------------

func TestGRPCGeneratorMapsResponseToEmbeddingItem(t *testing.T) {
	// maxAbs = 1.0 → int8 quantization maps +1 to 127, -1 to -127, 0 to 0.
	vec := make([]float32, embeddingDimension)
	vec[0], vec[1] = 1.0, -1.0
	fake := &fakeEmbeddingServiceClient{resp: grpcResponse("grpc-model@sha", vec)}
	gen := &providersync.GRPCEmbeddingGenerator{Client: fake, TokenProvider: staticBearer("unit-token")}
	cap := &capturePersist{}
	p := providersync.ProviderInfo{ID: mustUUID(t, testProviderA), DisplayName: "Alice"}

	out, err := providersync.SyncEmbedding(context.Background(), providersync.Deps{
		Generator: gen,
		Persist:   cap.persist,
	}, "acme", p)
	if err != nil {
		t.Fatalf("SyncEmbedding: %v", err)
	}
	if out.Skipped {
		t.Fatal("a successful RPC response must not be skipped")
	}
	if out.ModelVersion != "grpc-model@sha" || out.ModelDimension != embeddingDimension {
		t.Errorf("outcome = %+v", out)
	}
	if len(cap.items) != 1 {
		t.Fatalf("persisted %d items, want 1", len(cap.items))
	}
	item := cap.items[0]
	if item.ProviderID != p.ID {
		t.Errorf("provider id = %s, want %s", item.ProviderID, p.ID)
	}
	if item.ModelVersion != "grpc-model@sha" {
		t.Errorf("model version = %q", item.ModelVersion)
	}
	if len(item.Vector) != embeddingDimension {
		t.Fatalf("vector len = %d, want %d", len(item.Vector), embeddingDimension)
	}
	if item.Vector[0] != 127 || item.Vector[1] != -127 || item.Vector[2] != 0 {
		t.Errorf("quantized vector head = %v, want [127 -127 0]", item.Vector[:3])
	}
	tags, bearers := fake.snapshot()
	if len(tags) != 1 || tags[0] != "Alice" {
		t.Errorf("subject tags = %v, want [Alice]", tags)
	}
	if len(bearers) != 1 || bearers[0] != "Bearer unit-token" {
		t.Errorf("bearers = %v, want one bearer", bearers)
	}
}

func TestGRPCGeneratorUnauthenticatedIsAuthError(t *testing.T) {
	fake := &fakeEmbeddingServiceClient{err: status.Error(codes.Unauthenticated, "denied")}
	gen := &providersync.GRPCEmbeddingGenerator{Client: fake, TokenProvider: staticBearer("unit-token")}
	cap := &capturePersist{}
	p := providersync.ProviderInfo{ID: mustUUID(t, testProviderA), DisplayName: "Alice"}

	_, err := providersync.SyncEmbedding(context.Background(), providersync.Deps{
		Generator: gen,
		Persist:   cap.persist,
	}, "acme", p)
	if !errors.Is(err, providersync.ErrEmbeddingAuth) {
		t.Fatalf("error = %v, want ErrEmbeddingAuth", err)
	}
	if len(cap.items) != 0 {
		t.Errorf("auth failure must not persist, got %d items", len(cap.items))
	}
}

// ---------------------------------------------------------------------------
// CLI-side client + token provider
// ---------------------------------------------------------------------------

func TestNewEmbeddingServiceGRPCClient_EmptyTarget(t *testing.T) {
	if _, _, err := newEmbeddingServiceGRPCClient("  "); err == nil {
		t.Fatal("expected an error for an empty gRPC target")
	}
}

func TestCLIMintConfig_TransitRefused(t *testing.T) {
	t.Setenv("CSPRNG_MINT_TRANSIT", "1")
	if _, err := cliMintConfig(); err == nil || !strings.Contains(err.Error(), "CSPRNG_MINT_TRANSIT") {
		t.Fatalf("expected a loud Transit refusal, got %v", err)
	}
}

func TestCLIMintConfig_FromEnv(t *testing.T) {
	t.Setenv("CSPRNG_MINT_TRANSIT", "")
	t.Setenv("CSPRNG_JWT_ISSUER", "iss-unit")
	t.Setenv("CSPRNG_JWT_AUDIENCE", "aud-unit")
	t.Setenv("CSPRNG_JWT_KID", "kid-unit")
	t.Setenv("CSPRNG_JWT_SECRET", "secret-unit")

	cfg, err := cliMintConfig()
	if err != nil {
		t.Fatalf("cliMintConfig: %v", err)
	}
	if cfg.Issuer != "iss-unit" || cfg.Audience != "aud-unit" || cfg.Kid != "kid-unit" {
		t.Fatalf("mint identity fields: issuer=%q audience=%q kid=%q", cfg.Issuer, cfg.Audience, cfg.Kid)
	}
	if string(cfg.Secret) != "secret-unit" {
		t.Fatal("secret was not read from the environment")
	}
	// The configured mint actually produces a bearer (never logged).
	token, err := authz.MintCoreJWT(embeddingServiceSubject, "", []string{string(authz.RoleB1PlatformAdmin)}, cfg)
	if err != nil || token == "" {
		t.Fatalf("mint produced no token (err=%v)", err)
	}
}

func TestNewGRPCEmbeddingGenerator_LazyDialAndBearer(t *testing.T) {
	t.Setenv("CSPRNG_MINT_TRANSIT", "")
	t.Setenv("CSPRNG_JWT_SECRET", "unit-secret")

	// 127.0.0.1:1 is unreachable; construction must still succeed (lazy dial).
	gen, closeConn, err := newGRPCEmbeddingGenerator(context.Background(), "127.0.0.1:1")
	if err != nil {
		t.Fatalf("newGRPCEmbeddingGenerator on an unreachable target: %v", err)
	}
	defer closeConn()

	g, ok := gen.(*providersync.GRPCEmbeddingGenerator)
	if !ok {
		t.Fatalf("generator type = %T, want *providersync.GRPCEmbeddingGenerator", gen)
	}
	fake := &fakeEmbeddingServiceClient{resp: grpcGoodVector("m")}
	g.Client = fake

	if _, err := g.Generate(context.Background(), "Alice"); err != nil {
		t.Fatalf("Generate with fake client: %v", err)
	}
	_, bearers := fake.snapshot()
	if len(bearers) != 1 || !strings.HasPrefix(bearers[0], "Bearer ") {
		t.Fatalf("outgoing authorization is not a minted bearer (got %d header(s))", len(bearers))
	}
}
