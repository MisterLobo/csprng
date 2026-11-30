package payments

// TKT-316i (S2) — venue integration proof for the webhook ingress SQL
// seam: public.webhook_endpoints + public.webhook_events round-trip,
// first-delivery/replay behavior, and the one-winner insert race, against
// pg15432/csprngtest (never 5432) via internal/testvenue drop-at-start,
// package identifier pinned at dispatch (F-DISPATCH-2 → csprngtest_316i).
//
// Skips loudly when CSPRNG_RLS_TEST_DATABASE_URL is unset or the venue is
// unreachable — never silent, never a 5432 fallback.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/testvenue"

	_ "github.com/jackc/pgx/v5/stdlib"
)

const webhookIngressVenuePackage = "316i"

func webhookIngressVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		t.Skipf("CSPRNG_RLS_TEST_DATABASE_URL not set — skipping the TKT-316i ingress venue proof; set it to the 15432 scratch DSN to run")
		return "", false
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		t.Fatalf("venue DSN is not a parseable postgres URL")
	}
	if parsed.Port() != "15432" {
		t.Fatalf("refusing venue: port %q is not 15432 — the scratch venue lives on port 15432 (never 5432)", parsed.Port())
	}
	probe, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open the venue: %v", err)
	}
	defer func() { _ = probe.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := probe.PingContext(ctx); err != nil {
		t.Skipf("pgtest venue unreachable (%s) — ingress venue proof NOT RUN; probe port 15432 before concluding the venue is down", webhookRedactDSN(base))
		return "", false
	}
	return base, true
}

func webhookIngressVenueDB(t *testing.T, ctx context.Context, scratchDSN string) *sql.DB {
	t.Helper()
	upBytes, err := os.ReadFile("../../migrations/000058_webhook_endpoints.up.sql")
	if err != nil {
		t.Fatalf("read 000058 up migration: %v", err)
	}
	downBytes, err := os.ReadFile("../../migrations/000058_webhook_endpoints.down.sql")
	if err != nil {
		t.Fatalf("read 000058 down migration: %v", err)
	}
	sqlDB, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, string(upBytes)); err != nil {
		_ = sqlDB.Close()
		t.Fatalf("apply 000058 up migration: %v", err)
	}
	t.Cleanup(func() {
		if _, err := sqlDB.ExecContext(context.Background(), string(downBytes)); err != nil {
			t.Errorf("apply 000058 down migration: %v", err)
		}
		_ = sqlDB.Close()
	})
	return sqlDB
}

const ingressVenueSecret = "whsec" + "_test_" + "316i_venue_vector"

func ingressVenueSign(ts int64, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(ingressVenueSecret))
	_, _ = mac.Write([]byte(fmt.Sprintf("%d.%s", ts, payload)))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestWebhookIngressVenueFirstDeliveryReplayAndRace(t *testing.T) {
	base, ok := webhookIngressVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, webhookIngressVenuePackage)
	db := webhookIngressVenueDB(t, ctx, scratchDSN)

	tid := uuid.New()
	hint := uuid.New()
	// Seed one tenant-lane endpoint row (in-envelope ciphertext: the
	// canned test fixture; production never stores plaintext here).
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin seed tx: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.is_b1_admin', 'true', true)`); err != nil {
		_ = tx.Rollback()
		t.Fatalf("arm B1 for seed: %v", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO public.webhook_endpoints
		(tenant_id, mode, type, whp_uuid, we_id, secret_ciphertext, kid, endpoint_hint, active_status)
		VALUES ($1, 'test', 'stripe', $2, 'we_test_316i_venue', $3, 'kid/test', 'hint-mask-only', 'test_only')`,
		tid, hint, []byte(ingressVenueSecret))
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("seed endpoint: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit seed: %v", err)
	}

	store, err := NewWebhookSQLStore(db)
	if err != nil {
		t.Fatal(err)
	}
	// in-envelope decrypt (APP_ENV=test semantics) + recording attribution
	attr := &recordingVenueAttribution{}
	ingress, err := NewWebhookIngress(store, TestPlainDecrypter{}, attr)
	if err != nil {
		t.Fatal(err)
	}

	deliver := func() WebhookIngressResponse {
		body := cannedEventBody("evt_test_316i_venue_1", "invoice.payment_succeeded")
		ts := time.Now().Unix()
		return ingress.Handle(ctx, WebhookIngressRequest{
			Lane:            WebhookLaneTenant,
			Hint:            "whp_" + hint.String(),
			RawBody:         body,
			StripeSignature: stripeSignatureHeader(ts, ingressVenueSign(ts, body)),
		})
	}

	// First delivery records the row and acks.
	if resp := deliver(); resp.StatusCode != 200 || string(resp.Body) != WebhookOKBody {
		t.Fatalf("first delivery: status=%d body=%q", resp.StatusCode, resp.Body)
	}
	// Replay no-ops.
	if resp := deliver(); resp.StatusCode != 200 || string(resp.Body) != WebhookOKBody {
		t.Fatalf("replay: status=%d body=%q", resp.StatusCode, resp.Body)
	}

	// RLS-honest readbacks: the probe runs under the service (B1) arm —
	// the same limb the ingress's hint resolver uses (absent context
	// sees zero rows by design; see the S1 isolation matrix).
	ledgerCount := func() int {
		t.Helper()
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			t.Fatalf("begin readback tx: %v", err)
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.ExecContext(ctx, `SELECT set_config('app.is_b1_admin', 'true', true)`); err != nil {
			t.Fatalf("arm B1 for readback: %v", err)
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM public.webhook_events WHERE event_id = 'evt_test_316i_venue_1'`).Scan(&n); err != nil {
			t.Fatalf("count ledger rows: %v", err)
		}
		return n
	}

	if n := ledgerCount(); n != 1 {
		t.Fatalf("ledger rows after first delivery + replay = %d, want exactly 1", n)
	}

	// The one-winner insert race: two concurrent deliveries of the same
	// event; exactly one row lands; both ack 200.
	var wg sync.WaitGroup
	results := make(chan WebhookIngressResponse, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- deliver()
		}()
	}
	wg.Wait()
	close(results)
	for resp := range results {
		if resp.StatusCode != 200 {
			t.Errorf("concurrent delivery: status=%d, want 200", resp.StatusCode)
		}
	}
	if n := ledgerCount(); n != 1 {
		t.Fatalf("ledger rows after concurrent deliveries = %d, want exactly 1 (one winner)", n)
	}

	// AC4 readback: deterministic order (service arm).
	readbackTx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("begin readback tx: %v", err)
	}
	defer func() { _ = readbackTx.Rollback() }()
	if _, err := readbackTx.ExecContext(ctx, `SELECT set_config('app.is_b1_admin', 'true', true)`); err != nil {
		t.Fatalf("arm B1 for readback: %v", err)
	}
	row := readbackTx.QueryRowContext(ctx, `SELECT event_id, mode, lane, event_type FROM public.webhook_events ORDER BY received_at, event_id`)
	var eventID, mode, lane, eventType string
	if err := row.Scan(&eventID, &mode, &lane, &eventType); err != nil {
		t.Fatalf("readback: %v", err)
	}
	if eventID != "evt_test_316i_venue_1" || mode != "test" || lane != "tenant" || eventType != "invoice.payment_succeeded" {
		t.Fatalf("readback = {%s %s %s %s}, want {evt_test_316i_venue_1 test tenant invoice.payment_succeeded}", eventID, mode, lane, eventType)
	}
	if len(attr.rows) < 2 {
		t.Fatalf("attribution receipts = %d, want >= 2 (one per decrypt at verify-time)", len(attr.rows))
	}
}

type recordingVenueAttribution struct {
	mu   sync.Mutex
	rows []IntegrationAttribution
}

func (a *recordingVenueAttribution) WriteIntegrationAttribution(_ context.Context, row IntegrationAttribution) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rows = append(a.rows, row)
	return nil
}
