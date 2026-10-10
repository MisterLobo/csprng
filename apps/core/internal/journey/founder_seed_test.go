package journey

// TKT-125n: founder-seeder deferral and revocation-hook shapes.
//
// SeedOrgAdmin's grant is venue-exercised end to end by the
// server-package identity tests (TestReadCallerIdentityLiveVenue runs
// the real provision.CompleteSeed chain). This file pins the branches
// that need no database: every unwired dependency defers VISIBLY
// (*provision.SeedDeferredError — provisioning still completes, the
// skip is recorded on the workflow step, exactly the deferred stub's
// observable behavior until the composition lane wires the rest),
// while genuine failures (an unresolvable channel, a blind-index
// outage) are hard errors so the activity retry policy applies. The
// revocation hook fires only after a successful grant.

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/provision"
)

// founderTestIndexer folds every email to one fixed tag (hermetic —
// no key material, no network).
type founderTestIndexer struct {
	tag string
	err error
}

func (f founderTestIndexer) BlindIndexEmailLookup(_ context.Context, _ string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.tag, nil
}

// founderTestAnchors resolves the fixed tag to one anchor id; any
// other tag is the blind-index miss (ErrUserNotFound).
type founderTestAnchors struct {
	anchor uuid.UUID
}

func (f founderTestAnchors) LookupUserIDByBlindIndex(_ context.Context, _ string) (uuid.UUID, error) {
	return f.anchor, nil
}

// founderMissingAnchors is the blind-index miss: the wizard admin
// email has no anchor row.
type founderMissingAnchors struct{}

func (founderMissingAnchors) LookupUserIDByBlindIndex(_ context.Context, _ string) (uuid.UUID, error) {
	return uuid.Nil, authz.ErrUserNotFound
}

// founderTestRevoker records the subjects whose bootstrap window the
// hook ends.
type founderTestRevoker struct {
	revoked []string
}

func (r *founderTestRevoker) RevokeSubject(sub string) {
	r.revoked = append(r.revoked, sub)
}

// founderDir is a hermetic tenant directory seeded with one active
// row. The schema name follows the channel naming rule verbatim
// (`tenant_` + slug), which ResolveTenantChannelByID cross-checks.
func founderDir(tenant uuid.UUID) *authz.InMemoryTenantDirectory {
	dir := &authz.InMemoryTenantDirectory{}
	dir.SeedTenantRow("founder-tenant", tenant, true, "tenant_founder-tenant")
	return dir
}

// founderWired builds the fully wired seeder except the tenant opener
// — the one dependency whose absence still defers, because the write
// cannot run without a handle. Everything short of I/O runs.
func founderWired(tenant uuid.UUID) *FounderSeeder {
	return &FounderSeeder{
		Directory: founderDir(tenant),
		Indexer:   founderTestIndexer{tag: "founder-tag"},
		Anchors:   founderTestAnchors{anchor: uuid.New()},
	}
}

// TestFounderSeedDefersWhenUnwired pins the visible-deferral matrix:
// every missing dependency defers with a recorded reason (never fails
// provisioning, never writes a partial grant), preserving the
// deferred stub's observable behavior until the composition lane
// wires the path.
func TestFounderSeedDefersWhenUnwired(t *testing.T) {
	ctx := context.Background()
	tenant := uuid.New()
	sub := uuid.NewString()
	base := provision.SeedRequest{
		TenantID:   tenant.String(),
		UserID:     sub,
		AdminEmail: "founder@example.test",
	}

	cases := []struct {
		name   string
		seeder *FounderSeeder
		req    provision.SeedRequest
	}{
		{
			name:   "nil receiver",
			seeder: nil,
			req:    base,
		},
		{
			name:   "zero value",
			seeder: &FounderSeeder{},
			req:    base,
		},
		{
			name:   "no tenant directory",
			seeder: &FounderSeeder{Indexer: founderTestIndexer{tag: "t"}, Anchors: founderTestAnchors{anchor: uuid.New()}},
			req:    base,
		},
		{
			name:   "no admin email",
			seeder: founderWired(tenant),
			req:    provision.SeedRequest{TenantID: tenant.String(), UserID: sub},
		},
		{
			name:   "no blind-index anchor path",
			seeder: &FounderSeeder{Directory: founderDir(tenant)},
			req:    base,
		},
		{
			name: "admin email has no anchor row",
			seeder: &FounderSeeder{
				Directory: founderDir(tenant),
				Indexer:   founderTestIndexer{tag: "t"},
				Anchors:   founderMissingAnchors{},
			},
			req: base,
		},
		{
			name:   "no tenant opener",
			seeder: founderWired(tenant),
			req:    base,
		},
		{
			name:   "unaddressable request (bad tenant id)",
			seeder: founderWired(tenant),
			req:    provision.SeedRequest{TenantID: "not-a-uuid", UserID: sub, AdminEmail: "founder@example.test"},
		},
		{
			name:   "unaddressable request (no creator)",
			seeder: founderWired(tenant),
			req:    provision.SeedRequest{TenantID: tenant.String(), AdminEmail: "founder@example.test"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.seeder.SeedOrgAdmin(ctx, tc.req)
			var deferred *provision.SeedDeferredError
			require.ErrorAs(t, err, &deferred,
				"an unwired dependency must defer visibly, got: %v", err)
			require.NotEmpty(t, deferred.Reason,
				"the deferral reason is the workflow step's record")
		})
	}
}

// TestFounderSeedEmailLookupDepClosure pins the TKT-008 carrier rule:
// the email may also arrive from the EmailForTenant dep-closure lookup
// (the tenants row is the rendezvous), a lookup failure is a hard
// error (retryable), and a resolved-but-empty lookup still defers.
func TestFounderSeedEmailLookupDepClosure(t *testing.T) {
	ctx := context.Background()
	tenant := uuid.New()
	sub := uuid.NewString()
	noEmail := provision.SeedRequest{TenantID: tenant.String(), UserID: sub}

	noStore := founderWired(tenant)
	noStore.EmailForTenant = func(context.Context, string) (string, error) {
		return "", errors.New("tenant store down")
	}
	err := noStore.SeedOrgAdmin(ctx, noEmail)
	var deferred *provision.SeedDeferredError
	require.False(t, errors.As(err, &deferred),
		"a lookup outage must be a hard error so the retry policy applies, got: %v", err)
	require.Error(t, err)

	emptyStore := founderWired(tenant)
	emptyStore.EmailForTenant = func(context.Context, string) (string, error) {
		return "   ", nil
	}
	err = emptyStore.SeedOrgAdmin(ctx, noEmail)
	require.ErrorAs(t, err, &deferred,
		"a resolved-but-empty email still defers: %v", err)
	require.Contains(t, deferred.Reason, "no admin email")
}

// TestFounderSeedChannelResolutionIsHardError keeps infra failures
// loud: a directory that cannot resolve a tenant id is NOT a deferral
// (the grant cannot be derived, and a skip would strand the read
// surface silently).
func TestFounderSeedChannelResolutionIsHardError(t *testing.T) {
	ctx := context.Background()
	tenant := uuid.New()

	// A slug-only directory is not the id-keyed seam: the resolution
	// fails with ErrEnrollmentUnavailable, which must surface as a
	// hard error rather than a visible skip.
	slugOnly := &tenantSlugOnlyDir{}
	seeder := &FounderSeeder{
		Directory: slugOnly,
		Indexer:   founderTestIndexer{tag: "t"},
		Anchors:   founderTestAnchors{anchor: uuid.New()},
	}
	err := seeder.SeedOrgAdmin(ctx, provision.SeedRequest{
		TenantID:   tenant.String(),
		UserID:     uuid.NewString(),
		AdminEmail: "founder@example.test",
	})
	var deferred *provision.SeedDeferredError
	require.Error(t, err)
	require.False(t, errors.As(err, &deferred),
		"an unresolvable channel must fail loud, not defer: %v", err)
}

// TestFounderSeedBlindIndexOutageIsHardError pins the same discipline
// on the other consulted dependency.
func TestFounderSeedBlindIndexOutageIsHardError(t *testing.T) {
	ctx := context.Background()
	tenant := uuid.New()
	seeder := &FounderSeeder{
		Directory: founderDir(tenant),
		Indexer:   founderTestIndexer{err: errors.New("hmac down")},
		Anchors:   founderTestAnchors{anchor: uuid.New()},
	}
	err := seeder.SeedOrgAdmin(ctx, provision.SeedRequest{
		TenantID:   tenant.String(),
		UserID:     uuid.NewString(),
		AdminEmail: "founder@example.test",
	})
	var deferred *provision.SeedDeferredError
	require.Error(t, err)
	require.False(t, errors.As(err, &deferred),
		"a blind-index outage must fail loud, not defer: %v", err)
}

// TestFounderSeedNotifyHooksRevocation pins the revocation hook: nil
// receiver and nil revoker are safe no-ops, an empty subject is
// ignored, and a live revoker ends exactly the creator's window.
func TestFounderSeedNotifyHooksRevocation(t *testing.T) {
	ctx := context.Background()
	sub := uuid.NewString()
	req := provision.SeedRequest{TenantID: uuid.NewString(), UserID: sub}

	var nilSeeder *FounderSeeder
	require.NotPanics(t, func() { nilSeeder.NotifyOrgAdminSeeded(ctx, req) })

	noRevoker := &FounderSeeder{}
	require.NotPanics(t, func() { noRevoker.NotifyOrgAdminSeeded(ctx, req) })

	revoker := &founderTestRevoker{}
	seeder := &FounderSeeder{Revoker: revoker}
	seeder.NotifyOrgAdminSeeded(ctx, req)
	require.Equal(t, []string{sub}, revoker.revoked)

	seeder.NotifyOrgAdminSeeded(ctx, provision.SeedRequest{TenantID: req.TenantID, UserID: "  "})
	require.Equal(t, []string{sub}, revoker.revoked,
		"an empty subject never reaches the revoker")
}

// tenantSlugOnlyDir is a TenantDirectory (slug-keyed) without the
// id-keyed half, so ResolveTenantChannelByID cannot resolve a tenant
// id through it.
type tenantSlugOnlyDir struct {
	authz.InMemoryTenantDirectory
}
