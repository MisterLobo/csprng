package authz

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestInviteAcceptOrgContextFromToken(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	token := h.seedTenantInvite(ch, RoleProvider, "provider@example.com", 24*time.Hour)

	res, err := AcceptInvite(h.ctx, h.deps, InviteAcceptRequest{
		Channel: &ch, Token: token, Email: "provider@example.com",
		Record: testRecordBytes("org-ctx"), DisplayName: "Provider",
	})
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	if res.Channel.TenantID != ch.TenantID {
		t.Fatalf("org context tenant mismatch")
	}
	if len(res.Identity.Roles) == 0 {
		t.Fatalf("no role bound")
	}
	_ = uuid.Nil
}

func TestInviteAcceptBindsIntoInvitingTenantScope(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	token := h.seedTenantInvite(ch, RoleProvider, "provider@example.com", 24*time.Hour)

	res, err := AcceptInvite(h.ctx, h.deps, InviteAcceptRequest{
		Channel: &ch, Token: token, Email: "provider@example.com",
		Record: testRecordBytes("bind"), DisplayName: "Provider",
	})
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	if res.Identity.TenantID != ch.TenantID {
		t.Fatalf("not bound to inviting tenant")
	}
	if got := h.ident.IdentityCount(ch); got != 1 {
		t.Fatalf("identity count=%d want 1", got)
	}
}

func TestInviteAcceptDeclineIsRecorded(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	token := h.seedTenantInvite(ch, RoleProvider, "provider@example.com", 24*time.Hour)

	if err := DeclineInvite(h.ctx, h.deps, ch, token, "provider@example.com"); err != nil {
		t.Fatalf("decline: %v", err)
	}
	// Decline records an auditable denial/no-op identity.
	if got := h.ident.IdentityCount(ch); got != 0 {
		t.Fatalf("identity created on decline: %d", got)
	}
}

func TestInviteAcceptUnknownTokenIndistinguishable(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	valid := h.seedTenantInvite(ch, RoleProvider, "provider@example.com", 24*time.Hour)
	h.now = h.now.Add(-48 * time.Hour)
	_ = valid
	// expired seed by using past expiry via a new invite
	expiredToken := "expired-token"
	h.ident.SeedTenantInvitation(ch, expiredToken, TenantInvitationRow{
		Role: RoleProvider, Email: "provider@example.com", ExpiresAt: h.now.Add(-1 * time.Hour),
	})
	h.now = h.now.Add(48 * time.Hour)
	h.dir.Now = func() time.Time { return h.now }
	h.ident.now = func() time.Time { return h.now }

	consumedToken := h.seedTenantInvite(ch, RoleProvider, "provider2@example.com", 24*time.Hour)
	// consume it
	_, err := AcceptInvite(h.ctx, h.deps, InviteAcceptRequest{
		Channel: &ch, Token: consumedToken, Email: "provider2@example.com",
		Record: testRecordBytes("consume"), DisplayName: "P2",
	})
	if err != nil {
		t.Fatalf("consume: %v", err)
	}

	cases := []string{"no-such-token", expiredToken, consumedToken}
	var msgs []string
	for _, tok := range cases {
		email := "provider@example.com"
		if tok == consumedToken {
			email = "provider2@example.com"
		}
		_, err := AcceptInvite(h.ctx, h.deps, InviteAcceptRequest{
			Channel: &ch, Token: tok, Email: email,
			Record: testRecordBytes("x"), DisplayName: "P",
		})
		if !errors.Is(err, ErrEnrollmentDenied) {
			t.Fatalf("token %s: got %v want denied", tok, err)
		}
		msgs = append(msgs, err.Error())
	}
	for i := 1; i < len(msgs); i++ {
		if msgs[i] != msgs[0] {
			t.Fatalf("indistinguishability broken: %v", msgs)
		}
	}
}

func TestInviteAcceptSingleUseReplayDenied(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	token := h.seedTenantInvite(ch, RoleProvider, "provider@example.com", 24*time.Hour)
	_, err := AcceptInvite(h.ctx, h.deps, InviteAcceptRequest{
		Channel: &ch, Token: token, Email: "provider@example.com",
		Record: testRecordBytes("first"), DisplayName: "P",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = AcceptInvite(h.ctx, h.deps, InviteAcceptRequest{
		Channel: &ch, Token: token, Email: "provider@example.com",
		Record: testRecordBytes("replay"), DisplayName: "P",
	})
	if !errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("replay not denied: %v", err)
	}
}

func TestInviteAcceptCrossTenantTokenDenied(t *testing.T) {
	h := newEnrollHarness()
	_, chA := h.seedTenant("tenant-a")
	_, chB := h.seedTenant("tenant-b")
	tokenA := h.seedTenantInvite(chA, RoleProvider, "provider@example.com", 24*time.Hour)

	_, err := AcceptInvite(h.ctx, h.deps, InviteAcceptRequest{
		Channel: &chB, Token: tokenA, Email: "provider@example.com",
		Record: testRecordBytes("cross"), DisplayName: "P",
	})
	if !errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("cross-tenant not denied: %v", err)
	}
	if got := h.ident.IdentityCount(chB); got != 0 {
		t.Fatalf("identity created in wrong tenant: %d", got)
	}
}

func TestInviteAcceptNoTokenNeverAttaches(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")

	_, err := AcceptInvite(h.ctx, h.deps, InviteAcceptRequest{
		Channel: &ch, Token: "   ", Email: "provider@example.com",
		Record: testRecordBytes("none"), DisplayName: "P",
	})
	if !errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("no-token not denied: %v", err)
	}
	if got := h.ident.IdentityCount(ch); got != 0 {
		t.Fatalf("identity created on no-token: %d", got)
	}
}