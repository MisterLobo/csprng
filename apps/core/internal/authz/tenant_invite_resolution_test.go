package authz

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// TKT-368b: the widened machine's `pending_accept → waiting_for_payment`
// invite-accept edge could not fire because the enrollment channel
// resolver's status gate still admitted only 'active'. The fix
// parameterizes the ONE existing resolver; these pins prove the widened
// call succeeds end to end while the default call keeps its no-oracle
// denial and the F3 cross-check stays intact.

func TestAcceptInviteResolvesPendingAcceptTenant(t *testing.T) {
	ctx := context.Background()
	h := newEnrollHarness()

	tid := uuid.New()
	h.tenants.SeedPendingAcceptTenant("newco", tid)
	wantCh := TenantChannel{Slug: "newco", TenantID: tid, Schema: ChannelSchemaName("newco")}

	token := "pending-" + uuid.NewString()
	if _, err := h.ident.CreatePendingAdminInvite(ctx, PendingAdminInvite{
		TenantSlug: "newco", Email: "founder@example.com", Role: RoleOrgAdmin,
		Token: token, ExpiresAt: h.now.Add(time.Hour),
	}); err != nil {
		t.Fatalf("CreatePendingAdminInvite: %v", err)
	}

	res, err := AcceptInvite(ctx, h.deps, InviteAcceptRequest{
		Token: token, Email: "founder@example.com", Record: testRecordBytes("founder"),
	})
	if err != nil {
		t.Fatalf("AcceptInvite on a pending_accept tenant: %v", err)
	}
	if res.Audience != InviteAudienceB1FirstAdmin {
		t.Errorf("Audience=%q, want b1_first_admin", res.Audience)
	}
	if res.Channel != wantCh {
		t.Errorf("channel = %+v, want %+v", res.Channel, wantCh)
	}
	if got := h.ident.PendingCount(); got != 0 {
		t.Errorf("pending rows after accept = %d, want 0", got)
	}
	h.requireTenantTriple(t, &EnrollmentOutcome{
		UserID: res.AnchorID, TenantUserID: res.Identity.UserID, LoginID: res.Identity.LoginID,
		Email: "founder@example.com", Channel: wantCh, TenantID: tid, Role: RoleOrgAdmin,
	}, wantCh)
}

func TestResolveTenantChannelDefaultStillDeniesPendingAccept(t *testing.T) {
	ctx := context.Background()
	d := NewInMemoryTenantDirectory()
	d.SeedPendingAcceptTenant("pending-co", uuid.New())

	// The default (active-only) call is byte-identical in behavior for
	// every login/enroll/admin caller: a pending_accept row is denied
	// indistinguishably from an unknown slug.
	_, errPending := ResolveTenantChannel(ctx, d, "pending-co")
	_, errUnknown := ResolveTenantChannel(ctx, d, "never-provisioned")
	if !errors.Is(errPending, ErrEnrollmentDenied) || !errors.Is(errUnknown, ErrEnrollmentDenied) {
		t.Fatalf("default gate must deny pending and unknown: pending=%v unknown=%v", errPending, errUnknown)
	}
	if errPending.Error() != errUnknown.Error() {
		t.Errorf("no-oracle breach: %q vs %q", errPending, errUnknown)
	}
	// The B1 branch's explicit widen admits the same row through the
	// SAME resolver.
	ch, err := ResolveTenantChannel(ctx, d, "pending-co", enrollmentActiveTenantStatus, inviteAcceptTenantStatus)
	if err != nil {
		t.Fatalf("widened resolve: %v", err)
	}
	if ch.Slug != "pending-co" {
		t.Errorf("channel slug = %q", ch.Slug)
	}
}

func TestTenantStatusGateParityAndF3(t *testing.T) {
	ctx := context.Background()
	// F3 is unchanged: the widened call still cross-checks the row's
	// schema against the naming rule and denies on divergence.
	bad := NewInMemoryTenantDirectory()
	bad.SeedTenantRow("mislabeled", uuid.New(), true, "tenant_somewhere_else")
	if _, err := ResolveTenantChannel(ctx, bad, "mislabeled", enrollmentActiveTenantStatus, inviteAcceptTenantStatus); !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Errorf("F3 mismatch under widened gate: want Unavailable, got %v", err)
	}
	// A nil id / unknown slug still denies identically under the wide gate.
	wide := NewInMemoryTenantDirectory()
	_, errWide := ResolveTenantChannel(ctx, wide, "nope", enrollmentActiveTenantStatus, inviteAcceptTenantStatus)
	_, errDefault := ResolveTenantChannel(ctx, wide, "nope")
	if !errors.Is(errWide, ErrEnrollmentDenied) || errWide.Error() != errDefault.Error() {
		t.Errorf("wide-gate unknown denial differs: wide=%v default=%v", errWide, errDefault)
	}

	// Production/in-memory mirrors agree: ONE parameterized predicate,
	// no status literal in the SQL text, and bun.List expands the slice
	// into the IN list (a bare []string becomes a quoted JSON literal;
	// bun.In is deprecated in Bun v1.2.18 — SA1019).
	db := newFakeBunDB(t)
	render := func(raw string, args ...any) string {
		buf, err := db.NewRaw(raw, args...).AppendQuery(db.QueryGen(), nil)
		if err != nil {
			t.Fatalf("AppendQuery: %v", err)
		}
		return strings.ToLower(string(buf))
	}
	sql := render(selectActiveTenantBySlugSQL, "acme", bun.List(resolveTenantStatuses(nil)))
	// EXACT predicate shape, not just token presence: the earlier
	// ANY(?) + bun.List shape rendered `any('active')` — which contains
	// the 'active' literal but is invalid Postgres (SQLSTATE 22P02).
	// This assertion would have caught that before it reached production.
	if want := "where slug = 'acme' and status in ('active')"; !strings.Contains(sql, want) {
		t.Errorf("single-element binding rendered invalid SQL — want %q, got:\n%s", want, sql)
	}
	if strings.Contains(sql, "select *") {
		t.Errorf("resolution SQL must not use SELECT *:\n%s", sql)
	}
	wideSQL := render(selectActiveTenantBySlugSQL, "acme", bun.List([]string{enrollmentActiveTenantStatus, inviteAcceptTenantStatus}))
	if want := "where slug = 'acme' and status in ('active', 'pending_accept')"; !strings.Contains(wideSQL, want) {
		t.Errorf("two-element binding rendered invalid SQL — want %q, got:\n%s", want, wideSQL)
	}
	// The Bun resolver's default and widened miss paths both deny
	// generically on the fake driver (no rows).
	dir := NewBunTenantDirectory(db)
	if _, err := dir.ResolveTenant(ctx, "no-such-app"); !errors.Is(err, ErrEnrollmentDenied) {
		t.Errorf("default Bun miss: %v", err)
	}
	if _, err := dir.ResolveTenant(ctx, "no-such-app", enrollmentActiveTenantStatus, inviteAcceptTenantStatus); !errors.Is(err, ErrEnrollmentDenied) {
		t.Errorf("widened Bun miss: %v", err)
	}
}

// TestTenantStatusBindingLive executes BOTH bindings against real
// Postgres, so a rendering that looks plausible in a unit assertion but
// is rejected by the server (the SQLSTATE 22P02 `any('active')` class)
// cannot pass. The single-element case is the exact query the tenant
// interceptor runs on every request; the two-element case is the
// invite-accept widening.
func TestTenantStatusBindingLive(t *testing.T) {
	ctx := context.Background()
	s := openScratchTenantDB(t)
	tenant := newScratchTenant(t, s, "tkt368b-"+randomHex(t, 4))
	dir := NewBunTenantDirectory(s.Platform)
	slug := tenant.Channel.Slug

	// Single element: the interceptor's default active-only resolve.
	row, err := dir.ResolveTenant(ctx, slug)
	if err != nil {
		t.Fatalf("default (active-only) resolve on a live row: %v", err)
	}
	if row.Slug != slug || row.ID != tenant.Channel.TenantID {
		t.Fatalf("resolved row = %+v, want the seeded tenant", row)
	}

	// Put the row in the invite-issued state.
	if _, err := s.Platform.NewUpdate().
		Model((*models.Tenant)(nil)).
		Set("status = ?", inviteAcceptTenantStatus).
		Where("id = ?", tenant.Channel.TenantID).
		Exec(ctx); err != nil {
		t.Fatalf("set status=pending_accept: %v", err)
	}

	// Default still denies (no global widening); the two-element
	// binding succeeds on the SAME live statement.
	if _, err := dir.ResolveTenant(ctx, slug); !errors.Is(err, ErrEnrollmentDenied) {
		t.Errorf("default gate on pending_accept: want Denied, got %v", err)
	}
	row, err = dir.ResolveTenant(ctx, slug, enrollmentActiveTenantStatus, inviteAcceptTenantStatus)
	if err != nil {
		t.Fatalf("two-element resolve against live Postgres: %v", err)
	}
	if row.Slug != slug || row.ID != tenant.Channel.TenantID {
		t.Fatalf("widened row = %+v, want the seeded tenant", row)
	}
}
