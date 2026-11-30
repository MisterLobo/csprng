package providerjourney

// TKT-396 mint-side fixture: auto-release returns a signed JWT capability
// in the existing redemption_token response field when a codec is wired;
// without a codec the field stays byte-identical (bare token). No new
// proto field, no persisted token row, no token/nonce logged.

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func mintCapService(t *testing.T, codec authz.CapabilityCodec, bareToken *string) (*Service, *fakeAutoRelease, context.Context) {
	t.Helper()
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	seal := &fakeSeal{}
	reader := &fakeIndustryReader{industry: "tutoring"}
	s := evidenceSvcSealIndustry(f, v, opener, seal, reader)
	rel := newFakeAutoRelease(store)
	s.deps.AutoRelease = rel
	s.deps.EnrollmentCapability = codec
	s.deps.SendApprovalLink = func(_ context.Context, _ string) (string, error) {
		return *bareToken, nil
	}
	return s, rel, anonymousCtx(anonTenantA)
}

// TestSubmitEvidenceMintsSignedCapability — the released response carries
// a verifiable capability whose claims are the EXACT rows auto-release
// wrote (user id, Go-minted provider id, granted membership role).
func TestSubmitEvidenceMintsSignedCapability(t *testing.T) {
	const bare = "minted-redemption-auto-1"
	codec := authz.NewJWTCapabilityCodec([]byte("tkt396-mint-test-secret"), nil)
	s, rel, ctx := mintCapService(t, codec, newBareHolder(bare))

	resp, err := s.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: map[string]string{}})
	require.NoError(t, err)
	token := resp.GetRedemptionToken()
	require.NotEmpty(t, token)
	require.NotEqual(t, bare, token, "the field carries the signed capability, not the bare token")

	cap, err := codec.VerifyCapability(context.Background(), token)
	require.NoError(t, err, "response token must be a verifiable signed capability")
	require.Equal(t, authz.CapabilityKindProvider, cap.Kind)
	require.Equal(t, authz.ProviderEnrollmentPurpose, "onboarding")
	require.Equal(t, anonTenantA, cap.TenantID)
	require.Equal(t, DeriveAutoReleaseUserID(anonTenantA, "hmac-tag"), cap.UserID)
	require.Equal(t, string(AutoReleaseMembershipRole), cap.MembershipRole)
	require.Equal(t, authz.RedemptionNonce(bare), cap.Nonce, "jti binds single-use to the redemption row")

	// The provider id is minted in Go and threaded into the insert, so
	// the token carries the exact row id (not a derivable guess).
	require.Len(t, rel.calls, 1)
	require.NotEqual(t, uuid.Nil, rel.calls[0].ProviderID)
	require.Equal(t, rel.calls[0].ProviderID, cap.ProviderID)
}

// newBareHolder returns a pointer to a copy of bare for the hook closure.
func newBareHolder(bare string) *string { return &bare }

// TestSubmitEvidenceWithoutCodecKeepsBareToken — no codec wired leaves the
// redemption_token response field byte-identical to the landed behavior.
func TestSubmitEvidenceWithoutCodecKeepsBareToken(t *testing.T) {
	const bare = "minted-redemption-auto-2"
	s, rel, ctx := mintCapService(t, nil, newBareHolder(bare))

	resp, err := s.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: map[string]string{}})
	require.NoError(t, err)
	require.Equal(t, bare, resp.GetRedemptionToken())
	require.Len(t, rel.calls, 1)
	require.Equal(t, uuid.Nil, rel.calls[0].ProviderID, "no capability → historical SQL-minted provider id")
}
