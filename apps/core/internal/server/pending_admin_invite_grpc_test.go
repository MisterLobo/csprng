package server

// TKT-277j — Core RPC tests: server-side decrypt + token hygiene.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/audit"
	tenantv1 "github.com/csprng/core/internal/grpc/pb/csprng/tenant/v1"
	"github.com/csprng/core/internal/journey"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func fakePendingDecrypt(ctx context.Context, ciphertext string) (string, error) {
	if strings.HasPrefix(ciphertext, "fake:") {
		return strings.TrimPrefix(ciphertext, "fake:"), nil
	}
	return "", fmt.Errorf("undecryptable")
}

func newPendingFx(t *testing.T, token, email string) *JourneyGRPCServer {
	t.Helper()
	tenantID := uuid.NewString()
	tenants := journey.NewMemTenantStore()
	require.NoError(t, tenants.Insert(context.Background(), &journey.Tenant{
		ID: tenantID, Slug: "acme", Name: "Acme", Status: journey.StatusActive,
	}))
	row := pendingAdminInviteRow{
		ID:             uuid.NewString(),
		TenantSlug:     "acme",
		Email:          "", // CLI writes empty — never used
		EncryptedEmail: []byte("fake:" + email),
		Role:           "b2.org_admin",
		Token:          token,
		ExpiresAt:      time.Now().Add(24 * time.Hour),
	}
	svc := &journey.Service{Tenants: tenants}
	return &JourneyGRPCServer{
		Svc:            svc,
		PendingDecrypt: fakePendingDecrypt,
		PendingPeek: func(ctx context.Context, tok string) (*pendingAdminInviteRow, error) {
			if tok != token {
				return nil, fmt.Errorf("miss")
			}
			cp := row
			return &cp, nil
		},
		PendingList: func(ctx context.Context) ([]pendingAdminInviteRow, error) {
			return []pendingAdminInviteRow{row}, nil
		},
	}
}

func TestResolvePendingInvite_DecryptsBoundEmail(t *testing.T) {
	srv := newPendingFx(t, "raw-token-abc", "Bob@Acme.Example")
	resp, err := srv.ResolvePendingInvite(context.Background(), &tenantv1.ResolvePendingInviteRequest{Token: "raw-token-abc"})
	require.NoError(t, err)
	require.Equal(t, "bob@acme.example", resp.GetEmail())
	require.Equal(t, "b2.org_admin", resp.GetRole())
	require.NotEmpty(t, resp.GetTenantId())
	require.NotNil(t, resp.GetExpiresAt())

	list, err := srv.GetPendingAdminInvites(context.Background(), &tenantv1.GetPendingAdminInvitesRequest{})
	require.NoError(t, err)
	require.Len(t, list.GetInvites(), 1)
	require.Equal(t, "bob@acme.example", list.GetInvites()[0].GetEmail())
	require.Equal(t, "raw-token-abc", list.GetInvites()[0].GetToken())
}

type recordingAudit struct{ entries []string }

func (r *recordingAudit) Log(ctx context.Context, action string, actor audit.Actor, resource audit.Resource, opts ...audit.Option) error {
	r.entries = append(r.entries, action, actor.ID, resource.ID)
	return nil
}
func (r *recordingAudit) Verify(ctx context.Context, id uuid.UUID) (bool, error) { return true, nil }

func TestResolvePendingInvite_TokenNotLogged(t *testing.T) {
	const secretToken = "super-secret-token-xyz-123"
	rec := &recordingAudit{}
	srv := newPendingFx(t, secretToken, "bob@acme.example")
	srv.Audit = rec

	resp, err := srv.ResolvePendingInvite(context.Background(), &tenantv1.ResolvePendingInviteRequest{Token: secretToken})
	require.NoError(t, err)
	// Response body must not carry the token (Resolve shape has no token field).
	require.NotContains(t, resp.GetEmail(), secretToken)
	b, merr := proto.Marshal(resp)
	require.NoError(t, merr)
	require.NotContains(t, string(b), secretToken)
	// Audit entries must not contain the token.
	for _, e := range rec.entries {
		require.NotContains(t, e, secretToken)
	}

	// Unknown token: error must not echo the token.
	_, err = srv.ResolvePendingInvite(context.Background(), &tenantv1.ResolvePendingInviteRequest{Token: "unknown-" + secretToken})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.NotFound, st.Code())
	require.NotContains(t, st.Message(), secretToken)
	for _, e := range rec.entries {
		require.NotContains(t, e, secretToken)
	}
}
