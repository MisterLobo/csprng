package provisional

// OTP issue/verify model (TKT-051c): the 6-digit entry code, the
// hash-at-rest record shape, and the attempt bound.
//
// Pinned values (the TKT-258 promotion checklist requires every
// control to carry a concrete value):
//
//   - Code: 6 decimal digits, minted from crypto/rand with rejection
//     sampling — never math/rand, never a modulo fold. Uniform
//     selection over 0-9 costs log2(10) ≈ 3.32 bits per digit, so the
//     code space is 10^6 ≈ 2^19.93 ≈ 19.9 bits of entropy. That is
//     the whole reason the 5-attempt cap below is load-bearing: the
//     code is short by design (it is typed by a human), and the
//     guessing bound comes from the cap, not from the code length.
//   - OTP record TTL: 600s (10 minutes), set at write.
//   - Attempt cap: 5 per code. The 6th verify voids the record
//     (delete) and engages the verify-path cooldown.
//   - Provisional session TTL: 24h (house precedent
//     journey.DefaultReservationTTL, journey/service.go:33).

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"time"
)

// OTPDigits is the code length in decimal digits.
const OTPDigits = 6

// OTPCodeTTL is the OTP record lifetime, set at write. 600s: long
// enough for a human to find the message, short enough that a
// shoulder-surfed or mis-sent code is not a standing credential.
const OTPCodeTTL = 600 * time.Second

// OTPMaxAttempts is the verify budget per code. The 6th verify
// attempt voids the record.
const OTPMaxAttempts = 5

// SessionTTL is the provisional session lifetime. 24h, the
// journey.DefaultReservationTTL house precedent (journey/service.go:33)
// — a discovery session is a same-visit convenience, not a
// long-lived credential.
const SessionTTL = 24 * time.Hour

// GenerateOTP mints a 6-digit code from crypto/rand using rejection
// sampling.
//
// The digit selection is unbiased by construction: one random byte is
// drawn and any byte >= 250 is discarded (250 is the largest multiple
// of 10 not above 256, so the 250 accepted values map exactly 25-to-a-
// digit), then the byte is reduced modulo 10. A modulo fold over the
// raw byte would make digits 0-5 more likely than 6-9 (256 % 10 = 6
// leftover values), which is exactly the bias the rejection step
// exists to remove.
//
// math/rand appears nowhere in this package by rule: a predictable
// code is a bypass of the only control the 19.9-bit space has.
func GenerateOTP() (string, error) {
	code := make([]byte, 0, OTPDigits)
	buf := make([]byte, 1)
	for len(code) < OTPDigits {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("provisional: read random byte: %w", err)
		}
		if buf[0] >= 250 {
			continue // reject the 6 biased tail values
		}
		code = append(code, byte('0'+buf[0]%10))
	}
	return string(code), nil
}

// hashCode returns the hex SHA-256 of the code. The code itself is
// never stored: the record holds only this digest, so a store read
// (or a Valkey dump) yields no usable code.
//
// SHA-256 rather than a password KDF is deliberate and safe here: the
// input space is 10^6, which any KDF makes slower for the attacker
// and for us equally, while the actual guessing bound is the 5-attempt
// cap plus the 600s TTL. Constant-time comparison on the digest keeps
// the verify path free of a timing oracle.
func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

// OTPRecord is the hash-at-rest shape. It carries the email
// blind-index TAG (never plaintext email), the code digest (never the
// code), and the bookkeeping the attempt bound needs. There is no
// PII column, no profile column, and no tenancy column — the record
// is keyed on the tag and dies with its TTL.
type OTPRecord struct {
	// Tag is the authz.BlindIndexer HMAC-SHA256 blind-index tag of
	// the folded email (authz/pii.go:53-66). Plaintext email never
	// enters this struct.
	Tag string `json:"tag"`
	// CodeHash is hex(SHA-256(code)) — never the code.
	CodeHash string `json:"code_hash"`
	// IssuedAt / ExpiresAt bound the record; the TTL is also set at
	// write so the store enforces the same bound.
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`
	// Attempts counts verify attempts against this code.
	Attempts int `json:"attempts"`
	// SessionID is the provisional session minted at issue and
	// handed out on successful verify. It is crypto-random and never
	// email-derived (see NewSessionID).
	SessionID string `json:"session_id"`
}

// Expired reports whether the record is past its expiry at now.
func (r OTPRecord) Expired(now time.Time) bool {
	return !now.Before(r.ExpiresAt)
}

// MatchesCode reports whether candidate is this record's code, in
// constant time.
func (r OTPRecord) MatchesCode(candidate string) bool {
	want, _ := hex.DecodeString(r.CodeHash)
	got := sha256.Sum256([]byte(candidate))
	return subtle.ConstantTimeCompare(want, got[:]) == 1
}

// exhausted reports whether the attempt budget is spent. The 6th
// verify call (Attempts == 5 before increment) trips this.
func (r OTPRecord) exhausted() bool {
	return r.Attempts >= OTPMaxAttempts
}
