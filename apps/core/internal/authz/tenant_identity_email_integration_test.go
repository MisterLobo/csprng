package authz

// TKT-202: the EMAIL start point — an email presented pre-auth, resolved
// to a tenant identity and its verifier — executed against a REAL
// database.
//
// WHY A LIVE FILE, given the hermetic suite is green
//
// The hermetic suite cannot see the defect class this change carries, for
// two reasons that are structural rather than accidental:
//
//  1. It drives the IN-MEMORY store. `LookupIdentityByUserID` was added to
//     the Bun store as new production SQL, and no hermetic test executes
//     that statement. A wrong column, a wrong schema qualifier, or a scan
//     that silently yields a zero value all stay invisible until a real
//     database is involved. (The same gap once shipped a production-only
//     denial through a green hermetic suite — see the F1 note at the head
//     of tenant_identity_bun_integration_test.go.)
//  2. It injects its own seams. The live defect that kept login broken
//     after the fix landed was CONFIGURATION — a dev runner loading no
//     `.env`, so there was no tenant to resolve and no blind-index
//     capability. A test that supplies its own slug and its own indexer
//     cannot observe that, and would have reported green.
//
// CONTRACT (identical to the sibling live files): these tests REQUIRE a
// local Postgres at localhost:5432 and FAIL EXPLICITLY when it is
// unreachable — no t.Skip. A silently skipped live test is how the class
// survives.
//
// ISOLATION: each test gets its OWN scratch database (created from
// template0 / UTF8, dropped in t.Cleanup) via openScratchTenantDB. The dev
// database is never a target — this file does not read or write the
// `ggez` venue, so it cannot be affected by, or affect, real data.
//
// WHAT IS PINNED
//
//   - The whole chain: email -> blind-index tag -> anchor -> DeriveTenantUserID
//     -> `ident` row -> verifier bytes, through real SQL on both the
//     platform and the tenant schema.
//   - Both legs, because they are different reads: the verifier read
//     (`ResolveRecordEmailInChannel`) and the mint's tenancy resolution
//     (`TenantIdentityInChannel`).
//   - The negatives that keep the positives honest: a second tenant's
//     identity is unreachable from this one (the isolation claim), a
//     revoked grant denies, and a repository with NO blind-index
//     capability fails closed rather than degrading.
//
// No t.Parallel in this package: these read the same tables the ceremony
// writes.

import (
	"context"
	"errors"
	"testing"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// emailIndexRepo wires a repository the way the production enrollment
// wiring does: the blind-index capability AND the tenant identity seam on
// the SAME repository object, because that is the only shape in which the
// email start point can resolve at all.
func emailIndexRepo(t *testing.T, s *scratchTenantDB, indexer BlindIndexer) *BunMembershipRepository {
	t.Helper()
	repo := NewBunMembershipRepository(s.Platform)
	repo.BlindIndex = indexer
	repo.TenantIdent = NewBunTenantIdentityStore(s.Platform, s.OpenTena)
	return repo
}

// seedAnchorAndEnroll stands up the full enrollment shape for one human in
// one tenant: the platform anchor row carrying the blind-index tag (what
// the dual-write fills), then the real ceremony, which writes the tenant
// triple. Returns the tenant-local user id and the verifier bytes.
func seedAnchorAndEnroll(t *testing.T, s *scratchTenantDB, tn scratchTenant, repo *BunMembershipRepository, email string, role Role, verifier []byte) (uuid.UUID, []byte) {
	t.Helper()
	ctx := context.Background()

	tag, err := repo.BlindIndex.BlindIndexEmailLookup(ctx, NormalizeEmail(email))
	if err != nil {
		t.Fatalf("blind index %q: %v", email, err)
	}
	anchor := models.User{ID: uuid.New(), EmailLookup: &tag}
	if _, err := s.Platform.NewInsert().Model(&anchor).Exec(ctx); err != nil {
		t.Fatalf("seed anchor for %q: %v", email, err)
	}

	// The real ceremony — the same call the enrollment door makes. Built
	// with prepTenantCeremony rather than the sibling file's
	// roleFreeCeremony, which asserts the role is EMPTY because it drives
	// the invite-ACCEPT path; a self-serve enrollment carries its role.
	ceremony, err := prepTenantCeremony(tn.Channel, anchor.ID, email, verifier, "Newcomer")
	if err != nil {
		t.Fatalf("prep ceremony for %q: %v", email, err)
	}
	ceremony.Role = role
	ident, _, err := repo.TenantIdent.EnsureIdentity(ctx, ceremony)
	if err != nil {
		t.Fatalf("ceremony for %q: %v", email, err)
	}
	return ident.UserID, verifier
}

// TestEmailStartPointResolvesVerifierAndTenancyLive is the positive case,
// both legs, through real SQL.
func TestEmailStartPointResolvesVerifierAndTenancyLive(t *testing.T) {
	s := openScratchTenantDB(t)
	tn := newScratchTenant(t, s, "emailco")
	repo := emailIndexRepo(t, s, &fakeBlindIndexer{})

	const email = "newcomer@example.com"
	verifier := []byte("opaque-envelope-bytes-for-the-ceremony")
	tenantUserID, _ := seedAnchorAndEnroll(t, s, tn, repo, email, RoleConsumer, verifier)
	require2(t, tenantUserID != uuid.Nil, "the ceremony must produce a tenant-local user id")

	// Sanity: the row really is in the TENANT table. And on the shared
	// side the assertion is stronger than "no rows" — in this scratch
	// database the shared record table does not EXIST at all, because
	// nothing on this path creates it. That is the structural form of the
	// S3b demotion: a C-side ceremony cannot write a shared verifier
	// because the ceremony never touches the shared store, and it is what
	// makes the read below a proof rather than a coincidence.
	require2(t, tenantIdentCount(t, tn.DB) == 1, "the ceremony must write exactly one ident row")
	require2(t, tenantRowCount(t, tn.DB, "memberships") == 1, "and exactly one membership")
	require2(t, !relationExists(t, s.Platform, "opaque_records"),
		"a C-side ceremony must not create or write the shared record table at all")

	// ---- LEG 1: the verifier read, the shape GetRecord performs. ----
	res, err := ResolveRecordEmailInChannel(context.Background(), tn.Channel, email, repo.BlindIndex, repo)
	require2(t, err == nil, "leg 1 must not error, got %v", err)
	require2(t, res.Found, "leg 1: the enrolled email must be findable in its tenant")
	require2(t, string(res.Record) == string(verifier),
		"leg 1: the verifier must be byte-identical, got %q", res.Record)
	require2(t, res.Tenant == tn.Channel.TenantID.String(),
		"leg 1: must be served as the tenant that holds it, got %q", res.Tenant)
	require2(t, !res.IsB1, "leg 1: a channeled C-side serve is never B1")

	// ---- LEG 2: the mint's tenancy resolution, the shape
	// ExchangeAssertion/MintForAssertion performs. ----
	ident, err := TenantIdentityInChannel(
		WithTenantChannel(context.Background(), tn.Channel), tn.Channel, email, repo)
	require2(t, err == nil, "leg 2 must resolve the tenancy, got %v", err)
	require2(t, ident.UserID == tenantUserID, "leg 2: must resolve the identity the ceremony made")
	require2(t, ident.TenantID == tn.Channel.TenantID, "leg 2: must be scoped to this tenant")
	require2(t, len(ident.Roles) == 1 && ident.Roles[0] == RoleConsumer,
		"leg 2: must carry the granted role, got %v", ident.Roles)
	require2(t, ident.LoginID != "", "leg 2: must surface the login id the token subject is derived from")
}

// TestEmailStartPointIsTenantConfinedLive is the isolation claim, and the
// reason the whole design routes through a derivation rather than a stored
// map: an email that IS enrolled must be UNREACHABLE from another tenant's
// door, and the denial must be indistinguishable from a wholly unknown
// email.
func TestEmailStartPointIsTenantConfinedLive(t *testing.T) {
	s := openScratchTenantDB(t)
	here := newScratchTenant(t, s, "tenantone")
	there := newScratchTenant(t, s, "tenanttwo")
	repo := emailIndexRepo(t, s, &fakeBlindIndexer{})

	const enrolled = "member@tenanttwo.example"
	verifier := []byte("tenant-two-verifier")
	seedAnchorAndEnroll(t, s, there, repo, enrolled, RoleConsumer, verifier)

	ctx := context.Background()

	// At its OWN door it serves.
	own, err := ResolveRecordEmailInChannel(ctx, there.Channel, enrolled, repo.BlindIndex, repo)
	require2(t, err == nil && own.Found, "the identity must serve at its own tenant")
	require2(t, string(own.Record) == string(verifier), "with its own bytes")

	// At ANOTHER tenant's door it must not — and must look exactly like an
	// unknown email, or this door becomes a tenant-membership oracle.
	elsewhere, err := ResolveRecordEmailInChannel(ctx, here.Channel, enrolled, repo.BlindIndex, repo)
	require2(t, err == nil, "a cross-tenant miss must not error, got %v", err)
	require2(t, !elsewhere.Found, "a cross-tenant email must NOT be served")
	require2(t, len(elsewhere.Record) == 0, "a cross-tenant miss must return no bytes")
	require2(t, elsewhere.Tenant == "", "a cross-tenant miss must name no tenant")

	// And the two misses must be the SAME shape, which is the property that
	// stops the response from answering "does this human exist elsewhere".
	unknown, err := ResolveRecordEmailInChannel(ctx, here.Channel, "nobody@example.com", repo.BlindIndex, repo)
	require2(t, err == nil && !unknown.Found, "an unknown email must miss")
	require2(t, unknown.Found == elsewhere.Found &&
		len(unknown.Record) == len(elsewhere.Record) &&
		unknown.Tenant == elsewhere.Tenant,
		"a cross-tenant miss and an unknown email must be indistinguishable")

	// The tenancy leg must refuse it identically.
	_, terr := TenantIdentityInChannel(WithTenantChannel(ctx, here.Channel), here.Channel, enrolled, repo)
	require2(t, isNoTenancy(terr), "leg 2 must refuse a cross-tenant email, got %v", terr)
}

// TestEmailStartPointDeniesRevokedAndUnprovisionedLive pins the two
// remaining ways the chain must not serve: a ceremony whose grant was
// revoked (the identifier is known, the tenancy is not), and a repository
// with no blind-index capability (a wiring fault, which must fail LOUD
// rather than masquerade as an unknown email).
func TestEmailStartPointDeniesRevokedAndUnprovisionedLive(t *testing.T) {
	s := openScratchTenantDB(t)
	tn := newScratchTenant(t, s, "revokeco")
	repo := emailIndexRepo(t, s, &fakeBlindIndexer{})

	const email = "revoked@example.com"
	verifier := []byte("revoked-verifier")
	tenantUserID, _ := seedAnchorAndEnroll(t, s, tn, repo, email, RoleConsumer, verifier)

	ctx := context.Background()

	// Served while the grant stands — so the denial below is the REVOCATION
	// and not a fixture that never worked.
	before, err := ResolveRecordEmailInChannel(ctx, tn.Channel, email, repo.BlindIndex, repo)
	require2(t, err == nil && before.Found, "must serve before revocation, else the negative below proves nothing")

	// Revoke through the store's own writer, not a hand-edited row.
	if err := revokeTenantRole(t, tn.DB, tenantUserID, RoleConsumer); err != nil {
		t.Fatalf("revoke: %v", err)
	}

	after, err := ResolveRecordEmailInChannel(ctx, tn.Channel, email, repo.BlindIndex, repo)
	require2(t, err == nil, "a revoked identity is a miss, not an error, got %v", err)
	require2(t, !after.Found, "a revoked grant must not serve a verifier")
	require2(t, len(after.Record) == 0, "and must return no bytes")

	if _, terr := TenantIdentityInChannel(WithTenantChannel(ctx, tn.Channel), tn.Channel, email, repo); !isNoTenancy(terr) {
		t.Fatalf("leg 2 must refuse a revoked identity, got %v", terr)
	}

	// A repository with NO blind-index capability is a WIRING fault. It
	// must fail closed as UNAVAILABLE, never degrade to a plaintext email
	// lookup and never read as an unknown subject — a silent permanent
	// login failure that looks exactly like a wrong password is the worst
	// available outcome, and the case the live dev-runner miss produced.
	blindless := NewBunMembershipRepository(s.Platform)
	blindless.TenantIdent = NewBunTenantIdentityStore(s.Platform, s.OpenTena)
	_, berr := ResolveRecordEmailInChannel(ctx, tn.Channel, email, blindless.BlindIndex, blindless)
	require2(t, berr != nil, "a repository with no blind-index capability must fail closed")
	require2(t, isStoreUnavailable(berr), "…as UNAVAILABLE, got %v", berr)

	if _, bterr := TenantIdentityInChannel(WithTenantChannel(ctx, tn.Channel), tn.Channel, email, blindless); !isTenancyUnavailable(bterr) {
		t.Fatalf("leg 2 must fail closed without the capability, got %v", bterr)
	}
}

// relationExists reports whether a table is present in the given schema.
// Asked as a question rather than counted, because on this path the honest
// claim is stronger than "the table is empty" — the ceremony never brings
// it into being.
func relationExists(t *testing.T, db *bun.DB, table string) bool {
	t.Helper()
	var n int
	err := db.NewRaw(
		`SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = ?`,
		table).Scan(context.Background(), &n)
	if err != nil {
		t.Fatalf("probe for %s: %v", table, err)
	}
	return n > 0
}

// The three typed outcomes these tests assert on, spelled out here rather
// than assumed to exist: each is the wire-visible distinction between "you
// configured this wrongly" and "no such identity", and collapsing them is
// what turns a deployment fault into an indistinguishable wrong-password.
func isNoTenancy(err error) bool    { return errors.Is(err, ErrNoTenancy) }
func isStoreUnavailable(err error) bool {
	return errors.Is(err, ErrRecordStoreUnavailable) || errors.Is(err, ErrTenancyUnavailable)
}
func isTenancyUnavailable(err error) bool { return errors.Is(err, ErrTenancyUnavailable) }

// revokeTenantRole removes the grant through the tenant's own membership
// table — a hand-edited row would leave the revocation untested, since the
// point is that the READ notices a missing grant rather than a flag.
func revokeTenantRole(t *testing.T, h *bun.DB, userID uuid.UUID, role Role) error {
	t.Helper()
	ctx := context.Background()
	_, err := h.ExecContext(ctx,
		`DELETE FROM memberships WHERE user_id = ? AND role = ?`, userID, string(role))
	return err
}

// require2 is a local assertion helper: these tests are in a package whose
// existing live file predates testify, and keeping the shape uniform makes
// a failure read the same as its neighbours.
func require2(t *testing.T, cond bool, format string, args ...any) {
	t.Helper()
	if !cond {
		t.Fatalf(format, args...)
	}
}

// TestDerivationIsChannelBoundLive pins the property DeriveTenantUserID's
// own doc claims — "across tenants the schema differs, so the same human
// gets distinct ids — the isolation property" — and which the confinement
// test above CANNOT see.
//
// That test was written first and was not enough: it enrolls one identity
// in tenant two and looks for it in tenant one, but each tenant has its
// OWN `ident` table, so the schema boundary alone makes the lookup miss.
// Making the derivation channel-blind (keying it on the anchor id alone)
// therefore leaves that test GREEN — verified by mutation, which is why
// this one exists. The schema boundary is one layer; the derivation is the
// other, and only this test observes the second.
//
// The claim is also load-bearing beyond tidiness: TKT-141 F4 records the
// anchor-to-tenant mapping as recomputable-but-unstored, and that
// residual is only sound while the derivation is bound to the channel. A
// channel-blind derivation would make one human's tenant-local user id
// identical everywhere, which is exactly the cross-tenant correlator the
// per-tenant ceremony exists to prevent.
func TestDerivationIsChannelBoundLive(t *testing.T) {
	s := openScratchTenantDB(t)
	one := newScratchTenant(t, s, "chanboundone")
	two := newScratchTenant(t, s, "chanboundtwo")
	repo := emailIndexRepo(t, s, &fakeBlindIndexer{})

	ctx := context.Background()
	const email = "samehuman@example.com"

	// ONE anchor — the same human, as the shared model would have it.
	tag, err := repo.BlindIndex.BlindIndexEmailLookup(ctx, NormalizeEmail(email))
	require2(t, err == nil, "blind index: %v", err)
	anchor := models.User{ID: uuid.New(), EmailLookup: &tag}
	if _, err := s.Platform.NewInsert().Model(&anchor).Exec(ctx); err != nil {
		t.Fatalf("seed anchor: %v", err)
	}

	// The same human enrolls in BOTH tenants, with DIFFERENT credentials —
	// the second-tenant join the ADR exists to make representable.
	verifierOne := []byte("tenant-one-verifier")
	verifierTwo := []byte("tenant-two-verifier")
	ids := make([]uuid.UUID, 0, 2)
	for _, tc := range []struct {
		tn   scratchTenant
		role Role
		ver  []byte
	}{{one, RoleConsumer, verifierOne}, {two, RoleConsumer, verifierTwo}} {
		ceremony, err := prepTenantCeremony(tc.tn.Channel, anchor.ID, email, tc.ver, "Same Human")
		if err != nil {
			t.Fatalf("prep ceremony for %s: %v", tc.tn.Channel.Slug, err)
		}
		ceremony.Role = tc.role
		ident, _, err := repo.TenantIdent.EnsureIdentity(ctx, ceremony)
		if err != nil {
			t.Fatalf("ceremony in %s: %v", tc.tn.Channel.Slug, err)
		}
		ids = append(ids, ident.UserID)
	}

	require2(t, ids[0] != ids[1], "the same human must derive a DIFFERENT tenant-local id per tenant; got %s in both, and a channel-blind derivation is exactly the cross-tenant correlator ADR-025 forbids", ids[0])

	// And each door serves only its own credential, so the distinct ids are
	// what make that true rather than incidental.
	for _, tc := range []struct {
		tn  scratchTenant
		ver []byte
	}{{one, verifierOne}, {two, verifierTwo}} {
		res, err := ResolveRecordEmailInChannel(ctx, tc.tn.Channel, email, repo.BlindIndex, repo)
		require2(t, err == nil, "read in %s: %v", tc.tn.Channel.Slug, err)
		require2(t, res.Found, "must serve at its own door in %s", tc.tn.Channel.Slug)
		require2(t, string(res.Record) == string(tc.ver),
			"%s must serve its own credential, got %q", tc.tn.Channel.Slug, res.Record)
	}
}
