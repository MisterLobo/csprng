package availability

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var (
	// ErrInvalidCursor is intentionally private to the error mapping in
	// query.go; the exported APIError code is INVALID_CURSOR. Keeping a
	// sentinel here lets tests and future callers classify the cause.
	ErrInvalidCursor = errors.New("availability: invalid cursor")
)

// CursorPayload is the authenticated state bound to an opaque cursor.
// It is exported for testability, but clients must treat the encoded
// value as opaque; the wire envelope is encrypted, not readable JSON.
type CursorPayload struct {
	Version    int    `json:"v"`
	Kid        string `json:"kid"`
	ProviderID string `json:"provider_id"`
	StartDate  string `json:"start_date"`
	EndDate    string `json:"end_date"`
	PageSize   int    `json:"page_size"`
	Offset     int    `json:"offset"`
	// RequestStartDate/RequestEndDate bind the authenticated cursor to the
	// raw request window before provider-local P5 adjustment. They are
	// encrypted inside the envelope and are omitted only for legacy
	// low-level codec callers; QueryService requires them on continuations.
	RequestStartDate string `json:"request_start_date,omitempty"`
	RequestEndDate   string `json:"request_end_date,omitempty"`
}

// CursorCodec encrypts and authenticates sequential pagination cursors.
// AES-GCM keeps the tenant/provider/window payload opaque to clients and
// authenticates tampering; the payload binding still prevents a valid
// cursor from being replayed against another provider, tenant, window,
// or page size.
//
// The current key is used for new envelopes. Decode retains a bounded set
// of previous keys selected by the key id in the envelope, which permits
// an operator to rotate without immediately invalidating every outstanding
// cursor. The key id is authenticated as AAD and is never accepted from a
// caller-controlled decryption choice.
type CursorCodec struct {
	currentKeyID string
	keys         map[string][]byte
}

const (
	defaultCursorKeyID = "primary"
	maxCursorKeyIDLen  = 64
	// MaxCursorKeyOverlap is the number of previous keys a deployment
	// may retain. The current key is not counted in this limit.
	MaxCursorKeyOverlap = 2
)

// NewCursorCodec constructs a single-key codec for tests and small
// deployments. The default key id is stable and deliberately explicit in
// the envelope; production wiring should use NewCursorCodecWithKeyRing so
// rotation can be coordinated.
func NewCursorCodec(secret []byte) (*CursorCodec, error) {
	return NewCursorCodecWithKeyRing(defaultCursorKeyID, secret, nil)
}

// NewCursorCodecWithKeyRing constructs a codec with one current key and a
// bounded map of previous key material. Secrets are copied and reduced to
// AES-256 keys immediately. A previous key with the current id is
// rejected, as is an unbounded overlap map: silently accepting an
// arbitrary number of old secrets would make rotation operationally
// unbounded.
func NewCursorCodecWithKeyRing(currentKeyID string, currentSecret []byte, previous map[string][]byte) (*CursorCodec, error) {
	if err := validateCursorKeyID(currentKeyID); err != nil {
		return nil, err
	}
	if len(currentSecret) < 16 {
		return nil, fmt.Errorf("availability: cursor secret must be at least 16 bytes")
	}
	if len(previous) > MaxCursorKeyOverlap {
		return nil, fmt.Errorf("availability: cursor key overlap exceeds %d", MaxCursorKeyOverlap)
	}

	keys := make(map[string][]byte, len(previous)+1)
	currentDigest := sha256.Sum256(currentSecret)
	keys[currentKeyID] = append([]byte(nil), currentDigest[:]...)
	for keyID, secret := range previous {
		if err := validateCursorKeyID(keyID); err != nil {
			return nil, err
		}
		if keyID == currentKeyID {
			return nil, fmt.Errorf("availability: previous cursor key duplicates current key id")
		}
		if len(secret) < 16 {
			return nil, fmt.Errorf("availability: cursor secret for key %q must be at least 16 bytes", keyID)
		}
		digest := sha256.Sum256(secret)
		keys[keyID] = append([]byte(nil), digest[:]...)
	}
	return &CursorCodec{currentKeyID: currentKeyID, keys: keys}, nil
}

// NewCursorCodecWithKeys is a descriptive alias for callers that do not
// need to distinguish a key ring from a secret map at the call site.
func NewCursorCodecWithKeys(currentKeyID string, currentSecret []byte, previous map[string][]byte) (*CursorCodec, error) {
	return NewCursorCodecWithKeyRing(currentKeyID, currentSecret, previous)
}

const (
	cursorVersion       = "v1"
	cursorMaxLength     = 1024
	cursorMaxOffset     = 10_000_000
	cursorPayloadMaxLen = 512
)

// CurrentKeyID returns the identifier written into newly issued cursors.
// It is safe to expose to operations tooling; it is not secret material.
func (c *CursorCodec) CurrentKeyID() string {
	if c == nil {
		return ""
	}
	return c.currentKeyID
}

// Encode returns v1.<key-id>.<encrypted-envelope>, with base64url without
// padding. The nonce is fresh for every cursor and the version/key-id pair
// is AEAD associated data. The key id is intentionally visible so a
// bounded key ring can select the verifier, while the tenant/provider/
// window payload remains encrypted.
func (c *CursorCodec) Encode(payload CursorPayload) (string, error) {
	if c == nil || len(c.keys) == 0 || c.currentKeyID == "" {
		return "", fmt.Errorf("availability: cursor codec unavailable")
	}
	if payload.Version == 0 {
		payload.Version = 1
	}
	if payload.Version != 1 || payload.Kid == "" || payload.ProviderID == "" ||
		payload.StartDate == "" || payload.EndDate == "" ||
		payload.PageSize < 1 || payload.PageSize > MaxPageSize || payload.Offset < 0 {
		return "", fmt.Errorf("availability: invalid cursor payload")
	}
	if payload.Offset > cursorMaxOffset {
		return "", fmt.Errorf("availability: cursor offset exceeds bound")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("availability: encode cursor payload: %w", err)
	}
	if len(raw) > cursorPayloadMaxLen {
		return "", fmt.Errorf("availability: cursor payload exceeds bound")
	}
	aead, err := c.aead(c.currentKeyID)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("availability: generate cursor nonce: %w", err)
	}
	sealed := aead.Seal(nil, nonce, raw, cursorAAD(c.currentKeyID))
	envelope := make([]byte, 0, len(nonce)+len(sealed))
	envelope = append(envelope, nonce...)
	envelope = append(envelope, sealed...)
	return cursorVersion + "." + c.currentKeyID + "." + base64.RawURLEncoding.EncodeToString(envelope), nil
}

// Decode authenticates and decrypts the envelope before parsing JSON.
// Malformed/tampered bytes therefore never become a JSON parsing oracle.
func (c *CursorCodec) Decode(raw string) (CursorPayload, error) {
	var out CursorPayload
	if c == nil || len(c.keys) == 0 {
		return out, ErrInvalidCursor
	}
	if raw == "" || len(raw) > cursorMaxLength {
		return out, ErrInvalidCursor
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 || parts[0] != cursorVersion || parts[1] == "" || parts[2] == "" {
		return out, ErrInvalidCursor
	}
	keyID := parts[1]
	if err := validateCursorKeyID(keyID); err != nil {
		return out, ErrInvalidCursor
	}
	if _, ok := c.keys[keyID]; !ok {
		return out, ErrInvalidCursor
	}
	envelope, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(envelope) == 0 || len(envelope) > cursorMaxLength {
		return out, ErrInvalidCursor
	}
	// Reject non-canonical base64 spellings (including alternate unused
	// trailing bits) before authentication so a one-character tamper is
	// always classified as INVALID_CURSOR.
	if base64.RawURLEncoding.EncodeToString(envelope) != parts[2] {
		return out, ErrInvalidCursor
	}
	aead, err := c.aead(keyID)
	if err != nil {
		return out, ErrInvalidCursor
	}
	nonceSize := aead.NonceSize()
	if len(envelope) <= nonceSize+aead.Overhead() || len(envelope) > cursorPayloadMaxLen+nonceSize+aead.Overhead() {
		return out, ErrInvalidCursor
	}
	nonce, ciphertext := envelope[:nonceSize], envelope[nonceSize:]
	plaintext, err := aead.Open(nil, nonce, ciphertext, cursorAAD(keyID))
	if err != nil || len(plaintext) == 0 || len(plaintext) > cursorPayloadMaxLen {
		return out, ErrInvalidCursor
	}
	if err := json.Unmarshal(plaintext, &out); err != nil {
		return out, ErrInvalidCursor
	}
	if out.Version != 1 || out.Kid == "" || out.ProviderID == "" ||
		out.StartDate == "" || out.EndDate == "" ||
		out.PageSize < 1 || out.PageSize > MaxPageSize ||
		out.Offset < 0 || out.Offset > cursorMaxOffset {
		return out, ErrInvalidCursor
	}
	return out, nil
}

// Matches reports whether p is bound to the current canonical query.
func (p CursorPayload) Matches(kid, providerID, startDate, endDate string, pageSize int) bool {
	return p.Version == 1 && p.Kid == kid && p.ProviderID == providerID &&
		p.StartDate == startDate && p.EndDate == endDate && p.PageSize == pageSize
}

func (c *CursorCodec) aead(keyID string) (cipher.AEAD, error) {
	if c == nil {
		return nil, fmt.Errorf("availability: cursor codec unavailable")
	}
	key, ok := c.keys[keyID]
	if !ok || len(key) == 0 {
		return nil, fmt.Errorf("availability: cursor key unavailable")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("availability: initialize cursor cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("availability: initialize cursor AEAD: %w", err)
	}
	return aead, nil
}

func cursorAAD(keyID string) []byte {
	return []byte(cursorVersion + ":" + keyID)
}

func validateCursorKeyID(keyID string) error {
	if keyID == "" || len(keyID) > maxCursorKeyIDLen || strings.TrimSpace(keyID) != keyID {
		return fmt.Errorf("availability: invalid cursor key id")
	}
	for _, r := range keyID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return fmt.Errorf("availability: invalid cursor key id")
	}
	return nil
}
