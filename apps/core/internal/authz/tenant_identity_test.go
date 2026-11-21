package authz

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/models"
)

// TKT-141 Slice 2 (ADR-025 §§4–6): the tenant-channel + tenant-identity
// seams, the audience-branched invite accept, and the NEGATIVES that
// carry the ticket's core property — observational unlinkability
// (ADR-025:35: "exercising TenantA surfaces reveals nothing about
// TenantB membership and vice versa").
//
// The negatives are the point of this file. A per-tenant-identity
// implementation that leaks through an error message, a fallback read,
// or a count-dependent denial satisfies every happy path and still
// fails the property.

// ---------------------------------------------------------------------
// Channel plumbing
// ---------------------------------------------------------------------

func testChannel(slug string) TenantChannel {
	return TenantChannel{Slug: slug, TenantID: uuid.New(), Schema: ChannelSchemaName(slug)}
}

func TestChannelContextRoundTrip(t *testing.T) {
	ctx := context.Background()
	if _, ok := TenantChannelFrom(ctx); ok {
		t.Fatalf("a bare context must carry no channel")
	}
	ch := testChannel("acme")
	got, ok := TenantChannelFrom(WithTenantChannel(ctx, ch))
	if !ok || got != ch {
		t.Fatalf("channel round trip: got %+v ok=%v, want %+v", got, ok, ch)
	}
	// A zero channel is a no-op, not a "resolved empty channel": the
	// channel-less regime is the shared/operator one, and a half-built
	// channel must not masquerade as either.
	if _, ok := TenantChannelFrom(WithTenantChannel(ctx, TenantChannel{})); ok {
		t.Errorf("zero channel must not be carried")
	}
	partial := ch
	partial.TenantID = uuid.Nil
	if _, ok := TenantChannelFrom(WithTenantChannel(ctx, partial)); ok {
		t.Errorf("incomplete channel must not be carried")
	}
	// ScopeKey is the SCHEMA (the boundary), not the slug: two channels
	// addressing one schema share a key, and the ind_ scope needs no
	// special case.
	if ch.ScopeKey() != ch.Schema {
		t.Errorf("ScopeKey = %q, want the schema %q", ch.ScopeKey(), ch.Schema)
	}
}

// TestChannelSchemaNameMatchesModels pins the authz-side schema namer
// to the models-side one so the two cannot drift (the resolver stays
// dependency-free for the hermetic unit; THIS test is the guard).
func TestChannelSchemaNameMatchesModels(t *testing.T) {
	for _, slug := range []string{"acme", "acme-co", "t3", "a"} {
		want, err := models.SchemaName(slug)
		if err != nil {
			t.Fatalf("models.SchemaName(%q): %v", slug, err)
		}
		if got := ChannelSchemaName(slug); got != want {
			t.Errorf("ChannelSchemaName(%q) = %q, want models' %q", slug, got, want)
		}
	}
	// The Independent scope schema passes through unchanged.
	if got := ChannelSchemaName("ind_p_abc"); got != "ind_p_abc" {
		t.Errorf("ind_ scope schema mangled: %q", got)
	}
}

func TestResolveTenantChannel(t *testing.T) {
	ctx := context.Background()
	dir := NewInMemoryTenantDirectory()
	tid := uuid.New()
	dir.SeedTenant("acme", tid, true)
	dir.SeedTenant("suspended-co", uuid.New(), false)

	ch, err := ResolveTenantChannel(ctx, dir, " acme ")
	if err != nil {
		t.Fatalf("ResolveTenantChannel: %v", err)
	}
	if ch.TenantID != tid || ch.Slug != "acme" || ch.Schema != "tenant_acme" {
		t.Errorf("channel = %+v, want tid=%s slug=acme schema=tenant_acme", ch, tid)
	}
	// Unknown and inactive collapse onto ONE denial (no tenant oracle),
	// and the denial is not an outage.
	_, errUnknown := ResolveTenantChannel(ctx, dir, "no-such-app")
	_, errInactive := ResolveTenantChannel(ctx, dir, "suspended-co")
	if !errors.Is(errUnknown, ErrEnrollmentDenied) || !errors.Is(errInactive, ErrEnrollmentDenied) {
		t.Fatalf("unknown=%v inactive=%v, both must deny", errUnknown, errInactive)
	}
	if errUnknown.Error() != errInactive.Error() {
		t.Errorf("denial strings differ: %q vs %q (tenant oracle)", errUnknown, errInactive)
	}
	// Malformed slugs are public-shape rejections, and they never read
	// as a denial or an outage.
	// Note: validateEnrollmentSlug deliberately does not enforce the
	// frozen journey regex (leading/trailing hyphens are the DB CHECK's
	// job per its own comment) — it only rejects shapes that can never
	// be a tenant, which is what this gate must catch.
	for _, bad := range []string{"", "UPPER", "with space", "under_score", "sl/ash", "plus+sign"} {
		if _, err := ResolveTenantChannel(ctx, dir, bad); !errors.Is(err, ErrEnrollmentInvalid) {
			t.Errorf("slug %q: want ErrEnrollmentInvalid, got %v", bad, err)
		}
	}
	// A nil directory is a misconfiguration, not "unknown tenant".
	var nilDir *InMemoryTenantDirectory
	if _, err := ResolveTenantChannel(ctx, nilDir, "acme"); !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Errorf("nil directory: want Unavailable, got %v", err)
	}
	// An outage is an outage.
	dir.FailAll(errors.New("tenants table down"))
	if _, err := ResolveTenantChannel(ctx, dir, "acme"); !errors.Is(err, ErrEnrollmentUnavailable) || errors.Is(err, ErrEnrollmentDenied) {
		t.Errorf("outage must fail closed as Unavailable, got %v", err)
	}
}

// TestResolveTenantChannelDeniesSchemaMismatch is the TKT-141 F3 pin: the
// isolation boundary is the SCHEMA, so a directory row whose stored
// `schema_name` disagrees with the naming rule must not produce a
// channel. Before F3 the resolver built the schema from the
// client-presented slug and never read the indexed column, so a
// hand-edited row, a legacy row, a provisioning bug or a slug
// reassigned after a tenant deletion would write identities, grants and
// verifiers into the WRONG schema with no failing assertion anywhere.
//
// The denial is ErrEnrollmentUnavailable, NOT ErrEnrollmentDenied: a
// divergent row is an operator/configuration fault to repair, and
// telling a legitimate tenant admin she may not enroll would point the
// investigation at the wrong place (and would vary with directory
// state, which is the shape of oracle the no-oracle rule forbids).
//
// Hermetic by construction: the divergence is a property of ONE row, so
// no second tenant is needed to make the wrongness observable.
func TestResolveTenantChannelDeniesSchemaMismatch(t *testing.T) {
	ctx := context.Background()
	dir := NewInMemoryTenantDirectory()

	// Control: a healthy row resolves, and its channel carries the row's
	// schema (not a recomputed copy that merely happens to match).
	healthy := uuid.New()
	dir.SeedTenantRow("acme", healthy, true, ChannelSchemaName("acme"))
	ch, err := ResolveTenantChannel(ctx, dir, "acme")
	if err != nil {
		t.Fatalf("a row that agrees with the naming rule must resolve: %v", err)
	}
	if ch.TenantID != healthy || ch.Schema != "tenant_acme" {
		t.Fatalf("channel = %+v, want tid=%s schema=tenant_acme", ch, healthy)
	}

	// The four divergence shapes F3 names, each on its own row: another
	// tenant's schema, a stale/legacy name, an EMPTY column, and a
	// hand-edited name that merely looks plausible.
	for name, divergent := range map[string]string{
		"another tenant's schema": "tenant_other",
		"legacy name":             "acme",
		"empty schema_name":       "",
		"plausible but wrong":     "tenant_acme_prod",
	} {
		slug := "divergent-" + name[:1]
		dir.SeedTenantRow(slug, uuid.New(), true, divergent)
		_, err := ResolveTenantChannel(ctx, dir, slug)
		switch {
		case err == nil:
			t.Errorf("%s (row %q): a divergent schema_name must NOT resolve a channel", name, divergent)
		case !errors.Is(err, ErrEnrollmentUnavailable):
			t.Errorf("%s (row %q): want ErrEnrollmentUnavailable (config fault), got %v", name, divergent, err)
		case errors.Is(err, ErrEnrollmentDenied):
			t.Errorf("%s (row %q): must not read as an auth denial", name, divergent)
		}
	}

	// Denial must be uniform across the divergence set: a probe that could
	// tell "wrong schema" from "unknown tenant" would leak directory
	// state. (Unknown/inactive keep their own generic denial — that is
	// the pre-existing, separately pinned rule.)
	_, errUnknown := ResolveTenantChannel(ctx, dir, "no-such-app")
	if !errors.Is(errUnknown, ErrEnrollmentDenied) {
		t.Errorf("unknown slug: want the generic denial, got %v", errUnknown)
	}
}

// TestResolveTenantChannelRejectsIndependentScopeSlug pins WHY the F3
// assertion is scoped to the tenant-channel case: the synthetic
// Independent scope builds a different schema (`ind_{provider_id}`)
// from a provider id and has no directory row at all. It must therefore
// never reach the schema cross-check — and it cannot, because the slug
// validator rejects "_" (pinned in TestResolveTenantChannel's shape
// list). Enroll builds the Independent channel from the scope descriptor
// itself, so independent providers are untouched by F3.
func TestResolveTenantChannelRejectsIndependentScopeSlug(t *testing.T) {
	ctx := context.Background()
	dir := NewInMemoryTenantDirectory()
	// Seed the synthetic scope name as if it were a tenant row: even then
	// it must be refused at the SHAPE gate, before any schema comparison.
	dir.SeedTenantRow("ind_p_abc", uuid.New(), true, "ind_p_abc")
	if _, err := ResolveTenantChannel(ctx, dir, "ind_p_abc"); !errors.Is(err, ErrEnrollmentInvalid) {
		t.Errorf("an ind_ scope name must never resolve as a tenant slug, got %v", err)
	}
	// And the naming rule still maps the scope name to itself, so the
	// Independent path keeps building the schema it always did.
	if got := ChannelSchemaName("ind_p_abc"); got != "ind_p_abc" {
		t.Errorf("ind_ scope schema mangled: %q", got)
	}
}

// ---------------------------------------------------------------------
// Identity-id derivation + fresh login identifiers
// ---------------------------------------------------------------------

func TestDeriveTenantUserIDProperties(t *testing.T) {
	anchor := uuid.New()
	chA := testChannel("tenant-a")
	chB := testChannel("tenant-b")

	got, err := DeriveTenantUserID(anchor, chA)
	if err != nil {
		t.Fatalf("DeriveTenantUserID: %v", err)
	}
	// Deterministic: a crashed ceremony re-derives the same identity
	// (no parallel identity, no orphan verifier row).
	again, _ := DeriveTenantUserID(anchor, chA)
	if got != again {
		t.Errorf("derivation not deterministic: %s vs %s", got, again)
	}
	// Distinct per tenant: the isolation property.
	other, _ := DeriveTenantUserID(anchor, chB)
	if got == other {
		t.Errorf("same identity id across tenants: %s", got)
	}
	// Distinct per human.
	otherHuman, _ := DeriveTenantUserID(uuid.New(), chA)
	if got == otherHuman {
		t.Errorf("two humans share one tenant identity id: %s", got)
	}
	// Fail closed: no anchor, no channel.
	if _, err := DeriveTenantUserID(uuid.Nil, chA); !errors.Is(err, ErrEnrollmentInvalid) {
		t.Errorf("nil anchor: want Invalid, got %v", err)
	}
	if _, err := DeriveTenantUserID(anchor, TenantChannel{}); !errors.Is(err, ErrNoTenantChannel) {
		t.Errorf("no channel: want ErrNoTenantChannel, got %v", err)
	}
}

func TestNewTenantLoginIDIsFreshAndOpaque(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 64; i++ {
		id, err := NewTenantLoginID()
		if err != nil {
			t.Fatalf("NewTenantLoginID: %v", err)
		}
		if id == "" || strings.Contains(id, "@") {
			t.Fatalf("login id %q must be opaque and email-free", id)
		}
		if len(id) > MaxSubLen {
			t.Fatalf("login id exceeds the sub bound: %d chars", len(id))
		}
		if seen[id] {
			t.Fatalf("login id repeated after %d draws (freshness is the isolation property)", i)
		}
		seen[id] = true
	}
}

// ---------------------------------------------------------------------
// UNLINKABILITY NEGATIVES (the ticket's core property)
// ---------------------------------------------------------------------

// TestUnlinkableTenantSurfacesRevealNothing is the headline negative:
// the same human holds an identity in TenantA and TenantB, and every
// TenantA surface is exercised while asserting it reveals nothing about
// TenantB — and symmetrically.
//
// What "reveals nothing" is pinned as: no other tenant's id, schema,
// login identifier, identity id or email appears in any TenantA result,
// and no denial differs because of TenantB.
func TestUnlinkableTenantSurfacesRevealNothing(t *testing.T) {
	ctx := context.Background()
	h := newEnrollHarness()
	_, chA := h.seedTenant("tenant-a")
	_, chB := h.seedTenant("tenant-b")
	const email = "alice@example.com"

	// Provider in TenantA, Consumer in TenantB — the flagship
	// marketplace motion, with the same human on both sides.
	providerOut, err := Enroll(ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceOrgProvider, AppSlug: "tenant-a",
		InviteToken: h.seedTenantInvite(chA, RoleProvider, email, time.Hour),
		Record:      testRecordBytes("alice-provider-a"),
	})
	if err != nil {
		t.Fatalf("TenantA enroll: %v", err)
	}
	consumerOut, err := Enroll(ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceConsumer, AppSlug: "tenant-b",
		Record: testRecordBytes("alice-consumer-b"),
	})
	if err != nil {
		t.Fatalf("TenantB enroll: %v", err)
	}
	if providerOut.LoginID == consumerOut.LoginID || providerOut.TenantUserID == consumerOut.TenantUserID {
		t.Fatal("the two tenancies share a credential or an identity")
	}

	// The secrets TenantB must never see, and TenantA's surfaces must
	// never contain.
	secrets := []string{
		consumerOut.LoginID,
		consumerOut.TenantUserID.String(),
		consumerOut.Channel.Schema,
		consumerOut.Channel.Slug,
		chB.TenantID.String(),
	}

	// --- TenantA surfaces, exercised one by one. ---
	// 1. Channel-scoped login resolution: TenantA resolves, and the
	//    result carries nothing about TenantB.
	tenantID, rolesA, err := DeriveTenancy(WithTenantChannel(ctx, chA), providerOut.LoginID, h.repo)
	if err != nil {
		t.Fatalf("TenantA login: %v", err)
	}
	if tenantID != chA.TenantID.String() || len(rolesA) != 1 || rolesA[0] != string(RoleProvider) {
		t.Fatalf("TenantA login = (%q,%v), want (%q,[c.provider])", tenantID, rolesA, chA.TenantID)
	}
	// 2. TenantB's login identifier is unknown AT TenantA's door, and
	//    the denial carries no tenant detail at all.
	_, _, errForeign := DeriveTenancy(WithTenantChannel(ctx, chA), consumerOut.LoginID, h.repo)
	if !errors.Is(errForeign, ErrNoTenancy) {
		t.Errorf("TenantB identifier at TenantA's door must deny, got %v", errForeign)
	}
	assertNoCrossTenantLeak(t, "TenantA door denial for a TenantB identifier", errText(errForeign), secrets)

	// 3. The channel-scoped store answers nothing about the other
	//    tenant: a TenantA identity read returns exactly TenantA's rows.
	ident, err := h.ident.LookupIdentity(ctx, chA, providerOut.LoginID)
	if err != nil {
		t.Fatalf("TenantA identity read: %v", err)
	}
	identityView := stringFunc(func() string {
		return ident.UserID.String() + "|" + ident.LoginID + "|" + ident.TenantID.String()
	})
	assertNoCrossTenantLeak(t, "TenantA identity", identityView, secrets)

	// 4. Symmetry: TenantB's door reveals nothing about TenantA.
	_, _, errForeignB := DeriveTenancy(WithTenantChannel(ctx, chB), providerOut.LoginID, h.repo)
	if !errors.Is(errForeignB, ErrNoTenancy) {
		t.Errorf("TenantA identifier at TenantB's door must deny, got %v", errForeignB)
	}
	assertNoCrossTenantLeak(t, "TenantB door denial for a TenantA identifier", errText(errForeignB),
		[]string{providerOut.LoginID, providerOut.TenantUserID.String(), chA.TenantID.String(), chA.Schema})

	// 5. The bare global door (the landing surface) serves NEITHER
	//    tenancy and names none — it is a routing step.
	_, _, errBare := DeriveTenancy(ctx, providerOut.LoginID, h.repo)
	if !errors.Is(errBare, ErrNoTenancy) {
		t.Errorf("bare login must deny, got %v", errBare)
	}
	assertNoCrossTenantLeak(t, "bare-login denial", errText(errBare), secrets)
	assertNoCrossTenantLeak(t, "bare-login denial", errText(errBare),
		[]string{providerOut.LoginID, chA.TenantID.String()})

	// 6. Enrolling a THIRD tenancy is not told about the first two: the
	//    outcome reports only the channel it materialized into, and the
	//    tenant stores hold one identity each.
	_, chC := h.seedTenant("tenant-c")
	thirdOut, err := Enroll(ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceConsumer, AppSlug: "tenant-c",
		Record: testRecordBytes("alice-consumer-c"),
	})
	if err != nil {
		t.Fatalf("TenantC enroll: %v", err)
	}
	if thirdOut.Channel != chC {
		t.Errorf("third enroll landed in %+v, want %+v", thirdOut.Channel, chC)
	}
	for _, ch := range []TenantChannel{chA, chB, chC} {
		if got := h.ident.IdentityCount(ch); got != 1 {
			t.Errorf("tenant %s holds %d identities, want 1", ch.Schema, got)
		}
	}
}

// TestChanneledRequestNeverReadsSharedIdentityTables is the STRUCTURAL
// half of the property: a channeled request resolves tenancy from the
// tenant store only, and never consults the shared store. The double
// below fails the test if any shared lookup is attempted.
func TestChanneledRequestNeverReadsSharedIdentityTables(t *testing.T) {
	ctx := context.Background()
	store := NewInMemoryTenantIdentityStore()
	ch := testChannel("acme")
	loginID := NewTenantLoginIDMust(t)
	store.SeedIdentity(ch, loginID, uuid.New(), []byte("r"), RoleConsumer)

	// A repository that satisfies TenantIdentityStore but FAILS every
	// shared-regime read. If the channeled path ever falls back to the
	// shared tables, the test fails here instead of silently linking
	// tenancies.
	repo := &noSharedReadRepo{
		InMemoryMembershipRepository: NewInMemoryMembershipRepository(),
		t:                            t,
	}
	repo.TenantIdent = store

	tenantID, roles, err := DeriveTenancy(WithTenantChannel(ctx, ch), loginID, repo)
	if err != nil {
		t.Fatalf("channeled derive: %v", err)
	}
	if tenantID != ch.TenantID.String() || len(roles) != 1 {
		t.Fatalf("channeled derive = (%q,%v)", tenantID, roles)
	}
}

// TestChanneledPathFailsClosedWithoutCapability pins the no-fallback
// rule from the other side: a repository that does not implement the
// tenant capability makes the channeled path fail LOUD
// (ErrTenancyUnavailable), never silently serve the shared regime.
func TestChanneledPathFailsClosedWithoutCapability(t *testing.T) {
	ctx := context.Background()
	// bareRepo satisfies MembershipRepository only (nil embedded
	// interface) — the missing-capability case.
	bare := &bareRepo{MembershipRepository: NewInMemoryMembershipRepository()}
	_, _, err := DeriveTenancy(WithTenantChannel(ctx, testChannel("acme")), NewTenantLoginIDMust(t), bare)
	if !errors.Is(err, ErrTenancyUnavailable) {
		t.Errorf("missing tenant capability must fail closed Unavailable, got %v", err)
	}
	// A nil delegate on a repository that DOES implement the seam fails
	// closed the same way.
	nilDelegate := NewInMemoryMembershipRepository()
	_, _, err = DeriveTenancy(WithTenantChannel(ctx, testChannel("acme")), NewTenantLoginIDMust(t), nilDelegate)
	if !errors.Is(err, ErrTenancyUnavailable) {
		t.Errorf("nil tenant delegate must fail closed Unavailable, got %v", err)
	}
}

// TestBareLoginCannotEnumerateTenancies pins the "no pre-auth tenancy
// listing" rule structurally: the derivation API returns exactly ONE
// tenant id, so a listing cannot be served from it at all, and the
// channel-less case serves none.
func TestBareLoginCannotEnumerateTenancies(t *testing.T) {
	ctx := context.Background()
	h := newEnrollHarness()
	h.seedTenant("tenant-a")
	h.seedTenant("tenant-b")
	const email = "alice@example.com"
	if _, err := Enroll(ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceConsumer, AppSlug: "tenant-a",
		Record: testRecordBytes("a"),
	}); err != nil {
		t.Fatalf("TenantA enroll: %v", err)
	}
	if _, err := Enroll(ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceConsumer, AppSlug: "tenant-b",
		Record: testRecordBytes("b"),
	}); err != nil {
		t.Fatalf("TenantB enroll: %v", err)
	}
	tenant, roles, err := DeriveTenancy(ctx, email, h.repo)
	if err == nil {
		t.Fatalf("bare login must not resolve a tenancy, got (%q,%v)", tenant, roles)
	}
	if tenant != "" {
		t.Errorf("bare login named a tenant %q (listing/pre-auth resolution)", tenant)
	}
	// The anchor knows the email (it is the routing key) but resolves no
	// tenancy from it: the shared store carries no C-side memberships.
	u, ok := h.dir.Find(email)
	if !ok {
		t.Fatalf("anchor row missing")
	}
	if ms, _ := h.repo.GetMemberships(ctx, u.ID); len(ms) != 0 {
		t.Errorf("shared memberships written for C-side identities: %+v", ms)
	}
}

// noSharedReadRepo fails the test if any shared-regime read is
// attempted. It is the witness for the "a channeled request never
// consults the shared tables" property.
type noSharedReadRepo struct {
	*InMemoryMembershipRepository
	t *testing.T
}

func (r *noSharedReadRepo) IsB1Admin(_ context.Context, _ uuid.UUID) (bool, error) {
	r.t.Helper()
	r.t.Error("channeled request consulted the shared store (IsB1Admin)")
	return false, nil
}

func (r *noSharedReadRepo) GetMemberships(_ context.Context, _ uuid.UUID) ([]TenantMembership, error) {
	r.t.Helper()
	r.t.Error("channeled request consulted the shared store (GetMemberships)")
	return nil, nil
}

func (r *noSharedReadRepo) LookupUserIDByEmail(_ context.Context, _ string) (uuid.UUID, error) {
	r.t.Helper()
	r.t.Error("channeled request consulted the shared store (LookupUserIDByEmail)")
	return uuid.Nil, ErrUserNotFound
}

// bareRepo implements MembershipRepository ONLY (nil embedded
// interface) — the missing-capability fail-closed case.
type bareRepo struct {
	MembershipRepository
}

// errText renders an error (or nil) for the leak assertions.
func errText(err error) stringer {
	if err == nil {
		return stringFunc(func() string { return "" })
	}
	return stringFunc(func() string { return err.Error() })
}

// stringer lets assertNoCrossTenantLeak take either an error or a
// composite value without reflection.
type stringer interface{ String() string }

type stringFunc func() string

func (f stringFunc) String() string { return f() }

// assertNoCrossTenantLeak fails when the value under test mentions any
// of the forbidden strings — the mechanical form of ADR-025:35's
// "reveals nothing".
func assertNoCrossTenantLeak(t *testing.T, what string, v stringer, forbidden []string) {
	t.Helper()
	if v == nil {
		return
	}
	got := v.String()
	for _, f := range forbidden {
		if f == "" {
			continue
		}
		if strings.Contains(got, f) {
			t.Errorf("%s leaked %q: %s", what, f, got)
		}
	}
}

// ---------------------------------------------------------------------
// Invite accept: the audience branch (ADR-025:51, :112)
// ---------------------------------------------------------------------

func TestAcceptInviteTenantBoundBranch(t *testing.T) {
	ctx := context.Background()
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	token := h.seedTenantInvite(ch, RoleOrgAdmin, "second-admin@example.com", time.Hour)

	res, err := AcceptInvite(ctx, h.deps, InviteAcceptRequest{
		Channel: &ch,
		Token:   token,
		Email:   "  Second-Admin@Example.com ",
		Record:  testRecordBytes("second-admin"),
	})
	if err != nil {
		t.Fatalf("AcceptInvite: %v", err)
	}
	if res.Audience != InviteAudienceTenantBound {
		t.Errorf("Audience=%q, want tenant_bound", res.Audience)
	}
	if res.Identity.Role(0) != RoleOrgAdmin {
		t.Errorf("role = %q, want the invite row's b2.org_admin", res.Identity.Role(0))
	}
	if res.Channel != ch || res.Identity.TenantID != ch.TenantID {
		t.Errorf("accept landed in %+v, want %+v", res.Channel, ch)
	}
	// The anchor is shared plumbing; the identity is tenant-local.
	if res.AnchorID == res.Identity.UserID {
		t.Errorf("accept used the anchor id as the identity")
	}
	h.requireTenantTriple(t, &EnrollmentOutcome{
		UserID: res.AnchorID, TenantUserID: res.Identity.UserID, LoginID: res.Identity.LoginID,
		Email: NormalizeEmail("second-admin@example.com"), Channel: ch, TenantID: ch.TenantID,
		Role: RoleOrgAdmin,
	}, ch)
	// The capability is spent.
	row, err := h.ident.LookupTenantInvitation(ctx, ch, token)
	if err != nil {
		t.Fatalf("invite row vanished: %v", err)
	}
	if !row.IsAccepted() {
		t.Errorf("tenant invite not consumed by the accept")
	}
	// A second accept of the same token denies generically.
	_, err = AcceptInvite(ctx, h.deps, InviteAcceptRequest{
		Channel: &ch, Token: token, Email: "second-admin@example.com",
		Record: testRecordBytes("second-admin"),
	})
	if !errors.Is(err, ErrEnrollmentDenied) {
		t.Errorf("replayed accept must deny, got %v", err)
	}
}

// TestAcceptInviteB1FirstAdminBranchConsumesAndDestroys is the B1
// branch (ADR-025:51): the platform-global pending row is consumed AND
// DESTROYED, and the first admin materializes as a TENANT-scoped
// identity (B2 enrolls per tenant — the 2026-09-25 supersession).
func TestAcceptInviteB1FirstAdminBranchConsumesAndDestroys(t *testing.T) {
	ctx := context.Background()
	h := newEnrollHarness()
	_, ch := h.seedTenant("newco")
	token := "pending-" + uuid.NewString()
	created, err := h.ident.CreatePendingAdminInvite(ctx, PendingAdminInvite{
		TenantSlug: "newco",
		Email:      "founder@example.com",
		Role:       RoleOrgAdmin,
		Token:      token,
		ExpiresAt:  h.now.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("CreatePendingAdminInvite: %v", err)
	}
	if created.ID == uuid.Nil {
		t.Errorf("pending invite must be populated on create")
	}
	if h.ident.PendingCount() != 1 {
		t.Fatalf("pending rows = %d, want 1", h.ident.PendingCount())
	}

	// No channel is presented: this is the B2 global start arriving
	// from an invite email, and the branch is decided by the token.
	res, err := AcceptInvite(ctx, h.deps, InviteAcceptRequest{
		Token:  token,
		Email:  "founder@example.com",
		Record: testRecordBytes("founder"),
	})
	if err != nil {
		t.Fatalf("AcceptInvite: %v", err)
	}
	if res.Audience != InviteAudienceB1FirstAdmin {
		t.Errorf("Audience=%q, want b1_first_admin", res.Audience)
	}
	if res.Channel != ch {
		t.Errorf("accept resolved %+v, want the addressed tenant %+v", res.Channel, ch)
	}
	if res.Identity.Role(0) != RoleOrgAdmin {
		t.Errorf("role = %q, want the pending row's b2.org_admin", res.Identity.Role(0))
	}
	// CONSUMED AND DESTROYED: the platform-global row leaves no trace.
	if got := h.ident.PendingCount(); got != 0 {
		t.Errorf("pending rows after accept = %d, want 0 (consumed AND destroyed)", got)
	}
	// …and the first admin is a TENANT identity, servable in that
	// tenant and invisible anywhere else.
	h.requireTenantTriple(t, &EnrollmentOutcome{
		UserID: res.AnchorID, TenantUserID: res.Identity.UserID, LoginID: res.Identity.LoginID,
		Email: "founder@example.com", Channel: ch, TenantID: ch.TenantID, Role: RoleOrgAdmin,
	}, ch)
	// Replay denies: the capability is gone.
	_, err = AcceptInvite(ctx, h.deps, InviteAcceptRequest{
		Token: token, Email: "founder@example.com", Record: testRecordBytes("founder"),
	})
	if !errors.Is(err, ErrEnrollmentDenied) {
		t.Errorf("replayed pending accept must deny, got %v", err)
	}
}

// TKT-316o (P0): a repeat invite to the SAME admin email in the SAME
// tenant carries a genuinely NEW OPAQUE record and a NEW token. It must
// resume the one established identity/passport — never surface
// ErrEmailAlreadyTaken (which core maps to AlreadyExists → the ops
// generic 404), never mint a second identity. The established verifier
// stays authoritative; the new invite's envelope is NOT adopted. Each
// new token is still consumed-and-destroyed at the store seam.
func TestAcceptInviteB1RepeatInviteResumesEstablishedIdentity(t *testing.T) {
	ctx := context.Background()
	h := newEnrollHarness()
	_, ch := h.seedTenant("newco")
	const email = "founder@example.com"

	seedPending := func(token, addr string) {
		t.Helper()
		if _, err := h.ident.CreatePendingAdminInvite(ctx, PendingAdminInvite{
			TenantSlug: ch.Slug,
			Email:      addr,
			Role:       RoleOrgAdmin,
			Token:      token,
			ExpiresAt:  h.now.Add(time.Hour),
		}); err != nil {
			t.Fatalf("CreatePendingAdminInvite(%s): %v", token, err)
		}
	}
	firstToken := "pending-" + uuid.NewString()
	secondToken := "pending-" + uuid.NewString()
	seedPending(firstToken, email)
	seedPending(secondToken, email)
	firstRecord := testRecordBytes("founder-v1")
	secondRecord := testRecordBytes("founder-v2")

	first, err := AcceptInvite(ctx, h.deps, InviteAcceptRequest{
		Token: firstToken, Email: email, Record: firstRecord,
	})
	if err != nil {
		t.Fatalf("first AcceptInvite: %v", err)
	}
	second, err := AcceptInvite(ctx, h.deps, InviteAcceptRequest{
		Token: secondToken, Email: email, Record: secondRecord,
	})
	if err != nil {
		t.Fatalf("repeat AcceptInvite with a new token + new OPAQUE record: %v", err)
	}

	// Resume, never fork: same tenant identity (user id + login id) and
	// the org-admin grant is still active.
	if second.Identity.UserID != first.Identity.UserID {
		t.Errorf("repeat accept forked the user id: %s vs %s", second.Identity.UserID, first.Identity.UserID)
	}
	if second.Identity.LoginID != first.Identity.LoginID {
		t.Errorf("repeat accept forked the login id: %q vs %q", second.Identity.LoginID, first.Identity.LoginID)
	}
	if second.Identity.TenantID != ch.TenantID {
		t.Errorf("resumed identity tenant = %s, want %s", second.Identity.TenantID, ch.TenantID)
	}
	if !hasActiveRole(second.Identity.Roles, RoleOrgAdmin) {
		t.Errorf("resumed roles = %v, want the active %s grant", second.Identity.Roles, RoleOrgAdmin)
	}
	if got := h.ident.IdentityCount(ch); got != 1 {
		t.Errorf("identities in tenant = %d, want 1 (no second identity)", got)
	}
	// The OLD verifier survives; the new invite's envelope is not adopted.
	stored, err := h.ident.GetTenantVerifier(ctx, ch, first.Identity.LoginID)
	if err != nil {
		t.Fatalf("read stored verifier: %v", err)
	}
	if string(stored) != string(firstRecord) {
		t.Error("repeat accept overwrote the established OPAQUE verifier")
	}

	// Both capabilities are consumed-and-destroyed; replay denies.
	if got := h.ident.PendingCount(); got != 0 {
		t.Errorf("pending rows after both accepts = %d, want 0", got)
	}
	if _, err := AcceptInvite(ctx, h.deps, InviteAcceptRequest{
		Token: firstToken, Email: email, Record: firstRecord,
	}); !errors.Is(err, ErrEnrollmentDenied) {
		t.Errorf("replayed first token: want generic denial, got %v", err)
	}

	// A genuinely different email still materializes a new identity.
	otherEmail := "second-admin@example.com"
	otherToken := "pending-" + uuid.NewString()
	seedPending(otherToken, otherEmail)
	other, err := AcceptInvite(ctx, h.deps, InviteAcceptRequest{
		Token: otherToken, Email: otherEmail, Record: testRecordBytes("second-admin"),
	})
	if err != nil {
		t.Fatalf("different-email AcceptInvite: %v", err)
	}
	if other.Identity.UserID == first.Identity.UserID {
		t.Error("a different admin email converged onto the first admin's identity")
	}
	if got := h.ident.IdentityCount(ch); got != 2 {
		t.Errorf("identities in tenant = %d, want 2 (one per distinct email)", got)
	}
}

// TestAcceptInviteBranchIsOracleFree pins the branch's disclosure
// discipline: an unknown token, a token for another tenant, an expired
// row, a wrong-email presentation and a B1-issued row addressed to a
// tenant that was never provisioned all collapse onto ONE denial — a
// probe cannot learn which population holds a token, whether it
// existed, or whether it expired.
func TestAcceptInviteBranchIsOracleFree(t *testing.T) {
	ctx := context.Background()
	h := newEnrollHarness()
	_, chA := h.seedTenant("acme")
	_, chB := h.seedTenant("other-co")

	live := h.seedTenantInvite(chA, RoleProvider, "live@example.com", time.Hour)
	expired := h.seedTenantInvite(chA, RoleProvider, "expired@example.com", -time.Hour)
	b1Role := h.seedTenantInvite(chA, RoleB1PlatformAdmin, "b1@example.com", time.Hour)
	expiredPending := "pending-expired-" + uuid.NewString()
	if _, err := h.ident.CreatePendingAdminInvite(ctx, PendingAdminInvite{
		TenantSlug: "acme", Email: "oldfounder@example.com", Role: RoleOrgAdmin,
		Token: expiredPending, ExpiresAt: h.now.Add(-time.Hour),
	}); err != nil {
		t.Fatalf("seed expired pending: %v", err)
	}
	unprovisionedPending := "pending-unprovisioned-" + uuid.NewString()
	if _, err := h.ident.CreatePendingAdminInvite(ctx, PendingAdminInvite{
		TenantSlug: "never-provisioned", Email: "ghost@example.com", Role: RoleOrgAdmin,
		Token: unprovisionedPending, ExpiresAt: h.now.Add(time.Hour),
	}); err != nil {
		t.Fatalf("seed unprovisioned pending: %v", err)
	}

	record := testRecordBytes("x")
	cases := map[string]InviteAcceptRequest{
		"unknown token":                    {Token: "no-such-token", Email: "a@example.com", Record: record},
		"empty token":                      {Token: "   ", Email: "a@example.com", Record: record},
		"expired tenant invite":            {Channel: &chA, Token: expired, Email: "expired@example.com", Record: record},
		"b1 role via tenant invite":        {Channel: &chA, Token: b1Role, Email: "b1@example.com", Record: record},
		"live token wrong tenant":          {Channel: &chB, Token: live, Email: "live@example.com", Record: record},
		"live token wrong email":           {Channel: &chA, Token: live, Email: "intruder@example.com", Record: record},
		"expired pending invite":           {Token: expiredPending, Email: "oldfounder@example.com", Record: record},
		"pending for unprovisioned tenant": {Token: unprovisionedPending, Email: "ghost@example.com", Record: record},
	}
	denials := map[string]string{}
	for name, req := range cases {
		_, err := AcceptInvite(ctx, h.deps, req)
		if !errors.Is(err, ErrEnrollmentDenied) {
			t.Errorf("%s: want denied, got %v", name, err)
			continue
		}
		denials[name] = err.Error()
	}
	// Every denial is the same string: no branch, no expiry, no
	// existence, no email binding is observable.
	for name, msg := range denials {
		if msg != denials["unknown token"] {
			t.Errorf("%s denial differs from the unknown-token denial: %q vs %q (oracle)", name, msg, denials["unknown token"])
		}
	}
	// Nothing was materialized anywhere.
	if h.ident.IdentityCount(chA) != 0 || h.ident.IdentityCount(chB) != 0 {
		t.Errorf("denied accepts materialized identities: A=%d B=%d", h.ident.IdentityCount(chA), h.ident.IdentityCount(chB))
	}
	// The un-consumed pending rows are still there (only a SUCCESS
	// destroys), and they carry no identity.
	if h.ident.PendingCount() != 2 {
		t.Errorf("pending rows = %d, want 2 (denials must not destroy)", h.ident.PendingCount())
	}
}

func TestAcceptInviteShapeAndStoreGates(t *testing.T) {
	ctx := context.Background()
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	record := testRecordBytes("x")

	if _, err := AcceptInvite(ctx, h.deps, InviteAcceptRequest{Token: "t", Email: "not-an-email", Record: record}); !errors.Is(err, ErrEnrollmentInvalid) {
		t.Errorf("malformed email: want Invalid, got %v", err)
	}
	if _, err := AcceptInvite(ctx, h.deps, InviteAcceptRequest{Token: "t", Email: "a@example.com"}); !errors.Is(err, ErrEnrollmentInvalid) {
		t.Errorf("empty record: want Invalid, got %v", err)
	}
	// Missing stores fail closed (misconfiguration, never a denial).
	noIdent := h.deps
	noIdent.TenantIdent = nil
	if _, err := AcceptInvite(ctx, noIdent, InviteAcceptRequest{Channel: &ch, Token: "t", Email: "a@example.com", Record: record}); !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Errorf("missing tenant store: want Unavailable, got %v", err)
	}
	noPending := h.deps
	noPending.Pending = nil
	if _, err := AcceptInvite(ctx, noPending, InviteAcceptRequest{Channel: &ch, Token: "t", Email: "a@example.com", Record: record}); !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Errorf("missing pending store: want Unavailable, got %v", err)
	}
}

// ---------------------------------------------------------------------
// Tenant store semantics (hermetic; the Bun adapter has the SQL-shape
// gate in tenant_identity_bun_test.go)
// ---------------------------------------------------------------------

func TestTenantIdentityStoreConvergenceAndClobber(t *testing.T) {
	ctx := context.Background()
	store := NewInMemoryTenantIdentityStore()
	ch := testChannel("acme")
	anchor := uuid.New()
	record := testRecordBytes("v1")

	first, err := prepTenantCeremony(ch, anchor, "a@example.com", record, "Alice")
	if err != nil {
		t.Fatalf("prep: %v", err)
	}
	// prepTenantCeremony leaves Role EMPTY on purpose: the accept
	// branches take the role from the row they validated. The
	// self-serve paths set the audience's server constant instead.
	// Here the audience is the consumer path.
	first.Role = RoleConsumer
	ident, created, err := store.EnsureIdentity(ctx, first)
	if err != nil || !created {
		t.Fatalf("first ceremony: created=%v err=%v", created, err)
	}
	if ident.UserID != first.UserID || ident.LoginID != first.LoginID {
		t.Errorf("identity = %+v, want the derived id and the fresh login id", ident)
	}

	// Replay with the SAME login id + same bytes converges (no second
	// identity, no second credential).
	again, created, err := store.EnsureIdentity(ctx, first)
	if err != nil || created {
		t.Fatalf("replay: created=%v err=%v", created, err)
	}
	if again.LoginID != ident.LoginID {
		t.Errorf("replay forked the login id: %q vs %q", again.LoginID, ident.LoginID)
	}

	// A re-run ceremony (FRESH login id, same derived identity id) with
	// the same bytes resumes onto the established identity and KEEPS its
	// login id — one identity, one credential per tenant.
	rerun, err := prepTenantCeremony(ch, anchor, "a@example.com", record, "Alice")
	if err != nil {
		t.Fatalf("prep rerun: %v", err)
	}
	rerun.Role = RoleConsumer
	if rerun.LoginID == first.LoginID {
		t.Fatalf("re-run must mint a fresh login id (the test premise)")
	}
	resumed, created, err := store.EnsureIdentity(ctx, rerun)
	if err != nil || created {
		t.Fatalf("re-run ceremony: created=%v err=%v", created, err)
	}
	if resumed.LoginID != ident.LoginID {
		t.Errorf("re-run replaced the login id: %q vs %q", resumed.LoginID, ident.LoginID)
	}
	if got := store.IdentityCount(ch); got != 1 {
		t.Fatalf("identities in tenant = %d, want 1", got)
	}

	// Different bytes for an established identity is the CLOBBER class:
	// refused with the distinct cross-identity shape (TKT-331i user
	// ruling), and the established credential survives.
	forged, _ := prepTenantCeremony(ch, anchor, "a@example.com", testRecordBytes("forged"), "Alice")
	forged.Role = RoleConsumer
	if _, _, err := store.EnsureIdentity(ctx, forged); !errors.Is(err, ErrEmailAlreadyTaken) {
		t.Errorf("credential change must refuse as email already taken, got %v", err)
	} else if errors.Is(err, ErrEnrollmentDenied) {
		t.Errorf("cross-identity refusal must not collapse onto the generic denial, got %v", err)
	}
	survivor, err := store.LookupIdentity(ctx, ch, ident.LoginID)
	if err != nil {
		t.Fatalf("established identity vanished: %v", err)
	}
	if survivor.LoginID != ident.LoginID {
		t.Errorf("clobber attempt disturbed the login id")
	}
}

func TestTenantIdentityStoreShapeGates(t *testing.T) {
	ctx := context.Background()
	store := NewInMemoryTenantIdentityStore()
	ch := testChannel("acme")
	base := TenantEnrollment{
		Channel: ch, UserID: uuid.New(), LoginID: "sub-1",
		Role: RoleConsumer, Record: testRecordBytes("r"), BoundEmail: "a@example.com",
	}

	// No channel.
	noCh := base
	noCh.Channel = TenantChannel{}
	if _, _, err := store.EnsureIdentity(ctx, noCh); !errors.Is(err, ErrNoTenantChannel) {
		t.Errorf("no channel: want ErrNoTenantChannel, got %v", err)
	}
	// Missing identity id / login id / record.
	for name, mutate := range map[string]func(TenantEnrollment) TenantEnrollment{
		"no user id":  func(e TenantEnrollment) TenantEnrollment { e.UserID = uuid.Nil; return e },
		"no login id": func(e TenantEnrollment) TenantEnrollment { e.LoginID = ""; return e },
		"no record":   func(e TenantEnrollment) TenantEnrollment { e.Record = nil; return e },
		"overlong":    func(e TenantEnrollment) TenantEnrollment { e.Record = make([]byte, MaxOpaqueRecordBytes+1); return e },
	} {
		if _, _, err := store.EnsureIdentity(ctx, mutate(base)); !errors.Is(err, ErrEnrollmentInvalid) {
			t.Errorf("%s: want Invalid, got %v", name, err)
		}
	}
	// A B1 or unknown role never comes through a tenant ceremony.
	for name, role := range map[string]Role{"b1": RoleB1PlatformAdmin, "unknown": Role("no.such.role")} {
		bad := base
		bad.LoginID = "sub-" + name
		bad.Role = role
		if _, _, err := store.EnsureIdentity(ctx, bad); !errors.Is(err, ErrEnrollmentDenied) {
			t.Errorf("%s role: want denied, got %v", name, err)
		}
	}
	// A nil store fails closed as unavailable, not as a denial.
	var nilStore *InMemoryTenantIdentityStore
	if _, err := nilStore.LookupIdentity(ctx, ch, "sub-1"); !errors.Is(err, ErrTenancyUnavailable) {
		t.Errorf("nil store: want Unavailable, got %v", err)
	}
	// An identity with no active grant has no tenancy to mint.
	grantless := testChannel("grantless")
	store.SeedIdentity(grantless, "sub-x", uuid.New(), []byte("r"))
	if _, err := store.LookupIdentity(ctx, grantless, "sub-x"); !errors.Is(err, ErrTenantIdentityNotFound) {
		t.Errorf("grantless identity must not resolve, got %v", err)
	}
	// An unknown identifier is the tenant-local miss, never an outage.
	if _, err := store.LookupIdentity(ctx, ch, "never-issued"); !errors.Is(err, ErrTenantIdentityNotFound) {
		t.Errorf("unknown identifier: want not-found, got %v", err)
	}
	if _, err := store.LookupIdentity(ctx, ch, ""); !errors.Is(err, ErrTenantIdentityNotFound) {
		t.Errorf("empty identifier: want not-found, got %v", err)
	}
}

func TestPendingAdminInviteStoreLifecycle(t *testing.T) {
	ctx := context.Background()
	store := NewInMemoryTenantIdentityStore()
	now := time.Date(2026, time.September, 27, 12, 0, 0, 0, time.UTC)
	ch := testChannel("acme")
	anchor := uuid.New()

	created, err := store.CreatePendingAdminInvite(ctx, PendingAdminInvite{
		TenantSlug: "acme", Email: " Founder@Example.com ", Role: RoleOrgAdmin,
		Token: "tok", ExpiresAt: now.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Email != "founder@example.com" {
		t.Errorf("pending email %q, want the normalized fold", created.Email)
	}
	// Duplicate token: the capability must stay single-valued.
	if _, err := store.CreatePendingAdminInvite(ctx, PendingAdminInvite{
		TenantSlug: "acme", Email: "founder@example.com", Role: RoleOrgAdmin,
		Token: "tok", ExpiresAt: now.Add(time.Hour),
	}); !errors.Is(err, ErrInvitationAlreadyAccepted) {
		t.Errorf("duplicate token: want denied, got %v", err)
	}
	// Shape gates.
	for name, inv := range map[string]PendingAdminInvite{
		"no email": {TenantSlug: "acme", Role: RoleOrgAdmin, Token: "t2"},
		"no token": {TenantSlug: "acme", Email: "a@example.com", Role: RoleOrgAdmin},
		"no slug":  {Email: "a@example.com", Role: RoleOrgAdmin, Token: "t3"},
		"b1 role":  {TenantSlug: "acme", Email: "a@example.com", Role: RoleB1PlatformAdmin, Token: "t4"},
		"bad role": {TenantSlug: "acme", Email: "a@example.com", Role: Role("no.such.role"), Token: "t5"},
	} {
		if _, err := store.CreatePendingAdminInvite(ctx, inv); err == nil {
			t.Errorf("%s: want a typed error, got nil", name)
		}
	}

	// Wrong-channel accept denies (the addressed tenant is the row's).
	wrong := TenantChannel{Slug: "elsewhere", TenantID: uuid.New(), Schema: ChannelSchemaName("elsewhere")}
	ceremony, _ := prepTenantCeremony(wrong, anchor, "founder@example.com", testRecordBytes("r"), "Founder")
	if _, err := store.AcceptPendingAdminInvite(ctx, wrong, "tok", ceremony, now); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("accept in the wrong tenant: want not-found, got %v", err)
	}
	// Expired accept denies and does NOT destroy.
	expiredCeremony, _ := prepTenantCeremony(ch, anchor, "founder@example.com", testRecordBytes("r"), "Founder")
	if _, err := store.AcceptPendingAdminInvite(ctx, ch, "tok", expiredCeremony, now.Add(2*time.Hour)); !errors.Is(err, ErrInvitationExpired) {
		t.Errorf("expired accept: want ErrInvitationExpired, got %v", err)
	}
	if got := store.PendingCount(); got != 1 {
		t.Errorf("expired accept destroyed the row: pending=%d, want 1", got)
	}
	// The happy path destroys.
	ident, err := store.AcceptPendingAdminInvite(ctx, ch, "tok", expiredCeremony, now)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	if ident.Role(0) != RoleOrgAdmin {
		t.Errorf("role = %q, want the pending row's b2.org_admin", ident.Role(0))
	}
	if got := store.PendingCount(); got != 0 {
		t.Errorf("pending rows after accept = %d, want 0", got)
	}
	// Replay denies.
	if _, err := store.AcceptPendingAdminInvite(ctx, ch, "tok", expiredCeremony, now); err == nil {
		t.Errorf("replayed accept must deny, got nil")
	}
	// Peek never authorizes: after the destroy the row is gone.
	if _, err := store.PeekPendingAdminInvite(ctx, "tok"); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("peek after destroy: want not-found, got %v", err)
	}
}

// Role is a small accessor used by the accept assertions: the stored
// role set of the materialized identity.
func (i TenantIdentity) Role(n int) Role {
	if n < 0 || n >= len(i.Roles) {
		return ""
	}
	return i.Roles[n]
}
