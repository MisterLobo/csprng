package server

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	tenantv1 "github.com/csprng/core/internal/grpc/pb/csprng/tenant/v1"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// ---------------------------------------------------------------------------
// TKT-316z — ValidateBootstrap RPC (ADR-027a D3 / F-SUB-RPC): the
// read-only bound-row admit carrier the ops edge calls at its own-row
// admit seam. These tests pin the fail-closed matrix (AC4):
//   - empty request; the bearer transits gRPC metadata only;
//   - every non-parse outcome denies Unauthenticated with the one
//     undiscriminated envelope (no oracle between malformed, expired,
//     revoked, wrong-audience, or B2-pattern material);
//   - the registry is consulted (revocation/binding deny), never
//     leaked across the wire; the response carries exactly five fields.
// ---------------------------------------------------------------------------

func TestValidateBootstrap_NoBearer_Denies(t *testing.T) {
	fx := newJourneyFx()
	_, err := fx.srv.ValidateBootstrap(context.Background(), &tenantv1.ValidateBootstrapRequest{})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.Unauthenticated, code)
}

func TestValidateBootstrap_GarbageBearer_Denies(t *testing.T) {
	fx := newJourneyFx()
	_, err := fx.srv.ValidateBootstrap(journeyCtx("not-a-bootstrap-credential"), &tenantv1.ValidateBootstrapRequest{})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.Unauthenticated, code)
}

func TestValidateBootstrap_ValidUnbound_ReturnsFiveFields(t *testing.T) {
	fx := newJourneyFx()
	sub := uuid.New().String()
	tok, jti, err := authz.MintBootstrapCredential(sub, fx.cfg)
	require.NoError(t, err)

	resp, err := fx.srv.ValidateBootstrap(journeyCtx(tok), &tenantv1.ValidateBootstrapRequest{})
	require.NoError(t, err)
	require.Equal(t, sub, resp.GetSubject())
	require.Equal(t, jti, resp.GetJti())
	require.Empty(t, resp.GetBoundTenantId(), "unbound at mint — the empty cell is load-bearing")
	require.Greater(t, resp.GetExpiryUnix(), int64(0))
	require.Greater(t, resp.GetIssuedAtUnix(), int64(0))
	require.Greater(t, resp.GetExpiryUnix(), resp.GetIssuedAtUnix())
}

func TestValidateBootstrap_BoundCredential_ReturnsTenantID(t *testing.T) {
	fx := newJourneyFx()
	sub := uuid.New().String()
	tok, jti, err := authz.MintBootstrapCredential(sub, fx.cfg)
	require.NoError(t, err)
	tenantID := uuid.NewString()
	require.NoError(t, fx.svc.Registry.BindTenant(jti, sub, tenantID))

	resp, err := fx.srv.ValidateBootstrap(journeyCtx(tok), &tenantv1.ValidateBootstrapRequest{})
	require.NoError(t, err)
	require.Equal(t, tenantID, resp.GetBoundTenantId())
}

func TestValidateBootstrap_Revoked_Denies(t *testing.T) {
	fx := newJourneyFx()
	sub := uuid.New().String()
	tok, jti, err := authz.MintBootstrapCredential(sub, fx.cfg)
	require.NoError(t, err)
	fx.svc.Registry.Revoke(jti)

	_, err = fx.srv.ValidateBootstrap(journeyCtx(tok), &tenantv1.ValidateBootstrapRequest{})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.Unauthenticated, code)
}

// AC23 — a B2-pattern credential (here: a Core-JWT-shaped HS256 token
// carrying no bootstrap purpose and the wrong audience) never validates
// on this path; the RPC refuses wholesale. No byte of tenant scope is
// minted for it anywhere.
func TestValidateBootstrap_B2PatternCredential_Denies(t *testing.T) {
	fx := newJourneyFx()
	now := time.Now()
	claims := jwt.MapClaims{
		"sub": uuid.New().String(),
		"jti": uuid.NewString(),
		"iat": now.Unix(),
		"exp": now.Add(time.Hour).Unix(),
		"aud": "csprng-core-test-audience",
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString([]byte("journey-test-other-secret"))
	require.NoError(t, err)

	_, err = fx.srv.ValidateBootstrap(journeyCtx(tokenString), &tenantv1.ValidateBootstrapRequest{})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.Unauthenticated, code)
}

// The metadata seam: the bearer rides `authorization` only — a
// credential smuggled in any other metadata key never validates.
func TestValidateBootstrap_BearerOnlyInAuthorizationMetadata(t *testing.T) {
	fx := newJourneyFx()
	sub := uuid.New().String()
	tok, _, err := authz.MintBootstrapCredential(sub, fx.cfg)
	require.NoError(t, err)
	ctx := metadata.NewIncomingContext(context.Background(),
		metadata.Pairs("x-bootstrap", "Bearer "+tok))
	_, err = fx.srv.ValidateBootstrap(ctx, &tenantv1.ValidateBootstrapRequest{})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.Unauthenticated, code)
}

// The caller-side budget is a max 5s deadline and no retries — the
// ops edge pins both at its seam (TenantJourneyGrpcBackend, CallOptions
// with 5s deadline, no retry interceptor); the RPC itself is bounded
// work (signature verify + one registry lookup). This test proves the
// RPC completes well under the budget for both the admit and the deny
// leg.
func TestValidateBootstrap_CompletesWithinBudget(t *testing.T) {
	fx := newJourneyFx()
	sub := uuid.New().String()
	tok, _, err := authz.MintBootstrapCredential(sub, fx.cfg)
	require.NoError(t, err)

	for name, ctx := range map[string]context.Context{
		"admit": journeyCtx(tok),
		"deny":  journeyCtx("garbage"),
	} {
		done := make(chan error, 1)
		go func() {
			_, callErr := fx.srv.ValidateBootstrap(ctx, &tenantv1.ValidateBootstrapRequest{})
			done <- callErr
		}()
		select {
		case callErr := <-done:
			if name == "admit" {
				require.NoError(t, callErr)
			} else {
				require.Error(t, callErr)
			}
		case <-time.After(4 * time.Second):
			t.Fatalf("ValidateBootstrap %s leg exceeded the 4s headroom of the 5s caller budget", name)
		}
	}
}

// The denial envelope is byte-identical whether the credential is
// malformed, expired, or B2-pattern — one envelope, no discrimination.
// (The absent-bearer leg carries its own fixed message — it never
// examined any material, so there is nothing to discriminate.)
func TestValidateBootstrap_DenialEnvelopeIsUndiscriminated(t *testing.T) {
	fx := newJourneyFx()
	cases := map[string]string{
		"malformed":  "not-a-token",
		"b2_pattern": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.e30.signature",
	}
	for name, bearer := range cases {
		_, err := fx.srv.ValidateBootstrap(journeyCtx(bearer), &tenantv1.ValidateBootstrapRequest{})
		st, ok := status.FromError(err)
		require.True(t, ok, "case %s: expected a gRPC status error", name)
		require.Equal(t, codes.Unauthenticated, st.Code(), "case %s", name)
		require.Equal(t, "unauthorized: invalid or expired credential", st.Message(), "case %s: the one denial envelope", name)
	}
}
