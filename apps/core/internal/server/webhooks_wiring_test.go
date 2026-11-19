package server

// TKT-316i (S2) — wiring proof for the Stripe Webhooks ingress on core's
// mesh-internal HTTP port: POST /api/v1/webhooks/stripe/<whp_uuid> is
// registered, fails closed when seams are absent, and — with test seams
// injected and the 000058 migration applied to the pg15432 scratch venue
// (never 5432) — records exactly one ledger row per first delivery and
// no-ops a replay. Skips loudly when CSPRNG_RLS_TEST_DATABASE_URL is unset.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/payments"
	"github.com/csprng/core/internal/testvenue"

	_ "github.com/jackc/pgx/v5/stdlib"
)

const webhookWiringVenuePackage = "316i"

const wiringVenueSecret = "whsec" + "_test_" + "316i_wiring_vector"

func wiringVenueDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		t.Skipf("CSPRNG_RLS_TEST_DATABASE_URL not set — skipping the TKT-316i wiring venue proof; set it to the 15432 scratch DSN to run")
		return "", false
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Port() != "15432" {
		t.Fatalf("refusing venue: port is not 15432 (never 5432)")
	}
	probe, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open venue: %v", err)
	}
	defer func() { _ = probe.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := probe.PingContext(ctx); err != nil {
		t.Skipf("pgtest venue unreachable (%v) — wiring venue proof NOT RUN; probe port 15432", err)
		return "", false
	}
	return base, true
}

func wiringApplyMigration(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	up, err := os.ReadFile("../../migrations/000058_webhook_endpoints.up.sql")
	if err != nil {
		t.Fatalf("read 000058 up: %v", err)
	}
	if _, err := db.ExecContext(ctx, string(up)); err != nil {
		t.Fatalf("apply 000058 up: %v", err)
	}
}

func wiringSign(secret string, ts int64, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(fmt.Sprintf("%d.%s", ts, payload)))
	return hex.EncodeToString(mac.Sum(nil))
}

type recordingAttributionSink struct {
	mu   sync.Mutex
	rows []payments.IntegrationAttribution
	err  error
}

func (s *recordingAttributionSink) WriteIntegrationAttribution(_ context.Context, row payments.IntegrationAttribution) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.rows = append(s.rows, row)
	return nil
}

func waitForWebhookHTTP(t *testing.T, addr string) {
	t.Helper()
	require.True(t, waitForTCP(addr, 8*time.Second), "core HTTP server did not start in time")
}

func TestWebhookIngressRouteFailsClosedWithoutSeams(t *testing.T) {
	httpPort := freePort(t)
	grpcPort := freePort(t)
	t.Setenv("PORT", httpPort)
	t.Setenv("GRPC_PORT", grpcPort)
	cfg := config.LoadConfig()
	// No webhook seams injected; DB unreachable (no DATABASE_URL set in
	// this test) → the route must answer the uniform refusal class.
	deps := Deps{
		Checkers:           []HealthChecker{okChecker("postgres")},
		SignalAssertionKey: []byte("0123456789abcdef0123456789abcdef"),
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunWithDeps(ctx, cfg, deps)
	}()
	httpAddr := "127.0.0.1:" + httpPort
	waitForWebhookHTTP(t, httpAddr)

	resp, err := http.Post(
		"http://"+httpAddr+"/api/v1/webhooks/stripe/whp_"+"11111111-1111-1111-1111-111111111111",
		"application/json",
		bytes.NewReader([]byte(`{"id":"evt_test_failclosed_1","type":"invoice.payment_succeeded"}`)),
	)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	if resp.StatusCode != payments.UniformRefusalStatusCode || string(body) != payments.UniformRefusalBody {
		t.Fatalf("fail-closed route: status=%d body=%q — not the uniform refusal class", resp.StatusCode, body)
	}
	cancel()
	waitDone(t, done, 20*time.Second, "RunWithDeps did not stop after ctx cancel")
}

func TestWebhookIngressRouteVenueFirstDeliveryAndReplay(t *testing.T) {
	base, ok := wiringVenueDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, webhookWiringVenuePackage)

	vdb, err := sql.Open("pgx", scratchDSN)
	require.NoError(t, err)
	defer func() { _ = vdb.Close() }()
	wiringApplyMigration(t, ctx, vdb)

	hint := "22222222-2222-4222-8222-222222222222"
	tid := "33333333-3333-4333-8333-333333333333"
	// Seed one tenant-lane endpoint row (in-envelope test fixture).
	tx, err := vdb.BeginTx(ctx, nil)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `SELECT set_config('app.is_b1_admin', 'true', true)`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `INSERT INTO public.webhook_endpoints
		(tenant_id, mode, type, whp_uuid, we_id, secret_ciphertext, kid, endpoint_hint, active_status)
		VALUES ($1, 'test', 'stripe', $2, 'we_test_316i_wiring', $3, 'kid/test', 'hint-mask-only', 'test_only')`,
		tid, hint, []byte(wiringVenueSecret))
	require.NoError(t, err)
	require.NoError(t, tx.Commit())

	httpPort := freePort(t)
	grpcPort := freePort(t)
	t.Setenv("PORT", httpPort)
	t.Setenv("GRPC_PORT", grpcPort)
	t.Setenv("DATABASE_URL", scratchDSN)
	cfg := config.LoadConfig()
	attribution := &recordingAttributionSink{}
	deps := Deps{
		Checkers:               []HealthChecker{okChecker("postgres")},
		SignalAssertionKey:     []byte("0123456789abcdef0123456789abcdef"),
		WebhookDecrypter:       payments.TestPlainDecrypter{},
		WebhookAttributionSink: attribution,
	}

	serveCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunWithDeps(serveCtx, cfg, deps)
	}()
	httpAddr := "127.0.0.1:" + httpPort
	waitForWebhookHTTP(t, httpAddr)

	client := &http.Client{Timeout: 5 * time.Second}
	eventBody := []byte(`{"id":"evt_test_316i_wiring_1","type":"invoice.payment_succeeded"}`)
	deliver := func() (int, []byte) {
		ts := time.Now().Unix()
		req, err := http.NewRequest("POST", "http://"+httpAddr+"/api/v1/webhooks/stripe/whp_"+hint, bytes.NewReader(eventBody))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Webhook-Lane", "tenant")
		req.Header.Set("Stripe-Signature", fmt.Sprintf("t=%d,v1=%s", ts, wiringSign(wiringVenueSecret, ts, eventBody)))
		resp, err := client.Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return resp.StatusCode, body
	}

	code, body := deliver()
	if code != 200 || string(body) != payments.WebhookOKBody {
		t.Fatalf("first delivery: status=%d body=%q, want 200 %q", code, body, payments.WebhookOKBody)
	}
	code, body = deliver()
	if code != 200 || string(body) != payments.WebhookOKBody {
		t.Fatalf("replay: status=%d body=%q, want 200 %q", code, body, payments.WebhookOKBody)
	}

	// Exactly one ledger row; deterministic readback (service arm).
	rtx, err := vdb.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	require.NoError(t, err)
	defer func() { _ = rtx.Rollback() }()
	_, err = rtx.ExecContext(ctx, `SELECT set_config('app.is_b1_admin', 'true', true)`)
	require.NoError(t, err)
	var n int
	require.NoError(t, rtx.QueryRowContext(ctx, `SELECT count(*) FROM public.webhook_events`).Scan(&n))
	if n != 1 {
		t.Fatalf("ledger rows after first delivery + replay = %d, want exactly 1", n)
	}
	var eventID, mode, lane, eventType string
	require.NoError(t, rtx.QueryRowContext(ctx, `SELECT event_id, mode, lane, event_type FROM public.webhook_events ORDER BY received_at, event_id`).Scan(&eventID, &mode, &lane, &eventType))
	if eventID != "evt_test_316i_wiring_1" || mode != "test" || lane != "tenant" || eventType != "invoice.payment_succeeded" {
		t.Fatalf("readback = {%s %s %s %s}", eventID, mode, lane, eventType)
	}

	// Garbage delivery: byte-identical uniform refusal class.
	badReq, err := http.NewRequest("POST", "http://"+httpAddr+"/api/v1/webhooks/stripe/whp_"+hint, bytes.NewReader(eventBody))
	require.NoError(t, err)
	badReq.Header.Set("Content-Type", "application/json")
	badReq.Header.Set("X-Webhook-Lane", "tenant")
	badReq.Header.Set("Stripe-Signature", "t=1,v1=deadbeef")
	badResp, err := client.Do(badReq)
	require.NoError(t, err)
	defer func() { _ = badResp.Body.Close() }()
	badBody, err := io.ReadAll(badResp.Body)
	require.NoError(t, err)
	if badResp.StatusCode != payments.UniformRefusalStatusCode || string(badBody) != payments.UniformRefusalBody {
		t.Fatalf("garbage delivery: status=%d body=%q — not the uniform refusal class", badResp.StatusCode, badBody)
	}

	// Receipts: one per verify-time decrypt that passes HMAC — the
	// first delivery and the replay. The garbage delivery fails HMAC
	// before attribution, so it leaves no receipt.
	attribution.mu.Lock()
	if len(attribution.rows) != 2 {
		t.Fatalf("attribution receipts = %d, want 2 (first delivery + replay)", len(attribution.rows))
	}
	attribution.mu.Unlock()

	cancel()
	waitDone(t, done, 20*time.Second, "RunWithDeps did not stop after ctx cancel")
}

func TestWebhookIngressRouteVenueSinkFailureRefuses(t *testing.T) { // AC6, full stack
	base, ok := wiringVenueDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, webhookWiringVenuePackage)

	vdb, err := sql.Open("pgx", scratchDSN)
	require.NoError(t, err)
	defer func() { _ = vdb.Close() }()
	wiringApplyMigration(t, ctx, vdb)

	hint := "44444444-4444-4444-8444-444444444444"
	tid := "55555555-5555-4555-8555-555555555555"
	tx, err := vdb.BeginTx(ctx, nil)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `SELECT set_config('app.is_b1_admin', 'true', true)`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `INSERT INTO public.webhook_endpoints
		(tenant_id, mode, type, whp_uuid, we_id, secret_ciphertext, kid, endpoint_hint, active_status)
		VALUES ($1, 'test', 'stripe', $2, 'we_test_316i_wiring2', $3, 'kid/test', 'hint-mask-only', 'test_only')`,
		tid, hint, []byte(wiringVenueSecret))
	require.NoError(t, err)
	require.NoError(t, tx.Commit())

	httpPort := freePort(t)
	grpcPort := freePort(t)
	t.Setenv("PORT", httpPort)
	t.Setenv("GRPC_PORT", grpcPort)
	t.Setenv("DATABASE_URL", scratchDSN)
	cfg := config.LoadConfig()
	deps := Deps{
		Checkers:               []HealthChecker{okChecker("postgres")},
		SignalAssertionKey:     []byte("0123456789abcdef0123456789abcdef"),
		WebhookDecrypter:       payments.TestPlainDecrypter{},
		WebhookAttributionSink: &recordingAttributionSink{err: fmt.Errorf("audit: sink down (fault injected)")},
	}

	serveCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunWithDeps(serveCtx, cfg, deps)
	}()
	httpAddr := "127.0.0.1:" + httpPort
	waitForWebhookHTTP(t, httpAddr)

	eventBody := []byte(`{"id":"evt_test_316i_wiring_sink_1","type":"invoice.payment_succeeded"}`)
	ts := time.Now().Unix()
	req, err := http.NewRequest("POST", "http://"+httpAddr+"/api/v1/webhooks/stripe/whp_"+hint, bytes.NewReader(eventBody))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Webhook-Lane", "tenant")
	req.Header.Set("Stripe-Signature", fmt.Sprintf("t=%d,v1=%s", ts, wiringSign(wiringVenueSecret, ts, eventBody)))
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	if resp.StatusCode != payments.UniformRefusalStatusCode || string(body) != payments.UniformRefusalBody {
		t.Fatalf("sink-failure delivery: status=%d body=%q — not the uniform refusal class", resp.StatusCode, body)
	}

	rtx, err := vdb.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	require.NoError(t, err)
	defer func() { _ = rtx.Rollback() }()
	_, err = rtx.ExecContext(ctx, `SELECT set_config('app.is_b1_admin', 'true', true)`)
	require.NoError(t, err)
	var n int
	require.NoError(t, rtx.QueryRowContext(ctx, `SELECT count(*) FROM public.webhook_events`).Scan(&n))
	if n != 0 {
		t.Fatalf("ledger rows after sink failure = %d, want 0 (no 200, no dedup row)", n)
	}

	cancel()
	waitDone(t, done, 20*time.Second, "RunWithDeps did not stop after ctx cancel")
}
