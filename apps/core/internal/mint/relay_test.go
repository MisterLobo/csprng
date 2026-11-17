// TKT-316n Stage C-2 — mint outbox relay venue proofs. pgtest 15432
// only, never 5432 (sanctioned by the mintVenueBaseDSN probe pattern).
// The relay never creates or updates the MARKETPLACE stream; these tests
// publish through a recording stub Publisher and drive pg only.
package mint

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/nats-io/nats.go"

	"github.com/csprng/core/internal/catalog"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/testvenue"
)

const relayVenuePackage = "mint_relay" // derives csprngtest_mint_relay

// recordingPublisher is the stub Publisher seam: records every message
// byte-for-byte and replies with a fabricated PubAck (or a scripted
// error). It never dials a broker.
type recordingPublisher struct {
	mu   sync.Mutex
	msgs []*nats.Msg
	err  error
}

// cloneHeader deep-copies a NATS header block; a nil header maps to nil.
func cloneHeader(h nats.Header) nats.Header {
	if h == nil {
		return nil
	}
	out := make(nats.Header, len(h))
	for k, values := range h {
		out[k] = append([]string(nil), values...)
	}
	return out
}

func (p *recordingPublisher) PublishMsg(msg *nats.Msg, _ ...nats.PubOpt) (*nats.PubAck, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return nil, p.err
	}
	clone := &nats.Msg{
		Subject: msg.Subject,
		Data:    append([]byte(nil), msg.Data...),
		Header:  cloneHeader(msg.Header),
	}
	p.msgs = append(p.msgs, clone)
	return &nats.PubAck{Stream: StreamName, Sequence: uint64(len(p.msgs))}, nil
}

func (p *recordingPublisher) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.msgs)
}

func (p *recordingPublisher) message(i int) *nats.Msg {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.msgs[i]
}

func applyRelayVenueMigrations(t *testing.T, ctx context.Context, scratchDSN string) {
	t.Helper()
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
}

func commitVenueOverrides(t *testing.T, ctx context.Context, scratchDSN, slug string, snapshot uuid.UUID) {
	t.Helper()
	tenantDB, err := models.NewSchemaScopedDB(scratchDSN, "tenant_template")
	if err != nil {
		t.Fatalf("open tenant_template handle: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()
	outcome, err := catalog.CommitOverrides(ctx, tenantDB, catalog.OverrideBatch{
		TenantSlug:   slug,
		SnapshotUUID: snapshot,
		Items: []catalog.OverrideItem{
			{RungKey: "consumer-pro", UnitAmountMinor: 1500, Currency: "USD", Interval: "month"},
		},
	})
	if err != nil {
		t.Fatalf("CommitOverrides: %v", err)
	}
	if !outcome.Accepted {
		t.Fatalf("CommitOverrides refused: %+v", outcome)
	}
}

func pubAtFor(t *testing.T, ctx context.Context, dsn string, snapshot uuid.UUID) *time.Time {
	t.Helper()
	ddl, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	defer func() { _ = ddl.Close() }()
	var pubAt *time.Time
	if err := ddl.QueryRowContext(ctx,
		`SELECT pub_at FROM public.mint_outbox WHERE snapshot_uuid = $1`, snapshot).Scan(&pubAt); err != nil {
		t.Fatalf("read outbox row: %v", err)
	}
	return pubAt
}

func TestVenueRelayDrainPublishesAndMarks(t *testing.T) {
	base, ok := mintVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, relayVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"
	applyRelayVenueMigrations(t, ctx, scratchDSN)

	snapshot := uuid.New()
	commitVenueOverrides(t, ctx, scratchDSN, "venue-relay", snapshot)

	// Outbox row present, pub_at NULL before the drain.
	if pubAt := pubAtFor(t, ctx, scratchDSN, snapshot); pubAt != nil {
		t.Fatalf("pub_at = %v before drain, want NULL", pubAt)
	}

	pub := &recordingPublisher{}
	publicDB, err := models.NewSchemaScopedDB(scratchDSN, "public")
	if err != nil {
		t.Fatalf("open public handle: %v", err)
	}
	defer func() { _ = publicDB.Close() }()

	relay, err := NewRelay(publicDB, pub, OutboxRelayBatchSize)
	if err != nil {
		t.Fatalf("NewRelay: %v", err)
	}
	published, err := relay.Drain(ctx)
	if err != nil {
		t.Fatalf("Drain: %v", err)
	}
	if published != 1 {
		t.Fatalf("published = %d, want 1", published)
	}

	// Exactly one publish, right subject, right msg id, byte-exact payload.
	if pub.count() != 1 {
		t.Fatalf("publisher saw %d messages, want 1", pub.count())
	}
	msg := pub.message(0)
	if msg.Subject != "marketplace.venue-relay.mint" {
		t.Errorf("publish subject = %q, want marketplace.venue-relay.mint", msg.Subject)
	}
	if got := msg.Header.Get(NatsMsgIDHeader); got != MsgID(snapshot) {
		t.Errorf("Nats-Msg-Id = %q, want %q", got, MsgID(snapshot))
	}
	var decoded map[string]string
	if err := json.Unmarshal(msg.Data, &decoded); err != nil {
		t.Fatalf("published payload is not the committed JSON object: %v", err)
	}
	if len(decoded) != 1 || decoded["snapshot_uuid"] != snapshot.String() {
		t.Errorf("published payload = %v, want exactly snapshot_uuid=%s", decoded, snapshot)
	}
	if msg.Data == nil || len(msg.Data) == 0 {
		t.Fatal("published payload is empty")
	}

	// pub_at set under the same transaction semantics.
	if pubAt := pubAtFor(t, ctx, scratchDSN, snapshot); pubAt == nil {
		t.Fatal("pub_at still NULL after Drain, want set")
	}

	// Re-drain: the row is skipped — zero re-publish.
	published, err = relay.Drain(ctx)
	if err != nil {
		t.Fatalf("re-Drain: %v", err)
	}
	if published != 0 {
		t.Fatalf("re-Drain published = %d, want 0 (pub_at already set)", published)
	}
	if pub.count() != 1 {
		t.Fatalf("publisher saw %d messages after re-Drain, want 1 (zero re-publish)", pub.count())
	}
}

func TestVenueRelayPublishFailureLeavesRowOpen(t *testing.T) {
	base, ok := mintVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, relayVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"
	applyRelayVenueMigrations(t, ctx, scratchDSN)

	snapshot := uuid.New()
	commitVenueOverrides(t, ctx, scratchDSN, "venue-relay", snapshot)

	pub := &recordingPublisher{err: errors.New("stub: nats down")}
	publicDB, err := models.NewSchemaScopedDB(scratchDSN, "public")
	if err != nil {
		t.Fatalf("open public handle: %v", err)
	}
	defer func() { _ = publicDB.Close() }()
	relay, err := NewRelay(publicDB, pub, OutboxRelayBatchSize)
	if err != nil {
		t.Fatalf("NewRelay: %v", err)
	}
	published, err := relay.Drain(ctx)
	if err == nil {
		t.Fatal("Drain must surface the publish failure, got nil error")
	}
	if published != 0 {
		t.Fatalf("published = %d, want 0 (publish failed)", published)
	}
	if pubAt := pubAtFor(t, ctx, scratchDSN, snapshot); pubAt != nil {
		t.Fatalf("pub_at = %v after failed Drain, want NULL (row stays open)", pubAt)
	}

	// Retry once the transport heals: the row publishes, pub_at set.
	pub.err = nil
	published, err = relay.Drain(ctx)
	if err != nil {
		t.Fatalf("retry Drain: %v", err)
	}
	if published != 1 {
		t.Fatalf("retry published = %d, want 1", published)
	}
	if pubAt := pubAtFor(t, ctx, scratchDSN, snapshot); pubAt == nil {
		t.Fatal("pub_at still NULL after retry, want set")
	}
}

func TestVenueRelayPoisonRowsNeverBlockBatch(t *testing.T) {
	base, ok := mintVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, relayVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"
	applyRelayVenueMigrations(t, ctx, scratchDSN)

	// One well-formed row via the real Save path …
	good := uuid.New()
	commitVenueOverrides(t, ctx, scratchDSN, "venue-relay", good)

	// … and two poisoned rows, hand-inserted to the exact outbox shape:
	// (a) subject outside the pinned grammar; (b) payload snapshot that
	// does not equal the row's snapshot_uuid.
	poisonSubject := uuid.New()
	poisonMismatch := uuid.New()
	admin, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	defer func() { _ = admin.Close() }()
	if _, err := admin.ExecContext(ctx,
		`INSERT INTO public.mint_outbox (subject, payload, snapshot_uuid) VALUES ('bogus', $1::jsonb, $2)`,
		fmt.Sprintf(`{"snapshot_uuid":%q}`, poisonSubject.String()), poisonSubject); err != nil {
		t.Fatalf("insert poison-subject row: %v", err)
	}
	if _, err := admin.ExecContext(ctx,
		`INSERT INTO public.mint_outbox (subject, payload, snapshot_uuid) VALUES ('marketplace.venue-relay.mint', $1::jsonb, $2)`,
		fmt.Sprintf(`{"snapshot_uuid":%q}`, uuid.New().String()), poisonMismatch); err != nil {
		t.Fatalf("insert poison-mismatch row: %v", err)
	}

	pub := &recordingPublisher{}
	publicDB, err := models.NewSchemaScopedDB(scratchDSN, "public")
	if err != nil {
		t.Fatalf("open public handle: %v", err)
	}
	defer func() { _ = publicDB.Close() }()
	relay, err := NewRelay(publicDB, pub, OutboxRelayBatchSize)
	if err != nil {
		t.Fatalf("NewRelay: %v", err)
	}
	published, err := relay.Drain(ctx)
	if err == nil {
		t.Fatal("Drain must surface the poisoned rows, got nil error")
	}
	if published != 1 {
		t.Fatalf("published = %d, want exactly 1 (the well-formed row)", published)
	}
	if pub.count() != 1 || pub.message(0).Subject != "marketplace.venue-relay.mint" {
		t.Fatalf("publisher recorded %v, want exactly the well-formed row", pub.msgs)
	}
	for _, poison := range []uuid.UUID{poisonSubject, poisonMismatch} {
		if pubAt := pubAtFor(t, ctx, scratchDSN, poison); pubAt != nil {
			t.Errorf("poison row %s marked pub_at = %v, want NULL (left open)", poison, pubAt)
		}
	}
	if pubAt := pubAtFor(t, ctx, scratchDSN, good); pubAt == nil {
		t.Error("well-formed row not marked after drain, want pub_at set")
	}
	if strings.Count(err.Error(), "mint relay:") < 2 {
		t.Errorf("error should carry both poison-row failures, got: %v", err)
	}
}
