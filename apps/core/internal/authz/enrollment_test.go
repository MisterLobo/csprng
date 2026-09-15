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
// ---------------------------------------------------------------------

type enrollHarness struct {
	ctx     context.Context
	now     time.Time
	dir     *InMemoryUserDirectory
	repo    *InMemoryMembershipRepository
	store   *InMemoryOpaqueRecordStore
	tenants *InMemoryTenantDirectory
	invites *InMemoryInviteDirectory
	idem    *InMemoryEnrollmentIdempotency
	deps    EnrollmentDeps
}

func newEnrollHarness() *enrollHarness {
	now := time.Date(2026, time.September, 15, 12, 0, 0, 0, time.UTC)
	h := &enrollHarness{
		ctx:     context.Background(),
		now:     now,
		dir:     NewInMemoryUserDirectory(),
		repo:    NewInMemoryMembershipRepository(),
		store:   NewInMemoryOpaqueRecordStore(),
		tenants: NewInMemoryTenantDirectory(),
		invites: NewInMemoryInviteDirectory(),
		idem:    NewInMemoryEnrollmentIdempotency(),
	}
	h.dir.Now = func() time.Time { return h.now }
	h.deps = EnrollmentDeps{
		Users:       h.dir,
		Members:     h.repo,
		Records:     h.store,
		Tenants:     h.tenants,
		Invites:     h.invites,
		Idempotency: h.idem,
		Now:         func() time.Time { return h.now },
	}
	return h
}

// seedTenant registers an active slug → tid.
func (h *enrollHarness) seedTenant(slug string) uuid.UUID {
	tid := uuid.New()
	h.tenants.SeedTenant(slug, tid, true)
	return tid
}

// seedInvite registers a tenant-attach invite and returns its token.
// Invites are B2-admin-issued and always tenant-attaching — the
// only invite shape enrollment resolves.
func (h *enrollHarness) seedInvite(tid uuid.UUID, role Role, email string, ttl time.Duration) string {
	token := "test-token-" + uuid.NewString()
	h.invites.SeedInvite(token, InviteEntitlement{
		TenantID: tid,
		Role:     role,
		Email:    email,
	}, h.now.Add(ttl))
	return token
}

// bindRepoUser mirrors the new user row into the membership repo's
// email index so DeriveTenancy/ResolveRecord (the login path) can
// resolve it. Production needs no such step: the Bun directory and
// the Bun repository read the same public.users table — the two
// indexes converge on one row.
func (h *enrollHarness) bindRepoUser(t *testing.T, uid uuid.UUID, email string) {
	t.Helper()
	h.repo.SeedUser(User{ID: uid, Email: email})
}

func testRecordBytes(tag string) []byte {
	return []byte("opaque-envelope-fixture-" + tag)
}

// requireTriple asserts the full triple: users row (directory),
// active membership (repository), and servable record (resolve path).
func (h *enrollHarness) requireTriple(t *testing.T, out *EnrollmentOutcome, record []byte) {
	t.Helper()
	if _, ok := h.dir.Find(out.Email); !ok {
		t.Fatalf("users row missing for %q", out.Email)
	}
	if _, err := h.repo.GetMembership(h.ctx, out.UserID, out.TenantID, out.Role); err != nil {
		t.Fatalf("membership (%s, %s) missing: %v", out.TenantID, out.Role, err)
	}
	h.bindRepoUser(t, out.UserID, out.Email)
	res, err := ResolveRecord(h.ctx, out.Email, h.store, h.repo)
	if err != nil {
		t.Fatalf("ResolveRecord: %v", err)
	}
	if !res.Found || res.Outcome != RecordFound {
		t.Fatalf("record not servable: Found=%v Outcome=%q", res.Found, res.Outcome)
	}
	if string(res.Record) != string(record) {
		t.Fatalf("record bytes mismatch")
	}
	if res.Tenant != out.TenantID.String() {
		t.Fatalf("record tenant %q, want %q", res.Tenant, out.TenantID)
	}
}

// ---------------------------------------------------------------------
// AC: consumer signup via app slug yields triple; login succeeds after.
// ---------------------------------------------------------------------

func TestEnrollConsumerHappyPath(t *testing.T) {
	h := newEnrollHarness()
	tid := h.seedTenant("acme")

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
	h.requireTriple(t, out, record)

	// Login succeeds immediately after: tenancy derives the resolved
	// tid with the consumer role (what the minter will put in the
	// token), and the record serves under it.
	h.bindRepoUser(t, out.UserID, out.Email)
	tenantID, roles, err := DeriveTenancy(h.ctx, out.Email, h.repo)
	if err != nil {
		t.Fatalf("DeriveTenancy: %v", err)
	}
	if tenantID != tid.String() || len(roles) != 1 || roles[0] != string(RoleConsumer) {
		t.Errorf("tenancy=(%q,%v), want (%q,[c.consumer])", tenantID, roles, tid)
	}
}

// ---------------------------------------------------------------------
// AC: independent signup yields ind_ scope + individual shape + record.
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
	h.requireTriple(t, out, record)

	// Servable under the scope: DeriveTenancy picks the single
	// membership deterministically (lexicographic pick over one row).
	h.bindRepoUser(t, out.UserID, out.Email)
	tenantID, roles, err := DeriveTenancy(h.ctx, out.Email, h.repo)
	if err != nil {
		t.Fatalf("DeriveTenancy: %v", err)
	}
	if tenantID != sc.ScopeID.String() || len(roles) != 1 || roles[0] != string(RoleIndependent) {
		t.Errorf("tenancy=(%q,%v), want scope + [c.independent]", tenantID, roles)
	}
}

// Independent scopes are deterministic per user (retry converges) and
// disjoint per user (no shared scope).
func TestIndependentScopeDeterministicPerUser(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	if got := scopeForUser(a); got != scopeForUser(a) {
		t.Errorf("scope not deterministic: %+v", got)
	}
	if scopeForUser(a).ScopeID == scopeForUser(b).ScopeID {
		t.Errorf("two users share one scope id")
	}
	if scopeForUser(a).ProviderID == scopeForUser(b).ProviderID {
		t.Errorf("two users share one provider id")
	}
}

// Independent enrollment is self-serve only: a token presented on
// this path is IGNORED, never consumed (same wrong-path rule as the
// consumer path — the capability stays valid for its real
// tenant-attach use).
func TestEnrollIndependentIgnoresToken(t *testing.T) {
	h := newEnrollHarness()
	tid := h.seedTenant("acme")
	token := h.seedInvite(tid, RoleProvider, "provider@example.com", 24*time.Hour)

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
	h.requireTriple(t, out, record)

	// Capability unburned: its bound owner can still consume it on
	// the org path.
	if _, ok := h.invites.ConsumedBy(token); ok {
		t.Errorf("independent path consumed the invite token")
	}
	orgOut, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:       "provider@example.com",
		Audience:    AudienceOrgProvider,
		InviteToken: token,
		Record:      testRecordBytes("ind-token-reuse"),
	})
	if err != nil {
		t.Fatalf("token reuse on org path: %v", err)
	}
	if orgOut.TenantID != tid || orgOut.Role != RoleProvider {
		t.Errorf("reused token misbound: %+v", orgOut)
	}
}

// Self-serve scopes are per-user, never shared: the scope derives
// from the enrolled user's id (not a constant), so two Independents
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
	h.seedTenant("acme")

	_, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    "provider@example.com",
		Audience: AudienceOrgProvider,
		Record:   testRecordBytes("org-none"),
	})
	if !errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("want denied, got %v", err)
	}
	// Nothing written: no users row (pre-token denial precedes user
	// creation), no memberships, no record.
	if h.dir.Count() != 0 {
		t.Errorf("users rows written on denied enrollment")
	}
	if _, err := h.store.GetRecord(h.ctx, "provider@example.com"); !errors.Is(err, ErrRecordNotFound) {
		t.Errorf("record written on denied enrollment: %v", err)
	}
}

func TestEnrollOrgProviderValidToken(t *testing.T) {
	h := newEnrollHarness()
	tid := h.seedTenant("acme")
	token := h.seedInvite(tid, RoleProvider, "provider@example.com", 24*time.Hour)

	record := testRecordBytes("org-valid")
	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:       "Provider@Example.com",
		Audience:    AudienceOrgProvider,
		InviteToken: token,
		Record:      record,
	})
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	// Role is the SERVER-STORED invite role, and the email is the
	// normalized fold — neither came from the client as authority.
	if out.Role != RoleProvider {
		t.Errorf("Role=%q, want the invite row's c.provider", out.Role)
	}
	if out.Email != "provider@example.com" || out.TenantID != tid {
		t.Errorf("bad outcome binding: %+v", out)
	}
	h.requireTriple(t, out, record)

	if by, ok := h.invites.ConsumedBy(token); !ok || by == nil || *by != out.UserID {
		t.Errorf("token not consumed by the enrollee")
	}
}

func TestEnrollOrgProviderBadTokensDenied(t *testing.T) {
	h := newEnrollHarness()
	tid := h.seedTenant("acme")
	valid := h.seedInvite(tid, RoleProvider, "bound@example.com", 24*time.Hour)
	expired := h.seedInvite(tid, RoleProvider, "old@example.com", -time.Hour)
	b1token := h.seedInvite(tid, RoleB1PlatformAdmin, "root@example.com", 24*time.Hour)
	badRole := "test-bad-role-" + uuid.NewString()
	h.invites.SeedInvite(badRole, InviteEntitlement{
		TenantID: tid,
		Role:     Role("no.such.role"),
		Email:    "weird@example.com",
	}, h.now.Add(24*time.Hour))
	consumed := h.seedInvite(tid, RoleProvider, "first@example.com", 24*time.Hour)

	// Burn `consumed` with its rightful owner first.
	if _, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "first@example.com", Audience: AudienceOrgProvider,
		InviteToken: consumed, Record: testRecordBytes("first"),
	}); err != nil {
		t.Fatalf("setup enroll: %v", err)
	}

	cases := map[string]EnrollmentRequest{
		"unknown token": {
			Email: "x1@example.com", Audience: AudienceOrgProvider,
			InviteToken: "no-such-token", Record: testRecordBytes("x1"),
		},
		"expired token": {
			Email: "old@example.com", Audience: AudienceOrgProvider,
			InviteToken: expired, Record: testRecordBytes("old"),
		},
		"consumed by other": {
			Email: "second@example.com", Audience: AudienceOrgProvider,
			InviteToken: consumed, Record: testRecordBytes("second"),
		},
		"email mismatch": {
			Email: "intruder@example.com", Audience: AudienceOrgProvider,
			InviteToken: valid, Record: testRecordBytes("intruder"),
		},
		"b1 role smuggled via invite": {
			Email: "root@example.com", Audience: AudienceOrgProvider,
			InviteToken: b1token, Record: testRecordBytes("root"),
		},
		"unknown role in invite": {
			Email: "weird@example.com", Audience: AudienceOrgProvider,
			InviteToken: badRole, Record: testRecordBytes("weird"),
		},
	}
	for name, req := range cases {
		if _, err := Enroll(h.ctx, h.deps, req); !errors.Is(err, ErrEnrollmentDenied) {
			t.Errorf("%s: want denied, got %v", name, err)
		}
		// Denied attempts attach NOWHERE: no membership, no record.
		// (The inert user row may exist — identity without
		// membership/record denies at login by default.)
		if u, ok := h.dir.Find(req.Email); ok {
			if ms, _ := h.repo.GetMemberships(h.ctx, u.ID); len(ms) != 0 {
				t.Errorf("%s: membership written on denial", name)
			}
		}
		if _, err := h.store.GetRecord(h.ctx, NormalizeEmail(req.Email)); !errors.Is(err, ErrRecordNotFound) {
			t.Errorf("%s: record written on denial", name)
		}
	}
}

// ---------------------------------------------------------------------
// AC: unknown/inactive slug denied indistinguishably.
// ---------------------------------------------------------------------

func TestEnrollUnknownVsInactiveSlugIndistinguishable(t *testing.T) {
	h := newEnrollHarness()
	activeTID := h.seedTenant("acme")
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
	// Consumer denials precede user creation: nothing written.
	if h.dir.Count() != 0 {
		t.Errorf("users rows written on slug denial")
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
// AC: enrollment/login key parity, mixed-case round-trip.
// ---------------------------------------------------------------------

func TestEnrollLoginKeyParityMixedCase(t *testing.T) {
	h := newEnrollHarness()
	h.seedTenant("acme")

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
		t.Fatalf("stored email %q, want normalized fold", out.Email)
	}
	h.requireTriple(t, out, record)

	// Every case/whitespace variant of the login sub serves the same
	// record: the fold agrees on both sides.
	h.bindRepoUser(t, out.UserID, out.Email)
	for _, sub := range []string{
		"alice@example.com",
		"ALICE@EXAMPLE.COM",
		" alice@example.com ",
		"Alice@Example.Com",
	} {
		res, err := ResolveRecord(h.ctx, sub, h.store, h.repo)
		if err != nil {
			t.Fatalf("ResolveRecord(%q): %v", sub, err)
		}
		if !res.Found || string(res.Record) != string(record) {
			t.Errorf("ResolveRecord(%q): Found=%v, want the enrolled record", sub, res.Found)
		}
	}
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
	if res, err := ResolveRecord(ctx, "CamelCaseNoAt", store, repo); err != nil || !res.Found {
		t.Errorf("exact-case @-free lookup: Found=%v err=%v, want found", res.Found, err)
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
	h.seedTenant("acme")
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
	if second.UserID != first.UserID || second.TenantID != first.TenantID || second.Role != first.Role {
		t.Errorf("replay outcome diverges: %+v vs %+v", second, first)
	}
	if h.dir.Count() != 1 {
		t.Errorf("replay duplicated the users row")
	}
	h.requireTriple(t, second, req.Record)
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

// Partial failure (record write lost) resumes on retry: identity +
// membership await the credential, and no orphan credential exists
// meanwhile (the TKT-101 class stays unrepresentable).
type failOnceRecordStore struct {
	inner OpaqueRecordStore
	fail  bool
}

func (s *failOnceRecordStore) GetRecord(ctx context.Context, sub string) (OpaqueRecord, error) {
	return s.inner.GetRecord(ctx, sub)
}

func (s *failOnceRecordStore) PutRecord(ctx context.Context, rec OpaqueRecord) error {
	if s.fail {
		return errors.New("simulated record outage")
	}
	return s.inner.PutRecord(ctx, rec)
}

func TestEnrollPartialFailureResumes(t *testing.T) {
	h := newEnrollHarness()
	h.seedTenant("acme")
	flaky := &failOnceRecordStore{inner: h.store, fail: true}
	h.deps.Records = flaky

	req := EnrollmentRequest{
		Email: "partial@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: testRecordBytes("partial"),
	}
	if _, err := Enroll(h.ctx, h.deps, req); !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Fatalf("want unavailable on record outage, got %v", err)
	}
	// Meanwhile: identity + membership exist, credential does not —
	// login denies (no orphan credential), retry heals.
	u, ok := h.dir.Find("partial@example.com")
	if !ok {
		t.Fatalf("users row missing after partial")
	}
	if _, err := h.repo.GetMembership(h.ctx, u.ID, mustTenant(h, "acme"), RoleConsumer); err != nil {
		t.Fatalf("membership missing after partial: %v", err)
	}
	if _, err := h.store.GetRecord(h.ctx, "partial@example.com"); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("record should be absent after partial: %v", err)
	}

	flaky.fail = false
	out, err := Enroll(h.ctx, h.deps, req)
	if err != nil {
		t.Fatalf("resume Enroll: %v", err)
	}
	if out.Created {
		t.Errorf("resume reports Created=true for a pre-existing user")
	}
	h.requireTriple(t, out, req.Record)
}

func mustTenant(h *enrollHarness, slug string) uuid.UUID {
	tid, err := h.tenants.ResolveTenant(h.ctx, slug)
	if err != nil {
		panic(err)
	}
	return tid
}

// Established triples resist clobber: same email + different bytes
// denies and the original record survives.
func TestEnrollClobberAttemptDenied(t *testing.T) {
	h := newEnrollHarness()
	h.seedTenant("acme")
	original := testRecordBytes("original")
	if _, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "victim@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: original,
	}); err != nil {
		t.Fatalf("setup enroll: %v", err)
	}
	_, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "victim@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: testRecordBytes("forged"),
	})
	if !errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("clobber: want denied, got %v", err)
	}
	got, err := h.store.GetRecord(h.ctx, "victim@example.com")
	if err != nil || string(got.Record) != string(original) {
		t.Errorf("original record disturbed: %v", err)
	}
}

// Established identities cannot be cross-attached into another scope
// by re-enrolling the email.
func TestEnrollCrossTenantAttachDenied(t *testing.T) {
	h := newEnrollHarness()
	tidA := h.seedTenant("tenant-a")
	h.seedTenant("tenant-b")
	if _, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "member@example.com", Audience: AudienceConsumer,
		AppSlug: "tenant-a", Record: testRecordBytes("member"),
	}); err != nil {
		t.Fatalf("setup enroll: %v", err)
	}
	_, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "member@example.com", Audience: AudienceConsumer,
		AppSlug: "tenant-b", Record: testRecordBytes("member"),
	})
	if !errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("cross-attach: want denied, got %v", err)
	}
	u, _ := h.dir.Find("member@example.com")
	ms, err := h.repo.GetMemberships(h.ctx, u.ID)
	if err != nil || len(ms) != 1 || ms[0].TenantID != tidA {
		t.Errorf("memberships disturbed: %+v %v", ms, err)
	}
}

// Consumer path never burns a capability presented on the wrong path:
// the token stays valid for its real use.
func TestEnrollConsumerIgnoresToken(t *testing.T) {
	h := newEnrollHarness()
	tid := h.seedTenant("acme")
	token := h.seedInvite(tid, RoleProvider, "provider2@example.com", 24*time.Hour)

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "consumer2@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", InviteToken: token, Record: testRecordBytes("c2"),
	})
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	if out.Role != RoleConsumer || out.TenantID != tid {
		t.Errorf("consumer outcome diverted by token: %+v", out)
	}
	if _, ok := h.invites.ConsumedBy(token); ok {
		t.Errorf("consumer path consumed the invite token")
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

// Revoked-then-re-enroll currently resumes (KNOWN residual, reasoned
// in Enroll's doc comment): GetMembership collapses revoked→
// not-found by TKT-052's anti-oracle design, so the unit cannot tell
// revocation from absence. Pinned so the behavior change lands
// deliberately with TKT-103's status model — not by accident.
func TestEnrollRevokedReadsAsInertKnownResidual(t *testing.T) {
	h := newEnrollHarness()
	h.seedTenant("acme")
	req := EnrollmentRequest{
		Email: "revoked@example.com", Audience: AudienceConsumer,
		AppSlug: "acme", Record: testRecordBytes("revoked"),
	}
	out, err := Enroll(h.ctx, h.deps, req)
	if err != nil {
		t.Fatalf("setup enroll: %v", err)
	}
	if err := h.repo.RevokeRole(h.ctx, out.UserID, out.TenantID, RoleConsumer); err != nil {
		t.Fatalf("RevokeRole: %v", err)
	}
	resumed, err := Enroll(h.ctx, h.deps, req)
	if err != nil {
		t.Fatalf("re-enroll after revoke: %v (residual documents resume)", err)
	}
	if _, err := h.repo.GetMembership(h.ctx, out.UserID, out.TenantID, RoleConsumer); err != nil {
		t.Errorf("membership not re-activated: %v", err)
	}
	_ = resumed
}
