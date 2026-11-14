//go:build !nointegration
// +build !nointegration

// TKT-316m / QA-stage review Blocker 4 [D] — the venue-bound read-through
// proof for the consumer-side dedup carrier (SQLJourneyDedupReader,
// journey_consumer.go:59). The memo double in journey_consumer_test.go is
// a SEMANTIC mirror of the pinned SELECT EXISTS; this file exercises the
// statement itself against the disposable venue owned by the tenant_audit
// leadership ruling (user ruling 2026-11-15, option (a)).
//
// CONTRACT: strict opt-in, mirroring the cmd/migrate sentinel-venue suite
// at HEAD. There is NO default venue: when the named env var is unset the
// test SKIPS (loud message) so the hermetic core:test gate stays green;
// when the variable IS set, every failure is t.Fatal, never a skip. The
// DSN is checked defensively and the test REFUSES to run on anything that
// does not match the venue's identifying triple (localhost:5432/tenant_audit)
// — it can never reach the durable cluster nor the csprng/csprngtest
// venues, regardless of what the operator points it at.
//
// ISOLATION: the test inserts ONLY the rows it owns (a synthetic emitter
// carrier row plus a marker row, keyed on a random 64-char-lowercase-hex
// event_id) and DELETES them at teardown, then confirms post-teardown
// count(*) == 0. No pre-existing row in public.platform_audit_log is read,
// touched, or counted against.
package audit

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// auditVenueEnv names the opt-in DSN for the tenant_audit disposable venue
// (role tenant_audit_app on localhost:5432, database tenant_audit). The
// blank import above registers "pgx" — the SAME driver cmd/migrate opens
// in production, matching the sentinel-venue suite's wiring.
const auditVenueEnv = "CSPRNG_AUDIT_VENUE_DSN"

// auditVenueDSN returns the armed venue DSN, or skips loudly when unset.
// When set, the DSN is validated against the venue's identifying triple
// (localhost:5432/tenant_audit) before a single statement is issued; any
// mismatch — the durable cluster (5432/csprng), the 15432 csprngtest
// venue, or any csprng/csprngtest* database or role — is t.Fatal, never a
// skip and never a connection.
func auditVenueDSN(t *testing.T) string {
	t.Helper()
	raw := os.Getenv(auditVenueEnv)
	if raw == "" {
		t.Skipf("%s not set — skipping the TKT-316m venue-bound read-through suite; set it to the tenant_audit disposable venue DSN (postgres://tenant_audit_app@localhost:5432/tenant_audit?sslmode=disable — never the durable cluster, never the csprng/csprngtest venues) to run it", auditVenueEnv)
	}
	// Belt-and-braces substring refusal FIRST, before parsing: the durable
	// cluster and the csprngtest venues all name "csprng" in database or
	// role, and the 15432 venue names its port — any trace of either in
	// the raw DSN is a hard refusal.
	for _, forbidden := range []string{"csprng", "15432"} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("%s refuses to run: DSN contains %q — this probe is pinned to the tenant_audit disposable venue (localhost:5432/tenant_audit) only", auditVenueEnv, forbidden)
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("%s is malformed (%v)", auditVenueEnv, err)
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		t.Fatalf("%s refuses to run: scheme %q is not postgres/postgresql", auditVenueEnv, u.Scheme)
	}
	if got := u.Hostname(); got != "localhost" {
		t.Fatalf("%s refuses to run: host %q is not localhost — this probe is pinned to the tenant_audit disposable venue only", auditVenueEnv, got)
	}
	if got := u.Port(); got != "5432" {
		t.Fatalf("%s refuses to run: port %q is not the venue's 5432 — this probe never runs against another cluster", auditVenueEnv, got)
	}
	if got := u.Path; got != "/tenant_audit" {
		t.Fatalf("%s refuses to run: database path %q is not /tenant_audit — the durable and shared dev databases are out of scope", auditVenueEnv, got)
	}
	db, err := sql.Open("pgx", raw)
	if err != nil {
		t.Fatalf("%s is malformed (%v)", auditVenueEnv, err)
	}
	if err := db.PingContext(context.Background()); err != nil {
		_ = db.Close()
		t.Fatalf("%s is set but unreachable (%v) — provision the tenant_audit venue and re-run; NOTHING was written", auditVenueEnv, err)
	}
	_ = db.Close()
	return raw
}

// randomEventID mints the random 64-char-lowercase-hex event_id that keys
// this test's rows. Nothing else in the venue carries it.
func randomEventID(t *testing.T) string {
	t.Helper()
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("mint event_id: %v", err)
	}
	return hex.EncodeToString(buf)
}

// insertVenueProbeRow inserts one inert synthetic row into
// public.platform_audit_log. Every NOT NULL column the table requires is
// filled with a throwaway inert value; the row is keyed only by the random
// event_id in metadata and is removed at teardown.
func insertVenueProbeRow(t *testing.T, ctx context.Context, db *sql.DB, action, tenantID, eventID string) {
	t.Helper()
	md, err := json.Marshal(map[string]string{"event_id": eventID})
	if err != nil {
		t.Fatalf("marshal probe metadata: %v", err)
	}
	const q = `INSERT INTO public.platform_audit_log
		(action, actor_type, resource_type, resource_id, outcome, signature, signer_kid, tenant_id, metadata)
		VALUES ($1, 'system', 'tenant', $2, 'success', 'venue-probe-inert-signature', 'venue-probe-inert-kid', $3, $4::jsonb)`
	res, err := db.ExecContext(ctx, q, action, tenantID, tenantID, md)
	if err != nil {
		t.Fatalf("insert probe row (action=%s): %v", action, err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		t.Fatalf("insert probe row (action=%s): rows affected = %d, err = %v; want exactly 1", action, n, err)
	}
	t.Logf("inserted probe row: action=%s event_id=%s tenant_id=%s", action, eventID, tenantID)
}

// countVenueProbeRows counts the rows this test owns — the only rows with
// this event_id. Never a venue-wide count.
func countVenueProbeRows(t *testing.T, ctx context.Context, db *sql.DB, eventID string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.platform_audit_log WHERE metadata->>'event_id' = $1`, eventID).Scan(&n); err != nil {
		t.Fatalf("count probe rows: %v", err)
	}
	return n
}

// deleteVenueProbeRows removes every row this test owns. Idempotent.
func deleteVenueProbeRows(ctx context.Context, db *sql.DB, eventID string) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM public.platform_audit_log WHERE metadata->>'event_id' = $1`, eventID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// TestSQLJourneyDedupReaderVenueBoundReadThrough speaks the exact pinned DSN
// query against the venue owned by the tenant_audit leadership.
// Opens: insert an emitter carrier row, verify the read-through MISS,
//
//	insert a marker row, verify the read-through HIT,
//	redelivery replays absorb (then < row_count == 1).
func TestSQLJourneyDedupReaderVenueBoundReadThrough(t *testing.T) {
	dsn := auditVenueDSN(t)
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open venue: %v", err)
	}
	if err := db.PingContext(context.Background()); err != nil {
		t.Fatalf("venue unreachable at test open (%v) — NOTHING was written", err)
	}

	ctx := context.Background()
	eventID := randomEventID(t)
	tenantID := uuid.NewString()
	t.Logf("venue probe: event_id=%s tenant_id=%s (random, synthetic, owned by this test)", eventID, tenantID)

	// Backstop teardown: runs even if a subtest fails mid-way. Removes only
	// the rows this test owns (keyed on the random event_id), then closes
	// the handle — the sole owner of the connection's lifecycle.
	t.Cleanup(func() {
		deleted, err := deleteVenueProbeRows(context.Background(), db, eventID)
		if err != nil {
			t.Errorf("backstop teardown delete failed: %v — rows owned by this test may remain (event_id=%s)", err, eventID)
			_ = db.Close()
			return
		}
		t.Logf("backstop teardown: deleted %d row(s) keyed on event_id=%s", deleted, eventID)
		_ = db.Close()
	})

	reader := NewSQLJourneyDedupReader(db)

	// Open: the emitter carrier row — same event_id, action
	// tenant.provisioning_completed (NEVER the marker token), exactly the
	// pre-delivery shape the read-through must NOT hit.
	insertVenueProbeRow(t, ctx, db, "tenant.provisioning_completed", tenantID, eventID)

	t.Run("miss_at_first_delivery", func(t *testing.T) {
		applied, err := reader.JourneyEventApplied(ctx, eventID)
		if err != nil {
			t.Fatalf("read-through: %v", err)
		}
		if applied {
			t.Fatal("read-through HIT on the pre-delivery emitter carrier row — the marker action is not distinguishing the carrier (action = tenant.provisioning_completed must MISS)")
		}
		t.Logf("MISS at first delivery confirmed: JourneyEventApplied(event_id=%s) = false (carrier row present, marker absent)", eventID)
	})

	// Insert the marker row — the consumer's own post-announce shape.
	insertVenueProbeRow(t, ctx, db, JourneyStepCompletedAnnounceAction, tenantID, eventID)

	t.Run("hit_after_marker_insert", func(t *testing.T) {
		applied, err := reader.JourneyEventApplied(ctx, eventID)
		if err != nil {
			t.Fatalf("read-through: %v", err)
		}
		if !applied {
			t.Fatal("read-through MISS after the marker row was inserted — the pinned SELECT EXISTS did not find action=tenant.provisioning_retry with the event_id")
		}
		t.Logf("HIT after marker row insert confirmed: JourneyEventApplied(event_id=%s) = true", eventID)
	})

	t.Run("idempotent_replay_absorbs", func(t *testing.T) {
		for attempt := 1; attempt <= 2; attempt++ {
			applied, err := reader.JourneyEventApplied(ctx, eventID)
			if err != nil {
				t.Fatalf("read-through (replay attempt %d): %v", attempt, err)
			}
			if !applied {
				t.Fatalf("read-through MISS on replay attempt %d — redelivered events would be re-applied instead of discarded", attempt)
			}
			t.Logf("replay attempt %d: JourneyEventApplied(event_id=%s) = true (absorbed)", attempt, eventID)
		}
		if n := countVenueProbeRows(t, ctx, db, eventID); n != 2 {
			t.Fatalf("row growth on replay: %d row(s) keyed on event_id=%s, want exactly 2 (emitter carrier + marker) — redelivery wrote a row", n, eventID)
		}
		t.Logf("no further row growth confirmed: 2 row(s) keyed on event_id=%s after replays", eventID)
	})

	t.Run("teardown_deletes_owned_rows", func(t *testing.T) {
		deleted, err := deleteVenueProbeRows(ctx, db, eventID)
		if err != nil {
			t.Fatalf("teardown delete: %v", err)
		}
		if deleted != 2 {
			t.Errorf("teardown deleted %d row(s), want 2 (emitter carrier + marker)", deleted)
		}
		if n := countVenueProbeRows(t, ctx, db, eventID); n != 0 {
			t.Fatalf("post-teardown count(*) = %d, want 0 — rows owned by this test remain (event_id=%s)", n, eventID)
		}
		t.Logf("teardown confirmed: deleted %d row(s); post-teardown count(*) = 0 for event_id=%s", deleted, eventID)
	})
}
