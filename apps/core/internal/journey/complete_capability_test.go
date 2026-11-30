package journey

// TKT-384 — capability-discriminated /complete. The two legs share the
// RPC: a bootstrap/operator credential (b1.platform_admin) provisions;
// a first-admin tenant assertion (b2.org_admin) finalizes at active only
// after the passport-token email matches admin_email. Deny by default.
// All fixtures are in-memory; no live infra is required.

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/csprng/core/internal/authz"
)

// faSessForTenant builds the FA (first-admin) leg session: the typed
// b2.org_admin capability plus an anchor subject equal to the tenant's
// normalized admin_email — exactly what journeySession assembles from
// a validated tenant assertion at the gRPC seam.
func faSessForTenant(t *testing.T, f *testFixture, tenantID string) *authz.BootstrapSession {
	t.Helper()
	row, err := f.tn.FindByID(context.Background(), tenantID)
	if err != nil {
		t.Fatalf("faSessForTenant FindByID: %v", err)
	}
	return &authz.BootstrapSession{
		Subject:       authz.NormalizeEmail(row.AdminEmail),
		JTI:           "jti-fa-" + tenantID,
		BoundTenantID: tenantID,
		Roles:         []authz.Role{authz.RoleOrgAdmin},
	}
}

func TestCompleteTenant_B1CapabilityProvisions(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	spy := &NoopProvisionStarter{}
	f.svc.Provisioner = spy

	out, code, err := f.svc.CompleteTenant(ctx, boundSess(id), "acme", "b1-complete")
	if err != nil || code != 202 || out.Status != StatusProvisioning {
		t.Fatalf("B1 complete = %+v/%d/%v, want provisioning/202", out, code, err)
	}
	if n := len(spy.Started); n != 1 {
		t.Fatalf("provisioner starts = %d, want 1", n)
	}
	row, err := f.tn.FindByID(ctx, id)
	if err != nil || row.Status != StatusProvisioning {
		t.Fatalf("row after B1 complete = %+v/%v, want provisioning", row, err)
	}
}

func TestCompleteTenant_B1CapabilityReplays(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	spy := &NoopProvisionStarter{}
	f.svc.Provisioner = spy
	sess := boundSess(id)

	first, code1, err := f.svc.CompleteTenant(ctx, sess, "acme", "b1-replay")
	if err != nil || code1 != 202 {
		t.Fatalf("first complete = %+v/%d/%v", first, code1, err)
	}
	second, code2, err := f.svc.CompleteTenant(ctx, sess, "acme", "b1-replay")
	if err != nil || code2 != 200 || second != first {
		t.Fatalf("replay = %+v/%d/%v (first %+v)", second, code2, err, first)
	}
	if n := len(spy.Started); n != 1 {
		t.Fatalf("replay started provisioning %d time(s), want 1 total", n)
	}
}

func TestCompleteTenant_FirstAdminEmailMatchGoesActive(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	spy := &NoopProvisionStarter{}
	f.svc.Provisioner = spy

	out, code, err := f.svc.CompleteTenant(ctx, faSessForTenant(t, f, id), "acme", "fa-match")
	if err != nil || code != 202 || out.Status != StatusActive {
		t.Fatalf("FA complete = %+v/%d/%v, want active/202", out, code, err)
	}
	if n := len(spy.Started); n != 0 {
		t.Fatalf("FA leg started provisioning %d time(s), want 0", n)
	}
	row, err := f.tn.FindByID(ctx, id)
	if err != nil || row.Status != StatusActive {
		t.Fatalf("row after FA complete = %+v/%v, want active", row, err)
	}
}

func TestCompleteTenant_FirstAdminEmailMismatchRefusesWithZeroWrites(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	spy := &NoopProvisionStarter{}
	f.svc.Provisioner = spy
	sess := faSessForTenant(t, f, id)
	sess.Subject = "attacker@elsewhere.test"

	_, code, err := f.svc.CompleteTenant(ctx, sess, "acme", "fa-mismatch")
	if codeOfErr(t, err) != CodeForbidden {
		t.Fatalf("mismatch complete = code %d / %v, want forbidden", code, err)
	}
	row, err := f.tn.FindByID(ctx, id)
	if err != nil || row.Status != StatusWizardInProgress {
		t.Fatalf("row after mismatch = %+v/%v, want unchanged wizard_in_progress", row, err)
	}
	if n := len(spy.Started); n != 0 {
		t.Fatalf("mismatch started provisioning %d time(s), want 0", n)
	}
}

func TestCompleteTenant_NoCapabilityRefuses(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)
	sess.Roles = nil

	_, code, err := f.svc.CompleteTenant(ctx, sess, "acme", "no-cap")
	if codeOfErr(t, err) != CodeForbidden {
		t.Fatalf("no-capability complete = code %d / %v, want forbidden", code, err)
	}
	row, _ := f.tn.FindByID(ctx, id)
	if row.Status != StatusWizardInProgress {
		t.Fatalf("row status = %q, want unchanged wizard_in_progress", row.Status)
	}
}

func TestCompleteTenant_InvalidRoleRefuses(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)
	sess.Roles = []authz.Role{authz.Role("ghost")}

	_, code, err := f.svc.CompleteTenant(ctx, sess, "acme", "bad-role")
	if codeOfErr(t, err) != CodeForbidden {
		t.Fatalf("invalid-role complete = code %d / %v, want forbidden", code, err)
	}
	row, _ := f.tn.FindByID(ctx, id)
	if row.Status != StatusWizardInProgress {
		t.Fatalf("row status = %q, want unchanged wizard_in_progress", row.Status)
	}
}

func TestCompleteTenant_BothCapabilityEdgesRegistered(t *testing.T) {
	// Both /complete target edges must be live in the closed D2 table:
	// row 2 (bootstrap provisioning) and row 15 (FA active, TKT-383).
	for _, to := range []TenantStatus{StatusProvisioning, StatusActive} {
		e, ok := D2EdgeFor(StatusWizardInProgress, to)
		if !ok || e.Gated {
			t.Fatalf("wizard_in_progress -> %s must be registered and ungated, got %+v ok=%v", to, e, ok)
		}
	}
}

// TKT-384 reopen (a): a stored 202 `active` outcome left behind by the stale
// binary, with the row still wizard_in_progress, must NOT be replayed. The
// status-aware guard re-reads the row, rejects the stale body and lets the
// re-run actually write active (the live defect: 202 active, row unchanged).
func TestCompleteTenant_StaleActiveRecordReruns(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	spy := &NoopProvisionStarter{}
	f.svc.Provisioner = spy

	stale := CompleteTenantResponse{ID: id, Slug: "acme", Status: StatusActive}
	body, err := json.Marshal(stale)
	if err != nil {
		t.Fatalf("marshal stale body: %v", err)
	}
	if err := f.svc.Idem.Save(ctx, &IdempotentRecord{
		Op: "complete:" + id, Key: "stale-active", Status: 202, Body: body,
	}); err != nil {
		t.Fatalf("seed stale idempotency record: %v", err)
	}
	if row, _ := f.tn.FindByID(ctx, id); row.Status != StatusWizardInProgress {
		t.Fatalf("precondition status = %q, want wizard_in_progress", row.Status)
	}

	out, code, err := f.svc.CompleteTenant(ctx, faSessForTenant(t, f, id), "acme", "stale-active")
	if err != nil || code != 202 || out.Status != StatusActive {
		t.Fatalf("stale-record complete = %+v/%d/%v, want active/202", out, code, err)
	}
	row, err := f.tn.FindByID(ctx, id)
	if err != nil || row.Status != StatusActive {
		t.Fatalf("row after stale-record re-run = %+v/%v, want active", row, err)
	}
	if n := len(spy.Started); n != 0 {
		t.Fatalf("FA leg started provisioning %d time(s), want 0", n)
	}
}

// TKT-384 reopen (b): a stored active outcome whose row really is active is
// still replayed with 200 and the exact stored body — genuine idempotency is
// unchanged by the new guard.
func TestCompleteTenant_CurrentActiveRecordStillReplays(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")

	first, code, err := f.svc.CompleteTenant(ctx, faSessForTenant(t, f, id), "acme", "current-active")
	if err != nil || code != 202 || first.Status != StatusActive {
		t.Fatalf("first complete = %+v/%d/%v, want active/202", first, code, err)
	}
	replay, code, err := f.svc.CompleteTenant(ctx, faSessForTenant(t, f, id), "acme", "current-active")
	if err != nil || code != 200 || replay != first {
		t.Fatalf("genuine replay = %+v/%d/%v (first %+v)", replay, code, err, first)
	}
	row, err := f.tn.FindByID(ctx, id)
	if err != nil || row.Status != StatusActive {
		t.Fatalf("row after genuine replay = %+v/%v, want active", row, err)
	}
}
