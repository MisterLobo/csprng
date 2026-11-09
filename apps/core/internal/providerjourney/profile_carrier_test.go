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

	saved, err := svc.SaveProfile(ctx, &providerv1.SaveProviderProfileRequest{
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

	got, err := svc.GetProfile(ctx, &providerv1.GetProviderProfileRequest{})
	require.NoError(t, err)
	require.Equal(t, saved, got)
	_ = providerID
}

func TestProfileCarrier_NilStoreFailsClosed(t *testing.T) {
	svc, _ := carrierSvc(t, nil)
	ctx := ctxFor("tenant-a", "user-1", authz.RoleProvider)

	_, err := svc.GetProfile(ctx, &providerv1.GetProviderProfileRequest{})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())

	_, err = svc.SaveProfile(ctx, &providerv1.SaveProviderProfileRequest{DisplayName: "X"})
	st, ok = status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())
}

func TestProfileCarrier_MissingProfileIsNotFound(t *testing.T) {
	svc, _ := carrierSvc(t, authz.NewInMemoryProfileStore())
	ctx := ctxFor("tenant-a", "user-1", authz.RoleProvider)

	_, err := svc.GetProfile(ctx, &providerv1.GetProviderProfileRequest{})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.NotFound, st.Code())
}
