package authz

// TKT-396: the auto-released independent/provider audience must enroll
// onto the SAME tenant user id the release wrote (the JWT `sub`), so
// exactly one tenant users row exists and ident.user_id equals that id.
// These fixtures run entirely on the in-memory seams — no DSN, no
// service, no plaintext address persisted or logged.

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// tkt396TenantUsers is the hermetic stand-in for the tenant `users`
// table: one row per tenant-local user id. Auto-release writes the
// derived id; the ceremony's EnsureIdentity writes the id it was
// handed. A converged ceremony leaves exactly one row (R1/R3).
type tkt396TenantUsers map[uuid.UUID]struct{ ID uuid.UUID }

func (u tkt396TenantUsers) add(id uuid.UUID) {
	u[id] = struct{ ID uuid.UUID }{ID: id}
}

func (u tkt396TenantUsers) slice() []struct{ ID uuid.UUID } {
	out := make([]struct{ ID uuid.UUID }, 0, len(u))
	for _, row := range u {
		out = append(out, row)
	}
	return out
}

// tkt396Harness wires the hermetic enrollment world with the blind tag
// that reproduces the release's (tenant, email_lookup) derivation.
func tkt396Harness(t *testing.T, email string) (*enrollHarness, TenantChannel, string, tkt396TenantUsers) {
	t.Helper()
	h := newEnrollHarness()
	h.deps.BlindIndex = &fakeBlindIndexer{}
	tag := fakeTag(email)
	anchor, _, err := h.dir.GetOrCreateUser(h.ctx, email)
	require.NoError(t, err)
	sc := scopeForAnchor(anchor.ID)
	ch := TenantChannel{Slug: sc.SchemaName, TenantID: sc.ScopeID, Schema: sc.SchemaName}
	return h, ch, tag, tkt396TenantUsers{}
}

// tkt396AutoRelease models the release's writes: a users row and an
// ACTIVE c.independent membership under the derived id, with NO ident
// row — exactly the grant the ceremony must adopt.
func tkt396AutoRelease(h *enrollHarness, ch TenantChannel, tag string, users tkt396TenantUsers) uuid.UUID {
	id := DeriveAutoReleaseUserID(ch.TenantID.String(), tag)
	users.add(id)
	h.ident.SeedTenantRolesForTest(ch, id, RoleIndependent)
	return id
}

// tkt396FoldCeremony folds the user id the ceremony wrote (read back
// from the in-memory store) into the users map, deduplicating by id.
func tkt396FoldCeremony(h *enrollHarness, ch TenantChannel, users tkt396TenantUsers) {
	b, ok := h.ident.bySchema[ch.ScopeKey()]
	if !ok {
		return
	}
	for id := range b.byUserID {
		users.add(id)
	}
}

// AC1/AC3: the ceremony reuses the auto-release-derived user id. The
// one tenant users row holds both the release's c.independent grant
// and the ident row whose user_id is the JWT `sub`.
func TestIndependentEnrollmentReusesAutoReleaseUserID(t *testing.T) {
	const email = "provider@example.com"
	h, ch, tag, usersByID := tkt396Harness(t, email)

	// The id the release derived and minted into the JWT.
	wantID := DeriveAutoReleaseUserID(ch.TenantID.String(), tag)
	tkt396AutoRelease(h, ch, tag, usersByID)

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    email,
		Audience: AudienceIndependent,
		Record:   testRecordBytes("tkt396-identity"),
	})
	require.NoError(t, err)

	tkt396FoldCeremony(h, ch, usersByID)
	ident, err := h.ident.LookupIdentityByUserID(h.ctx, ch, wantID)
	require.NoError(t, err)
	users := usersByID.slice()

	require.Len(t, users, 1)
	require.Equal(t, wantID, users[0].ID)
	require.Equal(t, wantID, ident.UserID)
	require.Equal(t, wantID, out.TenantUserID)
	require.Equal(t, []Role{RoleIndependent}, ident.Roles)
}

// AC4: replay converges onto the same single user/identity — a second
// ceremony adds no users row and mints no second identity.
func TestIndependentEnrollmentReplayConverges(t *testing.T) {
	const email = "replay@example.com"
	h, ch, tag, usersByID := tkt396Harness(t, email)

	wantID := DeriveAutoReleaseUserID(ch.TenantID.String(), tag)
	tkt396AutoRelease(h, ch, tag, usersByID)

	req := EnrollmentRequest{
		Email:    email,
		Audience: AudienceIndependent,
		Record:   testRecordBytes("tkt396-replay"),
	}
	first, err := Enroll(h.ctx, h.deps, req)
	require.NoError(t, err)
	tkt396FoldCeremony(h, ch, usersByID)
	countAfterFirst := len(usersByID)

	second, err := Enroll(h.ctx, h.deps, req)
	require.NoError(t, err)
	tkt396FoldCeremony(h, ch, usersByID)
	countAfterSecond := len(usersByID)

	require.Equal(t, countAfterFirst, countAfterSecond)
	require.Equal(t, 1, countAfterSecond)
	require.Equal(t, wantID, first.TenantUserID)
	require.Equal(t, wantID, second.TenantUserID)
}
