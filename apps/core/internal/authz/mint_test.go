package authz

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/openbao"
	"github.com/google/uuid"
)

// ---------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------

const (
	testMintCoreSecret   = "mint-test-core-secret-rotate-me"
	testMintSignalSecret = "mint-test-signal-secret-rotate-me"
	testMintCoreIssuer   = "csprng-core-test"
	testMintCoreAudience = "csprng-core-test"
	testMintCoreKid      = "core-test-hs256"
	testMintSignalIssuer = "csprng-signal-test"
	testMintSignalAud    = "csprng-core-test"
	testMintSignalKid    = "signal-test-hs256"
)

func testMintConfig() MintConfig {
	return MintConfig{
		Issuer:   testMintCoreIssuer,
		Audience: testMintCoreAudience,
		Kid:      testMintCoreKid,
		Secret:   []byte(testMintCoreSecret),
	}
}

func testExchangeConfig() ExchangeConfig {
	return ExchangeConfig{
		AllowedIssuers:   []string{testMintSignalIssuer},
		KeyFunc:          KeyFuncForSecrets(map[string][]byte{testMintSignalKid: []byte(testMintSignalSecret)}),
		ExpectedAudience: testMintSignalAud,
	}
}

func testValidateConfig() ValidateConfig {
	return ValidateConfig{
		ExpectedAudience: testMintCoreAudience,
		ExpectedIssuer:   testMintCoreIssuer,
		KeyFunc:          KeyFuncForSecrets(map[string][]byte{testMintCoreKid: []byte(testMintCoreSecret)}),
	}
}

// mintTestAssertion mints a Signal assertion the test exchange
// config trusts. jti is empty unless the caller needs replay tests.
func mintTestAssertion(t *testing.T, sub, jti string, expiry time.Time) string {
	t.Helper()
	raw, err := MintAssertion(AssertionParams{
		Subject:  sub,
		Issuer:   testMintSignalIssuer,
		Audience: testMintSignalAud,
		Kid:      testMintSignalKid,
		JTI:      jti,
		Expiry:   expiry.Unix(),
		IssuedAt: time.Now().Unix(),
		Secret:   []byte(testMintSignalSecret),
	})
	if err != nil {
		t.Fatalf("MintAssertion: %v", err)
	}
	return raw
}

// seedMembership seeds one active membership and returns its ids.
func seedMembership(t *testing.T, repo *InMemoryMembershipRepository, user, tenant uuid.UUID, role Role) {
	t.Helper()
	if err := repo.AssignRole(context.Background(), user, tenant, role); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
}

// ---------------------------------------------------------------------
// Mint + validate round-trip
// ---------------------------------------------------------------------

// TestMintValidateRoundTrip proves the Phase 1 profile v1 envelope:
// MintCoreJWT → ValidateClaims preserves sub, tenant_id, roles,
// aud, iss, kid, and the exp-iat window equals the configured TTL.
func TestMintValidateRoundTrip(t *testing.T) {
	sub := uuid.New().String()
	tenant := uuid.New().String()
	roles := []string{string(RoleOrgAdmin), string(RoleProvider)}

	raw, err := MintCoreJWT(sub, tenant, roles, testMintConfig())
	if err != nil {
		t.Fatalf("MintCoreJWT: %v", err)
	}
	got, err := ValidateClaims(raw, testValidateConfig())
	if err != nil {
		t.Fatalf("ValidateClaims: %v", err)
	}
	if got.Subject != sub {
		t.Errorf("sub = %q, want %q", got.Subject, sub)
	}
	if got.TenantID != tenant {
		t.Errorf("tenant_id = %q, want %q", got.TenantID, tenant)
	}
	if len(got.Roles) != len(roles) {
		t.Fatalf("roles = %v, want %v", got.Roles, roles)
	}
	for i := range roles {
		if got.Roles[i] != roles[i] {
			t.Errorf("roles[%d] = %q, want %q", i, got.Roles[i], roles[i])
		}
	}
	if len(got.Audience) != 1 || got.Audience[0] != testMintCoreAudience {
		t.Errorf("aud = %v, want [%q]", got.Audience, testMintCoreAudience)
	}
	if got.Issuer != testMintCoreIssuer {
		t.Errorf("iss = %q, want %q", got.Issuer, testMintCoreIssuer)
	}
	if got.Kid != testMintCoreKid {
		t.Errorf("kid = %q, want %q", got.Kid, testMintCoreKid)
	}
	if got.Expiry-got.IssuedAt != int64(InterimAccessTTL.Seconds()) {
		t.Errorf("exp-iat = %d, want %d (InterimAccessTTL)", got.Expiry-got.IssuedAt, int64(InterimAccessTTL.Seconds()))
	}
}

// TestMintCoreJWTDefaultsToInterimTTL pins the interim rule: a zero
// TTL mints the 1-hour interim lifetime (pending ADR-017), and an
// explicit TTL overrides it.
func TestMintCoreJWTDefaultsToInterimTTL(t *testing.T) {
	sub := uuid.New().String()
	raw, err := MintCoreJWT(sub, "", []string{string(RoleB1PlatformAdmin)}, testMintConfig())
	if err != nil {
		t.Fatalf("MintCoreJWT: %v", err)
	}
	got, err := ValidateClaims(raw, testValidateConfig())
	if err != nil {
		t.Fatalf("ValidateClaims: %v", err)
	}
	if got.Expiry-got.IssuedAt != int64(InterimAccessTTL.Seconds()) {
		t.Errorf("default exp-iat = %d, want interim %d", got.Expiry-got.IssuedAt, int64(InterimAccessTTL.Seconds()))
	}

	cfg := testMintConfig()
	cfg.TTL = 5 * time.Minute
	raw, err = MintCoreJWT(sub, "", []string{string(RoleB1PlatformAdmin)}, cfg)
	if err != nil {
		t.Fatalf("MintCoreJWT explicit TTL: %v", err)
	}
	got, err = ValidateClaims(raw, testValidateConfig())
	if err != nil {
		t.Fatalf("ValidateClaims: %v", err)
	}
	if got.Expiry-got.IssuedAt != int64((5 * time.Minute).Seconds()) {
		t.Errorf("explicit exp-iat = %d, want 300", got.Expiry-got.IssuedAt)
	}
}

// TestMintCoreJWTRejectsBadShape pins the mint-time shape checks:
// missing sub, missing roles, unknown role, missing tenant for
// non-B1, missing key, unknown kid in the Keys map.
func TestMintCoreJWTRejectsBadShape(t *testing.T) {
	sub := uuid.New().String()
	tenant := uuid.New().String()
	b1 := []string{string(RoleB1PlatformAdmin)}
	org := []string{string(RoleOrgAdmin)}

	cases := []struct {
		name   string
		sub    string
		tenant string
		roles  []string
		mutate func(*MintConfig)
	}{
		{"missing sub", "", tenant, org, nil},
		{"missing roles", sub, tenant, nil, nil},
		{"unknown role", sub, tenant, []string{"ghost.role"}, nil},
		{"missing tenant for non-B1", sub, "", org, nil},
		{"missing secret", sub, tenant, org, func(c *MintConfig) { c.Secret = nil }},
		{"unknown kid in keys", sub, tenant, org, func(c *MintConfig) {
			c.Secret = nil
			c.Keys = map[string][]byte{"other-kid": []byte("x")}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testMintConfig()
			if tc.mutate != nil {
				tc.mutate(&cfg)
			}
			if _, err := MintCoreJWT(tc.sub, tc.tenant, tc.roles, cfg); err == nil {
				t.Errorf("MintCoreJWT(%s): want error, got nil", tc.name)
			}
		})
	}

	// B1 without tenant mints (rbac-rls.md §2.3).
	if _, err := MintCoreJWT(sub, "", b1, testMintConfig()); err != nil {
		t.Errorf("MintCoreJWT B1 without tenant: want nil, got %v", err)
	}
}

// ---------------------------------------------------------------------
// Assertion validation: issuer allowlist + kid dispatch (Repair R5)
// ---------------------------------------------------------------------

// TestValidateAssertionRoundTrip proves Signal→Core exchange input:
// MintAssertion → ValidateAssertion preserves sub/iss/aud/kid/jti.
func TestValidateAssertionRoundTrip(t *testing.T) {
	sub := uuid.New().String()
	raw := mintTestAssertion(t, sub, "jti-1", time.Now().Add(5*time.Minute))
	got, err := ValidateAssertion(raw, testExchangeConfig())
	if err != nil {
		t.Fatalf("ValidateAssertion: %v", err)
	}
	if got.Subject != sub {
		t.Errorf("sub = %q, want %q", got.Subject, sub)
	}
	if got.Issuer != testMintSignalIssuer {
		t.Errorf("iss = %q, want %q", got.Issuer, testMintSignalIssuer)
	}
	if got.Kid != testMintSignalKid {
		t.Errorf("kid = %q, want %q", got.Kid, testMintSignalKid)
	}
	if got.JTI != "jti-1" {
		t.Errorf("jti = %q, want %q", got.JTI, "jti-1")
	}
}

// TestValidateUnknownIssuerRejected is the Repair R5 day-one gate:
// an assertion from an issuer outside the allowlist denies, even
// with a valid signature from a known key.
func TestValidateUnknownIssuerRejected(t *testing.T) {
	sub := uuid.New().String()
	raw, err := MintAssertion(AssertionParams{
		Subject:  sub,
		Issuer:   "evil-issuer",
		Audience: testMintSignalAud,
		Kid:      testMintSignalKid,
		Expiry:   time.Now().Add(5 * time.Minute).Unix(),
		IssuedAt: time.Now().Unix(),
		Secret:   []byte(testMintSignalSecret),
	})
	if err != nil {
		t.Fatalf("MintAssertion: %v", err)
	}
	_, err = ValidateAssertion(raw, testExchangeConfig())
	if err == nil {
		t.Fatalf("unknown issuer: want error, got nil")
	}
	assertErrIs(t, err, ErrInvalidAssertion, "unknown issuer")
}

// TestValidateUnknownKidRejected is the Repair R5 fail-closed gate:
// dispatch on an unconfigured `kid` denies (no fallback key).
func TestValidateUnknownKidRejected(t *testing.T) {
	sub := uuid.New().String()
	raw, err := MintAssertion(AssertionParams{
		Subject:  sub,
		Issuer:   testMintSignalIssuer,
		Audience: testMintSignalAud,
		Kid:      "retired-kid",
		Expiry:   time.Now().Add(5 * time.Minute).Unix(),
		IssuedAt: time.Now().Unix(),
		Secret:   []byte("some-other-secret"),
	})
	if err != nil {
		t.Fatalf("MintAssertion: %v", err)
	}
	_, err = ValidateAssertion(raw, testExchangeConfig())
	if err == nil {
		t.Fatalf("unknown kid: want error, got nil")
	}
	assertErrIs(t, err, ErrInvalidAssertion, "unknown kid")
}

// TestValidateEmptyAllowlistDenyAll pins fail-closed config: no
// trusted issuers means every assertion denies.
func TestValidateEmptyAllowlistDenyAll(t *testing.T) {
	raw := mintTestAssertion(t, uuid.New().String(), "", time.Now().Add(5*time.Minute))
	cfg := testExchangeConfig()
	cfg.AllowedIssuers = nil
	if _, err := ValidateAssertion(raw, cfg); err == nil {
		t.Errorf("empty allowlist: want error, got nil")
	}
}

// TestValidateAssertionExpiryAndAudRejected covers expiry + audience
// enforcement on the exchange input.
func TestValidateAssertionExpiryAndAudRejected(t *testing.T) {
	sub := uuid.New().String()

	expired := mintTestAssertion(t, sub, "", time.Now().Add(-time.Minute))
	if _, err := ValidateAssertion(expired, testExchangeConfig()); err == nil {
		t.Errorf("expired assertion: want error, got nil")
	} else {
		assertErrIs(t, err, ErrInvalidAssertion, "expired assertion")
	}

	wrongAud, err := MintAssertion(AssertionParams{
		Subject:  sub,
		Issuer:   testMintSignalIssuer,
		Audience: "other-service",
		Kid:      testMintSignalKid,
		Expiry:   time.Now().Add(5 * time.Minute).Unix(),
		IssuedAt: time.Now().Unix(),
		Secret:   []byte(testMintSignalSecret),
	})
	if err != nil {
		t.Fatalf("MintAssertion: %v", err)
	}
	if _, err := ValidateAssertion(wrongAud, testExchangeConfig()); err == nil {
		t.Errorf("wrong-aud assertion: want error, got nil")
	} else {
		assertErrIs(t, err, ErrInvalidAssertion, "wrong-aud assertion")
	}
}

// TestValidateAssertionTamperedSignature proves tamper-deny on the
// exchange input.
func TestValidateAssertionTamperedSignature(t *testing.T) {
	raw := mintTestAssertion(t, uuid.New().String(), "", time.Now().Add(5*time.Minute))
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		t.Fatalf("unexpected assertion shape: %q", raw)
	}
	sig := []byte(parts[2])
	if sig[0] == 'A' {
		sig[0] = 'B'
	} else {
		sig[0] = 'A'
	}
	tampered := parts[0] + "." + parts[1] + "." + string(sig)
	if _, err := ValidateAssertion(tampered, testExchangeConfig()); err == nil {
		t.Errorf("tampered assertion: want error, got nil")
	} else {
		assertErrIs(t, err, ErrInvalidAssertion, "tampered assertion")
	}
}

// ---------------------------------------------------------------------
// R3 tenancy derivation
// ---------------------------------------------------------------------

// TestDeriveTenancyFromRepo proves Repair R3: tenant_id/roles come
// from the membership repository for the validated sub. The function
// takes ONLY the sub — there is no tenant/roles parameter to copy
// from, so "NEVER copied from the assertion" is structural: even a
// caller holding a forged tenant value has nowhere to pass it.
func TestDeriveTenancyFromRepo(t *testing.T) {
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()
	repo := NewInMemoryMembershipRepository()
	seedMembership(t, repo, user, tenant, RoleOrgAdmin)
	seedMembership(t, repo, user, tenant, RoleProvider)

	gotTenant, gotRoles, err := DeriveTenancy(ctx, user.String(), repo)
	if err != nil {
		t.Fatalf("DeriveTenancy: %v", err)
	}
	if gotTenant != tenant.String() {
		t.Errorf("tenant_id = %q, want %q (from repo, not assertion)", gotTenant, tenant.String())
	}
	if len(gotRoles) != 2 {
		t.Fatalf("roles = %v, want 2 repo roles", gotRoles)
	}
}

// TestDeriveTenancyB1HasNoTenant proves the B1 rule: a platform
// admin derives no tenant_id with the single B1 role.
func TestDeriveTenancyB1HasNoTenant(t *testing.T) {
	ctx := context.Background()
	user := uuid.New()
	repo := NewInMemoryMembershipRepository()
	repo.SeedB1Admin(B1Admin{UserID: user})

	tenant, roles, err := DeriveTenancy(ctx, user.String(), repo)
	if err != nil {
		t.Fatalf("DeriveTenancy B1: %v", err)
	}
	if tenant != "" {
		t.Errorf("B1 tenant_id = %q, want empty", tenant)
	}
	if len(roles) != 1 || roles[0] != string(RoleB1PlatformAdmin) {
		t.Errorf("B1 roles = %v, want [%q]", roles, string(RoleB1PlatformAdmin))
	}
}

// TestDeriveTenancySharedIdentityAmbiguityDenies is TKT-141 S2's
// REWRITTEN determinism test. It replaces the old
// "lexicographically smallest tenant wins" pin, because that rule
// authenticated a tenancy with NO tenant context — the shared-session
// model ADR-025:104 removes. The new contract, asserted here:
//
//   - a shared identity spanning TWO or more scopes denies (no pick, and
//     no tenancy named in the error);
//   - the denial is the SAME shape as a membership-less subject's, so a
//     probe cannot tell "spans several" from "has none" — a
//     count-dependent outcome would itself be the linkage signal
//     ADR-025:35 forbids;
//   - the single-scope case still serves (a legacy/B1 row, and what
//     S5's split leaves behind): one membership cannot span tenants.
//
// The channeled counterpart lives in
// TestDeriveTenancyInChannelResolvesThatTenantOnly.
func TestDeriveTenancySharedIdentityAmbiguityDenies(t *testing.T) {
	ctx := context.Background()
	user := uuid.New()
	tenantA := uuid.New()
	tenantB := uuid.New()
	if tenantB.String() < tenantA.String() {
		tenantA, tenantB = tenantB, tenantA
	}
	multi := NewInMemoryMembershipRepository()
	seedMembership(t, multi, user, tenantB, RoleConsumer)
	seedMembership(t, multi, user, tenantA, RoleOrgAdmin)

	tenant, roles, err := DeriveTenancy(ctx, user.String(), multi)
	if !errors.Is(err, ErrNoTenancy) {
		t.Fatalf("multi-scope shared identity: want ErrNoTenancy, got tenant=%q roles=%v err=%v", tenant, roles, err)
	}
	if tenant != "" || roles != nil {
		t.Errorf("denial leaked a tenancy: tenant=%q roles=%v", tenant, roles)
	}
	if strings.Contains(err.Error(), tenantA.String()) || strings.Contains(err.Error(), tenantB.String()) {
		t.Errorf("denial names a tenant: %q", err)
	}

	// Indistinguishable from a subject with no memberships at all.
	single := NewInMemoryMembershipRepository()
	_, _, noMemberErr := DeriveTenancy(ctx, user.String(), single)
	if noMemberErr == nil || noMemberErr.Error() != err.Error() {
		t.Errorf("multi-scope denial differs from no-membership denial: %q vs %q", err, noMemberErr)
	}

	// Single scope still serves — the ambiguity rule is about CHOICE,
	// not about the legacy population S5 splits.
	one := NewInMemoryMembershipRepository()
	seedMembership(t, one, user, tenantA, RoleOrgAdmin)
	seedMembership(t, one, user, tenantA, RoleProvider)
	gotTenant, gotRoles, err := DeriveTenancy(ctx, user.String(), one)
	if err != nil {
		t.Fatalf("single-scope shared identity: %v", err)
	}
	if gotTenant != tenantA.String() {
		t.Errorf("tenant_id = %q, want the only scope %q", gotTenant, tenantA)
	}
	if len(gotRoles) != 2 || gotRoles[0] != string(RoleOrgAdmin) || gotRoles[1] != string(RoleProvider) {
		t.Errorf("roles = %v, want the scope's roles sorted", gotRoles)
	}
}

// TestDeriveTenancyInChannelResolvesThatTenantOnly is the C-side / B2
// tenant-channel counterpart (ADR-025:47/:108). It pins:
//   - the channel resolves the tenancy from the TENANT tables;
//   - the same human's identifier in ANOTHER tenant is unknown there
//     (ErrNoTenancy, indistinguishable from a wrong credential) —
//     TenantA's door reveals nothing about TenantB;
//   - no channel at all denies, even for a subject that exists in two
//     tenants: a bare global login is a routing step, never an
//     authentication step (the 2026-09-27 bare-login decision).
func TestDeriveTenancyInChannelResolvesThatTenantOnly(t *testing.T) {
	ctx := context.Background()
	repo := NewInMemoryMembershipRepository()
	store := NewInMemoryTenantIdentityStore()
	repo.TenantIdent = store

	tenantA := uuid.New()
	tenantB := uuid.New()
	chA := TenantChannel{Slug: "tenant-a", TenantID: tenantA, Schema: ChannelSchemaName("tenant-a")}
	chB := TenantChannel{Slug: "tenant-b", TenantID: tenantB, Schema: ChannelSchemaName("tenant-b")}

	// The same human, two tenants, two distinct identifiers.
	aliceA := NewTenantLoginIDMust(t)
	aliceB := NewTenantLoginIDMust(t)
	store.SeedIdentity(chA, aliceA, uuid.New(), []byte("record-a"), RoleConsumer)
	store.SeedIdentity(chB, aliceB, uuid.New(), []byte("record-b"), RoleConsumer)

	// TenantA's door serves TenantA.
	gotTenant, gotRoles, err := DeriveTenancy(WithTenantChannel(ctx, chA), aliceA, repo)
	if err != nil {
		t.Fatalf("channel A derive: %v", err)
	}
	if gotTenant != tenantA.String() || len(gotRoles) != 1 || gotRoles[0] != string(RoleConsumer) {
		t.Errorf("channel A = (%q,%v), want (%q,[c.consumer])", gotTenant, gotRoles, tenantA)
	}

	// TenantB's door does NOT know TenantA's identifier, and the denial
	// says nothing about TenantB either.
	_, _, errAinB := DeriveTenancy(WithTenantChannel(ctx, chB), aliceA, repo)
	if !errors.Is(errAinB, ErrNoTenancy) {
		t.Fatalf("TenantA identifier at TenantB's door: want ErrNoTenancy, got %v", errAinB)
	}
	if strings.Contains(errAinB.Error(), tenantB.String()) || strings.Contains(errAinB.Error(), tenantA.String()) {
		t.Errorf("cross-tenant denial names a tenant: %q", errAinB)
	}
	// …and it is byte-identical to the denial for an identifier nobody
	// has ever heard of (no "exists elsewhere" signal).
	_, _, errGhost := DeriveTenancy(WithTenantChannel(ctx, chB), "never-issued-identifier", repo)
	if errGhost == nil || errGhost.Error() != errAinB.Error() {
		t.Errorf("cross-tenant denial differs from unknown-identifier denial: %q vs %q", errAinB, errGhost)
	}

	// Bare global login: no channel, both tenants known to the human →
	// deny. The human lands on the channel picker instead.
	//
	// The comparison is at the SENTINEL level (the repo's no-oracle
	// contract — see TestUnknownEmailDenialIndistinguishable), not on
	// the message: the existing TKT-100 email-vs-UUID subject branches
	// carry different log-side detail, and what must not vary is the
	// TYPE and the minted outcome.
	bareTenant, bareRoles, errBare := DeriveTenancy(ctx, aliceA, repo)
	if !errors.Is(errBare, ErrNoTenancy) || errors.Is(errBare, ErrTenancyUnavailable) {
		t.Errorf("bare global login must deny generically, got tenant=%q roles=%v err=%v", bareTenant, bareRoles, errBare)
	}
	if bareTenant != "" || bareRoles != nil {
		t.Errorf("bare login minted something: tenant=%q roles=%v", bareTenant, bareRoles)
	}
	_, _, errBareShared := DeriveTenancy(ctx, uuid.New().String(), repo)
	for name, err := range map[string]error{"two-tenant-subject": errBare, "unknown-subject": errBareShared} {
		if !errors.Is(err, ErrNoTenancy) {
			t.Errorf("%s: want ErrNoTenancy, got %v", name, err)
		}
		if errors.Is(err, ErrTenancyUnavailable) || errors.Is(err, ErrInvalidAssertion) {
			t.Errorf("%s: denial must not read as outage/malformed, got %v", name, err)
		}
		if err.Error() == "" {
			t.Errorf("%s: denial must carry a log-side message", name)
		}
	}
}

// NewTenantLoginIDMust is the test helper for a fresh tenant-local login
// identifier (the production entry point returns an error instead of
// panicking).
func NewTenantLoginIDMust(t *testing.T) string {
	t.Helper()
	id, err := NewTenantLoginID()
	if err != nil {
		t.Fatalf("NewTenantLoginID: %v", err)
	}
	return id
}

// TestDeriveTenancyDenies covers every deny path: nil repo, unknown
// user, user with no memberships, non-UUID sub, empty sub.
func TestDeriveTenancyDenies(t *testing.T) {
	ctx := context.Background()
	repo := NewInMemoryMembershipRepository()

	if _, _, err := DeriveTenancy(ctx, uuid.New().String(), nil); err == nil {
		t.Errorf("nil repo: want error, got nil")
	}
	if _, _, err := DeriveTenancy(ctx, uuid.New().String(), repo); err == nil {
		t.Errorf("unknown user: want error, got nil")
	}
	if _, _, err := DeriveTenancy(ctx, "not-a-uuid", repo); err == nil {
		t.Errorf("non-UUID sub: want error, got nil")
	}
	if _, _, err := DeriveTenancy(ctx, "", repo); err == nil {
		t.Errorf("empty sub: want error, got nil")
	}
}

// ---------------------------------------------------------------------
// Full exchange
// ---------------------------------------------------------------------

// TestExchangeAssertionRoundTrip proves the Phase 1 exchange:
// Signal assertion in, Core JWT profile v1 out, tenancy derived
// from the repo (the assertion carries none to copy).
func TestExchangeAssertionRoundTrip(t *testing.T) {
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()
	repo := NewInMemoryMembershipRepository()
	seedMembership(t, repo, user, tenant, RoleOrgAdmin)

	raw := mintTestAssertion(t, user.String(), "", time.Now().Add(5*time.Minute))
	token, claims, err := ExchangeAssertion(ctx, raw, testExchangeConfig(), testMintConfig(), repo)
	if err != nil {
		t.Fatalf("ExchangeAssertion: %v", err)
	}
	if token == "" {
		t.Fatalf("ExchangeAssertion returned empty token")
	}
	if claims.Subject != user.String() {
		t.Errorf("sub = %q, want %q", claims.Subject, user.String())
	}
	if claims.TenantID != tenant.String() {
		t.Errorf("tenant_id = %q, want repo-derived %q", claims.TenantID, tenant.String())
	}
	if len(claims.Roles) != 1 || claims.Roles[0] != string(RoleOrgAdmin) {
		t.Errorf("roles = %v, want repo-derived [OrgAdmin]", claims.Roles)
	}

	// The minted token validates as a Core JWT.
	if _, err := ValidateClaims(token, testValidateConfig()); err != nil {
		t.Errorf("minted token does not validate: %v", err)
	}
}

// TestExchangeAssertionDeniesWithoutMembership proves the
// exchange-time check: a valid assertion for a user with no tenancy
// mints nothing.
func TestExchangeAssertionDeniesWithoutMembership(t *testing.T) {
	ctx := context.Background()
	repo := NewInMemoryMembershipRepository()
	raw := mintTestAssertion(t, uuid.New().String(), "", time.Now().Add(5*time.Minute))
	if _, _, err := ExchangeAssertion(ctx, raw, testExchangeConfig(), testMintConfig(), repo); err == nil {
		t.Errorf("exchange without membership: want error, got nil")
	}
}

// ---------------------------------------------------------------------
// Denylist (TTL-bound) + jti single-use
// ---------------------------------------------------------------------

// TestDenylistTTLBound proves auth.md §1 revocation shape: revoke →
// denied at exchange time; expiry purges (entries live at most the
// access lifetime); unknown tokens pass.
func TestDenylistTTLBound(t *testing.T) {
	now := time.Now()
	current := now
	d := NewDenylist()
	d.now = func() time.Time { return current }

	sub := uuid.New().String()
	raw, err := MintCoreJWT(sub, uuid.New().String(), []string{string(RoleOrgAdmin)}, testMintConfig())
	if err != nil {
		t.Fatalf("MintCoreJWT: %v", err)
	}
	claims, err := ValidateClaims(raw, testValidateConfig())
	if err != nil {
		t.Fatalf("ValidateClaims: %v", err)
	}

	if d.IsRevoked(raw) {
		t.Fatalf("fresh token must not be revoked")
	}
	d.Revoke(raw, claims.Expiry)
	if !d.IsRevoked(raw) {
		t.Fatalf("revoked token must be denied at exchange time")
	}
	if got := d.Size(); got != 1 {
		t.Errorf("denylist size = %d, want 1", got)
	}

	// Past the token's own lifetime the entry purges: expiry
	// already denies, so the set stays bounded by construction.
	current = time.Unix(claims.Expiry+1, 0)
	if d.IsRevoked(raw) {
		t.Errorf("expired entry must purge (expiry denies on its own)")
	}
	if got := d.Size(); got != 0 {
		t.Errorf("denylist size after expiry = %d, want 0", got)
	}

	// Revoking an already-expired token stores nothing.
	d.Revoke(raw, claims.Expiry)
	if got := d.Size(); got != 0 {
		t.Errorf("revoke of expired token stored entry (size=%d)", got)
	}
}

// TestDenylistNeverStoresRawTokens proves the denylist keys on
// fingerprints: the raw token must not appear in the set's debug
// surface (no recoverable token material at rest).
func TestDenylistNeverStoresRawTokens(t *testing.T) {
	d := NewDenylist()
	raw := "header.payload.signature"
	d.Revoke(raw, time.Now().Add(time.Hour).Unix())
	for fp := range d.entries {
		if strings.Contains(fp, raw) {
			t.Errorf("denylist key contains raw token material")
		}
	}
	if fp := TokenFingerprint(raw); len(fp) != 64 {
		t.Errorf("fingerprint length = %d, want 64 (hex sha256)", len(fp))
	}
}

// TestSeenJTIsSingleUse proves assertion `jti` replay reject: first
// presentation tracks, second denies, distinct jtis pass, and
// expiry releases (windows OPEN pending ADR-017).
func TestSeenJTIsSingleUse(t *testing.T) {
	now := time.Now()
	current := now
	s := NewSeenJTIs()
	s.now = func() time.Time { return current }
	exp := now.Add(5 * time.Minute).Unix()

	if err := s.CheckAndTrack("jti-a", exp); err != nil {
		t.Fatalf("first use: want nil, got %v", err)
	}
	if err := s.CheckAndTrack("jti-a", exp); err == nil {
		t.Fatalf("replay: want ErrAssertionReuse, got nil")
	} else {
		assertErrIs(t, err, ErrInvalidAssertion, "replay")
	}
	if err := s.CheckAndTrack("jti-b", exp); err != nil {
		t.Fatalf("distinct jti: want nil, got %v", err)
	}
	if err := s.CheckAndTrack("", exp); err != nil {
		t.Fatalf("empty jti (untracked): want nil, got %v", err)
	}

	current = now.Add(10 * time.Minute)
	if err := s.CheckAndTrack("jti-a", current.Add(5*time.Minute).Unix()); err != nil {
		t.Errorf("reuse after expiry: want nil (expired assertion is dead anyway), got %v", err)
	}
}

// ---------------------------------------------------------------------
// Helpers + invariants
// ---------------------------------------------------------------------

// TestIssuerAllowedPinsFailClosed proves the allowlist denies empty
// issuers and empty lists, and matches exactly.
func TestIssuerAllowedPinsFailClosed(t *testing.T) {
	if IssuerAllowed("a", nil) {
		t.Errorf("empty allowlist must deny")
	}
	if IssuerAllowed("", []string{""}) {
		t.Errorf("empty issuer must deny")
	}
	if !IssuerAllowed("a", []string{"b", "a"}) {
		t.Errorf("listed issuer must allow")
	}
	if IssuerAllowed("a ", []string{"a"}) {
		t.Errorf("issuer match must be exact (no trim)")
	}
}

// TestKeyFuncForSecretsPinsFailClosed proves kid dispatch denies
// unknown and empty kids without a fallback key.
func TestKeyFuncForSecretsPinsFailClosed(t *testing.T) {
	fn := KeyFuncForSecrets(map[string][]byte{"k1": []byte("s1")})
	if _, err := fn("k1"); err != nil {
		t.Errorf("known kid: want nil, got %v", err)
	}
	if _, err := fn("retired"); err == nil {
		t.Errorf("unknown kid: want error, got nil")
	}
	if _, err := fn(""); err == nil {
		t.Errorf("empty kid: want error, got nil")
	}
	if _, err := KeyFuncForSecrets(nil)("k1"); err == nil {
		t.Errorf("empty map: want error, got nil")
	}
}

// TestNoCredentialStringsInAuthzSources is the P0 operative rule:
// no forbidden credential string in server-side auth sources
// (structs, logs, spans, errors) — only proof/record bytes cross
// the wire per auth.md §2. The check is case-insensitive over the
// files this slice owns in authz.
//
// The needle is assembled at runtime ("pass"+"word") so this very
// test does not trip the repo-wide `rg -i` gate it enforces — the
// gate must read zero matches across apps/core.
func TestNoCredentialStringsInAuthzSources(t *testing.T) {
	needle := "pass" + "word" // forbidden server-side string; see above
	for _, name := range []string{"mint.go", "claims.go", "records.go", "signal_envelope.go", "bun_records.go", "mapping.go"} {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", name, err)
		}
		if strings.Contains(strings.ToLower(string(raw)), needle) {
			t.Errorf("%s contains a forbidden credential string", name)
		}
	}
}

func assertErrIs(t *testing.T, err, target error, what string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: want error, got nil", what)
	}
	// errors.Is is the authority for the sentinel envelope
	// (fmt.Errorf %w chains, sentinel equality, library wraps).
	if !errors.Is(err, target) {
		t.Errorf("%s: want errors.Is(%v, %v)", what, err, target)
	}
}

// TestMintCoreJWTRoundTripCustomKid pins the HS256 path end to end for a
// caller-configured kid: MintCoreJWT signs with Keys-style kid dispatch and
// ValidateClaims accepts the result, with the B1 (tenant-less) role shape.
func TestMintCoreJWTRoundTripCustomKid(t *testing.T) {
	sub := uuid.New().String()
	tenantID := "b1"
	roles := []string{"b1.platform_admin"}
	audience := "csprng-core-test"
	issuer := "csprng-core-test"

	cfg := MintConfig{
		Issuer:   issuer,
		Audience: audience,
		Kid:      "core-test-hs256",
		Secret:   []byte("mint-test-core-secret-rotate-me"),
		TTL:      45 * time.Minute,
		Now:      time.Now,
	}

	token, err := MintCoreJWT(sub, tenantID, roles, cfg)
	if err != nil {
		t.Fatalf("MintCoreJWT error: %v", err)
	}

	validateCfg := ValidateConfig{
		ExpectedAudience: audience,
		ExpectedIssuer:   issuer,
		KeyFunc:          KeyFuncForSecrets(map[string][]byte{"core-test-hs256": []byte("mint-test-core-secret-rotate-me")}),
	}

	claims, err := ValidateClaims(token, validateCfg)
	if err != nil {
		t.Fatalf("ValidateClaims error: %v", err)
	}

	// Assert expected values
	if claims.Subject != sub {
		t.Errorf("sub = %q, want %q", claims.Subject, sub)
	}
	if claims.TenantID != tenantID {
		t.Errorf("tenant_id = %q, want %q", claims.TenantID, tenantID)
	}
	if len(claims.Roles) != 1 || claims.Roles[0] != "b1.platform_admin" {
		t.Errorf("roles = %v, want [%q]", claims.Roles, "b1.platform_admin")
	}
	if claims.Audience[0] != audience {
		t.Errorf("aud = %v, want [%q]", claims.Audience, audience)
	}
	if claims.Issuer != issuer {
		t.Errorf("iss = %q, want %q", claims.Issuer, issuer)
	}
	// The caller-configured TTL is honoured: exp - iat is the configured
	// window, not the InterimAccessTTL default. (This assertion is why the
	// TTL above is a real duration: it was the literal 3600 — NANOSECONDS —
	// so the token was already expired by the time it was validated, and the
	// round trip failed.)
	if want := int64((45 * time.Minute).Seconds()); claims.Expiry-claims.IssuedAt != want {
		t.Errorf("exp - iat = %d, want %d (the configured TTL)", claims.Expiry-claims.IssuedAt, want)
	}
}

// ---------------------------------------------------------------------
// TKT-289a: OpenBao Transit asymmetric mint path
// ---------------------------------------------------------------------
//
// transitSignFixture is a hermetic stand-in for OpenBao's sign endpoint
// (transit/sign/:name). It ENFORCES the documented request contract — `input`
// base64-encoded, the hash/signature algorithms Core pins — signs with a real
// RSA-2048 test key using RSASSA-PKCS1-v1_5 over SHA-256 (i.e. RS256), and
// answers with the documented response envelope
// ("vault:v1:<standard-base64>", openbao/openbao
// website/content/docs/api/secret/transit.mdx "Sign data" sample response).
//
// A token minted against it therefore verifies as RS256 with that key's public
// half, which is what makes the mint path's wire shapes — logical path,
// request body, response envelope, JWS assembly — testable end to end without
// a live OpenBao (house rule 5 forbids an agent starting a service).
type transitSignFixture struct {
	srv *httptest.Server
	key *rsa.PrivateKey

	// requests records every sign request the fixture served, in order.
	requests []transitSignRequest
	// lastRawInput is the decoded `input` of the last successful sign.
	lastRawInput []byte
	// failNext makes the next request answer HTTP 500.
	failNext bool
	// omitSignature drops the `signature` field from the response.
	omitSignature bool
	// signatureOverride, when non-empty, is served as `signature` verbatim
	// (envelope-shape tests).
	signatureOverride string
}

// transitSignRequest is one captured sign request: the logical path with the
// /v1 prefix stripped (so it can be compared to mintTransitSignPath's output)
// and the decoded JSON body.
type transitSignRequest struct {
	Path string
	Body map[string]interface{}
}

func newTransitSignFixture(t *testing.T) *transitSignFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA test key: %v", err)
	}
	f := &transitSignFixture{key: key}
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *transitSignFixture) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var payload map[string]interface{}
	_ = json.Unmarshal(body, &payload)
	f.requests = append(f.requests, transitSignRequest{
		Path: strings.TrimPrefix(r.URL.Path, "/v1/"),
		Body: payload,
	})

	switch {
	case f.failNext:
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"errors":["injected transit failure"]}`))
		return
	case f.omitSignature:
		writeTransitData(w, map[string]interface{}{"key_version": 1})
		return
	case f.signatureOverride != "":
		writeTransitData(w, map[string]interface{}{"signature": f.signatureOverride})
		return
	}

	rawInput, _ := payload["input"].(string)
	msg, err := base64.StdEncoding.DecodeString(rawInput)
	if err != nil {
		// Live Transit rejects a non-base64 `input`; the fixture does too,
		// so a caller that sends raw bytes cannot pass this test.
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errors":["invalid base64 input"]}`))
		return
	}
	f.lastRawInput = msg
	digest := sha256.Sum256(msg)
	sig, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, digest[:])
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	writeTransitData(w, map[string]interface{}{
		"signature": "vault:v1:" + base64.StdEncoding.EncodeToString(sig),
	})
}

func writeTransitData(w http.ResponseWriter, data map[string]interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": data})
}

// client returns a real openbao.TransitClient pointed at the fixture, so the
// mint path exercises the SDK client, the HTTP transport and the logical
// Write/Read seam rather than a stub of any of them.
// publicKeyPEM returns the fixture's RSA public key as an SPKI PEM block,
// matching the shape provision.ReadPubKeyFromValkey caches and
// jwt.ParseRSAPublicKeyFromPEM consumes (TKT-289b).
func (f *transitSignFixture) publicKeyPEM() []byte {
	pemBytes, err := x509.MarshalPKIXPublicKey(&f.key.PublicKey)
	if err != nil {
		panic(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pemBytes})
}

func (f *transitSignFixture) client(t *testing.T) *openbao.TransitClient {
	t.Helper()
	c, err := openbao.NewTransitClient(openbao.TransitClientConfig{
		Addr:    f.srv.URL,
		Token:   "test-token",
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewTransitClient: %v", err)
	}
	return c
}

// TestMintTransitSignPathMapsKidToDeclaredKey pins the kid → Transit key table:
// each credential kid resolves to the transit/sign/<declared key> path, and
// every kid outside the table is REFUSED. The last two cases are the defect
// this table replaced — the old shape derived the path from the kid string, so
// an unknown kid became "<kid>/sign" (never a Transit endpoint) and the
// bootstrap kid became "bootstrap-phase1-hs256/sign".
func TestMintTransitSignPathMapsKidToDeclaredKey(t *testing.T) {
	cases := []struct {
		kid     string
		want    string
		wantErr bool
	}{
		{DefaultCoreKid, "transit/sign/" + openbao.MintSigningKeyName, false},
		{DefaultBootstrapKid, "transit/sign/" + openbao.MintBootstrapSigningKeyName, false},
		{"", "", true},
		{"unknown-kid", "", true},
		{"transit/foo", "", true},
		{"core/jwt", "", true},
	}
	for _, tc := range cases {
		got, err := mintTransitSignPath(tc.kid)
		if tc.wantErr {
			if err == nil {
				t.Errorf("mintTransitSignPath(%q) = %q, want an error", tc.kid, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("mintTransitSignPath(%q) error: %v", tc.kid, err)
			continue
		}
		if got != tc.want {
			t.Errorf("mintTransitSignPath(%q) = %q, want %q", tc.kid, got, tc.want)
		}
	}
}

// TestMintTransitSignPathPrefixMatchesMount pins the two halves of the path
// contract against drift: the literal prefix equals
// openbao.SignalAssertionMount + "/sign/", and the kid table and the openbao
// key declarations are the SAME set — no kid maps to nothing, and no declared
// mint key is a dead key nothing can sign with.
func TestMintTransitSignPathPrefixMatchesMount(t *testing.T) {
	if want := openbao.SignalAssertionMount + "/sign/"; mintTransitSignPathPrefix != want {
		t.Errorf("mintTransitSignPathPrefix = %q, want %q (the mount constant)", mintTransitSignPathPrefix, want)
	}

	declared := map[string]bool{}
	for _, name := range openbao.MintSigningKeyNames {
		declared[name] = true
	}
	reached := map[string]bool{}
	for _, kid := range []string{DefaultCoreKid, DefaultBootstrapKid} {
		key, err := mintTransitKeyForKid(kid)
		if err != nil {
			t.Fatalf("mintTransitKeyForKid(%q): %v", kid, err)
		}
		if !declared[key] {
			t.Errorf("kid %q maps to key %q, which openbao.MintSigningKeyNames does not declare", kid, key)
		}
		reached[key] = true
	}
	for _, name := range openbao.MintSigningKeyNames {
		if !reached[name] {
			t.Errorf("openbao declares mint key %q, but no kid maps to it", name)
		}
	}
}

// TestMintClaimsTransitSignsViaTransit is the end-to-end proof of the mint
// path: MintCoreJWT → MintClaims → Transit sign → JWS assembly → RS256
// verification with the key's public half.
//
// It asserts the WIRE SHAPES, not just the outcome:
//   - the logical path is transit/sign/core-jwt (the declared key, not a
//     path derived from the kid);
//   - `input` is base64 and decodes to exactly the JWS signing input;
//   - hash_algorithm/signature_algorithm are pinned (sha2-256 + pkcs1v15, i.e.
//     RS256 — NOT Transit's PSS default);
//   - the JWS header is {"alg":"RS256","kid":...};
//   - the third segment is the URL-safe re-encoding of the raw signature bytes
//     (not the "vault:vN:..." envelope, which is not valid JWS);
//   - the token then VALIDATES as RS256 under the public key, and carries the
//     claims that were handed in.
func TestMintClaimsTransitSignsViaTransit(t *testing.T) {
	f := newTransitSignFixture(t)
	sub := uuid.New().String()
	tenant := uuid.New().String()

	raw, err := MintCoreJWT(sub, tenant, []string{string(RoleOrgAdmin)}, MintConfig{
		Issuer:   testMintCoreIssuer,
		Audience: testMintCoreAudience,
		Kid:      DefaultCoreKid,
		Transit:  f.client(t),
	})
	if err != nil {
		t.Fatalf("MintCoreJWT over Transit: %v", err)
	}

	if len(f.requests) != 1 {
		t.Fatalf("transit sign requests = %d, want 1", len(f.requests))
	}
	req := f.requests[0]
	if want := mintTransitSignPathPrefix + openbao.MintSigningKeyName; req.Path != want {
		t.Errorf("sign path = %q, want %q", req.Path, want)
	}
	if got := req.Body["hash_algorithm"]; got != mintTransitHashAlgorithm {
		t.Errorf("hash_algorithm = %v, want %q", got, mintTransitHashAlgorithm)
	}
	if got := req.Body["signature_algorithm"]; got != mintTransitSignatureAlgorithm {
		t.Errorf("signature_algorithm = %v, want %q (PSS is not RS256)", got, mintTransitSignatureAlgorithm)
	}

	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		t.Fatalf("minted token has %d segments, want 3", len(parts))
	}
	if got := string(f.lastRawInput); got != parts[0]+"."+parts[1] {
		t.Errorf("signed input = %q, want the JWS signing input %q", got, parts[0]+"."+parts[1])
	}

	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode JWS header: %v", err)
	}
	var header map[string]interface{}
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		t.Fatalf("unmarshal JWS header: %v", err)
	}
	if header["alg"] != mintTransitJWSAlg {
		t.Errorf("JWS alg = %v, want %q", header["alg"], mintTransitJWSAlg)
	}
	if header["kid"] != DefaultCoreKid {
		t.Errorf("JWS kid = %v, want %q", header["kid"], DefaultCoreKid)
	}
	if strings.Contains(parts[2], "vault") {
		t.Errorf("signature segment = %q, want the raw signature — the vault:vN: envelope is not valid JWS", parts[2])
	}
	if _, err := base64.RawURLEncoding.DecodeString(parts[2]); err != nil {
		t.Errorf("signature segment is not URL-safe base64: %v", err)
	}

	got, err := ValidateClaims(raw, ValidateConfig{
		ExpectedAudience: testMintCoreAudience,
		ExpectedIssuer:   testMintCoreIssuer,
		KeyFunc: func(kid string) (any, error) {
			if kid != DefaultCoreKid {
				return nil, fmt.Errorf("unexpected kid %q", kid)
			}
			return &f.key.PublicKey, nil
		},
	})
	if err != nil {
		t.Fatalf("ValidateClaims on the Transit-minted token: %v", err)
	}
	if got.Subject != sub {
		t.Errorf("sub = %q, want %q", got.Subject, sub)
	}
	if got.TenantID != tenant {
		t.Errorf("tenant_id = %q, want %q", got.TenantID, tenant)
	}
	if len(got.Roles) != 1 || got.Roles[0] != string(RoleOrgAdmin) {
		t.Errorf("roles = %v, want [%q]", got.Roles, RoleOrgAdmin)
	}
}

// TestMintClaimsTransitNeedsNoSymmetricSecret proves the armed path holds no
// HS256 material: a Transit-armed config with NO Secret mints (MintCoreJWT
// resolves a signing secret only on the HS256 path), and the resulting token is
// NOT an HS256 token over the legacy secret — the validator refuses it on the
// HMAC path. That is the "no HS256 residual on the armed mint path" property
// stated as an executable assertion.
func TestMintClaimsTransitNeedsNoSymmetricSecret(t *testing.T) {
	f := newTransitSignFixture(t)
	raw, err := MintCoreJWT(uuid.New().String(), uuid.New().String(), []string{string(RoleOrgAdmin)}, MintConfig{
		Issuer:   testMintCoreIssuer,
		Audience: testMintCoreAudience,
		Kid:      DefaultCoreKid,
		Transit:  f.client(t),
	})
	if err != nil {
		t.Fatalf("MintCoreJWT with a Transit client and no secret: %v", err)
	}
	if _, err := ValidateClaims(raw, ValidateConfig{
		ExpectedAudience: testMintCoreAudience,
		ExpectedIssuer:   testMintCoreIssuer,
		Secret:           []byte(testMintCoreSecret),
	}); err == nil {
		t.Error("a Transit-minted token validated against the HS256 secret — the armed path must not be symmetric")
	}
}

// TestMintClaimsTransitFailsClosed pins every refusal on the armed path. None
// of these may produce a token, and none may fall back to HS256.
func TestMintClaimsTransitFailsClosed(t *testing.T) {
	mintWith := func(t *testing.T, cfg MintConfig) (string, error) {
		t.Helper()
		return MintCoreJWT(uuid.New().String(), uuid.New().String(), []string{string(RoleOrgAdmin)}, cfg)
	}
	baseCfg := func() MintConfig {
		return MintConfig{
			Issuer:   testMintCoreIssuer,
			Audience: testMintCoreAudience,
			Kid:      DefaultCoreKid,
		}
	}

	t.Run("unmapped kid never reaches the wire", func(t *testing.T) {
		f := newTransitSignFixture(t)
		cfg := baseCfg()
		cfg.Kid = "no-such-kid"
		cfg.Transit = f.client(t)
		if tok, err := mintWith(t, cfg); err == nil {
			t.Errorf("mint with an unmapped kid returned a token: %q", tok)
		}
		if len(f.requests) != 0 {
			t.Errorf("transit sign requests = %d, want 0 (the kid must be refused before the wire)", len(f.requests))
		}
	})

	t.Run("transit unreachable", func(t *testing.T) {
		f := newTransitSignFixture(t)
		f.failNext = true
		cfg := baseCfg()
		cfg.Transit = f.client(t)
		if tok, err := mintWith(t, cfg); err == nil {
			t.Errorf("mint against a failing Transit returned a token: %q", tok)
		}
	})

	t.Run("response without a signature", func(t *testing.T) {
		f := newTransitSignFixture(t)
		f.omitSignature = true
		cfg := baseCfg()
		cfg.Transit = f.client(t)
		if tok, err := mintWith(t, cfg); err == nil {
			t.Errorf("mint against a signature-less response returned a token: %q", tok)
		}
	})

	t.Run("signature envelope shapes", func(t *testing.T) {
		for _, override := range []string{
			"not-an-envelope",
			"vault:v1:",
			"vault:v1:!!!not-base64!!!",
			"vault:1:AAAA",
			"AAAA",
		} {
			f := newTransitSignFixture(t)
			f.signatureOverride = override
			cfg := baseCfg()
			cfg.Transit = f.client(t)
			if tok, err := mintWith(t, cfg); err == nil {
				t.Errorf("signature %q was accepted; a non-vault:vN:base64 envelope must fail closed (token %q)", override, tok)
			}
		}
	})
}
