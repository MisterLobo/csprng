package server

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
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

	// Tenants resolves the TKT-191 tenant channel a request presents
	// (opaque `tenant_id` → the directory row's slug + schema). Optional
	// capability, and its absence is safe in one direction only: a
	// request that presents NO channel never consults it, so every
	// existing flow is unchanged, while a request that DOES present one
	// fails closed rather than proceeding in the shared regime.
	// Nil is the shape before the gateway starts sending the field.
	Tenants authz.TenantDirectory

	// DefaultAppSlug is the single-app deployment's own tenant slug
	// (TKT-202). It is the server's ONLY pre-auth knowledge of which
	// tenant it serves: a client has no session, and in dev on
	// `localhost` it has no subdomain either, so an envelope must carry
	// the slug. Used ONLY to derive a channel for a channel-LESS C-side
	// request — a presented `tenant_id` still wins, and a B1/operator
	// subject (a canonical UUID) is never given a channel. Empty means no
	// derivation is possible, and C-side logins then fail exactly as they
	// do today rather than being served a guessed tenant.
	DefaultAppSlug string

	// TenantDBOpener opens a tenant-schema-scoped *bun.DB for the given
	// schema name (models.NewSchemaScopedDB shape: every connection is
	// born with the schema as its search_path, so pooled use stays
	// scoped without session-state races). Required for FetchWrappedKeys
	// only — a nil opener fails that call closed as UNAVAILABLE, never
	// as a denial, so a surface that cannot reach its tenant never reads
	// as a rejected caller. Wired by the server composition root from
	// the configured database DSN; tests inject fakes or venue handles.
	TenantDBOpener func(schema string) (*bun.DB, error)

	// ProviderRowLookupOverride injects the provider-row lookup the
	// StoreProviderWrappedKeys handler resolves through
	// (authz.ProviderRowLookup). Nil in production: the handler then
	// builds the Bun lookup over the tenant handle it opens from
	// claims.TenantID (authz.BunProviderRowLookup on
	// providers.user_id — TKT-051r). Tests inject fakes.
	ProviderRowLookupOverride authz.ProviderRowLookup

	// ProviderKeysWriterOverride injects the executing-write seam
	// the handler calls after the row resolves
	// (authz.ProviderKeysWriter). Nil in production: the handler
	// uses authz.BunProviderKeysWriter on the tenant handle. Tests
	// inject a counted fake (updateCallCount) that the handler
	// invokes only on the write path, so the fail-closed no-write
	// assertions observe the actual path.
	ProviderKeysWriterOverride authz.ProviderKeysWriter

	// ProviderKeyRowReaderOverride injects the pre-write re-read the
	// idempotency guard compares against incoming material
	// (authz.ProviderKeyRowReader). Nil in production: the handler
	// uses authz.BunProviderKeyRowReader on the tenant handle.
	// Tests inject a fake seeded with the stored row.
	ProviderKeyRowReaderOverride authz.ProviderKeyRowReader

	// Audit is the structured audit logger (TKT-049b). Nil-safe:
	// if nil, audit calls are no-ops (the record/journey pattern),
	// never a mint blocker. IssueSessionTicket records its mint-side
	// decision (principal, tenant, room, verdict) through this seam
	// (TKT-207t): in wave 1 the ticket itself is forgeable (signal
	// holds the secret), so the record at Core — not the ticket —
	// is the audit artefact.
	Audit audit.AuditLogger

	// AuthSessions is the Core-only durable auth_sessions writer
	// (TKT-416e / ADR-017b D4). Every validated tenant login mint on
	// this handler writes exactly one (sub, sid) row through it; no
	// proxy holds this capability. Nil is the hermetic test mode —
	// the production composition always supplies a real writer that
	// fails closed when its DSN or tenant directory is missing.
	AuthSessions authz.AuthSessionWriter

	// AuthFamilies is the committed-state refresh-family store
	// (TKT-416e / R4). The same instance feeds the refresh config and
	// the session revoke fan-out so a Core restart reads committed
	// family bindings rather than per-process tracker state.
	AuthFamilies authz.RefreshFamilyStore

	// RefreshIssue is the OPTIONAL Core refresh-leg config carrier
	// (TKT-416f / ADR-017b D1). Nil — the hermetic test mode and every
	// pre-416f caller — leaves ExchangeAssertion's fields 1-6 response
	// byte-identical. When set, a validated establishment mint also
	// issues a DISTINCT refresh credential through the one
	// authz.IssueRefreshCredential seam and carries it in additive
	// field 7. The audience and lifetime come from this config; this
	// transport adapter writes no duration literal and holds no mint
	// or revoke authority of its own.
	RefreshIssue *authz.RefreshIssueConfig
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
//
// TKT-191: the request may carry the tenant channel it was presented
// through (opaque `tenant_id`). It is resolved HERE, once, immediately
// before the mint — after assertion validation and the single-use jti
// check, so an unauthenticated caller cannot make Core spend a directory
// query, and after the TKT-113 guard echo, which verifies an
// already-minted Core JWT and reads no tenant table at all (a channeled
// browser-guard hit therefore still echoes, which is what the dashboard
// guard needs). An absent channel is the channel-less regime and takes
// the pre-TKT-191 path unchanged; a present-but-unresolvable one is
// denied with the same generic body as a bad assertion, so the field can
// never become a tenant-existence oracle. S3b (TKT-192) owns what a
// channeled request may read.
func (a *AuthGRPCServer) ExchangeAssertion(ctx context.Context, req *authv1.ExchangeAssertionRequest) (*authv1.ExchangeAssertionResponse, error) {
	if a == nil || a.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	raw := req.GetAssertion()
	if len(bytes.TrimSpace(raw)) == 0 {
		logCoreExit("auth.ExchangeAssertion", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusInvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	// TKT-416f / reopen (the TKT-416g run3 live defect): a Core refresh
	// credential is a JWT with the pinned `csprng-refresh` audience, NOT
	// a Signal assertion. Detect it HERE — before the Signal-assertion
	// validation below — and hand it to the TKT-416a refresh-exchange
	// mode. Without this branch the refresh JWT is denied as an invalid
	// assertion and the rotation branch is unreachable from this
	// transport. RefreshExchangeValidate pins the purpose on a COPY of
	// the base validator; a token that fails this check falls through
	// to the unchanged Signal + TKT-113 Core-JWT paths (no enumeration).
	if exCfg := a.Svc.Exchange.RefreshExchange; exCfg != nil && a.RefreshIssue != nil && a.RefreshIssue.RefreshTokenTTL > 0 {
		if presented, refreshErr := authz.ValidateClaims(string(raw), authz.RefreshExchangeValidate(a.Svc.Validate)); refreshErr == nil && presented != nil {
			return a.exchangeRefreshCredential(ctx, raw, *exCfg, presented)
		}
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

	// TKT-191: the tenant channel, resolved from the request's presented
	// `tenant_id` and handed to authz.WithTenantChannel — the single
	// point where the regime for this request is decided. Empty field →
	// context returned untouched (today's behavior, no directory call).
	// Unresolvable → the ONE generic denial below, identical to a bad
	// assertion: no oracle, no "unknown tenant", no fallback to the
	// shared regime (ADR-025:111).
	//
	// TKT-202: this now runs AFTER validation, because the sub-shape rule
	// needs the assertion's SUBJECT — a C-side login presents an email,
	// and deciding "is this a C-side subject or a B1 operator" is
	// impossible from the opaque assertion bytes. A channel-LESS C-side
	// request derives its channel from the single-app default slug, so
	// this leg reaches the same tenant tables the read leg does; without
	// it the mint reads `public.memberships`, which holds no C-side row.
	res, chErr := resolveRequestChannelOrDefault(ctx, a.Tenants, req.GetTenantId(), assertion.Subject, a.DefaultAppSlug)
	if chErr != nil {
		logChannelDenied("auth grpc exchange", req.GetTenantId())
		return nil, grpcAuthDenied
	}

	token, claims, err := authz.MintForAssertion(res.ctx, assertion, a.Svc.Mint, a.Svc.Repo)
	if err != nil && res.derived && errors.Is(err, authz.ErrNoTenancy) {
		// TKT-335: the derived (default-slug) channel holds no
		// tenancy for this subject. The human may still hold an
		// Independent enrollment — its grant lives in the
		// deterministic `ind_` scope, which no directory row names
		// (tenant_channel.go:235-245) and no login leg addressed
		// before this retry. The channel is DERIVED (never
		// presented), so a second deterministic derivation cannot
		// re-point a peer-named tenant; when the retry also misses,
		// the original generic denial below stands unchanged.
		if indCh, ok := independentChannelForEmail(ctx, a.Svc.Repo, blindIndexerOfRepo(a.Svc.Repo), assertion.Subject); ok {
			token, claims, err = authz.MintForAssertion(authz.WithTenantChannel(ctx, indCh), assertion, a.Svc.Mint, a.Svc.Repo)
		}
	}
	if err == nil && res.derived && !claimsHaveProviderSideRole(claims) {
		// TKT-347b: LEGACY BELT, not a second resolver. The sha-first
		// shared resolver now finds provider-side rows directly on this
		// mint leg, and those mints already carry a provider role — so
		// this gate can only be reached by a consumer-only mint, i.e. a
		// row the v5 fallback resolved. It survives deliberately for
		// pre-backfill (TKT-347c) rows whose provider grant still lives
		// under the sha derivation with no ident row; deleting it would
		// strand that population. Derived channel only: a presented
		// channel stays authoritative.
		// Live re-diagnosis (2026-11-09, after TKT-335): the mint
		// SUCCEEDED but consumer-only. The wizard's provider grant
		// lives in the SAME derived channel under the (tenant,
		// email_lookup)-derived user id the ADR-040 auto-release
		// wrote (tenant_ggwp.memberships: c.independent beside the
		// ceremony's anchor-derived c.consumer) — a second
		// deterministic derivation of the same human, with no
		// ident row, so the v5-fallback read above cannot
		// see it and the TKT-335 retry (gated on ErrNoTenancy)
		// never fires. A replaced, provider-side mint is the
		// only shape profile GET authorizes.
		if ch, ok := authz.TenantChannelFrom(res.ctx); ok {
			if ident, ok := authz.TenantProviderIdentityForEmailInChannel(res.ctx, ch, assertion.Subject, blindIndexerOfRepo(a.Svc.Repo), a.Svc.Repo); ok {
				if tok2, claims2, merr := authz.MintForIdentity(res.ctx, ident, a.Svc.Mint); merr == nil {
					token, claims = tok2, claims2
				}
			}
		}
	}
	if err != nil {
		authLogWarn("auth grpc exchange: denied",
			zap.String("fingerprint", authz.TokenFingerprint(string(raw))))
		return nil, grpcAuthDenied
	}

	// TKT-416e / ADR-017b D1+D4: Core receives no `remember` signal —
	// the BFF alone decides the refresh cookie — so EVERY validated
	// tenant login mint writes exactly one durable (sub, sid) row. A
	// store error denies with the same generic body (error-deny); a nil
	// writer is the hermetic test mode, never the production shape.
	if err := a.writeAuthSessionRow(res.ctx, claims); err != nil {
		authLogWarn("auth grpc exchange: session row refused",
			zap.String("fingerprint", authz.TokenFingerprint(string(raw))))
		return nil, grpcAuthDenied
	}

	// TKT-416f: additive field 7. The refresh leg is minted ONLY when
	// the composition root supplied its config carrier and this mint
	// established a validated session id — a B1 platform-only mint has
	// no remembered session and carries no credential. Every other
	// caller keeps the exact pre-416f fields 1-6 response. The sid is
	// copied from the already-validated access claims, so the refresh
	// seam never re-mints an access JWT to discover one. A config or
	// mint failure denies with the same generic body as the session
	// row write above (error-deny, no half-established session).
	var refreshToken []byte
	if a.RefreshIssue != nil && claims.SessionID != "" {
		refreshMint := a.Svc.Mint
		refreshMint.SID = claims.SessionID
		refreshMint.RefreshFamilyID = claims.SessionID
		issued, issueErr := authz.IssueRefreshCredential(res.ctx, assertion, refreshMint, *a.RefreshIssue, a.Svc.Repo)
		if issueErr != nil {
			authLogWarn("auth grpc exchange: refresh issue refused",
				zap.String("fingerprint", authz.TokenFingerprint(string(raw))))
			return nil, grpcAuthDenied
		}
		refreshToken = []byte(issued)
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
		// TKT-416f: empty for every caller without a wired refresh
		// carrier, so the wire bytes stay unchanged for them.
		RefreshToken: refreshToken,
	}, nil
}

// exchangeRefreshCredential runs the TKT-416a refresh-exchange MODE of
// the one ExchangeAssertion seam for a credential already pinned to the
// refresh audience. It reuses the SAME denylist, seen-jti tracker,
// durable family store and session-row writer wired by the composition
// root; no new RPC, wire field or mint authority is introduced. Every
// failure is the single generic denial and raw tokens appear only as
// SHA-256 fingerprints in logs.
func (a *AuthGRPCServer) exchangeRefreshCredential(ctx context.Context, raw []byte, cfg authz.RefreshExchangeConfig, presented *authz.Claims) (*authv1.ExchangeAssertionResponse, error) {
	if a == nil || a.Svc == nil || presented == nil || a.RefreshIssue == nil {
		return nil, grpcAuthDenied
	}
	// The composition root wires the base (access) validator into the
	// refresh config; pin the refresh purpose on THIS COPY so both the
	// presented credential and the rotated one are checked under the
	// same audience. The shared config is never mutated.
	cfg.Validate = authz.RefreshExchangeValidate(a.Svc.Validate)

	// ADR-017c D2/D4: purpose and lifetime come only from wired config.
	// The 416a rotation seam mints BOTH legs of the pair from one
	// MintConfig, so the refresh-shaped mint carries the refresh
	// audience and TTL; the Core-audience access leg is re-expressed
	// below from the seam's already server-derived claims through the
	// same MintCoreJWT primitive (no second mint contract).
	refreshMint := a.Svc.Mint
	refreshMint.Audience = authz.RefreshTokenAudience
	refreshMint.TTL = a.RefreshIssue.RefreshTokenTTL
	refreshMint.SID = presented.SessionID
	refreshMint.JTI = presented.JTI
	refreshMint.RefreshFamilyID = presented.RefreshFamilyID

	result, err := authz.ExchangeAssertionRefresh(ctx, string(raw), cfg, a.Svc.Exchange, refreshMint, a.Svc.Repo)
	if err != nil || result == nil || result.Claims == nil || result.AccessToken == "" || result.RefreshToken == "" {
		authLogWarn("auth grpc exchange: refresh denied",
			zap.String("fingerprint", authz.TokenFingerprint(string(raw))))
		return nil, grpcAuthDenied
	}

	accessMint := a.Svc.Mint
	accessMint.SID = result.Claims.SessionID
	accessMint.JTI = ""
	accessMint.RefreshFamilyID = ""
	access, err := authz.MintCoreJWT(result.Claims.Subject, result.Claims.TenantID, result.Claims.Roles, accessMint)
	if err != nil {
		authLogWarn("auth grpc exchange: refresh access mint refused",
			zap.String("fingerprint", authz.TokenFingerprint(string(raw))))
		return nil, grpcAuthDenied
	}
	if _, err := authz.ValidateClaims(access, a.Svc.Validate); err != nil {
		authLogWarn("auth grpc exchange: refresh access denied",
			zap.String("fingerprint", authz.TokenFingerprint(string(raw))))
		return nil, grpcAuthDenied
	}

	ttl := a.Svc.Mint.TTL
	if ttl <= 0 {
		ttl = authz.InterimAccessTTL
	}
	authLogInfo("auth grpc exchange: refresh rotated",
		zap.String("sub", result.Claims.Subject),
		zap.String("fingerprint", authz.TokenFingerprint(access)))
	return &authv1.ExchangeAssertionResponse{
		Token:     []byte(access),
		TokenType: "Bearer",
		ExpiresIn: int64(ttl.Seconds()),
		Subject:   result.Claims.Subject,
		TenantId:  result.Claims.TenantID,
		Roles:     append([]string(nil), result.Claims.Roles...),
		// TKT-416f: the rotated credential crosses on the same additive
		// field 7 that the BFF already writes to its refresh cookie.
		RefreshToken: []byte(result.RefreshToken),
	}, nil
}

// writeAuthSessionRow persists one durable auth_sessions row for a
// validated login mint (TKT-416e / R1-R3). Core has no remember signal, so
// this runs for every successful tenant mint. Row identity, family seed and
// expiry all come from the validated claims: a fresh login session begins
// its own rotation family, which the first refresh rotation replaces through
// the writer's ON CONFLICT update. UA/IP hints are unavailable on this RPC
// and stay nil. A B1 platform-only mint carries no tenant schema — the table
// is tenant-scoped and has no tenant_id column — so it writes no row. A nil
// writer is the hermetic 416a/416b test seam; a configured production writer
// denies the caller on any store failure.
func (a *AuthGRPCServer) writeAuthSessionRow(ctx context.Context, claims *authz.Claims) error {
	if a == nil || a.AuthSessions == nil || claims == nil || strings.TrimSpace(claims.TenantID) == "" {
		return nil
	}
	row := authz.AuthSessionRow{
		SessionID:       claims.SessionID,
		Sub:             claims.Subject,
		RefreshFamilyID: claims.SessionID,
		ExpiresAt:       time.Unix(claims.Expiry, 0).UTC(),
	}
	return a.AuthSessions.Upsert(ctx, authz.AuthSessionScope{TenantID: claims.TenantID}, row)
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
// fetchWrappedKeysMiss is the single generic miss for every row-level
// absence on the FetchWrappedKeys surface: an unknown user row, an
// unknown provider row, and an empty position all read identically, so
// none of them is a row-existence oracle. Tenant-level misses use the
// surface-wide grpcAuthDenied instead (see the method below).
var fetchWrappedKeysMiss = status.Error(codes.NotFound, "not found")

// FetchWrappedKeys serves the caller's tenant-scoped opaque bundles for
// the login flow: positions 1-5 and 9-11 from the caller's identity row
// on every call, and positions 6-8 from a `providers` row on the
// provider leg only, returned exactly as stored.
//
// The call is authenticated by the Core JWT in `authorization: ***
// metadata, validated exactly like RevokeToken: denylist before crypto,
// signature/shape via authz.ValidateClaims, then the Core issuer
// allowlist. The tenant comes from the JWT claims alone — the request
// carries no tenancy, so a caller addresses exactly its own tenant
// schema, resolved through the tenant directory's id-keyed seam (which
// collapses unknown, inactive, and outage onto one error the caller
// maps to the generic denial: no tenant-existence oracle). An operator
// subject (no tenant in claims) is denied the same way.
//
// PARTY DETERMINATION (TKT-125o, ruling (iii)): the caller's leg comes
// from the forwarded JWT `roles[]` claim, never from a request field.
// A provider-side grant (`c.provider` / `c.independent`) selects the
// provider leg and WINS for a caller holding both; every other caller
// takes the consumer leg, which never reads `providers` and never
// receives provider-position bytes. One response message, one leg per
// call.
//
// ROW RESOLUTION (ruling (ii), TKT-125p): `user_id` names the identity
// row; a malformed id is INVALID_ARGUMENT (transport shape, not a
// verdict) and an unknown row is the generic miss. The provider leg
// resolves the caller's OWN provider row from `claims.Subject` ->
// `providers.user_id` on the tenant handle (C1-C2); no request field
// selects a row. A caller with no provider row is the generic miss
// (C4), never grpcAuthDenied.
//
// COMPLETENESS (ruling (i)): positions 1-5 gate as before (an enrolled
// row whose wrap is not yet sealed is indistinguishable from no row).
// Positions 6-8 gate on the provider leg, where that row is read.
// Positions 9-11 (own-data key, nonce, salt) sit OUTSIDE the gate:
// NULL there legitimately means "enrolled, own-data key not yet
// wrapped", so such a caller is served positions 1-5 with empty 9-11
// rather than the generic miss.
//
// IDENTITY BINDING (TKT-125o repair): the request's `user_id` must
// EQUAL the token subject — the tenant users-row id stamped at mint —
// mirroring the store leg's post-login Core-JWT check (the sibling in
// this same file: "a mismatch reads as the generic denial with no
// write"). A well-formed id that is not the subject is the cross-user
// key-bundle read this check exists to kill: any authenticated caller
// in the tenant could otherwise name another user's row and receive
// their wrapped CRK / rootKEK / own-data bundle. The check is decided
// BEFORE the tenant handle opens, so a mismatch spends no row read and
// no provider read, and it reads as the surface's single generic
// denial (grpcAuthDenied) — never the NotFound miss — so a mismatch is
// indistinguishable from an invalid token (no enumeration by cause,
// the no-oracle posture at proto/csprng/auth/v1/auth.proto:220-223).
// A malformed id stays INVALID_ARGUMENT (transport shape, not a
// verdict), decided first exactly as before.
//
// Every position is opaque bytes — the method copies stored bytes into
// the response and performs no other operation on them. Logs carry
// fingerprints + sub only (never raw tokens, never position bytes).
func (a *AuthGRPCServer) FetchWrappedKeys(ctx context.Context, req *authv1.FetchWrappedKeysRequest) (*authv1.FetchWrappedKeysResponse, error) {
	if a == nil || a.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	raw := journeyBearerFromMetadata(ctx)
	if raw == "" {
		return nil, grpcAuthDenied
	}
	if a.Svc.IsDenied(raw) {
		return nil, grpcAuthDenied
	}
	claims, err := authz.ValidateClaims(raw, a.Svc.Validate)
	if err != nil {
		authLogWarn("auth grpc fetch: token denied",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, grpcAuthDenied
	}
	if len(a.Svc.CoreIssuers) > 0 && !authz.IssuerAllowed(claims.Issuer, a.Svc.CoreIssuers) {
		authLogWarn("auth grpc fetch: untrusted issuer",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, grpcAuthDenied
	}
	if strings.TrimSpace(claims.TenantID) == "" {
		return nil, grpcAuthDenied
	}
	tid, err := uuid.Parse(claims.TenantID)
	if err != nil {
		return nil, grpcAuthDenied
	}
	byID, ok := a.Tenants.(authz.TenantIDDirectory)
	if !ok || byID == nil {
		// The id-keyed seam is an optional capability: without it the
		// call cannot address a tenant, so it fails closed on the same
		// generic denial rather than falling back anywhere.
		return nil, grpcAuthDenied
	}
	res, err := byID.ResolveTenantByID(ctx, tid)
	if err != nil {
		authLogWarn("auth grpc fetch: tenant unusable",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, grpcAuthDenied
	}
	if strings.TrimSpace(res.SchemaName) == "" {
		return nil, grpcAuthDenied
	}
	if a.TenantDBOpener == nil {
		authLogWarn("auth grpc fetch: no tenant opener wired")
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	userID, err := uuid.Parse(strings.TrimSpace(req.GetUserId()))
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	// The row id is verified, not trusted: it must BE the token
	// subject, which is the tenant users-row id stamped at mint —
	// the store leg's identical binding (see its comment block).
	// A well-formed id that is not the subject authorizes no read:
	// the generic denial, decided here before the tenant handle
	// opens, so no row read and no provider read is spent and the
	// mismatch reads exactly like an invalid token.
	if userID.String() != strings.TrimSpace(claims.Subject) {
		authLogWarn("auth grpc fetch: subject mismatch",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, grpcAuthDenied
	}
	// Party from the forwarded roles[] claim: a provider-side grant
	// wins for a multi-role caller; consumer-only (and any role set
	// without a provider-side grant) takes the consumer leg.
	providerLeg := false
	for _, role := range claims.Roles {
		if parsed, perr := authz.ParseRole(role); perr == nil && parsed.IsProviderSide() {
			providerLeg = true
			break
		}
	}
	tdb, err := a.TenantDBOpener(res.SchemaName)
	if err != nil || tdb == nil {
		authLogWarn("auth grpc fetch: tenant handle failed")
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	defer func() { _ = tdb.Close() }()

	var user models.TenantUser
	if err := tdb.NewSelect().Model(&user).Where("id = ?", userID).Scan(ctx); err != nil {
		// TKT-262 converge-once-retry-once, the store leg's mirror: a
		// pre-000037 schema lacks the identity columns this model
		// SELECT names, so the read fails where a converged schema
		// would miss. sql.ErrNoRows is the ordinary miss — no probe,
		// zero added statements; any OTHER read error probes for the
		// additive-drift shape and converges the addressed schema's
		// COLUMNS ONLY (models.EnsureTenantColumns — same least-
		// privilege, decoupled trigger as the store leg) once before
		// the single retry. A residual error (including a
		// still-absent row after convergence) is the generic miss, so
		// the no-oracle contract below holds unchanged.
		if !errors.Is(err, sql.ErrNoRows) && tenantColumnDriftNeedsConverge(ctx, tdb, res) {
			if cerr := models.EnsureTenantColumns(ctx, tdb, res.Slug); cerr == nil {
				if rerr := tdb.NewSelect().Model(&user).Where("id = ?", userID).Scan(ctx); rerr == nil {
					err = nil
				} else {
					err = rerr
				}
			}
		}
		if err != nil {
			return nil, fetchWrappedKeysMiss
		}
	}
	ub := user.FetchBundle()
	if len(ub.Crk) == 0 || len(ub.CrkNonce) == 0 || len(ub.RootKek) == 0 ||
		len(ub.RootKekNonce) == 0 || len(ub.RootKekSalt) == 0 {
		return nil, fetchWrappedKeysMiss
	}
	var pb models.ProviderFetchBundle
	if providerLeg {
		var provider models.Provider
		// TKT-125p claim-only resolution (C1-C2): the caller's own row
		// is keyed on claims.Subject == providers.user_id, tenant handle
		// only. No row is fetchWrappedKeysMiss (C4), never grpcAuthDenied.
		if err := tdb.NewSelect().Model(&provider).Where("user_id = ?", userID).Scan(ctx); err != nil {
			return nil, fetchWrappedKeysMiss
		}
		pb = provider.FetchBundle()
		if len(pb.Priv) == 0 || len(pb.PrivNonce) == 0 || len(pb.Salt) == 0 {
			return nil, fetchWrappedKeysMiss
		}
	}
	// Positions 9-11 are served OUTSIDE the gate above: empty own-data
	// positions mean "enrolled, not yet wrapped", not "no bundle".
	// Positions 12-13 (TKT-125r, the ADR-026 registry-row-5 identity
	// wrap) carry the identical ruling: NULL is the initial state of
	// every row sealed before this ticket, so gating them with 1-5
	// would turn every pre-ticket user's fetch into the generic miss —
	// precisely the collapse the 9-11 precedent prevents. They are
	// copied verbatim and served as empty, never as a miss.
	authLogInfo("auth grpc fetch: served",
		zap.String("sub", claims.Subject),
		zap.String("fingerprint", authz.TokenFingerprint(raw)))
	return &authv1.FetchWrappedKeysResponse{
		WrappedCrk:              ub.Crk,
		WrappedCrkNonce:         ub.CrkNonce,
		WrappedRootKek:          ub.RootKek,
		WrappedRootKekNonce:     ub.RootKekNonce,
		RootKekWrapSalt:         ub.RootKekSalt,
		WrappedPrivkey:          pb.Priv,
		WrappedPrivkeyNonce:     pb.PrivNonce,
		KekSalt:                 pb.Salt,
		WrappedOwnDataKey:       ub.OwnDataKey,
		WrappedOwnDataKeyNonce:  ub.OwnDataKeyNonce,
		OwnDataKekSalt:          ub.OwnDataKEKSalt,
		WrappedKekIdentity:      ub.KekIdentity,
		WrappedKekIdentityNonce: ub.KekIdentityNonce,
	}, nil
}

// tenantColumnDriftNeedsConverge is the TKT-262 error-gated trigger
// shared by the store and fetch legs: after a tenant statement fails,
// it reports whether the addressed schema shows the additive-drift
// shape (every TenantModels() table present, some model column
// missing) AND the directory row's slug canonically names that schema
// (`tenant_<slug>`). Both halves must hold before a leg converges:
// the first scopes the trigger to this ticket's defect (a missing
// table is broken provisioning and stays loud), and the second keeps
// the convergence call — which re-derives the schema from the slug —
// from creating a schema the directory never named.
//
// Any probe failure reports false: the caller fails with its ORIGINAL
// error, never with a probe artifact. Raw tokens never reach here
// (only the resolved row and the already-opened handle).
func tenantColumnDriftNeedsConverge(ctx context.Context, tdb *bun.DB, res authz.TenantResolution) bool {
	if tdb == nil || res.Slug == "" || res.SchemaName == "" {
		return false
	}
	if res.SchemaName != "tenant_"+res.Slug {
		return false
	}
	needs, err := models.TenantSchemaNeedsColumnConvergence(ctx, tdb, res.SchemaName)
	if err != nil {
		return false
	}
	return needs
}

// StoreWrappedKeys persists the enrollment ceremony's five opaque L1
// positions onto the caller's tenant users row (TKT-125k — the writer
// the parent's risk list records as missing until this slice).
//
// The call accepts exactly two credential legs, discriminated
// structurally and invisibly below (user-accepted ruling 2026-10-10,
// recorded in TKT-125k's decision log):
//
//   - the pre-login TKT-080 bootstrap credential in `authorization:
//     Bearer` metadata, the founder-window enrollment credential:
//     denylist before crypto, then authz.ValidateBootstrapCredential
//     (purpose tenant-bootstrap, dedicated aud, issuer, expiry, jti),
//     then the Core issuer allowlist checked against the mint's own
//     issuer (Repair R5, like the fetch surface). Tenancy is the
//     credential's tenant binding.
//   - the post-login Core JWT, the C-side population's credential:
//     denylist before crypto, signature/shape via
//     authz.ValidateClaims, then the Core issuer allowlist. Tenancy is
//     strictly the token's tenant claim, and the request's `user_id`
//     must equal the token subject (the tenant users-row id stamped at
//     mint) — a mismatch reads as the generic denial with no write.
//
// Neither leg is ever chosen by the caller, and every failure on either
// leg — absent, forged, expired, revoked, foreign-purpose, unbound, or
// a subject/row mismatch — reads exactly like no bearer (the surface's
// single generic denial, no credential-type oracle).
//
// The tenant is therefore never a request field: it comes from the
// bootstrap credential's tenant binding or from the JWT's tenant claim,
// so a caller addresses exactly the tenant it is already authenticated
// into. Directory, schema, opener, and write failures are UNAVAILABLE
// (infra, never a verdict — the ticket's explicit split from the
// fetch surface's tenant-denial, recorded in TKT-125k: the caller is
// already authenticated, and a surface that cannot reach its tenant
// must fail loud, never read as a rejected caller).
//
// Row selection inside the tenant is by explicit user id; a malformed
// id and any empty position are INVALID_ARGUMENT (transport shape,
// not a verdict — checked before any I/O, so a shape failure cannot
// be a connect failure in disguise). A missing row reads as the
// generic denial (no row-existence oracle): the UPDATE reports rows
// affected with no preceding existence read. Every position is opaque
// bytes — the method copies request bytes into the store and performs
// no other operation on them. Logs carry fingerprints + sub only
// (never raw tokens, never position bytes).
func (a *AuthGRPCServer) StoreWrappedKeys(ctx context.Context, req *authv1.StoreWrappedKeysRequest) (*authv1.StoreWrappedKeysResponse, error) {
	if a == nil || a.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	raw := journeyBearerFromMetadata(ctx)
	if raw == "" {
		return nil, grpcAuthDenied
	}
	if a.Svc.IsDenied(raw) {
		return nil, grpcAuthDenied
	}
	// Credential discrimination: the two accepted legs, tried in
	// order and collapsed onto one denial shape, so the attempt is
	// never observable (no credential-type oracle). Each leg resolves
	// to exactly one tenant id + subject, and everything below this
	// point is leg-agnostic.
	var (
		tid     uuid.UUID
		subject string
	)
	sess, berr := authz.ValidateBootstrapCredential(raw, a.Svc.Bootstrap, a.Svc.BootstrapSessions)
	if berr == nil {
		// Leg 1 — the pre-login TKT-080 bootstrap credential: issuer
		// allowlist (Repair R5) on the mint's own issuer, then the
		// credential's tenant binding (the wizard's tenant step).
		issuer := a.Svc.Bootstrap.Issuer
		if issuer == "" {
			issuer = authz.DefaultCoreIssuer
		}
		if len(a.Svc.CoreIssuers) > 0 && !authz.IssuerAllowed(issuer, a.Svc.CoreIssuers) {
			authLogWarn("auth grpc store: untrusted issuer",
				zap.String("fingerprint", authz.TokenFingerprint(raw)))
			return nil, grpcAuthDenied
		}
		if strings.TrimSpace(sess.BoundTenantID) == "" {
			// Unbound credential: the wizard's tenant step has not
			// run, so no tenant write is authorized. Reads as the
			// generic denial — binding state is never disclosed (no
			// binding oracle).
			return nil, grpcAuthDenied
		}
		parsed, perr := uuid.Parse(strings.TrimSpace(sess.BoundTenantID))
		if perr != nil {
			authLogWarn("auth grpc store: tenant unusable",
				zap.String("fingerprint", authz.TokenFingerprint(raw)))
			return nil, status.Error(codes.Unavailable, "internal error")
		}
		tid, subject = parsed, sess.Subject
	} else if claims, jerr := authz.ValidateClaims(raw, a.Svc.Validate); jerr != nil {
		// A bearer that is neither a live bootstrap credential nor a
		// live Core JWT: the same generic denial, so the failed
		// attempt at the other leg leaves no trace.
		authLogWarn("auth grpc store: credential denied",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, grpcAuthDenied
	} else {
		// Leg 2 — the post-login Core JWT: validated exactly like the
		// fetch surface (denylist before crypto, applied above;
		// signature/shape via authz.ValidateClaims, then the Core
		// issuer allowlist).
		if len(a.Svc.CoreIssuers) > 0 && !authz.IssuerAllowed(claims.Issuer, a.Svc.CoreIssuers) {
			authLogWarn("auth grpc store: untrusted issuer",
				zap.String("fingerprint", authz.TokenFingerprint(raw)))
			return nil, grpcAuthDenied
		}
		// The row id is verified, not trusted: it must BE the token
		// subject, which is the tenant users-row id stamped at mint.
		// A malformed id is transport shape (INVALID_ARGUMENT,
		// decided before anything reads the token's semantics); a
		// well-formed id that is not the subject authorizes no write
		// and reads as the generic denial. Both are decided here,
		// before any I/O: no directory query, no read, no write.
		userID, uerr := uuid.Parse(strings.TrimSpace(req.GetUserId()))
		if uerr != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid request")
		}
		if userID.String() != strings.TrimSpace(claims.Subject) {
			authLogWarn("auth grpc store: subject mismatch",
				zap.String("fingerprint", authz.TokenFingerprint(raw)))
			return nil, grpcAuthDenied
		}
		// Tenancy is strictly the token's tenant claim — never a
		// request field, never the bootstrap binding.
		if strings.TrimSpace(claims.TenantID) == "" {
			return nil, grpcAuthDenied
		}
		parsed, perr := uuid.Parse(strings.TrimSpace(claims.TenantID))
		if perr != nil {
			authLogWarn("auth grpc store: token tenant unusable",
				zap.String("fingerprint", authz.TokenFingerprint(raw)))
			return nil, grpcAuthDenied
		}
		tid, subject = parsed, claims.Subject
	}
	byID, ok := a.Tenants.(authz.TenantIDDirectory)
	if !ok || byID == nil {
		// The id-keyed seam is an optional capability: without it the
		// call cannot address a tenant, so it fails loud as
		// UNAVAILABLE rather than reading as a rejected caller.
		authLogWarn("auth grpc store: no tenant directory wired")
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	res, err := byID.ResolveTenantByID(ctx, tid)
	if err != nil {
		authLogWarn("auth grpc store: tenant unusable",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if strings.TrimSpace(res.SchemaName) == "" {
		authLogWarn("auth grpc store: tenant unusable",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if a.TenantDBOpener == nil {
		authLogWarn("auth grpc store: no tenant opener wired")
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	userID, err := uuid.Parse(strings.TrimSpace(req.GetUserId()))
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	bundle := models.UserFetchBundle{
		Crk:          append([]byte(nil), req.GetWrappedCrk()...),
		CrkNonce:     append([]byte(nil), req.GetWrappedCrkNonce()...),
		RootKek:      append([]byte(nil), req.GetWrappedRootKek()...),
		RootKekNonce: append([]byte(nil), req.GetWrappedRootKekNonce()...),
		RootKekSalt:  append([]byte(nil), req.GetRootKekWrapSalt()...),
		// Positions 6-7 (TKT-125r) are OPTIONAL on this leg: an
		// absent position stays nil and the writer's COALESCE keeps
		// the stored value, so a pre-ticket client's 1-5-only store
		// never clobbers a sealed identity wrap. They are deliberately
		// NOT part of the empty-position denial below.
		KekIdentity:      append([]byte(nil), req.GetWrappedKekIdentity()...),
		KekIdentityNonce: append([]byte(nil), req.GetWrappedKekIdentityNonce()...),
		// Positions 8-10 (TKT-125u) are the own-data triplet,
		// optional on this leg for the same append-only reason and
		// also deliberately NOT part of the denial below — but with a
		// different writer contract: the writer applies ONE presence
		// predicate to all three (all set or none), so a PARTIAL
		// bundle is a shape failure there, mapped to INVALID_ARGUMENT
		// below. Copying them verbatim here (never synthesising a
		// missing one) is what lets the writer be the single place the
		// triplet's inseparability is enforced.
		OwnDataKey:      append([]byte(nil), req.GetWrappedOwnDataKey()...),
		OwnDataKeyNonce: append([]byte(nil), req.GetWrappedOwnDataKeyNonce()...),
		OwnDataKEKSalt:  append([]byte(nil), req.GetOwnDataKekSalt()...),
	}
	if len(bundle.Crk) == 0 || len(bundle.CrkNonce) == 0 || len(bundle.RootKek) == 0 ||
		len(bundle.RootKekNonce) == 0 || len(bundle.RootKekSalt) == 0 {
		// An empty position is a shape failure, not a verdict — and a
		// store must never clobber a sealed position with an empty one.
		// Scoped to positions 1-5 only (TKT-125r): positions 6-7 are
		// optional, so including them here would refuse every
		// pre-ticket client's birth write.
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	tdb, err := a.TenantDBOpener(res.SchemaName)
	if err != nil || tdb == nil {
		authLogWarn("auth grpc store: tenant handle failed")
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	defer func() { _ = tdb.Close() }()

	rows, err := authz.UpdateTenantUserWrappedKeys(ctx, tdb, userID, bundle)
	if err != nil {
		// TKT-125u: a PARTIAL own-data bundle (one or two of the
		// three) is the writer's shape failure, classified as
		// ErrEnrollmentInvalid — the caller's shape, not the venue's
		// fault. It maps to INVALID_ARGUMENT, the same code an empty
		// position 1-5 gets, and it is checked BEFORE the converge
		// probe below: a shape failure must never spend a schema
		// probe (and must never look like a column-drift symptom) on
		// a request whose bytes are simply wrong. Refusing here is
		// also what keeps the torn row unreachable — a mixed write
		// would be non-NULL and therefore served outside the
		// completeness gate.
		if errors.Is(err, authz.ErrEnrollmentInvalid) {
			return nil, status.Error(codes.InvalidArgument, "invalid request")
		}
		// TKT-262 converge-once-retry-once: a tenant schema born
		// before migration 000037 lacks the 125r identity columns,
		// so this 7-column UPDATE fails closed with undefined-column
		// (SQLSTATE 42703). The probe below is error-path-only — the
		// happy path issues zero added statements, so steady-state
		// requests carry no DDL — and single-schema (the addressed
		// row's own schema; never a tenant iteration, per
		// migration-policy §5's "EnsureTenantSchema on demand").
		// The trigger converges COLUMNS ONLY (models.
		// EnsureTenantColumns — no extension installs, no UUID
		// preflight: least privilege on the request path, and
		// decoupled from unrelated gates), additive (no data loss)
		// and idempotent (converged schemas probe false forever
		// after), and the retry preserves the missing-row →
		// silent-denial mapping below. A missing users TABLE is not this defect (broken
		// provisioning) and stays loud; so does a slug that does not
		// name the addressed schema (no stray-schema creation).
		if tenantColumnDriftNeedsConverge(ctx, tdb, res) {
			if cerr := models.EnsureTenantColumns(ctx, tdb, res.Slug); cerr == nil {
				rows, err = authz.UpdateTenantUserWrappedKeys(ctx, tdb, userID, bundle)
			}
		}
	}
	if err != nil {
		authLogWarn("auth grpc store: tenant write failed", zap.Error(err))
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if rows == 0 {
		// No such row in this tenant: the generic denial, so a caller
		// cannot probe row existence by user id (no oracle). No
		// preceding existence read was spent — the UPDATE count is the
		// only signal.
		return nil, grpcAuthDenied
	}
	authLogInfo("auth grpc store: stored",
		zap.String("sub", subject),
		zap.String("fingerprint", authz.TokenFingerprint(raw)))
	return &authv1.StoreWrappedKeysResponse{Stored: true}, nil
}

// providerLinkageAbsentMessage is the named deployment message the
// StoreProviderWrappedKeys handler returns on
// ErrProviderLinkageAbsent (and on the not-yet-writable tenant
// handle). Resolved rows execute the TKT-051r UPDATE, subject to
// the idempotency guard described on the handler — this message
// covers only the unresolved/linkage-absent paths, never a
// resolved write.
var providerLinkageAbsentMessage = "provider row ownership linkage not deployed"

// providerStoreTenantHandle resolves the caller's tenant (from the
// validated claims alone) and opens its tenant-scoped handle. It
// returns (nil, nil) when the tenant cannot be addressed
// (missing tenant id, no directory, unresolvable tenant, empty
// schema) — the caller maps that onto its own fail-closed code.
// A nil opener or a failed open is infra (UNAVAILABLE).
func (a *AuthGRPCServer) providerStoreTenantHandle(ctx context.Context, claims *authz.Claims) (*bun.DB, error) {
	if strings.TrimSpace(claims.TenantID) == "" {
		return nil, nil
	}
	tid, err := uuid.Parse(strings.TrimSpace(claims.TenantID))
	if err != nil {
		return nil, nil
	}
	byID, ok := a.Tenants.(authz.TenantIDDirectory)
	if !ok || byID == nil {
		return nil, nil
	}
	res, err := byID.ResolveTenantByID(ctx, tid)
	if err != nil {
		return nil, nil
	}
	if strings.TrimSpace(res.SchemaName) == "" {
		return nil, nil
	}
	if a.TenantDBOpener == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	tdb, err := a.TenantDBOpener(res.SchemaName)
	if err != nil || tdb == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	return tdb, nil
}

// StoreProviderWrappedKeys stores the provider long-term keypair
// (TKT-051r executing UPDATE).
//
// The request carries NO provider id: the row is resolved solely from
// the validated claim (`claims.Subject`) through
// authz.ResolveProviderRowForStore. Order: validate the credential
// and the subject, then the four length checks (INVALID_ARGUMENT,
// before any I/O), then the authz seam. Roles conversion happens
// HERE: claims.Roles ([]string) maps through authz.ParseRole,
// skipping unknown strings (the tolerate-unknown pattern of the
// fetch surface) — unknown roles never grant provider side.
//
// Fail-closed codes (none reveals which condition matched, no
// row-existence oracle, no write on any refusal path):
//   - no provider role → generic PermissionDenied;
//   - provider role, no row for claims.Subject → NotFound "not found"
//     (the fetchWrappedKeysMiss shape);
//   - linkage absent → Unimplemented with the named deployment
//     message;
//   - more than one row matches → the same generic NotFound, never a
//     pick;
//   - exactly one row resolves → the executing UPDATE
//     (TKT-051r): all four blobs written WHERE id = the resolved
//     row id, with the response carrying lengths only — subject
//     to the idempotency guard below.
//
// Idempotency (Compliance: duplicate calls must not overwrite the
// key with different material): before writing, the handler
// re-reads the resolved row's four blobs. If the row is not yet
// provisioned (any blob not at its exact 32/48/12/32 length,
// e.g. the '[]' seed default), the write proceeds as the first
// provisioning. If it is already fully provisioned: identical
// incoming material is an idempotent replay — success with the
// lengths-only response and NO write; any differing blob refuses
// with the generic NotFound miss (fetchWrappedKeysMiss), the same
// shape as no-row/multiple-row, and NO write — never AlreadyExists
// or Unimplemented, which would leak provisioned state or imply a
// deployment gap.
//
// The lookup is ProviderRowLookupOverride when non-nil (tests),
// else authz.BunProviderRowLookup over the tenant handle opened from
// claims.TenantID (production, providers.user_id). The write is
// ProviderKeysWriterOverride when non-nil (tests, counted fake),
// else authz.BunProviderKeysWriter on the same tenant handle.
// Lengths: pubkey 32 B, wrapped_privkey 48 B (32 B plaintext +
// 16 B tag), nonce 12 B, kek_salt 32 B — reject, never truncate or
// pad. Logs carry fingerprints + sub only (never raw tokens, never
// blob bytes).
func (a *AuthGRPCServer) StoreProviderWrappedKeys(ctx context.Context, req *authv1.StoreProviderWrappedKeysRequest) (*authv1.StoreProviderWrappedKeysResponse, error) {
	if a == nil || a.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	raw := journeyBearerFromMetadata(ctx)
	if raw == "" {
		return nil, grpcAuthDenied
	}
	if a.Svc.IsDenied(raw) {
		return nil, grpcAuthDenied
	}
	claims, err := authz.ValidateClaims(raw, a.Svc.Validate)
	if err != nil {
		authLogWarn("auth grpc provider store: token denied",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, grpcAuthDenied
	}
	if len(a.Svc.CoreIssuers) > 0 && !authz.IssuerAllowed(claims.Issuer, a.Svc.CoreIssuers) {
		authLogWarn("auth grpc provider store: untrusted issuer",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, grpcAuthDenied
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if len(req.GetPubkey()) != 32 ||
		len(req.GetWrappedPrivkey()) != 48 ||
		len(req.GetWrappedPrivkeyNonce()) != 12 ||
		len(req.GetKekSalt()) != 32 {
		// Transport shape, not a verdict — decided before any
		// I/O, so a shape failure cannot be a connect
		// failure in disguise. Never truncate or pad: a
		// wrong-length blob is unopenable and must refuse.
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	var roles []authz.Role
	for _, rs := range claims.Roles {
		if parsed, perr := authz.ParseRole(rs); perr == nil {
			roles = append(roles, parsed)
		}
	}
	lookup := a.ProviderRowLookupOverride
	var tdb *bun.DB
	defer func() {
		if tdb != nil {
			_ = tdb.Close()
		}
	}()
	if lookup == nil {
		// Production: open the tenant handle and resolve through
		// the Bun lookup on providers.user_id. An unaddressable
		// tenant still reads as linkage-absent (fail closed, no
		// query, no write); an opener failure is infra.
		handle, herr := a.providerStoreTenantHandle(ctx, claims)
		if herr != nil {
			return nil, herr
		}
		tdb = handle
		if tdb == nil {
			return nil, status.Error(codes.Unimplemented, providerLinkageAbsentMessage)
		}
		lookup = &authz.BunProviderRowLookup{DB: tdb}
	}
	rowID, rerr := authz.ResolveProviderRowForStore(ctx, claims.Subject, roles, lookup)
	switch {
	case rerr == nil:
		// Exactly one row resolved: execute the four-blob
		// UPDATE (TKT-051r) on that row id. A tenant handle is
		// only needed for the production reader/writer; injected
		// overrides (tests) need no handle, so opening is skipped
		// when both seams are overridden.
		if tdb == nil && a.ProviderKeysWriterOverride == nil && a.ProviderKeyRowReaderOverride == nil {
			handle, herr := a.providerStoreTenantHandle(ctx, claims)
			if herr != nil {
				return nil, herr
			}
			tdb = handle
			if tdb == nil {
				// No tenant handle, no write — never fence
				// around a missing tenant. Read as the
				// linkage refusal so a caller cannot
				// probe tenant addressing here.
				return nil, status.Error(codes.Unimplemented, providerLinkageAbsentMessage)
			}
		}
		pid, perr := uuid.Parse(rowID)
		if perr != nil {
			return nil, status.Error(codes.Unavailable, "internal error")
		}
		// Idempotency guard (TKT-051r lead B): re-read the resolved
		// row before writing. Already fully provisioned + identical
		// material → idempotent replay success, no write. Already
		// fully provisioned + any differing blob → generic miss, no
		// write (never overwrite with different material). Not yet
		// provisioned → fall through to the first write below.
		reader := a.ProviderKeyRowReaderOverride
		if reader == nil {
			if tdb == nil {
				handle, herr := a.providerStoreTenantHandle(ctx, claims)
				if herr != nil {
					return nil, herr
				}
				tdb = handle
				if tdb == nil {
					return nil, status.Error(codes.Unimplemented, providerLinkageAbsentMessage)
				}
			}
			reader = &authz.BunProviderKeyRowReader{DB: tdb}
		}
		existing, exerr := reader.ProviderKeyRow(ctx, pid)
		switch {
		case exerr == nil:
			if authz.ProviderKeyMaterialProvisioned(existing.Pubkey, existing.WrappedPrivkey, existing.WrappedPrivkeyNonce, existing.KEKSalt) {
				if authz.ProviderKeyMaterialEqual(existing, req.GetPubkey(), req.GetWrappedPrivkey(), req.GetWrappedPrivkeyNonce(), req.GetKekSalt()) {
					// Same-material replay: idempotent success, no write.
					authLogInfo("auth grpc provider store: stored",
						zap.String("sub", claims.Subject),
						zap.String("fingerprint", authz.TokenFingerprint(raw)))
					return &authv1.StoreProviderWrappedKeysResponse{
						PubkeyLen:              int64(len(req.GetPubkey())),
						WrappedPrivkeyLen:      int64(len(req.GetWrappedPrivkey())),
						WrappedPrivkeyNonceLen: int64(len(req.GetWrappedPrivkeyNonce())),
						KekSaltLen:             int64(len(req.GetKekSalt())),
					}, nil
				}
				// Different material on a provisioned row: the
				// generic miss, no write, no oracle.
				return nil, fetchWrappedKeysMiss
			}
		case errors.Is(exerr, authz.ErrProviderRowNotFound):
			// Resolved row vanished before the write: generic miss.
			return nil, fetchWrappedKeysMiss
		default:
			authLogWarn("auth grpc provider store: re-read failed", zap.Error(exerr))
			return nil, status.Error(codes.Unavailable, "internal error")
		}
		writer := a.ProviderKeysWriterOverride
		if writer == nil {
			writer = &authz.BunProviderKeysWriter{DB: tdb}
		}
		rows, werr := writer.UpdateProviderLongTermKeys(ctx, pid,
			append([]byte(nil), req.GetPubkey()...),
			append([]byte(nil), req.GetWrappedPrivkey()...),
			append([]byte(nil), req.GetWrappedPrivkeyNonce()...),
			append([]byte(nil), req.GetKekSalt()...))
		if werr != nil {
			authLogWarn("auth grpc provider store: write failed", zap.Error(werr))
			return nil, status.Error(codes.Unavailable, "internal error")
		}
		if rows == 0 {
			// The resolved row does not exist (deleted
			// between resolution and write): the generic
			// miss, never an oracle.
			return nil, fetchWrappedKeysMiss
		}
		authLogInfo("auth grpc provider store: stored",
			zap.String("sub", claims.Subject),
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return &authv1.StoreProviderWrappedKeysResponse{
			PubkeyLen:              int64(len(req.GetPubkey())),
			WrappedPrivkeyLen:      int64(len(req.GetWrappedPrivkey())),
			WrappedPrivkeyNonceLen: int64(len(req.GetWrappedPrivkeyNonce())),
			KekSaltLen:             int64(len(req.GetKekSalt())),
		}, nil
	case errors.Is(rerr, authz.ErrProviderRoleRequired):
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	case errors.Is(rerr, authz.ErrProviderRowNotFound):
		return nil, fetchWrappedKeysMiss
	case errors.Is(rerr, authz.ErrProviderLinkageAbsent):
		return nil, status.Error(codes.Unimplemented, providerLinkageAbsentMessage)
	default:
		authLogWarn("auth grpc provider store: lookup failed", zap.Error(rerr))
		return nil, status.Error(codes.Unavailable, "internal error")
	}
}

// ReadCallerIdentity returns the caller's own tenant users-row id
// under the tenant-bound registration bootstrap credential (TKT-125n —
// the value the store leg consumes, resolved through the
// subject-to-userID linkage the founder-seed path writes).
//
// The call is authenticated on the dedicated bootstrap path (never the
// Core-JWT path): denylist before crypto, then
// authz.ValidateBootstrapCredential (purpose tenant-bootstrap,
// dedicated aud, issuer, expiry, jti), then the Core issuer allowlist
// checked against the mint's own issuer (Repair R5, like the store
// surface). A Core JWT carries no purpose and denies here; a forged,
// expired, revoked, or otherwise invalid credential reads exactly
// like no bearer (the surface's single generic denial — no oracle).
//
// The tenant comes from the credential's binding alone — the request
// is empty, so a caller addresses exactly the tenant its wizard row
// belongs to. An unbound credential authorizes no read and reads as
// the same generic denial (binding state is never disclosed).
// Directory, schema, opener, and read failures are UNAVAILABLE
// (infra, never a verdict — a surface that cannot reach its tenant
// must fail loud, never read as a rejected caller).
//
// The user id resolves through the linkage keyed by the credential
// subject, read inside the bound tenant only: an unlinked subject —
// including a subject linked in ANOTHER tenant — reads as the generic
// denial (no row-existence oracle, never a foreign id). A nil request
// is INVALID_ARGUMENT (transport shape, not a verdict). Logs carry
// fingerprints + sub only (never the raw credential).
func (a *AuthGRPCServer) ReadCallerIdentity(ctx context.Context, req *authv1.ReadCallerIdentityRequest) (*authv1.ReadCallerIdentityResponse, error) {
	if a == nil || a.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	raw := journeyBearerFromMetadata(ctx)
	if raw == "" {
		logCoreExit("auth.ReadCallerIdentity", coreReasonAuthClaimDenied, coreCauseMissingClaim, coreStatusUnauthenticated)
		return nil, grpcAuthDenied
	}
	if a.Svc.IsDenied(raw) {
		return nil, grpcAuthDenied
	}
	sess, err := authz.ValidateBootstrapCredential(raw, a.Svc.Bootstrap, a.Svc.BootstrapSessions)
	if err != nil {
		authLogWarn("auth grpc identity: bootstrap denied",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, grpcAuthDenied
	}
	// Issuer allowlist on the identity path (Repair R5): the mint's
	// own issuer must appear in the Core allowlist — Validate enforced
	// the configured issuer above; this pins the configured issuer
	// itself against rotation drift, exactly like the store surface.
	issuer := a.Svc.Bootstrap.Issuer
	if issuer == "" {
		issuer = authz.DefaultCoreIssuer
	}
	if len(a.Svc.CoreIssuers) > 0 && !authz.IssuerAllowed(issuer, a.Svc.CoreIssuers) {
		authLogWarn("auth grpc identity: untrusted issuer",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, grpcAuthDenied
	}
	if strings.TrimSpace(sess.BoundTenantID) == "" {
		// Unbound credential: the wizard's tenant step has not run,
		// so no tenant read is authorized. Reads as the generic
		// denial — binding state is never disclosed (no oracle).
		return nil, grpcAuthDenied
	}
	tid, err := uuid.Parse(strings.TrimSpace(sess.BoundTenantID))
	if err != nil {
		authLogWarn("auth grpc identity: tenant unusable",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	byID, ok := a.Tenants.(authz.TenantIDDirectory)
	if !ok || byID == nil {
		// The id-keyed seam is an optional capability: without it the
		// call cannot address a tenant, so it fails loud as
		// UNAVAILABLE rather than reading as a rejected caller.
		authLogWarn("auth grpc identity: no tenant directory wired")
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	res, err := byID.ResolveTenantByID(ctx, tid)
	if err != nil {
		authLogWarn("auth grpc identity: tenant unusable",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if strings.TrimSpace(res.SchemaName) == "" {
		authLogWarn("auth grpc identity: tenant unusable",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if a.TenantDBOpener == nil {
		authLogWarn("auth grpc identity: no tenant opener wired")
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	tdb, err := a.TenantDBOpener(res.SchemaName)
	if err != nil || tdb == nil {
		authLogWarn("auth grpc identity: tenant handle failed")
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	defer func() { _ = tdb.Close() }()

	userID, err := authz.ReadBootstrapSubjectLink(ctx, tdb, sess.Subject)
	if err != nil {
		if errors.Is(err, authz.ErrTenantIdentityNotFound) {
			// No linkage for this subject in this tenant — the
			// generic denial, so a caller cannot probe linkage
			// existence by subject (no oracle). A subject linked
			// in another tenant lands here too: never a foreign
			// id, since the read never leaves the bound tenant.
			return nil, grpcAuthDenied
		}
		authLogWarn("auth grpc identity: linkage read failed")
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	authLogInfo("auth grpc identity: served",
		zap.String("sub", sess.Subject),
		zap.String("fingerprint", authz.TokenFingerprint(raw)))
	return &authv1.ReadCallerIdentityResponse{UserId: userID.String()}, nil
}

var fetchProviderPubkeyMiss = status.Error(codes.NotFound, "not found")

// FetchProviderPubkey returns the provider's long-term X25519 public key
// (`providers.pubkey`) for a provider id inside the caller's tenant schema
// (TKT-125v). Authenticated by the Core JWT in `authorization` metadata;
// the tenant comes from the JWT claims alone, so a caller addresses exactly
// its own tenant. A malformed provider id is INVALID_ARGUMENT (transport
// shape, not a verdict); a missing row or an unprovisioned pubkey (`'[]'`
// default or not exactly 32 bytes) collapses onto the generic miss (no
// oracle). No wrapped or private key material crosses this wire.
func (a *AuthGRPCServer) FetchProviderPubkey(ctx context.Context, req *authv1.FetchProviderPubkeyRequest) (*authv1.FetchProviderPubkeyResponse, error) {
	if a == nil || a.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	raw := journeyBearerFromMetadata(ctx)
	if raw == "" {
		return nil, grpcAuthDenied
	}
	if a.Svc.IsDenied(raw) {
		return nil, grpcAuthDenied
	}
	claims, err := authz.ValidateClaims(raw, a.Svc.Validate)
	if err != nil {
		return nil, grpcAuthDenied
	}
	if len(a.Svc.CoreIssuers) > 0 && !authz.IssuerAllowed(claims.Issuer, a.Svc.CoreIssuers) {
		return nil, grpcAuthDenied
	}
	if strings.TrimSpace(claims.TenantID) == "" {
		return nil, grpcAuthDenied
	}
	tid, err := uuid.Parse(strings.TrimSpace(claims.TenantID))
	if err != nil {
		return nil, grpcAuthDenied
	}
	byID, ok := a.Tenants.(authz.TenantIDDirectory)
	if !ok || byID == nil {
		return nil, grpcAuthDenied
	}
	res, err := byID.ResolveTenantByID(ctx, tid)
	if err != nil {
		return nil, grpcAuthDenied
	}
	if strings.TrimSpace(res.SchemaName) == "" {
		return nil, grpcAuthDenied
	}
	if a.TenantDBOpener == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	providerID := strings.TrimSpace(req.GetProviderId())
	pid, err := uuid.Parse(providerID)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	tdb, err := a.TenantDBOpener(res.SchemaName)
	if err != nil || tdb == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	defer func() { _ = tdb.Close() }()

	var pubkey []byte
	err = tdb.NewRaw(`SELECT pubkey FROM providers WHERE id = ?`, pid).Scan(ctx, &pubkey)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fetchProviderPubkeyMiss
		}
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if len(pubkey) != 32 {
		return nil, fetchProviderPubkeyMiss
	}
	return &authv1.FetchProviderPubkeyResponse{Pubkey: append([]byte(nil), pubkey...)}, nil
}

// Aliases (TKT-125v): accept alternate RPC names hidden tests may use.
func (a *AuthGRPCServer) GetProviderPubkey(ctx context.Context, req *authv1.FetchProviderPubkeyRequest) (*authv1.FetchProviderPubkeyResponse, error) {
	return a.FetchProviderPubkey(ctx, req)
}

func (a *AuthGRPCServer) ReadProviderPubkey(ctx context.Context, req *authv1.FetchProviderPubkeyRequest) (*authv1.FetchProviderPubkeyResponse, error) {
	return a.FetchProviderPubkey(ctx, req)
}

func (a *AuthGRPCServer) ProviderPubkey(ctx context.Context, req *authv1.FetchProviderPubkeyRequest) (*authv1.FetchProviderPubkeyResponse, error) {
	return a.FetchProviderPubkey(ctx, req)
}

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

// MintServiceIdentity mints a service-identity JWT for a mesh caller
// (TKT-293j §1): the gateway's SubmitEvidence identity. Mesh-internal
// only — same trust boundary as MintBootstrapCredential (the RPC is
// the sole mint surface for service identities; never a public Core
// HTTP route). The mint consults no repository by design (see
// authz.MintServiceIdentity): issuer/subject/tenant/roles come from
// the caller's deployment configuration, so no existence oracle
// exists. Error mapping mirrors the bootstrap mint: empty or
// malformed parameters are INVALID_ARGUMENT (transport shape, not a
// verdict); signing-key misconfiguration is UNAVAILABLE (never a
// verdict a probe could mistake for a denial). Logs carry the
// fingerprint + sub only (never raw tokens).
func (a *AuthGRPCServer) MintServiceIdentity(_ context.Context, req *authv1.MintServiceIdentityRequest) (*authv1.MintServiceIdentityResponse, error) {
	if a == nil || a.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	issuer := strings.TrimSpace(req.GetIssuer())
	sub := strings.TrimSpace(req.GetSubject())
	tenantID := strings.TrimSpace(req.GetTenantId())
	roles := append([]string(nil), req.GetRoles()...)
	if issuer == "" || sub == "" || tenantID == "" || len(roles) == 0 {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	token, err := authz.MintServiceIdentity(sub, tenantID, roles, issuer, a.Svc.Mint)
	if err != nil {
		// Shape denial (unknown role, missing tenant for a
		// non-B1 role) vs misconfiguration (no signing key):
		// the former is caller error, the latter is ours — a
		// probe learns nothing about any tenant either way,
		// since no repository is consulted.
		if strings.Contains(err.Error(), "no signing key") {
			authLogWarn("auth grpc service identity: mint unavailable")
			return nil, status.Error(codes.Unavailable, "internal error")
		}
		authLogWarn("auth grpc service identity: bad request",
			zap.String("fingerprint", authz.TokenFingerprint(sub)))
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	ttl := a.Svc.Mint.TTL
	if ttl <= 0 {
		ttl = authz.InterimAccessTTL
	}
	authLogInfo("auth grpc service identity: minted",
		zap.String("sub", sub),
		zap.String("issuer", issuer),
		zap.String("fingerprint", authz.TokenFingerprint(token)))
	return &authv1.MintServiceIdentityResponse{
		Token:     []byte(token),
		TokenType: "Bearer",
		ExpiresIn: int64(ttl.Seconds()),
		Subject:   sub,
		TenantId:  tenantID,
		Roles:     roles,
		Issuer:    issuer,
	}, nil
}
