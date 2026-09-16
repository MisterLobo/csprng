package server

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ---------------------------------------------------------------------------
// TKT-070 Phase 1 follow-up: AuthService on core :50051 (mesh-internal only)
// ---------------------------------------------------------------------------

// AuthGRPCServer implements csprng.auth.v1.AuthService — the Core JWT
// authority's exchange service on core :50051 (mesh-internal, mTLS via
// the service mesh; never on the external HTTP probe port per ADR-005).
//
// It is a thin transport adapter: every decision delegates to the
// transport-agnostic logic in apps/core/internal/authz/mint.go
// (ExchangeAssertion for validate+derive+mint, Denylist for revoke) —
// no claim, validation, or tenancy logic lives here. Phase 3 owns the
// Gateway dial of this endpoint; Web never dials Core directly.
//
// Error mapping keeps the no-enumeration contract: every semantic
// denial (unknown issuer, unknown kid, expired, tampered,
// no-membership, jti reuse) is the same UNAUTHENTICATED
// "invalid or expired token" — a probe cannot distinguish causes.
// Raw tokens/assertions are NEVER logged — fingerprints only.
type AuthGRPCServer struct {
	authv1.UnimplementedAuthServiceServer

	// Svc is the shared Core JWT authority (exchange + mint +
	// validate configs, membership repo, denylist, jti tracker).
	// Required — a nil service fails every call.
	Svc *AuthService
}

// grpcAuthDenied is the single generic denial for every invalid
// assertion/token on this surface (no enumeration by cause).
var grpcAuthDenied = status.Error(codes.Unauthenticated, "invalid or expired token")

// ExchangeAssertion validates the Signal assertion bytes in EITHER
// envelope form (canonical HMAC-bytes or interim JWT — see
// authz.ValidateAssertionBytes), rejects assertion `jti` reuse,
// derives tenant_id/roles server-side at exchange time (Repair R3),
// and mints + returns the Core JWT profile v1. It retires
// POST /api/v1/auth/validate.
//
// TKT-113: the same RPC also serves the gateway's
// `POST /api/v1/auth/validate` + `/refresh` guard path, which
// forwards the browser's already-minted Core JWT in the
// `assertion` field (see apps/web/src/proxy.ts — the dashboard
// guard sends `{assertion: <core-jwt>}`). A Core JWT is not a
// Signal assertion, so Signal-assertion validation denies it;
// when that validation fails the handler falls through to a
// Core-JWT verify-and-echo (validateCoreJWT): a live, non-revoked,
// allowlisted Core JWT is returned unchanged (no re-mint, no
// lifetime extension, no single-use consumption — verification is
// idempotent by design since the guard calls it on every hit).
// Every denial on either path carries the same generic
// UNAUTHENTICATED body (no enumeration).
func (a *AuthGRPCServer) ExchangeAssertion(ctx context.Context, req *authv1.ExchangeAssertionRequest) (*authv1.ExchangeAssertionResponse, error) {
	if a == nil || a.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	raw := req.GetAssertion()
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	// Form-detected validation (HMAC-canonical first when shaped
	// + keyed, else interim JWT): one parse, one verdict — the
	// mint below reuses the validated assertion instead of
	// re-parsing (previously ValidateAssertion ran twice: here
	// and inside authz.ExchangeAssertion).
	assertion, err := authz.ValidateAssertionBytes(raw, a.Svc.Exchange)
	if err != nil {
		// TKT-113: not a Signal assertion — it may be the
		// gateway guard presenting an already-minted Core JWT
		// for verification. Echo it back unchanged when it
		// verifies; otherwise fall through to the generic
		// denial below (indistinguishable from a bad
		// assertion — no oracle).
		if echo, echoErr := a.validateCoreJWT(raw); echoErr == nil {
			return echo, nil
		}
		authLogWarn("auth grpc exchange: assertion denied",
			zap.String("fingerprint", authz.TokenFingerprint(string(raw))))
		return nil, grpcAuthDenied
	}
	if a.Svc.Seen != nil {
		if err := a.Svc.Seen.CheckAndTrack(assertion.JTI, assertion.Expiry); err != nil {
			authLogWarn("auth grpc exchange: assertion reuse",
				zap.String("issuer", assertion.Issuer))
			return nil, grpcAuthDenied
		}
	}

	token, claims, err := authz.MintForAssertion(ctx, assertion, a.Svc.Mint, a.Svc.Repo)
	if err != nil {
		authLogWarn("auth grpc exchange: denied",
			zap.String("fingerprint", authz.TokenFingerprint(string(raw))))
		return nil, grpcAuthDenied
	}

	// expires_in is derived from the TTL the minter applied, not
	// re-parsed from the token: the minter is the authority for
	// the lifetime it just issued.
	ttl := a.Svc.Mint.TTL
	if ttl <= 0 {
		ttl = authz.InterimAccessTTL
	}
	authLogInfo("auth grpc exchange: minted",
		zap.String("sub", claims.Subject),
		zap.String("fingerprint", authz.TokenFingerprint(token)))
	return &authv1.ExchangeAssertionResponse{
		Token:     []byte(token),
		TokenType: "Bearer",
		ExpiresIn: int64(ttl.Seconds()),
		Subject:   claims.Subject,
		TenantId:  claims.TenantID,
		Roles:     append([]string(nil), claims.Roles...),
	}, nil
}

// validateCoreJWT verifies presented Core JWT bytes for the TKT-113
// guard path (gateway `POST /api/v1/auth/validate` + `/refresh`
// forward the browser's Core JWT in the `assertion` field) and
// returns it UNCHANGED on success — a pure verification echo, not
// a mint: no new lifetime (expires_in is the remaining lifetime,
// never a fresh TTL), no tenancy re-derivation (claims ride
// through verbatim), no SeenJTIs consumption (idempotent — the
// guard calls this on every protected hit).
//
// Enforcement mirrors the JWT middleware + RevokeToken layers so
// the echo path trusts exactly what the rest of the system
// trusts: denylist first (before crypto, like middleware step
// 2), then signature/shape via authz.ValidateClaims (HS256 now,
// kid-dispatched), then the Core issuer allowlist (Repair R5,
// like RevokeToken + middleware step 3b). A registration-session
// (bootstrap) credential never passes: it carries the dedicated
// bootstrap audience, not the Core audience.
//
// Every failure returns a non-nil error and the caller maps it to
// the single generic UNAUTHENTICATED denial — a probe cannot tell
// unknown-issuer from expired from revoked from "not a JWT at
// all". Logs carry fingerprints + sub only (never raw tokens).
func (a *AuthGRPCServer) validateCoreJWT(raw []byte) (*authv1.ExchangeAssertionResponse, error) {
	// Respect the HMAC no-fallback rule (see
	// ValidateAssertionBytes): envelope-shaped bytes with a
	// configured HMAC key already had their verdict — a MAC
	// failure must not probe a second parser.
	if len(a.Svc.Exchange.SignalHMACKey) > 0 && authz.LooksLikeSignalEnvelope(raw) {
		return nil, authz.ErrInvalidAssertion
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, authz.ErrInvalidAssertion
	}
	// Denylist before crypto (middleware step 2): a revoked token
	// is denied without spending verification or leaking whether
	// it is otherwise valid. Nil-safe via IsDenied.
	if a.Svc.IsDenied(trimmed) {
		return nil, authz.ErrInvalidAssertion
	}
	claims, err := authz.ValidateClaims(trimmed, a.Svc.Validate)
	if err != nil {
		return nil, err
	}
	// Issuer allowlist (Repair R5): Validate.ExpectedIssuer stays
	// empty in production wiring (the allowlist is the single
	// enforcement point), so check it explicitly like RevokeToken
	// does — an allowlisted signature from an untrusted issuer
	// still denies.
	if len(a.Svc.CoreIssuers) > 0 && !authz.IssuerAllowed(claims.Issuer, a.Svc.CoreIssuers) {
		return nil, authz.ErrInvalidAssertion
	}
	now := time.Now()
	if a.Svc.Validate.Now != nil {
		now = a.Svc.Validate.Now()
	}
	remaining := claims.Expiry - now.Unix()
	if remaining < 0 {
		remaining = 0
	}
	authLogInfo("auth grpc exchange: validated",
		zap.String("sub", claims.Subject),
		zap.String("fingerprint", authz.TokenFingerprint(trimmed)))
	return &authv1.ExchangeAssertionResponse{
		Token:     []byte(trimmed),
		TokenType: "Bearer",
		ExpiresIn: remaining,
		Subject:   claims.Subject,
		TenantId:  claims.TenantID,
		Roles:     append([]string(nil), claims.Roles...),
	}, nil
}

// RevokeToken validates the presented Core JWT and records it in the
// TTL-bound denylist until its own expiry (auth.md §1: entries live at
// most as long as the access lifetime they cancel). Revocation is
// idempotent — re-presenting a revoked token still acks revoked:true.
// It retires POST /api/v1/auth/revoke.
func (a *AuthGRPCServer) RevokeToken(_ context.Context, req *authv1.RevokeTokenRequest) (*authv1.RevokeTokenResponse, error) {
	if a == nil || a.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	raw := strings.TrimSpace(string(req.GetToken()))
	if raw == "" {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	claims, err := authz.ValidateClaims(raw, a.Svc.Validate)
	if err != nil {
		authLogWarn("auth grpc revoke: token denied",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, grpcAuthDenied
	}
	// Issuer allowlist on the revoke path (Repair R5): a token
	// from an untrusted issuer is denied with the generic denial
	// rather than recorded — the denylist only ever holds tokens
	// from trusted issuers.
	if len(a.Svc.CoreIssuers) > 0 && !authz.IssuerAllowed(claims.Issuer, a.Svc.CoreIssuers) {
		authLogWarn("auth grpc revoke: untrusted issuer",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, grpcAuthDenied
	}
	if a.Svc.Denied == nil {
		authLogWarn("auth grpc revoke: no denylist configured")
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	// Exchange-time effect: from this call on, the middleware's
	// Denied check rejects the token on every request.
	a.Svc.Denied.Revoke(raw, claims.Expiry)
	authLogInfo("auth grpc revoke: revoked",
		zap.String("sub", claims.Subject),
		zap.String("fingerprint", authz.TokenFingerprint(raw)))
	return &authv1.RevokeTokenResponse{Revoked: true}, nil
}

// MintBootstrapCredential mints a registration-session credential
// for the freshly-registered user id (TKT-080; spec TKT-070
// 2026-09-12 bootstrap rows). Mesh-internal only — the RPC is the
// sole mint surface (never a public Core HTTP route per TKT-070
// R6); the registration-completion caller (TKT-045 OPAQUE
// registration, follow-up) dials this.
//
// The mint consults no repository by design (see
// authz.MintBootstrapCredential): it succeeds for any well-formed
// sub, so no existence oracle exists. Error mapping: empty or
// malformed user_id is INVALID_ARGUMENT (transport shape, not a
// verdict); key misconfiguration is UNAVAILABLE (never a verdict
// a probe could mistake for a denial).
func (a *AuthGRPCServer) MintBootstrapCredential(ctx context.Context, req *authv1.MintBootstrapCredentialRequest) (*authv1.MintBootstrapCredentialResponse, error) {
	if a == nil || a.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	sub := strings.TrimSpace(req.GetUserId())
	if sub == "" {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	token, jti, err := authz.MintBootstrapCredential(sub, a.Svc.Bootstrap)
	if err != nil {
		// Shape denial (malformed sub) vs misconfiguration
		// (no key): the former is caller error, the latter is
		// ours — a probe learns nothing about any user either
		// way, since no repository is consulted.
		if errors.Is(err, authz.ErrBootstrapUnavailable) {
			authLogWarn("auth grpc bootstrap: mint unavailable")
			return nil, status.Error(codes.Unavailable, "internal error")
		}
		authLogWarn("auth grpc bootstrap: bad user id")
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if a.Svc.BootstrapSessions != nil {
		sess, verr := authz.ValidateBootstrapCredential(token, a.Svc.Bootstrap, nil)
		if verr != nil {
			authLogWarn("auth grpc bootstrap: minted credential failed validation")
			return nil, status.Error(codes.Unavailable, "internal error")
		}
		a.Svc.BootstrapSessions.Track(jti, sub, sess.Expiry)
	}

	// expires_in is derived from the TTL the minter applied, not
	// re-parsed from the token: the minter is the authority for
	// the lifetime it just issued.
	ttl := a.Svc.Bootstrap.TTL
	if ttl <= 0 {
		ttl = authz.BootstrapSessionTTL
	}
	authLogInfo("auth grpc bootstrap: minted",
		zap.String("sub", sub),
		zap.String("jti", jti))
	return &authv1.MintBootstrapCredentialResponse{
		Token:     []byte(token),
		TokenType: "Bearer",
		ExpiresIn: int64(ttl.Seconds()),
		Subject:   sub,
		Jti:       jti,
	}, nil
}
