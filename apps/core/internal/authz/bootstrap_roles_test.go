package authz

// TKT-384 — the bootstrap credential's purpose-bound roles claim.
// The mint stamps exactly b1.platform_admin; validation requires a
// non-empty, closed-matrix role set and fails closed otherwise.

import (
	"errors"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func bootstrapClaimsOf(t *testing.T, raw string) bootstrapJWTClaims {
	t.Helper()
	var parsed bootstrapJWTClaims
	keyFunc := func(*jwt.Token) (any, error) { return []byte(testBootstrapSecret), nil }
	if _, err := jwt.ParseWithClaims(raw, &parsed, keyFunc); err != nil {
		t.Fatalf("parse minted bootstrap claims: %v", err)
	}
	return parsed
}

func resignBootstrapClaims(t *testing.T, c bootstrapJWTClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, c)
	tok.Header["kid"] = testBootstrapKid
	raw, err := tok.SignedString([]byte(testBootstrapSecret))
	if err != nil {
		t.Fatalf("resign bootstrap claims: %v", err)
	}
	return raw
}

func TestBootstrapMintStampsAndValidatesB1Role(t *testing.T) {
	raw, _ := mintTestBootstrap(t, uuid.NewString())
	parsed := bootstrapClaimsOf(t, raw)
	if len(parsed.Roles) != 1 || parsed.Roles[0] != string(RoleB1PlatformAdmin) {
		t.Fatalf("roles claim = %v, want [%q]", parsed.Roles, RoleB1PlatformAdmin)
	}

	sess, err := ValidateBootstrapCredential(raw, testBootstrapConfig(), nil)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if len(sess.Roles) != 1 || sess.Roles[0] != RoleB1PlatformAdmin {
		t.Fatalf("session roles = %v, want [%q]", sess.Roles, RoleB1PlatformAdmin)
	}
	ok, _ := Permission(sess.Roles[0], ActTenantProvision)
	if !ok {
		t.Fatal("stamped role must carry the tenant.provision capability")
	}
}

func TestBootstrapValidateRejectsUnknownRole(t *testing.T) {
	raw, _ := mintTestBootstrap(t, uuid.NewString())
	claims := bootstrapClaimsOf(t, raw)
	claims.Roles = []string{"ghost"}
	tampered := resignBootstrapClaims(t, claims)

	_, err := ValidateBootstrapCredential(tampered, testBootstrapConfig(), nil)
	if !errors.Is(err, ErrInvalidBootstrap) {
		t.Fatalf("unknown role validate = %v, want ErrInvalidBootstrap", err)
	}
}

func TestBootstrapValidateRejectsEmptyRoles(t *testing.T) {
	raw, _ := mintTestBootstrap(t, uuid.NewString())
	claims := bootstrapClaimsOf(t, raw)
	claims.Roles = []string{}
	tampered := resignBootstrapClaims(t, claims)

	_, err := ValidateBootstrapCredential(tampered, testBootstrapConfig(), nil)
	if !errors.Is(err, ErrInvalidBootstrap) {
		t.Fatalf("empty roles validate = %v, want ErrInvalidBootstrap", err)
	}
}

func TestBootstrapValidateRejectsMissingRolesClaim(t *testing.T) {
	raw, _ := mintTestBootstrap(t, uuid.NewString())
	var mc jwt.MapClaims
	if _, _, err := jwt.NewParser().ParseUnverified(raw, &mc); err != nil {
		t.Fatalf("parse unverified: %v", err)
	}
	delete(mc, "roles") // legacy token minted before the roles claim landed
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, mc)
	tok.Header["kid"] = testBootstrapKid
	legacy, err := tok.SignedString([]byte(testBootstrapSecret))
	if err != nil {
		t.Fatalf("sign legacy token: %v", err)
	}

	_, err = ValidateBootstrapCredential(legacy, testBootstrapConfig(), nil)
	if !errors.Is(err, ErrInvalidBootstrap) {
		t.Fatalf("missing roles validate = %v, want ErrInvalidBootstrap", err)
	}
}
