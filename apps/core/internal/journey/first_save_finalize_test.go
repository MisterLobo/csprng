package journey

// TKT-383 — hermetic pins for the canonical mint edge: CreateTenant mints at
// `pending`, the first save (PatchTenant) commits D2 row 1 to
// `wizard_in_progress`, and the rest of the walk still reaches `active`.
// No Temporal, no Postgres DSN.

import (
	"context"
	"testing"
)

func TestFirstSaveStatus_MintAndTransition(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	sess := unboundSess()
	out, code, err := f.svc.CreateTenant(ctx, sess, CreateTenantRequest{
		Name: "Acme", Slug: "mint", AdminEmail: "admin@mint.test",
	}, "")
	if err != nil || code != 201 {
		t.Fatalf("CreateTenant = %+v/%d/%v", out, code, err)
	}
	if out.Status != StatusPending {
		t.Fatalf("create response status = %q, want pending", out.Status)
	}
	row, err := f.tn.FindByID(ctx, out.ID)
	if err != nil || row.Status != StatusPending {
		t.Fatalf("minted row = %+v/%v, want pending", row, err)
	}

	receipts := &captureReceiptSink{}
	f.svc.TransitionReceipts = receipts
	if err := f.svc.ApplyFirstSaveStatus(ctx, out.ID); err != nil {
		t.Fatalf("ApplyFirstSaveStatus: %v", err)
	}
	row, err = f.tn.FindByID(ctx, out.ID)
	if err != nil || row.Status != StatusWizardInProgress {
		t.Fatalf("row after first save = %+v/%v, want wizard_in_progress", row, err)
	}
	if len(receipts.rows) == 0 {
		t.Fatal("first-save must emit a D9 transition receipt")
	}
	n := len(receipts.rows)

	// Repeated first-save: already-applied fact — success, zero writes.
	if err := f.svc.ApplyFirstSaveStatus(ctx, out.ID); err != nil {
		t.Fatalf("repeat ApplyFirstSaveStatus: %v", err)
	}
	if got := len(receipts.rows) - n; got != 0 {
		t.Fatalf("repeat first-save wrote %d extra receipt(s), want 0", got)
	}
	row, err = f.tn.FindByID(ctx, out.ID)
	if err != nil || row.Status != StatusWizardInProgress {
		t.Fatalf("row after repeat = %+v/%v, want wizard_in_progress", row, err)
	}
}

func TestFirstSaveStatus_RefusesOutOfWalkSources(t *testing.T) {
	ctx := context.Background()
	for _, st := range []TenantStatus{StatusSuspended, StatusAbandoned, StatusDeleted} {
		t.Run(string(st), func(t *testing.T) {
			f := newFixture()
			id := createWizard(t, f, "acme")
			row, err := f.tn.FindByID(ctx, id)
			if err != nil {
				t.Fatalf("FindByID: %v", err)
			}
			row.Status = st
			if err := f.tn.Update(ctx, row); err != nil {
				t.Fatalf("Update to %q: %v", st, err)
			}
			if err := f.svc.ApplyFirstSaveStatus(ctx, id); err == nil {
				t.Fatalf("first save from %q must refuse", st)
			}
			after, _ := f.tn.FindByID(ctx, id)
			if after.Status != st {
				t.Fatalf("refused first save rewrote status to %q", after.Status)
			}
		})
	}
}

func TestPatchTenant_FirstSaveOpensWizardAndAllowsStepOneSlugEdit(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	sess := unboundSess()
	out, _, err := f.svc.CreateTenant(ctx, sess, CreateTenantRequest{
		Name: "Acme", Slug: "original", AdminEmail: "admin@original.test",
	}, "")
	if err != nil {
		t.Fatalf("CreateTenant: %v", err)
	}
	if out.Status != StatusPending {
		t.Fatalf("mint status = %q, want pending", out.Status)
	}

	// Step-1 save renames the reserved slug. The finalizer must transition
	// BEFORE the slug-lock check, otherwise this returns 409 slug_locked.
	name := "Renamed"
	newSlug := "renamed"
	if _, err := f.svc.PatchTenant(ctx, sess, "original", PatchTenantInput{
		PatchTenantRequest: PatchTenantRequest{Name: &name},
		Slug:               &newSlug,
	}); err != nil {
		t.Fatalf("first-save PATCH with slug edit: %v", err)
	}

	row, err := f.tn.FindBySlug(ctx, newSlug)
	if err != nil || row.Status != StatusWizardInProgress {
		t.Fatalf("row at new slug = %+v/%v, want wizard_in_progress", row, err)
	}
	if _, err := f.tn.FindBySlug(ctx, "original"); err != ErrTenantNotFound {
		t.Fatalf("old slug still resolves: %v", err)
	}
	// A repeat first-save PATCH on the wizard row is a no-op (no rewind).
	name2 := "Again"
	if _, err := f.svc.PatchTenant(ctx, sess, newSlug, PatchTenantInput{
		PatchTenantRequest: PatchTenantRequest{Name: &name2},
	}); err != nil {
		t.Fatalf("repeat PATCH: %v", err)
	}
	row, _ = f.tn.FindBySlug(ctx, newSlug)
	if row.Status != StatusWizardInProgress || row.Name != "Again" {
		t.Fatalf("row after repeat PATCH = %+v, want wizard_in_progress/Again", row)
	}
}

func TestFullWalk_PendingThroughFirstSaveToActive(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	sess := unboundSess()
	out, _, err := f.svc.CreateTenant(ctx, sess, CreateTenantRequest{
		Name: "Acme", Slug: "walk", AdminEmail: "admin@walk.test",
	}, "")
	if err != nil {
		t.Fatalf("CreateTenant: %v", err)
	}
	if out.Status != StatusPending {
		t.Fatalf("mint status = %q, want pending", out.Status)
	}
	if err := f.svc.ApplyFirstSaveStatus(ctx, out.ID); err != nil {
		t.Fatalf("ApplyFirstSaveStatus: %v", err)
	}
	mid, err := f.tn.FindByID(ctx, out.ID)
	if err != nil || mid.Status != StatusWizardInProgress {
		t.Fatalf("after first save = %+v/%v, want wizard_in_progress", mid, err)
	}

	spy := &NoopProvisionStarter{}
	f.svc.Provisioner = spy
	done, code, err := f.svc.CompleteTenant(ctx, faSessForTenant(t, f, out.ID), out.Slug, "walk-complete-key")
	if err != nil || code != 202 || done.Status != StatusActive {
		t.Fatalf("complete = %+v/%d/%v, want active/202", done, code, err)
	}
	end, err := f.tn.FindByID(ctx, out.ID)
	if err != nil || end.Status != StatusActive {
		t.Fatalf("row after complete = %+v/%v, want active", end, err)
	}
	if len(spy.Started) != 0 {
		t.Fatalf("complete started provisioning %d time(s), want 0", len(spy.Started))
	}
}
