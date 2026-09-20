package openbao

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/openbao/openbao/api/v2"
)

// fakeLogical is a test seam for the openbao/api.Logical interface.
type fakeLogical struct {
	calls     []string
	keyExists bool
	rotated   bool
	destroyed bool

	// TKT-138 export stub for the signal-assertion key.
	// signalKeyExists makes create on transit/keys/signal-assertion
	// fail with "key already exists" (already-exists no-op path).
	signalKeyExists bool
	// signalWriteErr, when non-nil, is returned from create on
	// transit/keys/signal-assertion (e.g. AlreadyExists spelling,
	// or a hard failure the ensure must propagate).
	signalWriteErr error
	// signalKeyParams captures the create payload so tests can pin
	// type=hmac + exportable=true.
	signalKeyParams map[string]interface{}
	// signalExportKey is the raw key bytes served on the export
	// read path; nil serves a fixed 32B default.
	signalExportKey []byte
	// signalExportVersions, when non-nil, replaces the single-version
	// export payload (version name -> base64 material) to pin
	// latest-version selection.
	signalExportVersions map[string]interface{}
	// signalExportErr, when non-nil, is returned from the export read.
	signalExportErr error
	// signalExportMalformed selects a malformed export shape:
	// "" (ok), "no-keys", "not-a-map", "bad-base64",
	// "non-string-material", "wrong-size", "empty-response".
	signalExportMalformed string
}

func (f *fakeLogical) Write(path string, data map[string]interface{}) (*api.Secret, error) {
	f.calls = append(f.calls, "WRITE "+path)
	secret := &api.Secret{Data: map[string]interface{}{}}
	switch {
	case strings.Contains(path, "/wrap/"):
		// Wrap returns a fake ciphertext that is base64 of "wrapped:<plaintext base64>"
		pt, _ := data["plaintext"].(string)
		secret.Data["ciphertext"] = base64.StdEncoding.EncodeToString([]byte("wrapped:" + pt))
	case strings.Contains(path, "/unwrap/"):
		// Unwrap returns base64-encoded plaintext.
		ct, _ := data["ciphertext"].(string)
		// The input ciphertext is base64("wrapped:<base64 pt>"); we just return the original pt as base64.
		decoded, err := base64.StdEncoding.DecodeString(ct)
		if err != nil {
			return nil, err
		}
		// Simulate unwrap: return base64 of "unwrapped:<inner>"
		inner := strings.TrimPrefix(string(decoded), "wrapped:")
		secret.Data["plaintext"] = inner
	case strings.Contains(path, "/hmac/"):
		secret.Data["hmac"] = "hmac:" + data["input"].(string)
	case strings.Contains(path, "/verify/"):
		secret.Data["valid"] = true
	case strings.Contains(path, "/encrypt/"):
		pt, _ := data["plaintext"].(string)
		secret.Data["ciphertext"] = base64.StdEncoding.EncodeToString([]byte("enc:" + pt))
	case strings.Contains(path, "/decrypt/"):
		ct, _ := data["ciphertext"].(string)
		decoded, _ := base64.StdEncoding.DecodeString(ct)
		inner := strings.TrimPrefix(string(decoded), "enc:")
		secret.Data["plaintext"] = inner
	case strings.Contains(path, "/rotate"):
		f.rotated = true
	case strings.Contains(path, "/destroy"):
		f.destroyed = true
	case strings.HasSuffix(path, "/keys/acme"):
		if f.keyExists {
			return nil, fmt.Errorf("key already exists")
		}
	case path == "transit/keys/signal-assertion":
		f.signalKeyParams = data
		if f.signalWriteErr != nil {
			return nil, f.signalWriteErr
		}
		if f.signalKeyExists {
			return nil, fmt.Errorf("key already exists")
		}
	}
	return secret, nil
}

func (f *fakeLogical) Read(path string) (*api.Secret, error) {
	f.calls = append(f.calls, "READ "+path)
	if path == "transit/export/hmac-key/signal-assertion" {
		if f.signalExportErr != nil {
			return nil, f.signalExportErr
		}
		switch f.signalExportMalformed {
		case "empty-response":
			return nil, nil
		case "no-keys":
			return &api.Secret{Data: map[string]interface{}{"name": "signal-assertion"}}, nil
		case "not-a-map":
			return &api.Secret{Data: map[string]interface{}{"keys": "nope"}}, nil
		case "bad-base64":
			return &api.Secret{Data: map[string]interface{}{"keys": map[string]interface{}{"1": "!!!not-base64!!!"}}}, nil
		case "non-string-material":
			return &api.Secret{Data: map[string]interface{}{"keys": map[string]interface{}{"1": 42}}}, nil
		case "wrong-size":
			return &api.Secret{Data: map[string]interface{}{"keys": map[string]interface{}{"1": base64.StdEncoding.EncodeToString([]byte("short"))}}}, nil
		}
		if f.signalExportVersions != nil {
			return &api.Secret{Data: map[string]interface{}{"keys": f.signalExportVersions}}, nil
		}
		key := f.signalExportKey
		if key == nil {
			key = []byte("0123456789abcdef0123456789abcdef")
		}
		return &api.Secret{Data: map[string]interface{}{
			"name": "signal-assertion",
			"type": "hmac",
			"keys": map[string]interface{}{"1": base64.StdEncoding.EncodeToString(key)},
		}}, nil
	}
	secret := &api.Secret{Data: map[string]interface{}{}}
	if strings.HasPrefix(path, "secret/") {
		secret.Data["data"] = map[string]interface{}{"key": "value"}
	}
	return secret, nil
}

func (f *fakeLogical) Delete(path string) (*api.Secret, error) {
	f.calls = append(f.calls, "DELETE "+path)
	return &api.Secret{}, nil
}

// newTestClient builds a TransitClient with a fake logical backend.
func newTestClient(f *fakeLogical) *TransitClient {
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
		timeout: 5 * time.Second,
	}
}

func TestKidString(t *testing.T) {
	tests := []struct {
		name string
		kid  Kid
		want string
	}{
		{"KEK (no org)", Kid{TenantID: "t_9f3k", Purpose: PurposeIdentity, Version: 1}, "tenant/t_9f3k/kek/identity/v1"},
		{"DEK (with org)", Kid{TenantID: "t_9f3k", OrgID: "o_7q2m", Purpose: PurposeBooking, Version: 3}, "tenant/t_9f3k/org/o_7q2m/deks/booking/v3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.kid.String(); got != tt.want {
				t.Errorf("Kid.String() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestKidValidate(t *testing.T) {
	tests := []struct {
		name    string
		kid     Kid
		wantErr bool
	}{
		{"valid KEK", Kid{TenantID: "t_9f3k", Purpose: PurposeIdentity, Version: 1}, false},
		{"valid DEK", Kid{TenantID: "t_9f3k", OrgID: "o_7q2m", Purpose: PurposeBooking, Version: 1}, false},
		{"empty tenant", Kid{TenantID: "", Purpose: PurposeIdentity}, true},
		{"bad tenant id", Kid{TenantID: "tenant name", Purpose: PurposeIdentity}, true},
		{"unknown purpose", Kid{TenantID: "t_9f3k", Purpose: Purpose("unknown")}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.kid.Validate(); (err != nil) != tt.wantErr {
				t.Errorf("Kid.Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestDeriveKEK(t *testing.T) {
	trk := []byte("test-trk-bytes-32bytes-for-aes-256")
	for _, tt := range []struct {
		name    string
		trk     []byte
		purpose Purpose
		wantErr bool
	}{
		{"identity", trk, PurposeIdentity, false},
		{"storage", trk, PurposeStorage, false},
		{"audit", trk, PurposeAudit, false},
		{"booking", trk, PurposeBooking, false},
		{"empty trk", nil, PurposeIdentity, true},
		{"bad purpose", trk, Purpose("unknown"), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kek, err := DeriveKEK(tt.trk, tt.purpose)
			if (err != nil) != tt.wantErr {
				t.Errorf("DeriveKEK() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && len(kek) != 32 {
				t.Errorf("DeriveKEK() len = %d, want 32", len(kek))
			}
		})
	}
}

func TestDeriveKEKDomainSeparation(t *testing.T) {
	trk := []byte("test-trk-bytes-32bytes-for-aes-256")
	kekIdentity, _ := DeriveKEK(trk, PurposeIdentity)
	kekStorage, _ := DeriveKEK(trk, PurposeStorage)
	if string(kekIdentity) == string(kekStorage) {
		t.Error("DeriveKEK() must produce distinct KEKs per purpose")
	}
}

func TestDeriveDEKWrappingKey(t *testing.T) {
	kek := []byte("test-kek-32bytes-for-aes-256!!")
	wk1 := DeriveDEKWrappingKey(kek, "tenant/t_9f3k/org/o_7q2m/deks/identity/v1")
	wk2 := DeriveDEKWrappingKey(kek, "tenant/t_9f3k/org/o_7q2m/deks/storage/v1")
	if string(wk1) == string(wk2) {
		t.Error("DeriveDEKWrappingKey() must produce distinct keys per kid")
	}
}

func TestWrapUnwrapPayload(t *testing.T) {
	plaintext := []byte("test-dek-32bytes-for-aes-256!!")
	context := "tenant/t_9f3k/org/o_7q2m/deks/identity/v1"

	body, err := WrapPayload(plaintext, context)
	if err != nil {
		t.Fatalf("WrapPayload() error = %v", err)
	}
	var req WrapRequest
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatalf("WrapRequest unmarshal: %v", err)
	}
	if got, err := DecodeBase64(req.Plaintext); err != nil || string(got) != string(plaintext) {
		t.Errorf("WrapPayload plaintext = %s, want %s", got, plaintext)
	}

	body2, err := UnwrapPayload([]byte("wrapped-data"), context)
	if err != nil {
		t.Fatalf("UnwrapPayload() error = %v", err)
	}
	var req2 UnwrapRequest
	if err := json.Unmarshal(body2, &req2); err != nil {
		t.Fatalf("UnwrapRequest unmarshal: %v", err)
	}
	if req2.Ciphertext == "" {
		t.Error("UnwrapPayload ciphertext missing")
	}
}

func TestTransitClientWrapUnwrapDEK(t *testing.T) {
	client := newTestClient(&fakeLogical{})
	dek, err := NewDEK()
	if err != nil {
		t.Fatalf("NewDEK: %v", err)
	}
	wrapped, err := client.WrapDEK("acme", dek, "")
	if err != nil {
		t.Errorf("WrapDEK() error = %v", err)
	}
	unwrapped, err := client.UnwrapDEK("acme", wrapped, "")
	if err != nil {
		t.Errorf("UnwrapDEK() error = %v", err)
	}
	_ = unwrapped
}

func TestTransitClientRotateTRK(t *testing.T) {
	f := &fakeLogical{}
	client := newTestClient(f)
	if err := client.RotateTRK("acme"); err != nil {
		t.Errorf("RotateTRK() error = %v", err)
	}
	if !f.rotated {
		t.Error("RotateTRK did not call Transit rotate")
	}
}

func TestTransitClientDestroyTRKAndMount(t *testing.T) {
	f := &fakeLogical{}
	client := newTestClient(f)
	if err := client.DestroyTRK("acme"); err != nil {
		t.Errorf("DestroyTRK() error = %v", err)
	}
	if !f.destroyed {
		t.Error("DestroyTRK did not call destroy")
	}
	if err := client.DestroyMount("acme"); err != nil {
		t.Errorf("DestroyMount() error = %v", err)
	}
}

func TestTransitClientEncryptDecrypt(t *testing.T) {
	client := newTestClient(&fakeLogical{})
	plaintext := []byte("secret-tenant-data")
	ct, err := client.Encrypt("acme", plaintext, "tenant/t_9f3k")
	if err != nil {
		t.Errorf("Encrypt() error = %v", err)
	}
	if ct == "" {
		t.Error("Encrypt returned empty")
	}
	dec, err := client.Decrypt("acme", ct, "tenant/t_9f3k")
	if err != nil {
		t.Errorf("Decrypt() error = %v", err)
	}
	if len(dec) == 0 {
		t.Error("Decrypt returned empty")
	}
}

func TestTransitClientHMACVerify(t *testing.T) {
	client := newTestClient(&fakeLogical{})
	hmacVal, err := client.HMAC("acme", []byte("search-value"), "sha2-256")
	if err != nil {
		t.Errorf("HMAC() error = %v", err)
	}
	if hmacVal == "" {
		t.Error("HMAC returned empty")
	}
	valid, err := client.VerifyHMAC("acme", []byte("search-value"), "sha2-256", hmacVal)
	if err != nil {
		t.Errorf("VerifyHMAC() error = %v", err)
	}
	if !valid {
		t.Error("VerifyHMAC should return true for matching input")
	}
}

func TestBlindIndexToken(t *testing.T) {
	client := newTestClient(&fakeLogical{})
	token, err := client.BlindIndexToken("acme", "email", PurposeIdentity, "user@example.com")
	if err != nil {
		t.Errorf("BlindIndexToken() error = %v", err)
	}
	if token == "" {
		t.Error("BlindIndexToken returned empty")
	}
	token2, _ := client.BlindIndexToken("acme", "email", PurposeIdentity, "user@example.com")
	if token != token2 {
		t.Error("BlindIndexToken must be deterministic for same input")
	}
	token3, _ := client.BlindIndexToken("acme", "phone", PurposeIdentity, "user@example.com")
	if token == token3 {
		t.Error("BlindIndexToken must differ for different fields")
	}
}

func TestTransitClientGetSecret(t *testing.T) {
	client := newTestClient(&fakeLogical{})
	data, err := client.GetSecret("secret/csprng/tenant/acme/config")
	if err != nil {
		t.Errorf("GetSecret() error = %v", err)
	}
	if data == nil {
		t.Error("GetSecret returned nil")
	}
}

func TestTransitClientUnwrapDEKEmpty(t *testing.T) {
	client := newTestClient(&fakeLogical{})
	if _, err := client.UnwrapDEK("acme", nil, ""); err == nil {
		t.Error("UnwrapDEK should reject empty ciphertext")
	}
	if _, err := client.WrapDEK("acme", nil, ""); err == nil {
		t.Error("WrapDEK should reject empty plaintext")
	}
}

func TestNewDEK(t *testing.T) {
	dek1, err := NewDEK()
	if err != nil {
		t.Fatalf("NewDEK: %v", err)
	}
	if len(dek1) != 32 {
		t.Errorf("NewDEK len = %d, want 32", len(dek1))
	}
	dek2, _ := NewDEK()
	same := true
	for i := range dek1 {
		if dek1[i] != dek2[i] {
			same = false
			break
		}
	}
	if same {
		t.Error("NewDEK must produce unique keys")
	}
}

func TestValidatePurpose(t *testing.T) {
	for _, p := range AllPurposes {
		if err := ValidatePurpose(p); err != nil {
			t.Errorf("ValidatePurpose(%q) = %v", p, err)
		}
	}
	if err := ValidatePurpose(Purpose("unknown")); err == nil {
		t.Error("ValidatePurpose(unknown) should fail")
	}
}

func TestPolicyTemplateRender(t *testing.T) {
	hcl := PolicyTemplate{Slug: "acme"}.Render()
	for _, want := range []string{
		`path "transit/keys/acme"`,
		`path "transit/wrap/acme"`,
		`path "transit/unwrap/acme"`,
		`path "transit/hmac/acme"`,
		`path "transit/verify/acme"`,
		`path "transit/encrypt/acme"`,
		`path "transit/decrypt/acme"`,
		`path "secret/data/csprng/tenant/acme/*"`,
		`path "transit/keys/acme/rotate"`,
		`path "transit/keys/acme/destroy"`,
		`capabilities = ["deny"]`,
	} {
		if !strings.Contains(hcl, want) {
			t.Errorf("PolicyTemplate.Render() missing %q", want)
		}
	}
}

func TestAdminPolicyTemplateRender(t *testing.T) {
	hcl := AdminPolicyTemplate{}.Render()
	for _, want := range []string{
		`path "transit/keys/*/rotate"`,
		`path "transit/keys/*/destroy"`,
		`path "sys/mounts/*"`,
	} {
		if !strings.Contains(hcl, want) {
			t.Errorf("AdminPolicyTemplate.Render() missing %q", want)
		}
	}
}

func TestOffboardCeremonyRequiresDualControl(t *testing.T) {
	client := newTestClient(&fakeLogical{})
	if _, err := NewOffboardCeremony(client, "acme", []string{"alice"}); err == nil {
		t.Error("OffboardCeremony should require ≥2 approvers")
	}
	if _, err := NewOffboardCeremony(client, "acme", []string{"alice", "alice"}); err == nil {
		t.Error("OffboardCeremony should reject duplicate approvers")
	}
	c, err := NewOffboardCeremony(client, "acme", []string{"alice", "bob"})
	if err != nil {
		t.Errorf("OffboardCeremony with 2 approvers: %v", err)
	}
	if len(c.Approvers()) != 2 {
		t.Errorf("Approvers() = %v", c.Approvers())
	}
}

func TestRotationServiceRotateTRK(t *testing.T) {
	f := &fakeLogical{}
	client := newTestClient(f)
	var rewrapCalled bool
	svc := NewRotationService(client, func(ctx context.Context, slug string, from, to uint32) (int, error) {
		rewrapCalled = true
		return 3, nil
	})
	if err := svc.RotateTRK(context.Background(), "acme"); err != nil {
		t.Errorf("RotateTRK() error = %v", err)
	}
	if !f.rotated {
		t.Error("RotateTRK did not call Transit rotate")
	}
	if !rewrapCalled {
		t.Error("RotateTRK did not call rewrapFunc")
	}
}

func TestVaultAgentAdapter(t *testing.T) {
	client := newTestClient(&fakeLogical{})
	agent := NewVaultAgent(client)
	wrapped, err := agent.WrapDEK([]byte("test-dek-bytes-32-bytes-for-aes256!"), "acme")
	if err != nil {
		t.Errorf("VaultAgent.WrapDEK() error = %v", err)
	}
	unwrapped, err := agent.UnwrapDEK(wrapped, "acme")
	if err != nil {
		t.Errorf("VaultAgent.UnwrapDEK() error = %v", err)
	}
	if len(unwrapped) == 0 {
		t.Error("VaultAgent.UnwrapDEK returned empty")
	}
}
