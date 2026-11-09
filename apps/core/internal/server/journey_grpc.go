package server

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	tenantv1 "github.com/csprng/core/internal/grpc/pb/csprng/tenant/v1"
	"github.com/csprng/core/internal/journey"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/provision"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ---------------------------------------------------------------------------
// TKT-081: TenantJourneyService on core :50051 (mesh-internal only)
// ---------------------------------------------------------------------------
//
// Contract (proto/csprng/tenant/v1/tenant.proto — shape UNCHANGED by
// this slice): the nine frozen RPCs of the TKT-049 tenant journey.
// Browser-facing `/v1/*` REST lives on apps/gateway (NestJS :3001);
// Core serves these domain ops mesh-internally (ADR-005 trust boundary
// — never on the external HTTP probe port).
//
// The server is a thin transport adapter: every decision delegates to
// journey.Service — no validation, transition, or projection logic
// lives here. Bootstrap enforcement rides the TKT-080 surface: the
// gateway forwards the registration-session bearer verbatim as gRPC
// `authorization: Bearer <token>` metadata (see
// apps/gateway/src/tenant-journey/backends.ts metadataForJourney); the
// handler validates it on the dedicated path and passes the resulting
// *authz.BootstrapSession to the service, which enforces
// unbound→create-only / bound→own-row-only (TKT-049 D5). SlugAvailable
// stays public (no auth) per ADR-011 fail-fast UX.
//
// Error mapping preserves the frozen machine codes end-to-end: the
// gRPC message always starts with the stable ErrorEnvelope.code string
// (e.g. "tenant_not_found: tenant not found") so the gateway's
// cause-chain (JourneyBackendError.detail) keeps the downstream
// distinction while HTTP bodies stay generic. No new wire codes —
// unknown JourneyError codes and non-journey failures collapse to a
// generic INTERNAL (never leak store internals).

// JourneyGRPCServer implements csprng.tenant.v1.TenantJourneyService.
type JourneyGRPCServer struct {
	tenantv1.UnimplementedTenantJourneyServiceServer

	// Svc is the journey domain service (stores + registry +
	// provision starter + optional live executor). Required — a nil
	// service fails every call.
	Svc *journey.Service

	// Bootstrap configures registration-session validation (purpose
	// tenant-bootstrap, dedicated aud, short TTL). It must match the
	// mint the gateway's bearer came from (server wires the shared
	// AuthService.Bootstrap so mint and validate never drift).
	Bootstrap authz.BootstrapConfig

	// Audit is the structured audit logger (TKT-049b). Nil-safe:
	// if nil, audit calls are no-ops and the legacy ad-hoc log
	// lines remain as a fallback.
	Audit audit.AuditLogger

	// PendingDB is the shared Bun handle used ONLY for the
	// platform-global public.pending_admin_invites reads (TKT-277j).
	// Nil in hermetic tests, which inject the Pending* seams below
	// instead — the RPCs fail closed (Unavailable) when no source
	// is wired, never fabricating a record.
	PendingDB *bun.DB

	// PendingDecrypt decrypts L3 `pii-email` ciphertext server-side
	// (TKT-277j). Nil selects production: OpenBao Transit `pii-email`
	// via the env-built client (fail-closed, same shape as
	// journey.Service.decryptEmail). Tests inject a fake that
	// reverses `fake:<email>` ciphertext. Never logged.
	PendingDecrypt func(ctx context.Context, ciphertext string) (string, error)

	// PendingList / PendingPeek are the hermetic seams for the
	// TKT-277j RPCs: they return pending rows (explicit shape, no DB)
	// so unit tests run with no infra. When set they take precedence
	// over PendingDB. Production leaves them nil.
	PendingList func(ctx context.Context) ([]pendingAdminInviteRow, error)
	PendingPeek func(ctx context.Context, token string) (*pendingAdminInviteRow, error)

	// AcceptInviteFn is the TKT-277k hermetic seam for AcceptInvitation:
	// production wires it to authz.AcceptInvite over the enrollment
	// deps; tests inject a fake capturing (token, email, record).
	// Nil fails closed (Unavailable) — never a fabricated accept.
	AcceptInviteFn func(ctx context.Context, token, email string, record []byte) (*authz.InviteAcceptResult, error)

	// DeclineInviteFn is the TKT-331j hermetic seam for
	// DeclineInvitation, mirroring AcceptInviteFn: the handler
	// resolves the channel from the pending row's tenant slug and
	// passes it in, so the seam is exactly authz.DeclineInvite's
	// own argument order (ch, token, email); production wires it
	// to authz.DeclineInvite over the enrollment deps; tests
	// inject a fake capturing (ch, token, email). Nil fails closed
	// (Unavailable).
	DeclineInviteFn func(ctx context.Context, ch authz.TenantChannel, token, email string) error
}

// newJourneyService builds the process-local journey stack for
// registration in RunWithDeps (TKT-081 store decision: memstore;
// Slice-B provision executor injection below).
//
// The stores are in-memory and single-owner (constructed fresh per
// call — no globals, so tests build their own stacks without leaking
// state). The provision starter is the real WorkflowProvisionStarter
// backed by an InProcessExecutor: Complete/Retry start the
// TenantProvisioning workflow in-process and return 202 +
// provisioning state honestly. GetStatus serves the workflow
// snapshot (falling back to row status). Restart loses in-flight
// wizard rows — recorded caveat, coherent with the in-process
// executor stage (workflow runs are process-bound too).
func newJourneyService(registry *authz.BootstrapRegistry, cfg *config.Config) *journey.Service {
	provisioner := provision.NewDefaultProvisioner(
		cfg.DatabaseURL, cfg.OpenBaoAddr, cfg.ValkeyAddr, cfg.TemporalAddr,
	)
	// TKT-124: wire TRK generation into the tenant provision journey.
	// When openBaoClient is set, the provisioner uses the OpenBao SDK
	// path (provisionOpenBaoTransitWithClient) which mounts the transit
	// engine, generates the TRK, and ensures per-purpose KEKs
	// (identity/storage/audit/booking).
	//
	// Fallback safety (TKT-124 close): if the SDK client fails to build
	// (bad OPENBAO_CACERT, etc.) onboarding continues on the legacy HTTP
	// path instead of failing closed. That path is key-equivalent — it
	// mounts, generates the TRK, AND ensures the same four per-purpose
	// KEKs — so warn-only fallback cannot yield a keyless tenant; any
	// purpose-key failure aborts Provision before the tenants-row step,
	// so no tenant onboards without purpose keys on either path. Slug
	// validation happens in Provision/RunStep (spec.Validate) before any
	// Transit call, and both Transit entry points re-validate
	// defensively, so an empty slug can never reach Transit from here.
	trkClient, err := provision.NewOpenBaoTransitClient(cfg.OpenBaoAddr, 30*time.Second)
	if err != nil {
		authLogWarn("journey: failed to build openbao transit client, falling back to legacy HTTP path (key-equivalent: TRK + per-purpose KEKs still ensured)", zap.Error(err))
	} else {
		provisioner.SetOpenBaoClient(trkClient)
	}
	// TKT-125n: the seed activity runs through the unblocked founder
	// seeder (grant + subject linkage) instead of the deferred stub.
	// Only the tenant opener and the email lookup are wired here: the
	// opener is a thin handle over the configured database URL, and the
	// email resolves from the tenants store the branches below assign
	// (read at seed time, long after construction). Directory, blind
	// indexer, and anchor repo stay nil until the server composition
	// lane wires them — until then the seed defers visibly with the
	// reason on the workflow step (the deferred stub's observable
	// behavior, preserved exactly).
	var tenants journey.TenantStore
	founder := &journey.FounderSeeder{
		OpenTenantDB: func(schema string) (*bun.DB, error) {
			if cfg == nil || cfg.DatabaseURL == "" {
				return nil, fmt.Errorf("founder seed: database URL not configured")
			}
			return models.NewSchemaScopedDB(cfg.DatabaseURL, schema)
		},
		EmailForTenant: func(ctx context.Context, tenantID string) (string, error) {
			if tenants == nil {
				return "", fmt.Errorf("founder seed: no tenant store wired")
			}
			t, err := tenants.FindByID(ctx, tenantID)
			if err != nil {
				return "", err
			}
			return t.AdminEmail, nil
		},
	}
	deps := journey.ExecutorDepsFromProvisioner(
		provisioner, founder, journey.DefaultRetryPolicy(),
	)
	exec := journey.NewInProcessExecutor(deps)
	// TKT-087 settle-back: terminal workflow results must settle the
	// tenant row (provisioning → active / provisioning_failed). A bare
	// WorkflowProvisionStarter leaves OnComplete nil, wedging the row at
	// provisioning forever (re-Complete returns 202 no-op, Retry is
	// invalid_transition). WireProvisioning only sets the completion
	// hook — Start stays async, so the 202-immediately contract holds.
	// Settle failures are operator-visible via warn log (the run already
	// settled — this never becomes a client 5xx).
	onSettleErr := func(err error) {
		authLogWarn("journey provision settle failed", zap.Error(err))
	}

	// Bun adapter (TKT-084): durable store replacement for memstore.
	// Opens Bun-backed DB; falls back to memstore on DB failure.
	// The SAME store instance feeds both Service.Tenants and
	// WireProvisioning so settle writes land on the row the service
	// reads — never a split-brain pair.
	db, dbErr := openDB(cfg)
	if dbErr == nil && db != nil {
		reg := authz.NewBootstrapRegistry(db)
		// Fresh instance (not the shared authSvc one), so inherit
		// the resolved session lifetime: otherwise a dev 1y mint
		// would bind records that purge in 30m. Zero cfg value
		// falls back to the prod default inside the resolver.
		reg.SessionTTL = cfg.BootstrapSessionTTL
		tenants = journey.NewBunTenantStore(db)
		return &journey.Service{
			Tenants:     tenants,
			Invitations: journey.NewBunInvitationStore(db),
			Idem:        journey.NewBunIdempotencyStore(db),
			Registry:    reg,
			Provisioner: journey.WireProvisioning(exec, tenants, onSettleErr),
			Exec:        exec,
			Cfg:         journey.Config{},
			// TKT-099: invite delivery defaults to the env-gated
			// console-print noop (silent in prod — see
			// journey/email.go redaction rule).
			Mail: journey.NewNoopEmailSenderFromEnv(),
		}
	}

	tenants = journey.NewMemTenantStore()
	return &journey.Service{
		Tenants:     tenants,
		Invitations: journey.NewMemInvitationStore(),
		Idem:        journey.NewMemIdempotencyStore(),
		Registry:    registry,
		Provisioner: journey.WireProvisioning(exec, tenants, onSettleErr),
		Exec:        exec,
		Cfg:         journey.Config{},
		// TKT-099: invite delivery defaults to the env-gated
		// console-print noop (silent in prod — see
		// journey/email.go redaction rule).
		Mail: journey.NewNoopEmailSenderFromEnv(),
	}
}

// openDB opens a Bun-backed DB connection for the adapter.
// Falls back to nil on failure (newJourneyService handles fallback).
func openDB(cfg *config.Config) (*bun.DB, error) {
	if cfg == nil || cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("database URL not configured")
	}
	sqldb, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	return bun.NewDB(sqldb, pgdialect.New()).WithQueryHook(queryHook{}), nil
}

type queryHook struct{}

func (h queryHook) BeforeQuery(ctx context.Context, event *bun.QueryEvent) context.Context {
	fmt.Printf("[SQL] %s\n", event.Query)
	return ctx
}
func (h queryHook) AfterQuery(ctx context.Context, event *bun.QueryEvent) {}

// journeySession validates the forwarded bootstrap bearer from the
// incoming `authorization` metadata and returns the session the
// service scopes to the bound row. Missing/malformed/invalid material
// is UNAUTHENTICATED with a generic body (no oracle — a probe learns
// nothing about jtis, subjects, or bindings); the service's own-row
// verdicts (forbidden) keep their frozen additive codes.
func (s *JourneyGRPCServer) journeySession(ctx context.Context) (*authz.BootstrapSession, error) {
	if s == nil || s.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	raw := journeyBearerFromMetadata(ctx)
	if raw == "" {
		return nil, status.Error(codes.Unauthenticated, "unauthorized: bootstrap credential required")
	}
	sess, err := authz.ValidateBootstrapCredential(raw, s.Bootstrap, s.Svc.Registry)
	if err != nil {
		authLogWarn("journey grpc: bootstrap denied",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, status.Error(codes.Unauthenticated, "unauthorized: invalid or expired credential")
	}
	return sess, nil
}

// journeyBearerFromMetadata extracts the `Bearer <token>` credential
// the gateway forwarded verbatim. Empty on absent/malformed (the
// caller denies generically — never echo the material).
func journeyBearerFromMetadata(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	for _, v := range md.Get("authorization") {
		if t, ok := strings.CutPrefix(strings.TrimSpace(v), "Bearer "); ok {
			if t = strings.TrimSpace(t); t != "" {
				return t
			}
		}
	}
	return ""
}

// journeyRequestID carries the gateway's x-request-id into logs so
// mesh-internal traces correlate with the edge. Empty when absent.
func journeyRequestID(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	if vals := md.Get("x-request-id"); len(vals) > 0 {
		return vals[0]
	}
	return ""
}

// ---------------------------------------------------------------------------
// TKT-049b audit helpers
// ---------------------------------------------------------------------------
//
// The platform logger (deps.PlatformAudit) routes and attributes rows on
// metadata["tenant_id"] (platform_logger.go:154), so every journey Log
// call carries it alongside the human-meaningful slug. Resource IDs are
// always the stable tenant UUID once one exists; pre-creation failure
// paths fall back to the sess-bound UUID, then the slug string.
//
// Audit emission never fails the RPC: a Log error warns operationally
// (availability posture — the audit trail must not take down
// onboarding) and the handler continues on the domain outcome.

const journeyAuditReasonMax = 200

// journeyAuditTenantID resolves tenant_id attribution: the sess-bound
// tenant UUID when the session carries one (BoundTenantID, populated
// from the registry binding; mutating row calls additionally adopt the
// presenting JTI so it is set post-success), else the slug string
// pre-creation.
func journeyAuditTenantID(sess *authz.BootstrapSession, slug string) string {
	if sess != nil && sess.BoundTenantID != "" {
		return sess.BoundTenantID
	}
	return slug
}

// journeyAuditFailureCode maps a domain failure onto its stable machine
// code for the signed log; non-journey failures collapse to
// internal_error (never leak store internals).
func journeyAuditFailureCode(err error) string {
	if je := journey.AsJourneyError(err); je != nil && je.Code != "" {
		return je.Code
	}
	return "internal_error"
}

// truncateAuditReason caps free-form reason text at 200 chars so the
// immutable signed row stays bounded and queryable.
func truncateAuditReason(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= journeyAuditReasonMax {
		return string(r)
	}
	return string(r[:journeyAuditReasonMax])
}

// journeyAuditMetadata builds the base metadata for journey audit rows:
// slug (human key) + tenant_id (platform routing/attribution) + the
// gateway request ID when present (edge-to-mesh correlation, replacing
// the retired authLogInfo request_id fields).
func journeyAuditMetadata(ctx context.Context, slug, tenantID string) map[string]interface{} {
	md := map[string]interface{}{"slug": slug, "tenant_id": tenantID}
	if rid := journeyRequestID(ctx); rid != "" {
		md["request_id"] = rid
	}
	return md
}

// settleFailureReason extracts the first failed step's error text from a
// terminal workflow result (truncated); fallback when no step recorded
// an error.
func settleFailureReason(res journey.WorkflowResult) string {
	for _, st := range res.Steps {
		if st.Error != "" {
			return truncateAuditReason(st.Error)
		}
	}
	return "provisioning_failed"
}

// attachJourneySettleAudit wraps the WireProvisioning OnComplete hook so
// terminal settle emits tenant.provisioning_completed (success) /
// tenant.provisioning_failed (failure + reason) via the platform audit
// logger. The settle row write still runs first (prev hook); audit
// reflects the workflow outcome regardless of settle errors. The actor
// is system: settle fires on a detached context with no user present.
// Nil-safe: nil logger or a non-in-process executor leaves the hook
// untouched. Call once at composition time (server.go), before Serve.
func attachJourneySettleAudit(svc *journey.Service, logger audit.AuditLogger) {
	if svc == nil || logger == nil {
		return
	}
	exec, ok := svc.Exec.(*journey.InProcessExecutor)
	if !ok || exec == nil {
		return
	}
	prev := exec.OnComplete
	exec.OnComplete = func(in journey.ProvisionWorkflowInput, res journey.WorkflowResult) {
		if prev != nil {
			prev(in, res)
		}
		bg := context.Background()
		action := "tenant.provisioning_completed"
		opts := []audit.Option{audit.WithOutcome("success"), audit.WithMetadata(journeyAuditMetadata(bg, in.Slug, in.TenantID))}
		if !res.Succeeded {
			reason := settleFailureReason(res)
			md := journeyAuditMetadata(bg, in.Slug, in.TenantID)
			md["code"] = "provisioning_failed"
			md["reason"] = reason
			action = "tenant.provisioning_failed"
			opts = []audit.Option{audit.WithOutcome("failure"), audit.WithFailureReason(reason), audit.WithMetadata(md)}
		}
		if auditErr := logger.Log(bg, action, audit.Actor{Type: audit.ActorTypeSystem}, audit.Resource{Type: "tenant", ID: in.TenantID}, opts...); auditErr != nil {
			authLogWarn("journey provision settle: audit log failed", zap.Error(auditErr), zap.String("action", action))
		}
	}
}

// journeyGRPCError maps a service failure onto the frozen-code
// preserving gRPC surface. The message always leads with the stable
// machine code; the canonical code is chosen for the gateway's
// existing translation (INVALID_ARGUMENT→400, UNAUTHENTICATED→401,
// everything else→502/503 generics with the code in the cause).
func journeyGRPCError(err error) error {
	je := journey.AsJourneyError(err)
	if je == nil {
		return status.Error(codes.Internal, "internal error")
	}
	msg := je.Code + ": " + je.Message
	fmt.Printf("[JourneyError] %s (message=%q)\n", msg, je.Message)
	switch je.Code {
	case journey.CodeInvalidSlug, journey.CodeValidationFailed, journey.CodeInvalidRole:
		return status.Error(codes.InvalidArgument, msg)
	case journey.CodeTenantNotFound:
		return status.Error(codes.NotFound, msg)
	case journey.CodeSlugTaken:
		return status.Error(codes.AlreadyExists, msg)
	case journey.CodeSlugLocked, journey.CodeInvalidTransition, journey.CodeUseRetry:
		return status.Error(codes.FailedPrecondition, msg)
	case journey.CodeUnauthorized:
		return status.Error(codes.Unauthenticated, msg)
	case journey.CodeForbidden:
		return status.Error(codes.PermissionDenied, msg)
	case journey.CodeProvisionStartFailed:
		return status.Error(codes.Internal, msg)
	default:
		return status.Error(codes.Internal, "internal error")
	}
}

// ---------------------------------------------------------------------------
// Proto conversions (journey shapes → tenant.proto shapes)
// ---------------------------------------------------------------------------

func journeyStatusToProto(s journey.TenantStatus) tenantv1.TenantStatus {
	switch s {
	case journey.StatusWizardInProgress:
		return tenantv1.TenantStatus_TENANT_STATUS_WIZARD_IN_PROGRESS
	case journey.StatusProvisioning:
		return tenantv1.TenantStatus_TENANT_STATUS_PROVISIONING
	case journey.StatusActive:
		return tenantv1.TenantStatus_TENANT_STATUS_ACTIVE
	case journey.StatusProvisioningFailed:
		return tenantv1.TenantStatus_TENANT_STATUS_PROVISIONING_FAILED
	case journey.StatusSuspended:
		return tenantv1.TenantStatus_TENANT_STATUS_SUSPENDED
	case journey.StatusDeleted:
		return tenantv1.TenantStatus_TENANT_STATUS_DELETED
	case journey.StatusAbandoned:
		return tenantv1.TenantStatus_TENANT_STATUS_ABANDONED
	default:
		return tenantv1.TenantStatus_TENANT_STATUS_UNSPECIFIED
	}
}

func journeyDetailToProto(d journey.TenantDetail) *tenantv1.TenantDetail {
	return &tenantv1.TenantDetail{
		Id:         d.ID,
		Slug:       d.Slug,
		Name:       d.Name,
		Status:     journeyStatusToProto(d.Status),
		Plan:       d.Plan,
		Industry:   d.Industry,
		Timezone:   d.Timezone,
		Currency:   d.Currency,
		Website:    d.Website,
		SchemaName: d.SchemaName,
		CreatedAt:  timestamppb.New(d.CreatedAt),
		UpdatedAt:  timestamppb.New(d.UpdatedAt),
	}
}

func journeyStepToProto(s journey.ProvisioningStep) *tenantv1.ProvisioningStep {
	return &tenantv1.ProvisioningStep{Name: s.Name, Status: s.Status, Error: s.Error}
}

func journeyInvitationToProto(v journey.InvitationView) *tenantv1.InvitationView {
	return &tenantv1.InvitationView{
		Id:        v.ID,
		Email:     v.Email,
		Role:      v.Role,
		Status:    v.Status,
		ExpiresAt: timestamppb.New(v.ExpiresAt),
		CreatedAt: timestamppb.New(v.CreatedAt),
	}
}

// ---------------------------------------------------------------------------
// RPCs
// ---------------------------------------------------------------------------

// SlugAvailable implements GET /v1/slugs/{slug}/available. Public —
// no bootstrap credential (ADR-011 fail-fast UX; the gateway
// rate-limits this edge).
func (s *JourneyGRPCServer) SlugAvailable(ctx context.Context, req *tenantv1.SlugAvailableRequest) (*tenantv1.SlugAvailableResponse, error) {
	if s == nil || s.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	slug := ""
	if req != nil {
		slug = req.GetSlug()
	}
	out, err := s.Svc.SlugAvailable(ctx, slug)
	if err != nil {
		return nil, journeyGRPCError(err)
	}
	resp := &tenantv1.SlugAvailableResponse{
		Slug:           out.Slug,
		Available:      out.Available,
		ReservationTtl: out.ReservationTTL,
	}
	if out.ReservedUntil != nil {
		resp.ReservedUntil = timestamppb.New(*out.ReservedUntil)
	}
	return resp, nil
}

// CreateTenant implements POST /v1/tenants — the slug reservation.
// Unbound bootstrap sessions only (one token → one row); the service
// binds jti→tenants.id at first success.
func (s *JourneyGRPCServer) CreateTenant(ctx context.Context, req *tenantv1.CreateTenantRequest) (*tenantv1.CreateTenantResponse, error) {
	sess, err := s.journeySession(ctx)
	if err != nil {
		return nil, err
	}
	var in journey.CreateTenantRequest
	var idemKey string
	if req != nil {
		in = journey.CreateTenantRequest{
			Name:       req.GetName(),
			Slug:       req.GetSlug(),
			AdminEmail: req.GetAdminEmail(),
			Industry:   req.GetIndustry(),
			Timezone:   req.GetTimezone(),
			Currency:   req.GetCurrency(),
			Website:    req.GetWebsite(),
		}
		idemKey = req.GetIdempotencyKey()
	}
	out, _, err := s.Svc.CreateTenant(ctx, sess, in, idemKey)
	if err != nil {
		if s.Audit != nil {
			code := journeyAuditFailureCode(err)
			reason := truncateAuditReason(err.Error())
			tenantID := journeyAuditTenantID(sess, in.Slug)
			md := journeyAuditMetadata(ctx, in.Slug, tenantID)
			md["code"] = code
			md["reason"] = reason
			if auditErr := s.Audit.Log(ctx, "tenant.created", audit.Actor{Type: audit.ActorTypeUser, ID: sess.Subject}, audit.Resource{Type: "tenant", ID: tenantID}, audit.WithOutcome("failure"), audit.WithFailureReason(reason), audit.WithMetadata(md)); auditErr != nil {
				authLogWarn("journey grpc create: audit log failed", zap.Error(auditErr), zap.String("action", "tenant.created"))
			}
		}
		return nil, journeyGRPCError(err)
	}
	if s.Audit != nil {
		if auditErr := s.Audit.Log(ctx, "tenant.created", audit.Actor{Type: audit.ActorTypeUser, ID: sess.Subject}, audit.Resource{Type: "tenant", ID: out.ID}, audit.WithOutcome("success"), audit.WithMetadata(journeyAuditMetadata(ctx, out.Slug, out.ID))); auditErr != nil {
			authLogWarn("journey grpc create: audit log failed", zap.Error(auditErr), zap.String("action", "tenant.created"))
		}
	}
	return &tenantv1.CreateTenantResponse{
		Id:     out.ID,
		Slug:   out.Slug,
		Name:   out.Name,
		Status: journeyStatusToProto(out.Status),
	}, nil
}

// GetTenant implements GET /v1/tenants/{slug}. Bound sessions may
// only read their own row.
func (s *JourneyGRPCServer) GetTenant(ctx context.Context, req *tenantv1.GetTenantRequest) (*tenantv1.GetTenantResponse, error) {
	sess, err := s.journeySession(ctx)
	if err != nil {
		return nil, err
	}
	slug := ""
	if req != nil {
		slug = req.GetSlug()
	}
	out, err := s.Svc.GetTenant(ctx, sess, slug)
	if err != nil {
		return nil, journeyGRPCError(err)
	}
	return &tenantv1.GetTenantResponse{Tenant: journeyDetailToProto(out)}, nil
}

// PatchTenant implements PATCH /v1/tenants/{slug} — field updates
// only, NEVER provisioning. The proto carries no rename member (the
// frozen wire shape has no slug field): Slug stays nil, so the core
// rename path is unreachable on this transport — renames arrive via
// the gateway REST unknown-member mapping only, and the service stays
// the authoritative slug_locked guard there.
func (s *JourneyGRPCServer) PatchTenant(ctx context.Context, req *tenantv1.PatchTenantRequest) (*tenantv1.PatchTenantResponse, error) {
	sess, err := s.journeySession(ctx)
	if err != nil {
		return nil, err
	}
	slug := ""
	var in journey.PatchTenantInput
	if req != nil {
		slug = req.GetSlug()
		in = journey.PatchTenantInput{
			PatchTenantRequest: journey.PatchTenantRequest{
				Name:     req.Name,
				Industry: req.Industry,
				Timezone: req.Timezone,
				Currency: req.Currency,
				Website:  req.Website,
				Plan:     req.Plan,
			},
		}
	}
	out, err := s.Svc.PatchTenant(ctx, sess, slug, in)
	if err != nil {
		if s.Audit != nil {
			code := journeyAuditFailureCode(err)
			reason := truncateAuditReason(err.Error())
			tenantID := journeyAuditTenantID(sess, slug)
			md := journeyAuditMetadata(ctx, slug, tenantID)
			md["code"] = code
			md["reason"] = reason
			if auditErr := s.Audit.Log(ctx, "tenant.updated", audit.Actor{Type: audit.ActorTypeUser, ID: sess.Subject}, audit.Resource{Type: "tenant", ID: tenantID}, audit.WithOutcome("failure"), audit.WithFailureReason(reason), audit.WithMetadata(md)); auditErr != nil {
				authLogWarn("journey grpc patch: audit log failed", zap.Error(auditErr), zap.String("action", "tenant.updated"))
			}
		}
		return nil, journeyGRPCError(err)
	}
	if s.Audit != nil {
		if auditErr := s.Audit.Log(ctx, "tenant.updated", audit.Actor{Type: audit.ActorTypeUser, ID: sess.Subject}, audit.Resource{Type: "tenant", ID: out.ID}, audit.WithOutcome("success"), audit.WithMetadata(journeyAuditMetadata(ctx, out.Slug, out.ID))); auditErr != nil {
			authLogWarn("journey grpc patch: audit log failed", zap.Error(auditErr), zap.String("action", "tenant.updated"))
		}
	}
	return &tenantv1.PatchTenantResponse{Tenant: journeyDetailToProto(out)}, nil
}

// GetStatus implements GET /v1/tenants/{slug}/status — the T4 polling
// endpoint. Steps come from the live workflow snapshot when an
// executor run exists, else the row-derived projection (see
// Service.GetStatus).
func (s *JourneyGRPCServer) GetStatus(ctx context.Context, req *tenantv1.GetStatusRequest) (*tenantv1.GetStatusResponse, error) {
	sess, err := s.journeySession(ctx)
	if err != nil {
		return nil, err
	}
	slug := ""
	if req != nil {
		slug = req.GetSlug()
	}
	out, err := s.Svc.GetStatus(ctx, sess, slug)
	if err != nil {
		return nil, journeyGRPCError(err)
	}
	steps := make([]*tenantv1.ProvisioningStep, 0, len(out.Steps))
	for _, st := range out.Steps {
		steps = append(steps, journeyStepToProto(st))
	}
	return &tenantv1.GetStatusResponse{
		Id:     out.ID,
		Slug:   out.Slug,
		Status: journeyStatusToProto(out.Status),
		Steps:  steps,
	}, nil
}

// Complete implements POST /v1/tenants/{slug}/complete — the ONLY
// wizard_in_progress → provisioning edge. The founder identity for
// the seed grant flows from the bootstrap session subject through
// the seam (TenantRef.CreatorUserID); wire statuses (202/200) are a
// gateway translation concern — the proto carries state only.
func (s *JourneyGRPCServer) Complete(ctx context.Context, req *tenantv1.CompleteRequest) (*tenantv1.CompleteResponse, error) {
	sess, err := s.journeySession(ctx)
	if err != nil {
		return nil, err
	}
	slug, idemKey := "", ""
	if req != nil {
		slug, idemKey = req.GetSlug(), req.GetIdempotencyKey()
	}
	out, _, err := s.Svc.CompleteTenant(ctx, sess, slug, idemKey)
	if err != nil {
		if s.Audit != nil {
			code := journeyAuditFailureCode(err)
			reason := truncateAuditReason(err.Error())
			tenantID := journeyAuditTenantID(sess, slug)
			md := journeyAuditMetadata(ctx, slug, tenantID)
			md["code"] = code
			md["reason"] = reason
			if auditErr := s.Audit.Log(ctx, "tenant.provisioning_started", audit.Actor{Type: audit.ActorTypeUser, ID: sess.Subject}, audit.Resource{Type: "tenant", ID: tenantID}, audit.WithOutcome("failure"), audit.WithFailureReason(reason), audit.WithMetadata(md)); auditErr != nil {
				authLogWarn("journey grpc complete: audit log failed", zap.Error(auditErr), zap.String("action", "tenant.provisioning_started"))
			}
		}
		return nil, journeyGRPCError(err)
	}
	if s.Audit != nil {
		if auditErr := s.Audit.Log(ctx, "tenant.provisioning_started", audit.Actor{Type: audit.ActorTypeUser, ID: sess.Subject}, audit.Resource{Type: "tenant", ID: out.ID}, audit.WithOutcome("success"), audit.WithMetadata(journeyAuditMetadata(ctx, out.Slug, out.ID))); auditErr != nil {
			authLogWarn("journey grpc complete: audit log failed", zap.Error(auditErr), zap.String("action", "tenant.provisioning_started"))
		}
	}
	return &tenantv1.CompleteResponse{
		Id:     out.ID,
		Slug:   out.Slug,
		Status: journeyStatusToProto(out.Status),
	}, nil
}

// Retry implements POST /v1/tenants/{slug}/retry — valid ONLY from
// provisioning_failed.
func (s *JourneyGRPCServer) Retry(ctx context.Context, req *tenantv1.RetryRequest) (*tenantv1.RetryResponse, error) {
	sess, err := s.journeySession(ctx)
	if err != nil {
		return nil, err
	}
	slug, idemKey := "", ""
	if req != nil {
		slug, idemKey = req.GetSlug(), req.GetIdempotencyKey()
	}
	out, _, err := s.Svc.RetryTenant(ctx, sess, slug, idemKey)
	if err != nil {
		if s.Audit != nil {
			code := journeyAuditFailureCode(err)
			reason := truncateAuditReason(err.Error())
			tenantID := journeyAuditTenantID(sess, slug)
			md := journeyAuditMetadata(ctx, slug, tenantID)
			md["code"] = code
			md["reason"] = reason
			if auditErr := s.Audit.Log(ctx, "tenant.provisioning_retry", audit.Actor{Type: audit.ActorTypeUser, ID: sess.Subject}, audit.Resource{Type: "tenant", ID: tenantID}, audit.WithOutcome("failure"), audit.WithFailureReason(reason), audit.WithMetadata(md)); auditErr != nil {
				authLogWarn("journey grpc retry: audit log failed", zap.Error(auditErr), zap.String("action", "tenant.provisioning_retry"))
			}
		}
		return nil, journeyGRPCError(err)
	}
	if s.Audit != nil {
		if auditErr := s.Audit.Log(ctx, "tenant.provisioning_retry", audit.Actor{Type: audit.ActorTypeUser, ID: sess.Subject}, audit.Resource{Type: "tenant", ID: out.ID}, audit.WithOutcome("success"), audit.WithMetadata(journeyAuditMetadata(ctx, out.Slug, out.ID))); auditErr != nil {
			authLogWarn("journey grpc retry: audit log failed", zap.Error(auditErr), zap.String("action", "tenant.provisioning_retry"))
		}
	}
	return &tenantv1.RetryResponse{
		Id:     out.ID,
		Slug:   out.Slug,
		Status: journeyStatusToProto(out.Status),
	}, nil
}

// CreateInvitation implements POST /v1/tenants/{slug}/invitations.
// The token travels via email/SMS only — the wire view is token-free
// by construction.
func (s *JourneyGRPCServer) CreateInvitation(ctx context.Context, req *tenantv1.CreateInvitationRequest) (*tenantv1.CreateInvitationResponse, error) {
	sess, err := s.journeySession(ctx)
	if err != nil {
		return nil, err
	}
	slug, idemKey := "", ""
	var in journey.CreateInvitationRequest
	if req != nil {
		slug, idemKey = req.GetSlug(), req.GetIdempotencyKey()
		in = journey.CreateInvitationRequest{Email: req.GetEmail(), Role: req.GetRole()}
	}
	out, _, err := s.Svc.CreateInvitation(ctx, sess, slug, in, idemKey)
	if err != nil {
		if s.Audit != nil {
			code := journeyAuditFailureCode(err)
			reason := truncateAuditReason(err.Error())
			tenantID := journeyAuditTenantID(sess, slug)
			md := journeyAuditMetadata(ctx, slug, tenantID)
			md["code"] = code
			md["reason"] = reason
			if auditErr := s.Audit.Log(ctx, "invitation.created", audit.Actor{Type: audit.ActorTypeUser, ID: sess.Subject}, audit.Resource{Type: "tenant", ID: tenantID}, audit.WithOutcome("failure"), audit.WithFailureReason(reason), audit.WithMetadata(md)); auditErr != nil {
				authLogWarn("journey grpc invite: audit log failed", zap.Error(auditErr), zap.String("action", "invitation.created"))
			}
		}
		return nil, journeyGRPCError(err)
	}
	if s.Audit != nil {
		tenantID := journeyAuditTenantID(sess, slug)
		md := journeyAuditMetadata(ctx, slug, tenantID)
		md["invitation_id"] = out.Invitation.ID
		md["role"] = out.Invitation.Role
		if auditErr := s.Audit.Log(ctx, "invitation.created", audit.Actor{Type: audit.ActorTypeUser, ID: sess.Subject}, audit.Resource{Type: "tenant", ID: tenantID}, audit.WithOutcome("success"), audit.WithMetadata(md)); auditErr != nil {
			authLogWarn("journey grpc invite: audit log failed", zap.Error(auditErr), zap.String("action", "invitation.created"))
		}
	}
	return &tenantv1.CreateInvitationResponse{Invitation: journeyInvitationToProto(out.Invitation)}, nil
}

// ListInvitations implements GET /v1/tenants/{slug}/invitations —
// token-free views only.
func (s *JourneyGRPCServer) ListInvitations(ctx context.Context, req *tenantv1.ListInvitationsRequest) (*tenantv1.ListInvitationsResponse, error) {
	sess, err := s.journeySession(ctx)
	if err != nil {
		return nil, err
	}
	slug := ""
	if req != nil {
		slug = req.GetSlug()
	}
	out, err := s.Svc.ListInvitations(ctx, sess, slug)
	if err != nil {
		return nil, journeyGRPCError(err)
	}
	views := make([]*tenantv1.InvitationView, 0, len(out.Invitations))
	for _, v := range out.Invitations {
		views = append(views, journeyInvitationToProto(v))
	}
	return &tenantv1.ListInvitationsResponse{Invitations: views}, nil
}
