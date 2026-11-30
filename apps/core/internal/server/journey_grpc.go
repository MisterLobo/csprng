package server

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	tenantv1 "github.com/csprng/core/internal/grpc/pb/csprng/tenant/v1"
	"github.com/csprng/core/internal/journey"
	"github.com/csprng/core/internal/provision"
	"github.com/google/uuid"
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

	// TenantAssertionDirectory resolves the tenant channel by slug for
	// the tenant-admin assertion gate (TKT-352b). Nil → the tenant-admin
	// path fails closed (Unavailable); the bootstrap path is untouched.
	TenantAssertionDirectory authz.TenantDirectory
	// TenantAssertionIndexer folds the assertion's anchor email to the
	// blind-index tag (the same bus the invitation pipeline rides —
	// never a plaintext email compare). Nil → tenant-admin path fails
	// closed (Unavailable).
	TenantAssertionIndexer authz.BlindIndexer
	// TenantAssertionAnchors resolves the blind-index tag to the anchor
	// public.users id. Nil → tenant-admin path fails closed.
	TenantAssertionAnchors authz.BlindIndexUserResolver
	// TenantAssertionRoles reads the DERIVED tenant user id's ACTIVE
	// roles inside the channel (memberships read, revoked_at IS NULL —
	// no ident-row requirement). Nil → tenant-admin path fails closed.
	TenantAssertionRoles authz.TenantRolesByUserIDStore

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
// TKT-316m: the optional platform audit logger rides the composition —
// JourneyAudit wires the service-layer emit (Complete/Retry/Reap) and the
// settle-site emit (WireProvisioning → SettleTenantRow). Nil keeps the
// emit warn-logged and unminting (fail-closed, never panics).
func newJourneyService(registry *authz.BootstrapRegistry, cfg *config.Config, platformAudit ...audit.AuditLogger) *journey.Service {
	var journeyAudit audit.AuditLogger
	if len(platformAudit) > 0 {
		journeyAudit = platformAudit[0]
	}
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
	var tenants journey.TenantStore
	// TKT-380: the invite step is the single success status writer. The
	// forward declaration lets the closure capture the fully-built service
	// (assigned below, before any workflow runs) so the final write goes
	// through Service.ApplyInviteFinalStatus — the lifecycle seam over the
	// row-writing store, with a verified post-write re-read.
	var svc *journey.Service
	// TKT-377: the final provisioning step is the noop invite-email
	// send. This is the same env-gated TKT-099 seam as Service.Mail —
	// dev prints, prod is silent — re-derived from the tenant row
	// process-locally so no recipient PII enters workflow history.
	mail := journey.NewNoopEmailSenderFromEnv()
	sendInviteEmail := func(ctx context.Context, tenantID string) error {
		if tenants == nil {
			return fmt.Errorf("journey email: no tenant store wired")
		}
		t, err := tenants.FindByID(ctx, tenantID)
		if err != nil {
			return err
		}
		if t == nil {
			return fmt.Errorf("journey email: no tenant row for %s", tenantID)
		}
		if err := mail.Send(ctx, t.AdminEmail, "Tenant invitation", "Your tenant "+t.Slug+" is ready. Accept at "+journey.DefaultInviteAcceptPath); err != nil {
			return err
		}
		// Email success is the precondition for the final Phase 1 write.
		// Failure here fails the activity/run (fail closed): the row is
		// never reported as pending_accept unless the CAS landed and the
		// re-read confirmed it.
		return svc.ApplyInviteFinalStatus(ctx, tenantID)
	}
	deps := journey.ExecutorDepsFromProvisioner(provisioner, journey.DefaultRetryPolicy())
	deps.SendEmail = sendInviteEmail
	// TKT-368a: the registered Temporal activities re-derive slug from
	// the tenants row instead of carrying it in history (AC6). The
	// in-process executor below stays a test/dev fixture, not the live path.
	temporalDeps := journey.ActivityDeps{
		RunStep: func(ctx context.Context, tenantID string, step provision.StepName) error {
			t, err := tenants.FindByID(ctx, tenantID)
			if err != nil {
				return err
			}
			if t == nil {
				return fmt.Errorf("journey: no tenant row for %s", tenantID)
			}
			return provisioner.RunStep(ctx, step, t.Slug)
		},
		// TKT-377: final recorded step; the noop sender is process-local.
		SendEmail: sendInviteEmail,
		Settle: func(ctx context.Context, in journey.SettleInput) error {
			res := journey.WorkflowResult{Succeeded: in.Succeeded, TenantID: in.TenantID}
			return journey.SettleTenantRow(ctx, tenants, journey.ProvisionWorkflowInput{TenantID: in.TenantID}, res, journeyAudit)
		},
	}
	exec := journey.NewInProcessExecutor(deps)
	// TKT-087 settle-back: terminal workflow results must settle the
	// tenant row on failure (provisioning → provisioning_failed); success is
	// written by the invite step (provisioning → pending_accept, TKT-380).
	// A bare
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
		svc = &journey.Service{
			Tenants:      tenants,
			Invitations:  journey.NewBunInvitationStore(db),
			Idem:         journey.NewBunIdempotencyStore(db),
			Registry:     reg,
			Provisioner:  journey.WireProvisioning(exec, tenants, onSettleErr, journeyAudit),
			Exec:         exec,
			TemporalDeps: temporalDeps,
			Cfg:          journey.Config{},
			JourneyAudit: journeyAudit,
			// TKT-099: invite delivery defaults to the env-gated
			// console-print noop (silent in prod — see
			// journey/email.go redaction rule).
			Mail: mail,
		}
		return svc
	}

	tenants = journey.NewMemTenantStore()
	svc = &journey.Service{
		Tenants:      tenants,
		Invitations:  journey.NewMemInvitationStore(),
		Idem:         journey.NewMemIdempotencyStore(),
		Registry:     registry,
		Provisioner:  journey.WireProvisioning(exec, tenants, onSettleErr, journeyAudit),
		Exec:         exec,
		TemporalDeps: temporalDeps,
		Cfg:          journey.Config{},
		JourneyAudit: journeyAudit,
		// TKT-099: invite delivery defaults to the env-gated
		// console-print noop (silent in prod — see
		// journey/email.go redaction rule).
		Mail: mail,
	}
	return svc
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

// tenantAssertionDeniedEnvelope is the ONE envelope every tenant-admin
// denial on this surface carries — tid mismatch, slug mismatch,
// unresolvable slug, missing/revoked membership, wrong role class — so
// the wire cannot distinguish "no such tenant" from "not your tenant"
// from "not org_admin". One code (PermissionDenied → 404 at the ops
// edge), one body, byte-for-byte.
const tenantAssertionDeniedEnvelope = "permission_denied: tenant-admin access denied"

// tenantAssertionUnauthenticatedEnvelope is the envelope for a
// present-but-invalid assertion. Deliberately the same shape the
// bootstrap path uses for a rogue bearer.
const tenantAssertionUnauthenticatedEnvelope = "unauthorized: invalid or expired credential"

// journeyAssertionFromMetadata extracts the assertion the ops edge
// forwarded for a tenant-admin call. Empty on absent/malformed (the
// caller denies generically — never echo the material).
func journeyAssertionFromMetadata(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	for _, v := range md.Get("x-tenant-assertion") {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

// journeySession validates the incoming credential and returns the
// session the service scopes to the bound row. A present
// tenant-admin assertion (metadata key set) is verified FIRST and
// never falls back to the bootstrap bearer for the same call; an
// absent assertion falls back to ValidateBootstrapCredential unchanged
// (operator wizard posture at HEAD). slug is the request's `{slug}`
// binding (empty for slugless RPCs); tenantAdminAllowed pins whether
// this RPC may be served on the tenant-admin path at all — false denies
// every assertion unconditionally (operator-only RPCs: complete, retry,
// create). Missing/malformed/invalid material is UNAUTHENTICATED with a
// generic body (no oracle — a probe learns nothing); assertion-path
// authorization failures are PermissionDenied; store failures are
// Unavailable; the service's own-row verdicts (forbidden) keep their
// frozen additive codes.
func (s *JourneyGRPCServer) journeySession(ctx context.Context, slug string, tenantAdminAllowed bool) (*authz.BootstrapSession, error) {
	if s == nil || s.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if raw := journeyAssertionFromMetadata(ctx); raw != "" {
		sess, err := authz.ValidateTenantSession(raw)
		if err != nil {
			if errors.Is(err, authz.ErrTenantSessionUnavailable) {
				authLogWarn("journey grpc: tenant assertion verifier unavailable",
					zap.String("fingerprint", authz.TokenFingerprint(raw)))
				return nil, status.Error(codes.Unavailable, "internal error")
			}
			authLogWarn("journey grpc: tenant assertion denied",
				zap.String("fingerprint", authz.TokenFingerprint(raw)))
			return nil, status.Error(codes.Unauthenticated, tenantAssertionUnauthenticatedEnvelope)
		}
		if !tenantAdminAllowed {
			authLogWarn("journey grpc: tenant assertion on an operator-only rpc denied",
				zap.String("fingerprint", authz.TokenFingerprint(raw)), zap.String("slug", slug))
			return nil, status.Error(codes.PermissionDenied, tenantAssertionDeniedEnvelope)
		}
		if err := s.tenantAssertionGate(ctx, sess, slug); err != nil {
			return nil, err
		}
		// TKT-384: the gate above runs FIRST (tid/slug echo + active
		// b2.org_admin membership). Only then is the assertion's role
		// literal parsed into the typed capability carried to the
		// service; an invalid role fails closed with the one generic
		// assertion envelope, never a role-shaped oracle.
		role, err := authz.ParseRole(sess.Role)
		if err != nil {
			authLogWarn("journey grpc: tenant assertion has invalid role",
				zap.String("fingerprint", authz.TokenFingerprint(raw)))
			return nil, status.Error(codes.Unauthenticated, tenantAssertionUnauthenticatedEnvelope)
		}
		// The tenant-admin session rides the same BootstrapSession
		// carrier: Subject is the assertion's NormalizeEmail-folded
		// anchor email (a distinguishable Subject class — bootstrap
		// subjects are always UUIDs), BoundTenantID carries the tid
		// (the registry never binds it on this path), and Roles carries
		// the typed assertion role (b2.org_admin → ActJourneyComplete).
		return &authz.BootstrapSession{
			Subject:       sess.Subject,
			JTI:           sess.JTI,
			BoundTenantID: sess.TID.String(),
			Expiry:        sess.Expiry,
			IssuedAt:      sess.IssuedAt,
			Roles:         []authz.Role{role},
		}, nil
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

// tenantAssertionDeps are the four seams the tenant-admin assertion
// gate needs. The journey server and the catalog-admin server both
// carry them verbatim; the gate itself is shared (see below) so the
// two surfaces can never drift on the denial envelopes.
type tenantAssertionDeps struct {
	Directory authz.TenantDirectory
	Indexer   authz.BlindIndexer
	Anchors   authz.BlindIndexUserResolver
	Roles     authz.TenantRolesByUserIDStore
}

// tenantAssertionGate runs the assertion-to-request echo check and the
// membership check, BEFORE any domain call on a slug-bound RPC.
// Denial envelopes are indistinguishable by design
// (see tenantAssertionDeniedEnvelope): unresolvable slug, tid mismatch,
// slug mismatch, missing/revoked membership, or a role literal other
// than b2.org_admin all deny with the same bytes. Store failures are
// Unavailable (MapError → 502), never PermissionDenied. On success the
// resolved channel is returned so callers bind tenancy to the ROW the
// gate just authorized — never to a second, independent read.
func tenantAssertionGate(ctx context.Context, deps tenantAssertionDeps, sess *authz.TenantSession, slug string) (authz.TenantChannel, error) {
	if deps.Directory == nil || deps.Indexer == nil ||
		deps.Anchors == nil || deps.Roles == nil {
		// Misconfiguration is our fault: fail closed as Unavailable,
		// never as a credential verdict.
		return authz.TenantChannel{}, status.Error(codes.Unavailable, "internal error")
	}
	// Resolve the tenant channel by slug — the same handle shape the
	// accept ceremony uses (row-derived schema cross-checked against
	// the naming rule at the resolver, so a hand-edited row cannot
	// route the memberships read into the wrong schema). This is an
	// AUTHENTICATED door (valid tenant assertion + active b2.org_admin
	// membership below), so a freshly-accepted tenant at pending_accept
	// must resolve here — it is NOT the no-oracle enroll/login door,
	// which keeps the active-only default.
	ch, err := authz.ResolveTenantChannel(ctx, deps.Directory, slug, "active", "pending_accept", "wizard_in_progress", "provisioning", "pending", "provisioning_failed", "waiting_for_payment", "past_due", "payment_failed")
	if err != nil {
		if errors.Is(err, authz.ErrEnrollmentDenied) || errors.Is(err, authz.ErrEnrollmentInvalid) {
			// Unknown/inactive/malformed slug collapses onto the one
			// envelope — no existence oracle.
			return authz.TenantChannel{}, status.Error(codes.PermissionDenied, tenantAssertionDeniedEnvelope)
		}
		return authz.TenantChannel{}, status.Error(codes.Unavailable, "internal error")
	}
	// (i) The assertion must name THIS channel — byte-slice compare.
	if !bytes.Equal(ch.TenantID[:], sess.TID[:]) {
		return authz.TenantChannel{}, status.Error(codes.PermissionDenied, tenantAssertionDeniedEnvelope)
	}
	// (ii) The assertion must echo the path slug — ordinal compare, no
	// folding, no case-insensitivity.
	if sess.TenantSlug != slug {
		return authz.TenantChannel{}, status.Error(codes.PermissionDenied, tenantAssertionDeniedEnvelope)
	}
	ok, err := tenantAssertionOrgAdmin(ctx, ch, sess.Subject, deps.Indexer, deps.Anchors, deps.Roles)
	if err != nil {
		authLogWarn("tenant assertion membership lookup failed", zap.Error(err))
		return authz.TenantChannel{}, status.Error(codes.Unavailable, "internal error")
	}
	if !ok {
		return authz.TenantChannel{}, status.Error(codes.PermissionDenied, tenantAssertionDeniedEnvelope)
	}
	return ch, nil
}

// tenantAssertionGate is the journey-side carrier of the shared
// assertion gate: it bundles the server's four seams once and defers
// to tenantAssertionGate. Kept as a method so the five slug-bound
// journey call sites read unchanged. The resolved channel is discarded
// — the journey domains resolve their own bindings.
func (s *JourneyGRPCServer) tenantAssertionGate(ctx context.Context, sess *authz.TenantSession, slug string) error {
	_, err := tenantAssertionGate(ctx, tenantAssertionDeps{
		Directory: s.TenantAssertionDirectory,
		Indexer:   s.TenantAssertionIndexer,
		Anchors:   s.TenantAssertionAnchors,
		Roles:     s.TenantAssertionRoles,
	}, sess, slug)
	return err
}

// tenantAssertionOrgAdmin verifies the assertion's anchor identity
// holds an ACTIVE b2.org_admin membership in ch. The email → anchor leg
// rides the same blind-index bus the invitation pipeline uses
// (BlindIndexEmailLookup → LookupUserIDByBlindIndex), never a plaintext
// email compare; the derivation is the v5 DeriveTenantUserID (TKT-352b
// decision log, 2026-11-12: v5, NOT sha — the org-admin seats are
// enrollment-seeded on the v5 plane). The membership read is the
// channel-scoped active-roles read (memberships, revoked_at IS NULL);
// a revoked or member-class grant denies.
func tenantAssertionOrgAdmin(ctx context.Context, ch authz.TenantChannel, anchorEmail string, indexer authz.BlindIndexer, anchors authz.BlindIndexUserResolver, roles authz.TenantRolesByUserIDStore) (bool, error) {
	tag, err := indexer.BlindIndexEmailLookup(ctx, authz.NormalizeEmail(anchorEmail))
	if err != nil {
		return false, fmt.Errorf("tenant assertion membership: blind index hmac: %w", err)
	}
	if tag == "" {
		return false, fmt.Errorf("tenant assertion membership: blind index returned an empty tag")
	}
	anchorID, err := anchors.LookupUserIDByBlindIndex(ctx, tag)
	if err != nil {
		if errors.Is(err, authz.ErrUserNotFound) {
			// No such human in the anchor: indistinguishable from
			// "no membership" — denial, not an outage.
			return false, nil
		}
		return false, fmt.Errorf("tenant assertion membership: anchor lookup: %w", err)
	}
	if anchorID == uuid.Nil {
		return false, nil
	}
	derived, err := authz.DeriveTenantUserID(anchorID, ch)
	if err != nil {
		return false, fmt.Errorf("tenant assertion membership: derive tenant user id: %w", err)
	}
	granted, err := roles.TenantRolesByUserID(ctx, ch, derived)
	if err != nil {
		return false, fmt.Errorf("tenant assertion membership: roles read: %w", err)
	}
	for _, r := range granted {
		if r == authz.Role("b2.org_admin") {
			return true, nil
		}
	}
	return false, nil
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
	case journey.CodeSlugLocked, journey.CodeInvalidTransition, journey.CodeUseRetry, journey.CodePlanConfirmRefused:
		return status.Error(codes.FailedPrecondition, msg)
	case journey.CodeUnauthorized:
		return status.Error(codes.Unauthenticated, msg)
	case journey.CodePaymentBackendUnavailable:
		return status.Error(codes.Unavailable, msg)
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
	case journey.StatusPending:
		return tenantv1.TenantStatus_TENANT_STATUS_PENDING
	case journey.StatusPendingAccept:
		return tenantv1.TenantStatus_TENANT_STATUS_PENDING_ACCEPT
	case journey.StatusWaitForPayment:
		return tenantv1.TenantStatus_TENANT_STATUS_WAITING_FOR_PAYMENT
	case journey.StatusPastDue:
		return tenantv1.TenantStatus_TENANT_STATUS_PAST_DUE
	case journey.StatusPaymentFailed:
		return tenantv1.TenantStatus_TENANT_STATUS_PAYMENT_FAILED
	default:
		return tenantv1.TenantStatus_TENANT_STATUS_UNSPECIFIED
	}
}

func journeyDetailToProto(d journey.TenantDetail) *tenantv1.TenantDetail {
	subscriptionPresent := d.SubscriptionPresent
	paymentMethodPresent := d.PaymentMethodPresent
	return &tenantv1.TenantDetail{
		Id:                   d.ID,
		Slug:                 d.Slug,
		Name:                 d.Name,
		Status:               journeyStatusToProto(d.Status),
		Plan:                 d.Plan,
		Industry:             d.Industry,
		Timezone:             d.Timezone,
		Currency:             d.Currency,
		Website:              d.Website,
		SchemaName:           d.SchemaName,
		CreatedAt:            timestamppb.New(d.CreatedAt),
		UpdatedAt:            timestamppb.New(d.UpdatedAt),
		SubscriptionPresent:  &subscriptionPresent,  // mask-only presence; raw id never leaves core
		PaymentMethodPresent: &paymentMethodPresent, // mask-only presence; raw id never leaves core
	}
}

// classToProto maps the nullable tenant-class discriminant onto the wire
// (TKT-316z R11): 1 = tenant-as-org, 2 = tenant-market-operator, nil =
// legacy/out-of-lane row → 0. The value is already on the row read by
// GetTenant/GetStatus, so no join is needed on either read path.
func classToProto(c *int) int32 {
	if c == nil {
		return 0
	}
	return int32(*c)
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
		logCoreExit("tenant.SlugAvailable", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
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
			Class:      int(req.GetClass()),
		}
		idemKey = req.GetIdempotencyKey()
	}
	sess, err := s.journeySession(ctx, in.Slug, false)
	if err != nil {
		logCoreExit("tenant.CreateTenant", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, err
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
	slug := ""
	if req != nil {
		slug = req.GetSlug()
	}
	sess, err := s.journeySession(ctx, slug, true)
	if err != nil {
		logCoreExit("tenant.GetTenant", coreReasonAuthClaimDenied, coreCauseMissingClaim, coreStatusUnauthenticated)
		return nil, err
	}
	out, err := s.Svc.GetTenant(ctx, sess, slug)
	if err != nil {
		return nil, journeyGRPCError(err)
	}
	return &tenantv1.GetTenantResponse{Tenant: journeyDetailToProto(out), Class: classToProto(out.Class)}, nil
}

// PatchTenant implements PATCH /v1/tenants/{slug} — field updates
// only, NEVER provisioning. The proto carries no rename member (the
// frozen wire shape has no slug field): Slug stays nil, so the core
// rename path is unreachable on this transport — renames arrive via
// the gateway REST unknown-member mapping only, and the service stays
// the authoritative slug_locked guard there.
func (s *JourneyGRPCServer) PatchTenant(ctx context.Context, req *tenantv1.PatchTenantRequest) (*tenantv1.PatchTenantResponse, error) {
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
	sess, err := s.journeySession(ctx, slug, true)
	if err != nil {
		logCoreExit("tenant.PatchTenant", coreReasonAuthClaimDenied, coreCauseMissingClaim, coreStatusUnauthenticated)
		return nil, err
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
	// TKT-368b / ADR-049a D2-R2 row 8 (`:128`) — the payment fact is DECIDED at
	// this confirm seam (ADR-012a D6: the single granting surface is
	// `patchTenant(slug, { plan })` over the ADR-041 carrier, the plan
	// confirm/change at the tenant-SaaS subscription). A successful
	// plan-carrying patch fires the pinned phase-2 transition
	// `waiting_for_payment → wizard_in_progress` through the lifecycle seam.
	// `invoice.*` / `customer.subscription.*` are corroborating telemetry only
	// (ADR-011a `:46`) — never a webhook trigger. Fail closed: a
	// refused/undecidable/CAS-miss/lifecycle-store failure is an our-side
	// availability failure, never a 200 confirm with a stuck row. The wire
	// message stays generic (no tenant id, plan, email or store detail).
	// Plan-less patches are ordinary field updates and never fire this edge.
	if req != nil && req.Plan != nil {
		if err := s.Svc.ApplyPaymentCapturedStatus(ctx, out.ID); err != nil {
			return nil, status.Error(codes.Unavailable, "internal error")
		}
	}
	return &tenantv1.PatchTenantResponse{Tenant: journeyDetailToProto(out)}, nil
}

// GetStatus implements GET /v1/tenants/{slug}/status — the T4 polling
// endpoint. Steps come from the live workflow snapshot when an
// executor run exists, else the row-derived projection (see
// Service.GetStatus).
// CreatePaymentSetupIntent implements POST /v1/tenants/{slug}/payment/setup-intent
// (TKT-316g) — the first-admin money gate: mints the SetupIntent the
// browser confirms. The client secret is returned; nothing upstream of
// the caller logs or stores it. Tenant-origin `b2.org_admin` of the
// addressed tenant AND tenant stage ∈ {wizard_in_progress, provisioning}
// — otherwise fail-closed refusal, no grant, no write.
func (s *JourneyGRPCServer) CreatePaymentSetupIntent(ctx context.Context, req *tenantv1.CreatePaymentSetupIntentRequest) (*tenantv1.CreatePaymentSetupIntentResponse, error) {
	slug, idemKey := "", ""
	if req != nil {
		slug, idemKey = req.GetSlug(), req.GetIdempotencyKey()
	}
	sess, err := s.journeySession(ctx, slug, true)
	if err != nil {
		logCoreExit("tenant.CreatePaymentSetupIntent", coreReasonAuthClaimDenied, coreCauseMissingClaim, coreStatusUnauthenticated)
		return nil, err
	}
	out, err := s.Svc.CreatePaymentSetupIntent(ctx, sess, slug, idemKey)
	if err != nil {
		return nil, journeyGRPCError(err)
	}
	return &tenantv1.CreatePaymentSetupIntentResponse{ClientSecret: out.ClientSecret}, nil
}

// SavePaymentMethod implements POST /v1/tenants/{slug}/payment/save-method
// (TKT-316g) — stores the confirmed pm id (mask-only thereafter, no
// other row fields patched) and fires the ordinary SaaS subscription
// against the operator-pinned plan cell read back from the tenant
// record. Same window binding as CreatePaymentSetupIntent.
func (s *JourneyGRPCServer) SavePaymentMethod(ctx context.Context, req *tenantv1.SavePaymentMethodRequest) (*tenantv1.SavePaymentMethodResponse, error) {
	slug, pmID, idemKey := "", "", ""
	if req != nil {
		slug, pmID, idemKey = req.GetSlug(), req.GetPaymentMethodId(), req.GetIdempotencyKey()
	}
	sess, err := s.journeySession(ctx, slug, true)
	if err != nil {
		logCoreExit("tenant.SavePaymentMethod", coreReasonAuthClaimDenied, coreCauseMissingClaim, coreStatusUnauthenticated)
		return nil, err
	}
	out, err := s.Svc.SavePaymentMethod(ctx, sess, slug, pmID, idemKey)
	if err != nil {
		return nil, journeyGRPCError(err)
	}
	return &tenantv1.SavePaymentMethodResponse{Saved: out.Saved}, nil
}

// UpdateCustomerDetails implements POST /v1/tenants/{slug}/payment/customer-details
// (TKT-316g / ADR-027b D15/D16 Deferred row 7): the dedicated PRE-confirm
// seam. The page calls this before confirmSetup consumes the single-use
// token, so the live token still carries the Payment Element's billing
// name/email. Only the OPAQUE ctoken_ ref crosses our wire — never PII;
// nothing here logs or echoes the token ref or the retrieved details.
// Same window binding as SavePaymentMethod.
func (s *JourneyGRPCServer) UpdateCustomerDetails(ctx context.Context, req *tenantv1.UpdateCustomerDetailsRequest) (*tenantv1.UpdateCustomerDetailsResponse, error) {
	slug, tokenID, idemKey := "", "", ""
	if req != nil {
		slug, tokenID, idemKey = req.GetSlug(), req.GetConfirmationTokenId(), req.GetIdempotencyKey()
	}
	sess, err := s.journeySession(ctx, slug, true)
	if err != nil {
		logCoreExit("tenant.UpdateCustomerDetails", coreReasonAuthClaimDenied, coreCauseMissingClaim, coreStatusUnauthenticated)
		return nil, err
	}
	out, err := s.Svc.UpdateCustomerDetails(ctx, sess, slug, tokenID, idemKey)
	if err != nil {
		return nil, journeyGRPCError(err)
	}
	return &tenantv1.UpdateCustomerDetailsResponse{Updated: out.Updated}, nil
}

// ValidateBootstrap (TKT-316z / ADR-027a D3, F-SUB-RPC) implements the
// read-only verify the ops edge calls at its own-row admit seam. Empty
// request — the bootstrap bearer rides `authorization: Bearer …` gRPC
// metadata exactly as every other RPC on this service. The response
// carries exactly the five pinned fields; it never carries the raw
// credential, the claims payload, or a signature field.
//
// Fail-closed on every path (AC4): absent/malformed bearer, parse
// denial, expired or revoked credential, registry lookup failure —
// all map to Unauthenticated with the one undiscriminated envelope.
// The B1 bootstrap class is the only class that can validate on this
// path (R15): a B2-pattern credential never parses here and is refused
// wholesale — this RPC mints no tenant-scope admission anywhere.
func (s *JourneyGRPCServer) ValidateBootstrap(ctx context.Context, req *tenantv1.ValidateBootstrapRequest) (*tenantv1.ValidateBootstrapResponse, error) {
	if s == nil || s.Svc == nil {
		logCoreExit("tenant.ValidateBootstrap", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	_ = req // empty request by contract — never inspected
	raw := journeyBearerFromMetadata(ctx)
	if raw == "" {
		return nil, status.Error(codes.Unauthenticated, "unauthorized: bootstrap credential required")
	}
	sess, err := authz.ValidateBootstrapCredential(raw, s.Bootstrap, s.Svc.Registry)
	if err != nil {
		authLogWarn("journey grpc: ValidateBootstrap denied",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return nil, status.Error(codes.Unauthenticated, "unauthorized: invalid or expired credential")
	}
	return &tenantv1.ValidateBootstrapResponse{
		Subject:       sess.Subject,
		Jti:           sess.JTI,
		BoundTenantId: sess.BoundTenantID,
		ExpiryUnix:    sess.Expiry,
		IssuedAtUnix:  sess.IssuedAt,
	}, nil
}

func (s *JourneyGRPCServer) GetStatus(ctx context.Context, req *tenantv1.GetStatusRequest) (*tenantv1.GetStatusResponse, error) {
	slug := ""
	if req != nil {
		slug = req.GetSlug()
	}
	sess, err := s.journeySession(ctx, slug, true)
	if err != nil {
		logCoreExit("tenant.GetStatus", coreReasonAuthClaimDenied, coreCauseMissingClaim, coreStatusUnauthenticated)
		return nil, err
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
		Class:  classToProto(out.Class), // TKT-316z R11: discriminant rides GetStatus
	}, nil
}

// Complete implements POST /v1/tenants/{slug}/complete — the ONLY
// wizard_in_progress → provisioning edge. The founder identity for
// the seed grant flows from the bootstrap session subject through
// the seam (TenantRef.CreatorUserID); wire statuses (202/200) are a
// gateway translation concern — the proto carries state only.
func (s *JourneyGRPCServer) Complete(ctx context.Context, req *tenantv1.CompleteRequest) (*tenantv1.CompleteResponse, error) {
	slug, idemKey := "", ""
	if req != nil {
		slug, idemKey = req.GetSlug(), req.GetIdempotencyKey()
	}
	// TKT-383: /complete is the tenant-admin completion CTA. A validated
	// first-admin `b2.org_admin` assertion is admitted here (ADR-011a D11:
	// complete is an alias for active); the tenantAssertionGate still
	// enforces tid/slug echo + active b2.org_admin membership. The
	// bootstrap/operator leg is unchanged.
	sess, err := s.journeySession(ctx, slug, true)
	if err != nil {
		logCoreExit("tenant.Complete", coreReasonAuthClaimDenied, coreCauseMissingClaim, coreStatusUnauthenticated)
		return nil, err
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
	slug, idemKey := "", ""
	if req != nil {
		slug, idemKey = req.GetSlug(), req.GetIdempotencyKey()
	}
	sess, err := s.journeySession(ctx, slug, false)
	if err != nil {
		logCoreExit("tenant.Retry", coreReasonAuthClaimDenied, coreCauseMissingClaim, coreStatusUnauthenticated)
		return nil, err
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
	slug, idemKey := "", ""
	var in journey.CreateInvitationRequest
	if req != nil {
		slug, idemKey = req.GetSlug(), req.GetIdempotencyKey()
		in = journey.CreateInvitationRequest{Email: req.GetEmail(), Role: req.GetRole()}
	}
	sess, err := s.journeySession(ctx, slug, true)
	if err != nil {
		logCoreExit("tenant.CreateInvitation", coreReasonAuthClaimDenied, coreCauseMissingClaim, coreStatusUnauthenticated)
		return nil, err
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
	slug := ""
	if req != nil {
		slug = req.GetSlug()
	}
	sess, err := s.journeySession(ctx, slug, true)
	if err != nil {
		return nil, err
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
