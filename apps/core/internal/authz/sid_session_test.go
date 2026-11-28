package authz

import (
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// TKT-416a R1: the `sid` amendment is enforced on every session-scoped
// validation path. Each case signs the jwtClaims mirror directly so
// the sid on the wire is exactly the value under test — the mint path
// fills a fresh sid when a caller leaves it blank, which is correct
// for legacy callers but cannot exercise an absent-sid token.
const sidTestSecret = "sid-session-test-secret"

// jwt/v5 enforces exp against the wall clock inside the parser, so the
// injected validator clock must stay near now; all expiries below are
// derived from the same reading.
func sidTestClock() time.Time { return time.Now() }

func sidTestValidateConfig() ValidateConfig {
	return ValidateConfig{
		ExpectedAudience: "csprng-core",
		ExpectedIssuer:   "csprng-core",
		Secret:           []byte(sidTestSecret),
		Now:              sidTestClock,
	}
}

func signSidTestJWT(t *testing.T, sid string) string {
	t.Helper()
	now := sidTestClock()
	jc := jwtClaims{
		Subject:   uuid.New().String(),
		TenantID:  "tenant-1",
		Roles:     []string{string(RoleOrgAdmin)},
		Audience:  []string{"csprng-core"},
		Issuer:    "csprng-core",
		Expiry:    now.Add(24 * time.Hour).Unix(),
		IssuedAt:  now.Unix(),
		Kid:       DefaultCoreKid,
		SessionID: sid,
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jc)
	tok.Header["kid"] = DefaultCoreKid
	raw, err := tok.SignedString([]byte(sidTestSecret))
	if err != nil {
		t.Fatalf("SignedString: %v", err)
	}
	return raw
}

// TestSessionSIDClaims pins the four sid cases by label. A missing,
// blank or malformed sid resolves to ErrSessionSIDMissing; a valid sid
// validates and survives the round trip.
func TestSessionSIDClaims(t *testing.T) {
	cases := []struct {
		name    string
		sid     string
		wantErr bool
	}{
		{name: "sid_absent", sid: "", wantErr: true},
		{name: "sid_blank", sid: "   \t ", wantErr: true},
		{name: "sid_malformed", sid: "sess-1\nsess-2", wantErr: true},
		{name: "sid_valid", sid: "sess-abc-123", wantErr: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := signSidTestJWT(t, tc.sid)
			got, err := ValidateClaims(raw, sidTestValidateConfig())
			if tc.wantErr {
				if !errors.Is(err, ErrSessionSIDMissing) {
					t.Fatalf("sid %q: got %v, want ErrSessionSIDMissing", tc.sid, err)
				}
				if got != nil {
					t.Fatalf("sid %q: denied token returned claims", tc.sid)
				}
				return
			}
			if err != nil {
				t.Fatalf("sid %q: ValidateClaims: %v", tc.sid, err)
			}
			if got.SessionID != tc.sid {
				t.Fatalf("sid round trip = %q, want %q", got.SessionID, tc.sid)
			}

			// The mint path must also put a sid on a newly issued
			// access token (ADR-017b D2), with no caller-supplied
			// lifetime beyond the MintConfig seam.
			minted, err := MintCoreJWT(uuid.New().String(), "tenant-1",
				[]string{string(RoleOrgAdmin)}, MintConfig{
					Issuer:   "csprng-core",
					Audience: "csprng-core",
					Secret:   []byte(sidTestSecret),
					Now:      sidTestClock,
				})
			if err != nil {
				t.Fatalf("MintCoreJWT: %v", err)
			}
			mc, err := ValidateClaims(minted, sidTestValidateConfig())
			if err != nil {
				t.Fatalf("ValidateClaims(minted): %v", err)
			}
			if !validSessionSID(mc.SessionID) {
				t.Fatalf("minted access token has no usable sid: %q", mc.SessionID)
			}
		})
	}
}

// TestSessionSIDDenylist pins that a revoked sid denies the NEXT
// request, including a freshly minted token in the same session.
func TestSessionSIDDenylist(t *testing.T) {
	t.Run("revoked_sid_denied", func(t *testing.T) {
		const sid = "sess-revoked"
		d := NewDenylist()
		d.now = sidTestClock
		d.Revoke(sid, sidTestClock().Add(24*time.Hour).Unix())

		for i := 0; i < 2; i++ {
			raw := signSidTestJWT(t, sid)
			claims, err := ValidateClaims(raw, sidTestValidateConfig())
			if err != nil {
				t.Fatalf("ValidateClaims: %v", err)
			}
			if !SessionRevoked(claims, d) {
				t.Fatalf("revoked sid was admitted on request %d", i+1)
			}
		}

		other := signSidTestJWT(t, "sess-other")
		otherClaims, err := ValidateClaims(other, sidTestValidateConfig())
		if err != nil {
			t.Fatalf("ValidateClaims(other): %v", err)
		}
		if SessionRevoked(otherClaims, d) {
			t.Fatal("unrelated sid was denied")
		}
	})
}
