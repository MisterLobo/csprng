package authz

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// ---------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------

const (
	testBootstrapSecret   = "bootstrap-test-secret-rotate-me"
	testBootstrapIssuer   = "csprng-core-test"
	testBootstrapAudience = "csprng-bootstrap-test"
	testBootstrapKid      = "bootstrap-test-hs256"
)

func testBootstrapConfig() BootstrapConfig {
	return BootstrapConfig{
		Issuer:   testBootstrapIssuer,
		Audience: testBootstrapAudience,
		Kid:      testBootstrapKid,
		Secret:   []byte(testBootstrapSecret),
	}
}

func mintTestBootstrap(t *testing.T, sub string) (token, jti string) {
	t.Helper()
	raw, jti, err := MintBootstrapCredential(sub, testBootstrapConfig())
	if err != nil {
		t.Fatalf("MintBootstrapCredential: %v", err)
	}
	if jti == "" {
		t.Fatal("MintBootstrapCredential returned empty jti")
	}
	return raw, jti
}

// ---------------------------------------------------------------------
// Mint shape
// ---------------------------------------------------------------------

// TestMintBootstrapShape pins the credential profile: purpose,
// dedicated aud, jti presence, and the exp-iat window equal to the
// named TTL constant (never an inline literal).
func TestMintBootstrapShape(t *testing.T) {
	sub := uuid.New().String()
	cfg := testBootstrapConfig()
	raw, jti, err := MintBootstrapCredential(sub, cfg)
	if err != nil {
		t.Fatalf("MintBootstrapCredential: %v", err)
	}

	sess, err := ValidateBootstrapCredential(raw, cfg, nil)
	if err != nil {
		t.Fatalf("ValidateBootstrapCredential: %v", err)
	}
	if sess.Subject != sub {
		t.Errorf("sub = %q, want %q", sess.Subject, sub)
	}
	if sess.JTI != jti {
		t.Errorf("jti = %q, want %q", sess.JTI, jti)
	}
	if sess.BoundTenantID != "" {
		t.Errorf("bound tenant = %q, want empty (unbound at mint)", sess.BoundTenantID)
	}
	if sess.Expiry-sess.IssuedAt != int64(BootstrapSessionTTL.Seconds()) {
		t.Errorf("exp-iat = %d, want BootstrapSessionTTL %d",
			sess.Expiry-sess.IssuedAt, int64(BootstrapSessionTTL.Seconds()))
	}

	// Purpose + dedicated aud are visible on the parsed envelope
	// (the structural separators from Core JWTs). Parse with
	// signature verification but no claim enforcement so the
	// raw profile is observable.
	var parsed bootstrapJWTClaims
	keyFunc := func(t *jwt.Token) (any, error) { return []byte(testBootstrapSecret), nil }
	if _, err := jwt.ParseWithClaims(raw, &parsed, keyFunc); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.Purpose != BootstrapPurposeTenantBootstrap {
		t.Errorf("purpose = %q, want %q", parsed.Purpose, BootstrapPurposeTenantBootstrap)
	}
	if len(parsed.Audience) != 1 || parsed.Audience[0] != testBootstrapAudience {
		t.Errorf("aud = %v, want [%q]", parsed.Audience, testBootstrapAudience)
	}
	if parsed.Audience[0] == DefaultCoreAudience {
		t.Errorf("aud %q must be distinct from the Core aud", parsed.Audience[0])
	}
}

// TestMintBootstrapRejectsBadSub pins the shape-only mint's input
// gate: empty and non-UUID subs fail (the stable-opaque-sub
// contract the middleware relies on).
func TestMintBootstrapRejectsBadSub(t *testing.T) {
	for _, sub := range []string{"", "not-a-uuid", "alice@example.com"} {
		if _, _, err := MintBootstrapCredential(sub, testBootstrapConfig()); err == nil {
			t.Errorf("MintBootstrapCredential(%q) = nil error, want denial", sub)
		}
	}
}

// ---------------------------------------------------------------------
// Dedicated validation path + cross-denial (no privilege promotion)
// ---------------------------------------------------------------------

// TestValidateBootstrapAcceptsDedicatedPath proves the dedicated
// path accepts a minted credential and surfaces sub + jti.
func TestValidateBootstrapAcceptsDedicatedPath(t *testing.T) {
	sub := uuid.New().String()
	raw, jti := mintTestBootstrap(t, sub)
	reg := NewBootstrapRegistry()
	reg.Track(jti, sub, time.Now().Add(BootstrapSessionTTL).Unix())

	sess, err := ValidateBootstrapCredential(raw, testBootstrapConfig(), reg)
	if err != nil {
		t.Fatalf("ValidateBootstrapCredential: %v", err)
	}
	if sess.Subject != sub || sess.JTI != jti {
		t.Errorf("session = %+v, want sub %q jti %q", sess, sub, jti)
	}
}

// TestBootstrapDeniedByCorePaths proves no privilege promotion:
// the bootstrap credential is denied by BOTH legacy paths —
// ValidateClaims (aud mismatch + missing roles) and DeriveTenancy
// (the membership-less sub has no tenancy) — so it can never act
// as a Core JWT or derive tenant scope.
func TestBootstrapDeniedByCorePaths(t *testing.T) {
	sub := uuid.New().String()
	raw, _ := mintTestBootstrap(t, sub)

	if _, err := ValidateClaims(raw, testValidateConfig()); !errors.Is(err, ErrInvalidClaims) {
		t.Errorf("ValidateClaims(bootstrap) = %v, want ErrInvalidClaims", err)
	}

	repo := NewInMemoryMembershipRepository()
	if _, _, err := DeriveTenancy(context.Background(), sub, repo); !errors.Is(err, ErrNoTenancy) {
		t.Errorf("DeriveTenancy(membership-less sub) = %v, want ErrNoTenancy", err)
	}
}

// TestCoreJWTDeniedByBootstrapPath proves the reverse separation:
// a full Core JWT (no purpose) is denied on the dedicated path,
// so tenant-scoped tokens cannot pass as bootstrap credentials.
func TestCoreJWTDeniedByBootstrapPath(t *testing.T) {
	sub := uuid.New().String()
	tenant := uuid.New().String()
	coreRaw, err := MintCoreJWT(sub, tenant, []string{string(RoleOrgAdmin)}, testMintConfig())
	if err != nil {
		t.Fatalf("MintCoreJWT: %v", err)
	}
	// A Core JWT parses against the bootstrap issuer/aud only if
	// misconfigured — use a config trusting the Core profile to
	// isolate the purpose check.
	coreCfg := BootstrapConfig{
		Issuer:   testMintCoreIssuer,
		Audience: testMintCoreAudience,
		Kid:      testMintCoreKid,
		Secret:   []byte(testMintCoreSecret),
	}
	if _, err := ValidateBootstrapCredential(coreRaw, coreCfg, nil); !errors.Is(err, ErrInvalidBootstrap) {
		t.Errorf("ValidateBootstrapCredential(core JWT) = %v, want ErrInvalidBootstrap", err)
	}
}

// TestValidateBootstrapDeniesTampered pins signature-first
// denial: flipping a payload byte denies without a semantic
// verdict.
func TestValidateBootstrapDeniesTampered(t *testing.T) {
	raw, _ := mintTestBootstrap(t, uuid.New().String())
	parts := strings.Split(raw, ".")
	parts[1] += "X"
	tampered := strings.Join(parts, ".")
	if _, err := ValidateBootstrapCredential(tampered, testBootstrapConfig(), nil); !errors.Is(err, ErrInvalidBootstrap) {
		t.Errorf("ValidateBootstrapCredential(tampered) = %v, want ErrInvalidBootstrap", err)
	}
}

// ---------------------------------------------------------------------
// jti single-use + tenant binding
// ---------------------------------------------------------------------

// TestBootstrapBindSingleUse proves one token binds at most one
// wizard row: first bind ok, same-tenant re-bind idempotent
// (create replay), different-tenant bind denied.
func TestBootstrapBindSingleUse(t *testing.T) {
	sub := uuid.New().String()
	raw, jti := mintTestBootstrap(t, sub)
	reg := NewBootstrapRegistry()

	sess, err := ValidateBootstrapCredential(raw, testBootstrapConfig(), reg)
	if err != nil {
		t.Fatalf("validate before bind: %v", err)
	}
	if sess.BoundTenantID != "" {
		t.Fatalf("bound before bind = %q, want empty", sess.BoundTenantID)
	}

	tenantA := uuid.New().String()
	tenantB := uuid.New().String()
	if err := reg.BindTenant(jti, sub, tenantA); err != nil {
		t.Fatalf("BindTenant(first): %v", err)
	}
	if err := reg.BindTenant(jti, sub, tenantA); err != nil {
		t.Fatalf("BindTenant(same tenant replay): %v", err)
	}
	if err := reg.BindTenant(jti, sub, tenantB); !errors.Is(err, ErrBootstrapBoundElsewhere) {
		t.Fatalf("BindTenant(different tenant) = %v, want ErrBootstrapBoundElsewhere", err)
	}

	// The dedicated path now surfaces the binding so journey
	// handlers can scope acceptance to the own row.
	sess, err = ValidateBootstrapCredential(raw, testBootstrapConfig(), reg)
	if err != nil {
		t.Fatalf("validate after bind: %v", err)
	}
	if sess.BoundTenantID != tenantA {
		t.Errorf("bound tenant = %q, want %q", sess.BoundTenantID, tenantA)
	}
}

// ---------------------------------------------------------------------
// Revocation at SeedOrgAdmin seed
// ---------------------------------------------------------------------

// TestBootstrapRevokeSubjectAtSeed proves the provisioning-
// completion hook: revoking the subject denies every session for
// that sub — tracked and untracked (restart-cover) alike — while
// other subjects stay valid.
func TestBootstrapRevokeSubjectAtSeed(t *testing.T) {
	cfg := testBootstrapConfig()
	reg := NewBootstrapRegistry()

	sub := uuid.New().String()
	raw, jti := mintTestBootstrap(t, sub)
	reg.Track(jti, sub, time.Now().Add(BootstrapSessionTTL).Unix())

	other := uuid.New().String()
	otherRaw, otherJTI := mintTestBootstrap(t, other)
	reg.Track(otherJTI, other, time.Now().Add(BootstrapSessionTTL).Unix())

	// Pre-seed: both validate.
	if _, err := ValidateBootstrapCredential(raw, cfg, reg); err != nil {
		t.Fatalf("pre-seed validate: %v", err)
	}

	// SeedOrgAdmin lands → revoke the creator's bootstrap window.
	reg.RevokeSubject(sub)

	if _, err := ValidateBootstrapCredential(raw, cfg, reg); !errors.Is(err, ErrBootstrapRevoked) {
		t.Errorf("post-seed validate = %v, want ErrBootstrapRevoked", err)
	}
	if _, err := ValidateBootstrapCredential(otherRaw, cfg, reg); err != nil {
		t.Errorf("other subject post-seed validate = %v, want nil", err)
	}
}

// TestBootstrapRevokeSubjectCoversUntracked proves the restart
// cover: a session minted before a registry restart (unknown jti)
// still denies after the subject revocation when its iat predates
// the revocation.
func TestBootstrapRevokeSubjectCoversUntracked(t *testing.T) {
	cfg := testBootstrapConfig()
	sub := uuid.New().String()
	raw, _ := mintTestBootstrap(t, sub)

	reg := NewBootstrapRegistry() // fresh: knows no jtis
	reg.RevokeSubject(sub)

	if _, err := ValidateBootstrapCredential(raw, cfg, reg); !errors.Is(err, ErrBootstrapRevoked) {
		t.Errorf("untracked post-revocation validate = %v, want ErrBootstrapRevoked", err)
	}
}

// TestBootstrapRevokeSingleJTI proves per-credential revoke: one
// revoked jti denies while a sibling session for the same sub
// (e.g. a second registration completion) stays valid.
func TestBootstrapRevokeSingleJTI(t *testing.T) {
	cfg := testBootstrapConfig()
	reg := NewBootstrapRegistry()
	sub := uuid.New().String()

	rawA, jtiA := mintTestBootstrap(t, sub)
	rawB, jtiB := mintTestBootstrap(t, sub)
	reg.Track(jtiA, sub, time.Now().Add(BootstrapSessionTTL).Unix())
	reg.Track(jtiB, sub, time.Now().Add(BootstrapSessionTTL).Unix())

	reg.Revoke(jtiA)
	if _, err := ValidateBootstrapCredential(rawA, cfg, reg); !errors.Is(err, ErrBootstrapRevoked) {
		t.Errorf("revoked jti validate = %v, want ErrBootstrapRevoked", err)
	}
	if _, err := ValidateBootstrapCredential(rawB, cfg, reg); err != nil {
		t.Errorf("sibling jti validate = %v, want nil", err)
	}
}
