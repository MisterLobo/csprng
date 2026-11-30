// TKT-316y — mint consumer in-walk tenant-status lookup fixtures.
//
// The subject-slug lookup at HandleMint step 2 is a routing / liveness
// gate (the subject is introspected from NATS and authority is the
// public.mint_outbox binding), NOT an admission / no-oracle door. It must
// admit the canonical in-walk status set, not just `active`. These tests
// prove that hermetically: no venue, no network, no Stripe.
//
//   - the canonical set is pinned against journey's assertion set;
//   - the exact SQL Bun renders uses status IN (...) over that set and
//     retains deleted_at IS NULL;
//   - every admitted status resolves a binding and mint proceeds, while
//     terminal / deleted rows resolve to nil (generic refusal, no mint);
//   - the refusal log carries no new PII (slug was already logged; no
//     kid / ct / plaintext / tenant-id field is added).
package mint

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/tenantstatus"
)

// journeyAssertionStatuses is the canonical set at
// internal/server/journey_grpc.go:450 (the authenticated slug-bound
// assertion door). The mint routing gate mirrors it so a retry-affordance
// row (e.g. provisioning_failed) is mintable. Duplicated here on purpose:
// the parity pin is what catches a drift in either place.
var journeyAssertionStatuses = []string{
	string(tenantstatus.StatusActive),             // "active"
	string(tenantstatus.StatusPendingAccept),      // "pending_accept"
	string(tenantstatus.StatusWizardInProgress),   // "wizard_in_progress"
	string(tenantstatus.StatusProvisioning),       // "provisioning"
	string(tenantstatus.StatusPending),            // "pending"
	string(tenantstatus.StatusProvisioningFailed), // "provisioning_failed"
	string(tenantstatus.StatusWaitForPayment),     // "waiting_for_payment"
	string(tenantstatus.StatusPastDue),            // "past_due"
	string(tenantstatus.StatusPaymentFailed),      // "payment_failed"
}

var terminalTenantStatuses = []string{
	string(tenantstatus.StatusSuspended),
	string(tenantstatus.StatusDeleted),
	string(tenantstatus.StatusAbandoned),
	"unknown_status",
}

func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

func totalRefusals(r *refusalCapture) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.tuples)
}

// TestMintLiveTenantStatusesMirrorsJourney pins the in-walk set to the
// canonical journey assertion set by value (order-independent).
func TestMintLiveTenantStatusesMirrorsJourney(t *testing.T) {
	got := sortedCopy(mintLiveTenantStatuses)
	want := sortedCopy(journeyAssertionStatuses)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("mintLiveTenantStatuses = %v, want journey assertion set %v", got, want)
	}
	set := map[string]bool{}
	for _, s := range mintLiveTenantStatuses {
		set[s] = true
	}
	for _, s := range terminalTenantStatuses {
		if set[s] {
			t.Errorf("mintLiveTenantStatuses must not admit terminal status %q", s)
		}
	}
}

// mintRenderDB renders Bun SQL against no live connection — the same
// DB-free pattern the booking store uses to pin an IN-list expansion.
func mintRenderDB(t *testing.T) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = sqldb.Close() })
	return bun.NewDB(sqldb, pgdialect.New())
}

// TestTenantBySlugSQLAdmitsInWalkExcludesTerminal renders the exact
// statement the production reader sends and asserts the vocabulary crossed
// the boundary as a bound IN list (bun.List), not as a hardcoded literal.
func TestTenantBySlugSQLAdmitsInWalkExcludesTerminal(t *testing.T) {
	db := mintRenderDB(t)
	buf, err := db.NewRaw(tenantBySlugSQL, tenantBySlugArgs("ggwp")...).AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("render tenantBySlugSQL: %v", err)
	}
	rendered := string(buf)

	if !strings.Contains(rendered, "status IN (") {
		t.Errorf("query lost the IN list (still active-only?): %s", rendered)
	}
	if strings.Contains(rendered, "status = 'active'") {
		t.Errorf("query still hardcodes the active-only predicate: %s", rendered)
	}
	if !strings.Contains(rendered, "deleted_at IS NULL") {
		t.Errorf("query lost the deleted_at IS NULL guard: %s", rendered)
	}
	if strings.Contains(rendered, `["`) {
		t.Errorf("query rendered a JSON array literal (missing bun.List): %s", rendered)
	}
	for _, status := range journeyAssertionStatuses {
		if !strings.Contains(rendered, "'"+status+"'") {
			t.Errorf("rendered SQL does not bind admitted status %q: %s", status, rendered)
		}
	}
	for _, status := range terminalTenantStatuses {
		if strings.Contains(rendered, "'"+status+"'") {
			t.Errorf("rendered SQL binds terminal status %q: %s", status, rendered)
		}
	}
	if !strings.Contains(rendered, "'ggwp'") {
		t.Errorf("rendered SQL does not bind the subject slug: %s", rendered)
	}
}

// statusAwarePublicReader applies the same membership predicate the SQL
// reader enforces, so the consumer's admit/refuse behavior is testable
// without a venue. The SQL render test above is what proves the real
// statement carries the identical set.
type statusAwarePublicReader struct {
	status    string
	deletedAt bool
	binding   *TenantBinding
	outbox    *OutboxBinding
	lookedUp  []string
}

func (s *statusAwarePublicReader) LookupTenantBySlug(_ context.Context, slug string) (*TenantBinding, error) {
	s.lookedUp = append(s.lookedUp, slug)
	if s.deletedAt {
		return nil, nil
	}
	for _, admitted := range mintLiveTenantStatuses {
		if s.status == admitted {
			return s.binding, nil
		}
	}
	return nil, nil
}

func (s *statusAwarePublicReader) LookupMintOutbox(_ context.Context, _ uuid.UUID) (*OutboxBinding, error) {
	return s.outbox, nil
}

// TestHandleMintInWalkStatusesAdmitOrRefuse drives every admitted status
// through HandleMint (binding resolves, mint proceeds) and every terminal /
// deleted status through the nil-binding path (generic refusal, no mint).
func TestHandleMintInWalkStatusesAdmitOrRefuse(t *testing.T) {
	for _, status := range journeyAssertionStatuses {
		t.Run("admit/"+status, func(t *testing.T) {
			snapshot := uuid.New()
			deps, _, port, refusals, _, msg := newWorld(snapshot, testAuthoredRowset())
			binding := testBinding()
			reader := &statusAwarePublicReader{
				status:  status,
				binding: binding,
				outbox:  bindOutbox(snapshot, binding.Slug),
			}
			deps.Public = reader

			if err := HandleMint(context.Background(), deps, msg); err != nil {
				t.Fatalf("HandleMint: %v", err)
			}
			if !msg.acked || msg.termed || msg.nakCalled {
				t.Fatalf("status %q: want ack only, got acked=%v termed=%v nak=%v", status, msg.acked, msg.termed, msg.nakCalled)
			}
			if len(port.productCalls) == 0 || len(port.priceCalls) == 0 {
				t.Fatalf("status %q: mint must proceed (products=%d prices=%d)", status, len(port.productCalls), len(port.priceCalls))
			}
			if totalRefusals(refusals) != 0 {
				t.Fatalf("status %q: admitted tenant must not be refused (%d refusals)", status, totalRefusals(refusals))
			}
			if len(reader.lookedUp) != 1 || reader.lookedUp[0] != binding.Slug {
				t.Fatalf("status %q: lookup slug = %v, want [%s]", status, reader.lookedUp, binding.Slug)
			}
		})
	}

	for _, status := range terminalTenantStatuses {
		t.Run("refuse/"+status, func(t *testing.T) {
			snapshot := uuid.New()
			deps, _, port, _, _, msg := newWorld(snapshot, testAuthoredRowset())
			binding := testBinding()
			reader := &statusAwarePublicReader{
				status:  status,
				binding: binding,
				outbox:  bindOutbox(snapshot, binding.Slug),
			}
			deps.Public = reader

			if err := HandleMint(context.Background(), deps, msg); err != nil {
				t.Fatalf("HandleMint: %v", err)
			}
			if !msg.acked {
				t.Fatalf("status %q: unbindable tenant must ack (deterministic), never redeliver", status)
			}
			if len(port.productCalls) != 0 || len(port.priceCalls) != 0 {
				t.Fatalf("status %q: no mint for an unbindable tenant", status)
			}
		})
	}

	t.Run("refuse/deleted_at-set", func(t *testing.T) {
		snapshot := uuid.New()
		deps, _, port, _, _, msg := newWorld(snapshot, testAuthoredRowset())
		binding := testBinding()
		reader := &statusAwarePublicReader{
			status:    string(tenantstatus.StatusActive),
			deletedAt: true,
			binding:   binding,
			outbox:    bindOutbox(snapshot, binding.Slug),
		}
		deps.Public = reader

		if err := HandleMint(context.Background(), deps, msg); err != nil {
			t.Fatalf("HandleMint: %v", err)
		}
		if !msg.acked || len(port.productCalls) != 0 || len(port.priceCalls) != 0 {
			t.Fatalf("deleted_at-set row must be refused with no mint (acked=%v products=%d prices=%d)",
				msg.acked, len(port.productCalls), len(port.priceCalls))
		}
	})
}

// --- no-PII capture -------------------------------------------------------

// mintRefusalLogHasNoPII captures slog around the nil-binding refusal and
// pins that no new field (kid / ct / plaintext / tenant id) is logged. The
// slug field already existed at this log line and stays the only one.
func TestMintRefusalLogHasNoPII(t *testing.T) {
	snapshot := uuid.New()
	deps, _, _, _, _, msg := newWorld(snapshot, testAuthoredRowset())
	deps.Public = fakePublicReader{tenant: nil}

	var records []slog.Record
	prev := slog.Default()
	slog.SetDefault(slog.New(&mintCaptureHandler{records: &records}))
	defer slog.SetDefault(prev)

	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("unbindable tenant must ack")
	}

	const wantMsg = "market_mint: refused message — subject names no live tenant"
	lines := 0
	for _, r := range records {
		keys := []string{}
		r.Attrs(func(a slog.Attr) bool {
			keys = append(keys, a.Key)
			return true
		})
		line := r.Message + " " + fmt.Sprint(keys)
		for _, term := range []string{"kid", "warm", "ciphertext", "plaintext", "wrap_kid", "vault:v1:", "tenant_id", "tid", "kek/market"} {
			if strings.Contains(strings.ToLower(line), term) {
				t.Errorf("refusal log carries a secret/PII term %q: %s", term, line)
			}
		}
		if r.Message == wantMsg {
			lines++
			if len(keys) != 1 || keys[0] != "slug" {
				t.Errorf("nil-binding refusal attrs = %v, want exactly [slug] (no new field)", keys)
			}
		}
	}
	if lines != 1 {
		t.Errorf("nil-binding refusal log emitted %d times, want 1", lines)
	}
}

type mintCaptureHandler struct {
	records *[]slog.Record
}

func (h *mintCaptureHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }
func (h *mintCaptureHandler) Handle(_ context.Context, r slog.Record) error {
	*h.records = append(*h.records, r.Clone())
	return nil
}
func (h *mintCaptureHandler) WithAttrs(_ []slog.Attr) slog.Handler { return h }
func (h *mintCaptureHandler) WithGroup(_ string) slog.Handler      { return h }
