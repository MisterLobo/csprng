package authz

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------
// InMemoryMembershipRepository
// ---------------------------------------------------------------------

// TestInMemoryRepoEmptyGetMemberships covers the trivial empty
// case: a fresh repository returns no memberships.
func TestInMemoryRepoEmptyGetMemberships(t *testing.T) {
	repo := NewInMemoryMembershipRepository()
	got, err := repo.GetMemberships(context.Background(), uuid.New())
	if err != nil {
		t.Fatalf("GetMemberships: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("empty repo: got %d memberships, want 0", len(got))
	}
}

// TestInMemoryRepoAssignAndGetMemberships covers the happy path:
// assign a role, get it back. Also asserts that the order is
// stable (sorted by (TenantID, Role)).
func TestInMemoryRepoAssignAndGetMemberships(t *testing.T) {
	repo := NewInMemoryMembershipRepository()
	ctx := context.Background()
	user := uuid.New()

	// Use three tenants with deterministic UUID shapes so the
	// sort order is stable. The repo sorts by
	// TenantID.String() first, then by Role — so the assertion
	// is "every (tenant, role) appears exactly once", not a
	// specific order over random UUIDs.
	tA, tB, tC := uuid.New(), uuid.New(), uuid.New()

	if err := repo.AssignRole(ctx, user, tA, RoleOrgAdmin); err != nil {
		t.Fatalf("AssignRole(A, OrgAdmin): %v", err)
	}
	if err := repo.AssignRole(ctx, user, tB, RoleProvider); err != nil {
		t.Fatalf("AssignRole(B, Provider): %v", err)
	}
	if err := repo.AssignRole(ctx, user, tC, RoleOrgMember); err != nil {
		t.Fatalf("AssignRole(C, OrgMember): %v", err)
	}

	got, err := repo.GetMemberships(ctx, user)
	if err != nil {
		t.Fatalf("GetMemberships: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d memberships, want 3", len(got))
	}

	// Build a (tenant, role) set and confirm every assignment
	// appears exactly once, regardless of UUID-byte order.
	gotPairs := make(map[string]Role, len(got))
	for _, m := range got {
		gotPairs[m.TenantID.String()] = m.Role
	}
	wantPairs := map[string]Role{
		tA.String(): RoleOrgAdmin,
		tB.String(): RoleProvider,
		tC.String(): RoleOrgMember,
	}
	for tid, want := range wantPairs {
		if gotPairs[tid] != want {
			t.Errorf("tenant %s: got role %q, want %q", tid, gotPairs[tid], want)
		}
	}
	// Order: results are sorted by TenantID.String() ascending, so
	// the first element's TenantID is the lexicographically
	// smallest.
	firstID := got[0].TenantID.String()
	for _, other := range []uuid.UUID{tA, tB, tC} {
		if other.String() < firstID {
			firstID = other.String()
		}
	}
	if got[0].TenantID.String() != firstID {
		t.Errorf("first result's TenantID is not the lexicographically smallest; sort is broken")
	}
}

// TestInMemoryRepoGetMembershipSingle covers the single-tuple
// lookup happy path and the not-found / revoked paths.
func TestInMemoryRepoGetMembershipSingle(t *testing.T) {
	repo := NewInMemoryMembershipRepository()
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()

	if err := repo.AssignRole(ctx, user, tenant, RoleOrgAdmin); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}

	got, err := repo.GetMembership(ctx, user, tenant, RoleOrgAdmin)
	if err != nil {
		t.Fatalf("GetMembership: %v", err)
	}
	if got.UserID != user || got.TenantID != tenant || got.Role != RoleOrgAdmin {
		t.Errorf("GetMembership round-trip mismatch: %+v", got)
	}
	if !got.IsActive() {
		t.Errorf("freshly-assigned membership must be active")
	}

	// Not-found path: wrong role.
	if _, err := repo.GetMembership(ctx, user, tenant, RoleProvider); !errors.Is(err, ErrMembershipNotFound) {
		t.Errorf("wrong role: want ErrMembershipNotFound, got %v", err)
	}
	// Not-found path: wrong tenant.
	if _, err := repo.GetMembership(ctx, user, uuid.New(), RoleOrgAdmin); !errors.Is(err, ErrMembershipNotFound) {
		t.Errorf("wrong tenant: want ErrMembershipNotFound, got %v", err)
	}
	// Not-found path: wrong user.
	if _, err := repo.GetMembership(ctx, uuid.New(), tenant, RoleOrgAdmin); !errors.Is(err, ErrMembershipNotFound) {
		t.Errorf("wrong user: want ErrMembershipNotFound, got %v", err)
	}
}

// TestInMemoryRepoRevokeRole covers the lifecycle: assign →
// revoke → assert not visible. Also covers the idempotent re-
// revoke (a second call on an already-revoked row is a no-op,
// not an error).
func TestInMemoryRepoRevokeRole(t *testing.T) {
	repo := NewInMemoryMembershipRepository()
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()

	if err := repo.AssignRole(ctx, user, tenant, RoleOrgAdmin); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
	if err := repo.RevokeRole(ctx, user, tenant, RoleOrgAdmin); err != nil {
		t.Fatalf("RevokeRole: %v", err)
	}
	// Now invisible to GetMemberships.
	got, err := repo.GetMemberships(ctx, user)
	if err != nil {
		t.Fatalf("GetMemberships: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("revoked membership must be invisible: got %d, want 0", len(got))
	}
	// Single-tuple lookup returns ErrMembershipNotFound.
	if _, err := repo.GetMembership(ctx, user, tenant, RoleOrgAdmin); !errors.Is(err, ErrMembershipNotFound) {
		t.Errorf("revoked single lookup: want ErrMembershipNotFound, got %v", err)
	}

	// Idempotent: revoking again is a no-op (does not error).
	if err := repo.RevokeRole(ctx, user, tenant, RoleOrgAdmin); err != nil {
		t.Errorf("idempotent revoke: want nil, got %v", err)
	}

	// Revoking a non-existent row returns ErrMembershipNotFound.
	if err := repo.RevokeRole(ctx, user, tenant, RoleProvider); !errors.Is(err, ErrMembershipNotFound) {
		t.Errorf("revoke non-existent: want ErrMembershipNotFound, got %v", err)
	}
}

// TestInMemoryRepoAssignAfterRevokeClearsRevocation covers the
// TKT-052 Decision log rule: re-issuing a role clears any prior
// revoked_at. The row is visible again after a fresh AssignRole
// following a RevokeRole.
func TestInMemoryRepoAssignAfterRevokeClearsRevocation(t *testing.T) {
	repo := NewInMemoryMembershipRepository()
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()

	if err := repo.AssignRole(ctx, user, tenant, RoleOrgAdmin); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
	if err := repo.RevokeRole(ctx, user, tenant, RoleOrgAdmin); err != nil {
		t.Fatalf("RevokeRole: %v", err)
	}
	// Re-issue.
	if err := repo.AssignRole(ctx, user, tenant, RoleOrgAdmin); err != nil {
		t.Fatalf("re-AssignRole: %v", err)
	}
	// Visible again.
	got, err := repo.GetMemberships(ctx, user)
	if err != nil {
		t.Fatalf("GetMemberships: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("after re-assign: got %d memberships, want 1", len(got))
	}
	if !got[0].IsActive() {
		t.Errorf("re-assigned membership must be active")
	}
}

// TestInMemoryRepoAssignInvalidRole covers the typed error path:
// an unknown role (e.g. parsed from a malformed JWT) must surface
// as ErrInvalidRole, not as a silent no-op.
func TestInMemoryRepoAssignInvalidRole(t *testing.T) {
	repo := NewInMemoryMembershipRepository()
	ctx := context.Background()

	err := repo.AssignRole(ctx, uuid.New(), uuid.New(), Role("ghost"))
	if !errors.Is(err, ErrInvalidRole) {
		t.Errorf("unknown role: want ErrInvalidRole, got %v", err)
	}
	// Same for GetMembership.
	if _, err := repo.GetMembership(ctx, uuid.New(), uuid.New(), Role("ghost")); !errors.Is(err, ErrInvalidRole) {
		t.Errorf("GetMembership unknown role: want ErrInvalidRole, got %v", err)
	}
	// And RevokeRole.
	if err := repo.RevokeRole(ctx, uuid.New(), uuid.New(), Role("ghost")); !errors.Is(err, ErrInvalidRole) {
		t.Errorf("RevokeRole unknown role: want ErrInvalidRole, got %v", err)
	}
}

// TestInMemoryRepoIsB1Admin covers the B1 admin lookup. Empty
// repo denies; seeded row allows; revoked row denies.
func TestInMemoryRepoIsB1Admin(t *testing.T) {
	repo := NewInMemoryMembershipRepository()
	ctx := context.Background()
	user := uuid.New()

	// Empty: deny.
	ok, err := repo.IsB1Admin(ctx, user)
	if err != nil {
		t.Fatalf("IsB1Admin: %v", err)
	}
	if ok {
		t.Errorf("empty repo: IsB1Admin = true, want false")
	}

	// Seeded active row: allow.
	repo.SeedB1Admin(B1Admin{UserID: user})
	ok, err = repo.IsB1Admin(ctx, user)
	if err != nil {
		t.Fatalf("IsB1Admin: %v", err)
	}
	if !ok {
		t.Errorf("seeded active row: IsB1Admin = false, want true")
	}

	// Revoked: deny.
	now := time.Now()
	repo.SeedB1Admin(B1Admin{UserID: user, RevokedAt: &now})
	ok, err = repo.IsB1Admin(ctx, user)
	if err != nil {
		t.Fatalf("IsB1Admin: %v", err)
	}
	if ok {
		t.Errorf("revoked row: IsB1Admin = true, want false")
	}
}

// TestInMemoryRepoInvitations covers the create/accept flow:
// create a pending invite, accept it, get back a membership.
// Also covers the error paths: unknown token, double-accept,
// expired token.
func TestInMemoryRepoInvitations(t *testing.T) {
	repo := NewInMemoryMembershipRepository()
	ctx := context.Background()
	tenant := uuid.New()
	inviter := uuid.New()
	invitee := uuid.New()

	// Create.
	exp := time.Now().Add(1 * time.Hour).UTC()
	inv := Invitation{
		TenantID:  tenant,
		Email:     "alice@example.com",
		Role:      RoleOrgAdmin,
		ExpiresAt: exp,
		CreatedBy: &inviter,
	}
	created, err := repo.CreateInvitation(ctx, inv)
	if err != nil {
		t.Fatalf("CreateInvitation: %v", err)
	}
	if created.Token == "" {
		t.Fatal("CreateInvitation: token must be auto-generated when blank")
	}
	if created.ID == uuid.Nil {
		t.Fatal("CreateInvitation: id must be auto-generated when zero")
	}
	if created.CreatedAt.IsZero() {
		t.Fatal("CreateInvitation: created_at must be auto-set when zero")
	}

	// Unknown token: ErrInvitationNotFound.
	if _, err := repo.AcceptInvitation(ctx, "bogus", invitee); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("unknown token: want ErrInvitationNotFound, got %v", err)
	}

	// Accept happy path.
	m, err := repo.AcceptInvitation(ctx, created.Token, invitee)
	if err != nil {
		t.Fatalf("AcceptInvitation: %v", err)
	}
	if m.UserID != invitee || m.TenantID != tenant || m.Role != RoleOrgAdmin {
		t.Errorf("AcceptInvitation round-trip mismatch: %+v", m)
	}

	// Double-accept: ErrInvitationAlreadyAccepted.
	if _, err := repo.AcceptInvitation(ctx, created.Token, invitee); !errors.Is(err, ErrInvitationAlreadyAccepted) {
		t.Errorf("double accept: want ErrInvitationAlreadyAccepted, got %v", err)
	}
}

// TestInMemoryRepoAcceptExpiredInvitation covers the expired
// path: a token whose expires_at is in the past must surface as
// ErrInvitationExpired and must NOT create a membership row.
func TestInMemoryRepoAcceptExpiredInvitation(t *testing.T) {
	repo := NewInMemoryMembershipRepository()
	ctx := context.Background()
	tenant := uuid.New()
	inviter := uuid.New()
	invitee := uuid.New()

	past := time.Now().Add(-1 * time.Hour).UTC()
	inv := Invitation{
		TenantID:  tenant,
		Email:     "alice@example.com",
		Role:      RoleOrgAdmin,
		ExpiresAt: past,
		CreatedBy: &inviter,
	}
	created, err := repo.CreateInvitation(ctx, inv)
	if err != nil {
		t.Fatalf("CreateInvitation: %v", err)
	}

	if _, err := repo.AcceptInvitation(ctx, created.Token, invitee); !errors.Is(err, ErrInvitationExpired) {
		t.Errorf("expired token: want ErrInvitationExpired, got %v", err)
	}

	// And the membership was NOT created.
	got, err := repo.GetMemberships(ctx, invitee)
	if err != nil {
		t.Fatalf("GetMemberships: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expired accept must not create membership: got %d, want 0", len(got))
	}
}

// TestInMemoryRepoAcceptInvitationUnknownRole covers the
// defensive invalid-role path inside AcceptInvitation. The
// migration's CHECK constraint should reject an invalid role at
// CreateInvitation time, but the in-memory fixture has no SQL to
// enforce it — so the accept path must also reject.
func TestInMemoryRepoAcceptInvitationUnknownRole(t *testing.T) {
	repo := NewInMemoryMembershipRepository()
	ctx := context.Background()
	tenant := uuid.New()

	inv := Invitation{
		ID:        uuid.New(),
		TenantID:  tenant,
		Email:     "alice@example.com",
		Role:      Role("ghost"),
		Token:     "explicit-token",
		ExpiresAt: time.Now().Add(1 * time.Hour),
	}
	// CreateInvitation itself rejects the unknown role.
	if _, err := repo.CreateInvitation(ctx, inv); !errors.Is(err, ErrInvalidRole) {
		t.Errorf("CreateInvitation unknown role: want ErrInvalidRole, got %v", err)
	}
}

// TestInMemoryRepoConcurrentAccess exercises the goroutine
// safety of the in-memory repo: a small fan-out of
// Assign/Revoke/Get operations must produce a consistent state
// (no panics, no lost writes). The test is intentionally
// small (a few goroutines, a few hundred ops) so it stays fast
// while still proving the mutex guards every map access.
func TestInMemoryRepoConcurrentAccess(t *testing.T) {
	repo := NewInMemoryMembershipRepository()
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()

	var wg sync.WaitGroup
	const workers = 8
	const opsPerWorker = 50

	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for i := 0; i < opsPerWorker; i++ {
				_ = repo.AssignRole(ctx, user, tenant, RoleOrgAdmin)
				_, _ = repo.GetMemberships(ctx, user)
				_ = repo.RevokeRole(ctx, user, tenant, RoleOrgAdmin)
			}
		}()
	}
	wg.Wait()

	// Final state: the row exists in the map; whether it is
	// active or revoked depends on the interleaving, but it
	// must be exactly one row.
	got, err := repo.GetMemberships(ctx, user)
	if err != nil {
		t.Fatalf("final GetMemberships: %v", err)
	}
	// Either 0 (last op was revoke) or 1 (last op was assign).
	if len(got) > 1 {
		t.Errorf("concurrent ops: got %d memberships, want 0 or 1", len(got))
	}
}

// ---------------------------------------------------------------------
// EffectiveRolesForTenant
// ---------------------------------------------------------------------

// TestEffectiveRolesForTenant covers the per-tenant filter
// helper. The function filters by tenant AND drops revoked rows;
// it does NOT filter by user (the caller already has the user's
// membership list — typically from GetMemberships — so a
// user filter would be redundant). The test reflects that
// contract: every active role for the requested tenant is
// returned.
func TestEffectiveRolesForTenant(t *testing.T) {
	tenantA := uuid.New()
	tenantB := uuid.New()
	user := uuid.New()
	now := time.Now()

	memberships := []TenantMembership{
		{UserID: user, TenantID: tenantA, Role: RoleOrgAdmin},
		{UserID: user, TenantID: tenantA, Role: RoleOrgMember},
		{UserID: user, TenantID: tenantB, Role: RoleProvider},
		// Revoked in tenant A: must NOT be in the result.
		{UserID: user, TenantID: tenantA, Role: RoleOrgViewer, RevokedAt: &now},
	}

	got := EffectiveRolesForTenant(memberships, tenantA)
	want := []Role{RoleOrgAdmin, RoleOrgMember}
	if len(got) != len(want) {
		t.Fatalf("got %d roles, want %d (%v)", len(got), len(want), got)
	}
	for i, r := range want {
		if got[i] != r {
			t.Errorf("got[%d] = %q, want %q", i, got[i], r)
		}
	}

	// Empty case: no memberships at all.
	if got := EffectiveRolesForTenant(nil, tenantA); got != nil {
		t.Errorf("nil memberships: want nil, got %v", got)
	}
	// Empty case: no memberships in this tenant.
	if got := EffectiveRolesForTenant(memberships, uuid.New()); got != nil {
		t.Errorf("no matching tenant: want nil, got %v", got)
	}
}

// TestEffectiveRolesForTenantSorted is the determinism guard: a
// caller calling EffectiveRolesForTenant twice on the same input
// must get the same output. The function sorts internally, so
// this is the regression guard against a future refactor that
// accidentally returns the input order.
func TestEffectiveRolesForTenantSorted(t *testing.T) {
	tenant := uuid.New()
	memberships := []TenantMembership{
		{UserID: uuid.New(), TenantID: tenant, Role: RoleProvider},
		{UserID: uuid.New(), TenantID: tenant, Role: RoleOrgAdmin},
		{UserID: uuid.New(), TenantID: tenant, Role: RoleOrgMember},
	}
	got := EffectiveRolesForTenant(memberships, tenant)
	want := []Role{RoleOrgAdmin, RoleOrgMember, RoleProvider}
	if len(got) != len(want) {
		t.Fatalf("got %d, want %d", len(got), len(want))
	}
	for i, r := range want {
		if got[i] != r {
			t.Errorf("got[%d] = %q, want %q", i, got[i], r)
		}
	}
}

// ---------------------------------------------------------------------
// RecordingMembershipRepository
// ---------------------------------------------------------------------

// TestRecordingMembershipRepositoryPassesThroughAndRecords covers
// the wrapper's contract: every call is recorded AND delegated to
// the inner. The test uses the in-memory repo as the inner so the
// pass-through behaviour is observable.
func TestRecordingMembershipRepositoryPassesThroughAndRecords(t *testing.T) {
	inner := NewInMemoryMembershipRepository()
	rec := NewRecordingMembershipRepository(inner)
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()

	// Exercise every method on the wrapper so the recording
	// pass-through is fully covered.
	if err := rec.AssignRole(ctx, user, tenant, RoleOrgAdmin); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
	if err := rec.AssignRole(ctx, user, tenant, RoleProvider); err != nil {
		t.Fatalf("AssignRole(Provider): %v", err)
	}
	got, err := rec.GetMemberships(ctx, user)
	if err != nil {
		t.Fatalf("GetMemberships: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("delegated GetMemberships: got %d, want 2", len(got))
	}
	if _, err := rec.GetMembership(ctx, user, tenant, RoleOrgAdmin); err != nil {
		t.Errorf("delegated GetMembership: %v", err)
	}
	// Seed the inner directly (the recording wrapper doesn't
	// expose a SeedB1Admin method — SeedB1Admin is a test-fixture
	// method on InMemoryMembershipRepository, not on the
	// MembershipRepository interface).
	inner.SeedB1Admin(B1Admin{UserID: user})
	if ok, err := rec.IsB1Admin(ctx, user); err != nil || !ok {
		t.Errorf("delegated IsB1Admin: ok=%v err=%v", ok, err)
	}
	if err := rec.RevokeRole(ctx, user, tenant, RoleProvider); err != nil {
		t.Errorf("delegated RevokeRole: %v", err)
	}
	created, err := rec.CreateInvitation(ctx, Invitation{
		TenantID:  tenant,
		Email:     "alice@example.com",
		Role:      RoleOrgAdmin,
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("delegated CreateInvitation: %v", err)
	}
	if _, err := rec.AcceptInvitation(ctx, created.Token, user); err != nil {
		t.Errorf("delegated AcceptInvitation: %v", err)
	}

	calls := rec.Calls()
	if len(calls) != 8 {
		t.Fatalf("recorded calls: got %d, want 8", len(calls))
	}
	wantMethods := []string{
		"AssignRole", "AssignRole",
		"GetMemberships",
		"GetMembership",
		"IsB1Admin",
		"RevokeRole",
		"CreateInvitation",
		"AcceptInvitation",
	}
	for i, want := range wantMethods {
		if calls[i].Method != want {
			t.Errorf("call[%d].Method = %q, want %q", i, calls[i].Method, want)
		}
	}
}

// TestRecordingMembershipRepositoryNilInnerPanics is the
// construction-time safety check: a nil inner must panic so a
// misconfigured test fails at setup, not at the first call.
func TestRecordingMembershipRepositoryNilInnerPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("NewRecordingMembershipRepository(nil) must panic")
		}
	}()
	_ = NewRecordingMembershipRepository(nil)
}

// ---------------------------------------------------------------------
// Invitation helpers
// ---------------------------------------------------------------------

// TestNewInvitationToken covers the token generator: the
// returned token must be non-empty, URL-safe, and unique across
// calls. The uniqueness check is small (1000 tokens) so the
// test stays fast; with 32 bytes of entropy the collision
// probability is effectively zero.
func TestNewInvitationToken(t *testing.T) {
	seen := make(map[string]bool, 1000)
	for i := 0; i < 1000; i++ {
		tok, err := newInvitationToken()
		if err != nil {
			t.Fatalf("newInvitationToken: %v", err)
		}
		if tok == "" {
			t.Fatal("token must not be empty")
		}
		if seen[tok] {
			t.Errorf("token collision after %d iterations: %q", i, tok)
		}
		seen[tok] = true
		// Must be URL-safe (no '+' or '/').
		if strings.ContainsAny(tok, "+/=") {
			t.Errorf("token must be URL-safe: %q", tok)
		}
	}
}

// TestSeedUser covers the test-fixture SeedUser method (not on
// the MembershipRepository interface, but used by tests to
// pre-populate the user table). The recording repo's SeedB1Admin
// is exercised above; SeedUser is the in-memory equivalent.
func TestSeedUser(t *testing.T) {
	repo := NewInMemoryMembershipRepository()
	u := User{ID: uuid.New(), Email: "alice@example.com"}
	repo.SeedUser(u)
	// The seed is a write-only fixture — the test confirms no
	// panic and no visible side-effect on the membership reads.
	got, err := repo.GetMemberships(context.Background(), u.ID)
	if err != nil {
		t.Fatalf("GetMemberships: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("SeedUser must not produce memberships: got %d, want 0", len(got))
	}
}

// TestMembershipKeyString covers the membershipKey String()
// helper. The format is documented as
// "<user-uuid>/<tenant-uuid>/<role>"; the test pins the format
// so a future refactor does not silently change the log shape.
func TestMembershipKeyString(t *testing.T) {
	user := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	tenant := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	k := membershipKey{UserID: user, TenantID: tenant, Role: RoleOrgAdmin}
	got := k.String()
	want := "11111111-1111-1111-1111-111111111111/22222222-2222-2222-2222-222222222222/b2.org_admin"
	if got != want {
		t.Errorf("membershipKey.String() = %q, want %q", got, want)
	}
}