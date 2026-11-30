package authz

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// TKT-416f hermetic proof of the distinct refresh credential. These
// tests reuse 416a's in-memory refresh fixture: no DSN, no NATS, no
// Gateway and no browser is started. The lifetime is a short value
// derived from a named default so no duration literal appears in this
// file (ADR-017c D6 / AC9).

func refreshIssueFixture(t *testing.T) (*refreshFixture, RefreshIssueConfig) {
	t.Helper()
	f := newRefreshFixture(t)
	return f, RefreshIssueConfig{
		Validate:        RefreshExchangeValidate(f.validate),
		RefreshTokenTTL: DefaultAccessTTL / 60,
	}
}

func refreshIssueAssertion(f *refreshFixture) *Assertion {
	return &Assertion{
		Subject:  f.uid.String(),
		Issuer:   "csprng-signal",
		Audience: []string{"csprng-core"},
		Kid:      DefaultSignalKid,
		JTI:      uuid.NewString(),
		IssuedAt: f.now.Unix(),
		Expiry:   f.now.Add(DefaultAccessTTL).Unix(),
	}
}

// TestRefreshIssueDistinctCredential is the establishment carrier:
// the minted refresh credential is a different JWT from the access
// token and carries the validated sid, a fresh jti and a family.
func TestRefreshIssueDistinctCredential(t *testing.T) {
	f, cfg := refreshIssueFixture(t)
	ctx := context.Background()
	assertion := refreshIssueAssertion(f)

	access, accessClaims, err := MintForAssertion(ctx, assertion, f.mint, f.repo)
	if err != nil {
		t.Fatalf("MintForAssertion(access): %v", err)
	}
	mint := f.mint
	mint.SID = accessClaims.SessionID
	refresh, err := IssueRefreshCredential(ctx, assertion, mint, cfg, f.repo)
	if err != nil {
		t.Fatalf("IssueRefreshCredential: %v", err)
	}
	if refresh == "" || refresh == access {
		t.Fatal("refresh credential is absent or identical to the access token")
	}

	claims, err := ValidateClaims(refresh, cfg.Validate)
	if err != nil {
		t.Fatalf("ValidateClaims(refresh): %v", err)
	}
	if claims.SessionID != accessClaims.SessionID || !validSessionSID(claims.SessionID) {
		t.Fatalf("refresh sid = %q, want validated access sid %q", claims.SessionID, accessClaims.SessionID)
	}
	if claims.JTI == "" {
		t.Fatal("refresh credential carries no single-use jti")
	}
	if claims.RefreshFamilyID == "" {
		t.Fatal("refresh credential carries no rotation family")
	}
	if len(claims.Audience) != 1 || claims.Audience[0] != RefreshTokenAudience {
		t.Fatalf("refresh audience = %v, want [%s]", claims.Audience, RefreshTokenAudience)
	}
	if got := claims.Expiry - claims.IssuedAt; got != int64(cfg.RefreshTokenTTL.Seconds()) {
		t.Fatalf("refresh exp-iat = %d, want %d from the config seam", got, int64(cfg.RefreshTokenTTL.Seconds()))
	}
}

// TestRefreshCredentialScopedAndDistinct pins the audience scoping and
// the no-client-lifetime rule: a caller-supplied TTL on the mint config
// is ignored, and the family is derived server-side from the sid.
func TestRefreshCredentialScopedAndDistinct(t *testing.T) {
	f, cfg := refreshIssueFixture(t)
	ctx := context.Background()
	assertion := refreshIssueAssertion(f)

	access, accessClaims, err := MintForAssertion(ctx, assertion, f.mint, f.repo)
	if err != nil {
		t.Fatalf("MintForAssertion(access): %v", err)
	}
	accessParsed, err := ValidateClaims(access, f.validate)
	if err != nil {
		t.Fatalf("ValidateClaims(access): %v", err)
	}
	if len(accessParsed.Audience) != 1 || accessParsed.Audience[0] != DefaultCoreAudience {
		t.Fatalf("access audience = %v, want [%s]", accessParsed.Audience, DefaultCoreAudience)
	}

	// The caller may present any mint TTL it likes; the refresh leg
	// consumes only the config seam, never a client lifetime.
	mint := f.mint
	mint.SID = accessClaims.SessionID
	mint.TTL = DefaultRefreshTTL
	refresh, err := IssueRefreshCredential(ctx, assertion, mint, cfg, f.repo)
	if err != nil {
		t.Fatalf("IssueRefreshCredential: %v", err)
	}
	refreshParsed, err := ValidateClaims(refresh, cfg.Validate)
	if err != nil {
		t.Fatalf("ValidateClaims(refresh): %v", err)
	}
	if got := refreshParsed.Expiry - refreshParsed.IssuedAt; got != int64(cfg.RefreshTokenTTL.Seconds()) {
		t.Fatalf("refresh exp-iat = %d, want %d (caller TTL must be ignored)", got, int64(cfg.RefreshTokenTTL.Seconds()))
	}
	if refreshParsed.RefreshFamilyID != TokenFingerprint(refreshParsed.SessionID) {
		t.Fatalf("family = %q, want a server-side derivation of the sid", refreshParsed.RefreshFamilyID)
	}
	if refresh == access {
		t.Fatal("refresh credential must not be a copy of the access token")
	}
}

// TestRefreshCredentialValidatedAtExchange pins the negative seam: the
// refresh credential passes the audience-pinned validator while an
// access JWT fails closed, both at validation and at the refresh
// exchange branch (ErrRefreshExchangeDenied). No sid/jti branch is
// edited to achieve this.
func TestRefreshCredentialValidatedAtExchange(t *testing.T) {
	f, cfg := refreshIssueFixture(t)
	ctx := context.Background()
	assertion := refreshIssueAssertion(f)

	access, accessClaims, err := MintForAssertion(ctx, assertion, f.mint, f.repo)
	if err != nil {
		t.Fatalf("MintForAssertion(access): %v", err)
	}
	mint := f.mint
	mint.SID = accessClaims.SessionID
	refresh, err := IssueRefreshCredential(ctx, assertion, mint, cfg, f.repo)
	if err != nil {
		t.Fatalf("IssueRefreshCredential: %v", err)
	}

	if _, err := ValidateClaims(refresh, cfg.Validate); err != nil {
		t.Fatalf("refresh credential failed its pinned seam: %v", err)
	}
	if _, err := ValidateClaims(access, cfg.Validate); err == nil {
		t.Fatal("an access JWT passed the refresh audience seam")
	}

	exchangeCfg := RefreshExchangeConfig{
		Validate: cfg.Validate,
		Denied:   f.denied,
		Seen:     f.seen,
		Families: f.families,
		Result:   &RefreshExchangeResult{},
	}
	if _, _, err := exchangeAssertionRefresh(ctx, access, exchangeCfg, mint, f.repo); !errors.Is(err, ErrRefreshExchangeDenied) {
		t.Fatalf("access JWT at refresh exchange: error = %v, want ErrRefreshExchangeDenied", err)
	}
}

// TestRefreshExchangeEmitsRotatedCredential pins R7: the 416a rotation
// result emits a rotated refresh credential through the same carrier,
// preserving the family and session while replacing the single-use
// jti, with the refresh lifetime consumed from the config seam.
func TestRefreshExchangeEmitsRotatedCredential(t *testing.T) {
	f, cfg := refreshIssueFixture(t)
	ctx := context.Background()
	assertion := refreshIssueAssertion(f)

	access, accessClaims, err := MintForAssertion(ctx, assertion, f.mint, f.repo)
	if err != nil {
		t.Fatalf("MintForAssertion(access): %v", err)
	}
	mint := f.mint
	mint.SID = accessClaims.SessionID
	presented, err := IssueRefreshCredential(ctx, assertion, mint, cfg, f.repo)
	if err != nil {
		t.Fatalf("IssueRefreshCredential: %v", err)
	}
	presentedClaims, err := ValidateClaims(presented, cfg.Validate)
	if err != nil {
		t.Fatalf("ValidateClaims(presented): %v", err)
	}

	// The refresh-exchange branch mints through the one contract; the
	// mint settings carry the refresh purpose and lifetime from cfg.
	exchangeMint := refreshMintFor(f.mint, cfg, presentedClaims.SessionID, presentedClaims.JTI, presentedClaims.RefreshFamilyID)
	res, err := ExchangeAssertionRefresh(ctx, presented, RefreshExchangeConfig{
		Validate: cfg.Validate,
		Denied:   f.denied,
		Seen:     f.seen,
		Families: f.families,
	}, f.ex, exchangeMint, f.repo)
	if err != nil {
		t.Fatalf("ExchangeAssertionRefresh: %v", err)
	}
	if res.RefreshToken == "" || res.RefreshToken == presented {
		t.Fatal("rotation did not emit a distinct refresh credential")
	}
	rotated, err := ValidateClaims(res.RefreshToken, cfg.Validate)
	if err != nil {
		t.Fatalf("ValidateClaims(rotated refresh): %v", err)
	}
	if rotated.SessionID != presentedClaims.SessionID || rotated.RefreshFamilyID != presentedClaims.RefreshFamilyID {
		t.Fatalf("rotation lost sid/family continuity: %q / %q", rotated.SessionID, rotated.RefreshFamilyID)
	}
	if rotated.JTI == presentedClaims.JTI {
		t.Fatal("rotation reused the single-use jti")
	}
	if got := rotated.Expiry - rotated.IssuedAt; got != int64(cfg.RefreshTokenTTL.Seconds()) {
		t.Fatalf("rotated exp-iat = %d, want %d from the config seam", got, int64(cfg.RefreshTokenTTL.Seconds()))
	}
	_ = access
}
