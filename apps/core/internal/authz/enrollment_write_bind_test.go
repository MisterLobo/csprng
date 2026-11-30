package authz

// TKT-347a hermetic write-bind fixtures. Both tests are flat (no t.Run)
// so a column-0 "--- PASS: <name>" line is the exact proof each AC bar
// counts. No DSN, no service, no plaintext email at rest.

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// TestEnrollConsumerBindsShaDerivedUserID: a PLAIN /auth/register
// consumer (no capability token) with a mixed-case/whitespace email
// binds the single-sourced sha id of (tenant, normalized blind tag).
// The indexer is wired, so the helper must take the tag Enroll computed
// — not a re-normalized or plaintext input.
func TestEnrollConsumerBindsShaDerivedUserID(t *testing.T) {
	const email = "  Mixed.Case@Example.COM  "
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	h.deps.BlindIndex = &fakeBlindIndexer{}

	blindTag := fakeTag(email)
	wantID := DeriveAutoReleaseUserID(ch.TenantID.String(), blindTag)

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    email,
		Audience: AudienceConsumer,
		AppSlug:  "acme",
		Record:   testRecordBytes("tkt347a-consumer-bind"),
	})
	require.NoError(t, err)

	usersByID := convTenantUsers{}
	capFoldCeremony(h, ch, usersByID)
	require.Equal(t, []uuid.UUID{wantID}, usersByID.ids()) // exactly one tenant user row
	require.Equal(t, wantID, out.TenantUserID)

	ident, err := h.ident.LookupIdentityByUserID(h.ctx, ch, wantID)
	require.NoError(t, err)
	require.Equal(t, wantID, ident.UserID)
	require.Equal(t, []Role{RoleConsumer}, ident.Roles) // role/membership unchanged
	require.Equal(t, RoleConsumer, out.Role)
}

// TestEnrollIntakeBindsShaDerivedUserID: the auto-release/provider
// intake path keeps TKT-396's signed-capability authority. cap.UserID
// is the sha-derived auto-release id; the plain binder is deliberately
// left without an indexer, so it would fall back to the v5 anchor id.
// An ident on cap.UserID therefore proves the capability override —
// not a consumer-fork derivation — is authoritative, and the ident-only
// write creates no consumer membership or second users row.
func TestEnrollIntakeBindsShaDerivedUserID(t *testing.T) {
	const email = "intake-347a@example.com"
	h, ch, usersByID, codec, _ := capHarness(t, email)

	blindTag := fakeTag(email)
	capUserID := DeriveAutoReleaseUserID(ch.TenantID.String(), blindTag)
	providerID := uuid.New()
	usersByID.add(capUserID)
	h.ident.SeedAutoReleaseRows(ch, capUserID, providerID, RoleIndependent)
	token := capMint(t, codec, h, ch, capUserID, providerID, string(RoleIndependent))

	anchor, _, err := h.dir.GetOrCreateUser(h.ctx, email)
	require.NoError(t, err)
	v5ID, err := DeriveTenantUserID(anchor.ID, ch)
	require.NoError(t, err)
	require.NotEqual(t, v5ID, capUserID)

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:       email,
		Audience:    AudienceConsumer,
		AppSlug:     "acme",
		Record:      testRecordBytes("tkt347a-intake-bind"),
		InviteToken: token,
	})
	require.NoError(t, err)

	capFoldCeremony(h, ch, usersByID)
	require.Equal(t, []uuid.UUID{capUserID}, usersByID.ids()) // exactly one tenant user row
	require.Equal(t, capUserID, out.TenantUserID)

	ident, err := h.ident.LookupIdentityByUserID(h.ctx, ch, capUserID)
	require.NoError(t, err)
	require.Equal(t, capUserID, ident.UserID)
	require.Equal(t, capUserID, DeriveAutoReleaseUserID(ch.TenantID.String(), blindTag))
	require.NotContains(t, ident.Roles, RoleConsumer) // no consumer membership created
	require.Equal(t, []Role{RoleIndependent}, ident.Roles)
}
