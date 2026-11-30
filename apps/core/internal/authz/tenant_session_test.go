package authz

import (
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
	testTenantAssertionSecret = "tenant-admin-assertion-test-secret-rotate-me"
	testTenantAssertionKid    = TenantSessionKid
)

func setTenantAssertionEnv(t *testing.T) {
	t.Helper()
	t.Setenv(EnvTenantAdminAssertionSecret, testTenantAssertionSecret)
	t.Setenv(EnvTenantAdminAssertionIssuer, "")
	t.Setenv(EnvTenantAdminAssertionAudience, "")
	t.Setenv(EnvTenantAdminAssertionTTLSeconds, "")
}

// tenantAssertionMint mints a real HS256 assertion for the pinned
// tenant-admin profile, with per-test claim overrides applied to the
// body and the kid carried on the JOSE header.
func tenantAssertionMint(t *testing.T, mutate func(c *tenantJWTClaims)) string {
	t.Helper()
	now := time.Now()
	claims := tenantJWTClaims{
		Subject:    "admin@ggwp.example",
		Purpose:    TenantSessionPurpose,
		Audience:   jwt.ClaimStrings{DefaultTenantSessionAudience},
		Issuer:     DefaultTenantSessionIssuer,
		TenantID:   uuid.NewString(),
		TenantSlug: "ggwp",
		Role:       "b2.org_admin",
		Expiry:     now.Add(2 * time.Minute).Unix(),
		IssuedAt:   now.Unix(),
		JTI:        uuid.NewString(),
	}
	if mutate != nil {
		mutate(&claims)
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tok.Header["kid"] = testTenantAssertionKid
	raw, err := tok.SignedString([]byte(testTenantAssertionSecret))
	if err != nil {
		t.Fatalf("sign tenant assertion: %v", err)
	}
	return raw
}

func expectTenantSessionErr(t *testing.T, err error, want error) {
	t.Helper()
	if err == nil {
		t.Fatalf("want error %v, got nil", want)
	}
	if !errors.Is(err, want) {
		t.Fatalf("want error chain containing %v, got %v", want, err)
	}
}

// ---------------------------------------------------------------------
// Table cases (AC1, AC8) — pinned row names
// ---------------------------------------------------------------------

// TestTenantSessionVerifier_TableCases pins the verifier's accept/deny
// matrix. Rows split into two classes, recorded honestly:
//
//   - Deny rows (wrong issuer/audience/purpose, expired, too-long-lived,
//     missing iat or jti): token-level failures — every one is
//     ErrInvalidTenantSession-tree and maps to codes.Unauthenticated at
//     the gRPC boundary.
//   - Binding rows (WrongTenantSlug, TidMismatch, WrongRole, RevokedAt):
//     WELL-FORMED assertions whose authorization belongs to the gate
//     layer (journeySession's tid/slug echo + the membership read), not
//     to token validation — revocation is a store state, not a claim
//     (TKT-352b decision log, 2026-11-12: TTL horizon only, no registry).
//     The verifier MUST accept these; the gate denies them (see the
//     server-package integration tests pinned to the same names'
//     behavior: Test_GetTenant_GGwpAssertion_CannotReadOtherTenant,
//     Test_GetTenant_TidMismatch_Denied, Test_MembershipRole_NotOrgAdmin_Denied,
//     Test_GetTenant_RevokedMembership_Denied).
func TestTenantSessionVerifier_TableCases(t *testing.T) {
	setTenantAssertionEnv(t)
	other := uuid.New()
	now := time.Now()
	cases := []struct {
		name    string
		mutate  func(c *tenantJWTClaims)
		wantOK  bool
		wantErr error
	}{
		{name: "Fresh", wantOK: true},
		{name: "WrongIssuer", mutate: func(c *tenantJWTClaims) { c.Issuer = "csprng-ops-evil" }, wantErr: errTenantSessionIssuer},
		{name: "WrongAudience", mutate: func(c *tenantJWTClaims) {
			c.Audience = jwt.ClaimStrings{"csprng-bootstrap"}
		}, wantErr: errTenantSessionAudience},
		{name: "WrongPurpose", mutate: func(c *tenantJWTClaims) { c.Purpose = "tenant-bootstrap" }, wantErr: errTenantSessionPurpose},
		{name: "Expired", mutate: func(c *tenantJWTClaims) {
			c.Expiry = now.Add(-2 * time.Minute).Unix()
			c.IssuedAt = now.Add(-3 * time.Minute).Unix()
		}, wantErr: errTenantSessionExpiry},
		{name: "TooLongLived", mutate: func(c *tenantJWTClaims) {
			c.Expiry = now.Add(181 * time.Second).Unix() // exp-iat = 181 > 180 (default clamp)
		}, wantErr: errTenantSessionTTL},
		{name: "MissingIat", mutate: func(c *tenantJWTClaims) { c.IssuedAt = 0 }, wantErr: errTenantSessionIat},
		{name: "MissingJti", mutate: func(c *tenantJWTClaims) { c.JTI = "" }, wantErr: errTenantSessionJTI},
		{name: "WrongTenantSlug", mutate: func(c *tenantJWTClaims) { c.TenantSlug = "other" }, wantOK: true},
		{name: "TidMismatch", mutate: func(c *tenantJWTClaims) { c.TenantID = other.String() }, wantOK: true},
		{name: "WrongRole", mutate: func(c *tenantJWTClaims) { c.Role = "b2.org_member" }, wantOK: true},
		{name: "RevokedAt", wantOK: true}, // revocation is store state; the verifier accepts a well-formed live token
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := tenantAssertionMint(t, tc.mutate)
			sess, err := ValidateTenantSession(raw)
			if tc.wantOK {
				if err != nil {
					t.Fatalf("want accept, got %v", err)
				}
				if sess == nil || sess.JTI == "" || sess.TID == uuid.Nil {
					t.Fatalf("accepted session incomplete: %+v", sess)
				}
				return
			}
			expectTenantSessionErr(t, err, tc.wantErr)
		})
	}
}

// ---------------------------------------------------------------------
// Focused verifier bars (AC1/AC8 detail pins)
// ---------------------------------------------------------------------

func TestTenantSessionVerifier_ExpiredEqualsIssuedAtDenied(t *testing.T) {
	setTenantAssertionEnv(t)
	now := time.Now()
	raw := tenantAssertionMint(t, func(c *tenantJWTClaims) {
		c.IssuedAt = now.Unix()
		c.Expiry = now.Unix()
	})
	_, err := ValidateTenantSession(raw)
	expectTenantSessionErr(t, err, errTenantSessionExpiry)
}

func TestTenantSessionVerifier_SubNotNormalizedDenied(t *testing.T) {
	setTenantAssertionEnv(t)
	raw := tenantAssertionMint(t, func(c *tenantJWTClaims) { c.Subject = "Admin@GGWP.example" })
	_, err := ValidateTenantSession(raw)
	expectTenantSessionErr(t, err, errTenantSessionSubject)
}

func TestTenantSessionVerifier_TidNotUUIDDenied(t *testing.T) {
	setTenantAssertionEnv(t)
	raw := tenantAssertionMint(t, func(c *tenantJWTClaims) { c.TenantID = "ggwp" })
	_, err := ValidateTenantSession(raw)
	expectTenantSessionErr(t, err, errTenantSessionTid)
}

func TestTenantSessionVerifier_UnsetSecretFailsClosed(t *testing.T) {
	t.Setenv(EnvTenantAdminAssertionSecret, "")
	raw := tenantAssertionMint(t, nil)
	if _, err := ValidateTenantSession(raw); err == nil {
		t.Fatal("want fail-closed error with the secret unset, got nil")
	} else if !errors.Is(err, ErrTenantSessionUnavailable) {
		t.Fatalf("want ErrTenantSessionUnavailable tree, got %v", err)
	}
}

func TestTenantSessionVerifier_ForeignIssuerEnvRefused(t *testing.T) {
	t.Setenv(EnvTenantAdminAssertionSecret, testTenantAssertionSecret)
	t.Setenv(EnvTenantAdminAssertionIssuer, "csprng-ops-evil")
	raw := tenantAssertionMint(t, nil)
	if _, err := ValidateTenantSession(raw); err == nil {
		t.Fatal("want fail-closed error with a foreign issuer pin, got nil")
	} else if !errors.Is(err, ErrTenantSessionUnavailable) {
		t.Fatalf("want ErrTenantSessionUnavailable tree, got %v", err)
	}
}

func TestTenantSessionVerifier_TTLOverCeilingEnvRefused(t *testing.T) {
	t.Setenv(EnvTenantAdminAssertionSecret, testTenantAssertionSecret)
	t.Setenv(EnvTenantAdminAssertionTTLSeconds, "301")
	raw := tenantAssertionMint(t, nil)
	if _, err := ValidateTenantSession(raw); err == nil {
		t.Fatal("want fail-closed error with TTL env > 300, got nil")
	} else if !errors.Is(err, ErrTenantSessionUnavailable) {
		t.Fatalf("want ErrTenantSessionUnavailable tree, got %v", err)
	}
}

func TestTenantSessionVerifier_WrongKidDenied(t *testing.T) {
	setTenantAssertionEnv(t)
	now := time.Now()
	claims := tenantJWTClaims{
		Subject:    "admin@ggwp.example",
		Purpose:    TenantSessionPurpose,
		Audience:   jwt.ClaimStrings{DefaultTenantSessionAudience},
		Issuer:     DefaultTenantSessionIssuer,
		TenantID:   uuid.NewString(),
		TenantSlug: "ggwp",
		Role:       "b2.org_admin",
		Expiry:     now.Add(2 * time.Minute).Unix(),
		IssuedAt:   now.Unix(),
		JTI:        uuid.NewString(),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tok.Header["kid"] = "csprng-ops-v0" // foreign kid
	raw, err := tok.SignedString([]byte(testTenantAssertionSecret))
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	_, err = ValidateTenantSession(raw)
	expectTenantSessionErr(t, err, errTenantSessionSig)
}

func TestTenantSessionVerifier_GarbageSignatureDenied(t *testing.T) {
	setTenantAssertionEnv(t)
	raw := tenantAssertionMint(t, nil)
	parts := strings.Split(raw, ".")
	raw = parts[0] + "." + parts[1] + "." + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	_, err := ValidateTenantSession(raw)
	expectTenantSessionErr(t, err, errTenantSessionSig)
}

func TestTenantSessionVerifier_PurposePaddedDenied(t *testing.T) {
	setTenantAssertionEnv(t)
	raw := tenantAssertionMint(t, func(c *tenantJWTClaims) { c.Purpose = " csprng.tenant-admin" })
	_, err := ValidateTenantSession(raw)
	expectTenantSessionErr(t, err, errTenantSessionPurpose)
}

func TestTenantSessionVerifier_AcceptsCustomAudienceFromEnv(t *testing.T) {
	t.Setenv(EnvTenantAdminAssertionSecret, testTenantAssertionSecret)
	t.Setenv(EnvTenantAdminAssertionAudience, "tenant-admin-journey-staging")
	now := time.Now()
	claims := tenantJWTClaims{
		Subject:    "admin@ggwp.example",
		Purpose:    TenantSessionPurpose,
		Audience:   jwt.ClaimStrings{"tenant-admin-journey-staging"},
		Issuer:     DefaultTenantSessionIssuer,
		TenantID:   uuid.NewString(),
		TenantSlug: "ggwp",
		Role:       "b2.org_admin",
		Expiry:     now.Add(2 * time.Minute).Unix(),
		IssuedAt:   now.Unix(),
		JTI:        uuid.NewString(),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tok.Header["kid"] = testTenantAssertionKid
	raw, err := tok.SignedString([]byte(testTenantAssertionSecret))
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := ValidateTenantSession(raw); err != nil {
		t.Fatalf("want accept for the env-pinned audience, got %v", err)
	}
}
