// TKT-331j — wave-2 provider-profile carrier.
//
// Thin handlers over the landed TKT-050b authz.ProfileStore: no
// profile semantics live here beyond tenant/subject derivation and
// the field-for-field wire mapping (avatar_url <-> Avatar, the one
// rename). The provider id is NEVER on the wire: the caller's
// provider row comes from the subject binding the service's
// authorize() already enforces (Deps.Subject.ResolveProviderBySubject
// over the TenantContext user id), and tenancy comes from the
// JWT-claims TenantContext — the same derivation every sibling RPC
// here uses. Deps.Profiles nil fails closed (UNAVAILABLE).

package providerjourney

import (
	"context"

	"github.com/csprng/core/internal/authz"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// providerUUID parses the subject-bound provider row id into the
// store's uuid key. A non-uuid row id fails closed (UNAVAILABLE) —
// the carrier never invents a key.
func (s *Service) providerUUID(p *principal) (uuid.UUID, error) {
	id, err := uuid.Parse(p.provider.ID)
	if err != nil {
		return uuid.Nil, status.Error(codes.Unavailable, "provider resolution unavailable")
	}
	return id, nil
}

func profileToProto(profile authz.ProviderProfile) *providerv1.ProviderProfileResponse {
	return &providerv1.ProviderProfileResponse{
		DisplayName:  profile.DisplayName,
		Bio:          profile.Bio,
		AvatarUrl:    profile.Avatar,
		ServiceTypes: append([]string(nil), profile.ServiceTypes...),
		Timezone:     profile.Timezone,
	}
}

// GetProviderProfile returns the caller's own provider profile.
func (s *Service) GetProviderProfile(ctx context.Context, _ *providerv1.GetProviderProfileRequest) (*providerv1.ProviderProfileResponse, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	if s.deps.Profiles == nil {
		return nil, status.Error(codes.Unavailable, "profile store unavailable")
	}
	providerID, err := s.providerUUID(p)
	if err != nil {
		return nil, err
	}
	profile, err := s.deps.Profiles.Get(ctx, p.tc.TenantID, providerID)
	if err != nil {
		return nil, status.Error(codes.NotFound, "profile not found")
	}
	return profileToProto(profile), nil
}

// SaveProviderProfile upserts the caller's own provider profile. Any
// client-supplied tenant/provider id is ignored — the wire carries
// neither, and both are derived server-side above.
func (s *Service) SaveProviderProfile(ctx context.Context, req *providerv1.SaveProviderProfileRequest) (*providerv1.ProviderProfileResponse, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	if s.deps.Profiles == nil {
		return nil, status.Error(codes.Unavailable, "profile store unavailable")
	}
	providerID, err := s.providerUUID(p)
	if err != nil {
		return nil, err
	}
	profile := authz.ProviderProfile{
		ProviderID:   providerID,
		DisplayName:  req.GetDisplayName(),
		Bio:          req.GetBio(),
		Avatar:       req.GetAvatarUrl(),
		ServiceTypes: append([]string(nil), req.GetServiceTypes()...),
		Timezone:     req.GetTimezone(),
	}
	if err := s.deps.Profiles.Upsert(ctx, p.tc.TenantID, profile); err != nil {
		return nil, status.Error(codes.Unavailable, "profile store unavailable")
	}
	return profileToProto(profile), nil
}
