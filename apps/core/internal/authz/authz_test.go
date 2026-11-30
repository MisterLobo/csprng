package authz

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------
// Role / permission matrix
// ---------------------------------------------------------------------

// TestAllRolesSeeded verifies the seven §2.1 roles are present and
// unique. The set is the §2.1 source-of-truth for downstream code;
// if a future change adds or removes a role, the slice count moves
// and this test fails loudly so the matrix + Decision log can be
// updated together.
func TestAllRolesSeeded(t *testing.T) {
	rs := AllRoles()
	if got, want := len(rs), 7; got != want {
		t.Fatalf("AllRoles() returned %d roles, want %d (per rbac-rls.md §2.1)", got, want)
	}
	seen := make(map[Role]bool, len(rs))
	for _, r := range rs {
		if seen[r] {
			t.Errorf("duplicate role %q in AllRoles()", r)
		}
		seen[r] = true
	}
	for _, want := range []Role{
		RoleB1PlatformAdmin,
		RoleOrgAdmin,
		RoleOrgMember,
		RoleOrgViewer,
		RoleProvider,
		RoleConsumer,
		RoleIndependent,
	} {
		if !seen[want] {
			t.Errorf("AllRoles() missing §2.1 role %q", want)
		}
	}
}

// TestB1PlatformMarker verifies only RoleB1PlatformAdmin is a B1
// platform role; the B1 marker governs the tenant_id-less rule in
// Claims validation and RequireRole. If a future role is added, the
// matrix author must decide whether it is B1 or B2/C and update this
// test accordingly.
func TestB1PlatformMarker(t *testing.T) {
	if !RoleB1PlatformAdmin.IsB1Platform() {
		t.Errorf("RoleB1PlatformAdmin must be a B1-platform role per §2.1")
	}
	for _, r := range AllRoles() {
		if r == RoleB1PlatformAdmin {
			continue
		}
		if r.IsB1Platform() {
			t.Errorf("role %q must NOT be a B1-platform role per §2.1", r)
		}
	}
}

// TestRoleIsValid covers the boundary cases for the matrix's role
// validator.
func TestRoleIsValid(t *testing.T) {
	for _, r := range AllRoles() {
		if !r.IsValid() {
			t.Errorf("role %q reported invalid against AllRoles()", r)
		}
	}
	if Role("not.a.role").IsValid() {
		t.Errorf("unknown role must report invalid")
	}
	if Role("").IsValid() {
		t.Errorf("empty role must report invalid")
	}
}

// TestParseRole exercises the string→Role parser used by the JWT
// claim validator.
func TestParseRole(t *testing.T) {
	for _, r := range AllRoles() {
		got, err := ParseRole(string(r))
		if err != nil {
			t.Errorf("ParseRole(%q) err=%v", string(r), err)
			continue
		}
		if got != r {
			t.Errorf("ParseRole(%q) = %q, want %q", string(r), got, r)
		}
	}
	if _, err := ParseRole("bogus"); err == nil {
		t.Errorf("ParseRole(\"bogus\") must error")
	}
	if _, err := ParseRole(""); err == nil {
		t.Errorf("ParseRole(\"\") must error")
	}
}

// TestActionIsValid covers the action-side validator.
func TestActionIsValid(t *testing.T) {
	for _, a := range AllActions() {
		if !a.IsValid() {
			t.Errorf("action %q reported invalid against AllActions()", a)
		}
	}
	if Action("tenant.unknown.action").IsValid() {
		t.Errorf("unknown action must report invalid")
	}
}

// TestPermissionMatrixCases walks a representative slice of the
// matrix: B1 always allowed, OrgAdmin allowed for tenant.* but not
// for platform.*, OrgViewer denied writes, Provider can manage own
// profile but not org settings writes, Consumer denied team manage
// and platform.*. The table is intentionally explicit rather than
// generated — every row is a deliberate design decision and a
// reviewer can read the assertions as a contract.
func TestPermissionMatrixCases(t *testing.T) {
	type row struct {
		role    Role
		action  Action
		allowed bool
		reason  string // substring expected in deny reason
	}
	rows := []row{
		// B1 platform admin — every action allowed.
		{RoleB1PlatformAdmin, ActPlatformSettingsRead, true, ""},
		{RoleB1PlatformAdmin, ActPlatformSettingsWrite, true, ""},
		{RoleB1PlatformAdmin, ActTenantManage, true, ""},
		{RoleB1PlatformAdmin, ActBookingsWrite, true, ""},
		{RoleB1PlatformAdmin, ActOrgSettingsWrite, true, ""},

		// OrgAdmin — tenant.* yes, platform.* no.
		{RoleOrgAdmin, ActTenantManage, true, ""},
		{RoleOrgAdmin, ActBookingsWrite, true, ""},
		{RoleOrgAdmin, ActOrgSettingsWrite, true, ""},
		{RoleOrgAdmin, ActPlatformSettingsRead, false, "no permission"},
		{RoleOrgAdmin, ActPlatformSettingsWrite, false, "no permission"},

		// OrgMember — read + own profile + bookings, but NOT team
		// management, NOT org settings write.
		{RoleOrgMember, ActBookingsRead, true, ""},
		{RoleOrgMember, ActBookingsWrite, true, ""},
		{RoleOrgMember, ActConsumerProfileManage, true, ""},
		{RoleOrgMember, ActTeamManage, false, "no permission"},
		{RoleOrgMember, ActOrgSettingsWrite, false, "no permission"},
		{RoleOrgMember, ActPlatformSettingsRead, false, "no permission"},

		// OrgViewer — read-only across tenant.
		{RoleOrgViewer, ActBookingsRead, true, ""},
		{RoleOrgViewer, ActOrgSettingsRead, true, ""},
		{RoleOrgViewer, ActBookingsWrite, false, "no permission"},
		{RoleOrgViewer, ActOrgSettingsWrite, false, "no permission"},
		{RoleOrgViewer, ActTenantManage, false, "no permission"},

		// Provider — bookings + own profile + org settings read.
		{RoleProvider, ActBookingsRead, true, ""},
		{RoleProvider, ActBookingsWrite, true, ""},
		{RoleProvider, ActProviderProfileManage, true, ""},
		{RoleProvider, ActOrgSettingsRead, true, ""},
		{RoleProvider, ActOrgSettingsWrite, false, "no permission"},
		{RoleProvider, ActTeamManage, false, "no permission"},
		{RoleProvider, ActConsumerProfileManage, false, "no permission"},

		// Consumer — own bookings + own profile only.
		{RoleConsumer, ActBookingsRead, true, ""},
		{RoleConsumer, ActBookingsWrite, true, ""},
		{RoleConsumer, ActConsumerProfileManage, true, ""},
		{RoleConsumer, ActOrgSettingsRead, false, "no permission"},
		{RoleConsumer, ActTeamManage, false, "no permission"},
		{RoleConsumer, ActProviderProfileManage, false, "no permission"},

		// Independent — same matrix as Provider (§6 + §3.4). Schema
		// scoping is the setter's job; the matrix treats the role
		// shape identically.
		{RoleIndependent, ActBookingsRead, true, ""},
		{RoleIndependent, ActBookingsWrite, true, ""},
		{RoleIndependent, ActProviderProfileManage, true, ""},
		{RoleIndependent, ActTeamManage, false, "no permission"},
		{RoleIndependent, ActOrgSettingsRead, false, "no permission"},
	}
	for _, r := range rows {
		ok, reason := Permission(r.role, r.action)
		if ok != r.allowed {
			t.Errorf("Permission(%q,%q) = %v, want %v (reason=%q)",
				r.role, r.action, ok, r.allowed, reason)
		}
		if !ok && r.reason != "" && !strings.Contains(reason, r.reason) {
			t.Errorf("Permission(%q,%q) deny reason=%q, want substring %q",
				r.role, r.action, reason, r.reason)
		}
	}
}

// TestPermissionUnknownRoleAndAction covers the deny-by-default
// branches for inputs that do not appear in the matrix. The Decision
// log entry for the role/permission matrix is: "any role not in the
// matrix is denied; missing claim is denied."
func TestPermissionUnknownRoleAndAction(t *testing.T) {
	if ok, reason := Permission(Role("ghost"), ActBookingsRead); ok {
		t.Errorf("unknown role must deny, got allow (%s)", reason)
	}
	if ok, reason := Permission(RoleOrgAdmin, Action("ghost.action")); ok {
		t.Errorf("unknown action must deny, got allow (%s)", reason)
	}
	if ok, _ := Permission(Role(""), ActBookingsRead); ok {
		t.Errorf("empty role must deny")
	}
	if ok, _ := Permission(RoleOrgAdmin, Action("")); ok {
		t.Errorf("empty action must deny")
	}
}

// TestPermissionSameUserDifferentRole covers §2.2 — Alice can be Org
// Admin in Tenant A but Provider in Tenant B. The matrix is
// keyed by role, not user, but the role-set per tenant is what
// differentiates the two contexts. The assertion below is the
// structural proof: Permission(OrgAdmin, X) and Permission(Provider,
// X) yield different outcomes for the same X.
func TestPermissionSameUserDifferentRole(t *testing.T) {
	// Tenant A: Alice is Org Admin.
	okAdmin, _ := Permission(RoleOrgAdmin, ActOrgSettingsWrite)
	if !okAdmin {
		t.Errorf("OrgAdmin must be allowed ActOrgSettingsWrite in Tenant A")
	}

	// Tenant B: Alice is Provider (independent-style).
	okProvider, _ := Permission(RoleProvider, ActOrgSettingsWrite)
	if okProvider {
		t.Errorf("Provider must NOT be allowed ActOrgSettingsWrite in Tenant B")
	}

	// Both must agree on the consumer-only action.
	okAdminConsumer, _ := Permission(RoleOrgAdmin, ActConsumerProfileManage)
	okProviderConsumer, _ := Permission(RoleProvider, ActConsumerProfileManage)
	if !okAdminConsumer {
		t.Errorf("OrgAdmin must be allowed ActConsumerProfileManage")
	}
	if okProviderConsumer {
		t.Errorf("Provider must NOT be allowed ActConsumerProfileManage")
	}
}

// ---------------------------------------------------------------------
// JWT claim shape + validation
// ---------------------------------------------------------------------

// validClaims is a tiny builder so the test cases below read as
// "claim-shape X, expect outcome Y" without 40 lines of boilerplate
// per case.
func validClaims(subject, tenant string, roles []string) Claims {
	return Claims{
		Subject:  subject,
		TenantID: tenant,
		Roles:    roles,
		Audience: []string{"csprng.core"},
		Issuer:   "csprng.core.issuer",
		Expiry:   time.Now().Add(5 * time.Minute).Unix(),
		IssuedAt: time.Now().Unix(),
		Kid:      "phase1-hs256",
	}
}

// TestValidateClaimsHappyPath exercises the canonical claim shape
// that the core issuer will mint in Phase 1.
func TestValidateClaimsHappyPath(t *testing.T) {
	secret := []byte("phase1-test-secret-please-rotate")
	c := validClaims("u_alice", "t_9f3k", []string{string(RoleOrgAdmin)})
	raw, err := MintClaims(c, secret, nil)
	if err != nil {
		t.Fatalf("MintClaims: %v", err)
	}
	cfg := ValidateConfig{
		ExpectedAudience: "csprng.core",
		ExpectedIssuer:   "csprng.core.issuer",
		Secret:           secret,
		Now:              time.Now,
	}
	got, err := ValidateClaims(raw, cfg)
	if err != nil {
		t.Fatalf("ValidateClaims: %v", err)
	}
	if got.Subject != c.Subject {
		t.Errorf("sub mismatch: got %q want %q", got.Subject, c.Subject)
	}
	if got.TenantID != c.TenantID {
		t.Errorf("tenant_id mismatch: got %q want %q", got.TenantID, c.TenantID)
	}
}

// TestValidateClaimsMissingSubject proves deny-by-default on the
// most basic missing-claim case (rbac-rls.md §2.4 / Decision log
// "missing/tampered claims deny by default").
func TestValidateClaimsMissingSubject(t *testing.T) {
	secret := []byte("phase1-test-secret")
	c := validClaims("", "t_9f3k", []string{string(RoleOrgAdmin)})
	raw, err := MintClaims(c, secret, nil)
	if err != nil {
		t.Fatalf("MintClaims: %v", err)
	}
	_, err = ValidateClaims(raw, ValidateConfig{
		ExpectedAudience: "csprng.core",
		ExpectedIssuer:   "csprng.core.issuer",
		Secret:           secret,
	})
	if !errors.Is(err, errMissingSubject) {
		t.Errorf("missing sub: want errMissingSubject, got %v", err)
	}
}

// TestValidateClaimsMissingTenantIDForNonB1 enforces rbac-rls.md
// §2.3: tenant_id is required for any non-B1 role. The token is
// structurally fine and signed correctly, but it must be rejected.
func TestValidateClaimsMissingTenantIDForNonB1(t *testing.T) {
	secret := []byte("phase1-test-secret")
	c := validClaims("u_alice", "", []string{string(RoleOrgAdmin)})
	raw, err := MintClaims(c, secret, nil)
	if err != nil {
		t.Fatalf("MintClaims: %v", err)
	}
	_, err = ValidateClaims(raw, ValidateConfig{
		ExpectedAudience: "csprng.core",
		ExpectedIssuer:   "csprng.core.issuer",
		Secret:           secret,
	})
	if !errors.Is(err, errMissingTenantID) {
		t.Errorf("missing tenant_id for non-B1: want errMissingTenantID, got %v", err)
	}
}

// TestValidateClaimsB1TenantIDOptional verifies the inverse: a B1
// platform admin token may omit tenant_id.
func TestValidateClaimsB1TenantIDOptional(t *testing.T) {
	secret := []byte("phase1-test-secret")
	c := validClaims("u_root", "", []string{string(RoleB1PlatformAdmin)})
	raw, err := MintClaims(c, secret, nil)
	if err != nil {
		t.Fatalf("MintClaims: %v", err)
	}
	got, err := ValidateClaims(raw, ValidateConfig{
		ExpectedAudience: "csprng.core",
		ExpectedIssuer:   "csprng.core.issuer",
		Secret:           secret,
	})
	if err != nil {
		t.Fatalf("B1 token without tenant_id must validate, got %v", err)
	}
	if got.TenantID != "" {
		t.Errorf("B1 tenant_id should be empty, got %q", got.TenantID)
	}
}

// TestValidateClaimsWrongAudience covers the §1 audience-scope
// requirement. The wrong-audience case must deny with the typed
// error so the gateway can return 401 rather than 500.
func TestValidateClaimsWrongAudience(t *testing.T) {
	secret := []byte("phase1-test-secret")
	c := validClaims("u_alice", "t_9f3k", []string{string(RoleOrgAdmin)})
	c.Audience = []string{"other.service"}
	raw, err := MintClaims(c, secret, nil)
	if err != nil {
		t.Fatalf("MintClaims: %v", err)
	}
	_, err = ValidateClaims(raw, ValidateConfig{
		ExpectedAudience: "csprng.core",
		ExpectedIssuer:   "csprng.core.issuer",
		Secret:           secret,
	})
	if !errors.Is(err, errAudienceMismatch) {
		t.Errorf("wrong aud: want errAudienceMismatch, got %v", err)
	}
}

// TestValidateClaimsExpired enforces §1 "Short access lifetime" +
// "deny by default": a past-exp token must reject.
func TestValidateClaimsExpired(t *testing.T) {
	secret := []byte("phase1-test-secret")
	c := validClaims("u_alice", "t_9f3k", []string{string(RoleOrgAdmin)})
	c.Expiry = time.Now().Add(-1 * time.Minute).Unix()
	raw, err := MintClaims(c, secret, nil)
	if err != nil {
		t.Fatalf("MintClaims: %v", err)
	}
	_, err = ValidateClaims(raw, ValidateConfig{
		ExpectedAudience: "csprng.core",
		ExpectedIssuer:   "csprng.core.issuer",
		Secret:           secret,
	})
	if !errors.Is(err, errExpired) {
		t.Errorf("expired token: want errExpired, got %v", err)
	}
}

// TestValidateClaimsTamperedSignature proves that flipping any byte
// in the signature (or in the header/payload) makes verification
// fail. This is the §2.4 deny-by-default path: a tampered token
// never gets past the validator.
func TestValidateClaimsTamperedSignature(t *testing.T) {
	secret := []byte("phase1-test-secret")
	c := validClaims("u_alice", "t_9f3k", []string{string(RoleOrgAdmin)})
	raw, err := MintClaims(c, secret, nil)
	if err != nil {
		t.Fatalf("MintClaims: %v", err)
	}
	// Flip the last byte of the signature by re-encoding after
	// substituting one character in the last JWS segment.
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		t.Fatalf("unexpected JWT shape: %q", raw)
	}
	sig := []byte(parts[2])
	if sig[0] == 'A' {
		sig[0] = 'B'
	} else {
		sig[0] = 'A'
	}
	tampered := parts[0] + "." + parts[1] + "." + string(sig)
	_, err = ValidateClaims(tampered, ValidateConfig{
		ExpectedAudience: "csprng.core",
		ExpectedIssuer:   "csprng.core.issuer",
		Secret:           secret,
	})
	if !errors.Is(err, errSignature) {
		t.Errorf("tampered signature: want errSignature, got %v", err)
	}
}

// TestValidateClaimsWrongSecret covers the case where the signing
// key changes (Phase 2 key rotation): a token signed with the
// retired secret must fail to verify against the new secret.
func TestValidateClaimsWrongSecret(t *testing.T) {
	signing := []byte("phase1-old-secret")
	c := validClaims("u_alice", "t_9f3k", []string{string(RoleOrgAdmin)})
	raw, err := MintClaims(c, signing, nil)
	if err != nil {
		t.Fatalf("MintClaims: %v", err)
	}
	_, err = ValidateClaims(raw, ValidateConfig{
		ExpectedAudience: "csprng.core",
		ExpectedIssuer:   "csprng.core.issuer",
		Secret:           []byte("phase1-new-secret"),
	})
	if !errors.Is(err, errSignature) {
		t.Errorf("wrong-secret token: want errSignature, got %v", err)
	}
}

// TestValidateClaimsBadKidRejected verifies the Phase 2 KeyFunc
// path: an unknown kid must deny. Phase 1 (HS256 + Secret) ignores
// kid for verification, but a malformed/empty kid must still reject
// at the header-parse stage if the configured KeyFunc rejects it.
func TestValidateClaimsBadKidRejected(t *testing.T) {
	secret := []byte("phase1-test-secret")
	c := validClaims("u_alice", "t_9f3k", []string{string(RoleOrgAdmin)})
	c.Kid = "unknown-kid"
	raw, err := MintClaims(c, secret, nil)
	if err != nil {
		t.Fatalf("MintClaims: %v", err)
	}
	_, err = ValidateClaims(raw, ValidateConfig{
		ExpectedAudience: "csprng.core",
		ExpectedIssuer:   "csprng.core.issuer",
		KeyFunc: func(kid string) (any, error) {
			if kid != "phase1-hs256" {
				return nil, errors.New("kid not in keyring")
			}
			return secret, nil
		},
	})
	// Bad kid manifests as either errSignature (via our mapping of
	// ErrTokenUnverifiable) or the library's wrapped form. Both
	// carry ErrInvalidClaims; the test asserts on the envelope.
	if !errors.Is(err, ErrInvalidClaims) {
		t.Errorf("bad kid: want ErrInvalidClaims, got %v", err)
	}
}

// TestValidateClaimsMissingIssuer covers another deny-by-default
// shape check. The library's WithIssuer option may report the
// mismatch via ErrTokenInvalidIssuer (mapped to errIssuerMismatch)
// before our post-parse errMissingIssuer fires; either typed error
// is acceptable — the consumer-facing contract is ErrInvalidClaims.
// A missing iss may also manifest as ErrTokenRequiredClaimMissing
// (mapped to errSignature) when the iss claim is absent rather
// than wrong; the test accepts all three typed errors.
func TestValidateClaimsMissingIssuer(t *testing.T) {
	secret := []byte("phase1-test-secret")
	c := validClaims("u_alice", "t_9f3k", []string{string(RoleOrgAdmin)})
	c.Issuer = ""
	raw, err := MintClaims(c, secret, nil)
	if err != nil {
		t.Fatalf("MintClaims: %v", err)
	}
	_, err = ValidateClaims(raw, ValidateConfig{
		ExpectedAudience: "csprng.core",
		ExpectedIssuer:   "csprng.core.issuer",
		Secret:           secret,
	})
	if !errors.Is(err, ErrInvalidClaims) {
		t.Errorf("missing iss: want ErrInvalidClaims, got %v", err)
	}
	acceptable := []error{errMissingIssuer, errIssuerMismatch, errSignature}
	matched := false
	for _, a := range acceptable {
		if errors.Is(err, a) {
			matched = true
			break
		}
	}
	if !matched {
		t.Errorf("missing iss: want one of [errMissingIssuer, errIssuerMismatch, errSignature], got %v", err)
	}
}

// TestValidateClaimsUnknownRoleInList proves that a token whose
// roles[] contains a string outside the matrix is denied. This is
// the deny-by-default rule from the Decision log.
func TestValidateClaimsUnknownRoleInList(t *testing.T) {
	secret := []byte("phase1-test-secret")
	c := validClaims("u_alice", "t_9f3k", []string{string(RoleOrgAdmin), "ghost.role"})
	raw, err := MintClaims(c, secret, nil)
	if err != nil {
		t.Fatalf("MintClaims: %v", err)
	}
	_, err = ValidateClaims(raw, ValidateConfig{
		ExpectedAudience: "csprng.core",
		ExpectedIssuer:   "csprng.core.issuer",
		Secret:           secret,
	})
	if !errors.Is(err, errUnknownRole) {
		t.Errorf("unknown role in claims: want errUnknownRole, got %v", err)
	}
}

// TestValidateClaimsEmptyRoles verifies roles[] MUST be present
// (rbac-rls.md §2.4 — every request must carry at least one role).
func TestValidateClaimsEmptyRoles(t *testing.T) {
	secret := []byte("phase1-test-secret")
	c := validClaims("u_alice", "t_9f3k", nil)
	raw, err := MintClaims(c, secret, nil)
	if err != nil {
		t.Fatalf("MintClaims: %v", err)
	}
	_, err = ValidateClaims(raw, ValidateConfig{
		ExpectedAudience: "csprng.core",
		ExpectedIssuer:   "csprng.core.issuer",
		Secret:           secret,
	})
	if !errors.Is(err, errMissingRoles) {
		t.Errorf("empty roles: want errMissingRoles, got %v", err)
	}
}

// TestValidateClaimsMalformed covers the structural parse failures:
// not enough segments, non-base64 characters. These never reach the
// signature check.
func TestValidateClaimsMalformed(t *testing.T) {
	cases := []string{
		"",
		"only.two",                    // 2 segments
		"a.b.c.d",                     // 4 segments
		"!!!.!!!.!!!",                 // invalid base64
		"AAA.BBB.@@@",                 // invalid base64 in signature
	}
	for _, raw := range cases {
		_, err := ValidateClaims(raw, ValidateConfig{
			ExpectedAudience: "csprng.core",
			ExpectedIssuer:   "csprng.core.issuer",
			Secret:           []byte("phase1-test-secret"),
		})
		if err == nil {
			t.Errorf("malformed JWT %q: want error, got nil", raw)
		}
	}
}

// ---------------------------------------------------------------------
// Tenant context + RequireRole
// ---------------------------------------------------------------------

func mustTC(user, tenant string, roles ...Role) *TenantContext {
	return &TenantContext{UserID: user, TenantID: tenant, Roles: roles}
}

// TestWithTenantContextRoundTrip covers the basic With/TenantFrom
// shape contract.
func TestWithTenantContextRoundTrip(t *testing.T) {
	ctx := context.Background()
	tc := mustTC("u_alice", "t_9f3k", RoleOrgAdmin)
	ctx2 := WithTenantContext(ctx, tc)
	got, ok := TenantContextFrom(ctx2)
	if !ok {
		t.Fatalf("TenantContextFrom: missing after WithTenantContext")
	}
	if got.UserID != tc.UserID || got.TenantID != tc.TenantID || len(got.Roles) != 1 {
		t.Errorf("round-trip mismatch: got %+v want %+v", got, tc)
	}

	// With nil is a no-op (caller convenience).
	if WithTenantContext(ctx, nil) != ctx {
		t.Errorf("WithTenantContext(ctx, nil) must be a no-op")
	}

	// Plain context (no tenant) returns (nil, false).
	if _, ok := TenantContextFrom(ctx); ok {
		t.Errorf("TenantContextFrom on empty ctx must return (nil,false)")
	}
}

// TestRequireRoleAllow covers the allow paths for both B1 and
// non-B1 roles.
func TestRequireRoleAllow(t *testing.T) {
	ctx := WithTenantContext(context.Background(),
		mustTC("u_alice", "t_9f3k", RoleOrgAdmin))
	if err := RequireRole(ctx, RoleOrgAdmin); err != nil {
		t.Errorf("RequireRole(OrgAdmin): want nil, got %v", err)
	}

	// B1 platform admin without tenant_id.
	b1 := WithTenantContext(context.Background(),
		mustTC("u_root", "", RoleB1PlatformAdmin))
	if err := RequireRole(b1, RoleB1PlatformAdmin); err != nil {
		t.Errorf("RequireRole(B1PlatformAdmin): want nil, got %v", err)
	}
}

// TestRequireRoleDeny covers every deny path: missing context, role
// not in roles list, unknown role requested, B1-platform role
// without that role present.
func TestRequireRoleDeny(t *testing.T) {
	cases := []struct {
		name string
		ctx  context.Context
		role Role
		want error
	}{
		{
			name: "missing tenant context",
			ctx:  context.Background(),
			role: RoleOrgAdmin,
			want: ErrNoTenantContext,
		},
		{
			name: "role not in claims",
			ctx: WithTenantContext(context.Background(),
				mustTC("u_alice", "t_9f3k", RoleOrgViewer)),
			role: RoleOrgAdmin,
			want: ErrRoleDenied,
		},
		{
			name: "non-B1 role without tenant_id",
			ctx: WithTenantContext(context.Background(),
				mustTC("u_alice", "", RoleOrgAdmin)),
			role: RoleOrgAdmin,
			want: ErrRoleDenied,
		},
		{
			name: "unknown role requested",
			ctx: WithTenantContext(context.Background(),
				mustTC("u_alice", "t_9f3k", RoleOrgAdmin)),
			role: Role("ghost"),
			want: ErrRoleDenied,
		},
		{
			name: "B1 platform role missing from claims",
			ctx: WithTenantContext(context.Background(),
				mustTC("u_alice", "t_9f3k", RoleOrgAdmin)),
			role: RoleB1PlatformAdmin,
			want: ErrRoleDenied,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := RequireRole(tc.ctx, tc.role)
			if !errors.Is(err, tc.want) {
				t.Errorf("RequireRole: want %v, got %v", tc.want, err)
			}
		})
	}
}

// TestRequireRoleSameUserDifferentTenant exercises the §2.2
// cross-tenant property at the RequireRole layer: Alice carries
// OrgAdmin in Tenant A and Provider in Tenant B; RequireRole must
// deny accordingly when the request context reflects the wrong
// tenant's roles. We simulate this by building two contexts with
// the same UserID but different role sets and asserting the per-
// tenant outcome.
func TestRequireRoleSameUserDifferentTenant(t *testing.T) {
	tenantA := WithTenantContext(context.Background(),
		mustTC("u_alice", "t_a", RoleOrgAdmin))
	tenantB := WithTenantContext(context.Background(),
		mustTC("u_alice", "t_b", RoleProvider))

	if err := RequireRole(tenantA, RoleOrgAdmin); err != nil {
		t.Errorf("Alice in Tenant A as OrgAdmin must allow RequireRole(OrgAdmin), got %v", err)
	}
	if err := RequireRole(tenantB, RoleProvider); err != nil {
		t.Errorf("Alice in Tenant B as Provider must allow RequireRole(Provider), got %v", err)
	}

	// Cross-tenant denial: Alice as Provider in Tenant B cannot act
	// as OrgAdmin in Tenant B.
	if err := RequireRole(tenantB, RoleOrgAdmin); err == nil {
		t.Errorf("Alice as Provider in Tenant B must NOT be OrgAdmin")
	}
}
