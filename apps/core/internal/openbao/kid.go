package openbao

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// Purpose is the per-tenant key purpose. Per TKT-124 / key-hierarchy-lifecycle.md
// KEKs are derived per purpose so that compromise of one purpose's KEK does not
// expose DEKs of another purpose.
type Purpose string

const (
	// PurposeIdentity covers stored PII (consumer/provider identity fields).
	PurposeIdentity Purpose = "identity"
	// PurposeStorage covers doc envelopes and general tenant storage.
	PurposeStorage Purpose = "storage"
	// PurposeAudit covers audit-log signing/verification.
	PurposeAudit Purpose = "audit"
	// PurposeBooking covers booking fields (slot metadata, notes).
	PurposeBooking Purpose = "booking"
	// PurposeMarket covers the tenant market restricted key (TKT-316s;
	// S2 ruling 2026-11-18 — the market purpose KEK is enrolled by
	// EnsurePerPurposeKeys like every other purpose).
	PurposeMarket Purpose = "market"
	// PurposeMarketPub covers the tenant market OAEP wrap-only public
	// half (TKT-316w; user ruling 2026-11-18, option (a)). Asymmetric
	// RSA-2048 sibling of PurposeMarket inside the tenant's own mount,
	// public-exportable, NEVER used for unwrap — the AEAD arm keeps
	// the context-AAD mint unwrap path unchanged.
	PurposeMarketPub Purpose = "market-pub"
)

// AllPurposes is the canonical purpose set, in declaration order.
var AllPurposes = []Purpose{PurposeIdentity, PurposeStorage, PurposeAudit, PurposeBooking, PurposeMarket, PurposeMarketPub}

// ValidatePurpose reports whether p is a recognized purpose.
func ValidatePurpose(p Purpose) error {
	for _, want := range AllPurposes {
		if p == want {
			return nil
		}
	}
	return fmt.Errorf("openbao: unknown purpose %q", string(p))
}

// Kid is the log-safe key identifier per key-hierarchy-lifecycle.md §2.2.
//
//	L2 KEK:       tenant/{tid}/kek/v{n}
//	L2 DEK:       tenant/{tid}/org/{oid}/deks/{purpose}/v{n}
//	L2 blind-idx: tenant/{tid}/org/{oid}/blind/{field}/{purpose}/v{n}
//
// Tid and Oid are opaque random IDs (e.g. t_9f3k, o_7q2m) — never slugs or
// names, so kid values are safe for logs, metrics, and traces.
type Kid struct {
	TenantID string
	OrgID    string
	Purpose  Purpose
	Version  uint32
}

// Validate confirms kid carries the fields required for its tier and that
// the tenant/org ids are well-formed (opaque random ids, ASCII only).
func (k Kid) Validate() error {
	if k.TenantID == "" {
		return fmt.Errorf("openbao: kid: tenant id is empty")
	}
	if err := validateOpaqueID("tenant", k.TenantID); err != nil {
		return err
	}
	if k.OrgID != "" {
		if err := validateOpaqueID("org", k.OrgID); err != nil {
			return err
		}
	}
	if err := ValidatePurpose(k.Purpose); err != nil {
		return err
	}
	return nil
}

// String returns the canonical kid text:
//
//	tenant/{tid}/org/{oid}/deks/{purpose}/v{n}
//	tenant/{tid}/kek/v{n}
//
// without the org segment when OrgID is empty (KEK form).
func (k Kid) String() string {
	if k.OrgID == "" {
		return fmt.Sprintf("tenant/%s/kek/%s/v%d", k.TenantID, k.Purpose, k.Version)
	}
	return fmt.Sprintf("tenant/%s/org/%s/deks/%s/v%d", k.TenantID, k.OrgID, k.Purpose, k.Version)
}

// validateOpaqueID enforces the ASCII opaque id rule: letters, digits,
// underscore, and hyphen only — no slugs (which might embed tenant names)
// or UTF-8, so kid stays log-safe and correlation-resistant.
func validateOpaqueID(label, id string) error {
	if id == "" {
		return fmt.Errorf("openbao: %s id is empty", label)
	}
	if len(id) > 64 {
		return fmt.Errorf("openbao: %s id %q exceeds 64 chars", label, id)
	}
	for i, r := range id {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '_' || r == '-':
		default:
			return fmt.Errorf("openbao: %s id %q has invalid character %q at position %d", label, id, string(r), i)
		}
	}
	return nil
}

// NOTE (TKT-124): the raw-TRK app-side HMAC helpers DeriveKEK and
// DeriveBlindIndexKey were deleted from production here. The TRK is
// non-exportable (see TransitClient.GenerateTRK), so raw TRK bytes are
// unavailable to application code and these helpers were dead in
// production. Test-only copies live in kek_test.go (a _test.go file is
// excluded from production builds by the Go toolchain) solely so the
// pre-existing DeriveKEK unit tests in openbao_test.go — owned outside
// this slice — keep compiling. Fully removing them requires updating
// openbao_test.go TestDeriveKEK / TestDeriveKEKDomainSeparation.
// Production KEK derivation MUST go through the Transit-derived
// per-purpose keys (TransitClient.EnsurePerPurposeKeys).

// TransitPath returns the OpenBao Transit mount path for a tenant's TRK.
//
// Per the existing provisioner convention (TKT-089), the transit engine is
// mounted AT <slug>/, so TransitPath returns "<slug>" — key URLs are then
// /v1/<slug>/keys/<slug> (no nested /transit/ segment).
func TransitPath(slug string) string {
	return slug
}

// KeyName returns the canonical Transit key name for the TRK of a tenant
// slug: "<slug>" (matches the existing provisioner's create shape).
func KeyName(slug string) string {
	return slug
}

// WrapRequest is the payload for a Transit wrap operation.
type WrapRequest struct {
	// Plaintext is the DEK bytes to wrap (base64 in JSON).
	Plaintext string `json:"plaintext"`
	// Context is optional additional authenticated data (base64), e.g. the
	// kid string to bind the wrap to a specific key scope.
	Context string `json:"context,omitempty"`
}

// UnwrapRequest is the payload for a Transit unwrap operation.
type UnwrapRequest struct {
	// Ciphertext is the wrapped DEK (base64 in JSON).
	Ciphertext string `json:"ciphertext"`
	// Context must match the context used during wrap, if any.
	Context string `json:"context,omitempty"`
}

// WrapPayload serializes plaintext + optional context into a JSON wrap body
// for the Transit /v1/<mount>/wrap endpoint.
func WrapPayload(plaintext []byte, context string) ([]byte, error) {
	req := WrapRequest{
		Plaintext: base64.StdEncoding.EncodeToString(plaintext),
	}
	if context != "" {
		req.Context = base64.StdEncoding.EncodeToString([]byte(context))
	}
	return json.Marshal(req)
}

// UnwrapPayload serializes ciphertext + optional context into a JSON unwrap
// body for the Transit /v1/<mount>/unwrap endpoint.
func UnwrapPayload(ciphertext []byte, context string) ([]byte, error) {
	req := UnwrapRequest{
		Ciphertext: base64.StdEncoding.EncodeToString(ciphertext),
	}
	if context != "" {
		req.Context = base64.StdEncoding.EncodeToString([]byte(context))
	}
	return json.Marshal(req)
}

// DecodeBase64 decodes a base64 string (wrap payloads always use standard
// encoding with padding). It tolerates missing padding.
func DecodeBase64(s string) ([]byte, error) {
	if m := len(s) % 4; m != 0 {
		s += strings.Repeat("=", 4-m)
	}
	return base64.StdEncoding.DecodeString(s)
}

// EncodeBase64 base64-encodes bytes for JSON transport.
func EncodeBase64(b []byte) string {
	return base64.StdEncoding.EncodeToString(b)
}

// Hex encodes bytes as lowercase hex (for log-safe identifiers).
func Hex(b []byte) string {
	return hex.EncodeToString(b)
}

// HKDF-derive a per-DEK wrapping key from KEK + kid, so that even within a
// single purpose, each DEK is wrapped by a distinct key.
//
//	DEK-Wrap-Key(kid) = HMAC-SHA256(kek, "csprng|dek-wrap|" || kid)
//
// This prevents wrap-replay attacks across (org, purpose) pairs within the
// same tenant.
func DeriveDEKWrappingKey(kek []byte, kid string) []byte {
	mac := hmac.New(sha256.New, kek)
	mac.Write([]byte("csprng|dek-wrap|" + kid))
	return mac.Sum(nil)
}
