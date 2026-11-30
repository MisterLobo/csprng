package authz

// TKT-347b: hermetic proof of the sha-first / v5-fallback resolver on the
// C-side login door. These tests drive the resolver through the SAME
// entry points production uses — ResolveRecordEmailInChannel (the OPAQUE
// verifier arm) and TenantIdentityInChannel (the mint arm) — against the
// in-memory seams, so no venue is required and every new branch is
// exercised.

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// TestSameEmailOtherTenantResolvesIndependently pins ADR-025:105: the
// same email is two distinct tenant-local identities in two tenants. The
// sha derivation is tenant-bound, and each door serves only its OWN
// verifier and roles. No anchor row is seeded at all, so this also proves
// the canonical branch does not consult the anchor (TKT-347b contract).
func TestSameEmailOtherTenantResolvesIndependently(t *testing.T) {
	ctx := context.Background()
	indexer := &fakeBlindIndexer{}
	repo := NewInMemoryMembershipRepository()
	repo.BlindIndex = indexer
	ident := NewInMemoryTenantIdentityStore()
	repo.TenantIdent = ident

	const email = "shared-email@example.com"
	tag := fakeTag(email)
	alpha := TenantChannel{Slug: "alpha", TenantID: uuid.New(), Schema: "tenant_alpha"}
	beta := TenantChannel{Slug: "beta", TenantID: uuid.New(), Schema: "tenant_beta"}

	shaAlpha := DeriveAutoReleaseUserID(alpha.TenantID.String(), tag)
	shaBeta := DeriveAutoReleaseUserID(beta.TenantID.String(), tag)
	require.NotEqual(t, shaAlpha, shaBeta,
		"the sha derivation must be tenant-bound, or one tenant's door could serve the other's credential")

	verifierAlpha := []byte("alpha-tenant-verifier")
	verifierBeta := []byte("beta-tenant-verifier")
	ident.SeedIdentity(alpha, "alphaTenantLoginID", shaAlpha, verifierAlpha, RoleConsumer)
	ident.SeedIdentity(beta, "betaTenantLoginID", shaBeta, verifierBeta, RoleIndependent)
	// Deliberately NO SeedUserLookup: a sha-bound row resolves with no
	// anchor row, so the fallback cannot be what makes this test pass.

	// Leg 1 — each door serves its own verifier bytes.
	readAlpha, err := ResolveRecordEmailInChannel(ctx, alpha, email, indexer, repo)
	require.NoError(t, err)
	require.True(t, readAlpha.Found, "the sha-bound identity must resolve at its own door")
	require.Equal(t, verifierAlpha, readAlpha.Record, "the verifier must be byte-identical")
	require.Equal(t, alpha.TenantID.String(), readAlpha.Tenant, "the serve must name the serving tenant")

	readBeta, err := ResolveRecordEmailInChannel(ctx, beta, email, indexer, repo)
	require.NoError(t, err)
	require.True(t, readBeta.Found, "the same email must resolve independently in the other tenant")
	require.Equal(t, verifierBeta, readBeta.Record, "the other tenant must serve its OWN verifier")
	require.NotEqual(t, readAlpha.Record, readBeta.Record, "one email must not collapse two tenants' credentials")
	require.Equal(t, beta.TenantID.String(), readBeta.Tenant)

	// Leg 2 — each door mints its own tenant and roles for its own id.
	gotAlpha, err := TenantIdentityInChannel(WithTenantChannel(ctx, alpha), alpha, email, repo)
	require.NoError(t, err)
	require.Equal(t, shaAlpha, gotAlpha.UserID, "the mint leg must resolve the sha-derived id")
	require.Equal(t, alpha.TenantID, gotAlpha.TenantID)
	require.Equal(t, []Role{RoleConsumer}, gotAlpha.Roles)

	gotBeta, err := TenantIdentityInChannel(WithTenantChannel(ctx, beta), beta, email, repo)
	require.NoError(t, err)
	require.Equal(t, shaBeta, gotBeta.UserID)
	require.Equal(t, beta.TenantID, gotBeta.TenantID)
	require.Equal(t, []Role{RoleIndependent}, gotBeta.Roles)
}

// TestUnknownEmailMatchesAnchorWithoutGrantByteForByte pins the primary
// auth-boundary property of the ruling: a wholly unknown email and a
// KNOWN anchor whose human holds no active grant in this tenant must be
// indistinguishable on every axis the caller can observe — the direct
// resolver sentinel, the dummy `RecordResolution` shape, and the
// constant-time dummy cost class. No branch name may leak into either
// error.
func TestUnknownEmailMatchesAnchorWithoutGrantByteForByte(t *testing.T) {
	ctx := context.Background()
	indexer := &fakeBlindIndexer{}
	repo := NewInMemoryMembershipRepository()
	repo.BlindIndex = indexer
	ident := NewInMemoryTenantIdentityStore()
	repo.TenantIdent = ident
	ch := TenantChannel{Slug: "acme", TenantID: uuid.New(), Schema: "tenant_acme"}

	const unknownEmail = "never-seen@example.com"
	const anchoredEmail = "known-anchor-no-grant@example.com"

	// The anchor-without-grant population: a real anchor row carries this
	// email's tag, but neither the sha key nor the v5 derivation owns an
	// ident with an active grant in this tenant.
	anchorID := uuid.New()
	repo.SeedUserLookup(anchorID, fakeTag(anchoredEmail))
	gotAnchor, err := repo.LookupUserIDByBlindIndex(ctx, fakeTag(anchoredEmail))
	require.NoError(t, err, "the anchor must really resolve, or the negative below proves nothing")
	require.Equal(t, anchorID, gotAnchor)

	// Direct resolver: same sentinel, byte-for-byte, with no branch leak.
	_, unknownErr := TenantIdentityForEmailInChannel(ctx, ch, unknownEmail, indexer, repo)
	_, anchoredErr := TenantIdentityForEmailInChannel(ctx, ch, anchoredEmail, indexer, repo)
	require.Error(t, unknownErr)
	require.Error(t, anchoredErr)
	require.True(t, errors.Is(unknownErr, ErrTenantIdentityNotFound), "unknown email must deny as not-found, got %v", unknownErr)
	require.True(t, errors.Is(anchoredErr, ErrTenantIdentityNotFound), "anchor-without-grant must deny as not-found, got %v", anchoredErr)
	require.Equal(t, unknownErr.Error(), anchoredErr.Error(), "the sentinel must be byte-identical, not merely the same class")

	// Verifier arm: identical dummy shape on every observable field.
	unknown, err := ResolveRecordEmailInChannel(ctx, ch, unknownEmail, indexer, repo)
	require.NoError(t, err)
	anchored, err := ResolveRecordEmailInChannel(ctx, ch, anchoredEmail, indexer, repo)
	require.NoError(t, err)
	require.False(t, unknown.Found)
	require.False(t, anchored.Found)
	require.True(t, unknown.Elapsed > 0 && anchored.Elapsed > 0,
		"both denials must traverse the constant-time dummy path, not return early")

	unknownShape, anchoredShape := *unknown, *anchored
	unknownShape.Elapsed, anchoredShape.Elapsed = 0, 0
	require.True(t, reflect.DeepEqual(unknownShape, anchoredShape),
		"unknown email and anchor-without-grant must match on every observable field; got %+v vs %+v",
		unknownShape, anchoredShape)
}
