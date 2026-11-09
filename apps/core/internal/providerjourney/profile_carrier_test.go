// TKT-331j — profile carrier tests (hermetic, in-memory store).

package providerjourney

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeSubjectResolver struct {
	provider availability.Provider
}

func (f fakeSubjectResolver) ResolveProviderBySubject(ctx context.Context, subject string) (availability.Provider, error) {
	return f.provider, nil
}

func carrierSvc(t *testing.T, store authz.ProfileStore) (*Service, uuid.UUID) {
	t.Helper()
	providerID := uuid.New()
	return NewService(Deps{
		Subject:  fakeSubjectResolver{provider: availability.Provider{ID: providerID.String()}},
		Profiles: store,
	}), providerID
}

func TestProfileCarrier_SaveThenGetRoundTrip(t *testing.T) {
	svc, providerID := carrierSvc(t, authz.NewInMemoryProfileStore())
	ctx := ctxFor("tenant-a", "user-1", authz.RoleProvider)

	saved, err := svc.SaveProviderProfile(ctx, &providerv1.SaveProviderProfileRequest{
		DisplayName:  "Dr. Ada",
		Bio:          "Math tutor",
		AvatarUrl:    "https://cdn.example/a.png",
		ServiceTypes: []string{"SAT Prep", "Math"},
		Timezone:     "America/New_York",
	})
	require.NoError(t, err)
	// Field-for-field mapping, avatar_url <-> Avatar the one rename.
	require.Equal(t, "Dr. Ada", saved.GetDisplayName())
	require.Equal(t, "Math tutor", saved.GetBio())
	require.Equal(t, "https://cdn.example/a.png", saved.GetAvatarUrl())
	require.Equal(t, []string{"SAT Prep", "Math"}, saved.GetServiceTypes())
	require.Equal(t, "America/New_York", saved.GetTimezone())

	got, err := svc.GetProviderProfile(ctx, &providerv1.GetProviderProfileRequest{})
	require.NoError(t, err)
	require.Equal(t, saved, got)
	_ = providerID
}

func TestProfileCarrier_NilStoreFailsClosed(t *testing.T) {
	svc, _ := carrierSvc(t, nil)
	ctx := ctxFor("tenant-a", "user-1", authz.RoleProvider)

	_, err := svc.GetProviderProfile(ctx, &providerv1.GetProviderProfileRequest{})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())

	_, err = svc.SaveProviderProfile(ctx, &providerv1.SaveProviderProfileRequest{DisplayName: "X"})
	st, ok = status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())
}

func TestProfileCarrier_MissingProfileIsNotFound(t *testing.T) {
	svc, _ := carrierSvc(t, authz.NewInMemoryProfileStore())
	ctx := ctxFor("tenant-a", "user-1", authz.RoleProvider)

	_, err := svc.GetProviderProfile(ctx, &providerv1.GetProviderProfileRequest{})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.NotFound, st.Code())
}

// TestProviderProfileRPCWiring drives Save/Get through the generated
// ProviderJourneyServiceServer interface — the exact surface
// RegisterProviderJourneyServiceServer dispatches on. Before the
// TKT-331j wiring fix the carrier methods were named GetProfile /
// SaveProfile, so the embedded Unimplemented server answered these
// RPCs with codes.Unimplemented; this test fails on that shape.
func TestProviderProfileRPCWiring(t *testing.T) {
	svc, _ := carrierSvc(t, authz.NewInMemoryProfileStore())
	var server providerv1.ProviderJourneyServiceServer = svc
	ctx := ctxFor("tenant-a", "user-1", authz.RoleProvider)

	saved, err := server.SaveProviderProfile(ctx, &providerv1.SaveProviderProfileRequest{
		DisplayName:  "Dr. Ada",
		ServiceTypes: []string{"SAT Prep"},
		Timezone:     "America/New_York",
	})
	require.NoError(t, err, "SaveProviderProfile must not return UNIMPLEMENTED")
	require.Equal(t, "Dr. Ada", saved.GetDisplayName())

	got, err := server.GetProviderProfile(ctx, &providerv1.GetProviderProfileRequest{})
	require.NoError(t, err, "GetProviderProfile must not return UNIMPLEMENTED")
	require.Equal(t, saved, got)
}

// TestProfileCarrier_GetWizardRoleLegs pins the GetProviderProfile
// legs the Save test (TestProfileCarrier_WizardRoleLegs) does not:
// the profile GET 403 reproduction. The GET carrier runs the same
// authorize() as Save (profile_carrier.go:48), so a wizard caller
// carrying the provider-side role minted by the independent enroll
// reads its profile back, while a consumer-shaped JWT is denied
// with PermissionDenied "provider role required" — the exact
// gateway 403 (provider-journey.service.ts:182-187 maps
// PERMISSION_DENIED to HTTP 403). If the GET path ever binds a
// different check than Save, this test — not Save's — fails.
func TestProfileCarrier_GetWizardRoleLegs(t *testing.T) {
	svc, _ := carrierSvc(t, authz.NewInMemoryProfileStore())

	// Seed via the provider-side leg (the wizard Save path).
	_, err := svc.SaveProviderProfile(
		ctxFor("tenant-a", "user-1", authz.RoleIndependent),
		&providerv1.SaveProviderProfileRequest{DisplayName: "Dr. Ada"},
	)
	require.NoError(t, err)

	// Wizard caller GET: provider-side role reads its own profile.
	got, err := svc.GetProviderProfile(
		ctxFor("tenant-a", "user-1", authz.RoleIndependent),
		&providerv1.GetProviderProfileRequest{},
	)
	require.NoError(t, err)
	require.Equal(t, "Dr. Ada", got.GetDisplayName())

	// Consumer-shaped JWT GET: denied, never a silent pass.
	_, err = svc.GetProviderProfile(
		ctxFor("tenant-a", "user-2", authz.RoleConsumer),
		&providerv1.GetProviderProfileRequest{},
	)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.PermissionDenied, st.Code())
	require.Equal(t, "provider role required", st.Message())
}

// TestProfileCarrier_WizardRoleLegs pins the SaveProviderProfile
// PERMISSION_DENIED reproduction (request_id f1c0a3a8): the
// wizard-authenticated caller carries the provider-side role its
// enroll audience minted (RoleIndependent), so the carrier
// authorizes; a consumer-shaped token is denied at authorize()
// with PermissionDenied "provider role required" — the exact
// gateway backend_error observed. The fix is the enroll audience
// on the wizard path, never a relaxation of this check.
func TestProfileCarrier_WizardRoleLegs(t *testing.T) {
	svc, _ := carrierSvc(t, authz.NewInMemoryProfileStore())

	// Wizard caller: independent audience -> provider-side leg.
	saved, err := svc.SaveProviderProfile(
		ctxFor("tenant-a", "user-1", authz.RoleIndependent),
		&providerv1.SaveProviderProfileRequest{DisplayName: "Dr. Ada"},
	)
	require.NoError(t, err)
	require.Equal(t, "Dr. Ada", saved.GetDisplayName())

	// Consumer-shaped caller (the pre-fix wizard enroll default):
	// denied, never a silent pass.
	_, err = svc.SaveProviderProfile(
		ctxFor("tenant-a", "user-2", authz.RoleConsumer),
		&providerv1.SaveProviderProfileRequest{DisplayName: "Dr. Ada"},
	)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.PermissionDenied, st.Code())
	require.Equal(t, "provider role required", st.Message())
}
