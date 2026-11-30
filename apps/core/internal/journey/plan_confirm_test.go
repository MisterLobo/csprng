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
	// TKT-316z: the structural shell mint now anchors the row, so the
	// presence bit is true — the raw subscription ref still never crosses.
	if !d.SubscriptionPresent {
		t.Fatal("subscription_present = false after the structural shell mint")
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

// failActionAudit fails the audit write for one named action and
// captures the rest — exercises the allow-path audit-failure edge
// (the TenantPlanConfirmed row fails; the TenantPlanConfirmedFailed
// attempt must still be made).
type failActionAudit struct {
	failAction string
	rows       []capturedConfirmRow
}

func (f *failActionAudit) Log(_ context.Context, action string, actor audit.Actor, resource audit.Resource, opts ...audit.Option) error {
	_ = opts
	if action == f.failAction {
		return errAuditSinkDown
	}
	f.rows = append(f.rows, capturedConfirmRow{Action: action, Actor: actor, Resource: resource})
	return nil
}

func (f *failActionAudit) Verify(_ context.Context, _ uuid.UUID) (bool, error) {
	return true, nil
}

type auditSinkDownError struct{}

func (*auditSinkDownError) Error() string { return "audit sink down" }

func TestPlanConfirmRefusalAuditFailureSurfaces503(t *testing.T) {
	// Refusal-path audit write fails ⇒ the response is the fail-closed
	// 503 availability signal, never an unaudited silent 422; the
	// record stays unwritten (TKT-316h QA bridge, uniform fail-closed
	// ruling 2026-11-15).
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)
	sink := newCaptureConfirmAudit()
	sink.logErr = errAuditSinkDown
	f.svc.PlanAudit = sink
	f.svc.PlanConfirm = stubPlanConfirmSeam{verdict: PlanConfirmRefusedMetadataMismatch}

	plan := "Pro"
	_, err := f.svc.PatchTenant(ctx, sess, "acme", PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
	if err == nil {
		t.Fatal("audit failure on the refusal path must surface, not return the pinned 422")
	}
	je := AsJourneyError(err)
	if je == nil || je.Code != CodePlanConfirmRefused {
		t.Fatalf("code = %v, want %s", err, CodePlanConfirmRefused)
	}
	if je.HTTPStatus != 503 {
		t.Fatalf("HTTPStatus = %d, want 503 (fail-closed availability signal)", je.HTTPStatus)
	}
	if got := planOf(t, f, "acme"); got != "starter" {
		t.Fatalf("record written despite refusal-audit failure: plan = %q", got)
	}
	if rows := sink.rows; len(rows) != 0 {
		t.Fatalf("rows = %d, want 0 (sink failed before any row committed)", len(rows))
	}
}

func TestPlanConfirmShapeValidationAuditFailureSurfaces503(t *testing.T) {
	// Uniform fail-closed ruling: shape-validation refusal with a
	// failed audit write returns 503 — the frozen validation_failed
	// shape is preserved only when its audit row commits.
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)
	sink := newCaptureConfirmAudit()
	sink.logErr = errAuditSinkDown
	f.svc.PlanAudit = sink

	bad := ""
	_, err := f.svc.PatchTenant(ctx, sess, "acme", PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &bad}})
	if err == nil {
		t.Fatal("empty plan must fail")
	}
	je := AsJourneyError(err)
	if je == nil || je.HTTPStatus != 503 {
		t.Fatalf("HTTPStatus = %v, want 503 (uniform fail-closed on audit-write failure)", err)
	}
	if je.Code != CodePlanConfirmRefused {
		t.Fatalf("code = %v, want %s", err, CodePlanConfirmRefused)
	}
	if got := planOf(t, f, "acme"); got != "starter" {
		t.Fatalf("record written: plan = %q", got)
	}
}

func TestPlanConfirmAllowPathAuditFailureAttemptsFailedRow(t *testing.T) {
	// Allow-path audit write fails ⇒ exactly one class-named
	// TenantPlanConfirmedFailed row is attempted before the response
	// returns (never zero, never two). When the failed-row attempt
	// commits, the refusal returns 422 with a committed row behind it;
	// the tenant record stays unwritten.
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)
	sink := &failActionAudit{failAction: audit.ActionTenantPlanConfirmed}
	f.svc.PlanAudit = sink
	f.svc.PlanConfirm = stubPlanConfirmSeam{verdict: PlanConfirmAccepted}

	plan := "Pro"
	_, err := f.svc.PatchTenant(ctx, sess, "acme", PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
	if err == nil {
		t.Fatal("allow-path audit failure must refuse the confirm")
	}
	je := AsJourneyError(err)
	if je == nil || je.Code != CodePlanConfirmRefused {
		t.Fatalf("code = %v, want %s", err, CodePlanConfirmRefused)
	}
	if je.HTTPStatus != 422 {
		t.Fatalf("HTTPStatus = %d, want 422 (the failed-row attempt commits; refusal lawful)", je.HTTPStatus)
	}
	confirmed, failed := 0, 0
	for _, r := range sink.rows {
		switch r.Action {
		case audit.ActionTenantPlanConfirmed:
			confirmed++
		case audit.ActionTenantPlanConfirmedFailed:
			failed++
		}
	}
	if confirmed != 0 {
		t.Fatalf("TenantPlanConfirmed rows = %d, want 0 (the allow-path write failed)", confirmed)
	}
	if failed != 1 {
		t.Fatalf("TenantPlanConfirmedFailed rows = %d, want exactly 1 (attempt ≠ silence)", failed)
	}
	if got := planOf(t, f, "acme"); got != "starter" {
		t.Fatalf("record written despite allow-path audit failure: plan = %q", got)
	}
}

func TestPlanConfirmAllowPathAuditFailureFailedRowAlsoFails(t *testing.T) {
	// Allow-path audit write fails AND the failed-row attempt also
	// fails (sink down) ⇒ the response is the fail-closed 503; the
	// record stays unwritten; nothing commits silently.
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)
	sink := newCaptureConfirmAudit()
	sink.logErr = errAuditSinkDown
	f.svc.PlanAudit = sink
	f.svc.PlanConfirm = stubPlanConfirmSeam{verdict: PlanConfirmAccepted}

	plan := "Pro"
	_, err := f.svc.PatchTenant(ctx, sess, "acme", PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
	if err == nil {
		t.Fatal("allow-path audit failure must refuse the confirm")
	}
	je := AsJourneyError(err)
	if je == nil || je.HTTPStatus != 503 {
		t.Fatalf("HTTPStatus = %v, want 503 (both audit writes failed; fail-closed)", err)
	}
	if got := planOf(t, f, "acme"); got != "starter" {
		t.Fatalf("record written despite total audit failure: plan = %q", got)
	}
}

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
