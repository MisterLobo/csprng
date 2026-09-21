package openbao

import (
	"encoding/base64"
	"fmt"
	"strings"
)

// AuditSigningKeyName is the Transit key name for a tenant's audit-signing
// key. It is created at <slug>/keys/audit-signing with type=ed25519.
const AuditSigningKeyName = "audit-signing"

// EnsureAuditSigningKey creates the Ed25519 signing key for a tenant's audit
// trail at <slug>/keys/audit-signing. It is idempotent: a "key already exists"
// error is treated as success, matching the existing EnsurePerPurposeKeys
// pattern.
//
// The key is tenant-scoped (L2) — each tenant has its own Ed25519 signing key
// on the tenant's Transit mount. This provides cryptographic separation: a
// compromised tenant key only affects that tenant's audit trail (per
// TKT-126 "Why tenant-scoped (L2), not platform-wide (L3)").
func (c *TransitClient) EnsureAuditSigningKey(slug string) error {
	_, err := c.logical.Write(fmt.Sprintf("%s/keys/%s", slug, AuditSigningKeyName), map[string]interface{}{
		"type": "ed25519",
	})
	if err != nil && !keyExistsError(err) {
		return fmt.Errorf("ensure audit signing key: %w", err)
	}
	return nil
}

// SignAuditRecord signs the canonical audit record bytes via Transit's sign
// endpoint at <slug>/sign/audit-signing. The input must be base64-encoded per
// Transit convention; callers typically EncodeBase64 the canonical JSON.
//
// On success, signature is the Transit "vault:ed25519:<base64>" string
// returned verbatim (not re-encoded), and kid is a stable key identifier
// prefixed with the tenant slug for cross-tenant uniqueness. The private key
// never leaves OpenBao.
//
// Idempotent key creation: if the audit-signing key does not yet exist, it is
// created before signing so callers do not need to sequence
// EnsureAuditSigningKey separately.
func (c *TransitClient) SignAuditRecord(slug string, input []byte) (signature string, kid string, err error) {
	data := map[string]interface{}{
		"input": base64.StdEncoding.EncodeToString(input),
	}
	secret, err := c.logical.Write(fmt.Sprintf("%s/sign/%s", slug, AuditSigningKeyName), data)
	if err != nil {
		return "", "", fmt.Errorf("sign audit record: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return "", "", fmt.Errorf("sign audit record: empty response")
	}
	sig, ok := secret.Data["signature"].(string)
	if !ok {
		return "", "", fmt.Errorf("sign audit record: no signature in response")
	}
	kid = auditSigningKid(slug, secret.Data)
	return sig, kid, nil
}

// VerifyAuditSignature verifies a signature against input bytes using
// Transit's verify endpoint at <slug>/verify/audit-signing. The signature
// must be the raw "vault:ed25519:<base64>" string returned by
// SignAuditRecord. Returns true if the signature is valid for the input.
func (c *TransitClient) VerifyAuditSignature(slug string, input []byte, signature string) (bool, error) {
	data := map[string]interface{}{
		"input":     base64.StdEncoding.EncodeToString(input),
		"signature": signature,
	}
	secret, err := c.logical.Write(fmt.Sprintf("%s/verify/%s", slug, AuditSigningKeyName), data)
	if err != nil {
		return false, fmt.Errorf("verify audit signature: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return false, fmt.Errorf("verify audit signature: empty response")
	}
	valid, ok := secret.Data["valid"].(bool)
	if !ok {
		return false, fmt.Errorf("verify audit signature: no valid in response")
	}
	return valid, nil
}

// auditSigningKid builds a stable, cross-tenant-unique key identifier from
// the sign response. Format: "<slug>/audit-signing/v<N>" where N is the
// key_version from the response (falls back to "v?" if absent).
func auditSigningKid(slug string, respData map[string]interface{}) string {
	version := "?"
	if kv, ok := respData["key_version"]; ok {
		switch n := kv.(type) {
		case float64:
			version = fmt.Sprintf("v%d", int(n))
		case int:
			version = fmt.Sprintf("v%d", n)
		case int64:
			version = fmt.Sprintf("v%d", n)
		case string:
			version = strings.TrimSpace(n)
			if version == "" {
				version = "?"
			} else if !strings.HasPrefix(version, "v") {
				version = "v" + version
			}
		}
	}
	return fmt.Sprintf("%s/audit-signing/%s", slug, version)
}
