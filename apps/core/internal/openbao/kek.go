package openbao

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// PerPurposeKeyName returns the Transit key name for a per-purpose KEK.
// The format is "<slug>-<purpose>" (e.g. "acme-identity").
func PerPurposeKeyName(slug string, purpose Purpose) string {
	return fmt.Sprintf("%s-%s", slug, purpose)
}

// EnsurePerPurposeKeys creates derived Transit keys for each purpose so that
// DEK wrap/unwrap operations are scoped per purpose. Per key-hierarchy-lifecycle.md §3.1,
// KEKs are derived per purpose from TRK for key isolation.
//
// The derived keys are created at /v1/<slug>/keys/<slug>-<purpose> with
// type=aes256-gcm96 and derived=true. This allows OpenBao to derive per-purpose
// keys from the TRK without exporting the TRK material.
func (c *TransitClient) EnsurePerPurposeKeys(slug string) error {
	for _, purpose := range AllPurposes {
		keyName := PerPurposeKeyName(slug, purpose)
		_, err := c.logical.Write(fmt.Sprintf("%s/keys/%s", slug, keyName), map[string]interface{}{
			"type":    "aes256-gcm96",
			"derived": true,
		})
		if err != nil && !keyExistsError(err) {
			return fmt.Errorf("ensure purpose key %q: %w", purpose, err)
		}
	}
	return nil
}

// DestroyPerPurposeKeys destroys all per-purpose KEKs for a tenant slug.
// This is called during offboard ceremony after the TRK is destroyed.
func (c *TransitClient) DestroyPerPurposeKeys(slug string) error {
	for _, purpose := range AllPurposes {
		keyName := PerPurposeKeyName(slug, purpose)
		_, err := c.logical.Write(fmt.Sprintf("%s/keys/%s/destroy", slug, keyName), nil)
		if err != nil {
			return fmt.Errorf("destroy purpose key %q: %w", purpose, err)
		}
	}
	return nil
}

// RotatePerPurposeKeys rotates all per-purpose KEKs for a tenant slug.
// This is called during TRK rotation to ensure KEKs are derived from the
// latest TRK version.
func (c *TransitClient) RotatePerPurposeKeys(slug string) error {
	for _, purpose := range AllPurposes {
		keyName := PerPurposeKeyName(slug, purpose)
		_, err := c.logical.Write(fmt.Sprintf("%s/keys/%s/rotate", slug, keyName), nil)
		if err != nil {
			return fmt.Errorf("rotate purpose key %q: %w", purpose, err)
		}
	}
	return nil
}

// WrapDEKForPurpose wraps a plaintext DEK under the per-purpose KEK.
// The kid is used as the wrap context to bind the DEK to a specific
// (tenant, org, purpose, version) scope. This prevents wrap-replay attacks
// across different (org, purpose) pairs within the same tenant.
func (c *TransitClient) WrapDEKForPurpose(slug string, kid Kid, plaintextDEK []byte) ([]byte, error) {
	if err := kid.Validate(); err != nil {
		return nil, fmt.Errorf("wrap DEK for purpose: invalid kid: %w", err)
	}
	if len(plaintextDEK) == 0 {
		return nil, fmt.Errorf("wrap DEK for purpose: plaintext DEK is empty")
	}
	keyName := PerPurposeKeyName(slug, kid.Purpose)
	data := map[string]interface{}{
		"plaintext": EncodeBase64(plaintextDEK),
		"context":   EncodeBase64([]byte(kid.String())),
	}
	secret, err := c.logical.Write(fmt.Sprintf("%s/wrap/%s", slug, keyName), data)
	if err != nil {
		return nil, fmt.Errorf("wrap DEK for purpose: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return nil, fmt.Errorf("wrap DEK for purpose: empty response")
	}
	ct, ok := secret.Data["ciphertext"].(string)
	if !ok {
		return nil, fmt.Errorf("wrap DEK for purpose: no ciphertext in response")
	}
	return []byte(ct), nil
}

// UnwrapDEKForPurpose unwraps a ciphertext DEK under the per-purpose KEK.
// The kid must match the kid used during wrap (same tenant, org, purpose,
// and version).
func (c *TransitClient) UnwrapDEKForPurpose(slug string, kid Kid, ciphertextDEK []byte) ([]byte, error) {
	if err := kid.Validate(); err != nil {
		return nil, fmt.Errorf("unwrap DEK for purpose: invalid kid: %w", err)
	}
	if len(ciphertextDEK) == 0 {
		return nil, fmt.Errorf("unwrap DEK for purpose: ciphertext is empty")
	}
	keyName := PerPurposeKeyName(slug, kid.Purpose)
	data := map[string]interface{}{
		"ciphertext": EncodeBase64(ciphertextDEK),
		"context":   EncodeBase64([]byte(kid.String())),
	}
	secret, err := c.logical.Write(fmt.Sprintf("%s/unwrap/%s", slug, keyName), data)
	if err != nil {
		return nil, fmt.Errorf("unwrap DEK for purpose: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return nil, fmt.Errorf("unwrap DEK for purpose: empty response")
	}
	pt, ok := secret.Data["plaintext"].(string)
	if !ok {
		return nil, fmt.Errorf("unwrap DEK for purpose: no plaintext in response")
	}
	return DecodeBase64(pt)
}

// TRKInfo holds metadata about a tenant's TRK read from OpenBao Transit.
type TRKInfo struct {
	// LatestVersion is the current key version (post-rotation).
	LatestVersion uint32
	// MinAvailableVersion is the oldest version still available for decrypt.
	MinAvailableVersion uint32
	// MinDecryptionVersion is the minimum version allowed for decryption.
	MinDecryptionVersion uint32
	// CreatedTime is when the TRK was first created.
	CreatedTime time.Time
}

// ReadTRK reads the TRK metadata from OpenBao Transit at
// /v1/<slug>/keys/<slug>. Returns nil info + nil error if the key does
// not exist (idempotent re-read before create).
func (c *TransitClient) ReadTRK(slug string) (*TRKInfo, error) {
	secret, err := c.logical.Read(fmt.Sprintf("%s/keys/%s", slug, slug))
	if err != nil {
		return nil, fmt.Errorf("read TRK: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return nil, nil
	}
	info := &TRKInfo{}
	if v, ok := secret.Data["latest_version"].(json.Number); ok {
		if n, err := v.Int64(); err == nil {
			info.LatestVersion = uint32(n)
		}
	}
	if v, ok := secret.Data["min_available_version"].(json.Number); ok {
		if n, err := v.Int64(); err == nil {
			info.MinAvailableVersion = uint32(n)
		}
	}
	if v, ok := secret.Data["min_decryption_version"].(json.Number); ok {
		if n, err := v.Int64(); err == nil {
			info.MinDecryptionVersion = uint32(n)
		}
	}
	if ts, ok := secret.Data["created_time"].(string); ok {
		if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
			info.CreatedTime = t
		}
	}
	return info, nil
}

// keyExistsError reports whether err is a Transit "key already exists" error.
func keyExistsError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return containsAny(msg, "key already exists", "already exists")
}

// containsAny reports whether s contains any of the substrings.
func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if sub != "" && strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
