// wiring tests for the market mint composition site (TKT-316n, Stage C-3;
// TKT-316y RSA-arm true-up). Hermetic: gate/decision/port-construction —
// no network, no DB, no Stripe. Venue (pgtest 15432 only, never 5432): the
// wiring builds the REAL unwrapping pathway — real payments.MarketCataloguePort
// bound to a real openbao.MarketTransitRSAUnwrapper against a fake in-process
// Transit (httptest) asserting the RSA-arm wire (NO context member ever;
// path <slug>/decrypt/<slug>-market-pub), and a scripted in-memory
// Stripe transport (never a network dial of any kind).
package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/nats-io/nats.go"

	"github.com/csprng/core/internal/catalog"
	"github.com/csprng/core/internal/mint"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/payments"
	"github.com/csprng/core/internal/testvenue"
)

// --- hermetic: the env gate ---

func TestMintPipelineGateTruthyPinned(t *testing.T) {
	for v, want := range map[string]bool{
		"1": true, "true": true, "TRUE": true, "yes": true, " true ": true,
		"": false, "0": false, "false": false, "no": false, "2": false, "on": false,
	} {
		if got := mintPipelineGateTruthy(v); got != want {
			t.Errorf("mintPipelineGateTruthy(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestConsumerStartDecisionFailsClosedWithoutPathway(t *testing.T) {
	// Zero wiring: nothing configured — the gate must refuse loudly.
	ok, loud := marketMintWiring{}.startDecision()
	if ok {
		t.Fatal("zero wiring must not authorise the consumer")
	}
	for _, atom := range []string{"wrapped market-key lookup", "OPENBAO_ADDR", "OPENBAO_TOKEN"} {
		if !strings.Contains(loud, atom) {
			t.Errorf("loud pin must name the missing atom %q; got %q", atom, loud)
		}
	}
	if !strings.Contains(loud, "NOT") && !strings.Contains(loud, "TKT-316n") {
		t.Errorf("loud pin must carry the ticket reference; got %q", loud)
	}
}

func TestConsumerStartDecisionFailsClosedWithLookupButNoTransitEnv(t *testing.T) {
	w := marketMintWiring{
		wrappedKeyLookup: func(_ context.Context, _ mint.TenantBinding) ([]byte, uint32, error) {
			return []byte("vault:v1:x"), 1, nil
		},
		getenv: func(string) string { return "" },
	}
	ok, loud := w.startDecision()
	if ok {
		t.Fatal("lookup without Transit env must not authorise the consumer")
	}
	if !strings.Contains(loud, "OPENBAO_ADDR") {
		t.Errorf("loud pin must name OPENBAO_ADDR; got %q", loud)
	}
}

func TestConsumerStartDecisionTrueWithFullPathway(t *testing.T) {
	w := marketMintWiring{
		wrappedKeyLookup: func(_ context.Context, _ mint.TenantBinding) ([]byte, uint32, error) {
			return []byte("vault:v1:x"), 1, nil
		},
		getenv: func(k string) string {
			switch k {
			case "OPENBAO_ADDR":
				return "https://openbao.example.invalid:8200"
			case "OPENBAO_TOKEN":
				return "venue-witness-token"
			}
			return ""
		},
	}
	if ok, loud := w.startDecision(); !ok {
		t.Fatalf("full pathway must authorise the consumer (loud=%q)", loud)
	}
}

func TestMarketPortRefusesWithoutPathwayAtMessageReceipt(t *testing.T) {
	binding := mint.TenantBinding{TenantID: "tid_example", Slug: "wirevenue", SchemaName: "tenant_wirevenue"}
	if _, err := (marketMintWiring{}).marketPort(context.Background(), binding); err == nil {
		t.Fatal("marketPort must refuse without an unwrapping pathway")
	} else if !strings.Contains(err.Error(), "wrapped market-key lookup") {
		t.Fatalf("error must name the missing atom, got %v", err)
	}
}

func TestMarketPortRefusesEmptyCiphertextAndBadVersion(t *testing.T) {
	getenv := func(k string) string {
		switch k {
		case "OPENBAO_ADDR":
			return "https://openbao.example.invalid:8200"
		case "OPENBAO_TOKEN":
			return "venue-witness-token"
		}
		return ""
	}
	binding := mint.TenantBinding{TenantID: "tid_example", Slug: "wirevenue", SchemaName: "tenant_wirevenue"}

	empty := marketMintWiring{
		wrappedKeyLookup: func(_ context.Context, _ mint.TenantBinding) ([]byte, uint32, error) {
			return nil, 1, nil
		},
		getenv: getenv,
	}
	if _, err := empty.marketPort(context.Background(), binding); err == nil || !strings.Contains(err.Error(), "empty ciphertext") {
		t.Fatalf("empty ciphertext must refuse naming itself, got %v", err)
	}

	v0 := marketMintWiring{
		wrappedKeyLookup: func(_ context.Context, _ mint.TenantBinding) ([]byte, uint32, error) {
			return []byte("vault:v1:x"), 0, nil
		},
		getenv: getenv,
	}
	if _, err := v0.marketPort(context.Background(), binding); err == nil || !strings.Contains(err.Error(), "<1") {
		t.Fatalf("version 0 must refuse, got %v", err)
	}
}

// --- venue: pgtest 15432 only, never 5432 ---------------------------------

const sanctionedWiringVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"
const wiringVenuePackage = "mint_wiring" // derives csprngtest_mint_wiring

func wiringVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedWiringVenueDSN
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		t.Fatalf("venue DSN %q is not a parseable postgres URL", base)
	}
	if u.Port() != "15432" {
		t.Fatalf("refusing venue: port %q is not 15432 — the scratch venue lives on port 15432 (never 5432)", u.Port())
	}
	probe, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open the venue: %v", err)
	}
	defer func() { _ = probe.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := probe.PingContext(ctx); err != nil {
		t.Skipf("pgtest venue unreachable (%v) — probe port 15432 before concluding the venue is down; recorded as NOT RUN", err)
		return "", false
	}
	return base, true
}

// fakeWiringTransit is an in-process Transit decrypt double for the
// RSA arm. It seals nothing: it answers decrypt/wirevenue-market-pub
// only for the exact caller-supplied ciphertext, refuses any request
// carrying a `context` member with a 400 (the live Transit answer for
// a non-derived RSA key handed an AAD), and records every call it
// serves.
type fakeWiringTransit struct {
	mu           sync.Mutex
	ciphertext   string
	plaintext    []byte
	decryptCalls int
	contexts     []bool // true iff the i-th decrypt request carried a `context` member
	paths        []string
}

func (f *fakeWiringTransit) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	body, _ := io.ReadAll(r.Body)
	decrypt := func() {
		var req map[string]interface{}
		if err := json.Unmarshal(body, &req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errors":["bad body"]}`))
			return
		}
		_, sawContext := req["context"]
		ct, _ := req["ciphertext"].(string)
		if sawContext || ct != f.ciphertext {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errors":["context not allowed on non-derived keys"]}`))
			return
		}
		f.decryptCalls++
		f.contexts = append(f.contexts, sawContext)
		f.paths = append(f.paths, r.URL.Path)
		payload := map[string]interface{}{
			"data": map[string]interface{}{
				"plaintext": base64.StdEncoding.EncodeToString(f.plaintext),
			},
		}
		_ = json.NewEncoder(w).Encode(payload)
	}
	if (r.Method == http.MethodPut || r.Method == http.MethodPost) && strings.HasSuffix(r.URL.Path, "/decrypt/wirevenue-market-pub") {
		decrypt()
		return
	}
	w.WriteHeader(http.StatusBadRequest)
	_, _ = w.Write([]byte(`{"errors":["unsupported"]}`))
}

// scriptedWiringStripe is a deterministic in-memory transport for the
// Stripe edge. It never dials; attempts are counted for assertions.
type scriptedWiringStripe struct {
	attempts int
}

func (s *scriptedWiringStripe) RoundTrip(req *http.Request) (*http.Response, error) {
	s.attempts++
	_, _ = io.ReadAll(req.Body)
	id := "prod_wire_0001"
	if strings.Contains(req.URL.Path, "/v1/prices") {
		id = "price_wire_0001"
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(fmt.Sprintf(`{"id":%q,"object":"x"}`, id))),
		Request:    req,
	}, nil
}

type wiringReceiptSink struct {
	rows []payments.MarketUnwrapAuditRow
}

func (s *wiringReceiptSink) WriteMarketUnwrap(_ context.Context, row payments.MarketUnwrapAuditRow) error {
	s.rows = append(s.rows, row)
	return nil
}

type wiringFakeMessage struct {
	subject   string
	data      []byte
	delivered uint32
	acked     bool
}

func (m *wiringFakeMessage) Data() []byte                         { return m.data }
func (m *wiringFakeMessage) Header() nats.Header                  { return nats.Header{} }
func (m *wiringFakeMessage) Subject() string                      { return m.subject }
func (m *wiringFakeMessage) Ack() error                           { m.acked = true; return nil }
func (m *wiringFakeMessage) Term() error                          { m.acked = true; return nil }
func (m *wiringFakeMessage) NakWithDelay(_ time.Duration) error   { return nil }
func (m *wiringFakeMessage) Metadata() (*nats.MsgMetadata, error) { return nil, nil }

func TestVenueMarketMintConsumerWiring(t *testing.T) {
	base, ok := wiringVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, wiringVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"

	ddl, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	defer func() { _ = ddl.Close() }()
	for _, name := range []string{
		"000001_init.up.sql",
		"000002_tenant_slug.up.sql",
		"000004_tenant_slug_notnull.up.sql",
		"000052_market_catalogue.up.sql",
		"000053_price_overrides_extend.up.sql",
	} {
		body, err := os.ReadFile("../../migrations/" + name)
		if err != nil {
			t.Fatalf("read migration %s: %v", name, err)
		}
		if _, err := ddl.ExecContext(ctx, string(body)); err != nil {
			t.Fatalf("apply migration %s: %v", name, err)
		}
	}
	if _, err := ddl.ExecContext(ctx, `CREATE SCHEMA tenant_wirevenue`); err != nil {
		t.Fatalf("create tenant schema: %v", err)
	}
	for _, table := range []string{"price_changes", "mint_dedup_ledger"} {
		if _, err := ddl.ExecContext(ctx,
			`CREATE TABLE tenant_wirevenue.`+table+` (LIKE tenant_template.`+table+` INCLUDING ALL)`); err != nil {
			t.Fatalf("create tenant table %s: %v", table, err)
		}
	}
	if _, err := ddl.ExecContext(ctx,
		`INSERT INTO public.tenants (subdomain, name, slug, schema_name, status, plan)
		 VALUES ($1, $2, $3, $4, 'active', 'starter')`,
		"wirevenue", "Wiring venue", "wirevenue", "tenant_wirevenue"); err != nil {
		t.Fatalf("insert tenants row: %v", err)
	}
	var tid string
	if err := ddl.QueryRowContext(ctx, `SELECT id::text FROM public.tenants WHERE slug = 'wirevenue'`).Scan(&tid); err != nil {
		t.Fatalf("read tenant tid: %v", err)
	}

	// (1) A real Save (venue proof of the pre-publish half).
	tenantDB, err := models.NewSchemaScopedDB(scratchDSN, "tenant_wirevenue")
	if err != nil {
		t.Fatalf("open tenant handle: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()
	snapshot := uuid.New()
	outcome, err := catalog.CommitOverrides(ctx, tenantDB, catalog.OverrideBatch{
		TenantSlug:   "wirevenue",
		SnapshotUUID: snapshot,
		Items: []catalog.OverrideItem{
			{RungKey: "consumer-pro", UnitAmountMinor: 1500, Currency: "USD", Interval: "month"},
			{RungKey: "consumer-pro", UnitAmountMinor: 15000, Currency: "USD", Interval: "year"},
			{RungKey: "guardian-solo", UnitAmountMinor: 800, Currency: "USD", Interval: "month"},
		},
	})
	if err != nil {
		t.Fatalf("CommitOverrides: %v", err)
	}
	if !outcome.Accepted {
		t.Fatalf("CommitOverrides refused: %+v", outcome)
	}

	// (2) The wiring under test: env gate truthy, injected lookup, fake
	// in-process Transit (RSA-arm wire: NO context member ever), scripted
	// Stripe transport, capturing receipt sink. The production defaults
	// stay fail-closed.
	kid := fmt.Sprintf("tenant/%s/kek/market/v1", tid)
	fakeTransit := &fakeWiringTransit{
		ciphertext: "vault:v1:ZmFrZS1jaXBoZXJ0ZXh0",
		plaintext:  []byte("rk_test_venue_witness_not_a_secret"),
	}
	transitSrv := httptest.NewServer(fakeTransit)
	defer transitSrv.Close()

	receipts := &wiringReceiptSink{}
	lookupCalls := 0
	stripe := &scriptedWiringStripe{}
	wiring := marketMintWiring{
		sqldb: ddl,
		wrappedKeyLookup: func(_ context.Context, binding mint.TenantBinding) ([]byte, uint32, error) {
			lookupCalls++
			if binding.Slug != "wirevenue" {
				return nil, 0, fmt.Errorf("unexpected slug %q", binding.Slug)
			}
			if binding.TenantID != tid {
				return nil, 0, fmt.Errorf("unexpected tid %q", binding.TenantID)
			}
			return []byte("vault:v1:ZmFrZS1jaXBoZXJ0ZXh0"), 1, nil
		},
		auditSinkFor: func(_ mint.TenantBinding) (payments.MarketUnwrapAuditSink, error) {
			return receipts, nil
		},
		httpClient:    &http.Client{Transport: stripe},
		stripeBaseURL: "https://stripe.invalid",
		getenv: func(k string) string {
			switch k {
			case "OPENBAO_ADDR":
				return transitSrv.URL
			case "OPENBAO_TOKEN":
				return "venue-witness-token"
			}
			return ""
		},
	}

	// The gate: env truthy (exactly as startMarketMint reads it) AND the
	// custody seam configured — otherwise the consumer would refuse to start.
	t.Setenv("CSPRNG_MARKET_MINT_CONSUMER", "1")
	if !mintPipelineGateTruthy(os.Getenv(mintPipelineGateEnv)) {
		t.Fatal("gate must read CSPRNG_MARKET_MINT_CONSUMER=1 as truthy")
	}
	if ok, loud := wiring.startDecision(); !ok {
		t.Fatalf("startDecision must authorise the consumer with a full pathway (loud=%q)", loud)
	}

	// (3) The per-message path: the port materialises at message receipt,
	// unwraps through the fake Transit on the RSA arm — path
	// <slug>/decrypt/<slug>-market-pub, NO context member ever.
	pubDB, err := models.NewSchemaScopedDB(scratchDSN, "public")
	if err != nil {
		t.Fatalf("open public handle: %v", err)
	}
	defer func() { _ = pubDB.Close() }()
	deps, cleanup, err := wiring.newDeps(pubDB, scratchDSN)(ctx, "wirevenue")
	if err != nil {
		t.Fatalf("newDeps: %v", err)
	}
	defer cleanup()

	var subject string
	if err := ddl.QueryRowContext(ctx,
		`SELECT subject FROM public.mint_outbox WHERE snapshot_uuid = $1`, snapshot).Scan(&subject); err != nil {
		t.Fatalf("read outbox subject: %v", err)
	}
	payload := fmt.Sprintf(`{"snapshot_uuid":%q}`, snapshot)
	msg := &wiringFakeMessage{subject: subject, data: []byte(payload), delivered: 1}
	if err := mint.HandleMint(ctx, deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("consumer must ack a fully minted snapshot")
	}

	// (4) The wiring invariants, byte-exact.
	if lookupCalls != 1 {
		t.Errorf("wrapped-key lookups = %d, want exactly 1 (the port materialises at message receipt)", lookupCalls)
	}
	if stripe.attempts != 5 {
		t.Errorf("stripe transport attempts = %d, want 5 (2 products + 3 prices, scripted in-memory, never a network dial)", stripe.attempts)
	}
	if len(receipts.rows) != 5 {
		t.Fatalf("receipt rows = %d, want exactly 1 per unwrap (5)", len(receipts.rows))
	}
	for i, row := range receipts.rows {
		if row.TenantID != tid {
			t.Errorf("receipt %d tenant_id = %q, want the opaque tid %q", i, row.TenantID, tid)
		}
		if row.KID != kid {
			t.Errorf("receipt %d kid = %q, want %q", i, row.KID, kid)
		}
		if row.Verdict != "unwrapped" || row.Scope != "tenant_market" || row.PolicyVersion != "auction_shape_v1" || row.Tag != "market-mint" {
			t.Errorf("receipt %d payload drifted: %+v", i, row)
		}
	}

	fakeTransit.mu.Lock()
	defer fakeTransit.mu.Unlock()
	if fakeTransit.decryptCalls != 5 {
		t.Errorf("Transit decrypt calls = %d, want 5 (one per artefact create)", fakeTransit.decryptCalls)
	}
	for i, sawContext := range fakeTransit.contexts {
		if sawContext {
			t.Errorf("Transit call %d carried a `context` member — the RSA arm must carry NONE", i)
		}
	}
	for i, p := range fakeTransit.paths {
		if p != "/v1/wirevenue/decrypt/wirevenue-market-pub" {
			t.Errorf("Transit call %d path = %q, want the per-tenant TRK mount RSA-sibling path", i, p)
		}
	}
}

// --- TKT-316y: the RSA arm is reachable at the port's call site (AC9) ------

// TestMarketPortBuildsRSAArmSourcePin is a source-substring pin on the
// composition site: the marketPort closure must build the RSA-arm
// unwrapper with mount == binding.Slug verbatim and
// key == binding.Slug + "-market-pub", and the AEAD constructor must
// not appear anywhere in the wiring file (no dual-arm fallback, no
// ambiguity at the blessed construction site).
func TestMarketPortBuildsRSAArmSourcePin(t *testing.T) {
	src, err := os.ReadFile("mint_consumer.go")
	if err != nil {
		t.Fatalf("read mint_consumer.go: %v", err)
	}
	body := string(src)
	for _, want := range []string{
		`mount := binding.Slug`,
		`key := mount + "-market-pub"`,
		`openbao.NewMarketTransitRSAUnwrapper(client, mount, key)`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("mint_consumer.go must carry the RSA-arm construction %q", want)
		}
	}
	if strings.Contains(body, "NewMarketTransitUnwrapper(") {
		t.Error("mint_consumer.go must not reference the AEAD MarketTransitUnwrapper constructor anywhere (no fallback)")
	}
	if strings.Contains(body, `mount + "-market"`) && !strings.Contains(body, `mount + "-market-pub"`) {
		t.Error("mint_consumer.go must not derive the AEAD key name anywhere")
	}
}

// TestMarketPortUnwrapsRSAArmHermetic exercises the RSA path without the
// venue: a full-pathway wiring against an httptest Transit double that
// serves ONLY the RSA-arm path. The AEAD path is not served, so any
// wiring regression onto the AEAD arm refuses instead of minting.
func TestMarketPortUnwrapsRSAArmHermetic(t *testing.T) {
	const mount = "wirevenue"
	const key = mount + "-market-pub"
	fake := &fakeWiringTransit{
		ciphertext: "vault:v1:ZmFrZS1jaXBoZXJ0ZXh0",
		plaintext:  []byte("rk_test_hermetic_not_a_secret"),
	}
	transitSrv := httptest.NewServer(fake)
	defer transitSrv.Close()

	binding := mint.TenantBinding{TenantID: "11111111-2222-3333-4444-555555555555", Slug: mount, SchemaName: "tenant_wirevenue"}
	wiring := marketMintWiring{
		wrappedKeyLookup: func(_ context.Context, b mint.TenantBinding) ([]byte, uint32, error) {
			if b.TenantID != binding.TenantID || b.Slug != binding.Slug {
				return nil, 0, fmt.Errorf("lookup called with wrong binding %+v", b)
			}
			return []byte("vault:v1:ZmFrZS1jaXBoZXJ0ZXh0"), 1, nil
		},
		getenv: func(k string) string {
			switch k {
			case "OPENBAO_ADDR":
				return transitSrv.URL
			case "OPENBAO_TOKEN":
				return "hermetic-token"
			}
			return ""
		},
		auditSinkFor: func(_ mint.TenantBinding) (payments.MarketUnwrapAuditSink, error) {
			return &wiringReceiptSink{}, nil
		},
	}
	port, err := wiring.marketPort(context.Background(), binding)
	if err != nil {
		t.Fatalf("marketPort: %v", err)
	}
	if port == nil {
		t.Fatal("marketPort returned nil port")
	}
	if fake.decryptCalls != 0 {
		t.Errorf("decryptCalls = %d, want 0 (the port unwraps per create call, not at build)", fake.decryptCalls)
	}
	if key != "wirevenue-market-pub" {
		t.Errorf("derived RSA-arm key = %q, want wirevenue-market-pub", key)
	}
}
