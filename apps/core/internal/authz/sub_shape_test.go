package authz

// TKT-141 F2: the shared-regime sub allowlist.
//
// The property under test is not "which strings are accepted" but the
// SHAPE of the rule: the two identities the shared record authority can
// justify are served, and everything else — above all a fresh
// tenant-local login identifier — is a hard reject, identically to
// garbage. A deny that varied with the sub's provenance would be the
// oracle this gate must not become, so the rejection cases are
// asserted as a group, not one by one.

import (
	"strings"
	"testing"
)

// TestSharedRegimeSubAllowlistAdmitsExactlyTheSharedVocabulary pins the
// two admitted shapes and the rejected ones.
func TestSharedRegimeSubAllowlistAdmitsExactlyTheSharedVocabulary(t *testing.T) {
	// A REAL tenant-local login identifier, minted by the production
	// minter — not a hand-written approximation. This is the F2 case:
	// 43 base64url characters, no "@", not a UUID.
	tenantLocal, err := NewTenantLoginID()
	if err != nil {
		t.Fatalf("NewTenantLoginID: %v", err)
	}
	if len(tenantLocal) != 43 {
		t.Fatalf("tenant-local sub fixture is %d chars, want 43: the F2 premise is the 43-char base64url shape", len(tenantLocal))
	}
	if EmailShapedSub(tenantLocal) {
		t.Fatalf("tenant-local sub %q must not be email-shaped", tenantLocal)
	}

	rejected := map[string]string{
		"tenant-local sub":  tenantLocal,
		"garbage":           "not-a-subject-at-all",
		"empty":             "",
		"whitespace":        "   ",
		"43-char base64":    strings.Repeat("A", 43),
		"braced uuid":       "{6ba7b810-9dad-11d1-80b4-00c04fd430c8}",
		"urn uuid":          "urn:uuid:6ba7b810-9dad-11d1-80b4-00c04fd430c8}",
		"unhyphenated uuid": "6ba7b8109dad11d180b400c04fd430c8",
		"vault ciphertext":  "vault:v1:Xt1W3Qj+WmpEtIbDTrSMlkYgkIeZ3Lmfwy+0lXImF9U=",
		"uuid with prefix":  "sub-6ba7b810-9dad-11d1-80b4-00c04fd430c8",
		"overlong":          strings.Repeat("s", MaxSubLen+1),
	}
	for name, sub := range rejected {
		if SharedRegimeSubAllowlisted(sub) {
			t.Errorf("%s (%q): must NOT be allowlisted — the shared writer cannot justify it", name, sub)
		}
	}

	admitted := map[string]string{
		"email":          "alice@example.com",
		"email upper":    "Alice@Example.COM",
		"uuid v4":        "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
		"uuid v5":        "9b9d8a2c-6f4a-5a1b-9a3e-0f6a1d2c3b4a",
		"uuid upper":     "6BA7B810-9DAD-11D1-80B4-00C04FD430C8",
		"nil uuid":       "00000000-0000-0000-0000-000000000000",
		"email at bound": strings.Repeat("a", MaxSubLen-len("@example.com")) + "@example.com",
	}
	for name, sub := range admitted {
		if !SharedRegimeSubAllowlisted(sub) {
			t.Errorf("%s (%q): must be allowlisted — it is a shape the shared regime serves", name, sub)
		}
	}
}

// TestEmailShapedSubIsTheRoutingDiscriminator keeps the gate and the
// enrollment router on ONE predicate: if these ever diverge, an
// email-shaped sub could be rejected before Enroll gets to validate it
// (or a non-email sub routed into the email branch).
func TestEmailShapedSubIsTheRoutingDiscriminator(t *testing.T) {
	for _, sub := range []string{"a@b", "a@b.c", "vault:v1:abc", "x", "@", "a@"} {
		if got, want := EmailShapedSub(sub), strings.Contains(sub, "@"); got != want {
			t.Errorf("EmailShapedSub(%q) = %v, want %v (the TKT-100/TKT-102 discriminator)", sub, got, want)
		}
	}
}
