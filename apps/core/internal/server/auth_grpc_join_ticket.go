package server

// TKT-207t: IssueSessionTicket — Core mints a wave-1 join ticket.
//
// The mint + the standing check (principal's tenant + roles against the
// request tenant) in one surface (ADR-022b D1, Deferred row 1). The
// request tenant is the gateway-resolved tenant carried in the call's
// `x-tenant-id` metadata (the same incoming-context pattern as
// journeyBearerFromMetadata); the proto request's `tenant_id` field is
// its wire carrier and a client-supplied body tenant is never trusted.
// Until the tenant resolution lands (TKT-129), `x-tenant-id` never
// reaches Core and the absent-operand rule refuses every mint,
// fail-closed — the placeholder is a wire field, never a bypass.
//
// Claim shape (pinned, matches signal's landed TicketClaims): sub =
// request peer_id, aud = request room_id, tenant = the validated
// principal's tenant (never the request body), jti = fresh v4 UUID per
// mint, iat/exp from the TKT-207v TTL (600 s). Signed HS256 with
// CSPRNG_JOIN_TICKET_SECRET from Core's env — no default: a missing
// secret fails closed rather than minting under a source-controlled
// value.
//
// Every standing-check refusal (mismatch, absent tenant, empty/unknown
// roles, invalid/expired bearer) carries the surface's single generic
// denial (UNAUTHENTICATED, "invalid or expired token" — no enumeration
// by cause). The auth JWT is never logged, never persisted; the only
// credential Core reads is the bearer in call metadata.
//
// Decision record: every post-validation outcome (mint, mismatch-refuse,
// absent-refuse) emits one audit entry via the record/journey seam
// (AuthGRPCServer.Audit, action auth.join_ticket.<verdict>, actor = the
// principal's subject, resource = the room id, metadata carrying tenant
// + verdict). A nil Audit logger is a no-op, never a mint blocker. No
// new store, no new emitter family.

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/db"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// JoinTicketKid is the `kid` header of every wave-1 join ticket Core
// mints (TKT-207t) — in the kid grammar of authz.DefaultCoreKid
// ("phase1-hs256"), namespaced for the join-ticket purpose.
const JoinTicketKid = "join-ticket-phase1-hs256"

// joinTicketTTL is the join-ticket lifetime (exp − iat), consumed from
// the TKT-207v bounds record (600 s) — this ticket sets no freshness
// bound of its own. (The clock-skew input, 60 s, is enforced by
// signal's validate_ticket, not stamped here.)
const joinTicketTTL = 600 * time.Second

// joinTicketSecretEnv names the env var holding the wave-1 join-ticket
// signing secret. It deliberately has NO default in any profile — a
// missing secret fails closed (refuse to mint) rather than minting
// under a source-controlled value.
const joinTicketSecretEnv = "CSPRNG_JOIN_TICKET_SECRET"

// joinTicketDevFallbackAllowed reports whether this process may consume the
// already-landed dev tenant-context seam as the join-ticket REQUEST operand.
// Both existing production discriminators are consulted: cfg.Env's own source
// (`ENV`, config.go:119) through isProductionEnvironment (prod/production/
// staging), and the enrollment seam's `CSPRNG_ENV`-then-`ENV` convention
// (enrollment_wiring.go:81-87). No new env name, config field, or ruling.
// Prod/staging refuse CSPRNG_DEFAULT_APP_SLUG (enrollment_wiring.go:120-127)
// so the global interceptor attaches no tenant context there; this explicit
// gate keeps the strict absent-operand refusal fail-closed even if a context
// somehow carried one.
func joinTicketDevFallbackAllowed() bool {
	if isProductionEnv() {
		return false
	}
	return !isProductionEnvironment(config.GetEnv("ENV", "development"))
}

// joinTicketTenantFromMetadata reads the request tenant from the call's
// `x-tenant-id` gRPC metadata — the gateway forwards the structurally
// resolved tenant there. When that carrier is absent in a NON-PRODUCTION
// process only, it falls back to the tenant UUID that the globally
// registered NewTenantContextInterceptor (server.go:1344) already resolved
// from CSPRNG_DEFAULT_APP_SLUG and attached with db.WithTenantContext
// (tenant_interceptor.go:24-47, db/rls.go:43-47). That is an EXISTING dev
// seam: this function consumes it without adding an env name, config field,
// resolver, metadata key, wire field, or default. It supplies ONLY the
// request operand — the principal operand stays claims.TenantID and the
// two-operand comparison below still decides (absent refuses, mismatch
// denies, match mints); no claim-derived tenant is ever used here. In prod
// and staging no tenant context is attached, so the absent-operand refusal
// stays byte-identical.
func joinTicketTenantFromMetadata(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if ok {
		for _, v := range md.Get("x-tenant-id") {
			if v = strings.TrimSpace(v); v != "" {
				return v
			}
		}
	}
	if !joinTicketDevFallbackAllowed() {
		return ""
	}
	if id, ok := db.TenantIDFromContext(ctx); ok && id != uuid.Nil {
		return id.String()
	}
	return ""
}

// IssueSessionTicket validates the presented Core JWT, reads the
// principal's tenant + roles from the validated claims only, compares
// the principal's tenant against the request tenant (from the
// `x-tenant-id` metadata), and on match mints the wave-1 join ticket.
// Three outcomes only: match → mint; mismatch → refuse; absent request
// tenant → refuse.
func (a *AuthGRPCServer) IssueSessionTicket(ctx context.Context, req *authv1.IssueSessionTicketRequest) (*authv1.IssueSessionTicketResponse, error) {
	if a == nil || a.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if req == nil {
		logCoreExit("auth.IssueSessionTicket", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusInvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	roomID := strings.TrimSpace(req.GetRoomId())
	peerID := strings.TrimSpace(req.GetPeerId())
	if roomID == "" || peerID == "" {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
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
		authLogWarn("auth grpc join ticket: token denied",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		authLogDebug("auth grpc join ticket: token denied",
			debugRefusalFields(debugBranchTokenDenied, raw, debugCauseFields(err, codes.Unauthenticated)...)...)
		return nil, grpcAuthDenied
	}
	if len(a.Svc.CoreIssuers) > 0 && !authz.IssuerAllowed(claims.Issuer, a.Svc.CoreIssuers) {
		authLogWarn("auth grpc join ticket: untrusted issuer",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		authLogDebug("auth grpc join ticket: untrusted issuer",
			debugRefusalFields(debugBranchIssuerUntrusted, raw)...)
		return nil, grpcAuthDenied
	}

	// Standing check, part one: the principal's roles from the claims
	// must be non-empty and every one a known role. Read from the
	// claims only, never from the request.
	rolesOK := len(claims.Roles) > 0
	for _, role := range claims.Roles {
		if _, perr := authz.ParseRole(role); perr != nil {
			rolesOK = false
			break
		}
	}
	if !rolesOK {
		a.joinTicketAudit(ctx, "denied", claims.Subject, roomID, claims.TenantID)
		authLogDebug("auth grpc join ticket: roles invalid",
			debugRefusalFields(debugBranchRolesInvalid, raw)...)
		return nil, grpcAuthDenied
	}

	// Standing check, part two: the request tenant (metadata-sourced,
	// authoritative) against the principal's tenant (claims only).
	// The proto body's tenant_id is never trusted — a client-supplied
	// body tenant does not change the outcome. Absent operand and
	// mismatch both refuse on the same single generic denial, so the
	// outcome does not enumerate which side failed.
	requestTenant := joinTicketTenantFromMetadata(ctx)
	if requestTenant == "" || claims.TenantID == "" || requestTenant != claims.TenantID {
		a.joinTicketAudit(ctx, "denied", claims.Subject, roomID, claims.TenantID)
		// This branch has no error value: the DEBUG raw-cause tier carries
		// the two presence booleans in place of `cause`/`grpc_code`.
		tenantMetadataPresent := requestTenant != ""
		tenantMatch := tenantMetadataPresent && claims.TenantID != "" && requestTenant == claims.TenantID
		outcome := debugBranchTenantAbsent
		if tenantMetadataPresent && claims.TenantID != "" && !tenantMatch {
			outcome = debugBranchTenantMismatch
		}
		authLogDebug("auth grpc join ticket: tenant refusal",
			debugRefusalFields(outcome, raw,
				zap.Bool("tenant_metadata_present", tenantMetadataPresent),
				zap.Bool("tenant_match", tenantMatch))...)
		// Always-on redacted WARN (dev AND prod): stable outcome code,
		// request id when present, and presence booleans only. No claim
		// value, bearer, secret, participant id, or error prose — even
		// when the decoded claim map is available to this handler.
		warnFields := []zap.Field{
			zap.String("outcome", outcome),
			zap.Bool("tenant_metadata_present", tenantMetadataPresent),
			zap.Bool("tenant_match", tenantMatch),
		}
		if rid := journeyRequestID(ctx); rid != "" {
			warnFields = append(warnFields, zap.String("request_id", rid))
		}
		authLogWarn("auth grpc join ticket: tenant denial", warnFields...)
		return nil, grpcAuthDenied
	}

	// Fail closed on a missing secret: never a default.
	secret := os.Getenv(joinTicketSecretEnv)
	if secret == "" {
		authLogWarn("auth grpc join ticket: signing secret not configured")
		authLogDebug("auth grpc join ticket: signing secret not configured",
			debugRefusalFields(debugBranchSecretMissing, raw)...)
		a.joinTicketAudit(ctx, "denied", claims.Subject, roomID, claims.TenantID)
		return nil, status.Error(codes.Unavailable, "internal error")
	}

	now := time.Now()
	exp := now.Add(joinTicketTTL)
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":    peerID,
		"aud":    roomID,
		"tenant": claims.TenantID,
		"jti":    uuid.NewString(),
		"iat":    now.Unix(),
		"exp":    exp.Unix(),
	})
	tok.Header["kid"] = JoinTicketKid
	ticket, err := tok.SignedString([]byte(secret))
	if err != nil {
		authLogWarn("auth grpc join ticket: mint failed", zap.Error(err))
		authLogDebug("auth grpc join ticket: mint failed",
			debugRefusalFields(debugBranchMintFailed, raw, debugCauseFields(err, codes.Unavailable)...)...)
		return nil, status.Error(codes.Unavailable, "internal error")
	}

	a.joinTicketAudit(ctx, "minted", claims.Subject, roomID, claims.TenantID)
	return &authv1.IssueSessionTicketResponse{
		Ticket:    ticket,
		ExpiresAt: exp.Unix(),
	}, nil
}

// joinTicketAudit emits one mint-side decision record. Nil-safe: a nil
// Audit logger is a no-op (the record/journey pattern), and an audit
// error warn-logs without failing the RPC (audit must never deny a
// mint). The JWT is never logged — the record carries principal,
// tenant, room and verdict only.
func (a *AuthGRPCServer) joinTicketAudit(ctx context.Context, verdict, subject, roomID, tenant string) {
	if a == nil || a.Audit == nil {
		return
	}
	md := map[string]interface{}{"tenant": tenant, "verdict": verdict}
	if auditErr := a.Audit.Log(ctx, "auth.join_ticket."+verdict,
		audit.Actor{Type: audit.ActorTypeUser, ID: subject},
		audit.Resource{Type: "room", ID: roomID},
		audit.WithMetadata(md)); auditErr != nil {
		authLogWarn("auth grpc join ticket: audit log failed",
			zap.Error(auditErr), zap.String("verdict", verdict))
	}
}
