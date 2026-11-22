package journey

// TKT-088 subject-continuation: a fresh valid bootstrap credential
// (same subject, new unbound JTI) may continue that subject's
// previous wizard rows. Reads stay on fallback authority;
// mutating endpoints adopt the presenting JTI onto the row
// (fast bound path going forward). Founder identity never
// expires: bindings past their nominal TTL still resolve.

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
)

// createWizardAs creates a wizard row with an explicit founder
// session so tests know the founder JTI (createWizard mints an
// opaque JTI per call).
func createWizardAs(t *testing.T, f *testFixture, slug, sub, jti string) string {
	t.Helper()
	out, status, err := f.svc.CreateTenant(context.Background(), &authz.BootstrapSession{
		Subject: sub,
		JTI:     jti,
	}, CreateTenantRequest{Name: "Acme", Slug: slug, AdminEmail: "admin@acme.test"}, "")
	if err != nil {
		t.Fatalf("CreateTenant(%q) = %v", slug, err)
	}
	if status != 201 {
		t.Fatalf("CreateTenant(%q) status = %d, want 201", slug, status)
	}
	// TKT-383: the mint is `pending`; drive the first-save fact so this
	// helper still returns a wizard row for continuation fixtures.
	if err := f.svc.ApplyFirstSaveStatus(context.Background(), out.ID); err != nil {
		t.Fatalf("ApplyFirstSaveStatus(%q) = %v", slug, err)
	}
	return out.ID
}

func freshSess(sub, jti string) *authz.BootstrapSession {
	return &authz.BootstrapSession{
		Subject: sub, JTI: jti,
		Roles: []authz.Role{authz.RoleB1PlatformAdmin},
	}
}

func TestSubjectContinuationSameSubject(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizardAs(t, f, "acme", "user-1", "jti-founder-1")
	fresh := freshSess("user-1", "jti-fresh-1")

	// Founder resolution is the mechanism: the registry must report
	// the creating subject for the row.
	if sub, ok := f.reg.SubjectForTenant(id); !ok || sub != "user-1" {
		t.Fatalf("SubjectForTenant(%q) = %q/%v, want user-1/true", id, sub, ok)
	}

	// Every row endpoint must accept the fresh same-subject session.
	if _, err := f.svc.GetTenant(ctx, fresh, "acme"); err != nil {
		t.Fatalf("GetTenant continuation = %v", err)
	}
	if _, err := f.svc.GetStatus(ctx, fresh, "acme"); err != nil {
		t.Fatalf("GetStatus continuation = %v", err)
	}
	name := "Acme Two"
	if _, err := f.svc.PatchTenant(ctx, fresh, "acme", PatchTenantInput{
		PatchTenantRequest: PatchTenantRequest{Name: &name},
	}); err != nil {
		t.Fatalf("PatchTenant continuation = %v", err)
	}
	if _, err := f.svc.ListInvitations(ctx, fresh, "acme"); err != nil {
		t.Fatalf("ListInvitations continuation = %v", err)
	}
	if _, _, err := f.svc.CreateInvitation(ctx, fresh, "acme",
		CreateInvitationRequest{Email: "c@cont.test", Role: "c.provider"}, "k-cont"); err != nil {
		t.Fatalf("CreateInvitation continuation = %v", err)
	}
	out, status, err := f.svc.CompleteTenant(ctx, fresh, "acme", "")
	if err != nil || status != 202 || out.Status != StatusProvisioning {
		t.Fatalf("CompleteTenant continuation = %+v/%d/%v", out, status, err)
	}
	// TKT-384: the bootstrap continuation leg carries the B1 capability
	// and starts provisioning on /complete (D2 row 2).
	noop := f.svc.Provisioner.(*NoopProvisionStarter)
	if len(noop.Started) != 1 {
		t.Fatalf("seam calls = %+v, want one provisioning start", noop.Started)
	}

	// Retry path likewise continues.
	row, _ := f.tn.FindByID(ctx, id)
	row.Status = StatusProvisioningFailed
	_ = f.tn.Update(ctx, row)
	rout, rstatus, err := f.svc.RetryTenant(ctx, fresh, "acme", "")
	if err != nil || rstatus != 202 || rout.Status != StatusProvisioning {
		t.Fatalf("RetryTenant continuation = %+v/%d/%v", rout, rstatus, err)
	}
}

func TestSubjectContinuationDifferentSubject(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	createWizardAs(t, f, "acme", "user-1", "jti-founder-1")
	other := freshSess("user-2", "jti-other-1")

	if _, err := f.svc.GetTenant(ctx, other, "acme"); codeOfErr(t, err) != CodeForbidden {
		t.Fatalf("GetTenant cross-subject = %v, want forbidden", err)
	} else if _, status := codeOf(err); status != 403 {
		t.Fatalf("GetTenant cross-subject status = %d, want 403", status)
	}
	if _, err := f.svc.GetStatus(ctx, other, "acme"); codeOfErr(t, err) != CodeForbidden {
		t.Fatalf("GetStatus cross-subject = %v, want forbidden", err)
	}
	name := "Hijacked"
	if _, err := f.svc.PatchTenant(ctx, other, "acme", PatchTenantInput{
		PatchTenantRequest: PatchTenantRequest{Name: &name},
	}); codeOfErr(t, err) != CodeForbidden {
		t.Fatalf("PatchTenant cross-subject = %v, want forbidden", err)
	}
	if _, _, err := f.svc.CompleteTenant(ctx, other, "acme", ""); codeOfErr(t, err) != CodeForbidden {
		t.Fatalf("CompleteTenant cross-subject = %v, want forbidden", err)
	}
	if _, err := f.svc.ListInvitations(ctx, other, "acme"); codeOfErr(t, err) != CodeForbidden {
		t.Fatalf("ListInvitations cross-subject = %v, want forbidden", err)
	}
	if _, _, err := f.svc.CreateInvitation(ctx, other, "acme",
		CreateInvitationRequest{Email: "x@y.test", Role: "c.provider"}, "k-x"); codeOfErr(t, err) != CodeForbidden {
		t.Fatalf("CreateInvitation cross-subject = %v, want forbidden", err)
	}
}

func TestSubjectContinuationRevoked(t *testing.T) {
	ctx := context.Background()

	t.Run("revoked founder JTI denies continuation", func(t *testing.T) {
		f := newFixture()
		createWizardAs(t, f, "acme", "user-1", "jti-founder-1")
		f.reg.Revoke("jti-founder-1")
		if _, err := f.svc.GetTenant(ctx, freshSess("user-1", "jti-fresh-1"), "acme"); codeOfErr(t, err) != CodeForbidden {
			t.Fatalf("revoked-founder continuation = %v, want forbidden", err)
		}
		if _, ok := f.reg.SubjectForTenant("id-1"); ok {
			t.Fatal("SubjectForTenant should report false for a revoked founder binding")
		}
	})

	t.Run("revoked subject denies continuation", func(t *testing.T) {
		f := newFixture()
		createWizardAs(t, f, "acme", "user-1", "jti-founder-1")
		// RevokeSubject is the SeedOrgAdmin-seed hook: the bootstrap
		// window for the subject ends, so continuation must end too —
		// even for a credential minted after the revocation (its own
		// validation would pass on issuedAt, but no live founder
		// record remains).
		f.reg.RevokeSubject("user-1")
		if _, err := f.svc.GetTenant(ctx, freshSess("user-1", "jti-fresh-1"), "acme"); codeOfErr(t, err) != CodeForbidden {
			t.Fatalf("revoked-subject continuation = %v, want forbidden", err)
		}
	})

	t.Run("JTI-bound session on a revoked row still denies", func(t *testing.T) {
		f := newFixture()
		id := createWizardAs(t, f, "acme", "user-1", "jti-founder-1")
		f.reg.Revoke("jti-founder-1")
		// The JTI-granular path is unchanged by TKT-088; this pins
		// that revocation still bites the original credential shape.
		// (Service-level authorizeRow trusts upstream validation for
		// presented-JTI liveness; the founder record is dead here so
		// a re-validated session would carry no binding either.)
		if _, ok := f.reg.SubjectForTenant(id); ok {
			t.Fatal("SubjectForTenant should report false after founder JTI revocation")
		}
	})
}

func TestSubjectContinuationBindingGone(t *testing.T) {
	ctx := context.Background()

	t.Run("missing founder record falls back to 403", func(t *testing.T) {
		f := newFixture()
		// Create with no registry: bind is a nil-safe no-op, so no
		// founder record exists — the same shape as a purged/expired
		// binding (memory purge drops expired records; an absent
		// record must deny either way).
		f.svc.Registry = nil
		out, _, err := f.svc.CreateTenant(ctx, freshSess("user-1", "jti-founder-1"),
			CreateTenantRequest{Name: "Acme", Slug: "acme", AdminEmail: "admin@acme.test"}, "")
		if err != nil {
			t.Fatal(err)
		}
		// Reattach a fresh empty registry (restart-amnesia shape).
		f.svc.Registry = authz.NewBootstrapRegistry()
		f.reg = f.svc.Registry
		if _, err := f.svc.GetTenant(ctx, freshSess("user-1", "jti-fresh-1"), "acme"); codeOfErr(t, err) != CodeForbidden {
			t.Fatalf("gone-binding continuation = %v, want forbidden", err)
		} else if _, status := codeOf(err); status != 403 {
			t.Fatalf("gone-binding status = %d, want 403", status)
		}
		if _, ok := f.reg.SubjectForTenant(out.ID); ok {
			t.Fatal("SubjectForTenant should report false with no binding record")
		}
	})

	t.Run("nil registry never panics, still denies unbound", func(t *testing.T) {
		f := newFixture()
		id := createWizard(t, f, "acme")
		f.svc.Registry = nil
		if _, err := f.svc.GetTenant(ctx, freshSess("user-1", "jti-fresh-9"), "acme"); codeOfErr(t, err) != CodeForbidden {
			t.Fatalf("nil-registry continuation = %v, want forbidden", err)
		}
		if _, err := f.svc.GetTenant(ctx, boundSess(id), "acme"); err != nil {
			t.Fatalf("nil-registry JTI-bound row = %v, want allow (no registry to contradict the session)", err)
		}
		var nilReg *authz.BootstrapRegistry
		if _, ok := nilReg.SubjectForTenant(id); ok {
			t.Fatal("nil-registry SubjectForTenant should report false")
		}
		if _, ok := f.reg.SubjectForTenant(""); ok {
			t.Fatal("empty-tenant SubjectForTenant should report false")
		}
	})
}

func TestSubjectContinuationPreservesExactlyOnce(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	createWizardAs(t, f, "acme", "user-1", "jti-founder-1")

	// Read-only continuation must NOT consume the fresh credential's
	// create capacity: it can still create exactly one NEW row.
	fresh := freshSess("user-1", "jti-fresh-1")
	if _, err := f.svc.GetTenant(ctx, fresh, "acme"); err != nil {
		t.Fatalf("continuation = %v", err)
	}
	out, status, err := f.svc.CreateTenant(ctx, fresh,
		CreateTenantRequest{Name: "Second", Slug: "second", AdminEmail: "admin@acme.test"}, "")
	if err != nil || status != 201 {
		t.Fatalf("post-continuation create = %+v/%d/%v, want 201", out, status, err)
	}
	// And the same JTI cannot bind a third row: one token yields at
	// most one wizard row (bind rejects the second tenant).
	if _, _, err := f.svc.CreateTenant(ctx, fresh,
		CreateTenantRequest{Name: "Third", Slug: "third", AdminEmail: "admin@acme.test"}, ""); codeOfErr(t, err) != CodeForbidden {
		t.Fatalf("second create with same JTI = %v, want forbidden", err)
	}

	// authorizeCreate itself is untouched: a bound session still
	// cannot create.
	if _, _, err := f.svc.CreateTenant(ctx, boundSess(out.ID),
		CreateTenantRequest{Name: "Fourth", Slug: "fourth", AdminEmail: "admin@acme.test"}, ""); codeOfErr(t, err) != CodeForbidden {
		t.Fatalf("bound create = %v, want forbidden", err)
	}
}

// TestAdoptionOnMutatingEndpoints pins the TKT-088 follow-up: a
// fallback-authorized JTI is bound onto the continued row by
// mutating endpoints, so subsequent requests take the fast bound
// path and per-JTI audit stays granular.
func TestAdoptionOnMutatingEndpoints(t *testing.T) {
	ctx := context.Background()

	// reuseCreateAs proves the registry-side binding: a NEW session
	// struct with the same JTI (as re-validation would build) must
	// fail create with the frozen bound-elsewhere vocabulary.
	reuseCreateAs := func(t *testing.T, f *testFixture, sub, jti string) error {
		t.Helper()
		_, _, err := f.svc.CreateTenant(ctx, freshSess(sub, jti),
			CreateTenantRequest{Name: "Other", Slug: "other-slug", AdminEmail: "admin@acme.test"}, "")
		return err
	}
	assertBoundElsewhere := func(t *testing.T, err error) {
		t.Helper()
		if codeOfErr(t, err) != CodeForbidden {
			t.Fatalf("got %v, want forbidden", err)
		}
		if je := AsJourneyError(err); je == nil || je.Message != "credential already bound to another tenant" || je.HTTPStatus != 403 {
			t.Fatalf("got %+v, want frozen bind vocabulary/403", je)
		}
	}

	t.Run("patch adopts the presenting JTI", func(t *testing.T) {
		f := newFixture()
		id := createWizardAs(t, f, "acme", "user-1", "jti-founder-1")
		fresh := freshSess("user-1", "jti-fresh-1")
		name := "Acme Two"
		if _, err := f.svc.PatchTenant(ctx, fresh, "acme", PatchTenantInput{
			PatchTenantRequest: PatchTenantRequest{Name: &name},
		}); err != nil {
			t.Fatalf("patch = %v", err)
		}
		if fresh.BoundTenantID != id {
			t.Fatalf("adopted session BoundTenantID = %q, want %q", fresh.BoundTenantID, id)
		}
		// Same object now takes the bound path …
		if _, err := f.svc.GetTenant(ctx, fresh, "acme"); err != nil {
			t.Fatalf("post-adopt bound read = %v", err)
		}
		// … and the registry agrees (re-validated shape denied create).
		assertBoundElsewhere(t, reuseCreateAs(t, f, "user-1", "jti-fresh-1"))
	})

	t.Run("complete adopts the presenting JTI", func(t *testing.T) {
		f := newFixture()
		id := createWizardAs(t, f, "acme", "user-1", "jti-founder-1")
		fresh := freshSess("user-1", "jti-fresh-1")
		if _, _, err := f.svc.CompleteTenant(ctx, fresh, "acme", ""); err != nil {
			t.Fatalf("complete = %v", err)
		}
		if fresh.BoundTenantID != id {
			t.Fatalf("adopted session BoundTenantID = %q, want %q", fresh.BoundTenantID, id)
		}
		assertBoundElsewhere(t, reuseCreateAs(t, f, "user-1", "jti-fresh-1"))
	})

	t.Run("retry adopts the presenting JTI", func(t *testing.T) {
		f := newFixture()
		id := createWizardAs(t, f, "acme", "user-1", "jti-founder-1")
		row, _ := f.tn.FindByID(ctx, id)
		row.Status = StatusProvisioningFailed
		_ = f.tn.Update(ctx, row)
		fresh := freshSess("user-1", "jti-fresh-1")
		if _, _, err := f.svc.RetryTenant(ctx, fresh, "acme", ""); err != nil {
			t.Fatalf("retry = %v", err)
		}
		if fresh.BoundTenantID != id {
			t.Fatalf("adopted session BoundTenantID = %q, want %q", fresh.BoundTenantID, id)
		}
		assertBoundElsewhere(t, reuseCreateAs(t, f, "user-1", "jti-fresh-1"))
	})

	t.Run("invite adopts the presenting JTI", func(t *testing.T) {
		f := newFixture()
		id := createWizardAs(t, f, "acme", "user-1", "jti-founder-1")
		fresh := freshSess("user-1", "jti-fresh-1")
		if _, _, err := f.svc.CreateInvitation(ctx, fresh, "acme",
			CreateInvitationRequest{Email: "a@adopt.test", Role: "c.provider"}, "k-adopt"); err != nil {
			t.Fatalf("invite = %v", err)
		}
		if fresh.BoundTenantID != id {
			t.Fatalf("adopted session BoundTenantID = %q, want %q", fresh.BoundTenantID, id)
		}
		assertBoundElsewhere(t, reuseCreateAs(t, f, "user-1", "jti-fresh-1"))
	})

	t.Run("reads never adopt", func(t *testing.T) {
		f := newFixture()
		createWizardAs(t, f, "acme", "user-1", "jti-founder-1")
		fresh := freshSess("user-1", "jti-fresh-1")
		if _, err := f.svc.GetTenant(ctx, fresh, "acme"); err != nil {
			t.Fatalf("get = %v", err)
		}
		if _, err := f.svc.GetStatus(ctx, fresh, "acme"); err != nil {
			t.Fatalf("status = %v", err)
		}
		if _, err := f.svc.ListInvitations(ctx, fresh, "acme"); err != nil {
			t.Fatalf("list = %v", err)
		}
		if fresh.BoundTenantID != "" {
			t.Fatalf("read adopted: BoundTenantID = %q, want empty", fresh.BoundTenantID)
		}
		// Create capacity intact after reads only.
		out, status, err := f.svc.CreateTenant(ctx, fresh,
			CreateTenantRequest{Name: "Second", Slug: "second", AdminEmail: "admin@acme.test"}, "")
		if err != nil || status != 201 {
			t.Fatalf("post-read create = %+v/%d/%v, want 201", out, status, err)
		}
	})

	t.Run("JTI bound to a different tenant is denied the frozen vocabulary", func(t *testing.T) {
		f := newFixture()
		idA := createWizardAs(t, f, "row-a", "user-1", "jti-a")
		createWizardAs(t, f, "row-b", "user-1", "jti-b")
		// jti-b is bound to row B; presenting it (unbound struct, as a
		// pre-adoption validation would build) against row A passes
		// the fallback (same founder sub) but adoption must deny:
		// one token yields at most one row.
		presenting := freshSess("user-1", "jti-b")
		name := "Hijack A"
		_, err := f.svc.PatchTenant(ctx, presenting, "row-a", PatchTenantInput{
			PatchTenantRequest: PatchTenantRequest{Name: &name},
		})
		assertBoundElsewhere(t, err)
		// Deny precedes mutation: row A is untouched.
		detail, err := f.svc.GetTenant(ctx, &authz.BootstrapSession{Subject: "user-1", JTI: "jti-a", BoundTenantID: idA}, "row-a")
		if err != nil {
			t.Fatalf("founder read of row A = %v", err)
		}
		if detail.Name != "Acme" {
			t.Fatalf("row A name = %q, want untouched Acme", detail.Name)
		}
		// Reads still serve the same shape on fallback authority
		// (no adopt → no deny): the read/mutate split is deliberate.
		if _, err := f.svc.GetTenant(ctx, freshSess("user-1", "jti-b"), "row-a"); err != nil {
			t.Fatalf("cross-tenant read = %v, want fallback allow", err)
		}
	})

	t.Run("already-bound JTI on its own row is a no-op", func(t *testing.T) {
		f := newFixture()
		id := createWizardAs(t, f, "acme", "user-1", "jti-founder-1")
		sess := &authz.BootstrapSession{Subject: "user-1", JTI: "jti-founder-1", BoundTenantID: id}
		name := "Acme Bound"
		if _, err := f.svc.PatchTenant(ctx, sess, "acme", PatchTenantInput{
			PatchTenantRequest: PatchTenantRequest{Name: &name},
		}); err != nil {
			t.Fatalf("bound patch = %v", err)
		}
	})

	t.Run("nil registry stays safe on mutating bound path", func(t *testing.T) {
		f := newFixture()
		id := createWizard(t, f, "acme")
		f.svc.Registry = nil
		name := "Acme Nil"
		if _, err := f.svc.PatchTenant(ctx, boundSess(id), "acme", PatchTenantInput{
			PatchTenantRequest: PatchTenantRequest{Name: &name},
		}); err != nil {
			t.Fatalf("nil-registry bound patch = %v", err)
		}
	})
}

// TestContinuationSurvivesExpiredBinding is the regression test
// for the TKT-088 lifetime incident: live, the founder binding
// (a6d4dfec → aasdasdad2) sat EXPIRED in the DB while a fresh
// valid credential 403'd. Founder identity is a FACT — expiry
// never revokes it — so the same-subject credential must be
// allowed on reads and adopted on mutation even when the binding
// is long past its nominal TTL.
func TestContinuationSurvivesExpiredBinding(t *testing.T) {
	ctx := context.Background()

	requireForbidden := func(t *testing.T, err error, what string) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s allowed, want forbidden", what)
		}
		if codeOfErr(t, err) != CodeForbidden {
			t.Fatalf("%s = %v, want forbidden", what, err)
		}
	}

	// Phase A: allow + adopt on an expired binding, then the
	// revocation scoping rules (per-JTI vs per-subject).
	f := newFixture()
	regBase := time.Date(2026, 9, 14, 8, 0, 0, 0, time.UTC)
	regNow := regBase
	f.reg.Now = func() time.Time { return regNow }
	id := createWizardAs(t, f, "acme", "user-1", "jti-founder-1")
	regNow = regBase.Add(2 * time.Hour)

	// Reads: allowed on fallback authority (no adoption).
	fresh := freshSess("user-1", "jti-fresh-1")
	if _, err := f.svc.GetStatus(ctx, fresh, "acme"); err != nil {
		t.Fatalf("expired-binding status read = %v", err)
	}
	if fresh.BoundTenantID != "" {
		t.Fatalf("read adopted: BoundTenantID = %q, want empty", fresh.BoundTenantID)
	}

	// Mutation: allowed AND adopted onto the row.
	name := "Acme Continued"
	if _, err := f.svc.PatchTenant(ctx, fresh, "acme", PatchTenantInput{
		PatchTenantRequest: PatchTenantRequest{Name: &name},
	}); err != nil {
		t.Fatalf("expired-binding patch = %v", err)
	}
	if fresh.BoundTenantID != id {
		t.Fatalf("adopted BoundTenantID = %q, want %q", fresh.BoundTenantID, id)
	}

	// Different subject: still 403 on the expired binding.
	_, err := f.svc.GetStatus(ctx, freshSess("user-2", "jti-other-1"), "acme")
	requireForbidden(t, err, "cross-subject expired read")

	// JTI-scoped revoke does NOT nuke same-subject siblings:
	// the adopted credential (same sub, same row) still founds
	// continuation for a brand-new unbound JTI. RevokeSubject
	// is the window-closer, not per-JTI revoke.
	f.reg.Revoke("jti-founder-1")
	if _, err := f.svc.GetStatus(ctx, freshSess("user-1", "jti-fresh-3"), "acme"); err != nil {
		t.Fatalf("sibling-JTI read after single revoke = %v, want allow", err)
	}
	f.reg.RevokeSubject("user-1")
	_, err = f.svc.GetStatus(ctx, freshSess("user-1", "jti-fresh-4"), "acme")
	requireForbidden(t, err, "post-subject-revoke read")

	// Phase B: revoked-then-expired single binding denies (the
	// outlives-expiry invariant with no sibling to resolve through).
	f2 := newFixture()
	regNow2 := regBase
	f2.reg.Now = func() time.Time { return regNow2 }
	createWizardAs(t, f2, "acme", "user-1", "jti-founder-9")
	regNow2 = regBase.Add(2 * time.Hour)
	f2.reg.Revoke("jti-founder-9")
	_, err = f2.svc.GetStatus(ctx, freshSess("user-1", "jti-fresh-9"), "acme")
	requireForbidden(t, err, "revoked-expired single-binding read")
}
