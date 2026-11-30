package authz

// TKT-309: asymmetric bootstrap mint proof. Uses the hermetic
// transitSignFixture from mint_test.go (httptest OpenBao sign endpoint
// with a real RSA-2048 key), so no live infra is required.

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// TestMintBootstrapAsymmetric proves the armed bootstrap mint is
// asymmetric: the token is RS256 with the bootstrap kid, it validates
// locally against the bootstrap public key, and no symmetric secret
// extractable from env/config can verify (or forge) it.
func TestMintBootstrapAsymmetric(t *testing.T) {
	f := newTransitSignFixture(t)
	sub := uuid.New().String()
	cfg := BootstrapConfig{
		Transit: f.client(t),
		VerificationKeyFunc: func(kid string) (any, error) {
			if kid != DefaultBootstrapKid {
				return nil, fmt.Errorf("unexpected kid %q", kid)
			}
			return jwt.ParseRSAPublicKeyFromPEM(f.publicKeyPEM())
		},
		TTL: BootstrapSessionTTL,
	}

	raw, jti, err := MintBootstrapCredential(sub, cfg)
	if err != nil {
		t.Fatalf("MintBootstrapCredential over Transit: %v", err)
	}
	if raw == "" || jti == "" {
		t.Fatal("empty token or jti")
	}

	// Wire shape: the sign request went to the declared bootstrap key.
	if len(f.requests) != 1 {
		t.Fatalf("transit sign requests = %d, want 1", len(f.requests))
	}
	if want := mintTransitSignPathPrefix + "core-jwt-bootstrap"; f.requests[0].Path != want {
		t.Errorf("sign path = %q, want %q", f.requests[0].Path, want)
	}

	// Header shape: RS256 + bootstrap kid.
	parser := jwt.NewParser()
	tok, _, err := parser.ParseUnverified(raw, jwt.MapClaims{})
	if err != nil {
		t.Fatalf("ParseUnverified: %v", err)
	}
	if tok.Header["alg"] != "RS256" {
		t.Errorf("alg = %v, want RS256", tok.Header["alg"])
	}
	if tok.Header["kid"] != DefaultBootstrapKid {
		t.Errorf("kid = %v, want %q", tok.Header["kid"], DefaultBootstrapKid)
	}

	// Public-key verification accepts it.
	sess, err := ValidateBootstrapCredential(raw, cfg, nil)
	if err != nil {
		t.Fatalf("ValidateBootstrapCredential: %v", err)
	}
	if sess.Subject != sub {
		t.Errorf("subject = %q, want %q", sess.Subject, sub)
	}
	if sess.JTI != jti {
		t.Errorf("jti = %q, want %q", sess.JTI, jti)
	}

	// No symmetric secret can verify it: every secret the test can
	// extract from env/config — including the server.go dev-default
	// literal — must be rejected on the HMAC path.
	secrets := []string{"csprng-dev-secret-do-not-use-in-prod"}
	for _, env := range []string{"CSPRNG_BOOTSTRAP_SECRET", "CSPRNG_JWT_SECRET"} {
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			secrets = append(secrets, v)
		}
	}
	for _, secret := range secrets {
		_, err := jwt.ParseWithClaims(raw, &bootstrapJWTClaims{}, func(tk *jwt.Token) (any, error) {
			return []byte(secret), nil
		}, jwt.WithValidMethods([]string{"HS256"}))
		if err == nil {
			t.Errorf("token verified with an HS256 secret — the armed mint must be asymmetric")
		}
	}
}

// TestMintBootstrapTransitFailsClosed pins the fail-closed contract on
// the armed path: a failing Transit yields ErrBootstrapUnavailable and
// never a token, and an unmapped kid is refused before the wire.
func TestMintBootstrapTransitFailsClosed(t *testing.T) {
	sub := uuid.New().String()

	t.Run("transit unreachable", func(t *testing.T) {
		f := newTransitSignFixture(t)
		f.failNext = true
		_, _, err := MintBootstrapCredential(sub, BootstrapConfig{Transit: f.client(t)})
		if !errors.Is(err, ErrBootstrapUnavailable) {
			t.Fatalf("err = %v, want ErrBootstrapUnavailable", err)
		}
	})

	t.Run("unmapped kid never reaches the wire", func(t *testing.T) {
		f := newTransitSignFixture(t)
		_, _, err := MintBootstrapCredential(sub, BootstrapConfig{Transit: f.client(t), Kid: "no-such-kid"})
		if !errors.Is(err, ErrBootstrapUnavailable) {
			t.Fatalf("err = %v, want ErrBootstrapUnavailable", err)
		}
		if len(f.requests) != 0 {
			t.Errorf("transit sign requests = %d, want 0", len(f.requests))
		}
	})

	t.Run("armed config needs no symmetric secret", func(t *testing.T) {
		f := newTransitSignFixture(t)
		raw, _, err := MintBootstrapCredential(sub, BootstrapConfig{Transit: f.client(t)})
		if err != nil {
			t.Fatalf("mint with Transit and no Secret: %v", err)
		}
		if raw == "" {
			t.Fatal("empty token")
		}
	})
}
