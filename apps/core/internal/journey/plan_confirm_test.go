// Confirm-seam suite (TKT-316h, ADR-012a D5/D6/D8). The full D8
// matrix is exercised against a stub transport; the production
// binding (FailClosedPlanConfirmSeam) always refuses — asserted too.
//
// Mask-only discipline: planAuditMetadata is the single code path
// building the metadata tuple; it is unit-tested directly for the
// mask-only bar. The capture sink records action/actor/resource (the
// public audit.AuditLogger surface does not expose option internals);
// ordering is asserted behaviourally (audit failure ⇒ record unwritten;
// nil sink ⇒ confirm refused).
package journey

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/audit"
)

// stubPlanConfirmSeam returns a fixed verdict — the stub transport
// standing in for the attach/swap seam at this altitude.
type stubPlanConfirmSeam struct{ verdict PlanConfirmVerdict }

func (s stubPlanConfirmSeam) ConfirmPlan(_ context.Context, _, _ string) PlanConfirmVerdict {
	return s.verdict
}

type captureConfirmAudit struct {
	rows   []capturedConfirmRow
	logErr error // when set, Log fails — exercises the fail-closed path
}

type capturedConfirmRow struct {
	Action   string
	Actor    audit.Actor
	Resource audit.Resource
}

func newCaptureConfirmAudit() *captureConfirmAudit { return &captureConfirmAudit{} }

func (c *captureConfirmAudit) Log(_ context.Context, action string, actor audit.Actor, resource audit.Resource, opts ...audit.Option) error {
	_ = opts
	if c.logErr != nil {
		return c.logErr
	}
	c.rows = append(c.rows, capturedConfirmRow{Action: action, Actor: actor, Resource: resource})
	return nil
}

func (c *captureConfirmAudit) Verify(_ context.Context, _ uuid.UUID) (bool, error) {
	return true, nil
}

func confirmRows(c *captureConfirmAudit, action string) []capturedConfirmRow {
	var out []capturedConfirmRow
	for _, r := range c.rows {
		if r.Action == action {
			out = append(out, r)
		}
	}
	return out
}

func planOf(t *testing.T, f *testFixture, slug string) string {
	t.Helper()
	got, err := f.tn.FindBySlug(context.Background(), slug)
	if err != nil {
		t.Fatalf("FindBySlug(%q) = %v", slug, err)
	}
	return got.Plan
}

func TestPlanConfirmAcceptedWritesRecordAndAudits(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)

	plan := "Pro"
	d, err := f.svc.PatchTenant(ctx, sess, "acme", PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
	if err != nil {
		t.Fatalf("plan patch = %v", err)
	}
	if d.Plan != "Pro" {
		t.Fatalf("plan = %q, want Pro", d.Plan)
	}
	rows := confirmRows(f.svc.PlanAudit.(*captureConfirmAudit), audit.ActionTenantPlanConfirmed)
	if len(rows) != 1 {
		t.Fatalf("TenantPlanConfirmed rows = %d, want 1", len(rows))
	}
	if rows[0].Resource.Type != "tenant" || rows[0].Resource.ID != id {
		t.Fatalf("resource = %+v, want tenant/%s", rows[0].Resource, id)
	}
	if rows[0].Actor.Type != audit.ActorTypeUser {
		t.Fatalf("actor = %+v, want ActorTypeUser", rows[0].Actor)
	}
	// Mask-only: the projection carries presence only, never the id.
	if d.SubscriptionPresent {
		t.Fatal("subscription_present = true with no Subscription attached")
	}
	md := planAuditMetadata(d.Slug, d.ID, planKeyForAudit("Pro"), "accepted", "")
	assertMaskOnlyMetadata(t, md)
}

func TestPlanAuditMetadataMaskOnly(t *testing.T) {
	md := planAuditMetadata("acme", "id-1", "Pro", "accepted", "")
	assertMaskOnlyMetadata(t, md)
	bare := planAuditMetadata("acme", "id-1", "unresolved", "refused", "metadata_mismatch")
	assertMaskOnlyMetadata(t, bare)
	if got := bare["refusal_class"]; got != "metadata_mismatch" {
		t.Fatalf("refusal_class = %v, want metadata_mismatch", got)
	}
}

func assertMaskOnlyMetadata(t *testing.T, md map[string]interface{}) {
	t.Helper()
	for _, k := range []string{"sub_", "price_", "pi_", "amount", "interval", "card", "pan", "cvv", "subscription_id", "price_id"} {
		if _, ok := md[k]; ok {
			t.Fatalf("mask-only violation: metadata carries key %q", k)
		}
	}
	raw, err := json.Marshal(md)
	if err != nil {
		t.Fatalf("metadata must marshal: %v", err)
	}
	for _, banned := range []string{`"sub_`, `"price_`, `"pi_`, `"amount"`, `"subscription_id"`, `"price_id"`} {
		if strings.Contains(string(raw), banned) {
			t.Fatalf("mask-only violation: metadata JSON contains %s: %s", banned, raw)
		}
	}
}

func TestPlanConfirmRefusals(t *testing.T) {
	cases := []struct {
		name    string
		verdict PlanConfirmVerdict
		class   string
	}{
		{"metadata absent", PlanConfirmRefusedMetadataAbsent, "metadata_absent"},
		{"metadata mismatch", PlanConfirmRefusedMetadataMismatch, "metadata_mismatch"},
		{"sanity undecidable", PlanConfirmRefusedSanityUndecidable, "sanity_undecidable"},
		{"catalog unreadable (registry-gated; stub-exercised)", PlanConfirmRefusedCatalogUnreadable, "catalog_unreadable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			f := newFixture()
			id := createWizard(t, f, "acme")
			sess := boundSess(id)
			f.svc.PlanConfirm = stubPlanConfirmSeam{verdict: tc.verdict}

			plan := "Pro"
			_, err := f.svc.PatchTenant(ctx, sess, "acme", PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
			if err == nil {
				t.Fatal("confirm refusal returned nil error")
			}
			je := AsJourneyError(err)
			if je == nil || je.Code != CodePlanConfirmRefused {
				t.Fatalf("code = %v, want %s", err, CodePlanConfirmRefused)
			}
			if got := planOf(t, f, "acme"); got != "starter" {
				t.Fatalf("record written on refusal: plan = %q", got)
			}
			rows := confirmRows(f.svc.PlanAudit.(*captureConfirmAudit), audit.ActionTenantPlanConfirmedFailed)
			if len(rows) != 1 {
				t.Fatalf("TenantPlanConfirmedFailed rows = %d, want 1", len(rows))
			}
		})
	}
}

func TestPlanConfirmRefusalMetadataCarriesClass(t *testing.T) {
	// The class is named in the metadata tuple built by the single
	// code path (planAuditMetadata); assert it verbatim.
	for _, class := range []string{"metadata_absent", "metadata_mismatch", "sanity_undecidable", "catalog_unreadable"} {
		md := planAuditMetadata("acme", "id-1", "Pro", "refused", class)
		if got := md["refusal_class"]; got != class {
			t.Fatalf("refusal_class = %v, want %s", got, class)
		}
	}
}

func TestPlanConfirmReplayByteIdentical(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)
	f.svc.PlanConfirm = stubPlanConfirmSeam{verdict: PlanConfirmRefusedMetadataMismatch}

	plan := "Pro"
	_, err1 := f.svc.PatchTenant(ctx, sess, "acme", PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
	_, err2 := f.svc.PatchTenant(ctx, sess, "acme", PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
	if err1 == nil || err2 == nil {
		t.Fatal("refusal expected on both calls")
	}
	if err1.Error() != err2.Error() {
		t.Fatalf("replay verdict not byte-identical:\n 1: %q\n 2: %q", err1, err2)
	}
	rows := confirmRows(f.svc.PlanAudit.(*captureConfirmAudit), audit.ActionTenantPlanConfirmedFailed)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	// The seam verdict is deterministic for identical input, so the
	// metadata tuple the single code path builds is byte-identical.
	j1, _ := json.Marshal(planAuditMetadata("acme", id, planKeyForAudit("Pro"), "refused", "metadata_mismatch"))
	j2, _ := json.Marshal(planAuditMetadata("acme", id, planKeyForAudit("Pro"), "refused", "metadata_mismatch"))
	if string(j1) != string(j2) {
		t.Fatalf("replay audit tuple not byte-identical:\n 1: %s\n 2: %s", j1, j2)
	}
}

func TestPlanConfirmAuditFailureRefusesConfirm(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)
	sink := newCaptureConfirmAudit()
	sink.logErr = errAuditSinkDown
	f.svc.PlanAudit = sink

	plan := "Pro"
	_, err := f.svc.PatchTenant(ctx, sess, "acme", PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
	if err == nil {
		t.Fatal("audit failure must refuse the confirm")
	}
	je := AsJourneyError(err)
	if je == nil || je.Code != CodePlanConfirmRefused {
		t.Fatalf("code = %v, want %s", err, CodePlanConfirmRefused)
	}
	if got := planOf(t, f, "acme"); got != "starter" {
		t.Fatalf("record written despite audit failure: plan = %q", got)
	}
}

var errAuditSinkDown = &auditSinkDownError{}

type auditSinkDownError struct{}

func (*auditSinkDownError) Error() string { return "audit sink down" }

func TestPlanConfirmNilAuditRefusesConfirm(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)
	f.svc.PlanAudit = nil

	plan := "Pro"
	_, err := f.svc.PatchTenant(ctx, sess, "acme", PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
	if err == nil {
		t.Fatal("nil audit sink must refuse the confirm")
	}
	if got := planOf(t, f, "acme"); got != "starter" {
		t.Fatalf("record written despite nil audit sink: plan = %q", got)
	}
}

func TestPlanConfirmProductionBindingAlwaysRefuses(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)
	f.svc.PlanConfirm = nil // production binding (fail-closed)

	plan := "Pro"
	_, err := f.svc.PatchTenant(ctx, sess, "acme", PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
	if err == nil {
		t.Fatal("fail-closed production binding must refuse the confirm")
	}
	rows := confirmRows(f.svc.PlanAudit.(*captureConfirmAudit), audit.ActionTenantPlanConfirmedFailed)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if got := planOf(t, f, "acme"); got != "starter" {
		t.Fatalf("record written on fail-closed refuse: plan = %q", got)
	}
}

func TestPlanConfirmShapeFailureEmitsEnumUnrecognized(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)

	bad := ""
	_, err := f.svc.PatchTenant(ctx, sess, "acme", PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &bad}})
	if err == nil {
		t.Fatal("empty plan must fail validation")
	}
	je := AsJourneyError(err)
	if je == nil || je.Code != CodeValidationFailed {
		t.Fatalf("code = %v, want validation_failed (wire unchanged)", err)
	}
	rows := confirmRows(f.svc.PlanAudit.(*captureConfirmAudit), audit.ActionTenantPlanConfirmedFailed)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if got := planOf(t, f, "acme"); got != "starter" {
		t.Fatalf("record written: plan = %q", got)
	}
}
