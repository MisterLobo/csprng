package authz

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Email-identity → UUID-subject resolution tests (TKT-100).
//
// Hermetic: every test runs against the in-memory membership
// repository and record store, plus the fake-driver *bun.DB for
// the SQL-shape probes. No live Postgres.
//
// Vocabulary under test (TKT-070 frozen, preserved): exchange
// denials stay ErrNoTenancy-derived (handlers map them onto the
// single generic denial), record misses stay found=false, and no
// new wire string appears anywhere in this file's assertions.

// ---------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------

// seedEmailIdentity seeds a user row (email), one active membership,
// and an email-keyed OPAQUE record bound to the derived tenant —
// the post-fix enrollment shape when membership precedes enrollment
// (invite/B1 flows). Returns store, repo, user UUID, tenant, record.
func seedEmailIdentity(t *testing.T, email string, role Role) (*InMemoryOpaqueRecordStore, *InMemoryMembershipRepository, uuid.UUID, uuid.UUID, []byte) {
	t.Helper()
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()
	repo := NewInMemoryMembershipRepository()
	repo.SeedUser(User{ID: user, Email: email})
	if err := repo.AssignRole(ctx, user, tenant, role); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
	store := NewInMemoryOpaqueRecordStore()
	record := []byte("opaque-record-bytes-email-fixture-" + user.String()[:8])
	if err := store.PutRecord(ctx, OpaqueRecord{Sub: email, TenantID: &tenant, Record: record}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	return store, repo, user, tenant, record
}

// ---------------------------------------------------------------------
// Normalization rule
// ---------------------------------------------------------------------

// TestNormalizeEmailRule pins the TKT-100 normalization contract:
// trim surrounding whitespace, lowercase everything, preserve
// plus-addressing (distinct delivery identities must not merge).
func TestNormalizeEmailRule(t *testing.T) {
	cases := map[string]string{
		"alice@example.com":     "alice@example.com",
		"  alice@example.com  ": "alice@example.com",
		"Alice@Example.COM":     "alice@example.com",
		"\tALICE@EXAMPLE.COM\n": "alice@example.com",
		"alice+tag@example.com": "alice+tag@example.com",
		"ALICE+TAG@Example.COM": "alice+tag@example.com",
		"":                      "",
		"   ":                   "",
		"Bob@Exämple.org":       "bob@exämple.org",
	}
	for in, want := range cases {
		if got := NormalizeEmail(in); got != want {
			t.Errorf("NormalizeEmail(%q) = %q, want %q", in, got, want)
		}
	}
}

// ---------------------------------------------------------------------
// DeriveTenancy: email branch
// ---------------------------------------------------------------------

// TestDeriveTenancyResolvesEmailSub proves the exchange/mint
// boundary accepts the form-identified email: the derived tenant
// and roles come from the resolved UUID's memberships, and folded
// variants (case, whitespace) resolve identically.
func TestDeriveTenancyResolvesEmailSub(t *testing.T) {
	ctx := context.Background()
	_, repo, user, tenant, _ := seedEmailIdentity(t, "alice@example.com", RoleOrgAdmin)

	for _, sub := range []string{"alice@example.com", "Alice@Example.COM", "  alice@example.com  "} {
		gotTenant, gotRoles, err := DeriveTenancy(ctx, sub, repo)
		if err != nil {
			t.Fatalf("DeriveTenancy(%q): %v", sub, err)
		}
		if gotTenant != tenant.String() {
			t.Errorf("DeriveTenancy(%q) tenant = %q, want %q (repo-derived via resolved %s)", sub, gotTenant, tenant, user)
		}
		if len(gotRoles) != 1 || gotRoles[0] != string(RoleOrgAdmin) {
			t.Errorf("DeriveTenancy(%q) roles = %v, want [OrgAdmin]", sub, gotRoles)
		}
	}
}

// TestDeriveTenancyUnknownEmailDenies proves the no-enumeration
// half: an unknown email denies with ErrNoTenancy (the dummy path),
// never with an unavailable or a distinct typed error —
// indistinguishable from an unknown UUID subject.
func TestDeriveTenancyUnknownEmailDenies(t *testing.T) {
	ctx := context.Background()
	_, repo, _, _, _ := seedEmailIdentity(t, "alice@example.com", RoleOrgAdmin)

	for _, sub := range []string{"nobody@example.com", "alice", "not-a-uuid"} {
		_, _, err := DeriveTenancy(ctx, sub, repo)
		if !errors.Is(err, ErrNoTenancy) {
			t.Errorf("DeriveTenancy(%q): want ErrNoTenancy, got %v", sub, err)
		}
		if errors.Is(err, ErrTenancyUnavailable) {
			t.Errorf("DeriveTenancy(%q): unknown identity must not read as outage, got %v", sub, err)
		}
	}
}

// TestDeriveTenancyEmailNilRepoPreservesPrecedence pins the
// historical error precedence: a non-UUID sub with no repository
// denies with ErrNoTenancy (the shape error wins, as before the
// email branch existed) rather than failing closed as unavailable.
func TestDeriveTenancyEmailNilRepoPreservesPrecedence(t *testing.T) {
	if _, _, err := DeriveTenancy(context.Background(), "alice@example.com", nil); !errors.Is(err, ErrNoTenancy) {
		t.Errorf("nil repo + email sub: want ErrNoTenancy, got %v", err)
	}
}

// ---------------------------------------------------------------------
// Full exchange with an email subject (both envelope forms)
// ---------------------------------------------------------------------

// TestExchangeAssertionEmailSubMintsUUIDSub is the TKT-100
// acceptance core (interim JWT envelope): an assertion carrying
// the form email mints a Core JWT whose sub is the platform UUID
// — never the raw email — with repo-derived tenancy.
func TestExchangeAssertionEmailSubMintsUUIDSub(t *testing.T) {
	ctx := context.Background()
	_, repo, user, tenant, _ := seedEmailIdentity(t, "alice@example.com", RoleOrgAdmin)

	raw := mintTestAssertion(t, "alice@example.com", "", time.Now().Add(5*time.Minute))
	token, claims, err := ExchangeAssertion(ctx, raw, testExchangeConfig(), testMintConfig(), repo)
	if err != nil {
		t.Fatalf("ExchangeAssertion(email sub): %v", err)
	}
	if token == "" {
		t.Fatalf("ExchangeAssertion returned empty token")
	}
	if claims.Subject != user.String() {
		t.Errorf("sub = %q, want resolved UUID %q (never the raw email)", claims.Subject, user)
	}
	if claims.TenantID != tenant.String() {
		t.Errorf("tenant_id = %q, want repo-derived %q", claims.TenantID, tenant)
	}
	if len(claims.Roles) != 1 || claims.Roles[0] != string(RoleOrgAdmin) {
		t.Errorf("roles = %v, want repo-derived [OrgAdmin]", claims.Roles)
	}
	if _, err := ValidateClaims(token, testValidateConfig()); err != nil {
		t.Errorf("minted token does not validate: %v", err)
	}
}

// TestExchangeAssertionBytesEmailSubMintsUUIDSub proves the same
// acceptance through the canonical HMAC-bytes envelope: one mint
// discipline, not two.
func TestExchangeAssertionBytesEmailSubMintsUUIDSub(t *testing.T) {
	ctx := context.Background()
	_, repo, user, tenant, _ := seedEmailIdentity(t, "alice@example.com", RoleOrgAdmin)
	mint := MintConfig{
		Issuer: "csprng-core-test", Audience: envelopeTestAudience,
		Kid: "core-test-hs256", Secret: []byte("core-test-secret"),
	}

	raw := mintTestEnvelope(t, "alice@example.com")
	token, claims, err := ExchangeAssertionBytes(ctx, raw, envelopeTestConfig(), mint, repo)
	if err != nil {
		t.Fatalf("ExchangeAssertionBytes(email sub): %v", err)
	}
	if claims.Subject != user.String() {
		t.Errorf("sub = %q, want resolved UUID %q", claims.Subject, user)
	}
	if claims.TenantID != tenant.String() {
		t.Errorf("tenant_id = %q, want repo-derived %q", claims.TenantID, tenant)
	}
	if token == "" {
		t.Errorf("ExchangeAssertionBytes returned empty token")
	}
}

// TestExchangeAssertionEmailSubCaseInsensitive proves a mixed-case
// login resolves to the same UUID: the users-table fold (not the
// byte-exact record key) carries the case discipline at exchange.
func TestExchangeAssertionEmailSubCaseInsensitive(t *testing.T) {
	ctx := context.Background()
	_, repo, user, _, _ := seedEmailIdentity(t, "alice@example.com", RoleOrgAdmin)

	raw := mintTestAssertion(t, "  ALICE@Example.COM  ", "", time.Now().Add(5*time.Minute))
	_, claims, err := ExchangeAssertion(ctx, raw, testExchangeConfig(), testMintConfig(), repo)
	if err != nil {
		t.Fatalf("ExchangeAssertion(mixed-case email sub): %v", err)
	}
	if claims.Subject != user.String() {
		t.Errorf("sub = %q, want resolved UUID %q", claims.Subject, user)
	}
}

// TestExchangeAssertionB1EmailSubMintsWithoutTenant proves B1
// admins identified by email mint the tenant-less platform role
// under their UUID.
func TestExchangeAssertionB1EmailSubMintsWithoutTenant(t *testing.T) {
	ctx := context.Background()
	user := uuid.New()
	repo := NewInMemoryMembershipRepository()
	repo.SeedUser(User{ID: user, Email: "root@example.com"})
	repo.SeedB1Admin(B1Admin{UserID: user})

	raw := mintTestAssertion(t, "root@example.com", "", time.Now().Add(5*time.Minute))
	_, claims, err := ExchangeAssertion(ctx, raw, testExchangeConfig(), testMintConfig(), repo)
	if err != nil {
		t.Fatalf("ExchangeAssertion(B1 email sub): %v", err)
	}
	if claims.Subject != user.String() {
		t.Errorf("sub = %q, want resolved UUID %q", claims.Subject, user)
	}
	if claims.TenantID != "" {
		t.Errorf("B1 tenant_id = %q, want empty", claims.TenantID)
	}
	if len(claims.Roles) != 1 || claims.Roles[0] != string(RoleB1PlatformAdmin) {
		t.Errorf("B1 roles = %v, want [b1.platform_admin]", claims.Roles)
	}
}

// ---------------------------------------------------------------------
// Negative pin: unknown email ≡ failed login (no oracle)
// ---------------------------------------------------------------------

// TestUnknownEmailDenialIndistinguishable pins the TKT-100
// no-enumeration acceptance at the exchange boundary: an assertion
// for an unknown email denies EXACTLY like a well-formed assertion
// for a membership-less UUID subject (the observable analogue of a
// failed login) — same sentinel, no outage signal, nothing minted.
func TestUnknownEmailDenialIndistinguishable(t *testing.T) {
	ctx := context.Background()
	_, repo, _, _, _ := seedEmailIdentity(t, "alice@example.com", RoleOrgAdmin)

	unknownEmail := mintTestAssertion(t, "nobody@example.com", "", time.Now().Add(5*time.Minute))
	_, _, emailErr := ExchangeAssertion(ctx, unknownEmail, testExchangeConfig(), testMintConfig(), repo)

	noMembership := mintTestAssertion(t, uuid.New().String(), "", time.Now().Add(5*time.Minute))
	_, _, uuidErr := ExchangeAssertion(ctx, noMembership, testExchangeConfig(), testMintConfig(), repo)

	if emailErr == nil || uuidErr == nil {
		t.Fatalf("both denials must error: email=%v uuid=%v", emailErr, uuidErr)
	}
	for name, err := range map[string]error{"unknown-email": emailErr, "no-membership-uuid": uuidErr} {
		if !errors.Is(err, ErrNoTenancy) {
			t.Errorf("%s: want ErrNoTenancy, got %v", name, err)
		}
		if errors.Is(err, ErrTenancyUnavailable) {
			t.Errorf("%s: denial must not read as outage, got %v", name, err)
		}
		if errors.Is(err, ErrInvalidAssertion) {
			t.Errorf("%s: denial must not read as malformed assertion, got %v", name, err)
		}
	}
	if emailErr.Error() == "" || uuidErr.Error() == "" {
		t.Errorf("denial errors must carry a message for the audit log")
	}
}

// TestResolveRecordUnknownEmailMatchesUnknownUUID pins the same
// indistinguishability at the record boundary: unknown email and
// unknown UUID serve the identical dummy shape.
func TestResolveRecordUnknownEmailMatchesUnknownUUID(t *testing.T) {
	ctx := context.Background()
	store, repo, _, _, _ := seedEmailIdentity(t, "alice@example.com", RoleOrgAdmin)

	emailRes, err := ResolveRecord(ctx, "nobody@example.com", store, repo)
	if err != nil {
		t.Fatalf("ResolveRecord unknown email: %v", err)
	}
	uuidRes, err := ResolveRecord(ctx, uuid.New().String(), store, repo)
	if err != nil {
		t.Fatalf("ResolveRecord unknown uuid: %v", err)
	}
	for name, res := range map[string]*RecordResolution{"unknown-email": emailRes, "unknown-uuid": uuidRes} {
		if res.Found || res.Outcome != RecordNotFound || res.IsB1 || res.Tenant != "" || len(res.Record) != 0 {
			t.Errorf("%s: want dummy shape (false/not-found/empty), got %+v", name, res)
		}
	}
}

// TestResolveRecordEmailSubFound proves the record boundary serves
// found=false for the email-keyed SHARED row once the identity
// resolves: post-demotion (TKT-141 S3b) a non-B1 subject is never
// served from `public.opaque_records` — the C-side read is the
// channel-scoped tenant-`ident` path (see
// channel_verifier_read_test.go), and the email-keyed shared row is a
// legacy frozen row, not an authority.
//
// (Pre-demotion this test pinned the email-keyed serve; the demotion
// re-points it to the dummy shape. The servable-shape control is
// TestResolveRecordB1ServesWithoutTenant in records_test.go.)
func TestResolveRecordEmailSubFound(t *testing.T) {
	ctx := context.Background()
	store, repo, _, _, _ := seedEmailIdentity(t, "alice@example.com", RoleOrgAdmin)

	res, err := ResolveRecord(ctx, "alice@example.com", store, repo)
	if err != nil {
		t.Fatalf("ResolveRecord: %v", err)
	}
	if res.Found || res.Outcome != RecordNotFound || res.IsB1 || res.Tenant != "" || len(res.Record) != 0 {
		t.Errorf("want dummy shape (false/not-found/empty), got Found=%v Outcome=%q IsB1=%v Tenant=%q bytes=%d",
			res.Found, res.Outcome, res.IsB1, res.Tenant, len(res.Record))
	}
}

// ---------------------------------------------------------------------
// Repository contract: LookupUserIDByEmail
// ---------------------------------------------------------------------

// TestInMemoryLookupUserIDByEmail pins the InMemory backend of the
// new interface method: hit, fold-insensitive hit, miss, empty,
// and the ambiguous-fold fail-closed denial.
func TestInMemoryLookupUserIDByEmail(t *testing.T) {
	ctx := context.Background()
	repo := NewInMemoryMembershipRepository()
	alice := uuid.New()
	repo.SeedUser(User{ID: alice, Email: "Alice@Example.com"})

	uid, err := repo.LookupUserIDByEmail(ctx, "alice@example.com")
	if err != nil {
		t.Fatalf("LookupUserIDByEmail: %v", err)
	}
	if uid != alice {
		t.Errorf("uid = %s, want %s", uid, alice)
	}

	if _, err := repo.LookupUserIDByEmail(ctx, "  ALICE@example.COM "); err != nil {
		t.Errorf("folded lookup: want hit, got %v", err)
	}
	if _, err := repo.LookupUserIDByEmail(ctx, "nobody@example.com"); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("miss: want ErrUserNotFound, got %v", err)
	}
	if _, err := repo.LookupUserIDByEmail(ctx, "   "); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("blank: want ErrUserNotFound, got %v", err)
	}

	// A second ID claiming the same folded email corrupts the
	// fold: fail closed (never served, never guessed as NotFound).
	repo.SeedUser(User{ID: uuid.New(), Email: "alice@EXAMPLE.com"})
	if _, err := repo.LookupUserIDByEmail(ctx, "alice@example.com"); errors.Is(err, ErrUserNotFound) || err == nil {
		t.Errorf("ambiguous fold: want fail-closed non-NotFound error, got %v", err)
	}

	// The corruption denies at the exchange boundary as
	// unavailable (outage-like, fail-closed) — never as the
	// dummy path, so bad data cannot masquerade as unknown user.
	if err := func() error {
		_, _, derr := DeriveTenancy(ctx, "alice@example.com", repo)
		return derr
	}(); !errors.Is(err, ErrTenancyUnavailable) {
		t.Errorf("ambiguous fold at DeriveTenancy: want ErrTenancyUnavailable, got %v", err)
	}
}

// TestRecordingRepoForwardsEmailLookup pins the Recording wrapper:
// the folded email is recorded and the inner result passes through.
func TestRecordingRepoForwardsEmailLookup(t *testing.T) {
	ctx := context.Background()
	inner := NewInMemoryMembershipRepository()
	alice := uuid.New()
	inner.SeedUser(User{ID: alice, Email: "alice@example.com"})
	rec := NewRecordingMembershipRepository(inner)

	uid, err := rec.LookupUserIDByEmail(ctx, "  ALICE@Example.COM ")
	if err != nil {
		t.Fatalf("LookupUserIDByEmail: %v", err)
	}
	if uid != alice {
		t.Errorf("uid = %s, want %s", uid, alice)
	}
	calls := rec.Calls()
	if len(calls) != 1 || calls[0].Method != "LookupUserIDByEmail" || calls[0].Email != "alice@example.com" {
		t.Errorf("recorded calls = %+v, want one folded LookupUserIDByEmail", calls)
	}
}

// TestBunLookupUserIDByEmailSQL asserts the production query shape:
// public.users, byte-exact email_lookup match (NormalizeEmail fold +
// TKT-127 Transit HMAC tag computed caller-side), id projection.
func TestBunLookupUserIDByEmailSQL(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	buf, err := repo.DB.NewRaw(selectUserIDByEmailSQL, "alice@example.com").AppendQuery(repo.DB.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	got := string(buf)
	lowered := strings.ToLower(got)
	for _, want := range []string{"select", "id", "from public.users", "email_lookup"} {
		if !strings.Contains(lowered, want) {
			t.Errorf("LookupUserIDByEmail SQL missing %q — got:\n%s", want, got)
		}
	}
}

// TestBunLookupUserIDByEmailUnknownMapsNotFound proves the hermetic
// miss path: the fake driver returns no rows, which maps to
// ErrUserNotFound (the dummy path at resolve time). A nil DB fails
// closed with a non-NotFound error (never "unknown user").
func TestBunLookupUserIDByEmailUnknownMapsNotFound(t *testing.T) {
	ctx := context.Background()
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	if _, err := repo.LookupUserIDByEmail(ctx, "nobody@example.com"); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("empty result: want ErrUserNotFound, got %v", err)
	}
	if _, err := repo.LookupUserIDByEmail(ctx, "   "); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("blank email: want ErrUserNotFound without a query, got %v", err)
	}
	broken := &BunMembershipRepository{DB: nil}
	if _, err := broken.LookupUserIDByEmail(ctx, "a@example.com"); errors.Is(err, ErrUserNotFound) || err == nil {
		t.Errorf("nil DB: want fail-closed non-NotFound error, got %v", err)
	}
}
