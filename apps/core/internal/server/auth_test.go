package server

import (
	"context"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ---------------------------------------------------------------------
// Fixtures (TKT-070 auth exchange — gRPC surface)
// ---------------------------------------------------------------------

const (
	authTestCoreSecret   = "auth-test-core-secret-rotate-me"
	authTestSignalSecret = "auth-test-signal-secret-rotate-me"
	authTestCoreIssuer   = "csprng-core-test"
	authTestCoreAudience = "csprng-core-test"
	authTestCoreKid      = "core-test-hs256"
	authTestSignalIssuer = "csprng-signal-test"
	authTestSignalKid    = "signal-test-hs256"

	authTestBootstrapSecret   = "auth-test-bootstrap-secret-rotate-me"
	authTestBootstrapAudience = "csprng-bootstrap-test"
	authTestBootstrapKid      = "bootstrap-test-hs256"
)

// testAuthService builds an AuthService with an in-memory
// membership repository. The repo is returned so tests can seed
// tenancy before exercising the exchange.
func testAuthService() (*AuthService, *authz.InMemoryMembershipRepository) {
	repo := authz.NewInMemoryMembershipRepository()
	svc := &AuthService{
		Exchange: authz.ExchangeConfig{
			AllowedIssuers:   []string{authTestSignalIssuer},
			KeyFunc:          authz.KeyFuncForSecrets(map[string][]byte{authTestSignalKid: []byte(authTestSignalSecret)}),
			ExpectedAudience: authTestCoreAudience,
		},
		Mint: authz.MintConfig{
			Issuer:   authTestCoreIssuer,
			Audience: authTestCoreAudience,
			Kid:      authTestCoreKid,
			Secret:   []byte(authTestCoreSecret),
		},
		Validate: authz.ValidateConfig{
			ExpectedAudience: authTestCoreAudience,
			KeyFunc:          authz.KeyFuncForSecrets(map[string][]byte{authTestCoreKid: []byte(authTestCoreSecret)}),
		},
		CoreIssuers: []string{authTestCoreIssuer},
		Repo:        repo,
		Denied:      authz.NewDenylist(),
		Seen:        authz.NewSeenJTIs(),
		Bootstrap: authz.BootstrapConfig{
			Issuer:   authTestCoreIssuer,
			Audience: authTestBootstrapAudience,
			Kid:      authTestBootstrapKid,
			Secret:   []byte(authTestBootstrapSecret),
		},
		BootstrapSessions: authz.NewBootstrapRegistry(),
	}
	return svc, repo
}

// grpcTestServer wraps the fixture authority in the gRPC adapter under
// test — calls go direct (no socket), so these are handler-level tests
// against the mesh-internal surface.
func grpcTestServer(svc *AuthService) *AuthGRPCServer {
	return &AuthGRPCServer{Svc: svc}
}

// mintAuthTestAssertion mints a Signal assertion the fixture trusts.
func mintAuthTestAssertion(t *testing.T, sub, issuer, kid, jti string, expiry time.Time, secret string) string {
	t.Helper()
	raw, err := authz.MintAssertion(authz.AssertionParams{
		Subject:  sub,
		Issuer:   issuer,
		Audience: authTestCoreAudience,
		Kid:      kid,
		JTI:      jti,
		Expiry:   expiry.Unix(),
		IssuedAt: time.Now().Unix(),
		Secret:   []byte(secret),
	})
	require.NoError(t, err)
	return raw
}

func validAuthTestAssertion(t *testing.T, sub string) string {
	t.Helper()
	return mintAuthTestAssertion(t, sub, authTestSignalIssuer, authTestSignalKid, "", time.Now().Add(5*time.Minute), authTestSignalSecret)
}

// grpcCode extracts the canonical code from an RPC error. A nil error
// maps to OK so happy-path callers can assert success uniformly.
func grpcCode(err error) codes.Code {
	if err == nil {
		return codes.OK
	}
	st, _ := status.FromError(err)
	return st.Code()
}

// ---------------------------------------------------------------------
// ExchangeAssertion
// ---------------------------------------------------------------------

// TestExchangeAssertionMintsJWT proves the happy path: a valid Signal
// assertion for a user WITH repo tenancy mints a Core JWT whose
// tenant_id/roles came from the repo (the assertion carries none).
func TestExchangeAssertionMintsJWT(t *testing.T) {
	svc, repo := testAuthService()
	user := uuid.New()
	tenant := uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))

	srv := grpcTestServer(svc)
	assertion := validAuthTestAssertion(t, user.String())
	resp, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: []byte(assertion),
	})
	require.NoError(t, err)
	require.NotEmpty(t, resp.GetToken())
	require.Equal(t, "Bearer", resp.GetTokenType())
	require.Equal(t, int64(authz.InterimAccessTTL.Seconds()), resp.GetExpiresIn())
	require.Equal(t, user.String(), resp.GetSubject())
	require.Equal(t, tenant.String(), resp.GetTenantId(), "tenant_id must be repo-derived (R3)")
	require.Equal(t, []string{string(authz.RoleOrgAdmin)}, resp.GetRoles())

	claims, err := authz.ValidateClaims(string(resp.GetToken()), svc.Validate)
	require.NoError(t, err)
	require.Equal(t, user.String(), claims.Subject)
	require.Equal(t, tenant.String(), claims.TenantID, "tenant_id must be repo-derived (R3)")
	require.Equal(t, []string{string(authz.RoleOrgAdmin)}, claims.Roles)
}

// TestExchangeAssertionB1MintsWithoutTenant proves the B1 exchange:
// a platform admin derives no tenant with the B1 role.
func TestExchangeAssertionB1MintsWithoutTenant(t *testing.T) {
	svc, repo := testAuthService()
	user := uuid.New()
	repo.SeedB1Admin(authz.B1Admin{UserID: user})

	srv := grpcTestServer(svc)
	assertion := validAuthTestAssertion(t, user.String())
	resp, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: []byte(assertion),
	})
	require.NoError(t, err)
	require.Empty(t, resp.GetTenantId())
	require.Equal(t, []string{string(authz.RoleB1PlatformAdmin)}, resp.GetRoles())

	claims, err := authz.ValidateClaims(string(resp.GetToken()), svc.Validate)
	require.NoError(t, err)
	require.Empty(t, claims.TenantID)
	require.Equal(t, []string{string(authz.RoleB1PlatformAdmin)}, claims.Roles)
}

// TestExchangeAssertionRejectsBadAssertions pins every denial to the
// same generic UNAUTHENTICATED: unknown issuer, unknown kid, expired,
// tampered, and — critically — a VALID assertion for a user with no
// membership (exchange-time check). The last case must be
// indistinguishable from a bad assertion (no enumeration). Empty
// material is INVALID_ARGUMENT (transport shape, not a verdict).
func TestExchangeAssertionRejectsBadAssertions(t *testing.T) {
	svc, repo := testAuthService()
	user := uuid.New()
	tenant := uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))

	good := validAuthTestAssertion(t, user.String())
	unknownSub := validAuthTestAssertion(t, uuid.New().String())
	unknownIssuer := mintAuthTestAssertion(t, user.String(), "evil-issuer", authTestSignalKid, "", time.Now().Add(5*time.Minute), authTestSignalSecret)
	unknownKid := mintAuthTestAssertion(t, user.String(), authTestSignalIssuer, "retired-kid", "", time.Now().Add(5*time.Minute), "other-secret")
	expired := mintAuthTestAssertion(t, user.String(), authTestSignalIssuer, authTestSignalKid, "", time.Now().Add(-time.Minute), authTestSignalSecret)
	parts := strings.Split(good, ".")
	parts[2] = parts[2] + "X"
	tampered := strings.Join(parts, ".")

	cases := []struct {
		name      string
		assertion string
		code      codes.Code
	}{
		{"unknown issuer", unknownIssuer, codes.Unauthenticated},
		{"unknown kid", unknownKid, codes.Unauthenticated},
		{"expired", expired, codes.Unauthenticated},
		{"tampered", tampered, codes.Unauthenticated},
		{"no membership (exchange-time)", unknownSub, codes.Unauthenticated},
		{"empty assertion", "", codes.InvalidArgument},
		{"blank assertion", "   ", codes.InvalidArgument},
	}
	errs := map[string]error{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := grpcTestServer(svc)
			_, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
				Assertion: []byte(tc.assertion),
			})
			require.Error(t, err)
			require.Equal(t, tc.code, grpcCode(err))
			errs[tc.name] = err
		})
	}

	// No-enumeration pin: the no-membership denial must equal a
	// bad-assertion denial (same code path, same message).
	require.Equal(t, grpcCode(errs["unknown issuer"]), grpcCode(errs["no membership (exchange-time)"]))
	require.Equal(t, errs["unknown issuer"].Error(), errs["no membership (exchange-time)"].Error(),
		"unknown-issuer and no-membership denials must be indistinguishable")
}

// TestExchangeAssertionRejectsAssertionJTIReuse proves single-use:
// presenting the same jti-bearing assertion twice denies the second
// with the generic UNAUTHENTICATED.
func TestExchangeAssertionRejectsAssertionJTIReuse(t *testing.T) {
	svc, repo := testAuthService()
	user := uuid.New()
	tenant := uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))

	assertion := mintAuthTestAssertion(t, user.String(), authTestSignalIssuer, authTestSignalKid, "replay-jti-1", time.Now().Add(5*time.Minute), authTestSignalSecret)
	srv := grpcTestServer(svc)

	_, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: []byte(assertion),
	})
	require.NoError(t, err)

	_, err = srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: []byte(assertion),
	})
	require.Error(t, err)
	require.Equal(t, codes.Unauthenticated, grpcCode(err), "replayed assertion must deny")
}

// TestExchangeAssertionRequiresService pins the nil-service guard:
// without a backing authority every call fails UNAVAILABLE, never
// with a verdict that could be mistaken for a denial.
func TestExchangeAssertionRequiresService(t *testing.T) {
	var nilSvc *AuthGRPCServer
	_, err := nilSvc.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: []byte("anything"),
	})
	require.Error(t, err)
	require.Equal(t, codes.Unavailable, grpcCode(err))

	_, err = (&AuthGRPCServer{}).RevokeToken(context.Background(), &authv1.RevokeTokenRequest{
		Token: []byte("anything"),
	})
	require.Error(t, err)
	require.Equal(t, codes.Unavailable, grpcCode(err))
}

// ---------------------------------------------------------------------
// RevokeToken + middleware exchange-time denial
// ---------------------------------------------------------------------

// protectedProbeApp wires the JWT middleware on a probe route so tests
// can prove the full exchange → use → revoke → denied cycle end to end.
// The middleware remains the HTTP guard (e.g. /readyz/admin); only the
// auth exchange surface moved to gRPC.
func protectedProbeApp(svc *AuthService) *fiber.App {
	app := fiber.New()
	app.Get("/protected", JWT(JWTConfig{
		Validate:             svc.Validate,
		MembershipRepository: svc.Repo,
		AllowedIssuers:       svc.CoreIssuers,
		Denied:               svc.IsDenied,
	}), func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok"})
	})
	return app
}

// TestRevokeTokenDeniesAtExchangeTime proves the full cycle:
// exchange → use (200) → revoke (revoked:true) → use denied (401) →
// revoke again idempotent (revoked:true).
func TestRevokeTokenDeniesAtExchangeTime(t *testing.T) {
	svc, repo := testAuthService()
	user := uuid.New()
	tenant := uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))

	srv := grpcTestServer(svc)
	assertion := validAuthTestAssertion(t, user.String())
	exchanged, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: []byte(assertion),
	})
	require.NoError(t, err)
	token := string(exchanged.GetToken())

	use := func(tok string) int {
		req := httptest.NewRequest("GET", "/protected", nil)
		req.Header.Set(fiber.HeaderAuthorization, "Bearer "+tok)
		resp, err := protectedProbeApp(svc).Test(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		_, _ = io.ReadAll(resp.Body)
		return resp.StatusCode
	}

	require.Equal(t, 200, use(token), "fresh token must pass middleware")
	require.False(t, svc.IsDenied(token))

	revoked, err := srv.RevokeToken(context.Background(), &authv1.RevokeTokenRequest{
		Token: []byte(token),
	})
	require.NoError(t, err)
	require.True(t, revoked.GetRevoked())

	require.Equal(t, 401, use(token), "revoked token must be denied at exchange time")

	// Idempotent + retry-safe: revoking twice still reports
	// revoked:true (a client retrying after a dropped response
	// must not see a denial). The stickiness proof is the
	// middleware 401 above, not the re-ack.
	revoked, err = srv.RevokeToken(context.Background(), &authv1.RevokeTokenRequest{
		Token: []byte(token),
	})
	require.NoError(t, err)
	require.True(t, revoked.GetRevoked())
	require.Equal(t, 401, use(token), "denial must hold after re-revoke")
}

// TestRevokeTokenRejectsBadTokens pins the revoke denials:
// garbage, wrong-issuer, empty material.
func TestRevokeTokenRejectsBadTokens(t *testing.T) {
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	otherIssuerToken, err := authz.MintClaims(authz.Claims{
		Subject:  uuid.New().String(),
		TenantID: uuid.New().String(),
		Roles:    []string{string(authz.RoleOrgAdmin)},
		Audience: []string{authTestCoreAudience},
		Issuer:   "untrusted-issuer",
		Expiry:   time.Now().Add(time.Hour).Unix(),
		IssuedAt: time.Now().Unix(),
		Kid:      authTestCoreKid,
	}, []byte(authTestCoreSecret))
	require.NoError(t, err)

	cases := []struct {
		name  string
		token string
		code  codes.Code
	}{
		{"garbage", "not.a.jwt", codes.Unauthenticated},
		{"untrusted issuer", otherIssuerToken, codes.Unauthenticated},
		{"empty token", "", codes.InvalidArgument},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := srv.RevokeToken(context.Background(), &authv1.RevokeTokenRequest{
				Token: []byte(tc.token),
			})
			require.Error(t, err)
			require.Equal(t, tc.code, grpcCode(err))
		})
	}
}

// ---------------------------------------------------------------------
// Middleware wiring: allowlist + denylist
// ---------------------------------------------------------------------

// TestMiddlewareIssuerAllowlistRejects proves the middleware's
// allowlist layer: a signature-valid token from an unlisted issuer
// denies with the generic 401, while the listed issuer passes.
func TestMiddlewareIssuerAllowlistRejects(t *testing.T) {
	svc, _ := testAuthService()

	mintWithIssuer := func(iss string) string {
		raw, err := authz.MintClaims(authz.Claims{
			Subject:  uuid.New().String(),
			TenantID: uuid.New().String(),
			Roles:    []string{string(authz.RoleOrgAdmin)},
			Audience: []string{authTestCoreAudience},
			Issuer:   iss,
			Expiry:   time.Now().Add(time.Hour).Unix(),
			IssuedAt: time.Now().Unix(),
			Kid:      authTestCoreKid,
		}, []byte(authTestCoreSecret))
		require.NoError(t, err)
		return raw
	}

	// The fixture Validate has no ExpectedIssuer (allowlist is the
	// single enforcement point, as in production wiring) — prove
	// the allowlist alone carries the decision.
	require.Empty(t, svc.Validate.ExpectedIssuer)

	get := func(token string) int {
		app := fiber.New()
		app.Get("/protected", JWT(JWTConfig{
			Validate:       svc.Validate,
			AllowedIssuers: svc.CoreIssuers,
		}), func(c fiber.Ctx) error {
			return c.JSON(fiber.Map{"status": "ok"})
		})
		req := httptest.NewRequest("GET", "/protected", nil)
		req.Header.Set(fiber.HeaderAuthorization, "Bearer "+token)
		resp, err := app.Test(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		_, _ = io.ReadAll(resp.Body)
		return resp.StatusCode
	}

	require.Equal(t, 200, get(mintWithIssuer(authTestCoreIssuer)))
	require.Equal(t, 401, get(mintWithIssuer("unlisted-issuer")))
}

// TestNewAuthServiceWiringDefaults pins the environment wiring:
// defaults match the authz constants, the Core/Signal authorities
// stay distinct, and the allowlists are fail-closed non-empty.
//
// TKT-138: the Signal-assertion HMAC bytes arrive as the signalKey
// argument (Transit read-back at boot) — NOT via CSPRNG_SIGNAL_SECRET
// / CSPRNG_SIGNAL_HMAC_SECRET, which are no longer read for keying.
// Only the non-secret Signal config (issuers/audience/kid) stays env.
func TestNewAuthServiceWiringDefaults(t *testing.T) {
	t.Setenv("CSPRNG_JWT_ISSUER", "")
	t.Setenv("CSPRNG_JWT_ISSUERS", "")
	t.Setenv("CSPRNG_JWT_AUDIENCE", "")
	t.Setenv("CSPRNG_JWT_KID", "")
	t.Setenv("CSPRNG_JWT_SECRET", "")
	t.Setenv("CSPRNG_SIGNAL_ISSUERS", "")
	t.Setenv("CSPRNG_SIGNAL_AUDIENCE", "")
	t.Setenv("CSPRNG_SIGNAL_KID", "")

	transitKey := []byte("0123456789abcdef0123456789abcdef")
	svc := newAuthService(nil, transitKey)
	require.Equal(t, authz.DefaultCoreIssuer, svc.Mint.Issuer)
	require.Equal(t, authz.DefaultCoreAudience, svc.Mint.Audience)
	require.Equal(t, authz.DefaultCoreKid, svc.Mint.Kid)
	require.Equal(t, []string{authz.DefaultCoreIssuer}, svc.CoreIssuers)
	require.Equal(t, []string{authz.DefaultSignalIssuer}, svc.Exchange.AllowedIssuers)
	require.Equal(t, authz.DefaultCoreAudience, svc.Exchange.ExpectedAudience)
	require.Equal(t, transitKey, svc.Exchange.SignalHMACKey)
	require.NotNil(t, svc.Denied)
	require.NotNil(t, svc.Seen)
	require.Equal(t, authz.InterimAccessTTL, svc.Mint.TTL)

	// Rotation is config-only: extending the allowlists needs no
	// code change.
	t.Setenv("CSPRNG_JWT_ISSUERS", "csprng-core, csprng-core-next")
	t.Setenv("CSPRNG_SIGNAL_ISSUERS", "csprng-signal, csprng-signal-next")
	rotated := newAuthService(nil, transitKey)
	require.Equal(t, []string{"csprng-core", "csprng-core-next"}, rotated.CoreIssuers)
	require.Equal(t, []string{"csprng-signal", "csprng-signal-next"}, rotated.Exchange.AllowedIssuers)
	require.Equal(t, transitKey, rotated.Exchange.SignalHMACKey)
}

// TestNewAuthServiceHonorsTransitKey proves the TKT-138 boot wiring:
// BOTH Exchange secret slots (the HS256 KeyFunc kid entry AND
// SignalHMACKey) verify material minted with the Transit-read bytes,
// and deny material minted with any other key. No env secret is
// consulted.
func TestNewAuthServiceHonorsTransitKey(t *testing.T) {
	t.Setenv("CSPRNG_SIGNAL_ISSUERS", "transit-signal-test")
	t.Setenv("CSPRNG_SIGNAL_AUDIENCE", "transit-aud-test")
	t.Setenv("CSPRNG_SIGNAL_KID", "transit-kid-test")
	// Even if the deprecated env vars are set, they must not key
	// anything (Transit is the single source).
	t.Setenv("CSPRNG_SIGNAL_SECRET", "stale-env-secret-must-be-ignored")
	t.Setenv("CSPRNG_SIGNAL_HMAC_SECRET", "stale-env-hmac-secret-must-be-ignored")

	transitKey := []byte("abcdef0123456789abcdef0123456789")
	otherKey := []byte("00000000000000000000000000000000")
	svc := newAuthService(nil, transitKey)

	// Slot 1 (JWT form): assertion minted under the Transit key +
	// env kid verifies through the KeyFunc slot.
	now := time.Now()
	jwtRaw, err := authz.MintAssertion(authz.AssertionParams{
		Subject:  "user-123",
		Issuer:   "transit-signal-test",
		Audience: "transit-aud-test",
		Kid:      "transit-kid-test",
		Expiry:   now.Add(5 * time.Minute).Unix(),
		IssuedAt: now.Unix(),
		Secret:   transitKey,
	})
	require.NoError(t, err)
	a, err := authz.ValidateAssertion(jwtRaw, svc.Exchange)
	require.NoError(t, err)
	require.Equal(t, "user-123", a.Subject)

	// Slot 1 denies a JWT minted with a different key.
	badJWT, err := authz.MintAssertion(authz.AssertionParams{
		Subject:  "user-123",
		Issuer:   "transit-signal-test",
		Audience: "transit-aud-test",
		Kid:      "transit-kid-test",
		Expiry:   now.Add(5 * time.Minute).Unix(),
		IssuedAt: now.Unix(),
		Secret:   otherKey,
	})
	require.NoError(t, err)
	_, err = authz.ValidateAssertion(badJWT, svc.Exchange)
	require.Error(t, err, "JWT minted with a non-Transit key must deny")

	// Slot 2 (HMAC envelope form): envelope minted under the Transit
	// key verifies through the SignalHMACKey slot.
	envRaw, err := authz.MintSignalEnvelope(authz.SignalEnvelopeParams{
		Sub:      "user-123",
		Issuer:   "transit-signal-test",
		Audience: "transit-aud-test",
		Key:      transitKey,
		Iat:      uint64(now.Unix()),
		Exp:      uint64(now.Add(5 * time.Minute).Unix()),
	})
	require.NoError(t, err)
	ea, err := authz.ValidateAssertionBytes(envRaw, svc.Exchange)
	require.NoError(t, err)
	require.Equal(t, "user-123", ea.Subject)

	// Slot 2 denies an envelope minted with a different key.
	badEnv, err := authz.MintSignalEnvelope(authz.SignalEnvelopeParams{
		Sub:      "user-123",
		Issuer:   "transit-signal-test",
		Audience: "transit-aud-test",
		Key:      otherKey,
		Iat:      uint64(now.Unix()),
		Exp:      uint64(now.Add(5 * time.Minute).Unix()),
	})
	require.NoError(t, err)
	_, err = authz.ValidateAssertionBytes(badEnv, svc.Exchange)
	require.Error(t, err, "envelope minted with a non-Transit key must deny")
}

// TestSplitEnvListPinsParsing pins the env list helper.
func TestSplitEnvListPinsParsing(t *testing.T) {
	require.Nil(t, splitEnvList(""))
	require.Nil(t, splitEnvList("  ,  "))
	require.Equal(t, []string{"a", "b"}, splitEnvList("a,b"))
	require.Equal(t, []string{"a", "b"}, splitEnvList("  a ,  b  "))
}

// TestNoCredentialStringsInServerSources is the P0 operative rule
// for this slice's server surface: no forbidden credential string
// in the exchange service, gRPC adapter, middleware, or wiring
// (structs, logs, errors). The needle is assembled at runtime so
// this test does not trip the repo-wide `rg -i` gate it enforces.
func TestNoCredentialStringsInServerSources(t *testing.T) {
	needle := "pass" + "word" // forbidden server-side string; see above
	for _, name := range []string{"handlers.go", "auth_grpc.go", "record_grpc.go", "middleware.go", "server.go"} {
		raw, err := os.ReadFile(name)
		require.NoError(t, err)
		require.NotContains(t, strings.ToLower(string(raw)), needle, "%s must not contain a forbidden credential string", name)
	}
}
