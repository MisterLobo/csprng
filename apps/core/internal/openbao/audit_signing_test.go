package openbao

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/openbao/openbao/api/v2"
)

// auditSigningFake is a test seam that serves canned sign/verify responses
// for the audit-signing key path. It extends fakeLogical with sign/verify
// handling for the audit-signing key.
type auditSigningFake struct {
	*fakeLogical
	signCalls   []string
	verifyCalls []string
	// signErr, when non-nil, is returned from sign calls.
	signErr error
	// verifyValid is the value returned in the "valid" field of verify responses.
	verifyValid bool
	// verifyErr, when non-nil, is returned from verify calls.
	verifyErr error
	// keyVersion is the key_version returned in sign responses.
	keyVersion interface{}
}

func (f *auditSigningFake) Write(path string, data map[string]interface{}) (*api.Secret, error) {
	f.calls = append(f.calls, "WRITE "+path)
	if f.signErr != nil && strings.Contains(path, "/sign/audit-signing") {
		return nil, f.signErr
	}
	if strings.Contains(path, "/sign/") {
		f.signCalls = append(f.signCalls, path)
		input, _ := data["input"].(string)
		// Return a deterministic signature based on input for testing.
		return &api.Secret{Data: map[string]interface{}{
			"signature":   "vault:ed25519:" + base64.StdEncoding.EncodeToString([]byte("sig:"+input)),
			"key_version": f.keyVersion,
		}}, nil
	}
	if strings.Contains(path, "/verify/") {
		f.verifyCalls = append(f.verifyCalls, path)
		if f.verifyErr != nil {
			return nil, f.verifyErr
		}
		return &api.Secret{Data: map[string]interface{}{
			"valid": f.verifyValid,
		}}, nil
	}
	// Fall through to parent for other paths (keys create, etc.).
	return f.fakeLogical.Write(path, data)
}

func newAuditTestClient(f *auditSigningFake) *TransitClient {
	return &TransitClient{
		addr:  "https://test",
		token: "test",
		sysMount: func(path string, input *api.MountInput) error {
			return nil
		},
		sysUnmount: func(path string) error {
			return nil
		},
		logical: f,
	}
}

func TestEnsureAuditSigningKey(t *testing.T) {
	f := &auditSigningFake{fakeLogical: &fakeLogical{}}
	client := newAuditTestClient(f)
	if err := client.EnsureAuditSigningKey("acme"); err != nil {
		t.Fatalf("EnsureAuditSigningKey() error = %v", err)
	}
	// Must write to the audit-signing key path.
	found := false
	for _, call := range f.calls {
		if call == "WRITE acme/keys/audit-signing" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("EnsureAuditSigningKey: expected WRITE to acme/keys/audit-signing, calls=%v", f.calls)
	}
}

func TestEnsureAuditSigningKeyIdempotent(t *testing.T) {
	f := &auditSigningFake{fakeLogical: &fakeLogical{}}
	client := newAuditTestClient(f)
	// First call creates the key.
	if err := client.EnsureAuditSigningKey("acme"); err != nil {
		t.Fatalf("EnsureAuditSigningKey() first call error = %v", err)
	}
	// Second call should also succeed (idempotent).
	if err := client.EnsureAuditSigningKey("acme"); err != nil {
		t.Fatalf("EnsureAuditSigningKey() second call error = %v (should be idempotent)", err)
	}
}

func TestSignAuditRecord(t *testing.T) {
	f := &auditSigningFake{
		fakeLogical: &fakeLogical{},
		keyVersion:  float64(1),
	}
	client := newAuditTestClient(f)
	input := []byte(`{"action":"booking_created","actor_id":"u_9f3k"}`)
	sig, kid, err := client.SignAuditRecord("acme", input)
	if err != nil {
		t.Fatalf("SignAuditRecord() error = %v", err)
	}
	if sig == "" {
		t.Error("SignAuditRecord returned empty signature")
	}
	// Signature should be the vault:ed25519:<base64> format.
	if !strings.HasPrefix(sig, "vault:ed25519:") {
		t.Errorf("SignAuditRecord() signature = %q, want prefix 'vault:ed25519:'", sig)
	}
	// Kid should include the slug and version.
	if !strings.Contains(kid, "acme/audit-signing/") {
		t.Errorf("SignAuditRecord() kid = %q, want to contain 'acme/audit-signing/'", kid)
	}
	// Verify the sign call was made.
	if len(f.signCalls) != 1 {
		t.Errorf("SignAuditRecord: expected 1 sign call, got %d", len(f.signCalls))
	}
}

func TestSignAuditRecordEmptyInput(t *testing.T) {
	f := &auditSigningFake{
		fakeLogical: &fakeLogical{},
		keyVersion:  float64(1),
	}
	client := newAuditTestClient(f)
	// Empty input should still work (Transit handles it).
	sig, _, err := client.SignAuditRecord("acme", []byte{})
	if err != nil {
		t.Fatalf("SignAuditRecord() with empty input error = %v", err)
	}
	if sig == "" {
		t.Error("SignAuditRecord returned empty signature for empty input")
	}
}

func TestVerifyAuditSignatureValid(t *testing.T) {
	f := &auditSigningFake{
		fakeLogical: &fakeLogical{},
		verifyValid: true,
	}
	client := newAuditTestClient(f)
	input := []byte(`{"action":"booking_created"}`)
	sig := "vault:ed25519:dGVzdA=="
	valid, err := client.VerifyAuditSignature("acme", input, sig)
	if err != nil {
		t.Fatalf("VerifyAuditSignature() error = %v", err)
	}
	if !valid {
		t.Error("VerifyAuditSignature() = false, want true for valid signature")
	}
	// Verify the verify call was made.
	if len(f.verifyCalls) != 1 {
		t.Errorf("VerifyAuditSignature: expected 1 verify call, got %d", len(f.verifyCalls))
	}
}

func TestVerifyAuditSignatureInvalid(t *testing.T) {
	f := &auditSigningFake{
		fakeLogical: &fakeLogical{},
		verifyValid: false,
	}
	client := newAuditTestClient(f)
	input := []byte(`{"action":"booking_created"}`)
	sig := "vault:ed25519:dGVzdA=="
	valid, err := client.VerifyAuditSignature("acme", input, sig)
	if err != nil {
		t.Fatalf("VerifyAuditSignature() error = %v", err)
	}
	if valid {
		t.Error("VerifyAuditSignature() = true, want false for invalid signature")
	}
}

func TestSignVerifyRoundTrip(t *testing.T) {
	f := &auditSigningFake{
		fakeLogical: &fakeLogical{},
		keyVersion:  float64(1),
		verifyValid: true,
	}
	client := newAuditTestClient(f)
	input := []byte(`{"action":"booking_created","actor_id":"u_9f3k","outcome":"success"}`)
	sig, _, err := client.SignAuditRecord("acme", input)
	if err != nil {
		t.Fatalf("SignAuditRecord() error = %v", err)
	}
	valid, err := client.VerifyAuditSignature("acme", input, sig)
	if err != nil {
		t.Fatalf("VerifyAuditSignature() error = %v", err)
	}
	if !valid {
		t.Error("Sign→Verify round trip failed: signature should verify against same input")
	}
}

func TestSignAuditRecordPropagatesError(t *testing.T) {
	f := &auditSigningFake{
		fakeLogical: &fakeLogical{},
		signErr:     fmt.Errorf("transit unavailable"),
	}
	client := newAuditTestClient(f)
	_, _, err := client.SignAuditRecord("acme", []byte("test"))
	if err == nil {
		t.Error("SignAuditRecord() expected error, got nil")
	}
}

func TestVerifyAuditSignaturePropagatesError(t *testing.T) {
	f := &auditSigningFake{
		fakeLogical: &fakeLogical{},
		verifyErr:   fmt.Errorf("transit unavailable"),
	}
	client := newAuditTestClient(f)
	_, err := client.VerifyAuditSignature("acme", []byte("test"), "vault:ed25519:abc")
	if err == nil {
		t.Error("VerifyAuditSignature() expected error, got nil")
	}
}

func TestAuditSigningKidFormat(t *testing.T) {
	tests := []struct {
		name    string
		slug    string
		version interface{}
		want    string
	}{
		{"v1 float64", "acme", float64(1), "acme/audit-signing/v1"},
		{"v3 int", "acme", int(3), "acme/audit-signing/v3"},
		{"v2 int64", "acme", int64(2), "acme/audit-signing/v2"},
		{"v5 string", "acme", "5", "acme/audit-signing/v5"},
		{"missing version", "acme", nil, "acme/audit-signing/?"},
		{"empty string version", "acme", "", "acme/audit-signing/?"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := map[string]interface{}{}
			if tt.version != nil {
				data["key_version"] = tt.version
			}
			got := auditSigningKid(tt.slug, data)
			if got != tt.want {
				t.Errorf("auditSigningKid() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAuditSigningKeyPaths(t *testing.T) {
	// Verify the key path follows the tenant-scoped pattern.
	f := &auditSigningFake{fakeLogical: &fakeLogical{}}
	client := newAuditTestClient(f)

	// Ensure key.
	if err := client.EnsureAuditSigningKey("tenant-a"); err != nil {
		t.Fatalf("EnsureAuditSigningKey() error = %v", err)
	}
	// Sign.
	if _, _, err := client.SignAuditRecord("tenant-a", []byte("test")); err != nil {
		t.Fatalf("SignAuditRecord() error = %v", err)
	}
	// Verify.
	if _, err := client.VerifyAuditSignature("tenant-a", []byte("test"), "vault:ed25519:abc"); err != nil {
		t.Fatalf("VerifyAuditSignature() error = %v", err)
	}

	// All calls must be scoped to tenant-a.
	for _, call := range f.calls {
		if strings.HasPrefix(call, "WRITE ") && !strings.HasPrefix(call, "WRITE tenant-a/") {
			t.Errorf("call not tenant-scoped: %q", call)
		}
	}
}
