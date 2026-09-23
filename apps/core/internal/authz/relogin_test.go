package authz

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TKT-161 repro + regression: login → JWT expiry → re-login must succeed.
//
// Reported sequence: an existing user logs in OK, one InterimAccessTTL
// passes (their JWT expires), they log in again with the same credential,
// and the second login denies with the generic AUTH FAILED. A brand-new
// user logging in at the same time succeeds, so the discriminator looks
// like new-vs-existing rather than time itself.
//
// This test encodes that sequence at the Core exchange seam with a
// fakeable clock and production-shaped shared state (one SeenJTIs
// tracker + one Denylist across both logins, fresh Signal assertion
// per login like Signal's issue() mints):
//  1. enroll an existing user (real Enroll unit, consumer path),
//  2. login 1 at t0 (fresh HMAC assertion → validate → jti track → mint),
//  3. advance the clock past InterimAccessTTL; the first JWT must now
//     read expired (proves the clock actually moved past the lifetime),
//  4. login 2 at t1 with a FRESH assertion for the same user → must mint,
//  5. control: enroll + login a brand-new user at t1 → must mint.
//
// The login-2 step mirrors AuthGRPCServer.ExchangeAssertion's order
// (ValidateAssertionBytes → Seen.CheckAndTrack → MintForAssertion) so a
// denial here is evidence about the handler path, not a parallel
// discipline. Denials stay generic-typed (ErrInvalidAssertion /
// ErrNoTenancy-derived); the test asserts only success vs typed denial,
// never secret-adjacent values.

// tkt161Clock is the fakeable time source shared by every config in the
// repro: exchange validation, minting, jti tracking, and the denylist
// all read it, so advancing it moves the whole exchange forward at once
// (no wall-clock sleeps; InterimAccessTTL stays the prod value).
type tkt161Clock struct {
	now time.Time
}

func (c *tkt161Clock) Now() time.Time { return c.now }

// tkt161EnrollConsumer enrolls email through the real enrollment unit on
// the consumer path (slug → tid, c.consumer membership, email-keyed
// OPAQUE record). It returns the tenant the unit resolved.
func tkt161EnrollConsumer(t *testing.T, ctx context.Context, users *InMemoryUserDirectory, members *InMemoryMembershipRepository, records *InMemoryOpaqueRecordStore, tenants *InMemoryTenantDirectory, email string, record []byte) uuid.UUID {
	t.Helper()
	out, err := Enroll(ctx, EnrollmentDeps{
		Users:   users,
		Members: members,
		Records: records,
		Tenants: tenants,
	}, EnrollmentRequest{
		Email:    email,
		Audience: AudienceConsumer,
		AppSlug:  "acme",
		Record:   record,
	})
	if err != nil {
		t.Fatalf("Enroll(%q): %v", email, err)
	}
	// Bridge the two hermetic fakes: Enroll writes the user row through
	// the UserDirectory, while the exchange resolves email→UUID through
	// the MembershipRepository. Production Bun impls converge on the one
	// public.users table; here the repo's email index is seeded with the
	// enrolled ID to mirror that shared-table reality.
	members.SeedUser(User{ID: out.UserID, Email: email})
	return out.TenantID
}

// tkt161Login runs one login through the handler-ordered exchange steps:
// validate the fresh Signal assertion, consume its jti once, derive
// tenancy server-side, and mint. It returns the minted token.
func tkt161Login(t *testing.T, ctx context.Context, ex ExchangeConfig, mint MintConfig, seen *SeenJTIs, repo MembershipRepository, sub string, now time.Time) string {
	t.Helper()
	raw, err := MintSignalEnvelope(SignalEnvelopeParams{
		Sub:      sub,
		Issuer:   envelopeTestIssuer,
		Audience: envelopeTestAudience,
		Key:      []byte(envelopeTestHMAC),
		Iat:      uint64(now.Unix()),
		Exp:      uint64(now.Add(300 * time.Second).Unix()),
	})
	if err != nil {
		t.Fatalf("MintSignalEnvelope: %v", err)
	}
	a, err := ValidateAssertionBytes(raw, ex)
	if err != nil {
		t.Fatalf("login ValidateAssertionBytes(%q): %v", sub, err)
	}
	if err := seen.CheckAndTrack(a.JTI, a.Expiry); err != nil {
		t.Fatalf("login CheckAndTrack(%q): %v", sub, err)
	}
	token, _, err := MintForAssertion(ctx, a, mint, repo)
	if err != nil {
		t.Fatalf("login MintForAssertion(%q): %v", sub, err)
	}
	if token == "" {
		t.Fatalf("login MintForAssertion(%q) returned empty token", sub)
	}
	return token
}

func TestReloginAfterExpirySucceeds(t *testing.T) {
	ctx := context.Background()
	clock := &tkt161Clock{now: time.Now().UTC().Truncate(time.Second)}

	users := NewInMemoryUserDirectory()
	members := NewInMemoryMembershipRepository()
	records := NewInMemoryOpaqueRecordStore()
	tenants := NewInMemoryTenantDirectory()
	tenantID := uuid.New()
	tenants.SeedTenant("acme", tenantID, true)

	ex := envelopeTestConfig()
	ex.Now = clock.Now
	mint := MintConfig{
		Issuer:   testMintCoreIssuer,
		Audience: testMintCoreAudience,
		Kid:      testMintCoreKid,
		Secret:   []byte(testMintCoreSecret),
		TTL:      InterimAccessTTL,
		Now:      clock.Now,
	}
	validate := ValidateConfig{
		ExpectedAudience: testMintCoreAudience,
		ExpectedIssuer:   testMintCoreIssuer,
		KeyFunc:          KeyFuncForSecrets(map[string][]byte{testMintCoreKid: []byte(testMintCoreSecret)}),
		Now:              clock.Now,
	}
	seen := NewSeenJTIs()
	seen.now = clock.Now
	denied := NewDenylist()
	denied.now = clock.Now

	// 1. Existing user enrolls (consumer path) and logs in at t0.
	const email = "relogin@example.com"
	tkt161EnrollConsumer(t, ctx, users, members, records, tenants, email, []byte("opaque-record-bytes-tkt161"))
	token1 := tkt161Login(t, ctx, ex, mint, seen, members, email, clock.now)
	if _, err := ValidateClaims(token1, validate); err != nil {
		t.Fatalf("login 1 token does not validate at t0: %v", err)
	}
	if denied.IsRevoked(token1) {
		t.Fatalf("login 1 token reads revoked before any revoke")
	}

	// 2. One access lifetime passes: the first JWT must now read expired
	// (proves the forced expiry actually models the report).
	clock.now = clock.now.Add(InterimAccessTTL).Add(time.Second)
	if _, err := ValidateClaims(token1, validate); !errors.Is(err, errExpired) {
		t.Fatalf("login 1 token after TTL: want expired, got %v", err)
	}

	// 3. THE REPORTED FAILURE: the same existing user logs in again with
	// a fresh assertion after expiry. Must mint.
	token2 := tkt161Login(t, ctx, ex, mint, seen, members, email, clock.now)
	if _, err := ValidateClaims(token2, validate); err != nil {
		t.Fatalf("login 2 token does not validate at t1: %v", err)
	}

	// 4. New-user control at the same instant: enroll + login must mint.
	tokenNew := tkt161Login(t, ctx, ex, mint, seen, members, func() string {
		const newEmail = "brandnew@example.com"
		tkt161EnrollConsumer(t, ctx, users, members, records, tenants, newEmail, []byte("opaque-record-bytes-tkt161-new"))
		return newEmail
	}(), clock.now)
	if _, err := ValidateClaims(tokenNew, validate); err != nil {
		t.Fatalf("new-user control token does not validate at t1: %v", err)
	}

	// 5. Record still resolves for the existing user after expiry (the
	// Signal-side fetch equivalent: sub→tenant→record time-invariant).
	res, err := ResolveRecord(ctx, email, records, members)
	if err != nil {
		t.Fatalf("ResolveRecord after expiry: %v", err)
	}
	if !res.Found {
		t.Fatalf("ResolveRecord after expiry: found=false for the existing user")
	}
}
