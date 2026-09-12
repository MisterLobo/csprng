package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------
// Fixtures (TKT-070 Phase 1 exchange endpoints)
// ---------------------------------------------------------------------

const (
	authTestCoreSecret   = "auth-test-core-secret-rotate-me"
	authTestSignalSecret = "auth-test-signal-secret-rotate-me"
	authTestCoreIssuer   = "csprng-core-test"
	authTestCoreAudience = "csprng-core-test"
	authTestCoreKid      = "core-test-hs256"
	authTestSignalIssuer = "csprng-signal-test"
	authTestSignalKid    = "signal-test-hs256"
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
	}
	return svc, repo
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

// doPost issues a POST with a JSON body against the test app.
func doPost(app *fiber.App, path, body string) (int, []byte, error) {
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, respBody, nil
}

// authTestApp wires the validate/revoke routes plus a JWT-guarded
// probe so tests can prove the full mint → use → revoke → denied
// cycle through one app.
func authTestApp(svc *AuthService) *fiber.App {
	app := fiber.New()
	app.Post("/api/v1/auth/validate", svc.HandleValidate)
	app.Post("/api/v1/auth/revoke", svc.HandleRevoke)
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

// ---------------------------------------------------------------------
// POST /api/v1/auth/validate
// ---------------------------------------------------------------------

// TestValidateEndpointMintsJWT proves the happy path: a valid Signal
// assertion for a user WITH repo tenancy mints a Core JWT whose
// tenant_id/roles came from the repo (the assertion carries none).
func TestValidateEndpointMintsJWT(t *testing.T) {
	svc, repo := testAuthService()
	user := uuid.New()
	tenant := uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))

	app := authTestApp(svc)
	assertion := validAuthTestAssertion(t, user.String())
	status, body, err := doPost(app, "/api/v1/auth/validate", `{"assertion": "`+assertion+`"}`)
	require.NoError(t, err)
	require.Equal(t, 200, status, "body: %s", string(body))

	var got struct {
		Token     string `json:"token"`
		TokenType string `json:"token_type"`
		ExpiresIn int64  `json:"expires_in"`
	}
	require.NoError(t, json.Unmarshal(body, &got))
	require.NotEmpty(t, got.Token)
	require.Equal(t, "Bearer", got.TokenType)
	require.Equal(t, int64(authz.InterimAccessTTL.Seconds()), got.ExpiresIn)

	claims, err := authz.ValidateClaims(got.Token, svc.Validate)
	require.NoError(t, err)
	require.Equal(t, user.String(), claims.Subject)
	require.Equal(t, tenant.String(), claims.TenantID, "tenant_id must be repo-derived (R3)")
	require.Equal(t, []string{string(authz.RoleOrgAdmin)}, claims.Roles)
}

// TestValidateEndpointB1MintsWithoutTenant proves the B1 exchange:
// a platform admin derives no tenant with the B1 role.
func TestValidateEndpointB1MintsWithoutTenant(t *testing.T) {
	svc, repo := testAuthService()
	user := uuid.New()
	repo.SeedB1Admin(authz.B1Admin{UserID: user})

	app := authTestApp(svc)
	assertion := validAuthTestAssertion(t, user.String())
	status, body, err := doPost(app, "/api/v1/auth/validate", `{"assertion": "`+assertion+`"}`)
	require.NoError(t, err)
	require.Equal(t, 200, status, "body: %s", string(body))

	var got struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal(body, &got))
	claims, err := authz.ValidateClaims(got.Token, svc.Validate)
	require.NoError(t, err)
	require.Empty(t, claims.TenantID)
	require.Equal(t, []string{string(authz.RoleB1PlatformAdmin)}, claims.Roles)
}

// TestValidateEndpointRejectsBadAssertions pins every denial to the
// same generic 401 body: unknown issuer, unknown kid, expired,
// tampered, and — critically — a VALID assertion for a user with no
// membership (exchange-time check). The last case must be
// indistinguishable from a bad assertion (no enumeration).
func TestValidateEndpointRejectsBadAssertions(t *testing.T) {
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
		name string
		body string
		code int
	}{
		{"unknown issuer", `{"assertion": "` + unknownIssuer + `"}`, 401},
		{"unknown kid", `{"assertion": "` + unknownKid + `"}`, 401},
		{"expired", `{"assertion": "` + expired + `"}`, 401},
		{"tampered", `{"assertion": "` + tampered + `"}`, 401},
		{"no membership (exchange-time)", `{"assertion": "` + unknownSub + `"}`, 401},
		{"missing field", `{}`, 400},
		{"blank assertion", `{"assertion": "  "}`, 400},
		{"malformed json", `{not json`, 400},
	}
	var bodies []string
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := authTestApp(svc)
			status, body, err := doPost(app, "/api/v1/auth/validate", tc.body)
			require.NoError(t, err)
			require.Equal(t, tc.code, status, "body: %s", string(body))
			bodies = append(bodies, string(body))
		})
	}

	// No-enumeration pin: the no-membership 401 body must equal a
	// bad-assertion 401 body (same code path, same shape).
	require.Equal(t, bodies[0], bodies[4], "unknown-issuer and no-membership denials must be indistinguishable")
}

// TestValidateEndpointRejectsAssertionJTIReuse proves single-use:
// presenting the same jti-bearing assertion twice denies the second
// with the generic 401.
func TestValidateEndpointRejectsAssertionJTIReuse(t *testing.T) {
	svc, repo := testAuthService()
	user := uuid.New()
	tenant := uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))

	assertion := mintAuthTestAssertion(t, user.String(), authTestSignalIssuer, authTestSignalKid, "replay-jti-1", time.Now().Add(5*time.Minute), authTestSignalSecret)
	app := authTestApp(svc)

	status, _, err := doPost(app, "/api/v1/auth/validate", `{"assertion": "`+assertion+`"}`)
	require.NoError(t, err)
	require.Equal(t, 200, status)

	status, body, err := doPost(app, "/api/v1/auth/validate", `{"assertion": "`+assertion+`"}`)
	require.NoError(t, err)
	require.Equal(t, 401, status, "replayed assertion must deny: %s", string(body))
}

// ---------------------------------------------------------------------
// POST /api/v1/auth/revoke + middleware exchange-time denial
// ---------------------------------------------------------------------

// TestRevokeEndpointDeniesAtExchangeTime proves the full cycle:
// validate → use (200) → revoke (200) → use denied (401) → revoke
// again idempotent (200).
func TestRevokeEndpointDeniesAtExchangeTime(t *testing.T) {
	svc, repo := testAuthService()
	user := uuid.New()
	tenant := uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))

	app := authTestApp(svc)
	assertion := validAuthTestAssertion(t, user.String())
	status, body, err := doPost(app, "/api/v1/auth/validate", `{"assertion": "`+assertion+`"}`)
	require.NoError(t, err)
	require.Equal(t, 200, status)

	var minted struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal(body, &minted))

	use := func(token string) int {
		req := httptest.NewRequest("GET", "/protected", nil)
		req.Header.Set(fiber.HeaderAuthorization, "Bearer "+token)
		resp, err := app.Test(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		_, _ = io.ReadAll(resp.Body)
		return resp.StatusCode
	}

	require.Equal(t, 200, use(minted.Token), "fresh token must pass middleware")

	status, body, err = doPost(app, "/api/v1/auth/revoke", `{"token": "`+minted.Token+`"}`)
	require.NoError(t, err)
	require.Equal(t, 200, status, "body: %s", string(body))
	require.Contains(t, string(body), `"revoked":true`)

	require.Equal(t, 401, use(minted.Token), "revoked token must be denied at exchange time")

	// Idempotent + retry-safe: revoking twice still reports
	// revoked:true (a client retrying after a dropped response
	// must not see 401). The stickiness proof is the middleware
	// 401 above, not the re-ack.
	status, body, err = doPost(app, "/api/v1/auth/revoke", `{"token": "`+minted.Token+`"}`)
	require.NoError(t, err)
	require.Equal(t, 200, status, "revoke must be idempotent: %s", string(body))
	require.Contains(t, string(body), `"revoked":true`)
	require.Equal(t, 401, use(minted.Token), "denial must hold after re-revoke")
}

// TestRevokeEndpointRejectsBadTokens pins the revoke denials:
// garbage, wrong-issuer, missing field, malformed JSON.
func TestRevokeEndpointRejectsBadTokens(t *testing.T) {
	svc, _ := testAuthService()
	app := authTestApp(svc)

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
		name string
		body string
		code int
	}{
		{"garbage", `{"token": "not.a.jwt"}`, 401},
		{"untrusted issuer", `{"token": "` + otherIssuerToken + `"}`, 401},
		{"missing field", `{}`, 400},
		{"malformed json", `{oops`, 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body, err := doPost(app, "/api/v1/auth/revoke", tc.body)
			require.NoError(t, err)
			require.Equal(t, tc.code, status, "body: %s", string(body))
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
// defaults match the authz constants, the Core/Signal secrets
// differ, and the allowlists are fail-closed non-empty.
func TestNewAuthServiceWiringDefaults(t *testing.T) {
	t.Setenv("CSPRNG_JWT_ISSUER", "")
	t.Setenv("CSPRNG_JWT_ISSUERS", "")
	t.Setenv("CSPRNG_JWT_AUDIENCE", "")
	t.Setenv("CSPRNG_JWT_KID", "")
	t.Setenv("CSPRNG_JWT_SECRET", "")
	t.Setenv("CSPRNG_SIGNAL_ISSUERS", "")
	t.Setenv("CSPRNG_SIGNAL_AUDIENCE", "")
	t.Setenv("CSPRNG_SIGNAL_KID", "")
	t.Setenv("CSPRNG_SIGNAL_SECRET", "")

	svc := newAuthService(nil)
	require.Equal(t, authz.DefaultCoreIssuer, svc.Mint.Issuer)
	require.Equal(t, authz.DefaultCoreAudience, svc.Mint.Audience)
	require.Equal(t, authz.DefaultCoreKid, svc.Mint.Kid)
	require.Equal(t, []string{authz.DefaultCoreIssuer}, svc.CoreIssuers)
	require.Equal(t, []string{authz.DefaultSignalIssuer}, svc.Exchange.AllowedIssuers)
	require.Equal(t, authz.DefaultCoreAudience, svc.Exchange.ExpectedAudience)
	require.NotNil(t, svc.Denied)
	require.NotNil(t, svc.Seen)
	require.Equal(t, authz.InterimAccessTTL, svc.Mint.TTL)

	// Rotation is config-only: extending the allowlists needs no
	// code change.
	t.Setenv("CSPRNG_JWT_ISSUERS", "csprng-core, csprng-core-next")
	t.Setenv("CSPRNG_SIGNAL_ISSUERS", "csprng-signal, csprng-signal-next")
	rotated := newAuthService(nil)
	require.Equal(t, []string{"csprng-core", "csprng-core-next"}, rotated.CoreIssuers)
	require.Equal(t, []string{"csprng-signal", "csprng-signal-next"}, rotated.Exchange.AllowedIssuers)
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
// in the exchange handlers, middleware, or wiring (structs, logs,
// errors). The needle is assembled at runtime so this test does not
// trip the repo-wide `rg -i` gate it enforces.
func TestNoCredentialStringsInServerSources(t *testing.T) {
	needle := "pass" + "word" // forbidden server-side string; see above
	for _, name := range []string{"handlers.go", "middleware.go", "server.go"} {
		raw, err := os.ReadFile(name)
		require.NoError(t, err)
		require.NotContains(t, strings.ToLower(string(raw)), needle, "%s must not contain a forbidden credential string", name)
	}
}
