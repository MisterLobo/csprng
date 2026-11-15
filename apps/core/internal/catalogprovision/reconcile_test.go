package catalogprovision

import (
	"context"
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

var testCtx3 = context.Background()

func newReconcilerFixture(t *testing.T) (*fixture, *Reconciler, *fakeVerdictStore) {
	t.Helper()
	f := newFixture(false)
	// Provision first so the manifest is populated with real digests.
	if _, err := NewProvisionerMust(t, f.deps).Provision(testCtx3, testPolicyRows(t), false); err != nil {
		t.Fatalf("seed provision: %v", err)
	}
	vs := newFakeVerdictStore()
	r, err := NewReconciler(ReconcilerDeps{
		Client:   f.fake,
		Manifest: f.manifest,
		Verdicts: vs,
		Audit:    f.audit,
		Now:      testNow,
		TraceID:  func() string { return "trace_test_reconcile_0000000000000001" },
		TTL:      6 * time.Hour,
		Livemode: false,
	})
	if err != nil {
		t.Fatalf("NewReconciler: %v", err)
	}
	f.ord.mu.Lock()
	f.ord.seq = nil
	f.ord.mu.Unlock()
	if _, err := r.Reconcile(testCtx3); err != nil {
		t.Fatalf("seed reconcile: %v", err)
	}
	return f, r, vs
}

// AC8 — reconciler is read-only: no write method reachable; suite
// asserts zero Stripe writes in every fixture.
func TestReconcilerReadOnlyCleanPass(t *testing.T) {
	f, r, vs := newReconcilerFixture(t)
	report, err := r.Reconcile(testCtx3)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	for _, v := range report.Verdicts {
		if v.Verdict != VerdictSellable {
			t.Fatalf("verdict for %s = %s, want sellable", v.PlanKey, v.Verdict)
		}
		if v.ExpiresAt.Before(v.CheckedAt) {
			t.Fatal("verdict TTL not positive")
		}
	}
	for _, s := range f.ord.snapshot() {
		if strings.HasPrefix(s, "create_") {
			t.Fatalf("reconciler issued a Stripe write: %s", s)
		}
	}
	for _, key := range orderedPlanKeys() {
		rec, err := vs.LatestVerdict(testCtx3, key)
		if err != nil || rec == nil {
			t.Fatalf("no verdict for %s", key)
		}
		if !Sellable(rec, testNow()) {
			t.Fatalf("verdict for %s not sellable", key)
		}
	}
}

// AC8 — lapsed TTL ⇒ unsellable (Sellable() is the admission read).
func TestLapsedTTLYieldsUnsellable(t *testing.T) {
	_, _, vs := newReconcilerFixture(t)
	late := testNow().Add(7 * time.Hour)
	for _, key := range orderedPlanKeys() {
		rec, err := vs.LatestVerdict(testCtx3, key)
		if err != nil || rec == nil {
			t.Fatalf("no verdict for %s", key)
		}
		if Sellable(rec, late) {
			t.Fatalf("lapsed-TTL verdict for %s still sellable", key)
		}
	}
}

// AC8 — mismatch ⇒ unsellable + mask-only audit row; subscriptions
// unaffected (no code path here touches them).
func TestReconcilerMismatchYieldsUnsellable(t *testing.T) {
	f, r, vs := newReconcilerFixture(t)
	f.fake.mu.Lock()
	f.fake.prices[0].UnitAmount += 1
	f.fake.mu.Unlock()
	report, err := r.Reconcile(testCtx3)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	unsellable := 0
	auditHit := false
	for _, v := range report.Verdicts {
		if v.Verdict == VerdictUnsellable {
			unsellable++
			found := false
			for _, a := range f.audit.snapshot() {
				if a.DriftClass == ClassDigestMismatch && a.PlanKeyOrUnresolved == v.PlanKey {
					found = true
				}
			}
			if found {
				auditHit = true
			}
		}
	}
	if unsellable == 0 {
		t.Fatal("mismatch did not yield unsellable")
	}
	if !auditHit {
		t.Fatal("no mask-only audit row for the digest mismatch")
	}
	_ = vs
}

// AC8 — absence of an artefact under the handle ⇒ unsellable.
func TestReconcilerAbsentYieldsUnsellable(t *testing.T) {
	f, r, _ := newReconcilerFixture(t)
	f.fake.mu.Lock()
	kept := f.fake.prices[:0]
	for _, p := range f.fake.prices {
		if p.LookupKey != HandlePricePro {
			kept = append(kept, p)
		}
	}
	f.fake.prices = kept
	f.fake.mu.Unlock()
	report, err := r.Reconcile(testCtx3)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	for _, v := range report.Verdicts {
		if v.PlanKey == PlanKeyPro {
			if v.Verdict != VerdictUnsellable || v.DriftClass != ClassAbsent {
				t.Fatalf("pro verdict = %+v, want unsellable/absent", v)
			}
		}
	}
}

// AC8 — an artefact visible under the account context OUTSIDE the
// closed enumeration is an integrity failure, never tolerance.
func TestReconcilerEnumerationViolationFailsClosed(t *testing.T) {
	f, r, _ := newReconcilerFixture(t)
	f.fake.products = append(f.fake.products, &ProductObject{
		Type: KindProduct, ID: "prod_foreign_1", Livemode: false, Active: true,
		Metadata: map[string]string{MetadataCatalogHandle: "catalog_foreign_thing"},
	})
	report, err := r.Reconcile(testCtx3)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	for _, v := range report.Verdicts {
		if v.Verdict != VerdictUnsellable || v.DriftClass != ClassEnumerationViolation {
			t.Fatalf("verdict %+v, want unsellable/enumeration_violation", v)
		}
	}
	// Audit rows emitted on fail-closed outcomes.
	hits := 0
	for _, a := range f.audit.snapshot() {
		if a.DriftClass == ClassEnumerationViolation {
			hits++
		}
	}
	if hits != 4 {
		t.Fatalf("enumeration violation audit rows = %d, want 4", hits)
	}
	for _, s := range f.ord.snapshot() {
		if strings.HasPrefix(s, "create_") {
			t.Fatalf("reconciler issued a Stripe write: %s", s)
		}
	}
}

// Verdict TTL is positive and honoured by Sellable().
func TestVerdictTTL(t *testing.T) {
	_, _, vs := newReconcilerFixture(t)
	rec, err := vs.LatestVerdict(testCtx3, PlanKeyPro)
	if err != nil || rec == nil {
		t.Fatal("no verdict")
	}
	if rec.ExpiresAt.Sub(rec.CheckedAt) != 6*time.Hour {
		t.Fatalf("TTL = %s, want 6h", rec.ExpiresAt.Sub(rec.CheckedAt))
	}
}

// ---------------------------------------------------------------------
// Manifest entry shape: value-free (never a raw ObjectID)
// ---------------------------------------------------------------------
func TestManifestEntryValueFree(t *testing.T) {
	_, _, vs := newReconcilerFixture(t)
	_ = vs
	f := newFixture(false)
	if _, err := NewProvisionerMust(t, f.deps).Provision(testCtx3, testPolicyRows(t), false); err != nil {
		t.Fatalf("provision: %v", err)
	}
	for key, e := range f.manifest.entries {
		if strings.Contains(e.Digest, "price_") || strings.Contains(e.Digest, "prod_") {
			t.Fatalf("manifest digest for %s carries an object id: %s", key, e.Digest)
		}
		if len(e.Digest) != 64 {
			t.Fatalf("digest for %s not sha256-hex: %q", key, e.Digest)
		}
		if e.Status != ManifestStatusVerified {
			t.Fatalf("manifest status = %q", e.Status)
		}
	}
}

// ---------------------------------------------------------------------
// AC10 — mask-only audit tuples; zero forbidden fields
// ---------------------------------------------------------------------
var forbiddenAuditRe = regexp.MustCompile(`(?i)unit_amount|price_|price_id|sk_|whsec_|"9900"|"39900"|"150000"|"1800000"`)

func TestAC10_MaskOnlyAuditRows(t *testing.T) {
	f := newFixture(false)
	// Success run emits mask-only rows.
	if _, err := NewProvisionerMust(t, f.deps).Provision(testCtx3, testPolicyRows(t), false); err != nil {
		t.Fatalf("provision: %v", err)
	}
	// Failing run emits a mask-only refusal row.
	f2 := newFixture(false)
	f2.manifest.failPut[PlanKeyPro] = errFakeManifest
	_, _ = NewProvisionerMust(t, f2.deps).Provision(testCtx3, testPolicyRows(t), false)
	// Reconciler fail-closed pass emits mask-only rows.
	f3, r, _ := newReconcilerFixture(t)
	f3.fake.prices = f3.fake.prices[:0] // absence everywhere
	_, _ = r.Reconcile(testCtx3)

	for i, rows := range [][]MaskOnlyAuditRow{f.audit.snapshot(), f2.audit.snapshot(), f3.audit.snapshot()} {
		if len(rows) == 0 {
			t.Fatalf("audit set %d empty", i)
		}
		for _, row := range rows {
			b, err := json.Marshal(row)
			if err != nil {
				t.Fatalf("row %d does not marshal", i)
			}
			if forbiddenAuditRe.MatchString(string(b)) {
				t.Fatalf("audit row %d carries a forbidden field: %s", i, b)
			}
			if row.TenantID != AuditTenantPlatform {
				t.Fatalf("tenant_id = %q, want %q", row.TenantID, AuditTenantPlatform)
			}
			if row.TraceID == "" {
				t.Fatal("row carries no trace identity")
			}
			if !isClosedEnumKey(row.PlanKeyOrUnresolved) && row.PlanKeyOrUnresolved != "unresolved" {
				t.Fatalf("plan_key_or_unresolved = %q — not a closed enum key or the unresolved token", row.PlanKeyOrUnresolved)
			}
		}
	}
}

var errFakeManifest = errFakeManifestType{}

type errFakeManifestType struct{}

func (errFakeManifestType) Error() string { return "injected manifest failure" }

// ---------------------------------------------------------------------
// StderrAuditSink emits exactly the tuple keys
// ---------------------------------------------------------------------
func TestStderrAuditSinkShape(t *testing.T) {
	var buf strings.Builder
	sink := StderrAuditSink{W: &buf}
	row := newMaskRow(PlanKeyPro, VerdictSellable, "", "trace_test_shape_000000000000000000001", time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC))
	if err := sink.EmitMaskOnly(testCtx3, row); err != nil {
		t.Fatalf("emit: %v", err)
	}
	var got map[string]string
	if err := json.Unmarshal([]byte(strings.TrimSpace(buf.String())), &got); err != nil {
		t.Fatalf("sink line is not JSON: %v", err)
	}
	wantKeys := map[string]bool{"tenant_id": false, "plan_key_or_unresolved": false, "verdict": false, "drift_class": false, "trace_id": false, "checked_at": false}
	for k := range got {
		if _, ok := wantKeys[k]; !ok {
			t.Fatalf("sink emitted unexpected key %q", k)
		}
		wantKeys[k] = true
	}
	for k, seen := range wantKeys {
		if !seen {
			t.Fatalf("sink missing key %q", k)
		}
	}
	if forbiddenAuditRe.MatchString(buf.String()) {
		t.Fatalf("sink line carries a forbidden field: %s", buf.String())
	}
}

// AC8 — existing-subscription resolution unaffected (seam test). The
// read-only interface exposes exactly six methods; none can reach a
// Subscription, and the reconciler has no write path to anything.
func TestReconcilerClientInterfaceExposesNoSubscriptionOrWriteMethod(t *testing.T) {
	typ := reflect.TypeOf((*ReadOnlyCatalogClient)(nil)).Elem()
	want := map[string]bool{
		"FindProductByHandle":  true,
		"FindPriceByLookupKey": true,
		"GetProduct":           true,
		"GetPrice":             true,
		"ListActiveProducts":   true,
		"ListActivePrices":     true,
	}
	if typ.NumMethod() != len(want) {
		names := []string{}
		for i := 0; i < typ.NumMethod(); i++ {
			names = append(names, typ.Method(i).Name)
		}
		t.Fatalf("read-only interface method set drifted: %v", names)
	}
	for i := 0; i < typ.NumMethod(); i++ {
		name := typ.Method(i).Name
		if !want[name] {
			t.Fatalf("unexpected method on the read-only seam: %s", name)
		}
		for _, banned := range []string{"Create", "Update", "Delete", "Archive", "Subscription", "Invoice", "Charge"} {
			if strings.Contains(name, banned) {
				t.Fatalf("read-only seam carries a forbidden method %q", name)
			}
		}
	}
}
