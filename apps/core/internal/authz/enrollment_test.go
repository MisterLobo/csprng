package authz

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------
// Harness: all seams in-memory, fixed clock.
//
// TKT-141 S2: the shared stores (anchor directory, membership repo,
// global record store) AND the tenant store are wired together — the
// tenant store is also the repository's optional TenantIdentityStore
// capability, which is what the channeled login path resolves through.
// One store, both regimes, no cross-wiring.
// ---------------------------------------------------------------------

type enrollHarness struct {
	ctx     context.Context
	now     time.Time
	dir     *InMemoryUserDirectory
	repo    *InMemoryMembershipRepository
	store   *InMemoryOpaqueRecordStore
	tenants *InMemoryTenantDirectory
	ident   *InMemoryTenantIdentityStore
	idem    *InMemoryEnrollmentIdempotency
	solo    *RecordingSoloAuditSink
	deps    EnrollmentDeps
}

func newEnrollHarness() *enrollHarness {
	now := time.Date(2026, time.September, 27, 12, 0, 0, 0, time.UTC)
	h := &enrollHarness{
		ctx:     context.Background(),
		now:     now,
		dir:     NewInMemoryUserDirectory(),
		repo:    NewInMemoryMembershipRepository(),
		store:   NewInMemoryOpaqueRecordStore(),
		tenants: NewInMemoryTenantDirectory(),
		ident:   NewInMemoryTenantIdentityStore(),
		idem:    NewInMemoryEnrollmentIdempotency(),
	}
	h.dir.Now = func() time.Time { return h.now }
	h.ident.now = func() time.Time { return h.now }
	h.repo.TenantIdent = h.ident
	// TKT-202: the harness repo carries the HMAC capability, because a
	// C-side login starts from an EMAIL and resolving one needs it. With
	// it wired, the "email-shaped sub on the channel path" miss pin
	// exercises a real resolution that misses indistinguishably, rather
	// than a lookup that could never have matched.
	h.repo.BlindIndex = &fakeBlindIndexer{}
	h.solo = &RecordingSoloAuditSink{}
	h.deps = EnrollmentDeps{
		Users:       h.dir,
		Members:     h.repo,
		Records:     h.store,
		Tenants:     h.tenants,
		TenantIdent: h.ident,
		Pending:     h.ident,
		// TKT-050a: the solo path fails closed without this seam, so
		// the shared harness wires the recording sink — every
		// independent-path test below routes audibly by construction.
		SoloAudit:   h.solo,
		Idempotency: h.idem,
		Now:         func() time.Time { return h.now },
	}
	return h
}

// seedTenant registers an active slug → tid and returns the resolved
// channel for it (slug + tid + schema), which is what every door in
// S2 addresses.
func (h *enrollHarness) seedTenant(slug string) (uuid.UUID, TenantChannel) {
	tid := uuid.New()
	h.tenants.SeedTenant(slug, tid, true)
	return tid, TenantChannel{Slug: slug, TenantID: tid, Schema: ChannelSchemaName(slug)}
}

// seedTenantInvite registers a TENANT-BOUND invite row in ch's tenant
// (ADR-025:69) and returns its token. Tenant invites are the only
// invite shape the C-side ceremony consumes: they are email-only
// pre-identity rows, and the role comes from the row.
func (h *enrollHarness) seedTenantInvite(ch TenantChannel, role Role, email string, ttl time.Duration) string {
	token := "test-token-" + uuid.NewString()
	h.ident.SeedTenantInvitation(ch, token, TenantInvitationRow{
		Role:      role,
		Email:     email,
		ExpiresAt: h.now.Add(ttl),
	})
	return token
}

// channelCtx returns ctx carrying ch — the channeled (C-side / B2)
// regime. Anything without it is the shared regime.
func (h *enrollHarness) channelCtx(ch TenantChannel) context.Context {
	return WithTenantChannel(h.ctx, ch)
}

func testRecordBytes(tag string) []byte {
	return []byte("opaque-envelope-fixture-" + tag)
}

// requireTenantTriple asserts the per-tenant identity triple this slice
// exists to produce: the tenant's own identity rows resolve for the
// tenant-local login identifier, with the audience's role, and the
// CHANNEL-SCOPED login path derives exactly that tenancy.
//
// It deliberately does NOT look at the global record store: the tenant
// ceremony writes no `public.opaque_records` row (a shared verifier is
// the thing ADR-025 forbids), and the channel-scoped VERIFIER READ is
// S3's. What must be servable here is the identity + roles, which is
// what a session is minted from.
func (h *enrollHarness) requireTenantTriple(t *testing.T, out *EnrollmentOutcome, ch TenantChannel) {
	t.Helper()
	// The anchor row (routing + SMTP) exists and carries the normalized
	// email — it is the shared key, NOT the identity.
	if _, ok := h.dir.Find(out.Email); !ok {
		t.Fatalf("anchor row missing for %q", out.Email)
	}
	// Exactly one identity in this tenant.
	if got := h.ident.IdentityCount(ch); got != 1 {
		t.Fatalf("tenant %s identity count = %d, want 1", ch.Schema, got)
	}
	// It resolves tenant-locally with the recorded role.
	ident, err := h.ident.LookupIdentity(h.ctx, ch, out.LoginID)
	if err != nil {
		t.Fatalf("LookupIdentity(%s, %s): %v", ch.Schema, out.LoginID, err)
	}
	if ident.UserID != out.TenantUserID {
		t.Errorf("identity user id = %s, want %s", ident.UserID, out.TenantUserID)
	}
	if !ident.HasRole(out.Role) {
		t.Errorf("identity roles %v, want %q", ident.Roles, out.Role)
	}
	if ident.TenantID != ch.TenantID {
		t.Errorf("identity tenant = %s, want %s", ident.TenantID, ch.TenantID)
	}
	// Login through the channel derives exactly this tenancy (what the
	// minter puts in the token).
	tenantID, roles, err := DeriveTenancy(h.channelCtx(ch), out.LoginID, h.repo)
	if err != nil {
		t.Fatalf("DeriveTenancy(channel %s): %v", ch.Schema, err)
	}
	if tenantID != ch.TenantID.String() || len(roles) != 1 || roles[0] != string(out.Role) {
		t.Errorf("tenancy=(%q,%v), want (%q,[%s])", tenantID, roles, ch.TenantID, out.Role)
	}
	// No global verifier record was written for this C-side identity:
	// the tenant `ident` row is the only authority (dual authority is
	// banned, ADR-025:111).
	if _, err := h.store.GetRecord(h.ctx, out.Email); !errors.Is(err, ErrRecordNotFound) {
		t.Errorf("global record written for a C-side identity: %v", err)
	}
}

// ---------------------------------------------------------------------
// AC: consumer signup via app slug yields the tenant triple; login
// succeeds after, through the channel.
// ---------------------------------------------------------------------

func TestEnrollConsumerHappyPath(t *testing.T) {
	h := newEnrollHarness()
	tid, ch := h.seedTenant("acme")

	record := testRecordBytes("consumer")
	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    "customer@example.com",
		Audience: AudienceConsumer,
		AppSlug:  "acme",
		Record:   record,
	})
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	if !out.Created {
		t.Errorf("Created=false on fresh enrollment")
	}
	if out.Role != RoleConsumer {
		t.Errorf("Role=%q, want %q (server constant, never client input)", out.Role, RoleConsumer)
	}
	if out.TenantID != tid {
		t.Errorf("TenantID=%s, want slug-resolved %s", out.TenantID, tid)
	}
	if out.MembershipStatus != MembershipStatusActive {
		t.Errorf("MembershipStatus=%q, want active", out.MembershipStatus)
	}
	if out.Independent != nil {
		t.Errorf("consumer outcome carries an independent scope")
	}
	if out.Channel != ch {
		t.Errorf("Channel=%+v, want the resolved %+v", out.Channel, ch)
	}
	// The identity is the TENANT's user row, not the anchor row: a
	// shared identity value would relink the tenancies.
	if out.TenantUserID == uuid.Nil || out.TenantUserID == out.UserID {
		t.Errorf("TenantUserID=%s must be a tenant-local id distinct from the anchor id %s", out.TenantUserID, out.UserID)
	}
	if out.LoginID == "" || strings.Contains(out.LoginID, "@") {
		t.Errorf("LoginID=%q, want a fresh opaque tenant-local identifier", out.LoginID)
	}
	h.requireTenantTriple(t, out, ch)
}

// ---------------------------------------------------------------------
// AC: independent signup yields ind_ scope + individual shape, and the
// ind_ scope IS its tenant channel.
// ---------------------------------------------------------------------

func TestEnrollIndependentSelfServe(t *testing.T) {
	h := newEnrollHarness()

	record := testRecordBytes("independent")
	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    "solo@example.com",
		Audience: AudienceIndependent,
		Record:   record,
	})
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	if out.Role != RoleIndependent {
		t.Errorf("Role=%q, want c.independent", out.Role)
	}
	if out.Independent == nil {
		t.Fatalf("missing independent scope descriptor")
	}
	sc := out.Independent
	if !strings.HasPrefix(sc.ProviderID, "p_") {
		t.Errorf("ProviderID=%q, want p_… opaque id", sc.ProviderID)
	}
	if sc.SchemaName != "ind_"+sc.ProviderID {
		t.Errorf("SchemaName=%q, want ind_<providerID>", sc.SchemaName)
	}
	if sc.ScopeID == uuid.Nil || out.TenantID != sc.ScopeID {
		t.Errorf("scope/tenant mismatch: %s vs %s", sc.ScopeID, out.TenantID)
	}
	if sc.SubscriptionKind != IndependentSubscriptionIndividual {
		t.Errorf("SubscriptionKind=%q, want individual", sc.SubscriptionKind)
	}
	// The synthetic scope IS the channel: its schema is the ind_ one.
	ch := TenantChannel{Slug: sc.SchemaName, TenantID: sc.ScopeID, Schema: sc.SchemaName}
	if out.Channel != ch {
		t.Errorf("Channel=%+v, want the ind_ scope %+v", out.Channel, ch)
	}
	h.requireTenantTriple(t, out, ch)
}

// Independent scopes are deterministic per human (retry converges) and
// disjoint per human (no shared scope). TKT-141 S2: the derivation is
// keyed on the ANCHOR row id (the shared identity no longer exists for
// C-side), so the per-human guarantee is unchanged.
func TestIndependentScopeDeterministicPerHuman(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	if got := scopeForAnchor(a); got != scopeForAnchor(a) {
		t.Errorf("scope not deterministic: %+v", got)
	}
	if scopeForAnchor(a).ScopeID == scopeForAnchor(b).ScopeID {
		t.Errorf("two humans share one scope id")
	}
	if scopeForAnchor(a).ProviderID == scopeForAnchor(b).ProviderID {
		t.Errorf("two humans share one provider id")
	}
}

// Independent enrollment is self-serve only: a token presented on
// this path is IGNORED, never consumed (same wrong-path rule as the
// consumer path — the capability stays valid for its real
// tenant-attach use).
func TestEnrollIndependentIgnoresToken(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	token := h.seedTenantInvite(ch, RoleProvider, "provider@example.com", 24*time.Hour)

	record := testRecordBytes("ind-ignores-token")
	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:       "solo2@example.com",
		Audience:    AudienceIndependent,
		InviteToken: token,
		Record:      record,
	})
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	if out.Role != RoleIndependent || out.Independent == nil {
		t.Fatalf("bad independent outcome: %+v", out)
	}
	h.requireTenantTriple(t, out, TenantChannel{Slug: out.Independent.SchemaName, TenantID: out.TenantID, Schema: out.Independent.SchemaName})

	// Capability unburned: its bound owner can still consume it on
	// the org path.
	row, err := h.ident.LookupTenantInvitation(h.ctx, ch, token)
	if err != nil {
		t.Fatalf("invite row vanished: %v", err)
	}
	if row.IsAccepted() {
		t.Errorf("independent path consumed the tenant invite token")
	}
	orgOut, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:       "provider@example.com",
		Audience:    AudienceOrgProvider,
		AppSlug:     "acme",
		InviteToken: token,
		Record:      testRecordBytes("ind-token-reuse"),
	})
	if err != nil {
		t.Fatalf("token reuse on org path: %v", err)
	}
	if orgOut.TenantID != ch.TenantID || orgOut.Role != RoleProvider {
		t.Errorf("reused token misbound: %+v", orgOut)
	}
}

// Self-serve scopes are per-human, never shared: the scope derives
// from the human's anchor row id (not a constant), so two Independents
// land in disjoint scopes.
func TestEnrollIndependentScopesDisjointPerUser(t *testing.T) {
	h := newEnrollHarness()

	first, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "solo-a@example.com", Audience: AudienceIndependent,
		Record: testRecordBytes("solo-a"),
	})
	if err != nil {
		t.Fatalf("first Enroll: %v", err)
	}
	second, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "solo-b@example.com", Audience: AudienceIndependent,
		Record: testRecordBytes("solo-b"),
	})
	if err != nil {
		t.Fatalf("second Enroll: %v", err)
	}
	if first.TenantID == uuid.Nil || second.TenantID == uuid.Nil {
		t.Fatalf("nil scope id: %+v vs %+v", first, second)
	}
	if first.TenantID == second.TenantID {
		t.Errorf("two Independents share one scope %s (per-user derivation broken)", first.TenantID)
	}
	if first.Independent == nil || second.Independent == nil ||
		first.Independent.ProviderID == second.Independent.ProviderID {
		t.Errorf("provider ids not disjoint: %+v vs %+v", first.Independent, second.Independent)
	}
}

// ---------------------------------------------------------------------
// AC: org-provider without valid token attaches nowhere.
// ---------------------------------------------------------------------

func TestEnrollOrgProviderNoTokenAttachesNowhere(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")

	_, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    "provider@example.com",
		Audience: AudienceOrgProvider,
		AppSlug:  "acme",
		Record:   testRecordBytes("org-none"),
	})
	if !errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("want denied, got %v", err)
	}
	// Nothing written: the pre-token denial precedes even the anchor
	// write, and no tenant identity exists.
	if h.dir.Count() != 0 {
		t.Errorf("anchor rows written on denied enrollment")
	}
	if got := h.ident.IdentityCount(ch); got != 0 {
		t.Errorf("tenant identity written on denied enrollment: %d", got)
	}
}

func TestEnrollOrgProviderValidToken(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	token := h.seedTenantInvite(ch, RoleProvider, "provider@example.com", 24*time.Hour)

	record := testRecordBytes("org-valid")
	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:       "Provider@Example.com",
		Audience:    AudienceOrgProvider,
		AppSlug:     "acme",
		InviteToken: token,
		Record:      record,
	})
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	// Role is the SERVER-STORED tenant invite row's role, and the email
	// is the normalized fold — neither came from the client as
	// authority.
	if out.Role != RoleProvider {
		t.Errorf("Role=%q, want the invite row's c.provider", out.Role)
	}
	if out.Email != "provider@example.com" || out.TenantID != ch.TenantID {
		t.Errorf("bad outcome binding: %+v", out)
	}
	h.requireTenantTriple(t, out, ch)

	// The capability is consumed: the tenant invite row is marked
	// accepted by the new tenant identity.
	row, err := h.ident.LookupTenantInvitation(h.ctx, ch, token)
	if err != nil {
		t.Fatalf("invite row vanished: %v", err)
	}
	if !row.IsAccepted() {
		t.Fatalf("tenant invite not consumed")
	}
	if row.AcceptedBy == nil || *row.AcceptedBy != out.TenantUserID {
		t.Errorf("accepted_by = %v, want the tenant identity %s", row.AcceptedBy, out.TenantUserID)
	}
}

func TestEnrollOrgProviderBadTokensDenied(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	valid := h.seedTenantInvite(ch, RoleProvider, "bound@example.com", 24*time.Hour)
	expired := h.seedTenantInvite(ch, RoleProvider, "old@example.com", -time.Hour)
	b1token := h.seedTenantInvite(ch, RoleB1PlatformAdmin, "root@example.com", 24*time.Hour)
	badRoleToken := "test-bad-role-" + uuid.NewString()
	h.ident.SeedTenantInvitation(ch, badRoleToken, TenantInvitationRow{
		Role:      Role("no.such.role"),
		Email:     "weird@example.com",
		ExpiresAt: h.now.Add(24 * time.Hour),
	})
	consumed := h.seedTenantInvite(ch, RoleProvider, "first@example.com", 24*time.Hour)

	// Burn `consumed` with its rightful owner first.
	if _, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "first@example.com", Audience: AudienceOrgProvider, AppSlug: "acme",
		InviteToken: consumed, Record: testRecordBytes("first"),
	}); err != nil {
		t.Fatalf("setup enroll: %v", err)
	}

	cases := map[string]EnrollmentRequest{
		"unknown token": {
			Email: "x1@example.com", Audience: AudienceOrgProvider, AppSlug: "acme",
			InviteToken: "no-such-token", Record: testRecordBytes("x1"),
		},
		"expired token": {
			Email: "old@example.com", Audience: AudienceOrgProvider, AppSlug: "acme",
			InviteToken: expired, Record: testRecordBytes("old"),
		},
		"consumed by other": {
			Email: "second@example.com", Audience: AudienceOrgProvider, AppSlug: "acme",
			InviteToken: consumed, Record: testRecordBytes("second"),
		},
		"email mismatch": {
			Email: "intruder@example.com", Audience: AudienceOrgProvider, AppSlug: "acme",
			InviteToken: valid, Record: testRecordBytes("intruder"),
		},
		"b1 role smuggled via invite": {
			Email: "root@example.com", Audience: AudienceOrgProvider, AppSlug: "acme",
			InviteToken: b1token, Record: testRecordBytes("root"),
		},
		"unknown role in invite": {
			Email: "weird@example.com", Audience: AudienceOrgProvider, AppSlug: "acme",
			InviteToken: badRoleToken, Record: testRecordBytes("weird"),
		},
		"tenant invite presented in the wrong tenant": {
			Email: "bound@example.com", Audience: AudienceOrgProvider, AppSlug: "other-co",
			InviteToken: valid, Record: testRecordBytes("misplaced"),
		},
	}
	otherTID, otherCh := h.seedTenant("other-co")
	_ = otherTID

	denials := map[string]error{}
	for name, req := range cases {
		_, err := Enroll(h.ctx, h.deps, req)
		if !errors.Is(err, ErrEnrollmentDenied) {
			t.Errorf("%s: want denied, got %v", name, err)
		}
		denials[name] = err
	}
	// The wrong-tenant case must deny IDENTICALLY to the unknown-token
	// case: a token that exists in another tenant is not observable
	// from here (that difference would be a cross-tenant oracle).
	if denials["tenant invite presented in the wrong tenant"].Error() != denials["unknown token"].Error() {
		t.Errorf("wrong-tenant denial differs from unknown-token denial: %q vs %q (cross-tenant oracle)",
			denials["tenant invite presented in the wrong tenant"], denials["unknown token"])
	}

	// Denied attempts attach NOWHERE: the anchor row may exist (it is
	// the shared routing key, keyed by email, and carries no identity),
	// but no new tenant identity appears anywhere. `acme` holds exactly
	// the one identity its legitimately burned `consumed` invite
	// created; `other-co` holds none.
	if got, want := h.ident.IdentityCount(ch), 1; got != want {
		t.Errorf("acme identity count = %d, want %d (only the burned invite)", got, want)
	}
	if got := h.ident.IdentityCount(otherCh); got != 0 {
		t.Errorf("other-co identity count = %d, want 0 (denied submissions wrote nothing)", got)
	}
}

// ---------------------------------------------------------------------
// AC: unknown/inactive slug denied indistinguishably.
// ---------------------------------------------------------------------

func TestEnrollUnknownVsInactiveSlugIndistinguishable(t *testing.T) {
	h := newEnrollHarness()
	activeTID, _ := h.seedTenant("acme")
	suspendedTID := uuid.New()
	h.tenants.SeedTenant("suspended-co", suspendedTID, false)

	_, errUnknown := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "u1@example.com", Audience: AudienceConsumer,
		AppSlug: "no-such-app", Record: testRecordBytes("u1"),
	})
	_, errInactive := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "u2@example.com", Audience: AudienceConsumer,
		AppSlug: "suspended-co", Record: testRecordBytes("u2"),
	})
	if !errors.Is(errUnknown, ErrEnrollmentDenied) || !errors.Is(errInactive, ErrEnrollmentDenied) {
		t.Fatalf("unknown=%v inactive=%v, both must deny", errUnknown, errInactive)
	}
	if errUnknown.Error() != errInactive.Error() {
		t.Errorf("denial strings differ: %q vs %q (oracle)", errUnknown, errInactive)
	}
	// Channel denials precede every write — including the anchor row.
	if h.dir.Count() != 0 {
		t.Errorf("anchor rows written on slug denial")
	}

	// Sanity: the active slug still enrolls (same harness).
	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "u3@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: testRecordBytes("u3"),
	})
	if err != nil {
		t.Fatalf("active slug enroll: %v", err)
	}
	if out.TenantID != activeTID {
		t.Errorf("TenantID=%s, want %s", out.TenantID, activeTID)
	}
	_ = suspendedTID
}

// ---------------------------------------------------------------------
// AC: enrollment/login key parity — normalization on BOTH sides.
//
// TKT-141 S2 changed what the login key IS: the tenant channel presents
// the tenant-local `sub` (a fresh opaque value, byte-exact, never
// folded), while the ANCHOR and the tenant invite row still key on the
// email. So parity is asserted where the email is still the key: the
// anchor row is the same for every case/whitespace variant of the same
// address, which means the DERIVED tenant identity is the same identity
// (no second account from a re-typed address), and the tenant invite's
// bound address compares case-insensitively.
// ---------------------------------------------------------------------

func TestEnrollLoginKeyParityMixedCase(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")

	record := testRecordBytes("mixed")
	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    "  Alice@Example.COM ",
		Audience: AudienceConsumer,
		AppSlug:  "acme",
		Record:   record,
	})
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	if out.Email != "alice@example.com" {
		t.Fatalf("anchor email %q, want normalized fold", out.Email)
	}
	h.requireTenantTriple(t, out, ch)

	// Every case/whitespace variant of the same address converges on
	// the SAME anchor row and therefore the SAME tenant identity: the
	// fold agrees on both sides, so a re-typed address cannot fork a
	// second account in the same tenant.
	again, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    "ALICE@EXAMPLE.COM",
		Audience: AudienceConsumer,
		AppSlug:  "acme",
		Record:   record,
	})
	if err != nil {
		t.Fatalf("case-variant Enroll: %v", err)
	}
	if again.TenantUserID != out.TenantUserID || again.LoginID != out.LoginID {
		t.Errorf("case variant forked a second identity: %s/%s vs %s/%s",
			again.TenantUserID, again.LoginID, out.TenantUserID, out.LoginID)
	}
	if h.dir.Count() != 1 {
		t.Errorf("anchor rows = %d, want 1 (the fold converged)", h.dir.Count())
	}
	if got := h.ident.IdentityCount(ch); got != 1 {
		t.Errorf("tenant identity count = %d, want 1", got)
	}
}

// The tenant invite's bound address compares case-insensitively: a
// mixed-case submission of the same address accepts.
func TestEnrollTenantInviteEmailCaseInsensitive(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	token := h.seedTenantInvite(ch, RoleOrgAdmin, "Admin@Example.com", 24*time.Hour)

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:       "  admin@example.com ",
		Audience:    AudienceOrgProvider,
		AppSlug:     "acme",
		InviteToken: token,
		Record:      testRecordBytes("case"),
	})
	if err != nil {
		t.Fatalf("mixed-case invite accept: %v", err)
	}
	if out.Role != RoleOrgAdmin {
		t.Errorf("Role=%q, want the invite row's b2.org_admin", out.Role)
	}
	h.requireTenantTriple(t, out, ch)
}

// lookupKey pins the discriminator: @-folds, everything else exact.
func TestLookupKeyDiscriminator(t *testing.T) {
	uid := uuid.New().String()
	cases := map[string]string{
		uid:              uid,
		"MixedCase_NoAt": "MixedCase_NoAt",
		"":               "",
		"Foo@Bar.com":    "foo@bar.com",
		"  A@b.C ":       "a@b.c",
	}
	for in, want := range cases {
		if got := lookupKey(in); got != want {
			t.Errorf("lookupKey(%q)=%q, want %q", in, got, want)
		}
	}
}

// @-free opaque subs keep byte-exact lookup (zero behavior change for
// non-email identifier shapes).
//
// S3b note: post-demotion a non-B1 subject is never served from the
// shared table, so both cases below resolve found=false — the exact
// case by the demotion, the folded case by the key miss. The
// byte-exactness property itself is pinned by TestLookupKeyDiscriminator
// (the pure discriminator); what this test retains is that the two
// shapes stay DISTINGUISHABLE ONLY by key (both dummy-shaped, neither
// an error, neither served).
func TestResolveRecordAtFreeSubStaysByteExact(t *testing.T) {
	ctx := context.Background()
	uid := uuid.New()
	tenant := uuid.New()
	repo := NewInMemoryMembershipRepository()
	repo.SeedUser(User{ID: uid, Email: "CamelCaseNoAt"})
	if err := repo.AssignRole(ctx, uid, tenant, RoleOrgMember); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
	store := NewInMemoryOpaqueRecordStore()
	record := []byte("at-free-record-fixture")
	if err := store.PutRecord(ctx, OpaqueRecord{Sub: "CamelCaseNoAt", TenantID: &tenant, Record: record}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	if res, err := ResolveRecord(ctx, "CamelCaseNoAt", store, repo); err != nil || res.Found {
		t.Errorf("exact-case @-free lookup post-demotion: Found=%v err=%v, want dummy", res.Found, err)
	}
	if res, err := ResolveRecord(ctx, "camelcasenoat", store, repo); err != nil || res.Found {
		t.Errorf("folded @-free lookup: Found=%v err=%v, want dummy", res.Found, err)
	}
}

// ---------------------------------------------------------------------
// Replay / double-submit / resume safety.
// ---------------------------------------------------------------------

func TestEnrollReplaySameBytesSucceeds(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	req := EnrollmentRequest{
		Email: "again@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: testRecordBytes("again"),
	}
	first, err := Enroll(h.ctx, h.deps, req)
	if err != nil {
		t.Fatalf("first Enroll: %v", err)
	}
	second, err := Enroll(h.ctx, h.deps, req)
	if err != nil {
		t.Fatalf("replay Enroll: %v", err)
	}
	if second.Created {
		t.Errorf("replay reports Created=true")
	}
	// The replay converges onto the SAME tenant identity — including
	// its login identifier, even though this attempt minted a fresh
	// one (one identity, one credential per tenant).
	if second.TenantUserID != first.TenantUserID || second.LoginID != first.LoginID {
		t.Errorf("replay forked the tenant identity: %s/%s vs %s/%s",
			second.TenantUserID, second.LoginID, first.TenantUserID, first.LoginID)
	}
	if second.UserID != first.UserID || second.TenantID != first.TenantID || second.Role != first.Role {
		t.Errorf("replay outcome diverges: %+v vs %+v", second, first)
	}
	if h.dir.Count() != 1 {
		t.Errorf("replay duplicated the anchor row")
	}
	if got := h.ident.IdentityCount(ch); got != 1 {
		t.Errorf("replay duplicated the tenant identity: %d", got)
	}
	h.requireTenantTriple(t, second, ch)
}

func TestEnrollIdempotencyKeyDoubleSubmit(t *testing.T) {
	h := newEnrollHarness()
	h.seedTenant("acme")
	req := EnrollmentRequest{
		Email: "keyed@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: testRecordBytes("keyed"),
		IdempotencyKey: "form-session-123",
	}
	first, err := Enroll(h.ctx, h.deps, req)
	if err != nil {
		t.Fatalf("first Enroll: %v", err)
	}
	second, err := Enroll(h.ctx, h.deps, req)
	if err != nil {
		t.Fatalf("double-submit Enroll: %v", err)
	}
	if second.Created || second.UserID != first.UserID {
		t.Errorf("keyed replay diverges: %+v vs %+v", second, first)
	}
}

// Partial ceremony failure resumes on retry, and leaves NO orphan
// credential while it is down: the tenant ceremony is one store call
// (one transaction in the Bun adapter), so a failure writes nothing
// tenant-side — the TKT-101 orphan class stays unrepresentable.
type failOnceTenantStore struct {
	inner TenantIdentityStore
	fail  bool
}

func (s *failOnceTenantStore) LookupIdentity(ctx context.Context, ch TenantChannel, loginID string) (TenantIdentity, error) {
	return s.inner.LookupIdentity(ctx, ch, loginID)
}

func (s *failOnceTenantStore) EnsureIdentity(ctx context.Context, req TenantEnrollment) (TenantIdentity, bool, error) {
	if s.fail {
		return TenantIdentity{}, false, errors.New("simulated tenant ceremony outage")
	}
	return s.inner.EnsureIdentity(ctx, req)
}

func (s *failOnceTenantStore) LookupIdentityByUserID(ctx context.Context, ch TenantChannel, userID uuid.UUID) (TenantIdentity, error) {
	return s.inner.LookupIdentityByUserID(ctx, ch, userID)
}

func (s *failOnceTenantStore) AcceptTenantInvitation(ctx context.Context, ch TenantChannel, token string, req TenantEnrollment, now time.Time) (TenantIdentity, error) {
	return s.inner.AcceptTenantInvitation(ctx, ch, token, req, now)
}

func (s *failOnceTenantStore) AcceptPendingAdminInvite(ctx context.Context, ch TenantChannel, token string, req TenantEnrollment, now time.Time) (TenantIdentity, error) {
	return s.inner.AcceptPendingAdminInvite(ctx, ch, token, req, now)
}

func TestEnrollPartialFailureResumes(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	flaky := &failOnceTenantStore{inner: h.ident, fail: true}
	h.deps.TenantIdent = flaky

	req := EnrollmentRequest{
		Email: "partial@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: testRecordBytes("partial"),
	}
	if _, err := Enroll(h.ctx, h.deps, req); !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Fatalf("want unavailable on ceremony outage, got %v", err)
	}
	// Meanwhile: the anchor row exists (routing + SMTP), and NO tenant
	// identity exists — so login through the channel denies, and no
	// credential is stranded. Retry heals.
	if _, ok := h.dir.Find("partial@example.com"); !ok {
		t.Fatalf("anchor row missing after partial")
	}
	if got := h.ident.IdentityCount(ch); got != 0 {
		t.Fatalf("identity rows written despite the failed ceremony: %d", got)
	}

	flaky.fail = false
	out, err := Enroll(h.ctx, h.deps, req)
	if err != nil {
		t.Fatalf("resume Enroll: %v", err)
	}
	// The retry reuses the anchor row the failed attempt created (one
	// row per email, no duplication) and creates the tenant identity the
	// outage had prevented.
	if h.dir.Count() != 1 {
		t.Errorf("anchor rows after resume = %d, want 1", h.dir.Count())
	}
	if !out.Created {
		t.Errorf("resume must report the created tenant identity (Created=true)")
	}
	h.requireTenantTriple(t, out, ch)
}

// Established tenant identities resist clobber: same email + same
// tenant + different bytes refuses with the distinct cross-identity
// shape (TKT-331i user ruling) and the original credential survives.
// Same email + same tenant + SAME bytes stays an idempotent resume.
func TestEnrollClobberAttemptDenied(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	original := testRecordBytes("original")
	first, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "victim@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: original,
	})
	if err != nil {
		t.Fatalf("setup enroll: %v", err)
	}
	// Same identity, same bytes: idempotent resume, same login id.
	again, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "victim@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: original,
	})
	if err != nil {
		t.Fatalf("same-identity repeat: %v", err)
	}
	if again.LoginID != first.LoginID {
		t.Errorf("same-identity repeat forked the login id: %q vs %q", again.LoginID, first.LoginID)
	}
	// Different subject (different credential bytes) for the same
	// email in the same tenant: the distinct 'email already taken'
	// refusal — never the generic denial, never silent success.
	_, err = Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "victim@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: testRecordBytes("forged"),
	})
	if !errors.Is(err, ErrEmailAlreadyTaken) {
		t.Fatalf("clobber: want email already taken, got %v", err)
	}
	if errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("clobber: cross-identity refusal must not be the generic denial, got %v", err)
	}
	ident, err := h.ident.LookupIdentity(h.ctx, ch, first.LoginID)
	if err != nil {
		t.Fatalf("original identity vanished: %v", err)
	}
	if ident.LoginID != first.LoginID {
		t.Errorf("login identifier disturbed by the clobber attempt: %q", ident.LoginID)
	}
	if got := h.ident.IdentityCount(ch); got != 1 {
		t.Errorf("clobber attempt created a second identity: %d", got)
	}
}

// TKT-331i user ruling, org-provider leg: Alice's invite accept lands
// her established identity for user@example.com in the tenant; Bob's
// own valid invite for the SAME email with a different credential is
// refused as 'email already taken', and Bob's token is NOT consumed
// (the ceremony refuses before the consume step, so his row stays
// unaccepted).
func TestEnrollCrossIdentityInviteTakenTokenNotConsumed(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	aliceToken := h.seedTenantInvite(ch, RoleProvider, "user@example.com", 24*time.Hour)
	if _, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "user@example.com", Audience: AudienceOrgProvider,
		AppSlug: "acme", InviteToken: aliceToken, Record: testRecordBytes("alice"),
	}); err != nil {
		t.Fatalf("alice enroll: %v", err)
	}
	bobToken := h.seedTenantInvite(ch, RoleProvider, "user@example.com", 24*time.Hour)
	_, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "user@example.com", Audience: AudienceOrgProvider,
		AppSlug: "acme", InviteToken: bobToken, Record: testRecordBytes("bob"),
	})
	if !errors.Is(err, ErrEmailAlreadyTaken) {
		t.Fatalf("bob enroll: want email already taken, got %v", err)
	}
	if errors.Is(err, ErrEnrollmentDenied) || errors.Is(err, ErrInvitationNotFound) {
		t.Fatalf("bob enroll: refusal must be the distinct taken shape, not generic: %v", err)
	}
	// Bob's token row was NOT consumed by the refused attempt.
	row, lerr := h.ident.LookupTenantInvitation(h.ctx, ch, bobToken)
	if lerr != nil {
		t.Fatalf("bob token row lookup: %v", lerr)
	}
	if row.IsAccepted() {
		t.Error("bob's invite token was consumed by the refused cross-identity attempt")
	}
	if got := h.ident.IdentityCount(ch); got != 1 {
		t.Errorf("identities in tenant = %d, want 1 (only alice)", got)
	}
}

// TKT-141 S2 AC2 — THE CROSS-ATTACH DENY, INVERTED.
//
// The rule TKT-102 was reopened for: the same email enrolling in a
// second tenant is an ordinary SUCCESS with a DISTINCT identity,
// credential, login identifier and anchor-derived user id. The old
// denial ("user already exists") is gone, and nothing replaces it as an
// oracle: the shared ANCHOR row is reused silently (it is keyed by
// email and carries no identity), so there is no "already anchored"
// signal either.
func TestEnrollSameEmailSecondTenantSucceedsIsolated(t *testing.T) {
	h := newEnrollHarness()
	_, chA := h.seedTenant("tenant-a")
	_, chB := h.seedTenant("tenant-b")
	const email = "member@example.com"

	a, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceConsumer,
		AppSlug: "tenant-a", Record: testRecordBytes("a"),
	})
	if err != nil {
		t.Fatalf("TenantA enroll: %v", err)
	}
	b, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceConsumer,
		AppSlug: "tenant-b", Record: testRecordBytes("b"),
	})
	if err != nil {
		t.Fatalf("TenantB enroll: %v (cross-attach deny must be gone)", err)
	}

	// Distinct identities, credentials and login identifiers.
	if a.TenantUserID == b.TenantUserID {
		t.Errorf("both tenants share one tenant user id %s", a.TenantUserID)
	}
	if a.LoginID == b.LoginID {
		t.Errorf("both tenants share one login identifier %s", a.LoginID)
	}
	if a.TenantID == b.TenantID || b.Channel != chB {
		t.Errorf("second enroll landed in the wrong tenant: %+v", b.Channel)
	}
	// The ANCHOR row is shared (one row per email — routing + SMTP) and
	// carries no tenancy: exactly one, and no membership anywhere.
	if h.dir.Count() != 1 {
		t.Errorf("anchor rows = %d, want 1 (the fold converged, no denial)", h.dir.Count())
	}
	u, _ := h.dir.Find(email)
	if ms, _ := h.repo.GetMemberships(h.ctx, u.ID); len(ms) != 0 {
		t.Errorf("shared membership rows written for C-side identities: %+v", ms)
	}
	// One identity per tenant, each servable only in its own channel.
	for _, tc := range []struct {
		ch   TenantChannel
		out  *EnrollmentOutcome
		role Role
	}{{chA, a, RoleConsumer}, {chB, b, RoleConsumer}} {
		h.requireTenantTriple(t, tc.out, tc.ch)
	}
	// Each tenant holds EXACTLY one identity: TenantA's enrollment did
	// not touch TenantB's rows and vice versa.
	if h.ident.IdentityCount(chA) != 1 || h.ident.IdentityCount(chB) != 1 {
		t.Errorf("identity counts: A=%d B=%d, want 1/1", h.ident.IdentityCount(chA), h.ident.IdentityCount(chB))
	}
}

// Consumer path never burns a capability presented on the wrong path:
// the token stays valid for its real use.
func TestEnrollConsumerIgnoresToken(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	token := h.seedTenantInvite(ch, RoleProvider, "provider2@example.com", 24*time.Hour)

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "consumer2@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", InviteToken: token, Record: testRecordBytes("c2"),
	})
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	if out.Role != RoleConsumer || out.TenantID != ch.TenantID {
		t.Errorf("consumer outcome diverted by token: %+v", out)
	}
	row, err := h.ident.LookupTenantInvitation(h.ctx, ch, token)
	if err != nil {
		t.Fatalf("invite row vanished: %v", err)
	}
	if row.IsAccepted() {
		t.Errorf("consumer path consumed the tenant invite token")
	}
}

// ---------------------------------------------------------------------
// Structural pins: roles never from client; slug outside / tid inside.
// ---------------------------------------------------------------------

func TestEnrollmentRequestCarriesNoClientAuthority(t *testing.T) {
	rt := reflect.TypeOf(EnrollmentRequest{})
	if rt.Kind() != reflect.Struct {
		t.Fatalf("EnrollmentRequest is not a struct")
	}
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		ft := f.Type.String()
		if strings.Contains(ft, "Role") || strings.Contains(ft, "uuid") || strings.Contains(ft, "UUID") {
			t.Errorf("field %q has authority-carrying type %q", f.Name, ft)
		}
		for _, banned := range []string{"Role", "TenantID", "Tenant", "Scope"} {
			if strings.Contains(f.Name, banned) {
				t.Errorf("field %q smuggles client authority", f.Name)
			}
		}
	}
}

// ---------------------------------------------------------------------
// Approval seam (TKT-103): consulted, active-only today.
// ---------------------------------------------------------------------

type hookFunc func(ctx context.Context, tid uuid.UUID, role Role) (MembershipInitialState, error)

func (f hookFunc) InitialState(ctx context.Context, tid uuid.UUID, role Role) (MembershipInitialState, error) {
	return f(ctx, tid, role)
}

func TestEnrollApprovalSeamBlocksWhenInactive(t *testing.T) {
	h := newEnrollHarness()
	h.seedTenant("acme")
	consulted := false
	h.deps.StatusHook = hookFunc(func(_ context.Context, _ uuid.UUID, _ Role) (MembershipInitialState, error) {
		consulted = true
		return MembershipInitialState{Active: false, Reason: "needs-review"}, nil
	})
	_, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "review@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: testRecordBytes("review"),
	})
	if !errors.Is(err, ErrEnrollmentPendingApproval) {
		t.Fatalf("want pending-approval, got %v", err)
	}
	if !consulted {
		t.Errorf("status hook not consulted")
	}
	if h.dir.Count() != 0 {
		t.Errorf("membership-pending enrollment wrote rows")
	}
}

func TestEnrollStatusHookFailureFailsClosed(t *testing.T) {
	h := newEnrollHarness()
	h.seedTenant("acme")
	h.deps.StatusHook = hookFunc(func(_ context.Context, _ uuid.UUID, _ Role) (MembershipInitialState, error) {
		return MembershipInitialState{}, errors.New("policy engine down")
	})
	_, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "hookfail@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: testRecordBytes("hookfail"),
	})
	if !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Fatalf("want unavailable on hook outage, got %v", err)
	}
	if h.dir.Count() != 0 {
		t.Errorf("rows written despite hook failure")
	}
}

// ---------------------------------------------------------------------
// Store-outage discipline: fail closed, never masquerade as denial.
// ---------------------------------------------------------------------

type stubUserDir struct {
	err error
}

func (s stubUserDir) GetOrCreateUser(_ context.Context, _ string) (User, bool, error) {
	return User{}, false, s.err
}

func TestEnrollUserStoreErrorMapping(t *testing.T) {
	h := newEnrollHarness()
	h.seedTenant("acme")
	base := EnrollmentRequest{
		Email: "map@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: testRecordBytes("map"),
	}
	h.deps.Users = stubUserDir{err: errors.New("disk on fire")}
	if _, err := Enroll(h.ctx, h.deps, base); !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Errorf("generic store failure: want unavailable, got %v", err)
	}
	h.deps.Users = stubUserDir{err: ErrEnrollmentDenied}
	if _, err := Enroll(h.ctx, h.deps, base); !errors.Is(err, ErrEnrollmentDenied) {
		t.Errorf("denied passthrough: want denied, got %v", err)
	}
	var nilDir *InMemoryUserDirectory
	h.deps.Users = nilDir
	if _, err := Enroll(h.ctx, h.deps, base); !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Errorf("nil directory: want unavailable, got %v", err)
	}
}

func TestEnrollTenantOutageFailsClosed(t *testing.T) {
	h := newEnrollHarness()
	h.seedTenant("acme")
	h.tenants.FailAll(errors.New("tenants table unreachable"))
	_, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "outage@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: testRecordBytes("outage"),
	})
	if !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Fatalf("want unavailable on tenant outage, got %v", err)
	}
	if errors.Is(err, ErrEnrollmentDenied) {
		t.Errorf("outage masquerades as denial (oracle by outage)")
	}
}

func TestEnrollmentOutcomeCopy(t *testing.T) {
	if got := (*EnrollmentOutcome)(nil).copy(); got != nil {
		t.Errorf("nil copy: want nil, got %+v", got)
	}
	plain := &EnrollmentOutcome{UserID: uuid.New(), Email: "a@example.com"}
	if got := plain.copy(); got == plain || got.Independent != nil {
		t.Errorf("plain copy aliases or invents scope: %+v", got)
	}
	sc := IndependentScope{ProviderID: "p_x", SchemaName: "ind_p_x"}
	withInd := &EnrollmentOutcome{UserID: uuid.New(), Independent: &sc}
	dup := withInd.copy()
	if dup == withInd || dup.Independent == withInd.Independent {
		t.Errorf("scoped copy aliases the original")
	}
	dup.Independent.ProviderID = "p_mutated"
	if withInd.Independent.ProviderID != "p_x" {
		t.Errorf("copy mutation leaks into the original")
	}
}

func TestInMemoryUserDirectoryRejectsRawEmail(t *testing.T) {
	d := NewInMemoryUserDirectory()
	if _, _, err := d.GetOrCreateUser(context.Background(), "Raw@Example.com"); !errors.Is(err, ErrEnrollmentInvalid) {
		t.Errorf("non-normalized direct call: want invalid, got %v", err)
	}
}

func TestEnrollShapeValidation(t *testing.T) {
	h := newEnrollHarness()
	h.seedTenant("acme")
	big := make([]byte, MaxOpaqueRecordBytes+1)
	cases := map[string]EnrollmentRequest{
		"unknown audience":  {Email: "a@example.com", Audience: "vip", AppSlug: "acme", Record: testRecordBytes("x")},
		"malformed email":   {Email: "not-an-email", Audience: AudienceConsumer, AppSlug: "acme", Record: testRecordBytes("x")},
		"email without dot": {Email: "a@b", Audience: AudienceConsumer, AppSlug: "acme", Record: testRecordBytes("x")},
		"blank email":       {Email: "   ", Audience: AudienceConsumer, AppSlug: "acme", Record: testRecordBytes("x")},
		"empty record":      {Email: "a@example.com", Audience: AudienceConsumer, AppSlug: "acme"},
		"overlong record":   {Email: "a@example.com", Audience: AudienceConsumer, AppSlug: "acme", Record: big},
		"empty slug":        {Email: "a@example.com", Audience: AudienceConsumer, Record: testRecordBytes("x")},
		"uppercase slug":    {Email: "a@example.com", Audience: AudienceConsumer, AppSlug: "Acme", Record: testRecordBytes("x")},
	}
	for name, req := range cases {
		if _, err := Enroll(h.ctx, h.deps, req); !errors.Is(err, ErrEnrollmentInvalid) {
			t.Errorf("%s: want invalid, got %v", name, err)
		}
	}
}

// ---------------------------------------------------------------------
// Scope determinism + validation tables.
// ---------------------------------------------------------------------

func TestValidateEnrollmentEmailTable(t *testing.T) {
	valid := []string{"a@example.com", "u+t@x.co", "a.b@c.d", "a@.com"} // last: journey parity (mailer owns deliverability)
	for _, e := range valid {
		if err := validateEnrollmentEmail(e); err != nil {
			t.Errorf("validateEnrollmentEmail(%q): %v", e, err)
		}
	}
	invalid := []string{"", "no-at", "a@b", "@x.com", "a b@c.com", strings.Repeat("a", 250) + "@x.com"}
	for _, e := range invalid {
		if err := validateEnrollmentEmail(e); !errors.Is(err, ErrEnrollmentInvalid) {
			t.Errorf("validateEnrollmentEmail(%q): want invalid, got %v", e, err)
		}
	}
}

// TKT-141 S2 CLOSES the old "revoked reads as inert → self-service
// re-enrollment re-activates the membership" residual (Enroll's doc
// comment carried it as a known gap): the tenant ceremony converges
// onto the ESTABLISHED identity without re-granting, so an offboarded
// human is denied on re-enrollment instead of being silently restored.
// Re-entry is an admin grant or a fresh invite (TKT-103's status model
// / S5's campaign own those). Pinned so the change is deliberate.
func TestEnrollRevokedTenantGrantStaysRevoked(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	req := EnrollmentRequest{
		Email: "revoked@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: testRecordBytes("revoked"),
	}
	out, err := Enroll(h.ctx, h.deps, req)
	if err != nil {
		t.Fatalf("setup enroll: %v", err)
	}
	// Offboard: revoke the tenant grant (the tenant-side twin of
	// RevokeRole).
	if err := h.ident.RevokeRoleForTest(ch, out.TenantUserID, RoleConsumer); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	// Re-enrollment with the same credential is denied generically…
	if _, err := Enroll(h.ctx, h.deps, req); !errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("re-enroll after offboard: want denied, got %v", err)
	}
	// …and the grant stays revoked. Login through the channel denies
	// too (an identity with no active role has no tenancy to mint).
	if _, _, err := DeriveTenancy(h.channelCtx(ch), out.LoginID, h.repo); !errors.Is(err, ErrNoTenancy) {
		t.Errorf("offboarded identity still derives a tenancy: %v", err)
	}
}
