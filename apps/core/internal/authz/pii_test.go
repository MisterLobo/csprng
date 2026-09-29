package authz

// TKT-127 phase 3/4 hermetic proof: enrollment dual-writes the blind
// index tag onto the ANCHOR row (fail-closed on HMAC error), and the
// phase-4 read switch resolves through tags without touching plaintext
// email.
//
// TKT-141 S2 RE-SCOPE (recorded in the ticket's decision log): the
// C-side enrollment ceremony no longer writes `public.opaque_records`
// at all — a shared verifier keyed by the email/tag is the shared `sub`
// ADR-025:115 forbids, and writing both stores would be the
// dual-authority class :111 bans. The C-side verifier now lives in
// `tenant.ident`, and reading it through the tenant channel is S3
// (security DRI). So in this file:
//
//   - the enrollment-coupled assertions are the ANCHOR's tag/ciphertext
//     dual-write (still this unit's job — the anchor owns blind-index
//     routing, ADR-025 §6), plus the guarantee that NO global verifier
//     is written for a C-side identity;
//   - the phase-4 READ tests are driven by the shared regime that still
//     owns `opaque_records` (B1/ops + the legacy single-scope rows S5
//     splits), seeded directly by seedSharedRegimeBlindTriple.
//
// Harness reuse: newEnrollHarness / seedTenant / testRecordBytes live
// in enrollment_test.go (same package); the failingRecordStore double
// in records_test.go stands in for a store WITHOUT the
// UserIDRecordStore capability.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/csprng/core/internal/db"
	"github.com/google/uuid"
)

// ---------------------------------------------------------------------
// Fakes
// ---------------------------------------------------------------------

// fakeBlindIndexer is the hermetic BlindIndexer: tag is the
// deterministic "test-hmac:<email>" envelope (callers pass the
// already-normalized email — the fake asserts the fold so a
// non-normalized input fails the test, not production). err, when
// non-nil, fails every computation (Transit outage stand-in).
type fakeBlindIndexer struct {
	err error
}

func (f *fakeBlindIndexer) BlindIndexEmailLookup(_ context.Context, email string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	if email == "" || email != NormalizeEmail(email) {
		return "", errors.New("fakeBlindIndexer: input must be normalized")
	}
	return "test-hmac:" + email, nil
}

func fakeTag(email string) string { return "test-hmac:" + NormalizeEmail(email) }

// noTagUserDir is a UserDirectory WITHOUT the UserLookupWriter
// capability (proves the unit fails closed loud instead of
// silently landing a plaintext-only row while dual-write is on).
type noTagUserDir struct {
	inner *InMemoryUserDirectory
}

func (d *noTagUserDir) GetOrCreateUser(ctx context.Context, email string) (User, bool, error) {
	return d.inner.GetOrCreateUser(ctx, email)
}

// noPlaintextRepo fails any plaintext-email resolution: the
// switched resolve path must serve WITHOUT calling it (server
// can match but not read PII). LookupUserIDByBlindIndex promotes
// from the embedded repo.
type noPlaintextRepo struct {
	*InMemoryMembershipRepository
	t *testing.T
}

func (r *noPlaintextRepo) LookupUserIDByEmail(_ context.Context, _ string) (uuid.UUID, error) {
	r.t.Helper()
	r.t.Fatal("switched resolve must not read plaintext email")
	return uuid.Nil, errors.New("unreachable")
}

// legacyRepoStub implements MembershipRepository with a nil
// embedded interface: it satisfies the interface statically but
// lacks the BlindIndexUserResolver capability (proves the
// missing-capability fail-closed branch).
type legacyRepoStub struct {
	MembershipRepository
}

// ---------------------------------------------------------------------
// Read switch flag
// ---------------------------------------------------------------------

func TestPIIReadSwitchOn(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value *string
		want  bool
	}{
		{"unset defaults OFF", nil, false},
		{"empty is OFF", strPtr(""), false},
		{"1 is ON", strPtr("1"), true},
		{"true is OFF (strict)", strPtr("true"), false},
		{"0 is OFF", strPtr("0"), false},
		{"whitespace is OFF", strPtr(" 1 "), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.value == nil {
				t.Setenv(PIIReadSwitchEnv, "")
			} else {
				t.Setenv(PIIReadSwitchEnv, *tc.value)
			}
			// NOTE: unset cannot be distinguished from empty via
			// Setenv; both must read OFF (default-off holds).
			if got := PIIReadSwitchOn(); got != tc.want {
				t.Errorf("PIIReadSwitchOn() = %v, want %v (value %q)", got, tc.want, strVal(tc.value))
			}
		})
	}
}

func strPtr(s string) *string { return &s }

func strVal(s *string) string {
	if s == nil {
		return "<unset>"
	}
	return *s
}

// ---------------------------------------------------------------------
// Dual-write on enrollment
// ---------------------------------------------------------------------

func TestEnrollDualWritePopulatesTags(t *testing.T) {
	h := newEnrollHarness()
	tid, ch := h.seedTenant("acme")
	h.deps.BlindIndex = &fakeBlindIndexer{}

	email := "Customer@Example.com" // mixed case: fold parity pin
	record := testRecordBytes("dual-write")
	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    email,
		Audience: AudienceConsumer,
		AppSlug:  "acme",
		Record:   record,
	})
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	if out.TenantID != tid {
		t.Fatalf("tenant %v, want %v", out.TenantID, tid)
	}

	// ANCHOR row: the routing key (ADR-025 §6) — the tag is filled
	// here, because the anchor owns blind-index routing.
	u, ok := h.dir.Find(email)
	if !ok {
		t.Fatal("anchor row missing")
	}
	if u.Email != NormalizeEmail(email) {
		t.Errorf("plaintext email %q, want folded %q", u.Email, NormalizeEmail(email))
	}
	if u.EmailLookup != fakeTag(email) {
		t.Errorf("email_lookup %q, want %q", u.EmailLookup, fakeTag(email))
	}

	// NO tenant table carries the tag: the S1 pin holds (a per-tenant
	// copy of one HMAC would be a cross-tenant correlator at rest),
	// and the tag never lands anywhere but the anchor.
	if got := h.ident.IdentityCount(ch); got != 1 {
		t.Fatalf("tenant identity count = %d, want 1", got)
	}

	// NO global verifier row for a C-side identity — the tenant
	// `ident` row is the only authority (dual authority is banned).
	if _, err := h.store.GetRecord(h.ctx, fakeTag(email)); !errors.Is(err, ErrRecordNotFound) {
		t.Errorf("global record written for a C-side identity: %v", err)
	}
	if _, err := h.store.GetRecord(h.ctx, NormalizeEmail(email)); !errors.Is(err, ErrRecordNotFound) {
		t.Errorf("global record written for a C-side identity: %v", err)
	}
}

func TestEnrollLegacyNilIndexerOmitsTags(t *testing.T) {
	h := newEnrollHarness()
	_, _ = h.seedTenant("acme")
	// No BlindIndex: legacy plaintext-only anchor rows, byte-identical.
	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    "legacy@example.com",
		Audience: AudienceConsumer,
		AppSlug:  "acme",
		Record:   testRecordBytes("legacy"),
	})
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	u, ok := h.dir.Find(out.Email)
	if !ok {
		t.Fatal("anchor row missing")
	}
	if u.EmailLookup != "" {
		t.Errorf("legacy row must carry no tag, got %q", u.EmailLookup)
	}
	if _, err := h.store.GetRecord(h.ctx, out.Email); !errors.Is(err, ErrRecordNotFound) {
		t.Errorf("no global record may exist for a C-side identity, got %v", err)
	}
}

func TestEnrollBlindIndexFailureAbortsEnrollment(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	h.deps.BlindIndex = &fakeBlindIndexer{err: errors.New("transit down")}

	email := "abort@example.com"
	_, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    email,
		Audience: AudienceConsumer,
		AppSlug:  "acme",
		Record:   testRecordBytes("first"),
	})
	if !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Fatalf("HMAC failure: want ErrEnrollmentUnavailable, got %v", err)
	}
	// Nothing written: no anchor row, no tenant identity.
	if _, ok := h.dir.Find(email); ok {
		t.Fatal("HMAC failure must not create an anchor row")
	}
	if got := h.ident.IdentityCount(ch); got != 0 {
		t.Fatalf("HMAC failure must not materialize a tenant identity, got %d", got)
	}
	// Proof of no partial write: the same email enrolls cleanly
	// afterwards (had anything landed, the resumed ceremony would have
	// to reconcile with it).
	h.deps.BlindIndex = &fakeBlindIndexer{}
	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    email,
		Audience: AudienceConsumer,
		AppSlug:  "acme",
		Record:   testRecordBytes("second-different"),
	})
	if err != nil {
		t.Fatalf("post-abort enroll must succeed, got %v", err)
	}
	if got := h.ident.IdentityCount(ch); got != 1 {
		t.Errorf("post-abort identity count = %d, want 1", got)
	}
	ident, lerr := h.ident.LookupIdentity(h.ctx, ch, out.LoginID)
	if lerr != nil {
		t.Fatalf("post-abort identity unreadable: %v", lerr)
	}
	if string(ident.Roles[0]) != string(RoleConsumer) {
		t.Errorf("post-abort roles = %v, want [c.consumer]", ident.Roles)
	}
}

func TestEnrollDualWriteMissingWriterFailsClosed(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	h.deps.Users = &noTagUserDir{inner: h.dir}
	h.deps.BlindIndex = &fakeBlindIndexer{}

	_, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    "nowriter@example.com",
		Audience: AudienceConsumer,
		AppSlug:  "acme",
		Record:   testRecordBytes("x"),
	})
	if !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Fatalf("missing writer: want ErrEnrollmentUnavailable, got %v", err)
	}
	// The tag fill precedes the ceremony, so no tenant identity may
	// exist (loud partial: the anchor row exists — creation precedes
	// the fill — but no identity/verifier; retry with a capable
	// directory heals it).
	if got := h.ident.IdentityCount(ch); got != 0 {
		t.Errorf("missing writer must not materialize a tenant identity, got %d", got)
	}
}

// ---------------------------------------------------------------------
// Switched resolve path
// ---------------------------------------------------------------------

// seedSharedRegimeBlindTriple stands up the population the phase-4
// blind-index read switch serves after TKT-141 S2: a SHARED identity
// (B1/ops, or a legacy single-scope row that S5 splits) whose verifier
// lives in `public.opaque_records` keyed by the blind-index tag.
//
// It writes the rows directly — anchor row, global record, membership —
// because the C-side enrollment unit no longer writes a global verifier.
// That write is now the tenant ceremony's `ident` row, and the
// channel-scoped READ of it belongs to S3 (ADR-025:109/:111), so the
// phase-4 read tests stay pinned on the regime that still owns the
// global store instead of being deleted.
func seedSharedRegimeBlindTriple(t *testing.T, h *enrollHarness, email string, record []byte) (userID uuid.UUID, tenantID uuid.UUID, tag string) {
	t.Helper()
	ctx := h.ctx
	user, _, err := h.dir.GetOrCreateUser(ctx, NormalizeEmail(email))
	if err != nil {
		t.Fatalf("anchor row: %v", err)
	}
	tag = fakeTag(email)
	if err := h.dir.SetEmailLookup(ctx, user.ID, tag); err != nil {
		t.Fatalf("tag fill: %v", err)
	}
	// The shared-regime membership: exactly ONE active scope, which is
	// what the channel-less derivation serves (a multi-scope shared
	// identity denies — no pick, TKT-141 S2).
	tenantID = uuid.New()
	if err := h.repo.AssignRole(ctx, user.ID, tenantID, RoleConsumer); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
	h.repo.SeedUser(User{ID: user.ID, Email: NormalizeEmail(email)})
	h.repo.SeedUserLookup(user.ID, tag)
	uidCopy := user.ID
	if err := h.store.PutRecord(ctx, OpaqueRecord{Sub: tag, TenantID: &tenantID, UserID: &uidCopy, Record: record}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	return user.ID, tenantID, tag
}

func TestResolveRecordBlindIndexHappyPath(t *testing.T) {
	// AC-172/AC-174, blind-index arm (switch ON): demotion serve-shape.
	// A non-B1 subject resolving through the blind index to a
	// TENANT-MATCHED shared row is served found=false
	// indistinguishably — the C-side/B2 arm is retired (deleted), so
	// the switched path serves the operator row only.
	//
	// (Pre-demotion this test pinned the non-B1 switched serve; the
	// demotion re-points it to the dummy shape. The anti-vacuity
	// control — B1 still served on this arm — is
	// TestResolveRecordBlindIndexB1ServesNilTenantRow below.)
	h := newEnrollHarness()
	_, _ = h.seedTenant("acme")
	email := "login@example.com"
	record := testRecordBytes("login")
	_, _, _ = seedSharedRegimeBlindTriple(t, h, email, record)

	// Wrap the repo so ANY plaintext-email read fails the test:
	// the switched path must match without reading PII.
	repo := &noPlaintextRepo{InMemoryMembershipRepository: h.repo, t: t}
	res, err := ResolveRecordBlindIndex(h.ctx, email, &fakeBlindIndexer{}, h.store, repo)
	if err != nil {
		t.Fatalf("ResolveRecordBlindIndex: %v", err)
	}
	if res.Found || res.Outcome != RecordNotFound || res.IsB1 || res.Tenant != "" || res.Record != nil {
		t.Errorf("demoted switched resolve: want dummy shape, got Found=%v Outcome=%q IsB1=%v Tenant=%q Record=%x",
			res.Found, res.Outcome, res.IsB1, res.Tenant, res.Record)
	}
	// Mixed-case login resolves identically (fold parity on the miss).
	res2, err := ResolveRecordBlindIndex(h.ctx, "LOGIN@example.com", &fakeBlindIndexer{}, h.store, repo)
	if err != nil {
		t.Fatalf("ResolveRecordBlindIndex mixed-case: %v", err)
	}
	if res2.Found || res2.Outcome != RecordNotFound {
		t.Errorf("mixed-case demoted login must miss: Found=%v Outcome=%q", res2.Found, res2.Outcome)
	}
}

func TestResolveRecordBlindIndexB1ServesNilTenantRow(t *testing.T) {
	// AC-172/AC-174, blind-index arm (switch ON): the B1 nil-tenant
	// positive control. The operator arm is RETAINED — a B1 subject
	// still serves its `tenant_id IS NULL` row through the blind
	// index — so a green "always refuses" suite is impossible.
	//
	// FIXTURE PROVENANCE (TKT-192 AC :190's forward invariant, F2
	// clause (e)): the row below is loaded as DEMOTION-ERA DATA, not
	// written. It used to go through PutRecord, which asserted the
	// opposite of the invariant — a forward write of a tenant-less row
	// carrying a `user_id`, the exact shape 000027 exists to erase.
	// A compliant forward write cannot express this test's subject at
	// all: the switched arm resolves rows by `GetRecordsByUserID`, so a
	// `user_id`-NULL row is unreachable on this seam by construction.
	// That is F2's accepted consequence, not a defect — F2 weighed
	// "set user_id on the operator write BECAUSE the operator arm reads
	// by it" and rejected it. So what this test now covers is the
	// honest one: the retained operator arm over the pre-demotion
	// population the erasure deliberately leaves in place (the census
	// records those operator `user_id` values as retained). The gate
	// that forbids producing the shape forward is pinned separately in
	// TestPutRecordRefusesTenantlessRecordCarryingUserID.
	h := newEnrollHarness()
	_, _ = h.seedTenant("acme")
	uid := uuid.New()
	email := "operator@example.com"
	tag := fakeTag(email)
	h.repo.SeedB1Admin(B1Admin{UserID: uid})
	h.repo.SeedUser(User{ID: uid, Email: NormalizeEmail(email)})
	h.repo.SeedUserLookup(uid, tag)
	record := testRecordBytes("b1-blind")
	uidCopy := uid
	if err := h.store.SeedDemotedLegacyRecord(OpaqueRecord{Sub: tag, TenantID: nil, UserID: &uidCopy, Record: record}); err != nil {
		t.Fatalf("SeedDemotedLegacyRecord: %v", err)
	}

	repo := &noPlaintextRepo{InMemoryMembershipRepository: h.repo, t: t}
	res, err := ResolveRecordBlindIndex(h.ctx, email, &fakeBlindIndexer{}, h.store, repo)
	if err != nil {
		t.Fatalf("ResolveRecordBlindIndex: %v", err)
	}
	if !res.Found || res.Outcome != RecordFound || !res.IsB1 {
		t.Fatalf("B1 switched resolve not servable: Found=%v Outcome=%q IsB1=%v", res.Found, res.Outcome, res.IsB1)
	}
	if string(res.Record) != string(record) {
		t.Errorf("record bytes mismatch")
	}
	if res.Tenant != "" {
		t.Errorf("B1 Tenant=%q, want empty", res.Tenant)
	}
}

func TestResolveRecordBlindIndexMissIndistinguishable(t *testing.T) {
	h := newEnrollHarness()
	_, _ = h.seedTenant("acme")
	seedSharedRegimeBlindTriple(t, h, "real@example.com", testRecordBytes("r"))

	// A second harness holds a global RECORD keyed by a tag (with
	// user_id) but NO lookup seed — the tag resolves to nobody. Both
	// cases must read byte-identically (found=false, nil bytes).
	h2 := newEnrollHarness()
	_, _ = h2.seedTenant("acme")
	orphanTag := "test-hmac:orphan-tag@example.com"
	orphanUID := uuid.New()
	orphanTID := uuid.New()
	if err := h2.store.PutRecord(h2.ctx, OpaqueRecord{Sub: orphanTag, TenantID: &orphanTID, UserID: &orphanUID, Record: testRecordBytes("r")}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}

	cases := []struct {
		name  string
		email string
		store OpaqueRecordStore
		repo  MembershipRepository
	}{
		{"unknown email (no tag row)", "ghost@example.com", h.store, h.repo},
		{"record without resolvable tag", "orphan-tag@example.com", h2.store, h2.repo},
	}
	for _, tc := range cases {
		res, err := ResolveRecordBlindIndex(h.ctx, tc.email, &fakeBlindIndexer{}, tc.store, tc.repo)
		if err != nil {
			t.Errorf("%s: error must collapse to found=false, got %v", tc.name, err)
			continue
		}
		if res.Found || res.Outcome != RecordNotFound || res.Record != nil {
			t.Errorf("%s: want indistinguishable miss, got Found=%v Outcome=%q Record=%x",
				tc.name, res.Found, res.Outcome, res.Record)
		}
	}
}

func TestResolveRecordBlindIndexNonEmailDelegatesLegacy(t *testing.T) {
	h := newEnrollHarness()
	sub := uuid.New().String()
	record := testRecordBytes("uuid-legacy")
	if err := h.store.PutRecord(h.ctx, OpaqueRecord{Sub: sub, Record: record}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	// B1 identity so the legacy path serves without memberships.
	uid, err := uuid.Parse(sub)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	h.repo.SeedB1Admin(B1Admin{UserID: uid})
	res, err := ResolveRecordBlindIndex(h.ctx, sub, &fakeBlindIndexer{}, h.store, h.repo)
	if err != nil {
		t.Fatalf("ResolveRecordBlindIndex: %v", err)
	}
	if !res.Found || string(res.Record) != string(record) {
		t.Errorf("non-email sub must delegate to legacy: Found=%v", res.Found)
	}
}

func TestResolveRecordBlindIndexFailClosed(t *testing.T) {
	h := newEnrollHarness()
	_, _ = h.seedTenant("acme")
	seedSharedRegimeBlindTriple(t, h, "ok@example.com", testRecordBytes("r"))

	t.Run("nil indexer", func(t *testing.T) {
		_, err := ResolveRecordBlindIndex(h.ctx, "ok@example.com", nil, h.store, h.repo)
		if !errors.Is(err, ErrRecordStoreUnavailable) {
			t.Errorf("want Unavailable, got %v", err)
		}
	})
	t.Run("hmac error", func(t *testing.T) {
		_, err := ResolveRecordBlindIndex(h.ctx, "ok@example.com",
			&fakeBlindIndexer{err: errors.New("transit down")}, h.store, h.repo)
		if !errors.Is(err, ErrRecordStoreUnavailable) {
			t.Errorf("want Unavailable, got %v", err)
		}
	})
	t.Run("store without user_id capability", func(t *testing.T) {
		// failingRecordStore (records_test.go) implements only
		// GetRecord/PutRecord — the capability assertion must fire
		// before any method call. Seed the tag so resolution
		// reaches the store step.
		_, err := ResolveRecordBlindIndex(h.ctx, "ok@example.com",
			&fakeBlindIndexer{}, &failingRecordStore{}, h.repo)
		if !errors.Is(err, ErrRecordStoreUnavailable) {
			t.Errorf("want Unavailable, got %v", err)
		}
	})
	t.Run("repo without blind-index capability", func(t *testing.T) {
		_, err := ResolveRecordBlindIndex(h.ctx, "ok@example.com",
			&fakeBlindIndexer{}, h.store, &legacyRepoStub{})
		if !errors.Is(err, ErrRecordStoreUnavailable) {
			t.Errorf("want Unavailable, got %v", err)
		}
	})
	t.Run("bad shape", func(t *testing.T) {
		_, err := ResolveRecordBlindIndex(h.ctx, "", &fakeBlindIndexer{}, h.store, h.repo)
		if !errors.Is(err, ErrInvalidSub) {
			t.Errorf("want ErrInvalidSub, got %v", err)
		}
	})
}

func TestResolveRecordBlindIndexAmbiguousTag(t *testing.T) {
	h := newEnrollHarness()
	_, _ = h.seedTenant("acme")
	_, _, tag := seedSharedRegimeBlindTriple(t, h, "one@example.com", testRecordBytes("r"))
	// A second user claims the same tag: corrupt data.
	other := uuid.New()
	h.repo.SeedUser(User{ID: other, Email: "two@example.com"})
	h.repo.SeedUserLookup(other, tag)

	_, err := ResolveRecordBlindIndex(h.ctx, "one@example.com", &fakeBlindIndexer{}, h.store, h.repo)
	if !errors.Is(err, ErrRecordStoreUnavailable) {
		t.Errorf("ambiguous tag must fail closed Unavailable, got %v", err)
	}
	if errors.Is(err, ErrUserNotFound) {
		t.Errorf("ambiguous tag must NOT collapse onto the dummy path")
	}
}

// ---------------------------------------------------------------------
// In-memory seam behavior
// ---------------------------------------------------------------------

func TestInMemoryUserLookupWriter(t *testing.T) {
	d := NewInMemoryUserDirectory()
	ctx := context.Background()
	u, _, err := d.GetOrCreateUser(ctx, "w@example.com")
	if err != nil {
		t.Fatalf("GetOrCreateUser: %v", err)
	}
	if err := d.SetEmailLookup(ctx, u.ID, "tag-1"); err != nil {
		t.Fatalf("SetEmailLookup: %v", err)
	}
	got, ok := d.Find("w@example.com")
	if !ok || got.EmailLookup != "tag-1" {
		t.Errorf("tag not persisted: %+v ok=%v", got, ok)
	}
	// Idempotent rewrite.
	if err := d.SetEmailLookup(ctx, u.ID, "tag-1"); err != nil {
		t.Errorf("rewrite must succeed: %v", err)
	}
	// Fail-closed branches.
	if err := d.SetEmailLookup(ctx, uuid.New(), "tag-x"); err == nil {
		t.Errorf("unknown user must fail")
	}
	if err := d.SetEmailLookup(ctx, u.ID, ""); err == nil {
		t.Errorf("empty tag must fail")
	}
	var nilDir *InMemoryUserDirectory
	if err := nilDir.SetEmailLookup(ctx, u.ID, "tag-1"); !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Errorf("nil dir: want Unavailable, got %v", err)
	}
}

func TestInMemoryBlindIndexLookup(t *testing.T) {
	r := NewInMemoryMembershipRepository()
	uid := uuid.New()
	r.SeedUser(User{ID: uid, Email: "b@example.com"})
	r.SeedUserLookup(uid, "tag-b")
	got, err := r.LookupUserIDByBlindIndex(context.Background(), "tag-b")
	if err != nil || got != uid {
		t.Errorf("lookup = %v, %v; want %v", got, err, uid)
	}
	if _, err := r.LookupUserIDByBlindIndex(context.Background(), "nope"); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("miss: want ErrUserNotFound, got %v", err)
	}
	if _, err := r.LookupUserIDByBlindIndex(context.Background(), ""); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("empty: want ErrUserNotFound, got %v", err)
	}
	// Ambiguity denies fail-closed (never the dummy path).
	other := uuid.New()
	r.SeedUserLookup(other, "tag-b")
	if _, err := r.LookupUserIDByBlindIndex(context.Background(), "tag-b"); err == nil || errors.Is(err, ErrUserNotFound) {
		t.Errorf("ambiguous: want fail-closed non-NotFound, got %v", err)
	}
	// Empty tags never index.
	r.SeedUserLookup(uuid.New(), "")
}

func TestInMemoryGetRecordsByUserID(t *testing.T) {
	s := NewInMemoryOpaqueRecordStore()
	ctx := context.Background()
	uid := uuid.New()
	other := uuid.New()
	tid := uuid.New()
	if err := s.PutRecord(ctx, OpaqueRecord{Sub: "b@example.com", TenantID: &tid, UserID: &uid, Record: []byte("r1")}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	if err := s.PutRecord(ctx, OpaqueRecord{Sub: "a@example.com", TenantID: &tid, UserID: &uid, Record: []byte("r2")}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	if err := s.PutRecord(ctx, OpaqueRecord{Sub: "c@example.com", TenantID: &tid, UserID: &other, Record: []byte("r3")}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	if err := s.PutRecord(ctx, OpaqueRecord{Sub: "plain@example.com", TenantID: &tid, Record: []byte("r4")}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	rows, err := s.GetRecordsByUserID(ctx, uid)
	if err != nil {
		t.Fatalf("GetRecordsByUserID: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("want 2 rows (legacy untagged excluded), got %d", len(rows))
	}
	if rows[0].Sub != "a@example.com" || rows[1].Sub != "b@example.com" {
		t.Errorf("rows must sort by sub deterministically: %q %q", rows[0].Sub, rows[1].Sub)
	}
	// Mutation isolation across the boundary.
	rows[0].Record[0] = 'X'
	again, _ := s.GetRecordsByUserID(ctx, uid)
	if again[0].Record[0] == 'X' {
		t.Errorf("store aliases bytes across the boundary")
	}
	empty, err := s.GetRecordsByUserID(ctx, uuid.New())
	if err != nil || len(empty) != 0 {
		t.Errorf("miss: want empty nil-error, got %v %v", empty, err)
	}
	var nilStore *InMemoryOpaqueRecordStore
	if _, err := nilStore.GetRecordsByUserID(ctx, uid); !errors.Is(err, ErrRecordStoreUnavailable) {
		t.Errorf("nil store: want Unavailable, got %v", err)
	}
}

// ---------------------------------------------------------------------
// Mapping carries the new fields
// ---------------------------------------------------------------------

func TestRecordMappingCarriesUserID(t *testing.T) {
	tid := uuid.New()
	uid := uuid.New()
	back, err := recordToDomain(recordFromDomain(OpaqueRecord{
		Sub: "s", TenantID: &tid, UserID: &uid, Record: []byte("r"),
	}))
	if err != nil {
		t.Fatalf("recordToDomain: %v", err)
	}
	if back.UserID == nil || *back.UserID != uid {
		t.Errorf("user_id lost across mapping: %v", back.UserID)
	}
	// Nil stays nil (pre-dual-write rows).
	back2, err := recordToDomain(recordFromDomain(OpaqueRecord{Sub: "s", Record: []byte("r")}))
	if err != nil {
		t.Fatalf("recordToDomain: %v", err)
	}
	if back2.UserID != nil {
		t.Errorf("nil user_id must stay nil, got %v", back2.UserID)
	}
}

func TestUserMappingCarriesLookup(t *testing.T) {
	back := userToDomain(userFromDomain(User{ID: uuid.New(), Email: "e", EmailLookup: "tag"}))
	if back.EmailLookup != "tag" {
		t.Errorf("lookup lost across mapping: %q", back.EmailLookup)
	}
	empty := userToDomain(userFromDomain(User{ID: uuid.New(), Email: "e"}))
	if empty.EmailLookup != "" {
		t.Errorf("empty lookup must stay empty, got %q", empty.EmailLookup)
	}
}

// ---------------------------------------------------------------------
// Bun SQL shapes (DB-free, fake driver)
// ---------------------------------------------------------------------

func TestBunRecordUserIDSQLShapes(t *testing.T) {
	db := newFakeBunDB(t)
	render := func(raw string, args ...any) string {
		buf, err := db.NewRaw(raw, args...).AppendQuery(db.QueryGen(), nil)
		if err != nil {
			t.Fatalf("AppendQuery: %v", err)
		}
		return strings.ToLower(string(buf))
	}
	sel := render(selectOpaqueRecordSQL, "sub_01")
	for _, want := range []string{"user_id"} {
		if !strings.Contains(sel, want) {
			t.Errorf("select SQL missing %q:\n%s", want, sel)
		}
	}
	uid := uuid.New()
	up := render(upsertOpaqueRecordSQL, "sub_01", uuid.New(), uid, []byte("rec"))
	for _, want := range []string{
		"user_id",
		"coalesce(excluded.user_id", // legacy writes never clear a populated FK
		"returning sub, tenant_id, user_id, record",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("upsert SQL missing %q:\n%s", want, up)
		}
	}
	byUser := render(selectOpaqueRecordsByUserSQL, uid)
	for _, want := range []string{"where user_id = ", "order by sub"} {
		if !strings.Contains(byUser, want) {
			t.Errorf("by-user SQL missing %q:\n%s", want, byUser)
		}
	}
}

func TestBunBlindIndexLookupSQLShape(t *testing.T) {
	db := newFakeBunDB(t)
	buf, err := db.NewRaw(selectUserIDByBlindIndexSQL, "tag").AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	got := strings.ToLower(string(buf))
	for _, want := range []string{"from public.users", "email_lookup = "} {
		if !strings.Contains(got, want) {
			t.Errorf("blind-index lookup SQL missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "lower(") {
		t.Errorf("tag comparison must be byte-exact (no fold):\n%s", got)
	}
}

func TestBunUpdateUserLookupSQLShape(t *testing.T) {
	db := newFakeBunDB(t)
	buf, err := db.NewRaw(updateUserLookupSQL, "tag", uuid.New()).AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	got := strings.ToLower(string(buf))
	for _, want := range []string{"update public.users", "set email_lookup = "} {
		if !strings.Contains(got, want) {
			t.Errorf("tag-fill SQL missing %q:\n%s", want, got)
		}
	}
}

func TestBunUserDirectorySetEmailLookup(t *testing.T) {
	ctx := context.Background()
	broken := &BunUserDirectory{DB: nil}
	if err := broken.SetEmailLookup(ctx, uuid.New(), "tag"); err == nil {
		t.Errorf("nil DB: want fail-closed error, got nil")
	}
	d := NewBunUserDirectory(newFakeBunDB(t))
	if err := d.SetEmailLookup(ctx, uuid.Nil, "tag"); err == nil {
		t.Errorf("nil user id: want error, got nil")
	}
	if err := d.SetEmailLookup(ctx, uuid.New(), ""); err == nil {
		t.Errorf("empty tag: want error, got nil")
	}
	// Fake-driver Exec succeeds — the statement shape is valid.
	if err := d.SetEmailLookup(ctx, uuid.New(), "tag-1"); err != nil {
		t.Errorf("fake exec: want nil, got %v", err)
	}
}

func TestBunBlindIndexLookupMiss(t *testing.T) {
	r := &BunMembershipRepository{DB: newFakeBunDB(t)}
	if _, err := r.LookupUserIDByBlindIndex(context.Background(), "tag"); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("empty fake: want ErrUserNotFound, got %v", err)
	}
	broken := &BunMembershipRepository{DB: nil}
	if _, err := broken.LookupUserIDByBlindIndex(context.Background(), "tag"); err == nil {
		t.Errorf("nil DB: want error, got nil")
	}
	var nilRepo *BunMembershipRepository
	if _, err := nilRepo.LookupUserIDByBlindIndex(context.Background(), "tag"); err == nil {
		t.Errorf("nil repo: want error, got nil")
	}
}

func TestBunGetRecordsByUserIDMiss(t *testing.T) {
	r := NewBunOpaqueRecordRepository(newFakeBunDB(t))
	ctx := db.WithTenantContext(context.Background(), uuid.New(), false)
	rows, err := r.GetRecordsByUserID(ctx, uuid.New())
	if err != nil || len(rows) != 0 {
		t.Errorf("empty fake: want empty nil-error, got %v %v", rows, err)
	}
	if _, err := r.GetRecordsByUserID(context.Background(), uuid.Nil); err == nil {
		t.Errorf("nil uid: want error, got nil")
	}
	var nilRepo *BunOpaqueRecordRepository
	if _, err := nilRepo.GetRecordsByUserID(context.Background(), uuid.New()); !errors.Is(err, ErrRecordStoreUnavailable) {
		t.Errorf("nil repo: want Unavailable, got %v", err)
	}
}
