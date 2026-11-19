// TKT-316i (S2.5) — gRPC-seam wiring proof for the webhook ingress on
// core :50051: the service registers, refuses uniformly when no seams
// are wired, and — with test seams injected and the 000058 migration
// applied at the pg15432 scratch venue (never 5432) — records exactly
// one ledger row per first delivery and no-ops a replay. Skips loudly
// when CSPRNG_RLS_TEST_DATABASE_URL is unset.
package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/csprng/core/internal/payments"
	"github.com/csprng/core/internal/testvenue"

	_ "github.com/jackc/pgx/v5/stdlib"

	webhookv1 "github.com/csprng/core/internal/grpc/pb/csprng/webhook/v1"
)

const webhookGRPCVenuePackage = "316i-grpc"

const wiringSecret = "whsec" + "_test_" + "316i_grpc_vector"

func grpcVenueDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		t.Skipf("CSPRNG_RLS_TEST_DATABASE_URL not set — skipping the TKT-316i gRPC venue proof; set it to the 15432 scratch DSN")
		return "", false
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Port() != "15432" {
		t.Fatalf("refusing venue: port is not 15432 (never 5432)")
	}
	return base, true
}

func grpcApplyMigration(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	up, err := os.ReadFile("../../migrations/000058_webhook_endpoints.up.sql")
	if err != nil {
		t.Fatalf("read 000058 up: %v", err)
	}
	down, err := os.ReadFile("../../migrations/000058_webhook_endpoints.down.sql")
	if err != nil {
		t.Fatalf("read 000058 down: %v", err)
	}
	if _, err := db.ExecContext(ctx, string(up)); err != nil {
		t.Fatalf("apply 000058 up: %v", err)
	}
	t.Cleanup(func() {
		defer func() { _ = db.Close() }()
		if _, err := db.ExecContext(context.Background(), string(down)); err != nil {
			t.Errorf("apply 000058 down: %v", err)
		}
	})
}

func grpcSign(ts int64, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(wiringSecret))
	_, _ = mac.Write([]byte(fmt.Sprintf("%d.%s", ts, payload)))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestWebhookIngressGRPCFailsClosedWithoutSeams(t *testing.T) {
	// No seams wired: the handler refuses every delivery with the
	// byte-identical uniform refusal class — never a panic, never a
	// 200, never a zero-length envelope.
	srv := &WebhookIngressGRPCServer{} // Ingress nil
	req := &webhookv1.HandleStripeWebhookIngressRequest{
		Lane:                  "tenant",
		Hint:                  "whp_" + "11111111-1111-1111-1111-111111111111",
		RawBody:               []byte(`{"id":"evt_test_1","type":"invoice.payment_succeeded"}`),
		StripeSignatureHeader: "t=1,v1=aaa",
	}
	rep, err := srv.HandleStripeWebhookIngress(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, int32(payments.UniformRefusalStatusCode), rep.GetStatusCode())
	require.Equal(t, []byte(payments.UniformRefusalBody), rep.GetBody())
	require.Equal(t, payments.WebhookContentType, rep.GetContentType())

	// Garbage envelope (no fields) still refuses with identical bytes.
	rep2, err := srv.HandleStripeWebhookIngress(context.Background(), &webhookv1.HandleStripeWebhookIngressRequest{})
	require.NoError(t, err)
	require.Equal(t, int32(payments.UniformRefusalStatusCode), rep2.GetStatusCode())
	require.Equal(t, rep.GetBody(), rep2.GetBody())
	_ = bytes.MinRead
}

func TestWebhookIngressGRPCVenueFirstDeliveryReplayNoOp(t *testing.T) {
	base, ok := grpcVenueDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, webhookGRPCVenuePackage)
	sqlDB, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	grpcApplyMigration(t, ctx, sqlDB)

	tid, hint := uuid.New(), uuid.New()
	{
		tx, err := sqlDB.BeginTx(ctx, nil)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `SELECT set_config('app.is_b1_admin', 'true', true)`)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `INSERT INTO public.webhook_endpoints
			(tenant_id, mode, type, whp_uuid, we_id, secret_ciphertext, kid, endpoint_hint, active_status)
			VALUES ($1, 'test', 'stripe', $2, 'we_test_316i_grpc', $3, 'kid/test', 'hint-mask-only', 'test_only')`,
			tid, hint, []byte(wiringSecret))
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
	}

	decrypter := payments.TestPlainDecrypter{}
	sink := &recordingAttribution{}
	ingress, err := payments.NewWebhookIngress(mustWebhookSQLStore(t, sqlDB), decrypter, sink)
	require.NoError(t, err)
	srv := &WebhookIngressGRPCServer{Ingress: ingress}

	payload := []byte(`{"id":"evt_316i_grpc_first","type":"invoice.payment_succeeded"}`)
	ts := time.Now().Unix()
	hintWithPrefix := "whp_" + hint.String()
	good := func() *webhookv1.HandleStripeWebhookIngressRequest {
		return &webhookv1.HandleStripeWebhookIngressRequest{
			Lane:                  "tenant",
			Hint:                  hintWithPrefix,
			RawBody:               payload,
			StripeSignatureHeader: fmt.Sprintf("t=%d,v1=%s", ts, grpcSign(ts, payload)),
		}
	}
	first, err := srv.HandleStripeWebhookIngress(ctx, good())
	require.NoError(t, err)
	require.Equal(t, int32(200), first.GetStatusCode())
	second, err := srv.HandleStripeWebhookIngress(ctx, good())
	require.NoError(t, err)
	require.Equal(t, int32(200), second.GetStatusCode())

	// Exactly one ledger row for the first delivery; read back under the arm.
	tx, err := sqlDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `SELECT set_config('app.current_tenant', $1, true)`, tid.String())
	require.NoError(t, err)
	var count int
	require.NoError(t, tx.QueryRowContext(ctx,
		`SELECT count(*) FROM public.webhook_events WHERE event_id = 'evt_316i_grpc_first' AND lane = 'tenant'`).Scan(&count))
	require.NoError(t, tx.Rollback())
	require.Equal(t, 1, count)

	// AC6: forced attribution sink failure refuses; no 200, no ledger row.
	sink.err = fmt.Errorf("test: forced sink failure")
	payload3 := []byte(`{"id":"evt_316i_grpc_sinkfail","type":"invoice.payment_succeeded"}`)
	ts3 := time.Now().Unix()
	third, err := srv.HandleStripeWebhookIngress(ctx, &webhookv1.HandleStripeWebhookIngressRequest{
		Lane:                  "tenant",
		Hint:                  hintWithPrefix,
		RawBody:               payload3,
		StripeSignatureHeader: fmt.Sprintf("t=%d,v1=%s", ts3, grpcSign(ts3, payload3)),
	})
	require.NoError(t, err)
	require.Equal(t, int32(payments.UniformRefusalStatusCode), third.GetStatusCode())
	require.Equal(t, []byte(payments.UniformRefusalBody), third.GetBody())
	tx3, err := sqlDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	_, err = tx3.ExecContext(ctx, `SELECT set_config('app.current_tenant', $1, true)`, tid.String())
	require.NoError(t, err)
	var count3 int
	require.NoError(t, tx3.QueryRowContext(ctx,
		`SELECT count(*) FROM public.webhook_events WHERE event_id = 'evt_316i_grpc_sinkfail'`).Scan(&count3))
	require.NoError(t, tx3.Rollback())
	require.Zero(t, count3)
}

type recordingAttribution struct {
	rows []payments.IntegrationAttribution
	err  error
}

func (r *recordingAttribution) WriteIntegrationAttribution(_ context.Context, row payments.IntegrationAttribution) error {
	if r.err != nil {
		return r.err
	}
	r.rows = append(r.rows, row)
	return nil
}

func mustWebhookSQLStore(t *testing.T, db *sql.DB) *payments.WebhookSQLStore {
	t.Helper()
	s, err := payments.NewWebhookSQLStore(db)
	require.NoError(t, err)
	return s
}
