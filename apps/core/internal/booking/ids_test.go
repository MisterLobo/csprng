package booking

import (
	"strings"
	"testing"
)

func TestIdempotencyToken(t *testing.T) {
	t.Run("generated tokens are opaque, unique, and self-validating", func(t *testing.T) {
		seen := make(map[string]bool)
		for i := 0; i < 64; i++ {
			token, err := NewIdempotencyToken()
			if err != nil {
				t.Fatalf("NewIdempotencyToken: %v", err)
			}
			if err := ValidateIdempotencyToken(token); err != nil {
				t.Fatalf("generated token %q failed its own validator: %v", token, err)
			}
			if seen[token] {
				t.Fatalf("NewIdempotencyToken repeated %q", token)
			}
			seen[token] = true
		}
	})

	t.Run("entropy is 256 bits of CSPRNG output", func(t *testing.T) {
		token, err := NewIdempotencyToken()
		if err != nil {
			t.Fatalf("NewIdempotencyToken: %v", err)
		}
		// 32 bytes base64url without padding = 43 characters.
		if len(token) != 43 {
			t.Errorf("token length = %d, want 43 (32 CSPRNG bytes, base64url)", len(token))
		}
	})

	t.Run("shape rules", func(t *testing.T) {
		valid := "abcdefghijklmnopqrstuvwxyz012345"
		if err := ValidateIdempotencyToken(valid); err != nil {
			t.Errorf("valid token refused: %v", err)
		}
		underscores := "abcdefghijklmnop_qrstuvwxyz01234"
		if err := ValidateIdempotencyToken(underscores); err != nil {
			t.Errorf("token in the token alphabet refused: %v", err)
		}

		invalid := map[string]string{
			"empty":            "",
			"space inside":     "abcdefghijklm nop",
			"leading space":    " abcdefghijklmnop",
			"trailing space":   "abcdefghijklmnop ",
			"email":            "alice@example.com",
			"email no tld":     "alice@example",
			"plus addressing":  "alice+tag@example.com",
			"uuid lower":       "3f2504e0-4f89-41d3-9a0c-0305e82c3301",
			"uuid upper":       "3F2504E0-4F89-41D3-9A0C-0305E82C3301",
			"uuid braced":      "{3f2504e0-4f89-41d3-9a0c-0305e82c3301}",
			"too short":        "abcdefghijklmno",
			"too long":         strings.Repeat("a", MaxIdempotencyTokenRunes+1),
			"namespace inject": "booking:create:tid",
			"slash":            "abcdefghijklmno/qrstuvwxyz01234",
			"unicode":          "abcdefghijklmnopé",
			"newline":          "abcdefghijklmnop\n",
		}
		for name, token := range invalid {
			t.Run(name, func(t *testing.T) {
				if err := ValidateIdempotencyToken(token); err == nil {
					t.Errorf("ValidateIdempotencyToken(%q) = nil, want an error", token)
				}
			})
		}
	})

	t.Run("a UUID-shaped token with a bad group is not a UUID claim", func(t *testing.T) {
		// Not a UUID, so it is judged only by the alphabet and length:
		// it is a legitimate opaque token and must not be refused for a
		// reason it does not have.
		token := "3f2504e0-4f89-41d3-9a0c"
		if err := ValidateIdempotencyToken(token); err != nil {
			t.Errorf("short hex-dashed token refused: %v", err)
		}
	})
}

func TestNamespaceCreateKey(t *testing.T) {
	t.Run("stored form is namespace:kid:token", func(t *testing.T) {
		got, err := NamespaceCreateKey("tid-alpha", "abcdefghijklmnopqrstuvwxyz012345")
		if err != nil {
			t.Fatalf("NamespaceCreateKey: %v", err)
		}
		want := "booking:create:tid-alpha:abcdefghijklmnopqrstuvwxyz012345"
		if got != want {
			t.Errorf("stored key = %q, want %q", got, want)
		}
	})

	t.Run("refuses a missing or malformed tenant scope", func(t *testing.T) {
		for _, kid := range []string{"", "   ", "tid alpha", "tid:alpha", "tid\talpha"} {
			if _, err := NamespaceCreateKey(kid, "abcdefghijklmnopqrstuvwxyz012345"); err == nil {
				t.Errorf("NamespaceCreateKey accepted tenant scope %q", kid)
			}
		}
	})

	t.Run("refuses a non-opaque token before building anything", func(t *testing.T) {
		if got, err := NamespaceCreateKey("tid-alpha", "alice@example.com"); err == nil {
			t.Errorf("NamespaceCreateKey returned %q for an email-shaped token", got)
		}
	})

	t.Run("two tenants never share a stored key", func(t *testing.T) {
		token := "abcdefghijklmnopqrstuvwxyz012345"
		a, err := NamespaceCreateKey("tid-alpha", token)
		if err != nil {
			t.Fatalf("tenant A: %v", err)
		}
		b, err := NamespaceCreateKey("tid-beta", token)
		if err != nil {
			t.Fatalf("tenant B: %v", err)
		}
		if a == b {
			t.Errorf("two tenants produced the same stored key %q", a)
		}
	})
}

func TestLooksLikeUUID(t *testing.T) {
	t.Run("canonical shapes", func(t *testing.T) {
		for _, s := range []string{
			"3f2504e0-4f89-41d3-9a0c-0305e82c3301",
			"3F2504E0-4F89-41D3-9A0C-0305E82C3301",
		} {
			if !looksLikeUUID(s) {
				t.Errorf("looksLikeUUID(%q) = false, want true", s)
			}
		}
	})
	t.Run("near misses", func(t *testing.T) {
		for _, s := range []string{
			"3f2504e0-4f89-41d3-9a0c-0305e82c330",   // one short
			"3f2504e0-4f89-41d3-9a0c-0305e82c33011", // one long
			"3f2504e04f8941d39a0c0305e82c3301",      // no dashes
			"3f2504e0_4f89_41d3_9a0c_0305e82c3301",  // wrong separator
			"3f2504g0-4f89-41d3-9a0c-0305e82c3301",  // non-hex
			"",                                      // empty
		} {
			if looksLikeUUID(s) {
				t.Errorf("looksLikeUUID(%q) = true, want false", s)
			}
		}
	})
}
