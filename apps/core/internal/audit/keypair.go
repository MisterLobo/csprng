// Package audit provides an append-only, signed audit trail for csprng/core
// (TKT-126).
//
// # Responsibilities
//
//   - Log state-changing operations with Ed25519 signing for tamper evidence
//   - Transactional outbox write for the Phase 4 JetStream relay
//   - Verify stored records against their signatures
//
// # Signing
//
// Audit signing uses OpenBao Transit on the tenant's Transit mount
// (<slug>/keys/audit-signing). Each tenant has its own Ed25519 signing
// key (tenant-scoped, L2). The private key never leaves Transit.
//
// # Tenant scoping
//
// All operations are tenant-scoped (L2). The Transit signing key lives at
// <slug>/keys/audit-signing. This provides cryptographic separation: a
// compromised tenant key only affects that tenant's audit trail.
package audit

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// KeyPair represents an Ed25519 signing keypair with a unique identifier.
//
// NOTE: This struct and associated helpers are retained for testing and
// verification utilities. In production, audit signing is performed by
// OpenBao Transit (internal/openbao.TransitClient.SignAuditRecord /
// VerifyAuditSignature). KeyPair may be used by tests to validate the
// Transit implementation against known Ed25519 vectors.
type KeyPair struct {
	// KID is the key identifier (SHA-256 of the public key, hex-encoded).
	// Stored alongside audit records to identify which key signed them.
	KID string
	// PrivateKey is the Ed25519 private key (64 bytes).
	PrivateKey ed25519.PrivateKey
	// PublicKey is the Ed25519 public key (32 bytes).
	PublicKey ed25519.PublicKey
	// CreatedAt is when the keypair was generated.
	CreatedAt time.Time
}

// GenerateKeypair generates a new Ed25519 keypair with a unique identifier.
//
// The key identifier (KID) is derived as SHA-256(public_key) hex-encoded.
// This ensures the KID is deterministic and collision-resistant.
func GenerateKeypair() (*KeyPair, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("audit: generate Ed25519 key: %w", err)
	}

	// Derive KID from public key hash (deterministic, collision-resistant)
	kidBytes := sha256.Sum256(pub)
	kid := hex.EncodeToString(kidBytes[:])

	return &KeyPair{
		KID:        kid,
		PrivateKey: priv,
		PublicKey:  pub,
		CreatedAt:  time.Now().UTC(),
	}, nil
}

// PrivateKeyBytes returns the raw private key bytes (64 bytes).
func (kp *KeyPair) PrivateKeyBytes() []byte {
	return []byte(kp.PrivateKey)
}

// PublicKeyBytes returns the raw public key bytes (32 bytes).
func (kp *KeyPair) PublicKeyBytes() []byte {
	return []byte(kp.PublicKey)
}

// Sign signs the given message with the private key.
//
// NOTE: This is a local signing utility for testing. Production audit signing
// is delegated to OpenBao Transit via TransitClient.SignAuditRecord.
func (kp *KeyPair) Sign(message []byte) []byte {
	return ed25519.Sign(kp.PrivateKey, message)
}

// Verify verifies a signature against a message using the public key.
//
// NOTE: This is a local verification utility for testing. Production audit
// verification is delegated to OpenBao Transit via
// TransitClient.VerifyAuditSignature.
func (kp *KeyPair) Verify(message, signature []byte) bool {
	return ed25519.Verify(kp.PublicKey, message, signature)
}

// Signer is the interface for signing audit records.
// Implementations MUST be thread-safe.
type Signer interface {
	// Sign signs the canonical form of an audit record and returns
	// the signature as a base64-encoded string.
	Sign(canonical []byte) (string, error)
	// KID returns the key identifier of the signing key.
	KID() string
}

// ed25519Signer implements Signer using an Ed25519 keypair.
type ed25519Signer struct {
	kp *KeyPair
}

// NewSigner creates a new Signer from a KeyPair.
func NewSigner(kp *KeyPair) Signer {
	return &ed25519Signer{kp: kp}
}

// Sign signs the canonical form and returns a hex-encoded signature.
func (s *ed25519Signer) Sign(canonical []byte) (string, error) {
	sig := s.kp.Sign(canonical)
	return hex.EncodeToString(sig), nil
}

// KID returns the key identifier.
func (s *ed25519Signer) KID() string {
	return s.kp.KID
}

// VerifySignature verifies a hex-encoded signature against a message
// using the given public key bytes.
func VerifySignature(publicKey []byte, message []byte, signatureHex string) (bool, error) {
	sig, err := hex.DecodeString(signatureHex)
	if err != nil {
		return false, fmt.Errorf("audit: decode signature: %w", err)
	}
	if len(publicKey) != ed25519.PublicKeySize {
		return false, fmt.Errorf("audit: invalid public key size: %d", len(publicKey))
	}
	return ed25519.Verify(publicKey, message, sig), nil
}
