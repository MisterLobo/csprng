package authz

// TKT-396 R11 (2026-11-24 corrective slice): the enrollment ceremony must
// converge onto the tenant user row the ADR-040 auto-release already wrote
// (id = DeriveAutoReleaseUserID(tenant, blind tag)) when that row holds a
// provider grant, instead of forking a second anchor-derived user row.
// Hermetic: in-memory seams only — no DSN, no plaintext tag persisted, no
// audience gate (convergence derives only from blindTag + membership read).

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// convTenantUsers is a test-local model of the tenant `users` table: one
// row per tenant-local user id. Auto-release writes the derived id; the
// ceremony's EnsureIdentity writes the id it was handed. A converged
// ceremony leaves exactly one row.
type convTenantUsers map[uuid.UUID]struct{ ID uuid.UUID }

func (u convTenantUsers) add(id uuid.UUID) {
	u[id] = struct{ ID uuid.UUID }{ID: id}
}

func (u convTenantUsers) ids() []uuid.UUID {
	out := make([]uuid.UUID, 0, len(u))
	for id := range u {
		out = append(out, id)
	}
	return out
}

// convHarness wires the hermetic enrollment world with a blind tag so
// the ceremony's derivation matches the release's (tenant, tag) input.
// The consumer audience is used deliberately: convergence must fire with
// no AudienceIndependent gate (R11 / AC11).
func convHarness(t *testing.T, email string) (*enrollHarness, TenantChannel, string, convTenantUsers) {
	t.Helper()
	h := newEnrollHarness()
	h.deps.BlindIndex = &fakeBlindIndexer{}
	tag := fakeTag(email)
	_, ch := h.seedTenant("acme")
	return h, ch, tag, convTenantUsers{}
}

// convSeedRelease models the release's write: a tenant users row and an
// ACTIVE c.independent membership under the derived id, with NO ident
// row — exactly the grant the ceremony must adopt.
func convSeedRelease(h *enrollHarness, ch TenantChannel, tag string, users convTenantUsers) uuid.UUID {
	id := DeriveAutoReleaseUserID(ch.TenantID.String(), tag)
	users.add(id)
	h.ident.SeedTenantRolesForTest(ch, id, RoleIndependent)
	return id
}

// convFoldCeremony folds the user id the ceremony wrote (read back from
// the in-memory store) into the users map, deduplicating by id.
func convFoldCeremony(h *enrollHarness, ch TenantChannel, users convTenantUsers) {
	b, ok := h.ident.bySchema[ch.ScopeKey()]
	if !ok {
		return
	}
	for id := range b.byUserID {
		users.add(id)
	}
}

// TestEnrollmentConvergesOntoAutoReleaseUserID (AC9): with a provider
// grant present under the blind-tag-derived id, the ceremony writes the
// ident onto that row — one tenant users row whose id equals the derived
// id, and no forked anchor-derived second row.
func TestEnrollmentConvergesOntoAutoReleaseUserID(t *testing.T) {
	const email = "provider-converge@example.com"
	h, ch, tag, usersByID := convHarness(t, email)

	// The id the release derived from the server-side blind tag only.
	wantID := DeriveAutoReleaseUserID(ch.TenantID.String(), tag)
	convSeedRelease(h, ch, tag, usersByID)

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    email,
		Audience: AudienceConsumer,
		AppSlug:  "acme",
		Record:   testRecordBytes("tkt396-converge"),
	})
	require.NoError(t, err)

	convFoldCeremony(h, ch, usersByID)
	ident, err := h.ident.LookupIdentityByUserID(h.ctx, ch, wantID)
	require.NoError(t, err)
	ids := usersByID.ids()

	require.Equal(t, 1, len(ids))          // exactly ONE tenant users row
	require.Equal(t, wantID, ids[0])       // it is the auto-release row
	require.Equal(t, wantID, ident.UserID) // ident.user_id == derived id
	require.Equal(t, wantID, out.TenantUserID)
	require.Contains(t, ident.Roles, RoleConsumer) // ceremony grant written onto the release row
}

// TestEnrollmentWithoutAutoReleaseGrantUsesDeriveTenantUserID (AC10):
// no provider grant under the derived id → the ceremony keeps the
// byte-identical DeriveTenantUserID fallback, so a plain consumer with no
// auto-release history is unchanged.
func TestEnrollmentWithoutAutoReleaseGrantUsesDeriveTenantUserID(t *testing.T) {
	const email = "consumer-nogrant@example.com"
	h, ch, tag, usersByID := convHarness(t, email)

	// Pre-create the anchor so its id is known before the ceremony.
	anchor, _, err := h.dir.GetOrCreateUser(h.ctx, email)
	require.NoError(t, err)
	wantID, err := DeriveTenantUserID(anchor.ID, ch)
	require.NoError(t, err)
	// No call to convSeedRelease: no auto-release grant exists.
	_ = tag

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    email,
		Audience: AudienceConsumer,
		AppSlug:  "acme",
		Record:   testRecordBytes("tkt396-no-grant"),
	})
	require.NoError(t, err)

	convFoldCeremony(h, ch, usersByID)
	ident, err := h.ident.LookupIdentityByUserID(h.ctx, ch, wantID)
	require.NoError(t, err)
	ids := usersByID.ids()

	require.Equal(t, 1, len(ids))
	require.Equal(t, wantID, ids[0])
	require.Equal(t, wantID, ident.UserID)
	require.Equal(t, wantID, out.TenantUserID)
}
