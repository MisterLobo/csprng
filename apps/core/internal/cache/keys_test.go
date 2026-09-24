package cache

import (
	"strings"
	"testing"

	"github.com/csprng/core/internal/availability"
)

// TestValidateSlug mirrors the provision slug discipline: lowercase
// alnum + hyphens, 1–64 chars, no edge hyphens.
func TestValidateSlug(t *testing.T) {
	for _, ok := range []string{"a", "acme", "tenant-9f3k", "a-b-c-0", strings.Repeat("a", 64)} {
		if err := validateSlug(ok); err != nil {
			t.Errorf("validateSlug(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"", "-acme", "acme-", "ACME", "acme_corp", "ac me", "acme!", "a:b", strings.Repeat("a", 65), "{acme}:"} {
		if err := validateSlug(bad); err == nil {
			t.Errorf("validateSlug(%q) = nil, want error", bad)
		}
	}
}

// TestCheckPrefixed pins the {slug}: discipline: exact-prefix keys
// pass; bare, foreign-prefix, and prefix-only keys are rejected
// (never formatted into scope).
func TestCheckPrefixed(t *testing.T) {
	if err := checkPrefixed("acme", "{acme}:ratelimit:api:consumer:abc"); err != nil {
		t.Fatalf("scoped key rejected: %v", err)
	}
	for _, bad := range []string{
		"ratelimit:api:consumer:abc",     // unprefixed
		"{other}:ratelimit:api:consumer", // foreign prefix (wipe-boundary escape)
		"{acme}:",                        // prefix only (empty rest)
		"",                               // empty
		"{acme}",                         // prefix without colon
	} {
		if err := checkPrefixed("acme", bad); err == nil {
			t.Errorf("checkPrefixed(%q) = nil, want rejection", bad)
		}
	}
}

// TestRateLimitKey pins the key family shape and the hash gate:
// only 64-hex digests enter the key (separator smuggling rejected).
func TestRateLimitKey(t *testing.T) {
	h := availability.IdentityHash("tenant-acme", "caller-1")
	key, err := RateLimitKey("acme", h)
	if err != nil {
		t.Fatal(err)
	}
	want := "{acme}:ratelimit:api:consumer:" + h
	if key != want {
		t.Fatalf("key = %q, want %q", key, want)
	}
	for _, bad := range []string{
		"",                                       // empty
		"abc",                                    // short
		strings.Repeat("a", 63) + ":",            // separator smuggled
		"ab:cd" + strings.Repeat("e", 59),        // colon inside
		strings.ToUpper(strings.Repeat("a", 64)), // non-lowercase hex
		"zz" + strings.Repeat("a", 62),           // non-hex
		"ctr*" + strings.Repeat("a", 60),         // glob smuggled
	} {
		if _, err := RateLimitKey("acme", bad); err == nil {
			t.Errorf("RateLimitKey(bad hash %q) = nil, want rejection", bad)
		}
	}
	if _, err := RateLimitKey("-bad-", h); err == nil {
		t.Error("RateLimitKey(bad slug) = nil, want rejection")
	}
}

// TestNoPIIInKeyNames sweeps produced keys for raw identity
// material: emails, subs, kids must never appear — only the digest
// does (ADR-023 PII rule (b)).
func TestNoPIIInKeyNames(t *testing.T) {
	pii := []struct{ kid, sub string }{
		{kid: "tenant-acme-corp", sub: "user(divine-comet)@example.com"},
		{kid: "kid-with-s3cret", sub: "+1-555-0100"},
		{kid: "UPPER-tenant", sub: "sub with spaces"},
	}
	for _, tc := range pii {
		key, err := RateLimitKey("acme", availability.IdentityHash(tc.kid, tc.sub))
		if err != nil {
			t.Fatal(err)
		}
		for _, raw := range []string{tc.kid, tc.sub} {
			if strings.Contains(key, raw) {
				t.Errorf("raw identity %q present in key %q", raw, key)
			}
		}
	}
}
