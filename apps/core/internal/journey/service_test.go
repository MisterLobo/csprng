package journey

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
)

// testFixture wires a Service with mem stores, a fixed clock, and
// deterministic ids/tokens.
type testFixture struct {
	svc *Service
	now time.Time
	reg *authz.BootstrapRegistry
	tn  *MemTenantStore
}

func newFixture() *testFixture {
	f := &testFixture{
		now: time.Date(2026, 9, 13, 12, 0, 0, 0, time.UTC),
		reg: authz.NewBootstrapRegistry(),
		tn:  NewMemTenantStore(),
	}
	n := 0
	f.svc = &Service{
		Tenants:     f.tn,
		Invitations: NewMemInvitationStore(),
		Idem:        NewMemIdempotencyStore(),
		Registry:    f.reg,
		Provisioner: &NoopProvisionStarter{},
		// TKT-099: silence delivery in the shared fixture so the
		// suite stays quiet; delivery-path tests inject their own
		// fake (see email_test.go).
		Mail: SilentEmailSender{},
		// TKT-128 P1 decrypt seam: reverse the memstore's `fake:<email>`
		// ciphertext to the exact recipient. Fail-closed on any other
		// shape (no plaintext fallback to inv.Email — that lives only
		// in the row, never in the send path). Production leaves this
		// nil and uses the OpenBao Transit `pii-email` client.
		DecryptEmail: func(_ context.Context, ciphertext string) (string, error) {
			const prefix = "fake:"
			if !strings.HasPrefix(ciphertext, prefix) {
				return "", fmt.Errorf("test decrypt: unexpected ciphertext %q", ciphertext)
			}
			return strings.TrimPrefix(ciphertext, prefix), nil
		},
		Cfg: Config{
			Now:      func() time.Time { return f.now },
			NewID:    func() string { n++; return "id-" + string(rune('0'+n)) },
			NewToken: func() (string, error) { return "test-token-abc123", nil },
		},
		// TKT-316h: default the shared fixture to the admitting stub
		// seam + capturing sink so pre-existing plan-patch assertions
		// stay meaningful; confirm-seam-specific tests inject their own.
		PlanConfirm: stubPlanConfirmSeam{verdict: PlanConfirmAccepted},
		PlanAudit:   newCaptureConfirmAudit(),
		// TKT-316z: the shared fixture wires the structural shell-mint
		// legs so plan-carrying PATCHes exercise the real mint path
		// against in-memory stubs (no live Stripe). The first Invoice is
		// Stripe's auto-created artefact under default_incomplete — there
		// is no separate invoice leg. Confirm-specific tests may inject
		// their own failures (see shell_mint_test.go).
		Payment:       newStubCredentialingPort(),
		Subscriptions: &stubSubscriptionPort{},
	}
	return f
}

// unboundCounter mints a fresh JTI per unbound session: one token
// yields at most one wizard row, so each create attempt in tests
// needs its own credential (mirroring one mint per user).
var unboundCounter atomic.Int64

// unboundSess is a fresh bootstrap session (may only create). TKT-384:
// a real bootstrap credential carries the B1 capability from mint;
// service-level fixtures carry it too so /complete exercises the
// provisioning leg by default. FA-leg tests opt in via faSessForTenant.
func unboundSess() *authz.BootstrapSession {
	n := unboundCounter.Add(1)
	return &authz.BootstrapSession{
		Subject: "user-1", JTI: "jti-test-" + itoa(n),
		Roles: []authz.Role{authz.RoleB1PlatformAdmin},
	}
}

// boundSess scopes to the created tenant row (bootstrap capability).
func boundSess(tenantID string) *authz.BootstrapSession {
	return &authz.BootstrapSession{
		Subject: "user-1", JTI: "jti-test-bound", BoundTenantID: tenantID,
		Roles: []authz.Role{authz.RoleB1PlatformAdmin},
	}
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func createWizard(t *testing.T, f *testFixture, slug string) string {
	t.Helper()
	ctx := context.Background()
	out, status, err := f.svc.CreateTenant(ctx, unboundSess(), CreateTenantRequest{
		Name: "Acme", Slug: slug, AdminEmail: "admin@acme.test",
	}, "")
	if err != nil {
		t.Fatalf("CreateTenant(%q) = %v", slug, err)
	}
	// TKT-383: the mint is `pending`; drive the first-save fact (D2 row 1)
	// so downstream fixtures start on the canonical wizard row. The mint
	// itself is asserted by TestFirstSaveStatus_MintAndTransition.
	if status != 201 || out.Status != StatusPending {
		t.Fatalf("CreateTenant(%q) = %d/%q, want 201/pending", slug, status, out.Status)
	}
	if err := f.svc.ApplyFirstSaveStatus(ctx, out.ID); err != nil {
		t.Fatalf("ApplyFirstSaveStatus(%q) = %v", slug, err)
	}
	return out.ID
}

func codeOf(err error) (string, int) {
	je := AsJourneyError(err)
	if je == nil {
		return "non-journey:" + err.Error(), 0
	}
	return je.Code, je.HTTPStatus
}

func TestAllowedTransitionsFrozenMachine(t *testing.T) {
	allowed := [][2]TenantStatus{
		{StatusWizardInProgress, StatusProvisioning},
		{StatusWizardInProgress, StatusActive}, // TKT-383: complete is an alias for active (ADR-011a D11)
		{StatusWizardInProgress, StatusAbandoned},
		{StatusProvisioning, StatusActive},
		{StatusProvisioning, StatusProvisioningFailed},
		{StatusProvisioningFailed, StatusProvisioning},
		{StatusActive, StatusSuspended},
		{StatusActive, StatusDeleted},
		{StatusSuspended, StatusActive},
		{StatusSuspended, StatusDeleted},
	}
	for _, tc := range allowed {
		if !CanTransition(tc[0], tc[1]) {
			t.Errorf("CanTransition(%q → %q) = false, want true", tc[0], tc[1])
		}
	}
	denied := [][2]TenantStatus{
		{StatusProvisioning, StatusWizardInProgress}, // no backwards edge
		{StatusProvisioningFailed, StatusActive},     // must go through retry
		{StatusActive, StatusProvisioning},           // no re-provision
		{StatusActive, StatusWizardInProgress},
		{StatusAbandoned, StatusProvisioning}, // terminal
		{StatusAbandoned, StatusActive},
		{StatusDeleted, StatusActive}, // terminal
		{StatusSuspended, StatusProvisioning},
	}
	for _, tc := range denied {
		if CanTransition(tc[0], tc[1]) {
			t.Errorf("CanTransition(%q → %q) = true, want false", tc[0], tc[1])
		}
	}
}

func TestCreateGuards(t *testing.T) {
	ctx := context.Background()

	t.Run("nil session denied 401", func(t *testing.T) {
		f := newFixture()
		_, _, err := f.svc.CreateTenant(ctx, nil, CreateTenantRequest{Name: "A", Slug: "acme", AdminEmail: "a@b.test"}, "")
		if code, status := codeOf(err); code != CodeUnauthorized || status != 401 {
			t.Fatalf("got %v/%d, want unauthorized/401", code, status)
		}
	})

	t.Run("bound session cannot create again 403", func(t *testing.T) {
		f := newFixture()
		id := createWizard(t, f, "acme")
		_, _, err := f.svc.CreateTenant(ctx, boundSess(id), CreateTenantRequest{Name: "B", Slug: "other", AdminEmail: "a@b.test"}, "")
		if code, status := codeOf(err); code != CodeForbidden || status != 403 {
			t.Fatalf("got %v/%d, want forbidden/403", code, status)
		}
	})

	t.Run("duplicate slug 409 slug_taken", func(t *testing.T) {
		f := newFixture()
		createWizard(t, f, "acme")
		_, _, err := f.svc.CreateTenant(ctx, &authz.BootstrapSession{Subject: "user-2", JTI: "jti-2"}, CreateTenantRequest{Name: "B", Slug: "acme", AdminEmail: "b@b.test"}, "")
		if code, status := codeOf(err); code != CodeSlugTaken || status != 409 {
			t.Fatalf("got %v/%d, want slug_taken/409", code, status)
		}
	})

	t.Run("invalid slug 400, empty name and bad email 422", func(t *testing.T) {
		f := newFixture()
		_, _, err := f.svc.CreateTenant(ctx, unboundSess(), CreateTenantRequest{Name: "A", Slug: "1bad", AdminEmail: "a@b.test"}, "")
		if code, _ := codeOf(err); code != CodeInvalidSlug {
			t.Fatalf("got %v, want invalid_slug", code)
		}
		_, _, err = f.svc.CreateTenant(ctx, unboundSess(), CreateTenantRequest{Name: " ", Slug: "goodslug", AdminEmail: "a@b.test"}, "")
		if code, status := codeOf(err); code != CodeValidationFailed || status != 422 {
			t.Fatalf("got %v/%d, want validation_failed/422", code, status)
		}
		_, _, err = f.svc.CreateTenant(ctx, unboundSess(), CreateTenantRequest{Name: "A", Slug: "goodslug", AdminEmail: "not-an-email"}, "")
		if code, _ := codeOf(err); code != CodeValidationFailed {
			t.Fatalf("got %v, want validation_failed", code)
		}
	})

	t.Run("create binds the registry jti to the row", func(t *testing.T) {
		f := newFixture()
		sess := unboundSess()
		out, _, err := f.svc.CreateTenant(ctx, sess, CreateTenantRequest{Name: "A", Slug: "acme", AdminEmail: "a@b.test"}, "")
		if err != nil {
			t.Fatal(err)
		}
		// A second create with the same jti must fail binding elsewhere:
		// simulate by binding-check — service denies bound sessions first.
		if err := f.reg.BindTenant(sess.JTI, sess.Subject, "some-other-id"); err == nil {
			t.Fatal("BindTenant to a different tenant should fail after create bound it")
		}
		if err := f.reg.BindTenant(sess.JTI, sess.Subject, out.ID); err != nil {
			t.Fatalf("re-binding the SAME tenant must be idempotent: %v", err)
		}
	})
}

func TestIdempotencyReplay(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	sess := unboundSess()
	req := CreateTenantRequest{Name: "Acme", Slug: "acme", AdminEmail: "a@b.test"}

	first, s1, err := f.svc.CreateTenant(ctx, sess, req, "key-1")
	if err != nil || s1 != 201 {
		t.Fatalf("first = %v/%d, want 201", err, s1)
	}
	// Replay with a DIFFERENT name payload: original body must win.
	second, s2, err := f.svc.CreateTenant(ctx, &authz.BootstrapSession{Subject: "user-1", JTI: "jti-1"}, CreateTenantRequest{Name: "CHANGED", Slug: "acme", AdminEmail: "a@b.test"}, "key-1")
	if err != nil {
		t.Fatalf("replay = %v", err)
	}
	if s2 != 200 {
		t.Fatalf("replay status = %d, want 200", s2)
	}
	if second != first || second.Name != "Acme" {
		t.Fatalf("replay body = %+v, want original %+v", second, first)
	}
}

func TestRowAuthGuards(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")

	for name, sess := range map[string]*authz.BootstrapSession{
		"nil session 401": nil,
		// TKT-088: the stranger must own NO rows — a same-subject
		// unbound session now continues its own row (see
		// continuation_test.go), so the deny case needs a foreign
		// subject.
		"unbound stranger 403": {Subject: "user-2", JTI: "jti-stranger-1"},
		"wrong row 403":        boundSess("some-other-id"),
	} {
		if _, err := f.svc.GetTenant(ctx, sess, "acme"); err == nil {
			t.Fatalf("%s: GetTenant allowed", name)
		} else if code, _ := codeOf(err); name == "nil session 401" && code != CodeUnauthorized {
			t.Fatalf("%s: got %v", name, code)
		} else if name != "nil session 401" && code != CodeForbidden {
			t.Fatalf("%s: got %v", name, code)
		}
		if _, err := f.svc.GetStatus(ctx, sess, "acme"); err == nil {
			t.Fatalf("%s: GetStatus allowed", name)
		}
		if _, err := f.svc.ListInvitations(ctx, sess, "acme"); err == nil {
			t.Fatalf("%s: ListInvitations allowed", name)
		}
	}

	if _, err := f.svc.GetTenant(ctx, boundSess(id), "missing"); err == nil {
		t.Fatal("unknown slug should 404")
	} else if code, status := codeOf(err); code != CodeTenantNotFound || status != 404 {
		t.Fatalf("got %v/%d, want tenant_not_found/404", code, status)
	}
}

func TestSlugLock(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)

	// Rename during wizard: allowed (re-reservation).
	newSlug := "acme-two"
	d, err := f.svc.PatchTenant(ctx, sess, "acme", PatchTenantInput{Slug: &newSlug})
	if err != nil {
		t.Fatalf("wizard rename = %v", err)
	}
	if d.Slug != "acme-two" {
		t.Fatalf("renamed detail = %+v", d)
	}
	if _, err := f.svc.GetTenant(ctx, sess, "acme"); codeOfErr(t, err) != CodeTenantNotFound {
		t.Fatalf("old slug should no longer resolve, got %v", err)
	}

	// Complete, then rename attempt → 409 slug_locked.
	if _, _, err := f.svc.CompleteTenant(ctx, sess, "acme-two", ""); err != nil {
		t.Fatalf("complete = %v", err)
	}
	locked := "acme-three"
	_, err = f.svc.PatchTenant(ctx, sess, "acme-two", PatchTenantInput{Slug: &locked})
	if code, status := codeOf(err); code != CodeSlugLocked || status != 409 {
		t.Fatalf("got %v/%d, want slug_locked/409", code, status)
	}

	// Plan persists selection only.
	plan := "Pro"
	d, err = f.svc.PatchTenant(ctx, sess, "acme-two", PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
	if err != nil {
		t.Fatalf("plan patch = %v", err)
	}
	if d.Plan != "Pro" {
		t.Fatalf("plan = %q, want Pro", d.Plan)
	}
	bad := ""
	if _, err := f.svc.PatchTenant(ctx, sess, "acme-two", PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &bad}}); err == nil {
		t.Fatal("empty plan should 422")
	} else if code, _ := codeOf(err); code != CodeValidationFailed {
		t.Fatalf("got %v, want validation_failed", code)
	}
}

func codeOfErr(t *testing.T, err error) string {
	t.Helper()
	code, _ := codeOf(err)
	return code
}

func TestCompleteRetryMachine(t *testing.T) {
	ctx := context.Background()

	t.Run("FA first-admin completes to active and starts no provisioning", func(t *testing.T) {
		f := newFixture()
		id := createWizard(t, f, "acme")
		sess := faSessForTenant(t, f, id)
		out, status, err := f.svc.CompleteTenant(ctx, sess, "acme", "")
		if err != nil || status != 202 || out.Status != StatusActive {
			t.Fatalf("complete = %+v/%d/%v", out, status, err)
		}
		// TKT-383/384: the FA leg's provisioning already happened on the
		// SaaS lane — this leg must never call the provision starter seam.
		noop := f.svc.Provisioner.(*NoopProvisionStarter)
		if len(noop.Started) != 0 {
			t.Fatalf("seam calls = %+v, want none on the complete leg", noop.Started)
		}
		row, err := f.tn.FindByID(ctx, id)
		if err != nil || row.Status != StatusActive {
			t.Fatalf("row after complete = %+v/%v, want active", row, err)
		}
		// Repeat at active → 200 no-op, still active, still no provisioning.
		out2, s2, err := f.svc.CompleteTenant(ctx, sess, "acme", "")
		if err != nil || s2 != 200 || out2.Status != StatusActive {
			t.Fatalf("re-complete = %+v/%d/%v", out2, s2, err)
		}
		if len(noop.Started) != 0 {
			t.Fatalf("re-complete started provisioning: %+v", noop.Started)
		}
	})

	t.Run("complete idempotency replay → 200 original", func(t *testing.T) {
		f := newFixture()
		id := createWizard(t, f, "acme")
		sess := boundSess(id)
		first, s1, _ := f.svc.CompleteTenant(ctx, sess, "acme", "ck")
		second, s2, err := f.svc.CompleteTenant(ctx, sess, "acme", "ck")
		if err != nil || s2 != 200 || second != first || s1 != 202 {
			t.Fatalf("replay = %+v/%d/%v (first %d)", second, s2, err, s1)
		}
	})

	t.Run("active complete is a 200 no-op; retry from active is 409", func(t *testing.T) {
		f := newFixture()
		id := createWizard(t, f, "acme")
		sess := boundSess(id)
		row, _ := f.tn.FindByID(ctx, id)
		row.Status = StatusActive
		_ = f.tn.Update(ctx, row)
		out, status, err := f.svc.CompleteTenant(ctx, sess, "acme", "")
		if err != nil || status != 200 || out.Status != StatusActive {
			t.Fatalf("active complete = %+v/%d/%v", out, status, err)
		}
		if _, _, err := f.svc.RetryTenant(ctx, sess, "acme", ""); err == nil {
			t.Fatal("retry from active should 409")
		} else if code, _ := codeOf(err); code != CodeInvalidTransition {
			t.Fatalf("got %v", code)
		}
	})

	t.Run("failed → use_retry; retry → provisioning", func(t *testing.T) {
		f := newFixture()
		id := createWizard(t, f, "acme")
		sess := boundSess(id)
		row, _ := f.tn.FindByID(ctx, id)
		row.Status = StatusProvisioningFailed
		_ = f.tn.Update(ctx, row)
		if _, _, err := f.svc.CompleteTenant(ctx, sess, "acme", ""); err == nil {
			t.Fatal("complete from failed should 409 use_retry")
		} else if code, status := codeOf(err); code != CodeUseRetry || status != 409 {
			t.Fatalf("got %v/%d", code, status)
		}
		out, status, err := f.svc.RetryTenant(ctx, sess, "acme", "")
		if err != nil || status != 202 || out.Status != StatusProvisioning {
			t.Fatalf("retry = %+v/%d/%v", out, status, err)
		}
	})

	t.Run("complete from abandoned/suspended is 409 invalid_transition", func(t *testing.T) {
		for _, st := range []TenantStatus{StatusAbandoned, StatusSuspended, StatusDeleted} {
			f := newFixture()
			id := createWizard(t, f, "acme")
			sess := boundSess(id)
			row, _ := f.tn.FindByID(context.Background(), id)
			row.Status = st
			_ = f.tn.Update(context.Background(), row)
			if _, _, err := f.svc.CompleteTenant(context.Background(), sess, "acme", ""); err == nil {
				t.Fatalf("complete from %q should 409", st)
			} else if code, _ := codeOf(err); code != CodeInvalidTransition {
				t.Fatalf("complete from %q: got %v", st, code)
			}
		}
	})

	t.Run("a failing provisioner cannot block the FA complete leg", func(t *testing.T) {
		f := newFixture()
		id := createWizard(t, f, "acme")
		f.svc.Provisioner = errStarter{}
		out, status, err := f.svc.CompleteTenant(ctx, faSessForTenant(t, f, id), "acme", "")
		if err != nil || status != 202 || out.Status != StatusActive {
			t.Fatalf("got %+v/%d/%v, want active/202", out, status, err)
		}
		row, _ := f.tn.FindByID(ctx, id)
		if row.Status != StatusActive {
			t.Fatalf("status = %q, want active", row.Status)
		}
	})
}

// seedFailedRetry puts a tenant at provisioning_failed and stores a cached
// 202 for a prior retry attempt under key — the exact state the live walk
// left behind (TKT-376 reproduction). It returns the tenant id and a session
// authorized for that row.
func seedFailedRetry(t *testing.T, f *testFixture, key string) (string, *authz.BootstrapSession) {
	t.Helper()
	ctx := context.Background()
	id := createWizard(t, f, "acme")
	row, err := f.tn.FindByID(ctx, id)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	row.Status = StatusProvisioningFailed
	if err := f.tn.Update(ctx, row); err != nil {
		t.Fatalf("Update: %v", err)
	}
	sess := boundSess(id)
	f.svc.storeOutcome(ctx, "retry:"+id, key, 202, RetryTenantResponse{ID: id, Slug: "acme", Status: StatusProvisioning})
	return id, sess
}

// TestRetryReplaysStale202 is the TKT-376 reproduction bar. A cached retry
// 202 must NOT short-circuit a provisioning_failed row once the provisioning
// run it receipted is gone — but MUST still replay while the run is genuinely
// in flight (double-submit exactly-once).
func TestRetryReplaysStale202(t *testing.T) {
	ctx := context.Background()

	t.Run("stale 202 with no provisioning run re-drives", func(t *testing.T) {
		f := newFixture()
		id, sess := seedFailedRetry(t, f, "stale-key")
		// No Exec seam wired (the dev/test default): no run can be active.
		out, code, err := f.svc.RetryTenant(ctx, sess, "acme", "stale-key")
		if err != nil || code != 202 || out.Status != StatusProvisioning {
			t.Fatalf("RetryTenant = %+v/%d/%v, want 202/provisioning (re-drive)", out, code, err)
		}
		noop := f.svc.Provisioner.(*NoopProvisionStarter)
		if len(noop.Started) != 1 || noop.Started[0].ID != id {
			t.Fatalf("StartProvisioning calls = %+v, want exactly one for %s", noop.Started, id)
		}
		row, _ := f.tn.FindByID(ctx, id)
		if row.Status != StatusProvisioning {
			t.Fatalf("row status = %q, want provisioning", row.Status)
		}
	})

	t.Run("stale 202 with a terminal provisioning run re-drives", func(t *testing.T) {
		f := newFixture()
		id, sess := seedFailedRetry(t, f, "stale-key")
		f.svc.Exec = &fakeExecutor{snapshots: map[string]WorkflowSnapshot{
			WorkflowIDForTenant(id): {WorkflowID: WorkflowIDForTenant(id), Terminal: true},
		}}
		if _, code, err := f.svc.RetryTenant(ctx, sess, "acme", "stale-key"); err != nil || code != 202 {
			t.Fatalf("RetryTenant = %d/%v, want 202 (re-drive)", code, err)
		}
		if n := len(f.svc.Provisioner.(*NoopProvisionStarter).Started); n != 1 {
			t.Fatalf("StartProvisioning calls = %d, want 1", n)
		}
	})

	t.Run("cached 202 with an in-flight run still replays (double-submit)", func(t *testing.T) {
		f := newFixture()
		id, sess := seedFailedRetry(t, f, "inflight-key")
		f.svc.Exec = &fakeExecutor{snapshots: map[string]WorkflowSnapshot{
			WorkflowIDForTenant(id): {WorkflowID: WorkflowIDForTenant(id), Terminal: false},
		}}
		out, code, err := f.svc.RetryTenant(ctx, sess, "acme", "inflight-key")
		want := RetryTenantResponse{ID: id, Slug: "acme", Status: StatusProvisioning}
		if err != nil || code != 200 || out != want {
			t.Fatalf("RetryTenant = %+v/%d/%v, want cached %+v/200", out, code, err, want)
		}
		if n := len(f.svc.Provisioner.(*NoopProvisionStarter).Started); n != 0 {
			t.Fatalf("StartProvisioning called %d times on replay, want 0", n)
		}
		row, _ := f.tn.FindByID(ctx, id)
		if row.Status != StatusProvisioningFailed {
			t.Fatalf("row status = %q, want unchanged provisioning_failed", row.Status)
		}
	})
}

type errStarter struct{}

func (errStarter) StartProvisioning(_ context.Context, _ TenantRef) error {
	return errTestSeam
}

type seamErr string

func (e seamErr) Error() string { return string(e) }

const errTestSeam = seamErr("temporal unavailable")

func TestInvitations(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)

	t.Run("role allowlist enforced", func(t *testing.T) {
		for _, role := range []string{"c.provider", "b2.org_admin", "b2.org_member"} {
			if _, _, err := f.svc.CreateInvitation(ctx, sess, "acme", CreateInvitationRequest{Email: "x@y.test", Role: role}, "k-"+role); err != nil {
				t.Fatalf("role %q rejected: %v", role, err)
			}
		}
		for _, role := range []string{"b1.platform_admin", "b2.org_viewer", "c.consumer", "superuser", ""} {
			if _, _, err := f.svc.CreateInvitation(ctx, sess, "acme", CreateInvitationRequest{Email: "x@y.test", Role: role}, "k-bad-"+role); err == nil {
				t.Fatalf("role %q should 400 invalid_role", role)
			} else if code, status := codeOf(err); code != CodeInvalidRole || status != 400 {
				t.Fatalf("role %q: got %v/%d", role, code, status)
			}
		}
		if _, _, err := f.svc.CreateInvitation(ctx, sess, "acme", CreateInvitationRequest{Email: "bad", Role: "c.provider"}, "k-bad-email"); err == nil {
			t.Fatal("bad email should 422")
		} else if code, _ := codeOf(err); code != CodeValidationFailed {
			t.Fatalf("got %v", code)
		}
	})

	t.Run("token never appears in responses", func(t *testing.T) {
		out, status, err := f.svc.CreateInvitation(ctx, sess, "acme", CreateInvitationRequest{Email: "tok@check.test", Role: "c.provider"}, "k-token")
		if err != nil || status != 201 {
			t.Fatalf("create = %v/%d", err, status)
		}
		raw, _ := json.Marshal(out)
		if strings.Contains(strings.ToLower(string(raw)), "token") {
			t.Fatalf("create response leaks token: %s", raw)
		}
		list, err := f.svc.ListInvitations(ctx, sess, "acme")
		if err != nil {
			t.Fatal(err)
		}
		raw, _ = json.Marshal(list)
		if strings.Contains(strings.ToLower(string(raw)), "token") {
			t.Fatalf("list response leaks token: %s", raw)
		}
		// …but the stored row carries a real token for the email/SMS link.
		rows, _ := f.svc.Invitations.ListByTenant(ctx, id)
		found := false
		for _, r := range rows {
			if r.Email == "tok@check.test" {
				found = true
				if r.Token == "" || r.Token != "test-token-abc123" {
					t.Fatalf("stored token = %q", r.Token)
				}
			}
		}
		if !found {
			t.Fatal("invite row missing")
		}
		// Expiry honors the 7-day default.
		if out.Invitation.ExpiresAt.Sub(out.Invitation.CreatedAt) != DefaultInviteTTL {
			t.Fatalf("invite TTL = %v, want %v", out.Invitation.ExpiresAt.Sub(out.Invitation.CreatedAt), DefaultInviteTTL)
		}
	})

	t.Run("invite replay returns original 200", func(t *testing.T) {
		first, s1, err := f.svc.CreateInvitation(ctx, sess, "acme", CreateInvitationRequest{Email: "re@play.test", Role: "c.provider"}, "k-replay")
		if err != nil || s1 != 201 {
			t.Fatalf("first = %v/%d", err, s1)
		}
		second, s2, err := f.svc.CreateInvitation(ctx, sess, "acme", CreateInvitationRequest{Email: "different@play.test", Role: "b2.org_admin"}, "k-replay")
		if err != nil || s2 != 200 || second.Invitation.Email != first.Invitation.Email {
			t.Fatalf("replay = %+v/%d/%v", second, s2, err)
		}
	})
}

func TestReapAbandoned(t *testing.T) {
	ctx := context.Background()
	f := newFixture()

	oldID := createWizard(t, f, "oldslug")
	freshID := createWizard(t, f, "freshslug")
	failedID := createWizard(t, f, "failedslug")

	// Age the old row past TTL; mark one failed (must NOT be reaped).
	old, _ := f.tn.FindByID(ctx, oldID)
	old.CreatedAt = f.now.Add(-25 * time.Hour)
	_ = f.tn.Update(ctx, old)
	failed, _ := f.tn.FindByID(ctx, failedID)
	failed.CreatedAt = f.now.Add(-25 * time.Hour)
	failed.Status = StatusProvisioningFailed
	_ = f.tn.Update(ctx, failed)

	n, err := f.svc.ReapAbandoned(ctx)
	if err != nil || n != 1 {
		t.Fatalf("reap = %d/%v, want 1", n, err)
	}
	row, _ := f.tn.FindByID(ctx, oldID)
	if row.Status != StatusAbandoned {
		t.Fatalf("old status = %q, want abandoned", row.Status)
	}
	fresh, _ := f.tn.FindByID(ctx, freshID)
	if fresh.Status != StatusWizardInProgress {
		t.Fatalf("fresh status = %q, want wizard_in_progress", fresh.Status)
	}
	stillFailed, _ := f.tn.FindByID(ctx, failedID)
	if stillFailed.Status != StatusProvisioningFailed {
		t.Fatalf("failed status = %q, want provisioning_failed", stillFailed.Status)
	}
	// Slug of the abandoned row stays held (audit-preserving, no re-claim).
	resp, err := f.svc.SlugAvailable(ctx, "oldslug")
	if err != nil || resp.Available {
		t.Fatalf("abandoned slug availability = %+v/%v, want taken", resp, err)
	}
}

func TestSlugAvailabilityShape(t *testing.T) {
	ctx := context.Background()
	f := newFixture()

	resp, err := f.svc.SlugAvailable(ctx, "free-slug")
	if err != nil || !resp.Available || resp.ReservedUntil != nil || resp.ReservationTTL != "24h" {
		t.Fatalf("free = %+v/%v", resp, err)
	}
	if _, err := f.svc.SlugAvailable(ctx, "1bad"); err == nil {
		t.Fatal("bad slug should 400")
	} else if code, _ := codeOf(err); code != CodeInvalidSlug {
		t.Fatalf("got %v", code)
	}
	createWizard(t, f, "taken-slug")
	resp, err = f.svc.SlugAvailable(ctx, "taken-slug")
	if err != nil || resp.Available || resp.ReservedUntil == nil {
		t.Fatalf("taken = %+v/%v", resp, err)
	}
	if want := f.now.Add(DefaultReservationTTL); !resp.ReservedUntil.Equal(want) {
		t.Fatalf("reserved_until = %v, want %v", resp.ReservedUntil, want)
	}
}

func TestStatusStepsProjection(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := createWizard(t, f, "acme")
	sess := boundSess(id)

	st, err := f.svc.GetStatus(ctx, sess, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Steps) != 5 {
		t.Fatalf("steps = %d, want 5", len(st.Steps))
	}
	for _, s := range st.Steps {
		if s.Status != "pending" {
			t.Fatalf("wizard step %q = %q, want pending", s.Name, s.Status)
		}
	}
	if _, _, err := f.svc.CompleteTenant(ctx, sess, "acme", ""); err != nil {
		t.Fatal(err)
	}
	st, _ = f.svc.GetStatus(ctx, sess, "acme")
	for _, s := range st.Steps {
		if s.Name == "tenant_row" && s.Status != "done" {
			t.Fatalf("tenant_row = %q, want done", s.Status)
		}
	}
}

// TestPatchTenant_FeeRoundTrip is the AC4 seven-case bar for TKT-316f,
// revised under accepted ADR-012f: fee_value is an int64 INTEGER-MINOR-UNIT
// value for BOTH modes. It runs entirely on the in-memory tenant-store seam
// (no DSN, no venue). Rejections are CodeValidationFailed at core — the
// gRPC edge maps that class to InvalidArgument -> HTTP 400 with a generic
// client denial.
func TestPatchTenant_FeeRoundTrip(t *testing.T) {
	ctx := context.Background()
	sp := func(s string) *string { return &s }
	ip := func(v int64) *int64 { return &v }

	cases := []struct {
		name     string
		in       PatchTenantRequest
		reject   bool
		wantApp  string
		wantKind string
		wantVal  int64
	}{
		{
			name:    "commission_percent_2500",
			in:      PatchTenantRequest{FeeApplication: sp("commission"), FeeKind: sp("percent"), FeeValue: ip(2500)},
			wantApp: string(FeeApplicationCommission), wantKind: string(FeeKindPercent), wantVal: 2500,
		},
		{
			name:    "surcharge_fixed_250",
			in:      PatchTenantRequest{FeeApplication: sp("surcharge"), FeeKind: sp("fixed"), FeeValue: ip(250)},
			wantApp: string(FeeApplicationSurcharge), wantKind: string(FeeKindFixed), wantVal: 250,
		},
		{name: "unknown_application_400", in: PatchTenantRequest{FeeApplication: sp("bogus")}, reject: true},
		{name: "unknown_kind_400", in: PatchTenantRequest{FeeKind: sp("bogus")}, reject: true},
		{name: "negative_value_400", in: PatchTenantRequest{FeeValue: ip(-1)}, reject: true},
		{name: "fixed_over_max_100000000000_400", in: PatchTenantRequest{FeeKind: sp("fixed"), FeeValue: ip(100000000000)}, reject: true},
		{name: "percent_over_max_10001_400", in: PatchTenantRequest{FeeKind: sp("percent"), FeeValue: ip(10001)}, reject: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			id := createWizard(t, f, "fee-tenant")
			sess := boundSess(id)

			_, err := f.svc.PatchTenant(ctx, sess, "fee-tenant", PatchTenantInput{PatchTenantRequest: tc.in})
			if tc.reject {
				if code, _ := codeOf(err); code != CodeValidationFailed {
					t.Fatalf("got %v, want validation_failed (HTTP 400 at edge)", code)
				}
				// Fail-closed: a rejected PATCH must not persist any fee cell.
				d, gerr := f.svc.GetTenant(ctx, sess, "fee-tenant")
				if gerr != nil {
					t.Fatalf("GetTenant after rejection = %v", gerr)
				}
				if d.FeeApplication != defaultFeeApplication || d.FeeKind != defaultFeeKind || d.FeeValue != defaultFeeValue {
					t.Fatalf("rejected patch persisted fees: %+v", d)
				}
				return
			}
			if err != nil {
				t.Fatalf("PatchTenant = %v", err)
			}

			// Round-trip through the in-memory store (no venue): the
			// persisted int64 minor units survive a fresh GET unchanged.
			d, err := f.svc.GetTenant(ctx, sess, "fee-tenant")
			if err != nil {
				t.Fatalf("GetTenant = %v", err)
			}
			if d.FeeApplication != tc.wantApp || d.FeeKind != tc.wantKind || d.FeeValue != tc.wantVal {
				t.Fatalf("fee round-trip = %q/%q/%d, want %q/%q/%d",
					d.FeeApplication, d.FeeKind, d.FeeValue, tc.wantApp, tc.wantKind, tc.wantVal)
			}
		})
	}
}

// TestPatchTenant_FeeBoundsAndPresence covers the ADR-012f F1/F2 enforcement
// surfaces not shared with the AC4 seven-case bar: the inclusive maxima and
// zero are accepted, 101 hundredths is a legal 1.01% (the old AC literal was
// stale), and an absent fee_value on a partial patch leaves the persisted
// value untouched — distinct from a present zero, which clears it.
func TestPatchTenant_FeeBoundsAndPresence(t *testing.T) {
	ctx := context.Background()
	sp := func(s string) *string { return &s }
	ip := func(v int64) *int64 { return &v }

	accepted := []struct {
		name  string
		kind  string
		value int64
	}{
		{"percent_101_is_1_01pct", string(FeeKindPercent), 101},
		{"percent_max_10000", string(FeeKindPercent), maxFeeValuePercent},
		{"fixed_max_99999999999", string(FeeKindFixed), maxFeeValueFixed},
		{"present_zero", string(FeeKindFixed), 0},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			id := createWizard(t, f, "fee-tenant")
			sess := boundSess(id)
			if _, err := f.svc.PatchTenant(ctx, sess, "fee-tenant", PatchTenantInput{
				PatchTenantRequest: PatchTenantRequest{FeeKind: sp(tc.kind), FeeValue: ip(tc.value)},
			}); err != nil {
				t.Fatalf("PatchTenant = %v", err)
			}
			d, err := f.svc.GetTenant(ctx, sess, "fee-tenant")
			if err != nil {
				t.Fatalf("GetTenant = %v", err)
			}
			if d.FeeValue != tc.value || d.FeeKind != tc.kind {
				t.Fatalf("fee = %d/%q, want %d/%q", d.FeeValue, d.FeeKind, tc.value, tc.kind)
			}
		})
	}

	t.Run("absent_fee_value_leaves_persisted_value_unchanged", func(t *testing.T) {
		f := newFixture()
		id := createWizard(t, f, "fee-tenant")
		sess := boundSess(id)
		if _, err := f.svc.PatchTenant(ctx, sess, "fee-tenant", PatchTenantInput{
			PatchTenantRequest: PatchTenantRequest{FeeKind: sp(string(FeeKindFixed)), FeeValue: ip(250)},
		}); err != nil {
			t.Fatalf("first PatchTenant = %v", err)
		}
		// A partial patch that omits fee_value must not zero the money value.
		if _, err := f.svc.PatchTenant(ctx, sess, "fee-tenant", PatchTenantInput{
			PatchTenantRequest: PatchTenantRequest{Name: sp("Renamed")},
		}); err != nil {
			t.Fatalf("second PatchTenant = %v", err)
		}
		d, err := f.svc.GetTenant(ctx, sess, "fee-tenant")
		if err != nil {
			t.Fatalf("GetTenant = %v", err)
		}
		if d.FeeValue != 250 {
			t.Fatalf("absent fee_value changed persisted value to %d, want 250", d.FeeValue)
		}
	})
}
