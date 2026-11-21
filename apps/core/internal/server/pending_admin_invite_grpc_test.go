package server

// TKT-277j — Core RPC tests: server-side decrypt + token hygiene.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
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

// TKT-277k — AcceptInvitation: delegation to AcceptInvite via the
// injected seam, shape validation, and fail-closed posture.
func TestAcceptInvitation_DelegatesAndReturnsChannel(t *testing.T) {
	tenantID := uuid.New()
	tenants := journey.NewMemTenantStore()
	require.NoError(t, tenants.Insert(context.Background(), &journey.Tenant{
		ID: tenantID.String(), Slug: "acme", Status: journey.StatusPendingAccept,
	}))
	var gotToken, gotEmail string
	var gotRecord []byte
	srv := &JourneyGRPCServer{
		Svc: &journey.Service{Tenants: tenants},
		AcceptInviteFn: func(ctx context.Context, token, email string, record []byte) (*authz.InviteAcceptResult, error) {
			gotToken, gotEmail, gotRecord = token, email, record
			return &authz.InviteAcceptResult{
				Identity: authz.TenantIdentity{TenantID: tenantID},
				Channel:  authz.TenantChannel{Slug: "acme", TenantID: tenantID},
			}, nil
		},
	}
	resp, err := srv.AcceptInvitation(context.Background(), &tenantv1.AcceptInvitationRequest{
		Token: "tok", Email: " Bob@Acme.Example ", Record: []byte{1, 2, 3},
	})
	require.NoError(t, err)
	require.Equal(t, "accepted", resp.GetStatus())
	require.Equal(t, tenantID.String(), resp.GetTenantId())
	require.Equal(t, "acme", resp.GetTenantSlug())
	require.Equal(t, "tok", gotToken)
	require.Equal(t, "bob@acme.example", gotEmail) // normalized server-side
	require.Equal(t, []byte{1, 2, 3}, gotRecord)

	// TKT-368b: the accept fact carrier fired D2 row 7 in-process.
	row, err := tenants.FindByID(context.Background(), tenantID.String())
	require.NoError(t, err)
	require.Equal(t, journey.StatusWaitForPayment, row.Status)
}

// TKT-368b: a lifecycle refusal after a successful accept must fail closed —
// never a 200 "accepted" with the row stuck at pending_accept. The wire error
// is generic Unavailable (no tenant id / token / email / store detail).
func TestAcceptInvitation_LifecycleFailureReturnsUnavailable(t *testing.T) {
	const secretToken = "lifecycle-secret-token-xyz"
	tenantID := uuid.New()
	tenants := journey.NewMemTenantStore()
	require.NoError(t, tenants.Insert(context.Background(), &journey.Tenant{
		ID: tenantID.String(), Slug: "acme", Status: journey.StatusActive, // beyond the target
	}))
	srv := &JourneyGRPCServer{
		Svc: &journey.Service{Tenants: tenants},
		AcceptInviteFn: func(ctx context.Context, token, email string, record []byte) (*authz.InviteAcceptResult, error) {
			return &authz.InviteAcceptResult{
				Identity: authz.TenantIdentity{TenantID: tenantID},
				Channel:  authz.TenantChannel{Slug: "acme", TenantID: tenantID},
			}, nil
		},
	}
	_, err := srv.AcceptInvitation(context.Background(), &tenantv1.AcceptInvitationRequest{
		Token: secretToken, Email: "bob@acme.example", Record: []byte{1},
	})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())
	require.NotContains(t, st.Message(), secretToken)
	require.NotContains(t, st.Message(), tenantID.String())
	require.NotContains(t, st.Message(), "bob@acme.example")
	row, err := tenants.FindByID(context.Background(), tenantID.String())
	require.NoError(t, err)
	require.Equal(t, journey.StatusActive, row.Status) // no rewind
}

// TKT-368b: accepting a successor invite when the tenant is already
// waiting_for_payment is idempotent success — no rewind, no false failure.
func TestAcceptInvitation_RepeatedAcceptIdempotent(t *testing.T) {
	tenantID := uuid.New()
	tenants := journey.NewMemTenantStore()
	require.NoError(t, tenants.Insert(context.Background(), &journey.Tenant{
		ID: tenantID.String(), Slug: "acme", Status: journey.StatusWaitForPayment,
	}))
	srv := &JourneyGRPCServer{
		Svc: &journey.Service{Tenants: tenants},
		AcceptInviteFn: func(ctx context.Context, token, email string, record []byte) (*authz.InviteAcceptResult, error) {
			return &authz.InviteAcceptResult{
				Identity: authz.TenantIdentity{TenantID: tenantID},
				Channel:  authz.TenantChannel{Slug: "acme", TenantID: tenantID},
			}, nil
		},
	}
	resp, err := srv.AcceptInvitation(context.Background(), &tenantv1.AcceptInvitationRequest{
		Token: "tok", Email: "bob@acme.example", Record: []byte{1},
	})
	require.NoError(t, err)
	require.Equal(t, "accepted", resp.GetStatus())
	row, err := tenants.FindByID(context.Background(), tenantID.String())
	require.NoError(t, err)
	require.Equal(t, journey.StatusWaitForPayment, row.Status)
}

func TestAcceptInvitation_RejectsEmptyRecordAndFailsClosed(t *testing.T) {
	srv := &JourneyGRPCServer{Svc: &journey.Service{Tenants: journey.NewMemTenantStore()}}
	// Nil seam: fail closed Unavailable, never a fabricated accept.
	_, err := srv.AcceptInvitation(context.Background(), &tenantv1.AcceptInvitationRequest{
		Token: "tok", Email: "bob@acme.example", Record: []byte{1},
	})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())

	srv.AcceptInviteFn = func(ctx context.Context, token, email string, record []byte) (*authz.InviteAcceptResult, error) {
		t.Fatal("must not be called for an empty record")
		return nil, nil
	}
	// Empty record: shape violation before any store touch.
	_, err = srv.AcceptInvitation(context.Background(), &tenantv1.AcceptInvitationRequest{
		Token: "tok", Email: "bob@acme.example", Record: nil,
	})
	st, ok = status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestAcceptInvitation_DenialCollapsesToInvalidArgument(t *testing.T) {
	srv := &JourneyGRPCServer{
		Svc: &journey.Service{Tenants: journey.NewMemTenantStore()},
		AcceptInviteFn: func(ctx context.Context, token, email string, record []byte) (*authz.InviteAcceptResult, error) {
			return nil, authz.ErrEnrollmentDenied
		},
	}
	_, err := srv.AcceptInvitation(context.Background(), &tenantv1.AcceptInvitationRequest{
		Token: "tok", Email: "bob@acme.example", Record: []byte{1},
	})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
	require.NotContains(t, st.Message(), "tok")
}

// TKT-331j — DeclineInvitation: delegation via the seam with the
// channel resolved from the pending row's tenant slug, denial
// collapse, and fail-closed posture.
func newDeclineFx(t *testing.T) (*JourneyGRPCServer, string) {
	t.Helper()
	tenantID := uuid.NewString()
	tenants := journey.NewMemTenantStore()
	require.NoError(t, tenants.Insert(context.Background(), &journey.Tenant{
		ID: tenantID, Slug: "acme", Name: "Acme", SchemaName: "tenant_acme", Status: journey.StatusActive,
	}))
	row := pendingAdminInviteRow{
		ID:             uuid.NewString(),
		TenantSlug:     "acme",
		EncryptedEmail: []byte("fake:bob@acme.example"),
		Role:           "b2.org_admin",
		Token:          "raw-token-abc",
		ExpiresAt:      time.Now().Add(24 * time.Hour),
	}
	return &JourneyGRPCServer{
		Svc:            &journey.Service{Tenants: tenants},
		PendingDecrypt: fakePendingDecrypt,
		PendingPeek: func(ctx context.Context, tok string) (*pendingAdminInviteRow, error) {
			if tok != "raw-token-abc" {
				return nil, fmt.Errorf("miss")
			}
			cp := row
			return &cp, nil
		},
	}, tenantID
}

func TestDeclineInvitation_DelegatesWithResolvedChannel(t *testing.T) {
	srv, tenantID := newDeclineFx(t)
	var gotCh authz.TenantChannel
	var gotToken, gotEmail string
	srv.DeclineInviteFn = func(ctx context.Context, ch authz.TenantChannel, token, email string) error {
		gotCh, gotToken, gotEmail = ch, token, email
		return nil
	}
	resp, err := srv.DeclineInvitation(context.Background(), &tenantv1.DeclineInvitationRequest{
		Token: "raw-token-abc", Email: " Bob@Acme.Example ",
	})
	require.NoError(t, err)
	require.True(t, resp.GetDeclined())
	require.Equal(t, "acme", gotCh.Slug)
	require.Equal(t, tenantID, gotCh.TenantID.String())
	require.Equal(t, "tenant_acme", gotCh.Schema)
	require.Equal(t, "raw-token-abc", gotToken)
	require.Equal(t, "bob@acme.example", gotEmail) // normalized server-side
}

func TestDeclineInvitation_DenialCollapsesAndFailsClosed(t *testing.T) {
	srv, _ := newDeclineFx(t)
	// Nil seam: fail closed Unavailable, never a fabricated decline.
	_, err := srv.DeclineInvitation(context.Background(), &tenantv1.DeclineInvitationRequest{
		Token: "raw-token-abc", Email: "bob@acme.example",
	})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())

	srv.DeclineInviteFn = func(ctx context.Context, ch authz.TenantChannel, token, email string) error {
		return authz.ErrEnrollmentDenied
	}
	_, err = srv.DeclineInvitation(context.Background(), &tenantv1.DeclineInvitationRequest{
		Token: "raw-token-abc", Email: "bob@acme.example",
	})
	st, ok = status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
	require.NotContains(t, st.Message(), "raw-token-abc")

	// Unknown token: generic NotFound (no oracle, token never echoed).
	_, err = srv.DeclineInvitation(context.Background(), &tenantv1.DeclineInvitationRequest{
		Token: "unknown-raw-token-abc", Email: "bob@acme.example",
	})
	st, ok = status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.NotFound, st.Code())
	require.NotContains(t, st.Message(), "raw-token-abc")
}

func TestResolvePendingInvite_IncludesTenantName(t *testing.T) {
	srv := newPendingFx(t, "raw-token-abc", "bob@acme.example")
	resp, err := srv.ResolvePendingInvite(context.Background(), &tenantv1.ResolvePendingInviteRequest{Token: "raw-token-abc"})
	require.NoError(t, err)
	require.Equal(t, "Acme", resp.GetTenantName())
	require.NotEqual(t, resp.GetTenantName(), resp.GetTenantId())
}
