package authz

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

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

// TestDeriveTenancyDeterministicAcrossTenants pins the multi-tenant
// rule: the lexicographically smallest tenant wins, roles sorted.
func TestDeriveTenancyDeterministicAcrossTenants(t *testing.T) {
	ctx := context.Background()
	user := uuid.New()
	tenantA := uuid.New()
	tenantB := uuid.New()
	if tenantB.String() < tenantA.String() {
		tenantA, tenantB = tenantB, tenantA
	}
	repo := NewInMemoryMembershipRepository()
	seedMembership(t, repo, user, tenantB, RoleConsumer)
	seedMembership(t, repo, user, tenantA, RoleOrgAdmin)

	tenant, roles, err := DeriveTenancy(ctx, user.String(), repo)
	if err != nil {
		t.Fatalf("DeriveTenancy: %v", err)
	}
	if tenant != tenantA.String() {
		t.Errorf("tenant_id = %q, want smallest %q", tenant, tenantA.String())
	}
	if len(roles) != 1 || roles[0] != string(RoleOrgAdmin) {
		t.Errorf("roles = %v, want OrgAdmin only (tenant A scope)", roles)
	}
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
