package authz

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TKT-416a R3/R4: refresh rotation is the refresh-exchange MODE of
// ExchangeAssertion. These tests drive only that seam: no RPC, no
// second mint entry point, and no device hint anywhere in the input.
const refreshTestSecret = "refresh-exchange-test-secret"

type refreshFixture struct {
	now      time.Time
	uid      uuid.UUID
	repo     *InMemoryMembershipRepository
	mint     MintConfig
	validate ValidateConfig
	denied   *Denylist
	seen     *SeenJTIs
	families *RefreshFamilyTracker
	ex       ExchangeConfig
}

func newRefreshFixture(t *testing.T) *refreshFixture {
	t.Helper()
	// jwt/v5 checks exp against the wall clock inside its parser, so
	// the injected validator clock is pinned near now once per fixture.
	fixed := time.Now()
	uid := uuid.New()
	repo := NewInMemoryMembershipRepository()
	repo.SeedB1Admin(B1Admin{UserID: uid, GrantedAt: fixed})

	clock := func() time.Time { return fixed }
	mint := MintConfig{
		Issuer:   "csprng-core",
		Audience: "csprng-core",
		Kid:      DefaultCoreKid,
		Secret:   []byte(refreshTestSecret),
		TTL:      time.Hour,
		Now:      clock,
	}
	validate := ValidateConfig{
		ExpectedAudience: "csprng-core",
		ExpectedIssuer:   "csprng-core",
		Secret:           []byte(refreshTestSecret),
		Now:              clock,
	}
	denied := NewDenylist()
	denied.now = clock
	seen := NewSeenJTIs()
	seen.now = clock
	families := NewRefreshFamilyTracker()
	families.SetClock(func() int64 { return fixed.Unix() })

	return &refreshFixture{
		now: fixed, uid: uid, repo: repo, mint: mint, validate: validate,
		denied: denied, seen: seen, families: families,
	}
}

func (f *refreshFixture) cfg() RefreshExchangeConfig {
	return RefreshExchangeConfig{
		Validate: f.validate,
		Denied:   f.denied,
		Seen:     f.seen,
		Families: f.families,
	}
}

// mintRefresh issues the initial refresh credential through the SAME
// Core mint primitive as an access token. The rotation-only jti and
// family markers distinguish it at the exchange gate.
func (f *refreshFixture) mintRefresh(t *testing.T, sid, family, jti string) string {
	t.Helper()
	cfg := f.mint
	cfg.SID = sid
	cfg.JTI = jti
	cfg.RefreshFamilyID = family
	raw, err := MintCoreJWT(f.uid.String(), "", []string{string(RoleB1PlatformAdmin)}, cfg)
	if err != nil {
		t.Fatalf("MintCoreJWT(refresh): %v", err)
	}
	return raw
}

func expectRefreshDenied(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, ErrRefreshExchangeDenied) {
		t.Fatalf("error = %v, want ErrRefreshExchangeDenied", err)
	}
}

func (f *refreshFixture) rotate(t *testing.T, raw string) *RefreshExchangeResult {
	t.Helper()
	res, err := ExchangeAssertionRefresh(context.Background(), raw, f.cfg(), f.ex, f.mint, f.repo)
	if err != nil {
		t.Fatalf("ExchangeAssertionRefresh: %v", err)
	}
	if res.AccessToken == "" || res.RefreshToken == "" || res.Claims == nil {
		t.Fatal("rotation returned an incomplete pair")
	}
	return res
}

// TestRefreshReuseRevokesChain is the ADR/TKT-070 named carrier. It
// walks a rotation chain, replays the consumed first jti, and proves
// the whole family is revoked — including the token minted by the
// later, honest rotation.
func TestRefreshReuseRevokesChain(t *testing.T) {
	f := newRefreshFixture(t)
	first := f.mintRefresh(t, "sess-chain", "family-chain", "jti-chain-1")

	res1 := f.rotate(t, first)
	if res1.Claims.SessionID != "sess-chain" {
		t.Fatalf("rotated sid = %q, want sess-chain", res1.Claims.SessionID)
	}
	if res1.RefreshToken == first {
		t.Fatal("rotation echoed the presented refresh token")
	}
	res2 := f.rotate(t, res1.RefreshToken)

	// Replay of the consumed jti revokes the family; the honest holder
	// of the newest refresh token can no longer rotate.
	_, err := ExchangeAssertionRefresh(context.Background(), first, f.cfg(), f.ex, f.mint, f.repo)
	expectRefreshDenied(t, err)

	newClaims, err := ValidateClaims(res2.RefreshToken, f.validate)
	if err != nil {
		t.Fatalf("ValidateClaims(newest refresh): %v", err)
	}
	if !SessionRevoked(newClaims, f.denied) {
		t.Fatal("family reuse did not revoke the newest refresh token's sid")
	}
	_, err = ExchangeAssertionRefresh(context.Background(), res2.RefreshToken, f.cfg(), f.ex, f.mint, f.repo)
	expectRefreshDenied(t, err)
}

// TestRefreshExchangeJTI pins the single-use rule and the family-wide
// fan-out with the two subtest labels named by the ticket.
func TestRefreshExchangeJTI(t *testing.T) {
	t.Run("jti_single_use", func(t *testing.T) {
		f := newRefreshFixture(t)
		first := f.mintRefresh(t, "sess-single", "family-single", "jti-single-1")
		_ = f.rotate(t, first)

		_, err := ExchangeAssertionRefresh(context.Background(), first, f.cfg(), f.ex, f.mint, f.repo)
		expectRefreshDenied(t, err)
	})

	t.Run("jti_reuse_revokes_family", func(t *testing.T) {
		f := newRefreshFixture(t)
		first := f.mintRefresh(t, "sess-family-a", "family-wide", "jti-family-1")
		// A second session in the same family proves the fan-out is
		// family-wide, not just the presented sid.
		f.families.Record("jti-family-other", "family-wide", "sess-family-b", f.now.Add(24*time.Hour).Unix())
		_ = f.rotate(t, first)

		_, err := ExchangeAssertionRefresh(context.Background(), first, f.cfg(), f.ex, f.mint, f.repo)
		expectRefreshDenied(t, err)

		for _, sid := range []string{"sess-family-a", "sess-family-b"} {
			if !f.denied.IsRevoked(sid) {
				t.Fatalf("family member %s was not revoked on reuse", sid)
			}
		}
	})
}

// TestRefreshExchangeFailClosed covers the negative gate: an access
// token (no jti/family) is not a refresh credential, and a missing
// store seam denies rather than minting.
func TestRefreshExchangeFailClosed(t *testing.T) {
	f := newRefreshFixture(t)
	access := f.mintRefresh(t, "sess-plain", "", "")
	_, err := ExchangeAssertionRefresh(context.Background(), access, f.cfg(), f.ex, f.mint, f.repo)
	expectRefreshDenied(t, err)

	refresh := f.mintRefresh(t, "sess-nostore", "family-nostore", "jti-nostore")
	broken := f.cfg()
	broken.Families = nil
	_, err = ExchangeAssertionRefresh(context.Background(), refresh, broken, f.ex, f.mint, f.repo)
	expectRefreshDenied(t, err)
}
