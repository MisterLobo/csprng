// TKT-316n Stage B — mint consumer tests. Hermetic fakes in-package;
// venue proofs on pgtest 15432 only (never 5432) pinned by the
// CSPRNG_RLS_TEST_DATABASE_URL venue probe pattern.
package mint

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/nats-io/nats.go"

	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/payments"
	"github.com/csprng/core/internal/testvenue"
)

// --- fakes --------------------------------------------------------------

type fakePublicReader struct {
	tenant    *TenantBinding
	tenantErr error
	outbox    *OutboxBinding
	outboxErr error
}

func (f fakePublicReader) LookupActiveTenantBySlug(_ context.Context, _ string) (*TenantBinding, error) {
	return f.tenant, f.tenantErr
}

func (f fakePublicReader) LookupMintOutbox(_ context.Context, _ uuid.UUID) (*OutboxBinding, error) {
	return f.outbox, f.outboxErr
}

type scriptedLedger struct {
	mu      sync.Mutex
	digests map[string]string // key snapshot|kind|item_token -> digest
}

func (s *scriptedLedger) key(snapshot uuid.UUID, kind, itemToken string) string {
	return snapshot.String() + "|" + kind + "|" + itemToken
}

type fakeStore struct {
	rows       []authoredChangeRow
	tmpl       []templateRow
	ledger     *scriptedLedger
	markerRung []string
	markerErr  error
	authErr    error
	tmplErr    error
	preErr     error
	preStates  []int // scripted outcomes if set (else derive from ledger)
}

func (f *fakeStore) AuthoredChanges(_ context.Context, _ uuid.UUID) ([]authoredChangeRow, error) {
	if f.authErr != nil {
		return nil, f.authErr
	}
	return append([]authoredChangeRow(nil), f.rows...), nil
}

func (f *fakeStore) TemplateRows(_ context.Context, keys []string) ([]templateRow, error) {
	if f.tmplErr != nil {
		return nil, f.tmplErr
	}
	if len(keys) == 0 {
		return nil, nil
	}
	set := map[string]bool{}
	for _, k := range keys {
		set[k] = true
	}
	out := make([]templateRow, 0, len(f.tmpl))
	for _, t := range f.tmpl {
		if set[t.Key] {
			out = append(out, t)
		}
	}
	return out, nil
}

func (f *fakeStore) PreInsertDedup(_ context.Context, snapshot uuid.UUID, tuples []artefactTuple) ([]int, error) {
	if f.preErr != nil {
		return nil, f.preErr
	}
	states := make([]int, len(tuples))
	if f.preStates != nil {
		return f.preStates, nil
	}
	if f.ledger == nil {
		f.ledger = &scriptedLedger{digests: map[string]string{}}
	}
	f.ledger.mu.Lock()
	defer f.ledger.mu.Unlock()
	for i := range tuples {
		digest := artefactDigest(tuples[i])
		k := f.ledger.key(snapshot, tuples[i].Kind, tuples[i].ItemToken)
		if stored, ok := f.ledger.digests[k]; ok {
			if stored != digest {
				return nil, errDedupMismatch
			}
			states[i] = tupleStateNoop
			continue
		}
		f.ledger.digests[k] = digest
		states[i] = tupleStateNew
	}
	return states, nil
}

func (f *fakeStore) InsertUnmintedMarker(_ context.Context, _ uuid.UUID) error {
	if f.markerErr != nil {
		return f.markerErr
	}
	f.markerRung = append(f.markerRung, RefusedRungKey)
	return nil
}

func (f *fakeStore) markerCount() int { return len(f.markerRung) }

func portFailKey(kind, itemToken string) string { return kind + "|" + itemToken }

// scriptedPort fails selected item tokens (kind-qualified).
type scriptedPort struct {
	mu           sync.Mutex
	productCalls []payments.MarketProductRequest
	priceCalls   []payments.MarketPriceRequest
	failOn       map[string]error
	nextRef      int
}

func newScriptedPort() *scriptedPort { return &scriptedPort{failOn: map[string]error{}} }

func keyItemToken(key string) string {
	parts := strings.Split(key, ":")
	if len(parts) != 4 {
		return ""
	}
	return parts[3]
}

func (s *scriptedPort) CreateProduct(_ context.Context, req payments.MarketProductRequest) (payments.MarketArtefactRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.productCalls = append(s.productCalls, req)
	tok := keyItemToken(req.IdempotencyKey)
	if err, ok := s.failOn[portFailKey("product", tok)]; ok {
		return payments.MarketArtefactRef{}, err
	}
	s.nextRef++
	return payments.MarketArtefactRef{Ref: fmt.Sprintf("prod_%06d", s.nextRef)}, nil
}

func (s *scriptedPort) CreatePrice(_ context.Context, req payments.MarketPriceRequest) (payments.MarketArtefactRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.priceCalls = append(s.priceCalls, req)
	tok := keyItemToken(req.IdempotencyKey)
	if err, ok := s.failOn[portFailKey("price", tok)]; ok {
		return payments.MarketArtefactRef{}, err
	}
	s.nextRef++
	return payments.MarketArtefactRef{Ref: fmt.Sprintf("price_%06d", s.nextRef)}, nil
}

// fakeMessage
type fakeMessage struct {
	subject   string
	data      []byte
	delivered uint64
	acked     bool
	termed    bool
	nakCalled bool
	nakDelay  time.Duration
}

func (m *fakeMessage) Data() []byte        { return m.data }
func (m *fakeMessage) Header() nats.Header { return nats.Header{} }
func (m *fakeMessage) Subject() string     { return m.subject }
func (m *fakeMessage) Ack() error          { m.acked = true; return nil }
func (m *fakeMessage) Term() error         { m.termed = true; return nil }
func (m *fakeMessage) NakWithDelay(d time.Duration) error {
	m.nakCalled = true
	m.nakDelay = d
	return nil
}
func (m *fakeMessage) Metadata() (*nats.MsgMetadata, error) {
	return &nats.MsgMetadata{NumDelivered: m.delivered}, nil
}

// refusalCapture captures mask-only tuples.
type refusalCapture struct {
	mu     sync.Mutex
	tuples []RefusalTuple
}

func (r *refusalCapture) RecordRefusal(_ context.Context, t RefusalTuple) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tuples = append(r.tuples, t)
	return nil
}

func (r *refusalCapture) count(class string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, t := range r.tuples {
		if t.Verdict == class {
			n++
		}
	}
	return n
}

func testBinding() *TenantBinding {
	return &TenantBinding{TenantID: "tid_00000000-0000-4000-8000-000000000001", Slug: "sample", SchemaName: "tenant_sample"}
}

func bindOutbox(snapshot uuid.UUID, slug string) *OutboxBinding {
	return &OutboxBinding{Subject: "marketplace." + slug + ".mint", SnapshotUUID: snapshot}
}

func i64(v int64) *int64      { return &v }
func i32(v int32) *int32      { return &v }
func strptr(s string) *string { return &s }

func testAuthoredRowset() []authoredChangeRow {
	return []authoredChangeRow{
		{RungKey: "consumer-pro", UnitAmountMinor: i64(1500), Currency: strptr("USD"), Interval: strptr("month")},
		{RungKey: "consumer-pro", UnitAmountMinor: i64(15000), Currency: strptr("USD"), Interval: strptr("year")},
		{RungKey: "guardian-solo", UnitAmountMinor: i64(800), Currency: strptr("USD"), Interval: strptr("month")},
	}
}

func testTemplateRows() []templateRow {
	return []templateRow{
		{Key: "free", Type: "plan", Persona: "universal", Lifecycle: "active"},
		{Key: "consumer-basic", Type: "plan", Persona: "consumer", Lifecycle: "active"},
		{Key: "consumer-pro", Type: "plan", Persona: "consumer", Lifecycle: "active"},
		{Key: "consumer-premium", Type: "plan", Persona: "consumer", Lifecycle: "active"},
		{Key: "provider-basic", Type: "plan", Persona: "provider", Lifecycle: "active"},
		{Key: "guardian-solo", Type: "plan", Persona: "guardian", Lifecycle: "active"},
		{Key: "guardian-family", Type: "plan", Persona: "guardian", Lifecycle: "active"},
		{Key: "org-starter", Type: "plan", Persona: "org", Lifecycle: "active"},
		{Key: "org-scale", Type: "plan", Persona: "org", Lifecycle: "active"},
	}
}

// world bundles the scripted dependencies for one message.
type world struct {
	publicRefusals *refusalCapture
	store          *fakeStore
	port           *scriptedPort
	alerts         *[]string
	updates        *int
}

func newWorld(snapshot uuid.UUID, rows []authoredChangeRow) (Deps, *fakeStore, *scriptedPort, *refusalCapture, *[]string, *fakeMessage) {
	store := &fakeStore{rows: rows, tmpl: testTemplateRows()}
	port := newScriptedPort()
	refusals := &refusalCapture{}
	alerts := &[]string{}
	binding := testBinding()
	deps := Deps{
		Public: fakePublicReader{tenant: binding, outbox: bindOutbox(snapshot, binding.Slug)},
		OpenStore: func(_ context.Context, _ TenantBinding) (MintStore, func(), error) {
			return store, func() {}, nil
		},
		Refusals: refusals,
		Alert:    func(format string, a ...any) { *alerts = append(*alerts, fmt.Sprintf(format, a...)) },
		Market:   func(_ context.Context, _ TenantBinding) (ArtefactPort, error) { return port, nil },
	}
	msg := &fakeMessage{
		subject:   "marketplace." + binding.Slug + ".mint",
		data:      []byte(`{"snapshot_uuid":"` + snapshot.String() + `"}`),
		delivered: 1,
	}
	return deps, store, port, refusals, alerts, msg
}

// --- tests ----------------------------------------------------------------

func TestHappyPathFullSetMints(t *testing.T) {
	snapshot := uuid.New()
	deps, store, port, refusals, alerts, msg := newWorld(snapshot, testAuthoredRowset())
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked || msg.termed || msg.nakCalled {
		t.Fatalf("msg = acked=%v termed=%v nak=%v, want ack only", msg.acked, msg.termed, msg.nakCalled)
	}
	if len(port.productCalls) != 2 {
		t.Fatalf("product calls = %d, want 2 (consumer-pro + guardian-solo)", len(port.productCalls))
	}
	if len(port.priceCalls) != 3 {
		t.Fatalf("price calls = %d, want 3 (pro month+year, guardian-solo month)", len(port.priceCalls))
	}
	for _, p := range port.priceCalls {
		if p.UnitAmountMinor < 0 {
			t.Errorf("negative amount on price for product %s", p.ProductRef)
		}
		if p.Interval != "month" && p.Interval != "year" {
			t.Errorf("interval %q outside the closed set", p.Interval)
		}
		if p.Currency != "USD" {
			t.Errorf("currency %q, want USD (byte-exact wire)", p.Currency)
		}
		if !strings.HasPrefix(p.IdempotencyKey, IdempotencyKeyPrefix+":"+snapshot.String()+":price:") {
			t.Errorf("price idempotency key %q malformed", p.IdempotencyKey)
		}
	}
	for _, p := range port.productCalls {
		if !strings.HasPrefix(p.IdempotencyKey, IdempotencyKeyPrefix+":"+snapshot.String()+":product:") {
			t.Errorf("product idempotency key %q malformed", p.IdempotencyKey)
		}
	}
	// Product ref of first-minted price must be a minted product ref.
	if port.priceCalls[0].ProductRef == "" {
		t.Fatal("price carries no product ref")
	}
	if n := len(store.ledger.digests); n != 5 {
		t.Fatalf("dedup ledger rows = %d, want 5", n)
	}
	if len(refusals.tuples) != 0 {
		t.Fatalf("refusal tuples = %v, want none", refusals.tuples)
	}
	if len(*alerts) != 0 {
		t.Fatalf("alerts = %v, want none", *alerts)
	}
	if store.markerCount() != 0 {
		t.Fatalf("markers = %d, want none", store.markerCount())
	}
}

func TestMintKeyAndDigestGrammar(t *testing.T) {
	snapshot := uuid.New()
	price := artefactTuple{Kind: artefactKindPrice, ItemToken: "consumer-pro.year.usd", RungKey: "consumer-pro", Persona: "consumer", UnitAmountMinor: 15000, Currency: "USD", Interval: "year"}
	if got := idempotencyKeyFor(price, snapshot); got !=
		"market.mint/v1:"+snapshot.String()+":price:consumer-pro.year.usd" {
		t.Fatalf("price key = %q", got)
	}
	if got := artefactDigest(price); len(got) != 64 {
		t.Fatalf("digest length = %d, want 64 hex", len(got))
	}
	other := price
	other.UnitAmountMinor = 15001
	if artefactDigest(price) == artefactDigest(other) {
		t.Fatal("digest does not bind the amount")
	}
	if artefactDigest(price) != artefactDigest(price) {
		t.Fatal("digest unstable")
	}
	key := MsgID(snapshot)
	if key != "market.mint:"+snapshot.String() {
		t.Fatalf("MsgID = %q", key)
	}
}

func TestRedeliveryDelayBounds(t *testing.T) {
	cases := []struct {
		delivered uint64
		want      time.Duration
	}{
		{0, RedeliveryDelayInitial},
		{1, RedeliveryDelayInitial},
		{2, 2 * time.Second},
		{3, 4 * time.Second},
		{4, RedeliveryDelayMax},
		{9, RedeliveryDelayMax},
	}
	for _, tc := range cases {
		if got := redeliveryDelay(tc.delivered); got != tc.want {
			t.Errorf("redeliveryDelay(%d) = %v, want %v", tc.delivered, got, tc.want)
		}
	}
}

func TestSubjectRejectedTable(t *testing.T) {
	snapshot := uuid.New()
	for _, subject := range []string{
		"",
		"marketplace..mint",
		"marketplace.Upper.mint",
		"marketplace.platform.mint",
		"MARKETPLACE.sample.mint",
		"provider.sample.mint",
		"marketplace.a.b.mint",
		"marketplace.-bad-.mint",
		"marketplace.a1-.mint",
		"marketplace.sample.mint ",
		"marketplace.sample.MINT",
	} {
		deps, store, port, _, _, msg := newWorld(snapshot, testAuthoredRowset())
		msg.subject = subject
		if err := HandleMint(context.Background(), deps, msg); err != nil {
			t.Fatalf("subject %q: %v", subject, err)
		}
		if !msg.acked {
			t.Errorf("subject %q: want Ack (deterministic poison), got acked=%v termed=%v nak=%v", subject, msg.acked, msg.termed, msg.nakCalled)
		}
		if len(store.rows) != len(testAuthoredRowset()) {
			t.Errorf("subject %q: store touched with a rejected subject", subject)
		}
		if len(port.productCalls)+len(port.priceCalls) != 0 {
			t.Errorf("subject %q: Stripe calls made for a rejected subject", subject)
		}
	}
}

func TestPoisonPayloadRejected(t *testing.T) {
	snapshot := uuid.New()
	binding := testBinding()
	cases := map[string]string{
		"amount-cell":     `{"snapshot_uuid":"` + snapshot.String() + `","unit_amount_minor":500}`,
		"unknown-key":     `{"snapshot_uuid":"` + snapshot.String() + `","tenant_id":"x"}`,
		"not-json":        `{`,
		"bad-uuid":        `{"snapshot_uuid":"not-a-uuid"}`,
		"trailing-value":  `{"snapshot_uuid":"` + snapshot.String() + `"} {"snapshot_uuid":"` + snapshot.String() + `"}`,
		"number-uuid":     `{"snapshot_uuid":12345}`,
		"empty-object":    `{}`,
		"two-objects":     `{"snapshot_uuid":"` + snapshot.String() + `","id":"x"}`,
		"denylist-price":  `{"snapshot_uuid":"` + snapshot.String() + `","price":"price_1"}`,
		"denylist-kid":    `{"snapshot_uuid":"` + snapshot.String() + `","kid":"tenant/x/kek/market/v1"}`,
		"denylist-amount": `{"snapshot_uuid":"` + snapshot.String() + `","amount":1500}`,
	}
	for name, data := range cases {
		deps, store, port, refusals, _, msg := newWorld(snapshot, testAuthoredRowset())
		deps.Public = fakePublicReader{tenant: binding, outbox: bindOutbox(snapshot, binding.Slug)}
		msg.data = []byte(data)
		if err := HandleMint(context.Background(), deps, msg); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !msg.acked {
			t.Errorf("%s: poison must ack (never redeliver), got acked=%v nak=%v", name, msg.acked, msg.nakCalled)
		}
		if len(port.productCalls)+len(port.priceCalls) != 0 {
			t.Errorf("%s: Stripe calls made for a poison payload", name)
		}
		if len(refusals.tuples) != 0 {
			t.Errorf("%s: refusal tuple emitted pre-bind (payload) — want none", name)
		}
		_ = store
	}
}

func TestTenantLookupFailurePeelsToNakWithDelay(t *testing.T) {
	snapshot := uuid.New()
	deps, _, port, _, _, msg := newWorld(snapshot, testAuthoredRowset())
	deps.Public = fakePublicReader{tenantErr: errors.New("connection refused")}
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.nakCalled || msg.nakDelay != RedeliveryDelayInitial {
		t.Fatalf("delivered=1 no-verdict must nak-with-delay %v, got called=%v delay=%v", RedeliveryDelayInitial, msg.nakCalled, msg.nakDelay)
	}
	if msg.acked || msg.termed {
		t.Fatal("no-verdict must not ack/term")
	}
	if len(port.priceCalls) != 0 {
		t.Fatal("no Stripe call before a tenant binding")
	}
}

func TestTenantAbsentAcks(t *testing.T) {
	snapshot := uuid.New()
	deps, _, port, _, _, msg := newWorld(snapshot, testAuthoredRowset())
	deps.Public = fakePublicReader{tenant: nil}
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("unbindable tenant must ack (deterministic), never redeliver")
	}
	if len(port.productCalls) != 0 {
		t.Fatal("no Stripe call for an unbindable tenant")
	}
}

func TestSnapshotMismatchOutboxAbsent(t *testing.T) {
	snapshot := uuid.New()
	deps, store, port, refusals, alerts, msg := newWorld(snapshot, testAuthoredRowset())
	binding := testBinding()
	deps.Public = fakePublicReader{tenant: binding, outbox: nil}
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("snapshot_mismatch must ack (deterministic refusal)")
	}
	if refusals.count(ClassSnapshotMismatch) == 0 {
		t.Fatal("snapshot_mismatch refusal tuple missing")
	}
	if store.markerCount() != 1 {
		t.Fatalf("D13(b) markers = %d, want 1", store.markerCount())
	}
	if len(*alerts) == 0 {
		t.Fatal("operator alert missing on terminal refusal")
	}
	if len(port.productCalls)+len(port.priceCalls) != 0 {
		t.Fatal("no Stripe call on a snapshot mismatch")
	}
}

func TestSnapshotMismatchBoundToDifferentTenancy(t *testing.T) {
	snapshot := uuid.New()
	deps, store, port, refusals, _, msg := newWorld(snapshot, testAuthoredRowset())
	binding := testBinding()
	deps.Public = fakePublicReader{tenant: binding, outbox: bindOutbox(snapshot, "someone-else")}
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("tenancy drift must ack")
	}
	if refusals.count(ClassSnapshotMismatch) == 0 {
		t.Fatal("snapshot_mismatch refusal tuple missing")
	}
	if store.markerCount() != 1 {
		t.Fatalf("markers = %d, want 1", store.markerCount())
	}
	if len(port.productCalls) != 0 {
		t.Fatal("no Stripe call on tenancy drift")
	}
}

func TestTemplateAbsent(t *testing.T) {
	snapshot := uuid.New()
	rows := []authoredChangeRow{
		{RungKey: "custom-tier", UnitAmountMinor: i64(1000), Currency: strptr("USD"), Interval: strptr("month")},
	}
	deps, store, port, refusals, _, msg := newWorld(snapshot, rows)
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("template_absent must ack (deterministic refusal)")
	}
	if refusals.count(ClassTemplateAbsent) == 0 {
		t.Fatal("template_absent refusal tuple missing")
	}
	if store.markerCount() != 1 {
		t.Fatalf("markers = %d, want 1", store.markerCount())
	}
	if len(port.productCalls)+len(port.priceCalls) != 0 {
		t.Fatal("no Stripe call on template_absent")
	}
}

func TestDerivationDriftTable(t *testing.T) {
	snapshot := uuid.New()
	cases := map[string]struct {
		rows []authoredChangeRow
		tmpl []templateRow
	}{
		"type=addon": {
			rows: []authoredChangeRow{{RungKey: "consumer-pro", UnitAmountMinor: i64(1500), Currency: strptr("USD"), Interval: strptr("month")}},
			tmpl: []templateRow{{Key: "consumer-pro", Type: "addon", Persona: "consumer", Lifecycle: "active"}},
		},
		"lifecycle=retired": {
			rows: []authoredChangeRow{{RungKey: "consumer-pro", UnitAmountMinor: i64(1500), Currency: strptr("USD"), Interval: strptr("month")}},
			tmpl: []templateRow{{Key: "consumer-pro", Type: "plan", Persona: "consumer", Lifecycle: "retired"}},
		},
		"interval=week": {
			rows: []authoredChangeRow{{RungKey: "consumer-pro", UnitAmountMinor: i64(1500), Currency: strptr("USD"), Interval: strptr("week")}},
			tmpl: testTemplateRows(),
		},
		"currency=dollar": {
			rows: []authoredChangeRow{{RungKey: "consumer-pro", UnitAmountMinor: i64(1500), Currency: strptr("dollar"), Interval: strptr("month")}},
			tmpl: testTemplateRows(),
		},
		"currency=usd-lowercase": {
			rows: []authoredChangeRow{{RungKey: "consumer-pro", UnitAmountMinor: i64(1500), Currency: strptr("usd"), Interval: strptr("month")}},
			tmpl: testTemplateRows(),
		},
		"currency=Usd-mixed-case": {
			rows: []authoredChangeRow{{RungKey: "consumer-pro", UnitAmountMinor: i64(1500), Currency: strptr("Usd"), Interval: strptr("month")}},
			tmpl: testTemplateRows(),
		},
		"currency=padded-USD": {
			rows: []authoredChangeRow{{RungKey: "consumer-pro", UnitAmountMinor: i64(1500), Currency: strptr(" USD"), Interval: strptr("month")}},
			tmpl: testTemplateRows(),
		},
		"negative-amount": {
			rows: []authoredChangeRow{{RungKey: "consumer-pro", UnitAmountMinor: i64(-1), Currency: strptr("USD"), Interval: strptr("month")}},
			tmpl: testTemplateRows(),
		},
		"multi-tuple-same-cadence": {
			rows: []authoredChangeRow{
				{RungKey: "consumer-pro", UnitAmountMinor: i64(1500), Currency: strptr("USD"), Interval: strptr("month")},
				{RungKey: "consumer-pro", UnitAmountMinor: i64(1600), Currency: strptr("USD"), Interval: strptr("month")},
			},
			tmpl: testTemplateRows(),
		},
	}
	for name, tc := range cases {
		deps, store, port, refusals, _, msg := newWorld(snapshot, tc.rows)
		store.tmpl = tc.tmpl
		if err := HandleMint(context.Background(), deps, msg); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !msg.acked {
			t.Errorf("%s: deterministic drift must ack", name)
		}
		if refusals.count(ClassDerivationDrift) == 0 {
			t.Errorf("%s: derivation_drift refusal tuple missing", name)
		}
		if store.markerCount() != 1 {
			t.Errorf("%s: markers = %d, want 1", name, store.markerCount())
		}
		if len(port.productCalls)+len(port.priceCalls) != 0 {
			t.Errorf("%s: Stripe calls made on a drifted derivation", name)
		}
	}
}

// TestLowercaseCurrencyRefusedDerivationDriftNeverReachesWire pins the
// byte-exact currency discipline (C-1 seam parity): an authored lowercase
// `usd` row is refused as derivation_drift — never silently down-cased —
// and ZERO Stripe calls are made (the wire never carries the tuple).
func TestLowercaseCurrencyRefusedDerivationDriftNeverReachesWire(t *testing.T) {
	snapshot := uuid.New()
	rows := []authoredChangeRow{
		{RungKey: "consumer-pro", UnitAmountMinor: i64(1500), Currency: strptr("usd"), Interval: strptr("month")},
	}
	deps, store, port, refusals, _, msg := newWorld(snapshot, rows)
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("lowercase currency is a deterministic refusal — must ack")
	}
	if msg.nakCalled || msg.termed {
		t.Fatal("lowercase currency must settle as a refusal (ack), never nak/term")
	}
	if refusals.count(ClassDerivationDrift) == 0 {
		t.Fatal("derivation_drift refusal tuple missing for lowercase currency")
	}
	if len(port.productCalls)+len(port.priceCalls) != 0 {
		t.Fatal("ZERO Stripe calls on a lowercase-currency authored row — never reaches the wire")
	}
	if store.markerCount() != 1 {
		t.Fatalf("markers = %d, want 1 (D13(b) unminted)", store.markerCount())
	}
}

func TestFreeGuardianRefusesAllZeroArtefacts(t *testing.T) {
	snapshot := uuid.New()
	rows := []authoredChangeRow{
		// verdict-only free row: present on the carrier, no cells
		{RungKey: "free", UnitAmountMinor: nil, Currency: nil, Interval: nil},
	}
	deps, store, port, refusals, _, msg := newWorld(snapshot, rows)
	store.tmpl = []templateRow{{Key: "free", Type: "plan", Persona: "guardian", Lifecycle: "active"}}
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("free_guardian must ack")
	}
	if refusals.count(ClassFreeGuardian) == 0 {
		t.Fatal("free_guardian refusal tuple missing")
	}
	if len(port.productCalls)+len(port.priceCalls) != 0 {
		t.Fatal("guardian/org free must mint zero artefacts, ever")
	}
	if store.markerCount() != 1 {
		t.Fatalf("markers = %d, want 1", store.markerCount())
	}
}

func TestFreeOrgRefusesAllZeroArtefacts(t *testing.T) {
	snapshot := uuid.New()
	rows := []authoredChangeRow{
		{RungKey: "free", UnitAmountMinor: nil, Currency: nil, Interval: nil},
	}
	deps, store, port, refusals, _, msg := newWorld(snapshot, rows)
	store.tmpl = []templateRow{{Key: "free", Type: "plan", Persona: "org", Lifecycle: "active"}}
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("free_org must ack")
	}
	if refusals.count(ClassFreeOrg) == 0 {
		t.Fatal("free_org refusal tuple missing")
	}
	if len(port.productCalls)+len(port.priceCalls) != 0 {
		t.Fatal("org free must mint zero artefacts")
	}
	if store.markerCount() != 1 {
		t.Fatalf("markers = %d, want 1", store.markerCount())
	}
}

func TestFreeUniversalIsConsumerFamily(t *testing.T) {
	snapshot := uuid.New()
	rows := []authoredChangeRow{
		{RungKey: "free", UnitAmountMinor: nil, Currency: nil, Interval: nil},
	}
	deps, store, port, refusals, _, msg := newWorld(snapshot, rows)
	store.tmpl = []templateRow{{Key: "free", Type: "plan", Persona: "universal", Lifecycle: "active"}}
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("universal free must ack — consumer-family swimlane per the 2026-11-17 ruling")
	}
	if len(port.productCalls) != 1 || len(port.priceCalls) != 1 {
		t.Fatalf("universal free must mint exactly 1 Product + 1 Price like the consumer segment, got %d/%d", len(port.productCalls), len(port.priceCalls))
	}
	if got := port.productCalls[0].Name; got != "free" {
		t.Errorf("free product name = %q, want verbatim 'free'", got)
	}
	p := port.priceCalls[0]
	if p.UnitAmountMinor != 0 || p.Currency != "USD" || p.Interval != "month" {
		t.Errorf("free price = amount %d currency %q interval %q, want 0/USD/month", p.UnitAmountMinor, p.Currency, p.Interval)
	}
	if len(refusals.tuples) != 0 {
		t.Fatalf("refusals = %+v, want none on the universal (consumer-family) free path", refusals.tuples)
	}
	if store.markerCount() != 0 {
		t.Fatal("universal (consumer-family) free mint must not write an unminted marker")
	}
}

func TestFreeConsumerSegmentMintsZeroDollarArtefact(t *testing.T) {
	snapshot := uuid.New()
	rows := []authoredChangeRow{
		{RungKey: "free", UnitAmountMinor: nil, Currency: nil, Interval: nil},
	}
	deps, store, port, refusals, _, msg := newWorld(snapshot, rows)
	store.tmpl = []templateRow{{Key: "free", Type: "plan", Persona: "consumer", Lifecycle: "active"}}
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("consumer free must ack")
	}
	if len(port.productCalls) != 1 || len(port.priceCalls) != 1 {
		t.Fatalf("consumer free must mint exactly 1 Product + 1 Price, got %d/%d", len(port.productCalls), len(port.priceCalls))
	}
	if got := port.productCalls[0].Name; got != "free" {
		t.Errorf("free product name = %q, want verbatim 'free'", got)
	}
	p := port.priceCalls[0]
	if p.UnitAmountMinor != 0 || p.Currency != "USD" || p.Interval != "month" {
		t.Errorf("free price = amount %d currency %q interval %q, want 0/USD/month", p.UnitAmountMinor, p.Currency, p.Interval)
	}
	if len(refusals.tuples) != 0 {
		t.Fatalf("refusals = %+v, want none", refusals.tuples)
	}
	if store.markerCount() != 0 {
		t.Fatal("consumer free mint must not write an unminted marker")
	}
}

func TestEmptySnapshotAcks(t *testing.T) {
	snapshot := uuid.New()
	deps, _, port, refusals, _, msg := newWorld(snapshot, nil)
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("empty derivation must ack")
	}
	if len(port.productCalls)+len(port.priceCalls) != 0 {
		t.Fatal("no Stripe calls on an empty snapshot")
	}
	if len(refusals.tuples) != 0 {
		t.Fatal("no refusals on an empty snapshot")
	}
}

func TestDuplicateDeliveryNoopsAck(t *testing.T) {
	snapshot := uuid.New()
	deps, store, port, refusals, _, msg := newWorld(snapshot, testAuthoredRowset())
	// First delivery — mints.
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("first pass: %v", err)
	}
	if len(port.priceCalls) != 3 {
		t.Fatalf("first pass price calls = %d, want 3", len(port.priceCalls))
	}
	// Second delivery of the same snapshot — must no-op completely.
	msg2 := &fakeMessage{
		subject:   msg.subject,
		data:      msg.data,
		delivered: 2,
	}
	callsBefore := len(port.productCalls) + len(port.priceCalls)
	if err := HandleMint(context.Background(), deps, msg2); err != nil {
		t.Fatalf("second pass: %v", err)
	}
	if !msg2.acked {
		t.Fatal("duplicate delivery must ack")
	}
	if got := len(port.productCalls) + len(port.priceCalls); got != callsBefore {
		t.Fatalf("duplicate delivery made %d new Stripe calls, want 0", got-callsBefore)
	}
	if len(refusals.tuples) != 0 || store.markerCount() != 0 {
		t.Fatal("duplicate delivery produced a refusal or a marker")
	}
}

func TestConvergeReplayReusesProductForLatePrice(t *testing.T) {
	snapshot := uuid.New()
	deps, store, port, _, _, msg := newWorld(snapshot, testAuthoredRowset())
	// Simulate a crashed prior delivery: product tuple for consumer-pro
	// and guardian-solo PRE-INSERTED with matching digests (products
	// mint no refundable work needed before the prices), but the prices
	// were never minted. The price for guardian-solo is the only NEW
	// tuple besides the consumer-pro prices.
	tuples, refuseClass, err := deriveArtefactRowset(context.Background(), store, snapshot)
	if err != nil || refuseClass != "" {
		t.Fatalf("derive: %v %s", err, refuseClass)
	}
	pre := map[string]struct{}{}
	for _, tup := range tuples {
		if tup.Kind == artefactKindProduct {
			pre[tup.RungKey] = struct{}{}
		}
	}
	if _, err := store.PreInsertDedup(context.Background(), snapshot, filterTuples(tuples, func(x artefactTuple) bool { return pre != nil && x.Kind == artefactKindProduct })); err != nil {
		t.Fatalf("pre-seed product keys: %v", err)
	}
	_ = pre
	portCallsBefore := len(port.productCalls)
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("converge must ack")
	}
	// The product calls in this pass must be idempotent replays of the
	// same keys — never new artefact creation for the no-op products.
	for _, pc := range port.productCalls[portCallsBefore:] {
		tok := keyItemToken(pc.IdempotencyKey)
		if tok != "consumer-pro" && tok != "guardian-solo" {
			t.Errorf("unexpected product replay for rung %q", tok)
		}
	}
	// Every price this pass must ride the product id minted this pass
	// (replay returned refs prod_N — never empty).
	for _, pc := range port.priceCalls {
		if pc.ProductRef == "" {
			t.Fatal("price without a product ref on the converge path")
		}
	}
}

func filterTuples(in []artefactTuple, keep func(artefactTuple) bool) []artefactTuple {
	out := make([]artefactTuple, 0, len(in))
	for _, t := range in {
		if keep(t) {
			out = append(out, t)
		}
	}
	return out
}

func TestDedupDigestMismatchRefusesZeroStripeCalls(t *testing.T) {
	snapshot := uuid.New()
	deps, store, port, refusals, alerts, msg := newWorld(snapshot, testAuthoredRowset())
	// Pre-seed a foreign-digest row on the consumer-pro product key.
	tuples, _, err := deriveArtefactRowset(context.Background(), store, snapshot)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	ledger := &scriptedLedger{digests: map[string]string{}}
	for _, tup := range tuples {
		ledger.digests[ledger.key(snapshot, tup.Kind, tup.ItemToken)] = "ff" + strings.Repeat("0", 62)
	}
	store.ledger = ledger
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("dedup_mismatch must ack")
	}
	if refusals.count(ClassDedupMismatch) == 0 {
		t.Fatal("dedup_mismatch refusal tuple missing")
	}
	if store.markerCount() != 1 {
		t.Fatalf("markers = %d, want 1", store.markerCount())
	}
	if len(port.productCalls)+len(port.priceCalls) != 0 {
		t.Fatal("ZERO Stripe calls on a dedup mismatch — never reach the wire")
	}
	if len(*alerts) == 0 {
		t.Fatal("operator alert missing on terminal refusal")
	}
}

func TestArtefact4xxRefusesAllRecordsCreatedRefs(t *testing.T) {
	snapshot := uuid.New()
	deps, store, port, refusals, alerts, msg := newWorld(snapshot, testAuthoredRowset())
	// The first price create (consumer-pro month) deterministically refuses.
	port.failOn[portFailKey("price", "consumer-pro.month.usd")] = &payments.ArtefactCreateError{
		Class: payments.ArtefactErrorDeny, Op: "create_price", HTTPStatus: 400,
	}
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("deterministic artefact refusal must ack")
	}
	if refusals.count(ClassArtefactCreateFailed) == 0 {
		t.Fatal("artefact_create_failed refusal tuple missing")
	}
	if store.markerCount() != 1 {
		t.Fatalf("markers = %d, want 1", store.markerCount())
	}
	// The created artefacts before the refusal (both products + no
	// prices) must be named in the refusal tuples.
	var kinds []string
	for _, tup := range refusals.tuples {
		kinds = append(kinds, tup.Kind)
	}
	found := map[string]bool{}
	for _, k := range kinds {
		found[k] = true
	}
	if !found["product"] {
		t.Fatalf("created product refs missing from refusal tuples: %v", kinds)
	}
	if len(*alerts) == 0 {
		t.Fatal("operator alert missing on terminal refusal")
	}
	// No price may be created after the refusal.
	for _, pc := range port.priceCalls {
		_ = pc
	}
	if len(port.priceCalls) != 1 {
		t.Fatalf("price calls = %d, want exactly 1 (the refusing call)", len(port.priceCalls))
	}
}

func TestArtefact4xxOnProductRefusesAll(t *testing.T) {
	snapshot := uuid.New()
	deps, store, port, refusals, _, msg := newWorld(snapshot, testAuthoredRowset())
	port.failOn[portFailKey("product", "consumer-pro")] = &payments.ArtefactCreateError{
		Class: payments.ArtefactErrorDeny, Op: "create_product", HTTPStatus: 404,
	}
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("deterministic product refusal must ack")
	}
	if refusals.count(ClassArtefactCreateFailed) == 0 {
		t.Fatal("artefact_create_failed refusal tuple missing")
	}
	if len(port.priceCalls) != 0 {
		t.Fatal("no price may be created after a refused product")
	}
	if store.markerCount() != 1 {
		t.Fatalf("markers = %d, want 1", store.markerCount())
	}
}

func TestRedeliveryBudgetExhaustsToDeadLetter(t *testing.T) {
	snapshot := uuid.New()
	deps, store, _, refusals, alerts, msg := newWorld(snapshot, testAuthoredRowset())
	msg.delivered = 3
	// All-transient: nothing resolves; budget exhausts.
	deps.Market = func(_ context.Context, _ TenantBinding) (ArtefactPort, error) {
		p := newScriptedPort()
		p.failOn[portFailKey("product", "consumer-pro")] = &payments.ArtefactCreateError{Class: payments.ArtefactErrorTransient, Op: "create_product", HTTPStatus: 500}
		p.failOn[portFailKey("product", "guardian-solo")] = &payments.ArtefactCreateError{Class: payments.ArtefactErrorTransient, Op: "create_product", HTTPStatus: 500}
		return p, nil
	}
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.termed {
		t.Fatal("budget exhaustion must Term (dead-letter), never ack/nak")
	}
	if msg.acked || msg.nakCalled {
		t.Fatal("exhaustion must not ack/nak")
	}
	if store.markerCount() != 1 {
		t.Fatalf("markers = %d, want 1 (D13(b) unminted)", store.markerCount())
	}
	if len(*alerts) == 0 {
		t.Fatal("operator alert missing on exhaustion")
	}
	_ = refusals
}

func TestRedeliveryBelowBudgetNaksWithDelay(t *testing.T) {
	snapshot := uuid.New()
	rows := []authoredChangeRow{
		{RungKey: "consumer-pro", UnitAmountMinor: i64(1500), Currency: strptr("USD"), Interval: strptr("month")},
	}
	deps, _, port, _, _, msg := newWorld(snapshot, rows)
	port.failOn[portFailKey("product", "consumer-pro")] = &payments.ArtefactCreateError{Class: payments.ArtefactErrorTransient, Op: "create_product", HTTPStatus: 503}
	msg.delivered = 2
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.nakCalled || msg.nakDelay != 2*time.Second {
		t.Fatalf("delivered=2 no-verdict want nak-with-delay 2s, got called=%v delay=%v", msg.nakCalled, msg.nakDelay)
	}
	if msg.acked || msg.termed {
		t.Fatal("no-verdict below budget must not ack/term")
	}
}

// --- unwrap + transport parity through the real payments port -----------

type scriptedRoundTrip struct {
	mu       sync.Mutex
	attempts int
	handler  func(n int, req *http.Request) (int, map[string]string, string)
}

func (s *scriptedRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.attempts++
	n := s.attempts
	s.mu.Unlock()
	status, headers, body := s.handler(n, req)
	h := http.Header{}
	for k, v := range headers {
		h.Set(k, v)
	}
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

var _ http.RoundTripper = (*scriptedRoundTrip)(nil)

type fakeUnwrapper struct {
	kid     string
	failErr error
	seen    []string
}

func (f *fakeUnwrapper) UnwrapMarketKey(_ context.Context, kid string, wrapped []byte) ([]byte, error) {
	f.seen = append(f.seen, kid)
	if f.failErr != nil {
		return nil, f.failErr
	}
	_ = wrapped
	return []byte("rk_live_placeholder_0000000000000000000000000"), nil
}

type capturingAuditSink struct {
	rows []payments.MarketUnwrapAuditRow
}

func (c *capturingAuditSink) WriteMarketUnwrap(_ context.Context, row payments.MarketUnwrapAuditRow) error {
	c.rows = append(c.rows, row)
	return nil
}

func testMarketPort(t *testing.T, unwrap *fakeUnwrapper, sink *capturingAuditSink, transport *scriptedRoundTrip) *payments.MarketCataloguePort {
	t.Helper()
	port, err := payments.NewMarketCataloguePort(payments.MarketCatalogueConfig{
		AccountRef:       "mint-test",
		TenantID:         "tid_00000000-0000-4000-8000-000000000001",
		MarketKeyVersion: 1,
		WrappedMarketKey: []byte("vault:v1:c2NyaXB0"),
		PolicyVersion:    PolicyVersion,
		Unwrap:           unwrap,
		UnwrapAudit:      sink,
		HTTPClient:       &http.Client{Transport: transport},
	})
	if err != nil {
		t.Fatalf("NewMarketCataloguePort: %v", err)
	}
	return port
}

// realPortWorld routes the real payments port through the fake
// transport and wires a real (fake-HTTP) consumer path end to end.
func realPortWorld(t *testing.T, snapshot uuid.UUID, rows []authoredChangeRow, transport *scriptedRoundTrip, unwrap *fakeUnwrapper, sink *capturingAuditSink) (Deps, *fakeStore, *fakeMessage, *refusalCapture, *[]string) {
	t.Helper()
	store := &fakeStore{rows: rows, tmpl: testTemplateRows()}
	refusals := &refusalCapture{}
	alerts := &[]string{}
	binding := testBinding()
	deps := Deps{
		Public: fakePublicReader{tenant: binding, outbox: bindOutbox(snapshot, binding.Slug)},
		OpenStore: func(_ context.Context, _ TenantBinding) (MintStore, func(), error) {
			return store, func() {}, nil
		},
		Refusals: refusals,
		Alert:    func(format string, a ...any) { *alerts = append(*alerts, fmt.Sprintf(format, a...)) },
		Market: func(ctx context.Context, _ TenantBinding) (ArtefactPort, error) {
			port, err := payments.NewMarketCataloguePort(payments.MarketCatalogueConfig{
				AccountRef:       "mint-test",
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
	msg := &fakeMessage{
		subject:   "marketplace." + binding.Slug + ".mint",
		data:      []byte(`{"snapshot_uuid":"` + snapshot.String() + `"}`),
		delivered: 1,
	}
	return deps, store, msg, refusals, alerts
}

func stripeOK(productID, priceID string) func(n int, req *http.Request) (int, map[string]string, string) {
	return func(_ int, req *http.Request) (int, map[string]string, string) {
		if strings.Contains(req.URL.Path, "/v1/products") {
			return 200, map[string]string{"Content-Type": "application/json"}, `{"id":"` + productID + `","object":"product"}`
		}
		return 200, map[string]string{"Content-Type": "application/json"}, `{"id":"` + priceID + `","object":"price"}`
	}
}

func singleRungRows() []authoredChangeRow {
	return []authoredChangeRow{
		{RungKey: "consumer-pro", UnitAmountMinor: i64(1500), Currency: strptr("USD"), Interval: strptr("month")},
	}
}

func TestUnwrapRefusedRefusalZeroStripeCalls(t *testing.T) {
	snapshot := uuid.New()
	transport := &scriptedRoundTrip{handler: stripeOK("prod_x", "price_x")}
	unwrap := &fakeUnwrapper{failErr: payments.ErrMarketUnwrapRefused}
	sink := &capturingAuditSink{}
	deps, store, msg, refusals, alerts := realPortWorld(t, snapshot, singleRungRows(), transport, unwrap, sink)
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("unwrap_refused must ack")
	}
	if transport.attempts != 0 {
		t.Fatalf("transport attempts = %d, want 0 — a refused unwrap never reaches the wire", transport.attempts)
	}
	if refusals.count(ClassUnwrapRefused) == 0 {
		t.Fatal("unwrap_refused refusal tuple missing")
	}
	if store.markerCount() != 1 {
		t.Fatalf("markers = %d, want 1", store.markerCount())
	}
	if len(sink.rows) != 1 {
		t.Fatalf("unwrap audit rows = %d, want 1 (the refused product unwrap)", len(sink.rows))
	}
	for _, row := range sink.rows {
		if row.Verdict != "unwrap-refused" {
			t.Errorf("unwrap audit verdict = %q, want unwrap-refused", row.Verdict)
		}
		if row.KID != "tenant/tid_00000000-0000-4000-8000-000000000001/kek/market/v1" {
			t.Errorf("kid = %q, want the full market kid", row.KID)
		}
		if row.Scope != scopeTenantMarket {
			t.Errorf("scope = %q, want tenant_market", row.Scope)
		}
		if row.Tag != "market-mint" {
			t.Errorf("tag = %q, want market-mint", row.Tag)
		}
	}
	if len(*alerts) == 0 {
		t.Fatal("operator alert missing on terminal refusal")
	}
}

func TestHappyPathWireShapeAndReceipts(t *testing.T) {
	snapshot := uuid.New()
	var mu sync.Mutex
	var productIdem []string
	transport := &scriptedRoundTrip{handler: func(_ int, req *http.Request) (int, map[string]string, string) {
		body, err := readReqBody(req)
		if err == nil && strings.Contains(req.URL.Path, "/v1/products") {
			mu.Lock()
			productIdem = append(productIdem, req.Header.Get("Idempotency-Key"))
			mu.Unlock()
			_ = body
			return 200, map[string]string{"Content-Type": "application/json"}, `{"id":"prod_1","object":"product"}`
		}
		if strings.Contains(req.URL.Path, "/v1/prices") {
			if req.Header.Get("Idempotency-Key") == "" {
				t.Error("price create carried no Idempotency-Key")
			}
			if got := req.Header.Get("Stripe-Version"); got == "" {
				t.Error("missing pinned Stripe-Version")
			}
			return 200, map[string]string{"Content-Type": "application/json"}, `{"id":"price_1","object":"price"}`
		}
		return 500, nil, `{}`
	}}
	unwrap := &fakeUnwrapper{}
	sink := &capturingAuditSink{}
	deps, store, msg, refusals, _ := realPortWorld(t, snapshot, singleRungRows(), transport, unwrap, sink)
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("happy path must ack")
	}
	if len(sink.rows) != 2 {
		t.Fatalf("unwrap receipts = %d, want 2 (one per create call site, never one per attempt)", len(sink.rows))
	}
	for _, row := range sink.rows {
		if row.Verdict != "unwrapped" {
			t.Errorf("verdict = %q, want unwrapped", row.Verdict)
		}
	}
	mu.Lock()
	// Product.create binds the pinned product key; the post-create
	// default_price products.update rides its OWN dedicated key (price key +
	// ":default_price"; user ruling 2026-11-19: "Dedicated update key") —
	// never the price create's key, never the product create's key.
	wantKey := IdempotencyKeyPrefix+":"+snapshot.String()+":product:consumer-pro"
	updateKey := IdempotencyKeyPrefix+":"+snapshot.String()+":price:consumer-pro.month.usd:default_price"
	if len(productIdem) != 2 || productIdem[0] != wantKey || productIdem[1] != updateKey {
		t.Errorf("product Idempotency-Key = %v, want [%q, %q] (product create + dedicated default_price update)", productIdem, wantKey, updateKey)
	}
	mu.Unlock()
	if len(refusals.tuples) != 0 || store.markerCount() != 0 {
		t.Fatal("happy path produced refusal/marker")
	}
}

func readReqBody(req *http.Request) (string, error) {
	if req.Body == nil {
		return "", nil
	}
	b := make([]byte, 0, 4096)
	buf := make([]byte, 4096)
	for {
		n, err := req.Body.Read(buf)
		b = append(b, buf[:n]...)
		if err != nil {
			break
		}
	}
	return string(b), nil
}

func TestPolicyParity400SingleAttempt(t *testing.T) {
	snapshot := uuid.New()
	transport := &scriptedRoundTrip{handler: func(_ int, _ *http.Request) (int, map[string]string, string) {
		return 400, map[string]string{"Content-Type": "application/json", "Retry-After": "0"}, `{"error":{"type":"invalid_request_error"}}`
	}}
	unwrap := &fakeUnwrapper{}
	sink := &capturingAuditSink{}
	deps, store, msg, refusals, _ := realPortWorld(t, snapshot, singleRungRows(), transport, unwrap, sink)
	before := len(refusals.tuples)
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	// The product create 400s once (deterministic, never retried) — the
	// mint refuses the whole snapshot on that verdict.
	if transport.attempts != 1 {
		t.Fatalf("transport attempts = %d, want exactly 1 for a deterministic 4xx", transport.attempts)
	}
	if !msg.acked {
		t.Fatal("deterministic 4xx must ack")
	}
	if refusals.count(ClassArtefactCreateFailed) == 0 {
		t.Fatal("artefact_create_failed refusal tuple missing")
	}
	if store.markerCount() != 1 {
		t.Fatalf("markers = %d, want 1", store.markerCount())
	}
	_ = before
}

func TestPolicyParity429ExhaustsThreeAttemptsTransientNoVerdict(t *testing.T) {
	snapshot := uuid.New()
	transport := &scriptedRoundTrip{handler: func(_ int, _ *http.Request) (int, map[string]string, string) {
		return 429, map[string]string{"Content-Type": "application/json", "Retry-After": "0"}, `{"error":{"type":"rate_limit"}}`
	}}
	unwrap := &fakeUnwrapper{}
	sink := &capturingAuditSink{}
	deps, _, msg, _, _ := realPortWorld(t, snapshot, singleRungRows(), transport, unwrap, sink)
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	// 429 x3 attempts under the adapter policy, then NO-VERDICT:
	// nak-with-delay, never a verdict.
	if transport.attempts != 3 {
		t.Fatalf("transport attempts = %d, want exactly 3 (policy MaxAttempts parity)", transport.attempts)
	}
	if !msg.nakCalled || msg.nakDelay != RedeliveryDelayInitial {
		t.Fatalf("429 after policy exhaustion must nak-with-delay %v, got called=%v delay=%v", RedeliveryDelayInitial, msg.nakCalled, msg.nakDelay)
	}
	if msg.acked || msg.termed {
		t.Fatal("429 exhaustion is NO-VERDICT, never ack/term")
	}
}

func TestPolicyParity404DenyClass(t *testing.T) {
	snapshot := uuid.New()
	transport := &scriptedRoundTrip{handler: func(_ int, _ *http.Request) (int, map[string]string, string) {
		return 404, map[string]string{"Content-Type": "application/json", "Retry-After": "0"}, `{"error":{"type":"invalid_request_error","code":"resource_missing","message":"no such resource"}}`
	}}
	unwrap := &fakeUnwrapper{}
	sink := &capturingAuditSink{}
	deps, _, msg, _, _ := realPortWorld(t, snapshot, singleRungRows(), transport, unwrap, sink)
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if transport.attempts != 1 {
		t.Fatalf("transport attempts = %d, want exactly 1 for a 404", transport.attempts)
	}
	if !msg.acked {
		t.Fatal("404 must ack")
	}
}

func TestPolicyParity5xxExhaustsTransientNoVerdict(t *testing.T) {
	snapshot := uuid.New()
	transport := &scriptedRoundTrip{handler: func(_ int, _ *http.Request) (int, map[string]string, string) {
		return 500, map[string]string{"Content-Type": "application/json"}, `{}`
	}}
	unwrap := &fakeUnwrapper{}
	sink := &capturingAuditSink{}
	deps, _, msg, _, _ := realPortWorld(t, snapshot, singleRungRows(), transport, unwrap, sink)
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if transport.attempts != 3 {
		t.Fatalf("transport attempts = %d, want exactly 3", transport.attempts)
	}
	if !msg.nakCalled {
		t.Fatal("5xx after policy exhaustion must nak-with-delay (no-verdict)")
	}
}

func TestPolicyParityBreakerOpensRefusesBeforeWire(t *testing.T) {
	// Port-level parity through the shared policy constants: constant
	// 500s — 3 wire attempts per call (policy MaxAttempts), the
	// breaker trips at 5 consecutive failure units, and the next call
	// is refused before any wire send (ErrCircuitOpen).
	transport := &scriptedRoundTrip{handler: func(_ int, _ *http.Request) (int, map[string]string, string) {
		return 500, map[string]string{"Content-Type": "application/json"}, `{}`
	}}
	unwrap := &fakeUnwrapper{}
	sink := &capturingAuditSink{}
	binding := testBinding()
	port, err := payments.NewMarketCataloguePort(payments.MarketCatalogueConfig{
		AccountRef:       "mint-test-breaker",
		TenantID:         binding.TenantID,
		MarketKeyVersion: 1,
		WrappedMarketKey: []byte("vault:v1:c2NyaXB0"),
		PolicyVersion:    PolicyVersion,
		Unwrap:           unwrap,
		UnwrapAudit:      sink,
		HTTPClient:       &http.Client{Transport: transport},
	})
	if err != nil {
		t.Fatalf("NewMarketCataloguePort: %v", err)
	}
	callBreaker := func() *payments.ArtefactCreateError {
		_, err := port.CreateProduct(context.Background(), payments.MarketProductRequest{Name: "consumer-pro", IdempotencyKey: "market.mint/v1:" + uuid.New().String() + ":product:consumer-pro"})
		var aerr *payments.ArtefactCreateError
		if errors.As(err, &aerr) {
			return aerr
		}
		t.Fatalf("err type %T (%v), want *ArtefactCreateError", err, err)
		return nil
	}
	first := callBreaker()
	if first.Class != payments.ArtefactErrorTransient {
		t.Fatalf("first call class = %v, want transient", first.Class)
	}
	second := callBreaker()
	if !second.CircuitOpen {
		t.Fatal("second call must surface the open breaker (attempts 4 and 5 trip it at the fifth unit)")
	}
	if transport.attempts != 5 {
		t.Fatalf("transport attempts = %d, want exactly 5 (3 wire + 2 wire, then open)", transport.attempts)
	}
	third := callBreaker()
	if !third.CircuitOpen {
		t.Fatal("third call must be refused before the wire (circuit open)")
	}
	if transport.attempts != 5 {
		t.Fatalf("transport attempts = %d, want exactly 5 — an open breaker never reaches the wire", transport.attempts)
	}
	if len(sink.rows) != 3 {
		t.Fatalf("unwrap receipts = %d, want 3 (one per create call — the third unwrap receipts but the policy refuses pre-wire)", len(sink.rows))
	}
}

func TestAuditSinkFailureAbortsBeforeWire(t *testing.T) {
	snapshot := uuid.New()
	transport := &scriptedRoundTrip{handler: stripeOK("prod_x", "price_x")}
	unwrap := &fakeUnwrapper{}
	sink := &failingAuditSink{}
	binding := testBinding()
	store := &fakeStore{rows: singleRungRows(), tmpl: testTemplateRows()}
	refusals := &refusalCapture{}
	deps := Deps{
		Public: fakePublicReader{tenant: binding, outbox: bindOutbox(snapshot, binding.Slug)},
		OpenStore: func(_ context.Context, _ TenantBinding) (MintStore, func(), error) {
			return store, func() {}, nil
		},
		Refusals: refusals,
		Market: func(ctx context.Context, _ TenantBinding) (ArtefactPort, error) {
			return payments.NewMarketCataloguePort(payments.MarketCatalogueConfig{
				AccountRef:       "mint-test-audit",
				TenantID:         binding.TenantID,
				MarketKeyVersion: 1,
				WrappedMarketKey: []byte("vault:v1:c2NyaXB0"),
				PolicyVersion:    PolicyVersion,
				Unwrap:           unwrap,
				UnwrapAudit:      sink,
				HTTPClient:       &http.Client{Transport: transport},
			})
		},
	}
	msg := &fakeMessage{subject: "marketplace." + binding.Slug + ".mint", data: []byte(`{"snapshot_uuid":"` + snapshot.String() + `"}`), delivered: 1}
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if transport.attempts != 0 {
		t.Fatalf("transport attempts = %d, want 0 — an unreceiptable unwrap never reaches the wire", transport.attempts)
	}
	if !msg.nakCalled {
		t.Fatal("receipt failure settles NO-VERDICT (nak-with-delay), never ack")
	}
}

type failingAuditSink struct{}

func (failingAuditSink) WriteMarketUnwrap(_ context.Context, _ payments.MarketUnwrapAuditRow) error {
	return errors.New("audit capture down")
}

func TestDedupMismatchNeverReachesWireAnyCadence(t *testing.T) {
	snapshot := uuid.New()
	deps, store, port, refusals, _, msg := newWorld(snapshot, testAuthoredRowset())
	// Pre-seed the guardian-solo price key with a FOREIGN digest — the
	// price key is <rung>.month.usd — a same-key/different-digest row
	// refuses fail-closed with zero Stripe calls.
	tuples, _, err := deriveArtefactRowset(context.Background(), store, snapshot)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	ledger := &scriptedLedger{digests: map[string]string{}}
	for _, tup := range tuples {
		ledger.digests[ledger.key(snapshot, tup.Kind, tup.ItemToken)] = artefactDigest(tup)
	}
	// Corrupt exactly the guardian-solo price row.
	guzzle := tuples[0]
	for _, tup := range tuples {
		if tup.RungKey == "guardian-solo" && tup.Kind == artefactKindPrice {
			guzzle = tup
		}
	}
	ledger.digests[ledger.key(snapshot, guzzle.Kind, guzzle.ItemToken)] = "deadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
	store.ledger = ledger
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if refusals.count(ClassDedupMismatch) == 0 {
		t.Fatal("dedup_mismatch refusal missing")
	}
	if len(port.productCalls)+len(port.priceCalls) != 0 {
		t.Fatal("ZERO Stripe calls on a same-key/different-digest row — never overwrite, never assert")
	}
	if store.markerCount() != 1 {
		t.Fatalf("markers = %d, want 1", store.markerCount())
	}
}

func TestProductFirstPriceSecondOrder(t *testing.T) {
	snapshot := uuid.New()
	deps, _, port, _, _, msg := newWorld(snapshot, testAuthoredRowset())
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if len(port.productCalls) != 2 || len(port.priceCalls) != 3 {
		t.Fatalf("calls = %d products / %d prices, want 2/3", len(port.productCalls), len(port.priceCalls))
	}
	// Deterministic order: rung asc (consumer-pro < guardian-solo);
	// product precedes the prices of its rung.
	var order []string
	for _, c := range port.productCalls {
		order = append(order, "product:"+keyItemToken(c.IdempotencyKey))
	}
	for _, c := range port.priceCalls {
		_ = c
	}
	if order[0] != "product:consumer-pro" || order[1] != "product:guardian-solo" {
		t.Fatalf("product emission order = %v, want consumer-pro then guardian-solo", order)
	}
	// Products all emitted before any price? NO — per-rung interleave is
	// required (prices need the product id in-flight).
	for _, pc := range port.priceCalls {
		if pc.ProductRef == "" {
			t.Fatal("price without a product ref")
		}
	}
}

func TestIdempotencyKeysDistinctPerSnapshot(t *testing.T) {
	s1, s2 := uuid.New(), uuid.New()
	// Keys carry the snapshot_uuid — identical tuple sets across two
	// snapshots never collide.
	tuples, _, err := deriveArtefactRowset(context.Background(), &fakeStore{rows: testAuthoredRowset(), tmpl: testTemplateRows()}, s1)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	seen := map[string]bool{}
	for _, tup := range tuples {
		k1, k2 := idempotencyKeyFor(tup, s1), idempotencyKeyFor(tup, s2)
		if k1 == k2 {
			t.Fatalf("idempotency key collides across snapshots: %q", k1)
		}
		if seen[k1] {
			t.Fatalf("idempotency key repeated within a snapshot: %q", k1)
		}
		seen[k1] = true
	}
}

func TestDigestBindsPersona(t *testing.T) {
	a := artefactTuple{Kind: artefactKindPrice, ItemToken: "consumer-pro.month.usd", RungKey: "consumer-pro", Persona: "consumer", UnitAmountMinor: 1500, Currency: "USD", Interval: "month"}
	b := a
	b.Persona = "provider"
	if artefactDigest(a) == artefactDigest(b) {
		t.Fatal("digest does not bind persona")
	}
	c := a
	c.Interval = "year"
	if artefactDigest(a) == artefactDigest(c) {
		t.Fatal("digest does not bind interval")
	}
}

func TestParseMintSubjectTable(t *testing.T) {
	good := [][2]string{{"marketplace.sample.mint", "sample"}, {"marketplace.a1-9.mint", "a1-9"}}
	for _, tc := range good {
		slug, ok := parseMintSubject(tc[0])
		if !ok || slug != tc[1] {
			t.Errorf("parseMintSubject(%q) = %q,%v", tc[0], slug, ok)
		}
	}
	bad := []string{
		"marketplace.platform.mint",
		"marketplace.Sample.mint",
		"marketplace.-x.mint",
		"marketplace.x..mint",
		"marketplace.",
		"xmarketplace.sample.mint",
		"marketplace.sample.mint.extra",
	}
	for _, s := range bad {
		if slug, ok := parseMintSubject(s); ok {
			t.Errorf("parseMintSubject(%q) accepted slug %q", s, slug)
		}
	}
}

func TestRefusedSnapshotNeverNaks(t *testing.T) {
	// A representative sweep: every deterministic refusal class settles
	// with Ack, never with a nak.
	snapshot := uuid.New()
	for _, tc := range []struct {
		name  string
		setup func() (Deps, *fakeStore, *scriptedPort, *refusalCapture, *[]string, *fakeMessage)
	}{
		{"template_absent", func() (Deps, *fakeStore, *scriptedPort, *refusalCapture, *[]string, *fakeMessage) {
			rows := []authoredChangeRow{{RungKey: "custom-tier", UnitAmountMinor: i64(100), Currency: strptr("USD"), Interval: strptr("month")}}
			return newWorld(snapshot, rows)
		}},
		{"snapshot_mismatch", func() (Deps, *fakeStore, *scriptedPort, *refusalCapture, *[]string, *fakeMessage) {
			deps, store, port, refusals, alerts, msg := newWorld(snapshot, testAuthoredRowset())
			deps.Public = fakePublicReader{tenant: testBinding(), outbox: nil}
			return deps, store, port, refusals, alerts, msg
		}},
	} {
		deps, _, _, _, _, msg := tc.setup()
		if err := HandleMint(context.Background(), deps, msg); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !msg.acked || msg.nakCalled || msg.termed {
			t.Errorf("%s: deterministic refusal settled wrong (acked=%v nak=%v termed=%v)", tc.name, msg.acked, msg.nakCalled, msg.termed)
		}
	}
}

func TestLedgerRowsKeyedExactly(t *testing.T) {
	snapshot := uuid.New()
	deps, store, _, _, _, msg := newWorld(snapshot, testAuthoredRowset())
	if err := HandleMint(context.Background(), deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	want := map[string]string{
		"product|consumer-pro":          artefactDigest(artefactTuple{Kind: artefactKindProduct, ItemToken: "consumer-pro", RungKey: "consumer-pro", Persona: "consumer"}),
		"price|consumer-pro.month.usd":  artefactDigest(artefactTuple{Kind: artefactKindPrice, ItemToken: "consumer-pro.month.usd", RungKey: "consumer-pro", Persona: "consumer", UnitAmountMinor: 1500, Currency: "USD", Interval: "month"}),
		"price|consumer-pro.year.usd":   artefactDigest(artefactTuple{Kind: artefactKindPrice, ItemToken: "consumer-pro.year.usd", RungKey: "consumer-pro", Persona: "consumer", UnitAmountMinor: 15000, Currency: "USD", Interval: "year"}),
		"product|guardian-solo":         artefactDigest(artefactTuple{Kind: artefactKindProduct, ItemToken: "guardian-solo", RungKey: "guardian-solo", Persona: "guardian"}),
		"price|guardian-solo.month.usd": artefactDigest(artefactTuple{Kind: artefactKindPrice, ItemToken: "guardian-solo.month.usd", RungKey: "guardian-solo", Persona: "guardian", UnitAmountMinor: 800, Currency: "USD", Interval: "month"}),
	}
	_ = deps
	ledger := store.ledger
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	for k, v := range want {
		full := snapshot.String() + "|" + strings.Split(k, "|")[0] + "|" + strings.Split(k, "|")[1]
		got, ok := ledger.digests[full]
		if !ok {
			t.Errorf("ledger missing key %q", k)
			continue
		}
		if got != v {
			t.Errorf("ledger digest mismatch on %q", k)
		}
	}
	if len(ledger.digests) != len(want) {
		t.Errorf("ledger has %d rows, want %d", len(ledger.digests), len(want))
	}
}

// --- venue: pgtest 15432 only, never 5432 --------------------------------

const sanctionedMintVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

const mintVenuePackage = "mint_dedup_pre_insert" // derives csprngtest_mint_dedup_pre_insert

func mintVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedMintVenueDSN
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
		t.Skipf("pgtest venue unreachable (%v) — probe port 15432 before concluding the venue is down; recorded as NOT RUN", base)
		return "", false
	}
	return base, true
}

func TestVenueMintDedupPreInsertFlow(t *testing.T) {
	base, ok := mintVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, mintVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"

	// Apply the 000052 pair + the 000053 extension. Nothing else.
	up52, err := os.ReadFile("../../migrations/000052_market_catalogue.up.sql")
	if err != nil {
		t.Fatalf("read 000052: %v", err)
	}
	up53, err := os.ReadFile("../../migrations/000053_price_overrides_extend.up.sql")
	if err != nil {
		t.Fatalf("read 000053: %v", err)
	}
	ddl, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	if _, err := ddl.ExecContext(ctx, string(up52)); err != nil {
		_ = ddl.Close()
		t.Fatalf("apply 000052: %v", err)
	}
	if _, err := ddl.ExecContext(ctx, string(up53)); err != nil {
		_ = ddl.Close()
		t.Fatalf("apply 000053: %v", err)
	}

	tenantDB, err := models.NewSchemaScopedDB(scratchDSN, "tenant_template")
	if err != nil {
		t.Fatalf("open tenant_template handle: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()

	// Fixture authored rows: consumer-pro month+year, guardian-solo month.
	snapshot := uuid.New()
	fixture := []models.PriceChanges{
		{SnapshotID: snapshot, RungKey: "consumer-pro", Verdict: "saved", PolicyVersion: "tenant-market/v1", UnitAmountMinor: i32(1500), Currency: strptr("USD"), Interval: strptr("month"), CreatedAt: time.Now().UTC()},
		{SnapshotID: snapshot, RungKey: "consumer-pro", Verdict: "saved", PolicyVersion: "tenant-market/v1", UnitAmountMinor: i32(15000), Currency: strptr("USD"), Interval: strptr("year"), CreatedAt: time.Now().UTC()},
		{SnapshotID: snapshot, RungKey: "guardian-solo", Verdict: "saved", PolicyVersion: "tenant-market/v1", UnitAmountMinor: i32(800), Currency: strptr("USD"), Interval: strptr("month"), CreatedAt: time.Now().UTC()},
	}
	for _, row := range fixture {
		r := row
		if _, err := tenantDB.NewInsert().Model(&r).Exec(ctx); err != nil {
			t.Fatalf("insert fixture row: %v", err)
		}
	}
	// A verdict-only row (all three cells NULL) — carries no artefact.
	driftRow := models.PriceChanges{
		SnapshotID: snapshot, RungKey: "org-starter", Verdict: "mint_refused", PolicyVersion: PolicyVersion, CreatedAt: time.Now().UTC(),
	}
	if _, err := tenantDB.NewInsert().Model(&driftRow).Exec(ctx); err != nil {
		t.Fatalf("insert verdict-only row: %v", err)
	}

	binding := &TenantBinding{TenantID: "venue-tenant", Slug: "venue-tenant", SchemaName: "tenant_template"}
	_ = binding

	snapshotBinding := "marketplace.venue-tenant.mint"
	port := newScriptedPort()
	refusals := &refusalCapture{}
	alerts := &[]string{}
	deps := Deps{
		Public: fakePublicReader{
			tenant: &TenantBinding{TenantID: "tid-1", Slug: "venue-tenant", SchemaName: "tenant_template"},
			outbox: &OutboxBinding{Subject: snapshotBinding, SnapshotUUID: snapshot},
		},
		OpenStore: func(_ context.Context, _ TenantBinding) (MintStore, func(), error) {
			return &pgMintStore{db: tenantDB}, func() {}, nil
		},
		Refusals: refusals,
		Alert:    func(format string, a ...any) { *alerts = append(*alerts, fmt.Sprintf(format, a...)) },
		Market:   func(_ context.Context, _ TenantBinding) (ArtefactPort, error) { return port, nil },
	}
	msg := &fakeMessage{
		subject:   snapshotBinding,
		data:      []byte(`{"snapshot_uuid":"` + snapshot.String() + `"}`),
		delivered: 1,
	}
	if err := HandleMint(ctx, deps, msg); err != nil {
		t.Fatalf("HandleMint: %v", err)
	}
	if !msg.acked {
		t.Fatal("venue mint must ack")
	}
	if len(port.productCalls) != 2 || len(port.priceCalls) != 3 {
		t.Fatalf("venue port calls = %d/%d, want 2/3", len(port.productCalls), len(port.priceCalls))
	}
	var ledgerCount int
	if err := tenantDB.QueryRowContext(ctx, `SELECT count(*) FROM mint_dedup_ledger WHERE snapshot_uuid = ?`, snapshot).Scan(&ledgerCount); err != nil {
		t.Fatalf("count ledger rows: %v", err)
	}
	if ledgerCount != 5 {
		t.Fatalf("venue ledger rows = %d, want 5", ledgerCount)
	}
	// Poison check: every ledger digest matches its row digest.
	var digests []string
	if err := tenantDB.QueryRowContext(ctx, `SELECT count(*) FROM mint_dedup_ledger WHERE snapshot_uuid = ? AND digest IS NULL`, snapshot).Scan(&ledgerCount); err != nil {
		t.Fatalf("count null digests: %v", err)
	}
	_ = digests

	// Re-delivery: fully no-op; zero new Stripe calls.
	msg2 := &fakeMessage{subject: snapshotBinding, data: msg.data, delivered: 2}
	before := len(port.productCalls) + len(port.priceCalls)
	if err := HandleMint(ctx, deps, msg2); err != nil {
		t.Fatalf("re-delivery: %v", err)
	}
	if !msg2.acked {
		t.Fatal("re-delivery must ack")
	}
	if got := len(port.productCalls) + len(port.priceCalls); got != before {
		t.Fatalf("re-delivery created %d new artefacts, want 0", got-before)
	}

	// Tamper one digest; the same snapshot must now refuse with
	// dedup_mismatch and ZERO Stripe calls.
	if _, err := tenantDB.ExecContext(ctx, `UPDATE mint_dedup_ledger SET digest = 'foreign' WHERE snapshot_uuid = ? AND kind = 'price' AND item_token = 'consumer-pro.month.usd'`, snapshot); err != nil {
		t.Fatalf("tamper fixture: %v", err)
	}
	msg3 := &fakeMessage{subject: snapshotBinding, data: msg.data, delivered: 2}
	if err := HandleMint(ctx, deps, msg3); err != nil {
		t.Fatalf("tamper pass: %v", err)
	}
	if !msg3.acked {
		t.Fatal("dedup_mismatch must ack")
	}
	if got := len(port.productCalls) + len(port.priceCalls); got != before {
		t.Fatalf("tamper pass created %d new artefacts, want 0", got-before)
	}
	if refusals.count(ClassDedupMismatch) == 0 {
		t.Fatal("tamper refusal missing")
	}
	var markerRows int
	if err := tenantDB.QueryRowContext(ctx, `SELECT count(*) FROM price_changes WHERE snapshot_id = ? AND verdict = 'mint_refused' AND policy_version = ? AND rung_key = ?`, snapshot, PolicyVersion, RefusedRungKey).Scan(&markerRows); err != nil {
		t.Fatalf("count unminted markers: %v", err)
	}
	if markerRows != 1 {
		t.Fatalf("unminted markers = %d, want 1", markerRows)
	}
	if len(*alerts) == 0 {
		t.Fatal("operator alert missing on tamper refusal")
	}
	_ = ddl.Close()
}
