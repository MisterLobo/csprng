package authz

import (
	"context"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestMintForAssertionArmedTransitVerifies(t *testing.T) {
	f := newTransitSignFixture(t)
	transit := f.client(t)
	pubPEM := f.publicKeyPEM()

	repo := NewInMemoryMembershipRepository()
	uid := uuid.New()
	repo.SeedB1Admin(B1Admin{UserID: uid, GrantedAt: time.Now()})

	a := &Assertion{
		Subject:  uid.String(),
		Issuer:   "csprng-signal",
		Audience: []string{"csprng-core"},
		Expiry:   9999999999,
		IssuedAt: 1,
		Kid:      SignalHMACMarkerKid,
	}

	mint := MintConfig{
		Issuer:   "csprng-core",
		Audience: "csprng-core",
		Kid:      DefaultCoreKid,
		TTL:      InterimAccessTTL,
		Transit:  transit,
		VerificationKeyFunc: func(kid string) (any, error) {
			return jwt.ParseRSAPublicKeyFromPEM(pubPEM)
		},
	}

	raw, claims, err := MintForAssertion(context.Background(), a, mint, repo)
	if err != nil {
		t.Fatalf("MintForAssertion: %v", err)
	}
	if raw == "" || claims == nil {
		t.Fatal("empty result")
	}

	parser := jwt.NewParser()
	tok, _, err := parser.ParseUnverified(raw, jwt.MapClaims{})
	if err != nil {
		t.Fatal(err)
	}
	if tok.Header["alg"] != "RS256" {
		t.Fatalf("alg=%v, want RS256", tok.Header["alg"])
	}

	vcfg := ValidateConfig{ExpectedAudience: "csprng-core", ExpectedIssuer: "csprng-core"}
	vcfg.KeyFunc = func(kid string) (any, error) { return jwt.ParseRSAPublicKeyFromPEM(pubPEM) }
	c2, err := ValidateClaims(raw, vcfg)
	if err != nil {
		t.Fatalf("ValidateClaims: %v", err)
	}
	if c2.Subject != uid.String() {
		t.Fatalf("subject mismatch: %s != %s", c2.Subject, uid.String())
	}
}