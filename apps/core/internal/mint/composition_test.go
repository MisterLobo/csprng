// TKT-316n Stage C-3 — venue composition e2e: the real Save commits an
// override batch, the relay drains the committed outbox row to JetStream
// (stubbed Publisher — no broker is mutated by this test), and the
// consumer pass runs the full real dependency graph (real public
// registry reader, real pgMintStore on the tenant schema, real
// payments.MarketCataloguePort behind a scripted in-memory RoundTripper
// — never a live Stripe) over the recorded publish bytes. pgtest 15432
// only, never 5432.
//
// The JetStream pull loop itself (runPullLoop) is deliberately NOT
// exercised in-venue: it binds the shared local broker, which this lane
// never mutates. The loop is unit-covered in the package; the seam this
// test proves is Save → outbox → relay → consumer, end to end.
package mint

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/csprng/core/internal/catalog"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/payments"
	"github.com/csprng/core/internal/testvenue"
)

const compositionVenuePackage = "mint_composition" // derives csprngtest_mint_composition

const compositionSlug = "compvenue"
const compositionSchema = "tenant_compvenue"

// setupCompositionVenue drops/recreates the scratch database, applies the
// 000001/000002/000004/000052/000053 pair, and materialises a tenant
// schema with the 000052-shaped price_changes + mint_dedup_ledger tables
// (LIKE tenant_template … INCLUDING ALL) plus an active registry row —
// the same fixture shape the catalog-admin venue uses.
func setupCompositionVenue(t *testing.T, ctx context.Context) (string, bool) {
	t.Helper()
	base, ok := mintVenueBaseDSN(t)
	if !ok {
		return "", false
	}
	scratchDSN := testvenue.MustDropAndRecreate(t, base, compositionVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"
	applyRelayVenueMigrations(t, ctx, scratchDSN)

	admin, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	defer func() { _ = admin.Close() }()
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA tenant_compvenue`); err != nil {
		t.Fatalf("create tenant schema: %v", err)
	}
	for _, table := range []string{"price_changes", "mint_dedup_ledger"} {
		if _, err := admin.ExecContext(ctx,
			`CREATE TABLE tenant_compvenue.`+table+` (LIKE tenant_template.`+table+` INCLUDING ALL)`); err != nil {
			t.Fatalf("create tenant table %s: %v", table, err)
		}
	}
	if _, err := admin.ExecContext(ctx,
		`INSERT INTO public.tenants (subdomain, name, slug, schema_name, status, plan)
		 VALUES ($1, $2, $3, $4, 'active', 'starter')`,
		compositionSlug, "Venue composition", compositionSlug, compositionSchema); err != nil {
		t.Fatalf("insert tenants row: %v", err)
	}
	return scratchDSN, true
}

func compositionItems() []catalog.OverrideItem {
	return []catalog.OverrideItem{
		{RungKey: "consumer-pro", UnitAmountMinor: 1500, Currency: "USD", Interval: "month"},
		{RungKey: "consumer-pro", UnitAmountMinor: 15000, Currency: "USD", Interval: "year"},
		{RungKey: "guardian-solo", UnitAmountMinor: 800, Currency: "USD", Interval: "month"},
	}
}

func TestVenueCompositionMintChain(t *testing.T) {
	ctx := context.Background()
	scratchDSN, ok := setupCompositionVenue(t, ctx)
	if !ok {
		return
	}

	// (1) A real Save.
	tenantDB, err := models.NewSchemaScopedDB(scratchDSN, compositionSchema)
	if err != nil {
		t.Fatalf("open tenant handle: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()
	snapshot := uuid.New()
	outcome, err := catalog.CommitOverrides(ctx, tenantDB, catalog.OverrideBatch{
		TenantSlug:   compositionSlug,
		SnapshotUUID: snapshot,
		Items:        compositionItems(),
	})
	if err != nil {
		t.Fatalf("CommitOverrides: %v", err)
	}
	if !outcome.Accepted {
		t.Fatalf("CommitOverrides refused: %+v", outcome)
	}

	// (2) The relay drains the committed outbox row (stubbed publisher).
	pubDB, err := models.NewSchemaScopedDB(scratchDSN, "public")
	if err != nil {
		t.Fatalf("open public handle: %v", err)
	}
	defer func() { _ = pubDB.Close() }()
	publisher := &recordingPublisher{}
	relay, err := NewRelay(pubDB, publisher, OutboxRelayBatchSize)
	if err != nil {
		t.Fatalf("NewRelay: %v", err)
	}
	published, err := relay.Drain(ctx)
	if err != nil {
		t.Fatalf("Drain: %v", err)
	}
	if published != 1 {
		t.Fatalf("Drain published = %d, want 1", published)
	}
	if publisher.count() != 1 {
		t.Fatalf("publisher saw %d messages, want 1", publisher.count())
	}
	recorded := publisher.message(0)
	if recorded.Subject != "marketplace.compvenue.mint" {
		t.Fatalf("published subject = %q, want marketplace.compvenue.mint", recorded.Subject)
	}
	if got := recorded.Header.Get(NatsMsgIDHeader); got != MsgID(snapshot) {
		t.Fatalf("Nats-Msg-Id = %q, want %q", got, MsgID(snapshot))
	}

	// (3) The consumer pass over the recorded publish bytes, with the
	// REAL dependency graph: real registry reader, real pgMintStore on
	// the tenant schema, real MarketCataloguePort behind a scripted
	// in-memory RoundTripper (never a live Stripe).
	transport := &scriptedRoundTrip{handler: stripeOK("prod_comp_0001", "price_comp_0001")}
	unwrap := &fakeUnwrapper{}
	sink := &capturingAuditSink{}
	refusals := &refusalCapture{}
	alerts := &[]string{}
	deps := Deps{
		Public:    NewSQLPublicReader(pubDB),
		OpenStore: NewPGMintStoreOpener(scratchDSN),
		Refusals:  refusals,
		Alert:     func(format string, a ...any) { *alerts = append(*alerts, fmt.Sprintf(format, a...)) },
		Market: func(_ context.Context, binding TenantBinding) (ArtefactPort, error) {
			port, err := payments.NewMarketCataloguePort(payments.MarketCatalogueConfig{
				AccountRef:       "mint-composition",
				TenantID:         binding.TenantID,
				MarketKeyVersion: 1,
				WrappedMarketKey: []byte("vault:v1:c2NyaXB0"),
				PolicyVersion:    PolicyVersion,
				Unwrap:           unwrap,
				UnwrapAudit:      sink,
				HTTPClient:       &http.Client{Transport: transport},
			})
			if err != nil {
				return nil, err
			}
			return port, nil
		},
	}
	msg := &fakeMessage{subject: recorded.Subject, data: recorded.Data, delivered: 1}
	if err := HandleMint(ctx, deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("consumer must ack a fully-minted snapshot")
	}

	// (4) Five dedup ledger rows on the venue, keyed exactly — the
	// same want construction as TestLedgerRowsKeyedExactly, asserted
	// against pg.
	type ledgerRow struct {
		Kind      string `bun:"kind"`
		ItemToken string `bun:"item_token"`
		Digest    string `bun:"digest"`
	}
	var ledger []ledgerRow
	if err := tenantDB.NewRaw(
		`SELECT kind, item_token, digest FROM mint_dedup_ledger WHERE snapshot_uuid = ?`, snapshot).
		Scan(ctx, &ledger); err != nil {
		t.Fatalf("scan dedup ledger: %v", err)
	}
	want := map[string]string{
		"product|consumer-pro":          artefactDigest(artefactTuple{Kind: artefactKindProduct, ItemToken: "consumer-pro", RungKey: "consumer-pro", Persona: "consumer"}),
		"price|consumer-pro.month.usd":  artefactDigest(artefactTuple{Kind: artefactKindPrice, ItemToken: "consumer-pro.month.usd", RungKey: "consumer-pro", Persona: "consumer", UnitAmountMinor: 1500, Currency: "USD", Interval: "month"}),
		"price|consumer-pro.year.usd":   artefactDigest(artefactTuple{Kind: artefactKindPrice, ItemToken: "consumer-pro.year.usd", RungKey: "consumer-pro", Persona: "consumer", UnitAmountMinor: 15000, Currency: "USD", Interval: "year"}),
		"product|guardian-solo":         artefactDigest(artefactTuple{Kind: artefactKindProduct, ItemToken: "guardian-solo", RungKey: "guardian-solo", Persona: "guardian"}),
		"price|guardian-solo.month.usd": artefactDigest(artefactTuple{Kind: artefactKindPrice, ItemToken: "guardian-solo.month.usd", RungKey: "guardian-solo", Persona: "guardian", UnitAmountMinor: 800, Currency: "USD", Interval: "month"}),
	}
	if len(ledger) != len(want) {
		t.Fatalf("venue dedup ledger rows = %d, want %d (%v)", len(ledger), len(want), ledger)
	}
	for _, row := range ledger {
		key := row.Kind + "|" + row.ItemToken
		d, ok := want[key]
		if !ok {
			t.Errorf("unexpected ledger key %q", key)
			continue
		}
		if row.Digest != d {
			t.Errorf("ledger digest mismatch on %q", key)
		}
	}

	// One Transit unwrap + one audit receipt per artefact create call.
	if len(unwrap.seen) != 5 {
		t.Fatalf("unwrap calls = %d, want exactly 5 (one per artefact mint call site)", len(unwrap.seen))
	}
	for _, kid := range unwrap.seen {
		if !strings.HasPrefix(kid, "tenant/") || !strings.Contains(kid, "/kek/market/v1") {
			t.Errorf("unwrap kid %q outside the pinned tenant/<tid>/kek/market/v1 grammar", kid)
		}
	}
	if len(sink.rows) != 5 {
		t.Fatalf("audit receipts = %d, want exactly 5", len(sink.rows))
	}
	// 2 product creates + 3 price creates + 3 product default_price updates
	// = 8 wire calls (default_price rides same idempotency-key + same resource path).
	if transport.attempts != 8 {
		t.Fatalf("stub transport attempts = %d, want exactly 8 (2 products + 3 prices + 3 default_price updates)", transport.attempts)
	}
	if len(refusals.tuples) != 0 {
		t.Fatalf("refusal tuples = %v, want none on the happy path", refusals.tuples)
	}

	// (5) Scoped refusal class, zero partial-mint: tamper one ledger
	// digest, replay the same message — the dedup guard refuses
	// fail-closed, NO new artefact call reaches the wire, a D13(b)
	// unminted marker lands, and the refusal is mask-only recorded.
	if _, err := tenantDB.ExecContext(ctx,
		`UPDATE mint_dedup_ledger SET digest = 'foreign' WHERE snapshot_uuid = ? AND kind = 'price' AND item_token = 'consumer-pro.month.usd'`,
		snapshot); err != nil {
		t.Fatalf("tamper fixture: %v", err)
	}
	msg2 := &fakeMessage{subject: msg.subject, data: msg.data, delivered: 2}
	if err := HandleMint(ctx, deps, msg2); err != nil {
		t.Fatalf("tamper replay HandleMint: %v", err)
	}
	if !msg2.acked {
		t.Fatal("dedup_mismatch must ack (deterministic refusal, never redeliver)")
	}
	if transport.attempts != 8 {
		t.Fatalf("transport attempts after refusal = %d, want exactly 8 — zero new artefacts on a scoped refusal class", transport.attempts)
	}
	if got := refusals.count(ClassDedupMismatch); got != 1 {
		t.Fatalf("dedup_mismatch refusal count = %d, want exactly 1", got)
	}
	var markerRows int
	if err := tenantDB.QueryRowContext(ctx,
		`SELECT count(*) FROM price_changes WHERE snapshot_id = ? AND verdict = 'mint_refused' AND rung_key = ?`,
		snapshot, RefusedRungKey).Scan(&markerRows); err != nil {
		t.Fatalf("count unminted markers: %v", err)
	}
	if markerRows != 1 {
		t.Fatalf("D13(b) unminted markers = %d, want exactly 1", markerRows)
	}
	if len(unwrap.seen) != 5 || len(sink.rows) != 5 {
		t.Fatalf("unwrap/audit state moved on the refusal path: unwrap=%d receipts=%d, want 5/5", len(unwrap.seen), len(sink.rows))
	}
}
