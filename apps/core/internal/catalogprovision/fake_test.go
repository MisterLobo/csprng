package catalogprovision

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// --- order recorder: one interleaving stream for call-order assertions ---

type orderRecorder struct {
	mu  sync.Mutex
	seq []string
}

func (o *orderRecorder) add(s string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.seq = append(o.seq, s)
}

func (o *orderRecorder) snapshot() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]string, len(o.seq))
	copy(out, o.seq)
	return out
}

// --- fake Stripe client: in-memory, never a socket ---

type fakeStripeClient struct {
	mu                sync.Mutex
	products          []*ProductObject
	prices            []*PriceObject
	nextID            int
	livemode          bool
	ord               *orderRecorder
	failCreateProduct func(CreateProductParams) error
	failCreatePrice   func(CreatePriceParams) error
	mutateGetPrice    func(*PriceObject)
	mutateGetProduct  func(*ProductObject)
	listProductsErr   error
	listPricesErr     error
}

func newFakeStripeClient(livemode bool, ord *orderRecorder) *fakeStripeClient {
	return &fakeStripeClient{livemode: livemode, ord: ord}
}

func (f *fakeStripeClient) log(s string) { f.ord.add(s) }

func (f *fakeStripeClient) cloneProduct(p *ProductObject) *ProductObject {
	c := *p
	md := map[string]string{}
	for k, v := range p.Metadata {
		md[k] = v
	}
	c.Metadata = md
	return &c
}

func (f *fakeStripeClient) clonePrice(p *PriceObject) *PriceObject {
	c := *p
	md := map[string]string{}
	for k, v := range p.Metadata {
		md[k] = v
	}
	c.Metadata = md
	return &c
}

func (f *fakeStripeClient) FindProductByHandle(ctx context.Context, handle string) ([]ProductObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("find_product " + handle)
	out := []ProductObject{}
	for _, p := range f.products {
		if p.Active && p.Metadata[MetadataCatalogHandle] == handle {
			out = append(out, *f.cloneProduct(p))
		}
	}
	return out, nil
}

func (f *fakeStripeClient) FindPriceByLookupKey(ctx context.Context, lookupKey string) ([]PriceObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("find_price " + lookupKey)
	out := []PriceObject{}
	for _, p := range f.prices {
		if p.Active && p.LookupKey == lookupKey {
			out = append(out, *f.clonePrice(p))
		}
	}
	return out, nil
}

func (f *fakeStripeClient) GetProduct(ctx context.Context, id string) (*ProductObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("get_product " + id)
	for _, p := range f.products {
		if p.ID == id {
			c := f.cloneProduct(p)
			if f.mutateGetProduct != nil {
				f.mutateGetProduct(c)
			}
			return c, nil
		}
	}
	return nil, fmt.Errorf("product not found")
}

func (f *fakeStripeClient) GetPrice(ctx context.Context, id string) (*PriceObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("get_price " + id)
	for _, p := range f.prices {
		if p.ID == id {
			c := f.clonePrice(p)
			if f.mutateGetPrice != nil {
				f.mutateGetPrice(c)
			}
			return c, nil
		}
	}
	return nil, fmt.Errorf("price not found")
}

func (f *fakeStripeClient) ListActiveProducts(ctx context.Context) ([]ProductObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("list_products")
	if f.listProductsErr != nil {
		return nil, f.listProductsErr
	}
	out := []ProductObject{}
	for _, p := range f.products {
		if p.Active {
			out = append(out, *f.cloneProduct(p))
		}
	}
	return out, nil
}

func (f *fakeStripeClient) ListActivePrices(ctx context.Context) ([]PriceObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("list_prices")
	if f.listPricesErr != nil {
		return nil, f.listPricesErr
	}
	out := []PriceObject{}
	for _, p := range f.prices {
		if p.Active {
			out = append(out, *f.clonePrice(p))
		}
	}
	return out, nil
}

func (f *fakeStripeClient) CreateProduct(ctx context.Context, params CreateProductParams) (*ProductObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	handle := params.Metadata[MetadataCatalogHandle]
	f.log("create_product " + handle)
	if f.failCreateProduct != nil {
		if err := f.failCreateProduct(params); err != nil {
			return nil, err
		}
	}
	f.nextID++
	p := &ProductObject{
		Type:     KindProduct,
		ID:       fmt.Sprintf("prod_fake_%04d", f.nextID),
		Livemode: f.livemode,
		Active:   true,
		Metadata: map[string]string{},
	}
	for k, v := range params.Metadata {
		p.Metadata[k] = v
	}
	f.products = append(f.products, p)
	return f.cloneProduct(p), nil
}

func (f *fakeStripeClient) CreatePrice(ctx context.Context, params CreatePriceParams) (*PriceObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("create_price " + params.LookupKey)
	if f.failCreatePrice != nil {
		if err := f.failCreatePrice(params); err != nil {
			return nil, err
		}
	}
	f.nextID++
	p := &PriceObject{
		Type:          KindPrice,
		ID:            fmt.Sprintf("price_fake_%04d", f.nextID),
		ProductRef:    params.ProductRef,
		Livemode:      f.livemode,
		Active:        true,
		Currency:      params.Currency,
		UnitAmount:    params.UnitAmount,
		Interval:      params.Interval,
		IntervalCount: params.IntervalCount,
		LookupKey:     params.LookupKey,
		Metadata:      map[string]string{},
	}
	for k, v := range params.Metadata {
		p.Metadata[k] = v
	}
	f.prices = append(f.prices, p)
	return f.clonePrice(p), nil
}

var _ CatalogStripeClient = (*fakeStripeClient)(nil)
var _ ReadOnlyCatalogClient = (*fakeStripeClient)(nil)

// --- fake plans reader / presence writer ---

type fakePlansReader struct {
	rows []PlanRow
	err  error
}

func (f fakePlansReader) ListSellableKeys(ctx context.Context) ([]PlanRow, error) {
	return f.rows, f.err
}

type fakePresenceWriter struct {
	rows     map[string]bool
	ord      *orderRecorder
	failKeys map[string]error
}

func newFakePresenceWriter(ord *orderRecorder) *fakePresenceWriter {
	return &fakePresenceWriter{rows: map[string]bool{}, ord: ord, failKeys: map[string]error{}}
}

func (f *fakePresenceWriter) SetPricePresent(ctx context.Context, planKey string, present bool) error {
	if err, ok := f.failKeys[planKey]; ok {
		return err
	}
	f.ord.add("flip " + planKey)
	f.rows[planKey] = present
	return nil
}

// --- fake manifest store / verdict store ---

type fakeManifestStore struct {
	entries map[string]ManifestEntry
	ord     *orderRecorder
	failPut map[string]error
}

func newFakeManifestStore(ord *orderRecorder) *fakeManifestStore {
	return &fakeManifestStore{entries: map[string]ManifestEntry{}, ord: ord, failPut: map[string]error{}}
}

func (f *fakeManifestStore) PutManifest(ctx context.Context, entry ManifestEntry) error {
	if err, ok := f.failPut[entry.PlanKey]; ok {
		return err
	}
	f.ord.add("manifest_put " + entry.PlanKey)
	f.entries[entry.PlanKey] = entry
	return nil
}

func (f *fakeManifestStore) ListManifest(ctx context.Context) ([]ManifestEntry, error) {
	keys := make([]string, 0, len(f.entries))
	for k := range f.entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]ManifestEntry, 0, len(keys))
	for _, k := range keys {
		out = append(out, f.entries[k])
	}
	return out, nil
}

type fakeVerdictStore struct {
	byKey map[string]VerdictRecord
}

func newFakeVerdictStore() *fakeVerdictStore {
	return &fakeVerdictStore{byKey: map[string]VerdictRecord{}}
}

func (f *fakeVerdictStore) PutVerdict(ctx context.Context, rec VerdictRecord) error {
	f.byKey[rec.PlanKey] = rec
	return nil
}

func (f *fakeVerdictStore) LatestVerdict(ctx context.Context, planKey string) (*VerdictRecord, error) {
	rec, ok := f.byKey[planKey]
	if !ok {
		return nil, nil
	}
	return &rec, nil
}

// --- audit capture ---

type captureAuditSink struct {
	mu   sync.Mutex
	rows []MaskOnlyAuditRow
}

func (c *captureAuditSink) EmitMaskOnly(_ context.Context, row MaskOnlyAuditRow) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rows = append(c.rows, row)
	return nil
}

func (c *captureAuditSink) snapshot() []MaskOnlyAuditRow {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]MaskOnlyAuditRow, len(c.rows))
	copy(out, c.rows)
	return out
}

// --- fixtures ---

const testPolicyJSON = `[
  {"plan_key": "pro", "unit_amount": 9900, "currency": "usd", "interval": "month", "interval_count": 1},
  {"plan_key": "scale", "unit_amount": 39900, "currency": "usd", "interval": "month", "interval_count": 1},
  {"plan_key": "enterprise-monthly", "unit_amount": 150000, "currency": "usd", "interval": "month", "interval_count": 1},
  {"plan_key": "enterprise-annual", "unit_amount": 1800000, "currency": "usd", "interval": "year", "interval_count": 1}
]`

func testPolicyRows(t *testing.T) []PolicyRow {
	t.Helper()
	rows, err := ParsePolicyArtefact([]byte(testPolicyJSON))
	if err != nil {
		t.Fatalf("fixture policy artefact must parse: %v", err)
	}
	return rows
}

func testPlanRows() []PlanRow {
	return []PlanRow{
		{PlanKey: PlanKeyPro, Status: "active"},
		{PlanKey: PlanKeyScale, Status: "active"},
		{PlanKey: PlanKeyEnterpriseMonthly, Status: "active"},
		{PlanKey: PlanKeyEnterpriseAnnual, Status: "active"},
	}
}

var testNow = func() time.Time { return time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC) }

type fixture struct {
	ord      *orderRecorder
	fake     *fakeStripeClient
	manifest *fakeManifestStore
	presence *fakePresenceWriter
	audit    *captureAuditSink
	plans    fakePlansReader
	deps     Deps
}

func newFixture(livemode bool) *fixture {
	ord := &orderRecorder{}
	fake := newFakeStripeClient(livemode, ord)
	m := newFakeManifestStore(ord)
	pres := newFakePresenceWriter(ord)
	aud := &captureAuditSink{}
	pl := fakePlansReader{rows: testPlanRows()}
	return &fixture{
		ord: ord, fake: fake, manifest: m, presence: pres, audit: aud, plans: pl,
		deps: Deps{
			Client:   fake,
			Plans:    pl,
			Manifest: m,
			Presence: pres,
			Audit:    aud,
			Mode:     ModeDev,
			Now:      testNow,
			TraceID:  func() string { return "trace_test_00000000000000000000000001" },
		},
	}
}

// assertZeroStripeCalls is the hard fixture bar: any test on a refusal
// path MUST call this — a non-empty call log is a t.Fatal, not a skip.
func assertZeroStripeCalls(t *testing.T, f *fixture) {
	t.Helper()
	for _, s := range f.ord.snapshot() {
		if strings.HasPrefix(s, "create_") || strings.HasPrefix(s, "get_") ||
			strings.HasPrefix(s, "find_") || strings.HasPrefix(s, "list_") {
			t.Fatalf("refusal path made a Stripe call: %s", s)
		}
	}
}
