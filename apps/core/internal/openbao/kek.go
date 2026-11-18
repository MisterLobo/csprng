package openbao

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// PerPurposeKeyName returns the Transit key name for a per-purpose KEK.
// The format is "<slug>-<purpose>" (e.g. "acme-identity").
func PerPurposeKeyName(slug string, purpose Purpose) string {
	return fmt.Sprintf("%s-%s", slug, purpose)
}

// purposeCreationSpecs is the ONE named Purpose→creation-spec map both
// key-creation lanes ride (this package's EnsurePerPurposeKeys and the
// legacy provisioner loop via PerPurposeKeySpec). It is indexed by Purpose
// and never falls through: market-pub is created as rsa-2048 and
// non-derived (Transit refuses a context parameter on non-derived keys;
// the RSA arm is wrap-only and carries no AAD at any call site), and every
// sibling purpose keeps aes256-gcm96 + derived=true byte-identically.
var purposeCreationSpecs = map[Purpose]map[string]interface{}{
	PurposeIdentity:  {"type": "aes256-gcm96", "derived": true},
	PurposeStorage:   {"type": "aes256-gcm96", "derived": true},
	PurposeAudit:     {"type": "aes256-gcm96", "derived": true},
	PurposeBooking:   {"type": "aes256-gcm96", "derived": true},
	PurposeMarket:    {"type": "aes256-gcm96", "derived": true},
	PurposeMarketPub: {"type": "rsa-2048", "derived": false},
}

// PerPurposeKeySpec returns the Transit create body for a purpose's key.
// Fail-closed: a purpose with no spec is an error, never a default — the
// two creation lanes cannot drift which arm gets which type. The returned
// map is a fresh copy; callers must not mutate the shared spec.
func PerPurposeKeySpec(p Purpose) (map[string]interface{}, error) {
	spec, ok := purposeCreationSpecs[p]
	if !ok {
		return nil, fmt.Errorf("openbao: no creation spec for purpose %q", string(p))
	}
	body := make(map[string]interface{}, len(spec))
	for k, v := range spec {
		body[k] = v
	}
	return body, nil
}

// EnsurePerPurposeKeys creates the per-purpose Transit keys so that
// DEK wrap/unwrap operations are scoped per purpose. Per
// key-hierarchy-lifecycle.md §3.1, KEKs are derived per purpose from TRK
// for key isolation.
//
// The keys are created at /v1/<slug>/keys/<slug>-<purpose> with the
// per-purpose creation spec from PerPurposeKeySpec: every purpose but
// market-pub is created type=aes256-gcm96, derived=true, which allows
// OpenBao to derive per-purpose keys from the TRK without exporting the
// TRK material. The market-pub arm (TKT-316w) is created type=rsa-2048,
// derived=false — non-derived by necessity (Transit refuses a context
// parameter on non-derived keys) — and is wrap-only: it never unwraps and
// never carries AAD.
//
// Non-exportable TRK note (TKT-124): the TRK never leaves OpenBao
// Transit, so raw TRK bytes are unavailable to application code in
// production (see doc.go hierarchy notes). The app-side HMAC helpers
// DeriveKEK / DeriveBlindIndexKey therefore cannot be fed production TRK
// material and live ONLY as test helpers in kek_test.go (a _test.go file
// is excluded from production builds by the Go toolchain) — production
// wrapping MUST go through these Transit-derived per-purpose keys.
// Deletion follow-up for the supervisor: fully removing those helpers
// requires updating openbao_test.go TestDeriveKEK and
// TestDeriveKEKDomainSeparation (not owned by this slice).
func (c *TransitClient) EnsurePerPurposeKeys(slug string) error {
	for _, purpose := range AllPurposes {
		keyName := PerPurposeKeyName(slug, purpose)
		spec, err := PerPurposeKeySpec(purpose)
		if err != nil {
			return err
		}
		if _, err := c.logical.Write(fmt.Sprintf("%s/keys/%s", slug, keyName), spec); err != nil && !keyExistsError(err) {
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
//
// Live Transit wire contract (mirrors TransitClient.WrapDEK): the
// plaintext parameter is base64-encoded, the kid context is base64-encoded
// per Transit's convention for derived keys, and the response ciphertext
// is a raw "vault:vN:..." string returned VERBATIM as raw string bytes
// (NOT re-encoded). Callers must persist it opaquely and hand it back to
// UnwrapDEKForPurpose unchanged.
func (c *TransitClient) WrapDEKForPurpose(slug string, kid Kid, plaintextDEK []byte) ([]byte, error) {
	if err := kid.Validate(); err != nil {
		return nil, fmt.Errorf("wrap DEK for purpose: invalid kid: %w", err)
	}
	if kid.Purpose == PurposeMarketPub {
		// The market-pub arm is RSA-2048, non-derived, wrap-only and
		// never carries AAD: Transit refuses a context parameter on
		// non-derived keys. Refuse here rather than forward a context
		// the arm cannot accept.
		return nil, fmt.Errorf("wrap DEK for purpose: purpose %q is wrap-only public material and accepts no context-bound wrap", PurposeMarketPub)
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
//
// Live Transit wire contract (mirrors TransitClient.UnwrapDEK + Decrypt):
// the ciphertext parameter is the raw "vault:vN:..." string returned by
// WrapDEKForPurpose and MUST be sent verbatim — base64-encoding it first
// double-encodes (the vault: prefix is not base64) and live Transit
// rejects it. The response plaintext IS base64 and is decoded here. The
// kid context, when set, is base64-encoded per Transit's convention for
// derived keys.
func (c *TransitClient) UnwrapDEKForPurpose(slug string, kid Kid, ciphertextDEK []byte) ([]byte, error) {
	if err := kid.Validate(); err != nil {
		return nil, fmt.Errorf("unwrap DEK for purpose: invalid kid: %w", err)
	}
	if kid.Purpose == PurposeMarketPub {
		// Unwrap never touches the RSA arm (ADR-041c D5.3 custody rides
		// the derived AEAD arm). Fail closed before any context bytes
		// reach Transit.
		return nil, fmt.Errorf("unwrap DEK for purpose: purpose %q never unwraps", PurposeMarketPub)
	}
	if len(ciphertextDEK) == 0 {
		return nil, fmt.Errorf("unwrap DEK for purpose: ciphertext is empty")
	}
	keyName := PerPurposeKeyName(slug, kid.Purpose)
	data := map[string]interface{}{
		"ciphertext": string(ciphertextDEK),
		"context":    EncodeBase64([]byte(kid.String())),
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
	decoded, err := base64.StdEncoding.DecodeString(pt)
	if err != nil {
		return nil, fmt.Errorf("unwrap DEK for purpose decode: %w", err)
	}
	return decoded, nil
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
	if v, ok := trkVersionUint32(secret.Data["latest_version"]); ok {
		info.LatestVersion = v
	}
	if v, ok := trkVersionUint32(secret.Data["min_available_version"]); ok {
		info.MinAvailableVersion = v
	}
	if v, ok := trkVersionUint32(secret.Data["min_decryption_version"]); ok {
		info.MinDecryptionVersion = v
	}
	if ts, ok := secret.Data["created_time"].(string); ok {
		if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
			info.CreatedTime = t
		}
	}
	return info, nil
}

// trkVersionUint32 coerces a Transit key-metadata version field to uint32.
//
// The OpenBao HTTP API decodes JSON numbers as float64 by default (json.Number
// only appears with a UseNumber decoder), and test doubles may serve string
// or integer shapes. Negative, fractional, overflowing, or unparseable values
// report ok=false so the caller leaves the field at zero instead of silently
// wrapping.
func trkVersionUint32(v interface{}) (uint32, bool) {
	switch n := v.(type) {
	case json.Number:
		if i, err := n.Int64(); err == nil && i >= 0 && i <= math.MaxUint32 {
			return uint32(i), true
		}
	case float64:
		if n >= 0 && n <= math.MaxUint32 && n == math.Trunc(n) {
			return uint32(n), true
		}
	case float32:
		f := float64(n)
		if f >= 0 && f <= math.MaxUint32 && f == math.Trunc(f) {
			return uint32(f), true
		}
	case int:
		if n >= 0 && int64(n) <= math.MaxUint32 {
			return uint32(n), true
		}
	case int64:
		if n >= 0 && n <= math.MaxUint32 {
			return uint32(n), true
		}
	case uint64:
		if n <= math.MaxUint32 {
			return uint32(n), true
		}
	case string:
		if i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil && i >= 0 && i <= math.MaxUint32 {
			return uint32(i), true
		}
	}
	return 0, false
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
