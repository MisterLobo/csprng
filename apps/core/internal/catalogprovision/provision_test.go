package catalogprovision

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

var testCtx = context.Background()

func createLog(f *fixture) []string {
	out := []string{}
	for _, s := range f.ord.snapshot() {
		if strings.HasPrefix(s, "create_") {
			out = append(out, s)
		}
	}
	return out
}

// ---------------------------------------------------------------------
// AC2 — fresh-venue convergence (dev construction posture)
// ---------------------------------------------------------------------
func TestProvisionFreshVenueConvergence(t *testing.T) {
	f := newFixture(false) // dev: livemode=false
	report, err := NewProvisionerMust(t, f.deps).Provision(testCtx, testPolicyRows(t), false)
	if err != nil {
		t.Fatalf("fresh provision: %v", err)
	}
	creates := createLog(f)
	wantCreates := []string{
		"create_product catalog_product_pro",
		"create_price catalog_price_pro",
		"create_product catalog_product_scale",
		"create_price catalog_price_scale",
		"create_product catalog_product_enterprise",
		"create_price catalog_price_enterprise-monthly",
		"create_price catalog_price_enterprise-annual",
	}
	if len(creates) != len(wantCreates) {
		t.Fatalf("create set mismatch: got %v want %v", creates, wantCreates)
	}
	for i, want := range wantCreates {
		if creates[i] != want {
			t.Fatalf("create order mismatch at %d: got %q want %q (full log %v)", i, creates[i], want, creates)
		}
	}
	// Exactly-zero forbidden creates (negotiated track, annual Pro/Scale,
	// add-ons, zero-amount, third-token Enterprise).
	for _, c := range creates {
		for _, forbidden := range []string{"annual-pro", "annual-scale", "quarterly", "biennial", "weekly", "addon", "zero"} {
			if strings.Contains(c, forbidden) {
				t.Fatalf("forbidden artefact created: %s", c)
			}
		}
	}
	// Enterprise Product exactly once; each Price exactly once.
	counts := map[string]int{}
	for _, c := range creates {
		counts[c]++
	}
	if counts["create_product catalog_product_enterprise"] != 1 {
		t.Fatalf("Enterprise Product ensured %d times, want exactly once", counts["create_product catalog_product_enterprise"])
	}
	// All four verified + flipped; refuse-free.
	if len(report.Artefacts) != 4 {
		t.Fatalf("report carries %d artefacts, want 4", len(report.Artefacts))
	}
	for _, key := range orderedPlanKeys() {
		if !f.presence.rows[key] {
			t.Fatalf("price_present not flipped for %s", key)
		}
	}
	if len(f.manifest.entries) != 4 {
		t.Fatalf("manifest rows = %d, want 4", len(f.manifest.entries))
	}
	// Livemode pin: dev ⇒ false on every object.
	for _, p := range f.fake.products {
		if p.Livemode {
			t.Fatal("dev construction produced a livemode=true product")
		}
	}
	for _, p := range f.fake.prices {
		if p.Livemode {
			t.Fatal("dev construction produced a livemode=true price")
		}
	}
}

func TestProvisionFreshProdLivemodePinned(t *testing.T) {
	f := newFixture(true) // prod-class: livemode=true
	if _, err := NewProvisionerMust(t, f.deps).Provision(testCtx, testPolicyRows(t), true); err != nil {
		t.Fatalf("fresh prod provision: %v", err)
	}
	for _, p := range f.fake.products {
		if !p.Livemode {
			t.Fatal("prod-class construction produced a livemode=false product")
		}
	}
	for _, p := range f.fake.prices {
		if !p.Livemode {
			t.Fatal("prod-class construction produced a livemode=false price")
		}
	}
}

func NewProvisionerMust(t *testing.T, d Deps) *Provisioner {
	t.Helper()
	p, err := NewProvisioner(d)
	if err != nil {
		t.Fatalf("NewProvisioner: %v", err)
	}
	return p
}

// ---------------------------------------------------------------------
// AC4 — re-run convergence: zero creates, byte-stable digests
// ---------------------------------------------------------------------
func TestProvisionRerunConverges(t *testing.T) {
	f := newFixture(false)
	p := NewProvisionerMust(t, f.deps)
	r1, err := p.Provision(testCtx, testPolicyRows(t), false)
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	digests1 := map[string]string{}
	for _, a := range r1.Artefacts {
		digests1[a.PlanKey] = a.Digest
	}
	f.ord.mu.Lock()
	f.ord.seq = nil
	f.ord.mu.Unlock()
	r2, err := p.Provision(testCtx, testPolicyRows(t), false)
	if err != nil {
		t.Fatalf("re-run: %v", err)
	}
	for _, c := range createLog(f) {
		t.Fatalf("re-run issued a create call: %s", c)
	}
	for _, a := range r2.Artefacts {
		if a.Created {
			t.Fatalf("re-run marked %s as created", a.PlanKey)
		}
		if digests1[a.PlanKey] != a.Digest {
			t.Fatalf("digest drift on re-run for %s", a.PlanKey)
		}
	}
}

// ---------------------------------------------------------------------
// AC3 — verify-after-create refusal classes (each a named subtest)
// ---------------------------------------------------------------------
type corruption struct {
	name      string
	price     func(*PriceObject)
	wantClass string
}

func TestVerifyAfterCreateRefusalClasses(t *testing.T) {
	cases := []corruption{
		{name: "wrong kind", price: func(p *PriceObject) { p.Type = KindProduct }, wantClass: ClassKindMismatch},
		{name: "livemode flip", price: func(p *PriceObject) { p.Livemode = !p.Livemode }, wantClass: ClassLivemodeMismatch},
		{name: "active=false", price: func(p *PriceObject) { p.Active = false }, wantClass: ClassActiveFalse},
		{name: "product binding mismatch", price: func(p *PriceObject) { p.ProductRef = "prod_foreign" }, wantClass: ClassBindingMismatch},
		{name: "interval mismatch", price: func(p *PriceObject) { p.Interval = "week" }, wantClass: ClassIntervalMismatch},
		{name: "interval_count mismatch", price: func(p *PriceObject) { p.IntervalCount = 3 }, wantClass: ClassIntervalCountMismatch},
		{name: "currency mismatch", price: func(p *PriceObject) { p.Currency = "eur" }, wantClass: ClassCurrencyMismatch},
		{name: "unit_amount mismatch", price: func(p *PriceObject) { p.UnitAmount = p.UnitAmount + 1 }, wantClass: ClassUnitAmountMismatch},
		{name: "metadata.plan_key mismatch", price: func(p *PriceObject) {
			p.Metadata = map[string]string{MetadataPlanKey: "scale", MetadataCatalogHandle: p.LookupKey}
		}, wantClass: ClassPlanKeyMismatch},
		{name: "wrong stable handle (lookup_key)", price: func(p *PriceObject) { p.LookupKey = "catalog_price_other" }, wantClass: ClassHandleMismatch},
		{name: "wrong stable handle (metadata marker)", price: func(p *PriceObject) {
			p.Metadata = map[string]string{MetadataPlanKey: p.Metadata[MetadataPlanKey], MetadataCatalogHandle: "catalog_price_other"}
		}, wantClass: ClassHandleMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(false)
			// Seed the fake with a VALID artefact pair (as if previously
			// provisioned), then corrupt on read-back — verify-after-lookup
			// must refuse before anything is written.
			prod := &ProductObject{Type: KindProduct, ID: "prod_seed_1", Livemode: false, Active: true, Metadata: map[string]string{MetadataCatalogHandle: HandleProductPro}}
			price := &PriceObject{Type: KindPrice, ID: "price_seed_1", ProductRef: prod.ID, Livemode: false, Active: true, Currency: "usd", UnitAmount: 9900, Interval: "month", IntervalCount: 1, LookupKey: HandlePricePro, Metadata: map[string]string{MetadataPlanKey: PlanKeyPro, MetadataCatalogHandle: HandlePricePro}}
			f.fake.products = append(f.fake.products, prod)
			f.fake.prices = append(f.fake.prices, price)
			f.fake.mutateGetPrice = tc.price

			_, err := NewProvisionerMust(t, f.deps).Provision(testCtx, testPolicyRows(t), false)
			if err == nil {
				t.Fatal("corrupt artefact was not refused")
			}
			if got := classOf(err); got != tc.wantClass {
				t.Fatalf("class = %q, want %q", got, tc.wantClass)
			}
			// AC3 bars: zero flips, no manifest for the failing key
			// (in fact none at all — phase 1 precedes phases 2/3).
			for key, v := range f.presence.rows {
				if v {
					t.Fatalf("price_present flipped for %s on a failed provision", key)
				}
			}
			if len(f.manifest.entries) != 0 {
				t.Fatalf("manifest rows written on a failed provision: %v", f.manifest.entries)
			}
			// Mask-only audit row emitted with the refusal class.
			found := false
			for _, r := range f.audit.snapshot() {
				if r.DriftClass == tc.wantClass && r.Verdict == "refused" {
					found = true
				}
			}
			if !found {
				t.Fatalf("no mask-only audit row with class %q", tc.wantClass)
			}
		})
	}
	// Prod-class price livemode refusal: seed a livemode=false price and
	// run the prod-class construction posture — the pin must refuse.
	t.Run("prod price livemode flip refuses", func(t *testing.T) {
		f := newFixture(true) // prod-class posture
		prod := &ProductObject{Type: KindProduct, ID: "prod_seed_1", Livemode: true, Active: true, Metadata: map[string]string{MetadataCatalogHandle: HandleProductPro}}
		price := &PriceObject{Type: KindPrice, ID: "price_seed_1", ProductRef: prod.ID, Livemode: false, Active: true, Currency: "usd", UnitAmount: 9900, Interval: "month", IntervalCount: 1, LookupKey: HandlePricePro, Metadata: map[string]string{MetadataPlanKey: PlanKeyPro, MetadataCatalogHandle: HandlePricePro}}
		f.fake.products = append(f.fake.products, prod)
		f.fake.prices = append(f.fake.prices, price)
		f.deps.Mode = ModeProd
		_, err := NewProvisionerMust(t, f.deps).Provision(testCtx, testPolicyRows(t), true)
		if classOf(err) != ClassLivemodeMismatch {
			t.Fatalf("class = %q want %q", classOf(err), ClassLivemodeMismatch)
		}
	})
	// Product-class refusal: corrupt the Pro Product itself.
	t.Run("product livemode flip", func(t *testing.T) {
		f := newFixture(true) // prod-class
		prod := &ProductObject{Type: KindProduct, ID: "prod_seed_1", Livemode: false, Active: true, Metadata: map[string]string{MetadataCatalogHandle: HandleProductPro}}
		f.fake.products = append(f.fake.products, prod)
		_, err := NewProvisionerMust(t, f.deps).Provision(testCtx, testPolicyRows(t), true)
		if classOf(err) != ClassLivemodeMismatch {
			t.Fatalf("class = %q want %q", classOf(err), ClassLivemodeMismatch)
		}
		for _, v := range f.presence.rows {
			if v {
				t.Fatal("flip happened on a failed provision")
			}
		}
	})
}

// AC3 — verify after CREATE specifically (mutate the create response).
func TestVerifyAfterCreateCatchesPostCreateDrift(t *testing.T) {
	f := newFixture(false)
	f.fake.mutateGetPrice = func(p *PriceObject) { p.UnitAmount = p.UnitAmount + 1 }
	_, err := NewProvisionerMust(t, f.deps).Provision(testCtx, testPolicyRows(t), false)
	if classOf(err) != ClassUnitAmountMismatch {
		t.Fatalf("class = %q want %q", classOf(err), ClassUnitAmountMismatch)
	}
	if len(f.manifest.entries) != 0 {
		t.Fatal("manifest written after post-create drift")
	}
}

// AC7 — duplicate artefact under the handle: fail closed, no repair.
func TestDuplicateArtefactRefuses(t *testing.T) {
	f := newFixture(false)
	for i := 1; i <= 2; i++ {
		f.fake.prices = append(f.fake.prices, &PriceObject{
			Type: KindPrice, ID: fmt.Sprintf("price_dup_%d", i), ProductRef: "prod_x", Livemode: false, Active: true,
			Currency: "usd", UnitAmount: 9900, Interval: "month", IntervalCount: 1,
			LookupKey: HandlePricePro, Metadata: map[string]string{MetadataPlanKey: PlanKeyPro, MetadataCatalogHandle: HandlePricePro},
		})
	}
	_, err := NewProvisionerMust(t, f.deps).Provision(testCtx, testPolicyRows(t), false)
	if classOf(err) != ClassDuplicateArtefact {
		t.Fatalf("class = %q want %q", classOf(err), ClassDuplicateArtefact)
	}
	for _, v := range f.presence.rows {
		if v {
			t.Fatal("flip happened on duplicate refusal")
		}
	}
	assertZeroStripeCallsCleanOfCreates(t, f)
}

func assertZeroStripeCallsCleanOfCreates(t *testing.T, f *fixture) {
	t.Helper()
	for _, s := range f.ord.snapshot() {
		if strings.HasPrefix(s, "create_") {
			t.Fatalf("duplicate path created an artefact: %s", s)
		}
	}
}

// ---------------------------------------------------------------------
// AC6 — flip discipline: ordering + failure leaves rows false
// ---------------------------------------------------------------------
func TestFlipOrderingAndDiscipline(t *testing.T) {
	f := newFixture(false)
	if _, err := NewProvisionerMust(t, f.deps).Provision(testCtx, testPolicyRows(t), false); err != nil {
		t.Fatalf("provision: %v", err)
	}
	f.ord.mu.Lock()
	seq := append([]string{}, f.ord.seq...)
	f.ord.mu.Unlock()
	// Phase separation: no flip before the first manifest write, and
	// all manifest writes precede the first flip.
	firstFlip, firstManifest := -1, -1
	for i, s := range seq {
		if firstManifest == -1 && strings.HasPrefix(s, "manifest_put") {
			firstManifest = i
		}
		if firstFlip == -1 && strings.HasPrefix(s, "flip ") {
			firstFlip = i
		}
	}
	if firstManifest == -1 || firstFlip == -1 {
		t.Fatalf("missing manifest/flip calls: %v", seq)
	}
	if firstFlip < firstManifest {
		t.Fatalf("a flip landed before the first manifest write: %v", seq)
	}
	lastManifest, firstFlipIdx := -1, -1
	for i, s := range seq {
		if strings.HasPrefix(s, "manifest_put") {
			lastManifest = i
		}
		if firstFlipIdx == -1 && strings.HasPrefix(s, "flip ") {
			firstFlipIdx = i
		}
	}
	if lastManifest > firstFlipIdx {
		t.Fatalf("a manifest write landed after the first flip: %v", seq)
	}
	// Per-key: manifest persist strictly precedes the flip.
	for _, key := range orderedPlanKeys() {
		mIdx, fIdx := indexOf(seq, "manifest_put "+key), indexOf(seq, "flip "+key)
		if mIdx == -1 || fIdx == -1 || mIdx > fIdx {
			t.Fatalf("ordering violated for %s: %v", key, seq)
		}
	}
	// Flip order matches pinned order.
	var flipOrder []string
	for _, s := range seq {
		if strings.HasPrefix(s, "flip ") {
			flipOrder = append(flipOrder, strings.TrimPrefix(s, "flip "))
		}
	}
	for i, key := range orderedPlanKeys() {
		if flipOrder[i] != key {
			t.Fatalf("flip order = %v, want pinned %v", flipOrder, orderedPlanKeys())
		}
	}
}

func indexOf(seq []string, want string) int {
	for i, s := range seq {
		if s == want {
			return i
		}
	}
	return -1
}

func TestFlipWriteFailureStopsAndLeavesRows(t *testing.T) {
	f := newFixture(false)
	f.presence.failKeys[PlanKeyEnterpriseMonthly] = errors.New("injected flip failure")
	_, err := NewProvisionerMust(t, f.deps).Provision(testCtx, testPolicyRows(t), false)
	if classOf(err) != ClassFlipWrite {
		t.Fatalf("class = %q want %q", classOf(err), ClassFlipWrite)
	}
	if f.presence.rows[PlanKeyEnterpriseAnnual] {
		t.Fatal("a later key flipped after an earlier flip failure — pinned two-phase ordering violated")
	}
}

func TestManifestWriteFailureLeavesAllRowsFalse(t *testing.T) {
	f := newFixture(false)
	f.manifest.failPut[PlanKeyScale] = errors.New("injected manifest failure")
	_, err := NewProvisionerMust(t, f.deps).Provision(testCtx, testPolicyRows(t), false)
	if classOf(err) != ClassManifestWrite {
		t.Fatalf("class = %q want %q", classOf(err), ClassManifestWrite)
	}
	for key, v := range f.presence.rows {
		if v {
			t.Fatalf("price_present flipped for %s despite manifest failure", key)
		}
	}
}

// An unrecognised lifecycle cell fails closed (never guessed).
func TestUnknownStatusFailsClosed(t *testing.T) {
	f := newFixture(false)
	f.deps.Plans = fakePlansReader{rows: []PlanRow{
		{PlanKey: PlanKeyPro, Status: "paused"},
		{PlanKey: PlanKeyScale, Status: "active"},
		{PlanKey: PlanKeyEnterpriseMonthly, Status: "active"},
		{PlanKey: PlanKeyEnterpriseAnnual, Status: "active"},
	}}
	_, err := NewProvisionerMust(t, f.deps).Provision(testCtx, testPolicyRows(t), false)
	if classOf(err) != ClassPlansUndecidable {
		t.Fatalf("class = %q want %q", classOf(err), ClassPlansUndecidable)
	}
	assertZeroStripeCalls(t, f)
}

// Plans-source unbound at HEAD (365b dependency): fail closed, zero
// Stripe calls.
func TestPlansSourceUnboundFailsClosed(t *testing.T) {
	f := newFixture(false)
	f.deps.Plans = fakePlansReader{err: errors.New("plans table absent at HEAD")}
	_, err := NewProvisionerMust(t, f.deps).Provision(testCtx, testPolicyRows(t), false)
	if classOf(err) != ClassPlansUndecidable {
		t.Fatalf("class = %q want %q", classOf(err), ClassPlansUndecidable)
	}
	assertZeroStripeCalls(t, f)
}

// A retired row is skipped; no artefact is minted for it and it never
// flips.
func TestRetiredKeySkipped(t *testing.T) {
	f := newFixture(false)
	f.deps.Plans = fakePlansReader{rows: []PlanRow{
		{PlanKey: PlanKeyPro, Status: "active"},
		{PlanKey: PlanKeyScale, Status: "retired"},
		{PlanKey: PlanKeyEnterpriseMonthly, Status: "active"},
		{PlanKey: PlanKeyEnterpriseAnnual, Status: "active"},
	}}
	report, err := NewProvisionerMust(t, f.deps).Provision(testCtx, testPolicyRows(t), false)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	for _, a := range report.Artefacts {
		if a.PlanKey == PlanKeyScale {
			t.Fatal("retired key was provisioned")
		}
	}
	if f.presence.rows[PlanKeyScale] {
		t.Fatal("retired key flipped true")
	}
	for _, s := range f.ord.snapshot() {
		if strings.Contains(s, "catalog_price_scale") {
			t.Fatalf("retired key artefact touched: %s", s)
		}
	}
}
