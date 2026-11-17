// tenant_unwrap_op receipt tests (TKT-316n, M-UnwrapClass, security
// ruling 2026-11-17): exactly one signed row per unwrap call, the
// pinned payload only, mask-only, and the fail-closed receipt-before-wire
// law — a receipt that cannot be written never lets the Stripe call out.
// Hermetic: no network, no Transit, no Stripe (scripted transport +
// fakeAuditDB + fakeTransitSigner).
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/payments"
)

const (
	unwrapTestTid  = "tid_316nQ7mZ4vN8pL2sT5wY1uA6bC9dE3fG"
	unwrapTestKID  = "tenant/" + unwrapTestTid + "/kek/market/v1"
	unwrapWrongKID = "tenant/" + unwrapTestTid + "/kek/stripe/v1"
)

func unwrapTestRow() payments.MarketUnwrapAuditRow {
	return payments.MarketUnwrapAuditRow{
		TenantID:      unwrapTestTid,
		Tag:           "market-mint",
		KID:           unwrapTestKID,
		PolicyVersion: "auction_shape_v1",
		Verdict:       TenantUnwrapVerdictUnwrapped,
		Scope:         "tenant_market",
	}
}

func unwrapTestLogger(t *testing.T) (*SQLAuditLogger, *fakeAuditState) {
	t.Helper()
	db, st := openFakeAuditDB(t)
	tr := newFakeTransitSigner(0x5A)
	return &SQLAuditLogger{db: db, transit: tr, slug: "acme"}, st
}

func TestTenantUnwrapOpEmitsExactlyOneRowPinnedPayload(t *testing.T) {
	ctx := context.Background()
	logger, st := unwrapTestLogger(t)
	sink := TenantUnwrapAuditSink{Logger: logger}

	if err := sink.WriteMarketUnwrap(ctx, unwrapTestRow()); err != nil {
		t.Fatalf("WriteMarketUnwrap: %v", err)
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.records) != 1 {
		t.Fatalf("rows = %d, want exactly 1 per unwrap call", len(st.records))
	}
	for _, row := range st.records {
		if got, _ := row.cols[colAction].(string); got != ActionTenantUnwrapOp {
			t.Errorf("action = %q, want %q", got, ActionTenantUnwrapOp)
		}
		if got, _ := row.cols[colOutcome].(string); got != "success" {
			t.Errorf("outcome = %q, want success for verdict=unwrapped", got)
		}
		if got, _ := row.cols[colResourceType].(string); got != "tenant_market" {
			t.Errorf("resource_type = %q, want tenant_market", got)
		}
		if got, _ := row.cols[colResourceID].(string); got != unwrapTestKID {
			t.Errorf("resource_id = %q, want the full kid", got)
		}
		mdRaw, _ := row.cols[colMetadata].([]byte)
		var md map[string]interface{}
		if err := json.Unmarshal(mdRaw, &md); err != nil {
			t.Fatalf("metadata not JSON: %v", err)
		}
		want := map[string]interface{}{
			"tenant_id":      unwrapTestTid,
			"kid":            unwrapTestKID,
			"verdict":        "unwrapped",
			"scope":          "tenant_market",
			"policy_version": "auction_shape_v1",
			"tag":            "market-mint",
		}
		if len(md) != len(want) {
			t.Fatalf("metadata keys = %v, want exactly the pinned payload %v", keysOf(md), keysOf(want))
		}
		for k, v := range want {
			if md[k] != v {
				t.Errorf("metadata[%q] = %v, want %v", k, md[k], v)
			}
		}
	}
}

func keysOf(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func TestTenantUnwrapOpRefusalVerdictMapsFailedOutcome(t *testing.T) {
	ctx := context.Background()
	logger, st := unwrapTestLogger(t)
	sink := TenantUnwrapAuditSink{Logger: logger}

	row := unwrapTestRow()
	row.Verdict = TenantUnwrapVerdictUnwrapRefused
	if err := sink.WriteMarketUnwrap(ctx, row); err != nil {
		t.Fatalf("WriteMarketUnwrap: %v", err)
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.records) != 1 {
		t.Fatalf("rows = %d, want 1", len(st.records))
	}
	for _, row := range st.records {
		if got, _ := row.cols[colOutcome].(string); got != "failed" {
			t.Errorf("outcome = %q, want failed for verdict=unwrap-refused", got)
		}
	}
}

func TestTenantUnwrapOpRefusesPinnedPayloadViolations(t *testing.T) {
	violations := map[string]func(*payments.MarketUnwrapAuditRow){
		"empty tenant_id":      func(r *payments.MarketUnwrapAuditRow) { r.TenantID = "" },
		"slug-whitespace tid":  func(r *payments.MarketUnwrapAuditRow) { r.TenantID = " " + unwrapTestTid },
		"bad kid grammar":      func(r *payments.MarketUnwrapAuditRow) { r.KID = unwrapWrongKID },
		"version zero refused": func(r *payments.MarketUnwrapAuditRow) { r.KID = "tenant/" + unwrapTestTid + "/kek/market/v0" },
		"empty kid segment":    func(r *payments.MarketUnwrapAuditRow) { r.KID = "tenant//kek/market/v1" },
		"verdict outside set":  func(r *payments.MarketUnwrapAuditRow) { r.Verdict = "unwrap_pending" },
		"scope outside set":    func(r *payments.MarketUnwrapAuditRow) { r.Scope = "tenant_stripe" },
		"policy drift":         func(r *payments.MarketUnwrapAuditRow) { r.PolicyVersion = "auction_shape_v2" },
		"tag outside set":      func(r *payments.MarketUnwrapAuditRow) { r.Tag = "market-purge" },
	}
	for name, mutate := range violations {
		t.Run(name, func(t *testing.T) {
			logger, st := unwrapTestLogger(t)
			sink := TenantUnwrapAuditSink{Logger: logger}
			row := unwrapTestRow()
			mutate(&row)
			if err := sink.WriteMarketUnwrap(context.Background(), row); err == nil {
				t.Fatal("WriteMarketUnwrap must refuse a pinned-payload violation")
			}
			st.mu.Lock()
			defer st.mu.Unlock()
			if len(st.records) != 0 {
				t.Fatalf("rows = %d, want 0 — a violation emits nothing", len(st.records))
			}
		})
	}
}

// failingAuditLogger fails every Log call — the receipt-failure seam.
type failingAuditLogger struct{ calls int32 }

func (f *failingAuditLogger) Log(_ context.Context, _ string, _ Actor, _ Resource, _ ...Option) error {
	atomic.AddInt32(&f.calls, 1)
	return errors.New("audit: receipt sink down")
}
func (f *failingAuditLogger) Verify(_ context.Context, _ uuid.UUID) (bool, error) {
	return false, errors.New("audit: receipt sink down")
}

func TestTenantUnwrapOpReceiptFailureRefusesUnwrapBeforeWire(t *testing.T) {
	ctx := context.Background()
	transport := &scriptedUnwrapTransport{handler: func(_ *http.Request) (int, string) {
		return 200, `{"id":"prod_unreachable","object":"product"}`
	}}
	port, err := payments.NewMarketCataloguePort(payments.MarketCatalogueConfig{
		AccountRef:       "mint-test",
		TenantID:         unwrapTestTid,
		MarketKeyVersion: 1,
		WrappedMarketKey: []byte("vault:v1:ZmFrZS1jaXBoZXJ0ZXh0"),
		PolicyVersion:    "auction_shape_v1",
		Unwrap:           staticMarketUnwrapper{plaintext: []byte("rk_test_not_a_secret")},
		UnwrapAudit:      TenantUnwrapAuditSink{Logger: &failingAuditLogger{}},
		HTTPClient:       &http.Client{Transport: transport},
	})
	if err != nil {
		t.Fatalf("NewMarketCataloguePort: %v", err)
	}
	_, err = port.CreateProduct(ctx, payments.MarketProductRequest{Name: "free", IdempotencyKey: "market.mint/v1:00000000-0000-4000-8000-000000000001:product:free"})
	if err == nil {
		t.Fatal("CreateProduct must refuse when the receipt cannot be written")
	}
	if transport.attempts != 0 {
		t.Fatalf("transport attempts = %d, want 0 — no wire call without a receipt", transport.attempts)
	}
}

func TestTenantUnwrapOpConsumerSideExactlyOneRowPerCall(t *testing.T) {
	ctx := context.Background()
	logger, st := unwrapTestLogger(t)
	transport := &scriptedUnwrapTransport{handler: func(req *http.Request) (int, string) {
		if strings.Contains(req.URL.Path, "/v1/products") {
			return 200, `{"id":"prod_receipt_pin","object":"product"}`
		}
		return 200, `{"id":"price_receipt_pin","object":"price"}`
	}}
	port, err := payments.NewMarketCataloguePort(payments.MarketCatalogueConfig{
		AccountRef:       "mint-test",
		TenantID:         unwrapTestTid,
		MarketKeyVersion: 1,
		WrappedMarketKey: []byte("vault:v1:ZmFrZS1jaXBoZXJ0ZXh0"),
		PolicyVersion:    "auction_shape_v1",
		Unwrap:           staticMarketUnwrapper{plaintext: []byte("rk_test_not_a_secret")},
		UnwrapAudit:      TenantUnwrapAuditSink{Logger: logger},
		HTTPClient:       &http.Client{Transport: transport},
	})
	if err != nil {
		t.Fatalf("NewMarketCataloguePort: %v", err)
	}
	if _, err := port.CreateProduct(ctx, payments.MarketProductRequest{Name: "consumer-pro", IdempotencyKey: "market.mint/v1:00000000-0000-4000-8000-000000000001:product:consumer-pro"}); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.records) != 1 {
		t.Fatalf("rows = %d, want exactly 1 per unwrap call", len(st.records))
	}
	for _, row := range st.records {
		if got, _ := row.cols[colAction].(string); got != ActionTenantUnwrapOp {
			t.Errorf("action = %q, want %q", got, ActionTenantUnwrapOp)
		}
		mdRaw, _ := row.cols[colMetadata].([]byte)
		var md map[string]interface{}
		if err := json.Unmarshal(mdRaw, &md); err != nil {
			t.Fatalf("metadata not JSON: %v", err)
		}
		if md["verdict"] != "unwrapped" || md["scope"] != "tenant_market" || md["policy_version"] != "auction_shape_v1" {
			t.Errorf("pinned payload drifted: %v", md)
		}
		if md["kid"] != unwrapTestKID || md["tag"] != "market-mint" || md["tenant_id"] != unwrapTestTid {
			t.Errorf("pinned payload drifted: %v", md)
		}
	}
}

// scriptedUnwrapTransport is a deterministic in-memory transport — never a network dial.
type scriptedUnwrapTransport struct {
	handler  func(*http.Request) (int, string)
	attempts int
}

func (s *scriptedUnwrapTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	s.attempts++
	_, _ = io.ReadAll(req.Body)
	status, body := s.handler(req)
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d", status),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

// staticMarketUnwrapper serves a fixed plaintext — in-test only, never in a prod binary path.
type staticMarketUnwrapper struct{ plaintext []byte }

func (s staticMarketUnwrapper) UnwrapMarketKey(_ context.Context, _ string, _ []byte) ([]byte, error) {
	return append([]byte(nil), s.plaintext...), nil
}
