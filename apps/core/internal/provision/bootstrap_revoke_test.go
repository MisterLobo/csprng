package provision

import (
	"context"
	"testing"
)

// recordingRevoker is the BootstrapRevoker test fake: it records
// every RevokeSubject call so the seed-path wiring is assertable
// without importing authz (the interface is the seam).
type recordingRevoker struct {
	revoked []string
}

func (f *recordingRevoker) RevokeSubject(sub string) {
	f.revoked = append(f.revoked, sub)
}

// TestNotifyOrgAdminSeededRevokesBootstrap proves the TKT-080
// revocation hook: after the SeedOrgAdmin grant lands, the
// creator's bootstrap window ends via the wired revoker.
func TestNotifyOrgAdminSeededRevokesBootstrap(t *testing.T) {
	revoker := &recordingRevoker{}
	p := NewDefaultProvisioner("", "", "", "")
	p.BootstrapRevoker = revoker

	req := SeedRequest{TenantID: "11111111-1111-1111-1111-111111111111", UserID: "22222222-2222-2222-2222-222222222222"}
	p.NotifyOrgAdminSeeded(context.Background(), req)

	if len(revoker.revoked) != 1 || revoker.revoked[0] != req.UserID {
		t.Fatalf("revoked = %v, want [%q]", revoker.revoked, req.UserID)
	}
}

// TestNotifyOrgAdminSeededNilSafe proves the hook is a no-op when
// unwired (nil revoker, nil receiver) or when the request carries
// no user — the seed path never fails because revocation is
// unconfigured.
func TestNotifyOrgAdminSeededNilSafe(t *testing.T) {
	p := NewDefaultProvisioner("", "", "", "")

	// Nil revoker: no panic, no call.
	p.NotifyOrgAdminSeeded(context.Background(), SeedRequest{TenantID: "tid", UserID: "uid"})

	// Empty user id with a wired revoker: no call.
	revoker := &recordingRevoker{}
	p.BootstrapRevoker = revoker
	p.NotifyOrgAdminSeeded(context.Background(), SeedRequest{TenantID: "tid"})
	if len(revoker.revoked) != 0 {
		t.Fatalf("revoked = %v, want no calls for empty user", revoker.revoked)
	}

	// Nil receiver: no panic.
	var nilP *DefaultProvisioner
	nilP.NotifyOrgAdminSeeded(context.Background(), SeedRequest{TenantID: "tid", UserID: "uid"})
}
