package authz

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TKT-293j AC3 — the service-identity mint seam. MintServiceIdentity
// is a thin wrapper over MintCoreJWT: it forces the configured
// service issuer and inherits the landed signing/TTL discipline.

// serviceIssuerForTest is a test-only identity name; the function
// must carry whatever issuer the caller passes, so this value is
// chosen by the test and asserted verbatim on the minted token.
const serviceIssuerForTest = "test-service-identity-issuer"

func TestMintServiceIdentityOverridesIssuer(t *testing.T) {
	cfg := testMintConfig()
	tok, err := MintServiceIdentity("gateway-subject", "tenant-1", []string{string(RoleProvider)}, serviceIssuerForTest, cfg)
	if err != nil {
		t.Fatalf("MintServiceIdentity: %v", err)
	}
	// Validate with the SAME validator the user path uses, minus the
	// issuer pin (the service issuer is on the service allowlist, not
	// the Core one) — the token must verify under the same key.
	vc := testValidateConfig()
	vc.ExpectedIssuer = ""
	claims, err := ValidateClaims(tok, vc)
	if err != nil {
		t.Fatalf("ValidateClaims: %v", err)
	}
	if claims.Issuer != serviceIssuerForTest {
		t.Errorf("iss = %q, want %q (the configured service issuer, not the Core issuer)", claims.Issuer, serviceIssuerForTest)
	}
	if claims.Issuer == testMintCoreIssuer {
		t.Error("service token carries the user-JWT issuer — the identity would pass the wrong allowlist")
	}
	if claims.Subject != "gateway-subject" || claims.TenantID != "tenant-1" {
		t.Errorf("sub/tenant = %q/%q, want gateway-subject/tenant-1", claims.Subject, claims.TenantID)
	}
	if len(claims.Roles) != 1 || claims.Roles[0] != string(RoleProvider) {
		t.Errorf("roles = %v, want [c.provider]", claims.Roles)
	}
	// TTL discipline is inherited: exp − iat is the configured TTL.
	if got := claims.Expiry - claims.IssuedAt; got != int64(InterimAccessTTL/time.Second) {
		t.Errorf("TTL = %d, want %d (InterimAccessTTL, inherited from MintCoreJWT)", got, int64(InterimAccessTTL/time.Second))
	}
}

func TestMintServiceIdentityEmptyIssuerFailsClosed(t *testing.T) {
	_, err := MintServiceIdentity("gateway-subject", "tenant-1", []string{string(RoleProvider)}, "", testMintConfig())
	if err == nil {
		t.Fatal("empty issuer minted a token — must fail closed, never fall back to the Core issuer")
	}
	_, err = MintServiceIdentity("gateway-subject", "tenant-1", []string{string(RoleProvider)}, "   ", testMintConfig())
	if err == nil {
		t.Fatal("whitespace issuer minted a token — must fail closed")
	}
}

func TestMintServiceIdentityInheritsMintValidation(t *testing.T) {
	// The wrapper must not bypass MintCoreJWT's shape rules: no sub
	// and no signing key still fail.
	if _, err := MintServiceIdentity("", "tenant-1", []string{string(RoleProvider)}, serviceIssuerForTest, testMintConfig()); err == nil {
		t.Error("empty sub minted a token")
	}
	cfg := testMintConfig()
	cfg.Secret = nil
	if _, err := MintServiceIdentity("gateway-subject", "tenant-1", []string{string(RoleProvider)}, serviceIssuerForTest, cfg); err == nil {
		t.Error("missing signing key minted a token")
	}
	if _, err := MintServiceIdentity("gateway-subject", "", []string{string(RoleProvider)}, serviceIssuerForTest, testMintConfig()); err == nil {
		t.Error("non-B1 role without tenant minted a token")
	}
}

// TestMintServiceIdentityNoLiteralInSource pins the §2 rule that no
// identity string is hardcoded in the mint seam: the only issuer the
// wrapper knows is the parameter. Any occurrence of the mesh identity
// spelling inside this package's non-test source is drift.
func TestMintServiceIdentityNoLiteralInSource(t *testing.T) {
	for _, file := range []string{"mint.go"} {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if strings.Contains(string(body), "spiffe://mesh/gateway") {
			t.Errorf("%s contains a hardcoded identity literal", file)
		}
	}
}
