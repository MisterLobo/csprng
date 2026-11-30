package observability

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"fmt"
)

// sessionKeyLen is the length of an L1 symmetric session key this
// package will seal under. The L1 construction (libsodium-style boxes,
// ratcheting) lives in the crypto-layers L1 work (TKT-125 family); the
// length is asserted here so a non-key shape fails closed.
const sessionKeyLen = 32

// ResultPayload is the tenant-scoped result content. Its metadata
// (candidate count, rank positions) is scoped to the tenant before
// encryption, so the gateway boundary sees neither the ranking nor the
// tenant content.
type ResultPayload struct {
	// TenantID is carried inside the ciphertext, not beside it.
	TenantID string `json:"tenant_id"`
	// CandidateCount is tenant-scoped result metadata.
	CandidateCount int `json:"candidate_count"`
	// Ranked is the final ranked list (rank positions + provider ids).
	Ranked []RankedResult `json:"ranked"`
}

// RankedResult is one ranked result row.
type RankedResult struct {
	ProviderID string `json:"provider_id"`
	Rank       int    `json:"rank"`
	// DegradedGraph is the machine-layer graph-fallback flag travelling
	// with the ranked set (ADR-018a product verdict).
	DegradedGraph bool `json:"graph_fallback,omitempty"`
}

// GatewayEnvelope is the ONLY shape the NestJS gateway routing boundary
// (N) receives: ciphertext plus non-secret routing material. It has no
// plaintext field, so there is no member through which the gateway —
// or anything logging the envelope — can observe result content.
type GatewayEnvelope struct {
	// Ciphertext is the sealed payload.
	Ciphertext []byte `json:"ciphertext"`
	// KID is the log-safe session-key identifier used for routing and
	// rotation tracking. It is never key material.
	KID string `json:"kid"`
	// Nonce is the AEAD nonce; it is not secret but MUST NOT be reused
	// with the same key, which seal generates fresh per call.
	Nonce []byte `json:"nonce"`
}

// SessionKeyBox is the L1 client-side E2EE seam. The consumer session key
// is supplied by the crypto-layers L1 infrastructure; this package
// consumes it to seal the result and never derives, stores, transports,
// or logs it. A different construction (e.g. libsodium sealed boxes) can
// be supplied behind this interface without touching the delivery flow.
type SessionKeyBox interface {
	// Seal encrypts plaintext under key, returning ciphertext and the
	// non-secret nonce.
	Seal(key, plaintext []byte) (ciphertext, nonce []byte, err error)
	// Open decrypts ciphertext under key and nonce.
	Open(key, ciphertext, nonce []byte) ([]byte, error)
}

// Gateway is the N (NestJS) routing boundary seam. It receives the
// encrypted envelope and routes it to the client; it never sees
// plaintext content.
type Gateway interface {
	Route(ctx context.Context, env GatewayEnvelope) error
}

// AESGCMBox is the default SessionKeyBox: an authenticated envelope
// (AES-256-GCM) over the 32-byte L1 session key.
//
// Construction note: crypto-layers.md §7 pins no primitive — the E2EE
// ADR chooses the construction. This is the minimal authenticated-
// envelope consumer that proves the encryption-before-gateway boundary;
// it is replaceable behind SessionKeyBox by the ADR-chosen box without
// changing EncryptResult or Deliver.
type AESGCMBox struct{}

// Seal implements SessionKeyBox.
func (AESGCMBox) Seal(key, plaintext []byte) ([]byte, []byte, error) {
	gcm, err := gcmFor(key)
	if err != nil {
		return nil, nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, fmt.Errorf("observability: generate nonce: %w", err)
	}
	return gcm.Seal(nil, nonce, plaintext, nil), nonce, nil
}

// Open implements SessionKeyBox.
func (AESGCMBox) Open(key, ciphertext, nonce []byte) ([]byte, error) {
	gcm, err := gcmFor(key)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, fmt.Errorf("observability: invalid nonce length %d", len(nonce))
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("observability: open result envelope: %w", err)
	}
	return plaintext, nil
}

func gcmFor(key []byte) (cipher.AEAD, error) {
	if len(key) != sessionKeyLen {
		return nil, ErrInvalidSessionKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("observability: cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("observability: AEAD: %w", err)
	}
	return gcm, nil
}

// EncryptResult marshals the tenant-scoped payload, seals it under the
// consumer session key, and returns the gateway-facing envelope. An
// encryption failure is returned as an error: the Stage 8 contract is
// "reject the response, flag for security review", never ship plaintext.
func EncryptResult(box SessionKeyBox, sessionKey []byte, sessionKeyID string, payload ResultPayload) (GatewayEnvelope, error) {
	if box == nil {
		return GatewayEnvelope{}, fmt.Errorf("observability: EncryptResult requires a non-nil SessionKeyBox")
	}
	plaintext, err := json.Marshal(payload)
	if err != nil {
		return GatewayEnvelope{}, fmt.Errorf("observability: marshal result payload: %w", err)
	}
	ciphertext, nonce, err := box.Seal(sessionKey, plaintext)
	if err != nil {
		return GatewayEnvelope{}, fmt.Errorf("observability: seal result: %w", err)
	}
	return GatewayEnvelope{Ciphertext: ciphertext, KID: sessionKeyID, Nonce: nonce}, nil
}

// Deliver encrypts the payload under the consumer session key and hands
// only the ciphertext envelope to the gateway. The gateway routes but
// never sees plaintext content (search-pipeline.md Stage 8).
//
// The returned envelope is the exact value passed to Route, so a caller
// can hand the same bytes to the client (which holds the session key) to
// decrypt.
func Deliver(ctx context.Context, gw Gateway, box SessionKeyBox, sessionKey []byte, sessionKeyID string, payload ResultPayload) (GatewayEnvelope, error) {
	env, err := EncryptResult(box, sessionKey, sessionKeyID, payload)
	if err != nil {
		return GatewayEnvelope{}, err
	}
	if gw == nil {
		return env, fmt.Errorf("observability: Deliver requires a non-nil gateway")
	}
	if err := gw.Route(ctx, env); err != nil {
		return env, fmt.Errorf("observability: gateway route: %w", err)
	}
	return env, nil
}
