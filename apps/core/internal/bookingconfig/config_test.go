package bookingconfig

import (
	"testing"

	"github.com/csprng/core/internal/authz"
)

// NT setup convention (TKT-145 §4): two tenants (kid_A, kid_B), org org_A
// with admin A_admin, providers P1/P2 (both org_A), consumer C1,
// platform:admin PLAT. Each case states action → expected status +
// denial-audit expectation.

const (
	ntKidA = "kid-a"
	ntKidB = "kid-b"
	ntOrgA = "org_a"
	ntOrgB = "org_b"
)

var (
	ntAdminA = Caller{Authenticated: true, Role: RoleOrgAdmin, UserID: "u_admin_a", OrgID: ntOrgA, Kid: ntKidA}
	ntAdminB = Caller{Authenticated: true, Role: RoleOrgAdmin, UserID: "u_admin_b", OrgID: ntOrgB, Kid: ntKidA}
	ntP1     = Caller{Authenticated: true, Role: RoleProvider, UserID: "u_p1", ProviderID: "P1", OrgID: ntOrgA, Kid: ntKidA}
	ntP2     = Caller{Authenticated: true, Role: RoleProvider, UserID: "u_p2", ProviderID: "P2", OrgID: ntOrgA, Kid: ntKidA}
	ntC1     = Caller{Authenticated: true, Role: RoleConsumer, UserID: "u_c1", Kid: ntKidA}
	ntPlat   = Caller{Authenticated: true, Role: RolePlatformAdmin, UserID: "u_plat", Kid: ntKidA}
	ntAnon   = Caller{Authenticated: false}
)

var (
	ntPolicyA   = Target{Kid: ntKidA, OrgID: ntOrgA, ResourceID: "org_booking_policies/org_a"}
	ntPolicyB   = Target{Kid: ntKidB, OrgID: ntOrgA, ResourceID: "org_booking_policies/org_a"}
	ntPolicyOrg = Target{Kid: ntKidA, OrgID: ntOrgA, ResourceID: "org_booking_policies/org_a"}
	ntBlockP1   = Target{Kid: ntKidA, OrgID: ntOrgA, ProviderID: "P1", ResourceID: "availability_blocks/blk_014"}
	ntOverP1    = Target{Kid: ntKidA, OrgID: ntOrgA, ProviderID: "P1", ResourceID: "availability_overrides/ovr_001"}
	ntSetP1     = Target{Kid: ntKidA, OrgID: ntOrgA, ProviderID: "P1", ResourceID: "provider_settings/P1"}
	ntKVA       = Target{Kid: ntKidA, OrgID: ntOrgA, ResourceID: "org_settings/org_a"}
	ntSlotsP1   = Target{Kid: ntKidA, OrgID: ntOrgA, ProviderID: "P1", ResourceID: "provider_settings/P1", S3Key: "service_slot_durations"}
	ntOrgKeyP1  = Target{Kid: ntKidA, OrgID: ntOrgA, ProviderID: "P1", ResourceID: "org_booking_policies/org_a", S3Key: "no_show_grace_minutes"}
)

// expectDeny asserts a deny Decision: exact status, non-empty reason
// code, denial-audit emission iff wantAudit (401 → never; 403/422 → always).
func expectDeny(t *testing.T, name string, d Decision, sink *RecordingSink, wantStatus int, wantAudit bool) {
	t.Helper()
	if d.Allow {
		t.Fatalf("%s: got ALLOW, want deny (%s)", name, describe(d))
	}
	if d.Status != wantStatus {
		t.Fatalf("%s: status=%d, want %d (%s)", name, d.Status, wantStatus, describe(d))
	}
	if d.Reason == "" {
		t.Fatalf("%s: empty reason code (%s)", name, describe(d))
	}
	before := sink.Count()
	EmitDenial(sink, d)
	if wantAudit {
		if d.Denial == nil {
			t.Fatalf("%s: nil Denial on %d — denial audit would be dropped", name, wantStatus)
		}
		if sink.Count() != before+1 {
			t.Fatalf("%s: denial audit not emitted", name)
		}
		ev := sink.Events[len(sink.Events)-1]
		if ev.Status != wantStatus || ev.ActorID == "" || ev.ResourceType == "" {
			t.Fatalf("%s: malformed denial event %+v", name, ev)
		}
	} else {
		if d.Denial != nil {
			t.Fatalf("%s: unexpected Denial on %d (must not audit)", name, wantStatus)
		}
		if sink.Count() != before {
			t.Fatalf("%s: EmitDenial wrote an audit for a non-audited decision", name)
		}
	}
}

func expectAllow(t *testing.T, name string, d Decision, sink *RecordingSink) {
	t.Helper()
	if !d.Allow || d.Status != 200 || d.Reason != "ok" {
		t.Fatalf("%s: got %s, want allow/200/ok", name, describe(d))
	}
	before := sink.Count()
	EmitDenial(sink, d)
	if sink.Count() != before {
		t.Fatalf("%s: allow decision emitted a denial audit", name)
	}
	if d.Denial != nil {
		t.Fatalf("%s: allow decision carries a Denial", name)
	}
}

// --- NT-R: role × ownership (writer-matrix proof) ---

func TestNTR1ProviderOtherBlockWrite(t *testing.T) {
	sink := &RecordingSink{}
	d := AuthorizeWrite(ntP2, ntBlockP1, SurfaceBlocks)
	expectDeny(t, "NT-R1 P2 PUT P1 block", d, sink, 403, true)
}

func TestNTR2ConsumerOverrideCreate(t *testing.T) {
	sink := &RecordingSink{}
	d := AuthorizeWrite(ntC1, ntOverP1, SurfaceOverrides)
	expectDeny(t, "NT-R2 C1 POST override", d, sink, 403, true)
}

func TestNTR3ProviderPolicyWrite(t *testing.T) {
	sink := &RecordingSink{}
	d := AuthorizeWrite(ntP1, ntPolicyA, SurfaceRefundFlags)
	expectDeny(t, "NT-R3 P1 PUT org policy", d, sink, 403, true)
}

func TestNTR4PlatformTenantWrite(t *testing.T) {
	// Proves no break-glass write path: platform:admin is DENY on every
	// tenant-row surface S1–S7.
	sink := &RecordingSink{}
	for s := SurfaceTimeouts; s <= SurfaceOrgKV; s++ {
		d := AuthorizeWrite(ntPlat, ntSetP1, s)
		expectDeny(t, "NT-R4 PLAT tenant write", d, sink, 403, true)
	}
	if sink.Count() != 7 {
		t.Fatalf("NT-R4: got %d denial audits, want 7 (one per surface)", sink.Count())
	}
}

func TestNTR5CrossTenantWrite(t *testing.T) {
	sink := &RecordingSink{}
	d := AuthorizeWrite(ntAdminA, ntPolicyB, SurfaceRefundFlags)
	expectDeny(t, "NT-R5 adminA(kid_A) PUT kid_B policy", d, sink, 403, true)
}

func TestNTR6OrgBAdminWrite(t *testing.T) {
	// Same kid, different org → join-scoping proof (org mismatch, not
	// tenant mismatch).
	sink := &RecordingSink{}
	d := AuthorizeWrite(ntAdminB, ntPolicyOrg, SurfaceRefundFlags)
	expectDeny(t, "NT-R6 adminB PUT org_A policy", d, sink, 403, true)
	if d.Reason != "org-mismatch" {
		t.Fatalf("NT-R6: reason=%q, want %q (join-scoping proof)", d.Reason, "org-mismatch")
	}
}

func TestNTR7Unauthenticated(t *testing.T) {
	sink := &RecordingSink{}
	d := AuthorizeWrite(ntAnon, ntBlockP1, SurfaceBlocks)
	expectDeny(t, "NT-R7 anon POST block", d, sink, 401, false)
}

func TestNTR8ConsumerSettingsWrite(t *testing.T) {
	sink := &RecordingSink{}
	d := AuthorizeWrite(ntC1, ntSetP1, SurfaceProviderSettings)
	expectDeny(t, "NT-R8 C1 PUT provider_settings", d, sink, 403, true)
}

// --- Positive matrix cases (each ALLOW cell, S1–S7) ---

func TestWriterMatrixAllowCells(t *testing.T) {
	sink := &RecordingSink{}
	cases := []struct {
		name string
		c    Caller
		t    Target
		s    Surface
	}{
		{"S1 org-admin timeouts", ntAdminA, ntSetP1, SurfaceTimeouts},
		{"S1 provider-own timeouts", ntP1, ntSetP1, SurfaceTimeouts},
		{"S2 org-admin refund flags", ntAdminA, ntPolicyA, SurfaceRefundFlags},
		{"S3 org-admin org key", ntAdminA, ntOrgKeyP1, SurfacePolicyKeys},
		{"S3 provider-own slots", ntP1, ntSlotsP1, SurfacePolicyKeys},
		{"S4 org-admin block", ntAdminA, ntBlockP1, SurfaceBlocks},
		{"S4 provider-own block", ntP1, ntBlockP1, SurfaceBlocks},
		{"S5 org-admin override", ntAdminA, ntOverP1, SurfaceOverrides},
		{"S5 provider-own override", ntP1, ntOverP1, SurfaceOverrides},
		{"S6 org-admin settings", ntAdminA, ntSetP1, SurfaceProviderSettings},
		{"S6 provider-own settings", ntP1, ntSetP1, SurfaceProviderSettings},
		{"S7 org-admin KV", ntAdminA, ntKVA, SurfaceOrgKV},
	}
	for _, tc := range cases {
		d := AuthorizeWrite(tc.c, tc.t, tc.s)
		expectAllow(t, tc.name, d, sink)
	}
}

// --- DENY cells not covered by NT-R (each must 403 + audit) ---

func TestWriterMatrixDenyCells(t *testing.T) {
	sink := &RecordingSink{}
	cases := []struct {
		name string
		c    Caller
		t    Target
		s    Surface
	}{
		{"S1 provider-other", ntP2, ntSetP1, SurfaceTimeouts},
		{"S1 consumer", ntC1, ntSetP1, SurfaceTimeouts},
		{"S2 provider-own denied", ntP1, ntPolicyA, SurfaceRefundFlags},
		{"S2 consumer", ntC1, ntPolicyA, SurfaceRefundFlags},
		{"S3 provider org-level key", ntP1, ntOrgKeyP1, SurfacePolicyKeys},
		{"S3 provider-other slots", ntP2, ntSlotsP1, SurfacePolicyKeys},
		{"S3 consumer", ntC1, ntOrgKeyP1, SurfacePolicyKeys},
		{"S4 provider-other", ntP2, ntBlockP1, SurfaceBlocks},
		{"S4 consumer", ntC1, ntBlockP1, SurfaceBlocks},
		{"S5 provider-other", ntP2, ntOverP1, SurfaceOverrides},
		{"S5 consumer", ntC1, ntOverP1, SurfaceOverrides},
		{"S6 provider-other", ntP2, ntSetP1, SurfaceProviderSettings},
		{"S7 provider", ntP1, ntKVA, SurfaceOrgKV},
		{"S7 consumer", ntC1, ntKVA, SurfaceOrgKV},
		{"S7 orgB admin", ntAdminB, ntKVA, SurfaceOrgKV},
	}
	for _, tc := range cases {
		d := AuthorizeWrite(tc.c, tc.t, tc.s)
		expectDeny(t, tc.name, d, sink, 403, true)
	}
	if sink.Count() != len(cases) {
		t.Fatalf("got %d denial audits, want %d", sink.Count(), len(cases))
	}
}

func TestUnknownSurfaceDeny(t *testing.T) {
	sink := &RecordingSink{}
	d := AuthorizeWrite(ntAdminA, ntPolicyA, Surface(99))
	expectDeny(t, "unknown surface", d, sink, 403, true)
}

func TestUnknownRoleDeny(t *testing.T) {
	sink := &RecordingSink{}
	ghost := ntAdminA
	ghost.Role = Role("ghost")
	d := AuthorizeWrite(ghost, ntPolicyA, SurfaceRefundFlags)
	expectDeny(t, "unknown role", d, sink, 403, true)
}

func TestRoleFromAuthzMapping(t *testing.T) {
	cases := []struct {
		in   authz.Role
		want Role
		ok   bool
	}{
		{authz.RoleB1PlatformAdmin, RolePlatformAdmin, true},
		{authz.RoleOrgAdmin, RoleOrgAdmin, true},
		{authz.RoleProvider, RoleProvider, true},
		{authz.RoleIndependent, RoleProvider, true},
		{authz.RoleConsumer, RoleConsumer, true},
		{authz.RoleOrgMember, "", false},
		{authz.RoleOrgViewer, "", false},
		{authz.Role("ghost"), "", false},
	}
	for _, tc := range cases {
		got, ok := RoleFromAuthz(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("RoleFromAuthz(%q) = (%q,%v), want (%q,%v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
