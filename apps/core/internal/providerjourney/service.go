// Package providerjourney implements csprng.provider.v1
// ProviderJourneyService (TKT-293b): the availability reader, the
// settings reader/writer, and the block/override writers.
//
// The caller's provider row is resolved server-side by subject
// binding (WHERE providers.user_id = claims.Subject, per auth_grpc.go
// FetchWrappedKeys) — no RPC accepts a provider id from the request.
// Tenancy comes from the authz TenantContext the JWT-claims tenant
// interceptor attaches once these RPCs are in the enforced set.
package providerjourney

import (
	"context"
	"errors"
	"github.com/csprng/core/internal/coreexit"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/csprng/core/internal/policy"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Store is the read seam (existing availability.Store).
type Store interface {
	availability.Store
	availability.BlockReader
}

// Deps are the service's seams. Every field is required; a nil dep
// fails the affected RPC closed (UNAVAILABLE), never as a miss.
type Deps struct {
	Store     Store
	Blocks    availability.BlockWriter
	Overrides availability.OverrideWriter
	Settings  interface {
		availability.SettingsReader
		availability.SettingsWriter
	}
	// Subject resolves the caller → provider row (subject-binding).
	Subject availability.SubjectProviderResolver
	// Profiles is the tenant-scoped provider-profile store
	// (TKT-331j carrier seam over the TKT-050b authz.ProfileStore).
	// A nil Profiles fails GetProfile/SaveProfile closed
	// (UNAVAILABLE), never as a miss.
	Profiles authz.ProfileStore
	// Verification is the verification-state seam for SubmitEvidence
	// (TKT-293d §6.2). A nil Verification fails SubmitEvidence closed
	// (UNAVAILABLE), never as a miss and never as a silent no-op.
	Verification VerificationWriter
	// Engine is the single global tenancy-bound policy engine whose
	// resolved RequirementSet SubmitEvidence validates against
	// (TKT-293d §6.3). A nil Engine fails SubmitEvidence closed
	// (UNAVAILABLE).
	Engine *policy.Engine
	// OpenTenant opens a fresh tenant-scoped *bun.DB for the
	// interceptor-resolved tenancy (schema tenant_{tid}), closed after
	// the call. A nil OpenTenant fails SubmitEvidence closed
	// (UNAVAILABLE). SubmitEvidence never writes through a
	// public/shared handle.
	OpenTenant func(tenantID string) (*bun.DB, error)
	// SubmissionEmails reads one ProviderEvidenceSubmission row's
	// encrypted_email for the admin view (TKT-331f). Nil fails
	// ViewSubmissionEmail closed (UNAVAILABLE).
	SubmissionEmails SubmissionEmailReader
	// DecryptEmail resolves encrypted_email at the admin-view
	// boundary (TKT-331f). Nil selects production: the OpenBao
	// Transit `pii-email` client, fail-closed. Tests inject a fake.
	DecryptEmail func(ctx context.Context, ciphertext string) (string, error)
	// SealEmail seals a normalized email at intake (TKT-331h):
	// returns the blind HMAC tag for email_lookup and the
	// tenant-KEK ciphertext for encrypted_email. One seam, both
	// artifacts, so a seal failure writes neither column. Nil
	// fails SubmitEvidence closed (UNAVAILABLE). Tests inject a
	// fake; production wires Transit + BlindIndex once in server.go.
	SealEmail func(ctx context.Context, email string) (emailLookup string, encryptedEmail string, err error)
	// Audit receives the one submission.email.read per admin view
	// (TKT-331f). Nil fails ViewSubmissionEmail closed — an
	// unaudited plaintext view must never succeed.
	Audit audit.AuditLogger
	// TenantIndustry reads the attached tenant's declared vertical
	// (public.tenants.industry) for GetIntakeRequirements
	// (TKT-331k). A nil reader fails the GET closed
	// (UNAVAILABLE), never as a miss.
	TenantIndustry TenantIndustryReader
	// AutoRelease is the empty-requirement-set release seam
	// (TKT-331 parent): SubmitEvidence on an EMPTY resolved set
	// auto-releases inline through it (one transaction:
	// membership verified + provider active + pending consumed).
	// A nil writer fails the empty-set path closed
	// (UNAVAILABLE), never as a lingering pending_review.
	// A NON-empty set never touches it (pending_review as before).
	AutoRelease AutoReleaseWriter
	// SendApprovalLink is the approval-send hook (ADR-040 D7
	// Step 2, journey.SendApprovalLink: decrypt → compose link →
	// send → commit token). On the empty-set path it runs BEFORE
	// the release transaction, because it reads the pending
	// record (requiring pending_review) and the release deletes
	// that record — the ADR's pinned order. A send failure
	// fails the submission closed with the pending row intact
	// and no grant minted (fail-closed, retryable). It returns
	// the minted bare token for the auto-release caller to carry
	// in the SAME SubmitEvidence response (user ruling, TKT-331
	// parent); the plaintext lives only in that call's scope.
	// Nil skips the send (tests that never exercise the
	// production hook); production wires
	// NewProductionSendApprovalLink (TKT-331k), so the
	// auto-release response carries the minted token.
	SendApprovalLink func(ctx context.Context, submissionKey string) (string, error)
	// EnrollmentCapability mints the signed, single-use enrollment
	// capability returned on the auto-release path (TKT-396). It shares
	// the HMAC key with the Enroll-side verifier. Nil leaves the
	// response's redemption-token slot byte-identical (legacy paths and
	// tests that never wire it); production wires one codec instance
	// into both this dep and authz.EnrollmentDeps.
	EnrollmentCapability authz.CapabilityCodec
}

// TenantIndustryReader is the tenant-vertical read seam for
// GetIntakeRequirements (TKT-331k): exactly one method, the same
// shape as authz's unexported industryReader. Production wires
// *authz.BunTenantDirectory (from tenantDir in server.go); tests
// inject a fake recording the tenant id it was handed.
type TenantIndustryReader interface {
	IndustryForTenant(tenantID uuid.UUID) (string, error)
}

// VerificationWriter is the verification-state persistence seam
// (TKT-293d §6.2): state fields only, on the tenant-scoped
// memberships row keyed by (user_id, role), through the TKT-103e
// columns. It never writes any evidence value (there is no such
// column). LoadVerification reads the current state the transitions
// advance from and returns the membership identifier the RPC echoes;
// a caller in a different tenancy than the row's own schema surfaces
// ErrVerificationNotInTenant. SaveVerification writes the state the
// transition produced. Tests inject a fake recording the states it
// was handed.
type VerificationWriter interface {
	LoadVerification(ctx context.Context, handle *bun.DB, userID, role string) (state policy.VerificationState, membershipID string, err error)
	SaveVerification(ctx context.Context, handle *bun.DB, userID, role string, state policy.VerificationState) error
}

// Service implements providerv1.ProviderJourneyServiceServer.
type Service struct {
	providerv1.UnimplementedProviderJourneyServiceServer
	deps Deps
}

// NewService constructs the service.
func NewService(deps Deps) *Service {
	return &Service{deps: deps}
}

var _ providerv1.ProviderJourneyServiceServer = (*Service)(nil)

// principal is the resolved caller: the tenant context plus the
// subject-bound provider row.
type principal struct {
	tc       *authz.TenantContext
	provider availability.Provider
}

// authorize enforces the landed rule (auth_grpc.go FetchWrappedKeys):
// a provider-side grant in the bearer's roles[] decides the provider
// leg; the row is keyed on the token subject; an unknown subject is
// the generic miss (NOT_FOUND, no oracle).
func (s *Service) authorize(ctx context.Context) (*principal, error) {
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil || tc.TenantID == "" {
		return nil, status.Error(codes.Unauthenticated, "unauthenticated")
	}
	providerLeg := false
	for _, role := range tc.Roles {
		if role.IsProviderSide() {
			providerLeg = true
			break
		}
	}
	if !providerLeg {
		return nil, status.Error(codes.PermissionDenied, "provider role required")
	}
	if s.deps.Subject == nil {
		return nil, status.Error(codes.Unavailable, "provider resolution unavailable")
	}
	provider, err := s.deps.Subject.ResolveProviderBySubject(ctx, tc.UserID)
	if err != nil {
		return nil, mapErr(err)
	}
	return &principal{tc: tc, provider: provider}, nil
}

// ListAvailability returns the caller's blocks and overrides over a
// forward window, plus settings when present.
func (s *Service) ListAvailability(ctx context.Context, _ *providerv1.ListAvailabilityRequest) (*providerv1.ListAvailabilityResponse, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		coreexit.LogCoreExit("provider.ListAvailability", coreexit.ReasonAuthClaimDenied, coreexit.CauseMembershipDenied, coreexit.StatusPermissionDenied)
		return nil, err
	}
	if s.deps.Store == nil {
		return nil, status.Error(codes.Unavailable, "availability store unavailable")
	}
	now := time.Now().UTC()
	schedule, err := s.deps.Store.LoadSchedule(ctx, p.provider.ID, now, now.AddDate(0, 0, availability.MaxWindowDays))
	if err != nil {
		return nil, mapErr(err)
	}
	resp := &providerv1.ListAvailabilityResponse{
		Blocks:    make([]*providerv1.AvailabilityBlock, 0, len(schedule.Blocks)),
		Overrides: make([]*providerv1.AvailabilityOverride, 0, len(schedule.Overrides)),
	}
	for _, b := range schedule.Blocks {
		resp.Blocks = append(resp.Blocks, blockToProto(b))
	}
	for _, o := range schedule.Overrides {
		resp.Overrides = append(resp.Overrides, overrideToProto(o))
	}
	if s.deps.Settings != nil {
		if settings, err := s.deps.Settings.GetSettings(ctx, p.provider.ID); err == nil {
			resp.Settings = settingsToProto(settings)
		} else if !errors.Is(err, availability.ErrSettingsNotFound) {
			return nil, mapErr(err)
		}
	}
	return resp, nil
}

// GetProviderSettings returns the caller's settings row.
func (s *Service) GetProviderSettings(ctx context.Context, _ *providerv1.GetProviderSettingsRequest) (*providerv1.GetProviderSettingsResponse, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		coreexit.LogCoreExit("provider.GetProviderSettings", coreexit.ReasonAuthClaimDenied, coreexit.CauseMembershipDenied, coreexit.StatusPermissionDenied)
		return nil, err
	}
	if s.deps.Settings == nil {
		return nil, status.Error(codes.Unavailable, "settings unavailable")
	}
	settings, err := s.deps.Settings.GetSettings(ctx, p.provider.ID)
	if err != nil {
		return nil, mapErr(err)
	}
	return &providerv1.GetProviderSettingsResponse{Settings: settingsToProto(settings)}, nil
}

// PutProviderSettings upserts the caller's settings row.
func (s *Service) PutProviderSettings(ctx context.Context, req *providerv1.PutProviderSettingsRequest) (*providerv1.PutProviderSettingsResponse, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	if s.deps.Settings == nil {
		return nil, status.Error(codes.Unavailable, "settings unavailable")
	}
	settings, err := s.deps.Settings.PutSettings(ctx, p.tc.TenantID, availability.Settings{
		ProviderID:                   p.provider.ID,
		SlotDurationMinutes:          int(req.SlotDurationMinutes),
		BookingPendingTimeoutMinutes: int(req.BookingPendingTimeoutMinutes),
		ConfirmationTimeoutHours:     int(req.ConfirmationTimeoutHours),
		Timezone:                     req.Timezone,
	})
	if err != nil {
		return nil, mapErr(err)
	}
	return &providerv1.PutProviderSettingsResponse{Settings: settingsToProto(settings)}, nil
}

// CreateAvailabilityBlock creates a block for the caller's provider.
func (s *Service) CreateAvailabilityBlock(ctx context.Context, req *providerv1.CreateAvailabilityBlockRequest) (*providerv1.CreateAvailabilityBlockResponse, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	if s.deps.Blocks == nil {
		return nil, status.Error(codes.Unavailable, "block writer unavailable")
	}
	block, err := s.deps.Blocks.InsertBlock(ctx, p.tc.TenantID, availability.Block{
		ProviderID:    p.provider.ID,
		Name:          req.Name,
		DayOfWeek:     int(req.DayOfWeek),
		StartLocal:    req.StartLocal,
		EndLocal:      req.EndLocal,
		Timezone:      req.Timezone,
		BufferMinutes: int(req.BufferMinutes),
		IsActive:      req.IsActive,
	}, p.provider.SlotDurationMinutes)
	if err != nil {
		return nil, mapErr(err)
	}
	return &providerv1.CreateAvailabilityBlockResponse{Block: blockToProto(block)}, nil
}

// GetAvailabilityBlock returns one of the caller's blocks.
func (s *Service) GetAvailabilityBlock(ctx context.Context, req *providerv1.GetAvailabilityBlockRequest) (*providerv1.GetAvailabilityBlockResponse, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	if s.deps.Store == nil {
		return nil, status.Error(codes.Unavailable, "availability store unavailable")
	}
	record, err := s.deps.Store.ReadBlock(ctx, req.BlockId)
	if err != nil {
		return nil, mapErr(err)
	}
	if record.Block.ProviderID != p.provider.ID {
		// Generic miss: another provider's row reads as absent.
		return nil, status.Error(codes.NotFound, "block not found")
	}
	return &providerv1.GetAvailabilityBlockResponse{Block: blockToProto(record.Block)}, nil
}

// UpdateAvailabilityBlock updates one of the caller's blocks.
func (s *Service) UpdateAvailabilityBlock(ctx context.Context, req *providerv1.UpdateAvailabilityBlockRequest) (*providerv1.UpdateAvailabilityBlockResponse, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	if s.deps.Blocks == nil {
		return nil, status.Error(codes.Unavailable, "block writer unavailable")
	}
	block, err := s.deps.Blocks.UpdateBlock(ctx, p.tc.TenantID, p.provider.ID, availability.Block{
		ID:            req.BlockId,
		ProviderID:    p.provider.ID,
		Name:          req.Name,
		DayOfWeek:     int(req.DayOfWeek),
		StartLocal:    req.StartLocal,
		EndLocal:      req.EndLocal,
		Timezone:      req.Timezone,
		BufferMinutes: int(req.BufferMinutes),
		IsActive:      req.IsActive,
	}, p.provider.SlotDurationMinutes)
	if err != nil {
		return nil, mapErr(err)
	}
	return &providerv1.UpdateAvailabilityBlockResponse{Block: blockToProto(block)}, nil
}

// DeleteAvailabilityBlock deletes one of the caller's blocks.
func (s *Service) DeleteAvailabilityBlock(ctx context.Context, req *providerv1.DeleteAvailabilityBlockRequest) (*providerv1.DeleteAvailabilityBlockResponse, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	if s.deps.Blocks == nil {
		return nil, status.Error(codes.Unavailable, "block writer unavailable")
	}
	if err := s.deps.Blocks.DeleteBlock(ctx, p.tc.TenantID, p.provider.ID, req.BlockId); err != nil {
		return nil, mapErr(err)
	}
	return &providerv1.DeleteAvailabilityBlockResponse{Deleted: true}, nil
}

// CreateAvailabilityOverride creates an override for the caller's provider.
func (s *Service) CreateAvailabilityOverride(ctx context.Context, req *providerv1.CreateAvailabilityOverrideRequest) (*providerv1.CreateAvailabilityOverrideResponse, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	if s.deps.Overrides == nil {
		return nil, status.Error(codes.Unavailable, "override writer unavailable")
	}
	override, err := s.deps.Overrides.InsertOverride(ctx, p.tc.TenantID, availability.Override{
		ProviderID: p.provider.ID,
		StartDate:  req.StartDate,
		EndDate:    req.EndDate,
		StartLocal: req.StartLocal,
		EndLocal:   req.EndLocal,
		Timezone:   req.Timezone,
		IsBlocking: req.IsBlocking,
		Reason:     req.Reason,
	}, p.provider.SlotDurationMinutes)
	if err != nil {
		return nil, mapErr(err)
	}
	return &providerv1.CreateAvailabilityOverrideResponse{Override: overrideToProto(override)}, nil
}

// UpdateAvailabilityOverride updates one of the caller's overrides.
func (s *Service) UpdateAvailabilityOverride(ctx context.Context, req *providerv1.UpdateAvailabilityOverrideRequest) (*providerv1.UpdateAvailabilityOverrideResponse, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	if s.deps.Overrides == nil {
		return nil, status.Error(codes.Unavailable, "override writer unavailable")
	}
	override, err := s.deps.Overrides.UpdateOverride(ctx, p.tc.TenantID, p.provider.ID, availability.Override{
		ID:         req.OverrideId,
		ProviderID: p.provider.ID,
		StartDate:  req.StartDate,
		EndDate:    req.EndDate,
		StartLocal: req.StartLocal,
		EndLocal:   req.EndLocal,
		Timezone:   req.Timezone,
		IsBlocking: req.IsBlocking,
		Reason:     req.Reason,
	}, p.provider.SlotDurationMinutes)
	if err != nil {
		return nil, mapErr(err)
	}
	return &providerv1.UpdateAvailabilityOverrideResponse{Override: overrideToProto(override)}, nil
}

// DeleteAvailabilityOverride deletes one of the caller's overrides.
func (s *Service) DeleteAvailabilityOverride(ctx context.Context, req *providerv1.DeleteAvailabilityOverrideRequest) (*providerv1.DeleteAvailabilityOverrideResponse, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	if s.deps.Overrides == nil {
		return nil, status.Error(codes.Unavailable, "override writer unavailable")
	}
	if err := s.deps.Overrides.DeleteOverride(ctx, p.tc.TenantID, p.provider.ID, req.OverrideId); err != nil {
		return nil, mapErr(err)
	}
	return &providerv1.DeleteAvailabilityOverrideResponse{Deleted: true}, nil
}

// mapErr maps a port error to the gRPC status the gateway's table
// expects.
func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case availability.IsValidationError(err):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, availability.ErrCrossTenantWrite):
		return status.Error(codes.PermissionDenied, "cross-tenant write denied")
	case errors.Is(err, availability.ErrProviderNotFound),
		errors.Is(err, availability.ErrBlockNotFound),
		errors.Is(err, availability.ErrOverrideNotFound),
		errors.Is(err, availability.ErrSettingsNotFound):
		return status.Error(codes.NotFound, "not found")
	case errors.Is(err, availability.ErrStoreUnavailable):
		return status.Error(codes.Unavailable, "store unavailable")
	default:
		return status.Error(codes.Internal, "internal error")
	}
}

func blockToProto(b availability.Block) *providerv1.AvailabilityBlock {
	return &providerv1.AvailabilityBlock{
		Id:            b.ID,
		Name:          b.Name,
		DayOfWeek:     int32(b.DayOfWeek),
		StartLocal:    b.StartLocal,
		EndLocal:      b.EndLocal,
		Timezone:      b.Timezone,
		BufferMinutes: int32(b.BufferMinutes),
		IsActive:      b.IsActive,
	}
}

func overrideToProto(o availability.Override) *providerv1.AvailabilityOverride {
	return &providerv1.AvailabilityOverride{
		Id:         o.ID,
		StartDate:  o.StartDate,
		EndDate:    o.EndDate,
		StartLocal: o.StartLocal,
		EndLocal:   o.EndLocal,
		Timezone:   o.Timezone,
		IsBlocking: o.IsBlocking,
		Reason:     o.Reason,
	}
}

func settingsToProto(s availability.Settings) *providerv1.ProviderSettings {
	return &providerv1.ProviderSettings{
		SlotDurationMinutes:          int32(s.SlotDurationMinutes),
		BookingPendingTimeoutMinutes: int32(s.BookingPendingTimeoutMinutes),
		ConfirmationTimeoutHours:     int32(s.ConfirmationTimeoutHours),
		Timezone:                     s.Timezone,
	}
}
