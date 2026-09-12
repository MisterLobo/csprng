package authz

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------

const (
	envelopeTestHMAC     = "envelope-test-hmac-secret-rotate-me"
	envelopeTestIssuer   = "csprng-signal-test"
	envelopeTestAudience = "csprng-core-test"
)

func envelopeTestConfig() ExchangeConfig {
	return ExchangeConfig{
		AllowedIssuers:   []string{envelopeTestIssuer},
		KeyFunc:          KeyFuncForSecrets(map[string][]byte{"unused-kid": []byte("unused")}),
		ExpectedAudience: envelopeTestAudience,
		SignalHMACKey:    []byte(envelopeTestHMAC),
	}
}

func mintTestEnvelope(t *testing.T, sub string) []byte {
	t.Helper()
	now := time.Now().Unix()
	raw, err := MintSignalEnvelope(SignalEnvelopeParams{
		Sub:      sub,
		Issuer:   envelopeTestIssuer,
		Audience: envelopeTestAudience,
		Key:      []byte(envelopeTestHMAC),
		Iat:      uint64(now),
		Exp:      uint64(now + 300),
	})
	if err != nil {
		t.Fatalf("MintSignalEnvelope: %v", err)
	}
	return raw
}

// ---------------------------------------------------------------------
// HMAC form: round-trip + generic denials
// ---------------------------------------------------------------------

func TestSignalEnvelopeRoundTrip(t *testing.T) {
	cfg := envelopeTestConfig()
	sub := uuid.New().String()
	raw := mintTestEnvelope(t, sub)
	a, err := ParseSignalEnvelope(raw, cfg)
	if err != nil {
		t.Fatalf("ParseSignalEnvelope: %v", err)
	}
	if a.Subject != sub {
		t.Errorf("Subject=%q, want %q", a.Subject, sub)
	}
	if a.Issuer != envelopeTestIssuer {
		t.Errorf("Issuer=%q, want %q", a.Issuer, envelopeTestIssuer)
	}
	if a.Kid != SignalHMACMarkerKid {
		t.Errorf("Kid=%q, want marker %q", a.Kid, SignalHMACMarkerKid)
	}
	if len(a.JTI) != 32 {
		t.Errorf("JTI=%q, want 32 hex chars", a.JTI)
	}
}

func TestSignalEnvelopeDenialsAreGeneric(t *testing.T) {
	cfg := envelopeTestConfig()
	now := time.Now().Unix()
	sub := uuid.New().String()
	cases := map[string]func() []byte{
		"tampered tag": func() []byte {
			raw := mintTestEnvelope(t, sub)
			raw[len(raw)-1] ^= 0x01
			return raw
		},
		"tampered payload": func() []byte {
			raw := mintTestEnvelope(t, sub)
			raw[10] ^= 0x01
			return raw
		},
		"truncated": func() []byte {
			raw := mintTestEnvelope(t, sub)
			return raw[:len(raw)-1]
		},
		"expired": func() []byte {
			raw, err := MintSignalEnvelope(SignalEnvelopeParams{
				Sub: sub, Issuer: envelopeTestIssuer, Audience: envelopeTestAudience,
				Key: []byte(envelopeTestHMAC), Iat: uint64(now - 600), Exp: uint64(now - 300),
			})
			if err != nil {
				t.Fatalf("mint expired: %v", err)
			}
			return raw
		},
		"wrong audience": func() []byte {
			raw, err := MintSignalEnvelope(SignalEnvelopeParams{
				Sub: sub, Issuer: envelopeTestIssuer, Audience: "someone-else",
				Key: []byte(envelopeTestHMAC), Iat: uint64(now), Exp: uint64(now + 300),
			})
			if err != nil {
				t.Fatalf("mint: %v", err)
			}
			return raw
		},
		"wrong key": func() []byte {
			raw, err := MintSignalEnvelope(SignalEnvelopeParams{
				Sub: sub, Issuer: envelopeTestIssuer, Audience: envelopeTestAudience,
				Key: []byte("a-different-secret"), Iat: uint64(now), Exp: uint64(now + 300),
			})
			if err != nil {
				t.Fatalf("mint: %v", err)
			}
			return raw
		},
		"garbage": func() []byte { return []byte{0, 0, 0, 5, 'h', 'e', 'l', 'l', 'o'} },
	}
	for name, mint := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseSignalEnvelope(mint(), cfg); !errors.Is(err, ErrInvalidAssertion) {
				t.Errorf("want ErrInvalidAssertion, got %v", err)
			}
		})
	}

	// Wrong issuer: mint under another issuer, verify against the
	// fixture allowlist.
	raw, err := MintSignalEnvelope(SignalEnvelopeParams{
		Sub: sub, Issuer: "impostor", Audience: envelopeTestAudience,
		Key: []byte(envelopeTestHMAC), Iat: uint64(now), Exp: uint64(now + 300),
	})
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	if _, err := ParseSignalEnvelope(raw, cfg); !errors.Is(err, ErrInvalidAssertion) {
		t.Errorf("wrong issuer: want ErrInvalidAssertion, got %v", err)
	}

	// No HMAC key configured: fail-closed (even a well-formed
	// envelope denies).
	noKey := cfg
	noKey.SignalHMACKey = nil
	if _, err := ParseSignalEnvelope(mintTestEnvelope(t, sub), noKey); !errors.Is(err, ErrInvalidAssertion) {
		t.Errorf("no key: want ErrInvalidAssertion, got %v", err)
	}
}

func TestSignalEnvelopeMintRejectsBadInput(t *testing.T) {
	now := uint64(time.Now().Unix())
	if _, err := MintSignalEnvelope(SignalEnvelopeParams{Sub: "", Issuer: envelopeTestIssuer, Key: []byte("k"), Iat: now}); err == nil {
		t.Errorf("empty sub: want error")
	}
	if _, err := MintSignalEnvelope(SignalEnvelopeParams{Sub: "s", Issuer: "", Key: []byte("k"), Iat: now}); err == nil {
		t.Errorf("empty issuer: want error")
	}
	if _, err := MintSignalEnvelope(SignalEnvelopeParams{Sub: "s", Issuer: envelopeTestIssuer, Iat: now}); err == nil {
		t.Errorf("empty key: want error")
	}
}

// ---------------------------------------------------------------------
// Form detection
// ---------------------------------------------------------------------

func TestLooksLikeSignalEnvelope(t *testing.T) {
	// Interim JWT assertions are text: never HMAC-shaped.
	jwtRaw := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJ4In0.sig"
	if LooksLikeSignalEnvelope([]byte(jwtRaw)) {
		t.Errorf("JWT text must not look like an HMAC envelope")
	}
	if LooksLikeSignalEnvelope(nil) || LooksLikeSignalEnvelope([]byte{1, 2, 3}) {
		t.Errorf("short input must not look like an HMAC envelope")
	}
	sub := uuid.New().String()
	if !LooksLikeSignalEnvelope(mintTestEnvelope(t, sub)) {
		t.Errorf("minted envelope must look like an HMAC envelope")
	}
}

// ---------------------------------------------------------------------
// Reconciliation: both envelopes → one mint discipline
// ---------------------------------------------------------------------

// TestExchangeBothEnvelopesUnify proves the reconciliation: the
// canonical HMAC-bytes form and the interim JWT form validate to
// the same tenancy and mint the same claim shape through one tail
// (ExchangeAssertionBytes vs ExchangeAssertion → MintForAssertion).
func TestExchangeBothEnvelopesUnify(t *testing.T) {
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()
	repo := NewInMemoryMembershipRepository()
	if err := repo.AssignRole(ctx, user, tenant, RoleOrgAdmin); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
	mint := MintConfig{
		Issuer: "csprng-core-test", Audience: envelopeTestAudience,
		Kid: "core-test-hs256", Secret: []byte("core-test-secret"),
	}
	ex := envelopeTestConfig()
	ex.KeyFunc = KeyFuncForSecrets(map[string][]byte{"signal-test-hs256": []byte("signal-jwt-test-secret")})

	hmacRaw := mintTestEnvelope(t, user.String())
	hmacToken, hmacClaims, err := ExchangeAssertionBytes(ctx, hmacRaw, ex, mint, repo)
	if err != nil {
		t.Fatalf("HMAC exchange: %v", err)
	}

	jwtRaw, err := MintAssertion(AssertionParams{
		Subject: user.String(), Issuer: envelopeTestIssuer, Audience: envelopeTestAudience,
		Kid: "signal-test-hs256", Expiry: time.Now().Add(5 * time.Minute).Unix(),
		IssuedAt: time.Now().Unix(), Secret: []byte("signal-jwt-test-secret"),
	})
	if err != nil {
		t.Fatalf("MintAssertion: %v", err)
	}
	jwtToken, jwtClaims, err := ExchangeAssertion(ctx, jwtRaw, ex, mint, repo)
	if err != nil {
		t.Fatalf("JWT exchange: %v", err)
	}

	for _, c := range []*Claims{hmacClaims, jwtClaims} {
		if c.Subject != user.String() {
			t.Errorf("Subject=%q, want %q", c.Subject, user)
		}
		if c.TenantID != tenant.String() {
			t.Errorf("TenantID=%q, want repo-derived %q", c.TenantID, tenant)
		}
		if len(c.Roles) != 1 || c.Roles[0] != string(RoleOrgAdmin) {
			t.Errorf("Roles=%v, want repo-derived [org_admin]", c.Roles)
		}
	}
	if hmacToken == "" || jwtToken == "" {
		t.Errorf("both forms must mint a token")
	}

	// Both minted tokens validate as Core JWTs under the same key.
	vcfg := ValidateConfig{ExpectedAudience: envelopeTestAudience, Secret: []byte("core-test-secret")}
	for name, tok := range map[string]string{"hmac": hmacToken, "jwt": jwtToken} {
		if _, err := ValidateClaims(tok, vcfg); err != nil {
			t.Errorf("%s-minted token does not validate: %v", name, err)
		}
	}
}

// TestHMACJtiSingleUseAcrossExchange proves the jti single-use +
// denylist behavior holds for the canonical form: the same
// envelope bytes presented twice deny the second time (replay),
// with the generic sentinel (no oracle).
func TestHMACJtiSingleUseAcrossExchange(t *testing.T) {
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()
	repo := NewInMemoryMembershipRepository()
	if err := repo.AssignRole(ctx, user, tenant, RoleOrgAdmin); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
	ex := envelopeTestConfig()
	mint := MintConfig{
		Issuer: "csprng-core-test", Audience: envelopeTestAudience,
		Kid: "core-test-hs256", Secret: []byte("core-test-secret"),
	}
	seen := NewSeenJTIs()

	raw := mintTestEnvelope(t, user.String())
	a, err := ValidateAssertionBytes(raw, ex)
	if err != nil {
		t.Fatalf("first validate: %v", err)
	}
	if err := seen.CheckAndTrack(a.JTI, a.Expiry); err != nil {
		t.Fatalf("first track: %v", err)
	}
	if _, _, err := MintForAssertion(ctx, a, mint, repo); err != nil {
		t.Fatalf("first mint: %v", err)
	}

	// Replay: re-validate (MAC still good) then hit the tracker.
	a2, err := ValidateAssertionBytes(raw, ex)
	if err != nil {
		t.Fatalf("re-validate of replayed envelope must still parse: %v", err)
	}
	if err := seen.CheckAndTrack(a2.JTI, a2.Expiry); !errors.Is(err, ErrAssertionReuse) {
		t.Errorf("replay: want ErrAssertionReuse, got %v", err)
	}
}

// TestHMACShapedWithoutKeyFallsThrough documents the undisabled
// deployment: HMAC-shaped bytes with no key configured are NOT
// HMAC-verified (nothing to verify with) — they fall to the JWT
// path and deny generically there. Fail-closed either way.
func TestHMACShapedWithoutKeyFallsThrough(t *testing.T) {
	ex := envelopeTestConfig()
	ex.SignalHMACKey = nil
	raw := mintTestEnvelope(t, uuid.New().String())
	if _, err := ValidateAssertionBytes(raw, ex); !errors.Is(err, ErrInvalidAssertion) {
		t.Errorf("want ErrInvalidAssertion, got %v", err)
	}
}

// TestMintForAssertionRejectsNil guards the shared tail's
// fail-closed entry: a nil assertion mints nothing.
func TestMintForAssertionRejectsNil(t *testing.T) {
	if _, _, err := MintForAssertion(context.Background(), nil, MintConfig{}, nil); !errors.Is(err, ErrInvalidAssertion) {
		t.Errorf("nil assertion: want ErrInvalidAssertion, got %v", err)
	}
}
