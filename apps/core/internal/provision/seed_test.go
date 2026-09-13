package provision

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// stubSeeder is the Seeder test fake: the grant outcome is scripted and
// every NotifyOrgAdminSeeded call is recorded, proving the TKT-080
// ordering rule (revoke only after a successful grant) without authz.
type stubSeeder struct {
	grantErr error
	notified []SeedRequest
}

func (f *stubSeeder) SeedOrgAdmin(_ context.Context, _ SeedRequest) error {
	return f.grantErr
}

func (f *stubSeeder) NotifyOrgAdminSeeded(_ context.Context, req SeedRequest) {
	f.notified = append(f.notified, req)
}

const (
	testSeedTenant = "11111111-1111-1111-1111-111111111111"
	testSeedUser   = "22222222-2222-2222-2222-222222222222"
)

func TestValidateSeedRequest(t *testing.T) {
	if err := ValidateSeedRequest(SeedRequest{TenantID: testSeedTenant, UserID: testSeedUser}); err != nil {
		t.Errorf("valid request rejected: %v", err)
	}
	for _, tt := range []struct {
		name string
		req  SeedRequest
		want string
	}{
		{"empty tenant id", SeedRequest{UserID: testSeedUser}, "invalid tenant id"},
		{"subdomain as tenant id", SeedRequest{TenantID: "acme", UserID: testSeedUser}, "invalid tenant id"},
		{"empty user id", SeedRequest{TenantID: testSeedTenant}, "user id cannot be empty"},
		{"blank user id", SeedRequest{TenantID: testSeedTenant, UserID: "   "}, "user id cannot be empty"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateSeedRequest(tt.req)
			if err == nil {
				t.Fatal("expected validation error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q should contain %q", err, tt.want)
			}
		})
	}
}

func TestCompleteSeedRevokesOnlyAfterSuccessfulGrant(t *testing.T) {
	seeder := &stubSeeder{}
	req := SeedRequest{TenantID: testSeedTenant, UserID: testSeedUser}
	if err := CompleteSeed(context.Background(), seeder, req); err != nil {
		t.Fatalf("CompleteSeed: %v", err)
	}
	if len(seeder.notified) != 1 || seeder.notified[0] != req {
		t.Fatalf("notified = %v, want exactly [%+v]", seeder.notified, req)
	}
}

func TestCompleteSeedGrantErrorSkipsRevocation(t *testing.T) {
	seeder := &stubSeeder{grantErr: errors.New("membership write failed")}
	req := SeedRequest{TenantID: testSeedTenant, UserID: testSeedUser}
	err := CompleteSeed(context.Background(), seeder, req)
	if err == nil {
		t.Fatal("expected grant error")
	}
	if !strings.Contains(err.Error(), "seed org admin") {
		t.Errorf("error should carry the step prefix, got: %v", err)
	}
	var deferred *SeedDeferredError
	if errors.As(err, &deferred) {
		t.Errorf("a real grant failure must NOT map to SeedDeferredError, got: %v", err)
	}
	if len(seeder.notified) != 0 {
		t.Fatalf("revocation must not fire on grant failure, notified = %v", seeder.notified)
	}
}

func TestCompleteSeedDeferredGrantSkipsRevocation(t *testing.T) {
	// The live DefaultProvisioner.SeedOrgAdmin is deferred: CompleteSeed
	// must surface that as a recorded skip, never as a failure, and
	// never revoke (there is no membership to end the window with).
	p := NewDefaultProvisioner("db", "openbao", "valkey", "temporal")
	p.BootstrapRevoker = &recordingRevoker{}
	req := SeedRequest{TenantID: testSeedTenant, UserID: testSeedUser}
	err := CompleteSeed(context.Background(), p, req)
	var deferred *SeedDeferredError
	if !errors.As(err, &deferred) {
		t.Fatalf("deferred grant should map to *SeedDeferredError, got: %v", err)
	}
	if got := p.BootstrapRevoker.(*recordingRevoker); len(got.revoked) != 0 {
		t.Fatalf("revocation must not fire on deferred grant, revoked = %v", got.revoked)
	}
}

func TestCompleteSeedUnaddressableRequestDefersWithoutGrant(t *testing.T) {
	seeder := &stubSeeder{grantErr: errors.New("must not be called")}
	// Empty user id: no creator to grant to. The seed is skipped as
	// deferred (recorded on the workflow step) rather than failing
	// provisioning over an orphaning-causing error.
	err := CompleteSeed(context.Background(), seeder, SeedRequest{TenantID: testSeedTenant})
	var deferred *SeedDeferredError
	if !errors.As(err, &deferred) {
		t.Fatalf("unaddressable request should defer, got: %v", err)
	}
	if len(seeder.notified) != 0 {
		t.Fatalf("revocation must not fire without a grant, notified = %v", seeder.notified)
	}
}

func TestCompleteSeedBadTenantIDDefers(t *testing.T) {
	seeder := &stubSeeder{}
	// A subdomain where the UUID belongs is a wiring bug upstream; the
	// seed defers (visible in the step record) instead of failing
	// healthy infrastructure.
	err := CompleteSeed(context.Background(), seeder, SeedRequest{TenantID: "acme", UserID: testSeedUser})
	var deferred *SeedDeferredError
	if !errors.As(err, &deferred) {
		t.Fatalf("non-UUID tenant id should defer, got: %v", err)
	}
	if len(seeder.notified) != 0 {
		t.Fatalf("revocation must not fire without a grant, notified = %v", seeder.notified)
	}
}
