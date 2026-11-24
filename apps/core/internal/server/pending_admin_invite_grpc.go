package server

// TKT-277j — ResolvePendingInvite / GetPendingAdminInvites on
// TenantJourneyService (core :50051, mesh-internal only).
//
// The Ops admin accept endpoints need CLI-issued b2.org_admin invites
// (public.pending_admin_invites, models.PendingAdminInvite) keyed by
// token hash in the edge store. The row's plaintext `email` column is
// always empty (the CLI writes it empty; send_invite.go) — plaintext lives
// only in `encrypted_email` (L3 `pii-email` ciphertext). Core therefore
// decrypts server-side via Transit and returns only plaintext fields:
//
//	ResolvePendingInvite:    { TenantId, Role, Email, ExpiresAt }
//	GetPendingAdminInvites:  { Token, TenantId, Role, Email, ExpiresAt }[]
//
// No Consumed field: pending rows are destroyed on accept, so absence
// from the enumeration IS consumed. TenantId is resolved from the row's
// tenant_slug via Svc.Tenants.FindBySlug; an unresolvable slug fails
// closed (the row is skipped / NotFound — never a fabricated id).
// The raw token is never logged and, for ResolvePendingInvite, is not
// present in the response at all. Ops keys records solely by
// AdminAcceptDenial.HashToken(token) on its side.
//
// Transport posture matches TenantJourneyGrpcBackend (D6(d)):
// mesh-internal, GrpcChannel insecure, no app-layer TLS, mesh-managed
// mTLS. No bootstrap session is required here: this is a mesh-internal
// enumeration/resolution surface for the Ops adapter, not a tenant
// journey act, and the adapter presents no bootstrap bearer.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/csprng/core/internal/authz"
	tenantv1 "github.com/csprng/core/internal/grpc/pb/csprng/tenant/v1"
	"github.com/csprng/core/internal/journey"
	"github.com/csprng/core/internal/openbao"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// acceptGRPCErrorClass reduces the AcceptInviteFn outcome to a fixed class
// via errors.Is — the error's own message is never logged (it may carry
// store detail). The token is identified only by its SHA-256 fingerprint.
func acceptGRPCErrorClass(err error) string {
	switch {
	case err == nil:
		return "none"
	case errors.Is(err, authz.ErrEmailAlreadyTaken):
		return "already_taken"
	case errors.Is(err, authz.ErrInvitationExpired):
		return "expired"
	case errors.Is(err, authz.ErrEnrollmentDenied):
		return "denied"
	case errors.Is(err, authz.ErrEnrollmentInvalid):
		return "invalid"
	case errors.Is(err, authz.ErrEnrollmentUnavailable):
		return "unavailable"
	default:
		return "other"
	}
}

// pendingAdminInviteRow is the explicit-shape read of one
// public.pending_admin_invites row (never SELECT *; the plaintext
// Email column is carried only to mirror the model — it is always empty
// from the CLI and is NEVER returned; the bound email comes from
// decrypting EncryptedEmail).
type pendingAdminInviteRow struct {
	ID             string
	TenantSlug     string
	Email          string
	EncryptedEmail []byte
	Role           string
	Token          string
	ExpiresAt      time.Time
}

const selectPendingAdminInvitesSQL = `
SELECT id::text, tenant_slug, email, encrypted_email, role, token, expires_at
FROM public.pending_admin_invites
WHERE expires_at > NOW()
`

const selectPendingAdminInviteByTokenSQL = `
SELECT id::text, tenant_slug, email, encrypted_email, role, token, expires_at
FROM public.pending_admin_invites
WHERE token = ? AND expires_at > NOW()
`

func (s *JourneyGRPCServer) pendingRows(ctx context.Context) ([]pendingAdminInviteRow, error) {
	if s.PendingList != nil {
		return s.PendingList(ctx)
	}
	if s.PendingDB == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	var rows []pendingAdminInviteRow
	err := s.PendingDB.NewRaw(selectPendingAdminInvitesSQL).Scan(ctx, &rows)
	if err != nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	return rows, nil
}

func (s *JourneyGRPCServer) pendingByToken(ctx context.Context, token string) (*pendingAdminInviteRow, error) {
	if token == "" {
		return nil, status.Error(codes.NotFound, "invite_not_found: invite not found")
	}
	if s.PendingPeek != nil {
		row, err := s.PendingPeek(ctx, token)
		if err != nil {
			// Seams signal a miss with any error; collapse to the
			// generic NotFound (no oracle, token never echoed).
			return nil, status.Error(codes.NotFound, "invite_not_found: invite not found")
		}
		if row == nil || row.ExpiresAt.Before(time.Now()) {
			return nil, status.Error(codes.NotFound, "invite_not_found: invite not found")
		}
		return row, nil
	}
	if s.PendingDB == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	var rows []pendingAdminInviteRow
	if err := s.PendingDB.NewRaw(selectPendingAdminInviteByTokenSQL, token).Scan(ctx, &rows); err != nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if len(rows) == 0 {
		return nil, status.Error(codes.NotFound, "invite_not_found: invite not found")
	}
	return &rows[0], nil
}

// decryptPendingEmail resolves ciphertext through the injected seam or,
// in production, OpenBao Transit `pii-email` (env-built client,
// fail-closed, same shape as journey.Service.decryptEmail). Empty
// ciphertext is a failure (no plaintext fallback to row.Email, which
// the CLI writes as empty).
func (s *JourneyGRPCServer) decryptPendingEmail(ctx context.Context, ciphertext string) (string, error) {
	if strings.TrimSpace(ciphertext) == "" {
		return "", fmt.Errorf("pending invite: missing encrypted email")
	}
	if s.PendingDecrypt != nil {
		return s.PendingDecrypt(ctx, ciphertext)
	}
	cfg := openbao.TransitClientConfig{
		Addr:       os.Getenv("OPENBAO_ADDR"),
		Token:      os.Getenv("OPENBAO_TOKEN"),
		CACertPath: os.Getenv("OPENBAO_CACERT"),
		Timeout:    10 * time.Second,
	}
	client, err := openbao.NewTransitClient(cfg)
	if err != nil {
		return "", fmt.Errorf("pending invite decrypt: build transit client: %w", err)
	}
	pt, err := client.DecryptEmail(ciphertext)
	if err != nil {
		return "", fmt.Errorf("pending invite decrypt: %w", err)
	}
	return string(pt), nil
}

func (s *JourneyGRPCServer) tenantIDForSlug(ctx context.Context, slug string) (string, error) {
	t, err := s.tenantForSlug(ctx, slug)
	if err != nil {
		return "", err
	}
	return t.ID, nil
}

// tenantForSlug resolves the tenant row for a pending-invite slug.
// Unresolvable rows fail closed (never a fabricated id or name).
func (s *JourneyGRPCServer) tenantForSlug(ctx context.Context, slug string) (*journey.Tenant, error) {
	if s == nil || s.Svc == nil || s.Svc.Tenants == nil {
		return nil, fmt.Errorf("pending invite: tenant store unavailable")
	}
	t, err := s.Svc.Tenants.FindBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	if t == nil || t.ID == "" {
		return nil, journey.ErrTenantNotFound
	}
	return t, nil
}

// ResolvePendingInvite implements the per-token RPC. The token travels
// only in the request; it is never logged and never returned.
func (s *JourneyGRPCServer) ResolvePendingInvite(ctx context.Context, req *tenantv1.ResolvePendingInviteRequest) (*tenantv1.ResolvePendingInviteResponse, error) {
	if s == nil || s.Svc == nil {
		logCoreExit("tenant.ResolvePendingInvite", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	token := ""
	if req != nil {
		token = req.GetToken()
	}
	row, err := s.pendingByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	tenant, err := s.tenantForSlug(ctx, row.TenantSlug)
	if err != nil {
		if errors.Is(err, journey.ErrTenantNotFound) || errors.Is(err, sql.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "invite_not_found: invite not found")
		}
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	email, err := s.decryptPendingEmail(ctx, string(row.EncryptedEmail))
	if err != nil {
		// Undecryptable: fail closed, generic — never the row's
		// empty plaintext email, never a fabricated record.
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	return &tenantv1.ResolvePendingInviteResponse{
		TenantId:   tenant.ID,
		TenantName: tenant.Name,
		Role:       row.Role,
		Email:      strings.ToLower(strings.TrimSpace(email)),
		ExpiresAt:  timestamppb.New(row.ExpiresAt),
	}, nil
}

// GetPendingAdminInvites implements the enumeration RPC the Ops adapter
// polls at startup + every 5 minutes. Undecryptable or slug-unresolvable
// rows are skipped (fail-closed: they register nothing downstream);
// expired rows are excluded by the EXISTS/query predicate, and consumed
// rows are absent by destroy-on-accept semantics.
func (s *JourneyGRPCServer) GetPendingAdminInvites(ctx context.Context, req *tenantv1.GetPendingAdminInvitesRequest) (*tenantv1.GetPendingAdminInvitesResponse, error) {
	if s == nil || s.Svc == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	rows, err := s.pendingRows(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*tenantv1.PendingAdminInvite, 0, len(rows))
	for _, row := range rows {
		if !row.ExpiresAt.After(time.Now()) {
			continue
		}
		tenantID, terr := s.tenantIDForSlug(ctx, row.TenantSlug)
		if terr != nil {
			continue
		}
		email, derr := s.decryptPendingEmail(ctx, string(row.EncryptedEmail))
		if derr != nil {
			continue
		}
		out = append(out, &tenantv1.PendingAdminInvite{
			Token:     row.Token,
			TenantId:  tenantID,
			Role:      row.Role,
			Email:     strings.ToLower(strings.TrimSpace(email)),
			ExpiresAt: timestamppb.New(row.ExpiresAt),
		})
	}
	return &tenantv1.GetPendingAdminInvitesResponse{Invites: out}, nil
}

// AcceptInvitation forwards the client-produced OPAQUE envelope to
// authz.AcceptInvite (TKT-277k). The request carries no channel: with
// Channel nil, AcceptInvite takes the B1 pending branch and resolves
// the channel from the pending row's tenant slug — Ops' token store is
// populated from the pending enumeration only, so every forwarded token
// is a pending B1 token. No bootstrap session (mesh-internal,
// token-authorized, same posture as ResolvePendingInvite). The token and
// record are never logged. Shape violations (empty token/email/record)
// are InvalidArgument; authz denials collapse onto InvalidArgument with
// the generic code; infrastructure failures are Unavailable.
func (s *JourneyGRPCServer) AcceptInvitation(ctx context.Context, req *tenantv1.AcceptInvitationRequest) (*tenantv1.AcceptInvitationResponse, error) {
	if s == nil || s.Svc == nil {
		logCoreExit("tenant.AcceptInvitation", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if s.AcceptInviteFn == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	token, email := "", ""
	var record []byte
	if req != nil {
		token, email, record = req.GetToken(), req.GetEmail(), req.GetRecord()
	}
	// Fingerprint only — the raw bearer capability and the OPAQUE record
	// bytes never reach a log. authLogInfo/LogWarn go through the package
	// `log *zap.Logger` (nil in hermetic tests, where they are no-ops).
	fp := authz.TokenFingerprint(token)
	authLogInfo("core.accept.rpc.entry",
		zap.String("fingerprint", fp),
		zap.Bool("token_present", strings.TrimSpace(token) != ""),
		zap.Bool("email_present", strings.TrimSpace(email) != ""),
		zap.Int("record_len", len(record)))
	if strings.TrimSpace(token) == "" || strings.TrimSpace(email) == "" || len(record) == 0 {
		authLogWarn("core.accept.rpc.shape_denied", zap.String("fingerprint", fp), zap.String("reason", "invalid_shape"))
		return nil, status.Error(codes.InvalidArgument, "invalid_or_expired: invite not accepted")
	}
	out, err := s.AcceptInviteFn(ctx, token, authz.NormalizeEmail(email), record)
	authLogInfo("core.accept.rpc.result",
		zap.String("fingerprint", fp),
		zap.Bool("ok", err == nil),
		zap.String("error_class", acceptGRPCErrorClass(err)))
	if err != nil {
		if errors.Is(err, authz.ErrEmailAlreadyTaken) {
			// Cross-identity duplicate (TKT-331i user ruling): the
			// named conflict, never the generic InvalidArgument.
			return nil, status.Error(codes.AlreadyExists, "email is already taken")
		}
		if errors.Is(err, authz.ErrEnrollmentDenied) || errors.Is(err, authz.ErrEnrollmentInvalid) {
			return nil, status.Error(codes.InvalidArgument, "invalid_or_expired: invite not accepted")
		}
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	// TKT-368b: the accept fact is D2 row 7 (`pending_accept →
	// waiting_for_payment`). authz.AcceptInvite commits the enrollment but
	// writes no lifecycle status, so without this carrier the tenant stays
	// stuck at pending_accept. Fail closed: a refused/undecidable/CAS-miss
	// transition is an our-side availability failure, never a 200 "accepted"
	// with an unmoved row. The wire message stays generic — no tenant id,
	// token, email or store detail (no PII in failures).
	if err := s.Svc.ApplyAcceptFactStatus(ctx, out.Identity.TenantID.String()); err != nil {
		authLogWarn("core.accept.rpc.lifecycle",
			zap.String("fingerprint", fp), zap.Bool("ok", false), zap.String("error_class", "unavailable"))
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	authLogInfo("core.accept.rpc.complete", zap.String("fingerprint", fp), zap.Bool("ok", true))
	return &tenantv1.AcceptInvitationResponse{
		TenantId:   out.Identity.TenantID.String(),
		TenantSlug: out.Channel.Slug,
		Status:     "accepted",
	}, nil
}

// DeclineInvitation is the TKT-331j decline carrier over
// authz.DeclineInvite (landed semantics, consumed unchanged). The
// request carries no channel: the handler resolves it from the
// pending row's tenant slug — tenantForSlug + the row's own
// SchemaName, the same channel shape ResolveTenantChannel builds
// (deny on mismatch never arises here: the channel is constructed
// from the directory row itself, never from caller input). An
// unresolvable slug fails closed generic, never a fabricated
// channel. The token is never logged. Shape violations and authz
// denials collapse to InvalidArgument; infrastructure failures are
// Unavailable. The handler stays OUT of the JWT enforced set
// (anonymous, token-authorized — same posture as
// ResolvePendingInvite / AcceptInvitation).
func (s *JourneyGRPCServer) DeclineInvitation(ctx context.Context, req *tenantv1.DeclineInvitationRequest) (*tenantv1.DeclineInvitationResponse, error) {
	if s == nil || s.Svc == nil {
		logCoreExit("tenant.DeclineInvitation", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if s.DeclineInviteFn == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	token, email := "", ""
	if req != nil {
		token, email = req.GetToken(), req.GetEmail()
	}
	if strings.TrimSpace(token) == "" || strings.TrimSpace(email) == "" {
		return nil, status.Error(codes.InvalidArgument, "invalid_or_expired: invite not declined")
	}
	row, err := s.pendingByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	tenant, err := s.tenantForSlug(ctx, row.TenantSlug)
	if err != nil {
		if errors.Is(err, journey.ErrTenantNotFound) || errors.Is(err, sql.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "invite_not_found: invite not found")
		}
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	tenantID, err := uuid.Parse(tenant.ID)
	if err != nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	ch := authz.TenantChannel{Slug: row.TenantSlug, TenantID: tenantID, Schema: tenant.SchemaName}
	if ch.IsZero() {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if err := s.DeclineInviteFn(ctx, ch, token, authz.NormalizeEmail(email)); err != nil {
		if errors.Is(err, authz.ErrEnrollmentDenied) || errors.Is(err, authz.ErrEnrollmentInvalid) {
			return nil, status.Error(codes.InvalidArgument, "invalid_or_expired: invite not declined")
		}
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	return &tenantv1.DeclineInvitationResponse{Declined: true}, nil
}
