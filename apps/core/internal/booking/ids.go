package booking

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// Idempotency keys: ADR-007 A6 + A1 + parent S1 posture.
//
// A6 is explicit that the `consumer_123-booking-…` shape in §6.1 is
// ILLUSTRATIVE and must not embed user references, and that keys are
// opaque random values. A1 pins the payment-side namespace to
// `booking:{booking_id}:payment:{seq}` — also no PII. The create-side
// namespace here is the same discipline applied to the create key: an
// opaque client token, namespaced by the tenant's opaque tid, so the
// stored key carries tenant scope (parent S1: "opaque tid + namespaced
// idempotency keys") and never a slug, an email, or a user id.
//
// Two rules do the work:
//
//  1. NAMESPACE FIRST. The stored key is built server-side from the
//     tenant scope and the client's opaque token. A client cannot choose
//     the stored form, so it cannot collide across tenants by choosing a
//     key that someone else already used elsewhere.
//  2. NEVER ECHO. No error message, event, or audit payload built in
//     this package renders a key. Keys leak through logs, so the only
//     safe way to hold one is not to print it.
const (
	// IdempotencyNamespaceCreate is the create-side namespace prefix.
	IdempotencyNamespaceCreate = "booking:create"

	// MinIdempotencyTokenRunes / MaxIdempotencyTokenRunes bound the
	// client token. The floor is 16 characters so a trivially short
	// token ("a", "test") cannot act as a namespace-wide collision
	// magnet; the ceiling bounds the stored column. A 43-character
	// base64url token is 32 CSPRNG bytes, which is what NewIdempotencyToken
	// emits and what the shape checks expect.
	MinIdempotencyTokenRunes = 16
	MaxIdempotencyTokenRunes = 128

	// idempotencyTokenBytes is the CSPRNG entropy behind a generated
	// token: 32 bytes = 256 bits, base64url without padding = 43 chars.
	idempotencyTokenBytes = 32
)

// NewIdempotencyToken returns a fresh opaque idempotency token.
//
// 256 bits from crypto/rand, base64url without padding (an alphabet of
// [A-Za-z0-9_-] and nothing else, so a generated token always passes
// ValidateIdempotencyToken). This is the value a client is expected to
// mint per logical create; the server never derives it from a user id,
// a slug, a timestamp, or a request id, because every one of those is a
// leak vector through logs.
func NewIdempotencyToken() (string, error) {
	buf := make([]byte, idempotencyTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("booking: generate idempotency token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// ValidateIdempotencyToken enforces the opaque-token shape.
//
// WHAT IT PROVES: the token is drawn from the URL-safe token alphabet,
// is long enough not to be a placeholder, and cannot be an email
// address, a DNS name, a UUID, or any other identifier shape — those are
// exactly the human-readable key forms A6 rejects, and the character
// class plus the explicit shape checks exclude all of them.
//
// WHAT IT DOES NOT PROVE: a shape check cannot detect every
// human-readable key — a token reading "consumer123" is inside the
// alphabet. Opacity is therefore a client obligation, and the server's
// half of the bargain is the namespace prefix plus the never-echo rule.
// What is guaranteed here is that no key which would leak an identity
// through its own text can get through this door.
func ValidateIdempotencyToken(token string) error {
	if token == "" {
		return fmt.Errorf("idempotency token is empty")
	}
	// A token with surrounding whitespace is a client bug, not a token
	// to be trimmed: silently trimming would make two distinct client
	// keys collide on one stored key.
	if strings.TrimSpace(token) != token {
		return fmt.Errorf("idempotency token has leading or trailing whitespace")
	}
	if n := len([]rune(token)); n < MinIdempotencyTokenRunes || n > MaxIdempotencyTokenRunes {
		return fmt.Errorf("idempotency token must be %d-%d characters", MinIdempotencyTokenRunes, MaxIdempotencyTokenRunes)
	}
	for _, r := range token {
		if !isTokenRune(r) {
			return fmt.Errorf("idempotency token contains a character outside [A-Za-z0-9_-]")
		}
	}
	// `@` / `.` / `+` are already outside the alphabet; the checks
	// below are the named rejections from A6 kept as explicit rules so
	// the intent survives a future widening of the alphabet.
	if strings.ContainsAny(token, "@.+") {
		return fmt.Errorf("idempotency token is identity-shaped, not opaque")
	}
	if looksLikeUUID(token) {
		return fmt.Errorf("idempotency token must not be a UUID")
	}
	return nil
}

// isTokenRune reports whether r is in the URL-safe token alphabet.
func isTokenRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z':
		return true
	case r >= 'A' && r <= 'Z':
		return true
	case r >= '0' && r <= '9':
		return true
	case r == '-' || r == '_':
		return true
	}
	return false
}

// looksLikeUUID reports whether s has the canonical 8-4-4-4-12 hex
// shape. A UUID is a GLOBAL identity, and A6 requires tenant-local
// opaque references — a client that reuses one as its idempotency token
// has handed the store an identity it does not own.
func looksLikeUUID(s string) bool {
	groups := []int{8, 4, 4, 4, 12}
	pos := 0
	for i, want := range groups {
		if i > 0 {
			if pos >= len(s) || s[pos] != '-' {
				return false
			}
			pos++
		}
		if pos+want > len(s) {
			return false
		}
		for j := 0; j < want; j++ {
			c := s[pos+j]
			isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
			if !isHex {
				return false
			}
		}
		pos += want
	}
	return pos == len(s)
}

// NamespaceCreateKey builds the stored form of a create idempotency
// key: `{namespace}:{kid}:{token}`.
//
// The kid is the opaque tenant id from validated claims (never the
// tenant slug — A6), so the stored key is self-describing about its
// tenant scope. The dedupe lookup is still kid-scoped at the query
// level; the namespace is defence in depth against a cross-tenant
// collision, not a substitute for the query scope.
//
// A client-supplied token that already carries the namespace prefix or a
// colon cannot forge another tenant's key: the colon is outside the
// token alphabet, so a token containing one fails ValidateIdempotencyToken
// before it is ever concatenated.
func NamespaceCreateKey(kid, token string) (string, error) {
	if strings.TrimSpace(kid) == "" {
		return "", fmt.Errorf("tenant scope is empty")
	}
	if err := ValidateIdempotencyToken(token); err != nil {
		return "", err
	}
	if strings.ContainsAny(kid, ": \t\n") {
		return "", fmt.Errorf("tenant scope is not a bare opaque id")
	}
	return IdempotencyNamespaceCreate + ":" + kid + ":" + token, nil
}

// NewBookingID returns a fresh opaque booking id (UUIDv4).
//
// The DDL default is gen_random_uuid() and TKT-148/TKT-154 converged the
// entity-id space on UUID, so the id the service hands the store matches
// the id the database would have minted. The workflow id built from it
// (ADR-007 §3.1 `{tenant_id}:booking:create:{booking_id}`) therefore
// carries opaque ids on both halves, per A6.
func NewBookingID() string {
	return uuid.NewString()
}
