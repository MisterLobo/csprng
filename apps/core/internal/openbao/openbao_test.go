package openbao

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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
		// Live-shaped wrap: returns the raw "vault:v1:..." ciphertext
		// string (NOT base64). The opaque material after the prefix is
		// the received base64 plaintext, standing in for the nonce +
		// ciphertext live Transit would produce.
		pt, _ := data["plaintext"].(string)
		secret.Data["ciphertext"] = "vault:v1:" + pt
	case strings.Contains(path, "/unwrap/"):
		// Live-shaped unwrap: expects the raw "vault:v1:..." (or the
		// legacy "wrapped:..." test) string and returns the embedded
		// base64 plaintext. Tolerates one legacy shape — a base64
		// envelope around the ciphertext (sent by callers that still
		// pre-encode) — by decoding a single layer when the decoded
		// form carries a known prefix.
		ct, _ := data["ciphertext"].(string)
		raw := ct
		if decoded, err := base64.StdEncoding.DecodeString(ct); err == nil {
			if s := string(decoded); strings.HasPrefix(s, "wrapped:") || strings.HasPrefix(s, "vault:v") {
				raw = s
			}
		}
		inner := strings.TrimPrefix(raw, "wrapped:")
		inner = strings.TrimPrefix(inner, "vault:v1:")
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
		// Real mount layout: per-tenant mount at <slug>/ (transit.go
		// GenerateTRK / WrapDEK) — never a shared "transit/" prefix.
		`path "acme/keys/acme"`,
		`path "acme/wrap/acme"`,
		`path "acme/unwrap/acme"`,
		// Per-purpose KEK scoping (<slug>-<purpose>, kek.go).
		`path "acme/keys/acme-identity"`,
		`path "acme/wrap/acme-identity"`,
		`path "acme/unwrap/acme-identity"`,
		`path "acme/keys/acme-storage"`,
		`path "acme/wrap/acme-storage"`,
		`path "acme/unwrap/acme-storage"`,
		`path "acme/keys/acme-audit"`,
		`path "acme/wrap/acme-audit"`,
		`path "acme/unwrap/acme-audit"`,
		`path "acme/keys/acme-booking"`,
		`path "acme/wrap/acme-booking"`,
		`path "acme/unwrap/acme-booking"`,
		`path "acme/hmac/acme"`,
		`path "acme/verify/acme"`,
		`path "acme/encrypt/acme"`,
		`path "acme/decrypt/acme"`,
		`path "secret/data/csprng/tenant/acme/*"`,
		`path "acme/keys/acme/rotate"`,
		`path "acme/keys/acme/destroy"`,
		`path "acme/keys/acme-identity/rotate"`,
		`path "acme/keys/acme-identity/destroy"`,
		`capabilities = ["deny"]`,
	} {
		if !strings.Contains(hcl, want) {
			t.Errorf("PolicyTemplate.Render() missing %q", want)
		}
	}
	if strings.Contains(hcl, `"transit/`) {
		t.Error("PolicyTemplate.Render() must not use the legacy shared \"transit/\" prefix")
	}
}

func TestAdminPolicyTemplateRender(t *testing.T) {
	hcl := AdminPolicyTemplate{}.Render()
	for _, want := range []string{
		// Per-slug mounts => wildcard mount segment; destructive ops
		// stay admin-only under dual-control.
		`path "*/keys/*/rotate"`,
		`path "*/keys/*/destroy"`,
		`path "sys/mounts/*"`,
	} {
		if !strings.Contains(hcl, want) {
			t.Errorf("AdminPolicyTemplate.Render() missing %q", want)
		}
	}
	if strings.Contains(hcl, `"transit/keys`) {
		t.Error("AdminPolicyTemplate.Render() must not assume a shared \"transit/\" mount")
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

// liveTransitFake mimics live Vault Transit semantics STRICTLY (no
// external service): plaintext params must be base64, ciphertext params
// must be raw "vault:vN:..." (a base64 envelope around the ciphertext —
// the pre-fix double-encode shape — is rejected), and unwrap enforces
// context equality so kid-binding isolation is testable.
type liveTransitFake struct {
	calls []string
	wraps map[string]liveWrapRecord
	// lastContext is the context of the most recent wrap call (nil when
	// the call carried no context key); contextSeen reports whether the
	// key was present at all.
	lastContext *string
	contextSeen bool
	// tolerateEnvelope accepts a single base64 envelope around the
	// ciphertext on unwrap. It exists ONLY for the kek.go
	// UnwrapDEKForPurpose path (kek.go:106), which still pre-encodes and
	// is owned outside this slice — flagged as a follow-up. The
	// transit.go-owned path must stay strict (false). Context binding is
	// enforced either way, so isolation proofs are unaffected by shape.
	tolerateEnvelope bool
}

type liveWrapRecord struct {
	ptB64  string
	ctx    string
	hasCtx bool
}

func (f *liveTransitFake) Write(path string, data map[string]interface{}) (*api.Secret, error) {
	f.calls = append(f.calls, "WRITE "+path)
	secret := &api.Secret{Data: map[string]interface{}{}}
	switch {
	case strings.Contains(path, "/wrap/"):
		pt, _ := data["plaintext"].(string)
		if _, err := base64.StdEncoding.DecodeString(pt); err != nil {
			return nil, fmt.Errorf("live transit: plaintext must be base64")
		}
		ctx, _ := data["context"].(string)
		_, f.contextSeen = data["context"]
		if f.contextSeen {
			if _, err := base64.StdEncoding.DecodeString(ctx); err != nil {
				return nil, fmt.Errorf("live transit: context must be base64")
			}
			c := ctx
			f.lastContext = &c
		} else {
			f.lastContext = nil
		}
		ct := "vault:v1:" + pt
		if f.wraps == nil {
			f.wraps = map[string]liveWrapRecord{}
		}
		f.wraps[ct] = liveWrapRecord{ptB64: pt, ctx: ctx, hasCtx: f.contextSeen}
		secret.Data["ciphertext"] = ct
	case strings.Contains(path, "/unwrap/"):
		ct, _ := data["ciphertext"].(string)
		if !strings.HasPrefix(ct, "vault:v") {
			if f.tolerateEnvelope {
				if decoded, err := base64.StdEncoding.DecodeString(ct); err == nil && strings.HasPrefix(string(decoded), "vault:v") {
					ct = string(decoded)
				} else {
					return nil, fmt.Errorf("live transit: ciphertext must be raw vault:vN:...")
				}
			} else {
				return nil, fmt.Errorf("live transit: ciphertext must be raw vault:vN:... (double-encoded?)")
			}
		}
		rec, ok := f.wraps[ct]
		if !ok {
			return nil, fmt.Errorf("live transit: unknown ciphertext")
		}
		ctx, _ := data["context"].(string)
		_, seen := data["context"]
		if rec.hasCtx != seen || rec.ctx != ctx {
			return nil, fmt.Errorf("live transit: context mismatch (kid binding enforced)")
		}
		secret.Data["plaintext"] = rec.ptB64
	default:
		return nil, fmt.Errorf("live transit: unexpected path %q", path)
	}
	return secret, nil
}

func (f *liveTransitFake) Read(path string) (*api.Secret, error) {
	f.calls = append(f.calls, "READ "+path)
	return &api.Secret{Data: map[string]interface{}{}}, nil
}

func (f *liveTransitFake) Delete(path string) (*api.Secret, error) {
	f.calls = append(f.calls, "DELETE "+path)
	return &api.Secret{}, nil
}

func newLiveTestClient(f *liveTransitFake) *TransitClient {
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

// TestTransitWrapUnwrapLiveShape pins the live Transit wire shape with a
// realistic vault:v1: ciphertext: wrap returns the raw string bytes
// (NOT base64), and unwrap sends them back verbatim. The pre-fix client
// base64-enveloped the ciphertext on unwrap; the strict fake rejects
// that shape, so this test fails against the old code.
func TestTransitWrapUnwrapLiveShape(t *testing.T) {
	f := &liveTransitFake{}
	client := newLiveTestClient(f)
	dek, err := NewDEK()
	if err != nil {
		t.Fatalf("NewDEK: %v", err)
	}
	wrapped, err := client.WrapDEK("acme", dek, "")
	if err != nil {
		t.Fatalf("WrapDEK() error = %v", err)
	}
	if !strings.HasPrefix(string(wrapped), "vault:v1:") {
		t.Errorf("WrapDEK() = %q, want raw vault:v1:... string bytes", wrapped)
	}
	if _, err := base64.StdEncoding.DecodeString(string(wrapped)); err == nil {
		t.Error("WrapDEK() must return the raw ciphertext string, not base64")
	}
	unwrapped, err := client.UnwrapDEK("acme", wrapped, "")
	if err != nil {
		t.Fatalf("UnwrapDEK() error = %v", err)
	}
	if string(unwrapped) != string(dek) {
		t.Error("UnwrapDEK() did not round-trip the DEK")
	}
	if _, err := client.UnwrapDEK("acme", []byte("vault:v1:bogus"), ""); err == nil {
		t.Error("UnwrapDEK should fail closed on unknown ciphertext")
	}
	// The pre-fix bug shape: base64 envelope around the ciphertext.
	dbl := base64.StdEncoding.EncodeToString(wrapped)
	if _, err := client.UnwrapDEK("acme", []byte(dbl), ""); err == nil {
		t.Error("UnwrapDEK must reject base64-enveloped ciphertext (double-encode)")
	}
}

// TestVaultAgentTRKCompatShape locks the intentional §2.9-compat
// behavior documented on agentVaultAdapter: TRK-level key, no context.
// Isolation for purpose-aware callers is enforced on the per-purpose
// path (TestPerPurposeKidIsolation), not here.
func TestVaultAgentTRKCompatShape(t *testing.T) {
	f := &liveTransitFake{}
	client := newLiveTestClient(f)
	agent := NewVaultAgent(client)
	dek, err := NewDEK()
	if err != nil {
		t.Fatalf("NewDEK: %v", err)
	}
	wrapped, err := agent.WrapDEK(dek, "acme")
	if err != nil {
		t.Fatalf("VaultAgent.WrapDEK() error = %v", err)
	}
	found := false
	for _, call := range f.calls {
		if call == "WRITE acme/wrap/acme" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("VaultAgent.WrapDEK must route to the TRK-level key, calls=%v", f.calls)
	}
	if f.contextSeen {
		t.Error("VaultAgent compat path must send no context (documented §2.9 shim)")
	}
	unwrapped, err := agent.UnwrapDEK(wrapped, "acme")
	if err != nil {
		t.Fatalf("VaultAgent.UnwrapDEK() error = %v", err)
	}
	if string(unwrapped) != string(dek) {
		t.Error("VaultAgent.UnwrapDEK() did not round-trip the DEK")
	}
}

// TestPerPurposeKidIsolation proves isolation is preserved on the
// purpose-bound path: a DEK wrapped for one (org, purpose) kid cannot
// be unwrapped for another, enforced via Transit context binding.
//
// NOTE: the fake runs with tolerateEnvelope because kek.go's
// UnwrapDEKForPurpose still base64-envelopes the ciphertext (kek.go:106,
// owned outside this slice — flagged follow-up). Tolerance covers wire
// shape only; context binding is enforced strictly, which is the
// property under test here.
func TestPerPurposeKidIsolation(t *testing.T) {
	f := &liveTransitFake{tolerateEnvelope: true}
	client := newLiveTestClient(f)
	kidA := Kid{TenantID: "t_9f3k", OrgID: "o_7q2m", Purpose: PurposeIdentity, Version: 1}
	kidB := Kid{TenantID: "t_9f3k", OrgID: "o_7q2m", Purpose: PurposeStorage, Version: 1}
	dek, err := NewDEK()
	if err != nil {
		t.Fatalf("NewDEK: %v", err)
	}
	wrapped, err := client.WrapDEKForPurpose("acme", kidA, dek)
	if err != nil {
		t.Fatalf("WrapDEKForPurpose() error = %v", err)
	}
	if _, err := client.UnwrapDEKForPurpose("acme", kidB, wrapped); err == nil {
		t.Error("cross-purpose unwrap must fail (kid context binding)")
	}
	kidAOtherOrg := Kid{TenantID: "t_9f3k", OrgID: "o_aaaa", Purpose: PurposeIdentity, Version: 1}
	if _, err := client.UnwrapDEKForPurpose("acme", kidAOtherOrg, wrapped); err == nil {
		t.Error("cross-org unwrap must fail (kid context binding)")
	}
	got, err := client.UnwrapDEKForPurpose("acme", kidA, wrapped)
	if err != nil {
		t.Fatalf("UnwrapDEKForPurpose(same kid) error = %v", err)
	}
	if string(got) != string(dek) {
		t.Error("UnwrapDEKForPurpose(same kid) did not round-trip the DEK")
	}
	found := false
	for _, call := range f.calls {
		if call == "WRITE acme/wrap/acme-identity" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("per-purpose wrap must target the purpose-scoped key, calls=%v", f.calls)
	}
}

// TestPurposeBoundAgentRoutesWithKidBinding pins the adapter's
// purpose-bound upgrade path: kid bound as Transit context, wrong kid
// fails, right kid round-trips. Same tolerateEnvelope note as
// TestPerPurposeKidIsolation (kek.go:106 follow-up); the assertions here
// pin context binding and key routing, not wire shape.
func TestPurposeBoundAgentRoutesWithKidBinding(t *testing.T) {
	f := &liveTransitFake{tolerateEnvelope: true}
	client := newLiveTestClient(f)
	agent := NewPurposeBoundAgent(client)
	var _ PurposeBoundVaultAgent = agent
	kid := Kid{TenantID: "t_9f3k", OrgID: "o_7q2m", Purpose: PurposeBooking, Version: 2}
	dek, err := NewDEK()
	if err != nil {
		t.Fatalf("NewDEK: %v", err)
	}
	wrapped, err := agent.WrapDEKForPurpose(dek, "acme", kid)
	if err != nil {
		t.Fatalf("WrapDEKForPurpose() error = %v", err)
	}
	if !f.contextSeen || f.lastContext == nil {
		t.Fatal("purpose-bound wrap must bind the kid as Transit context")
	}
	wantCtx := base64.StdEncoding.EncodeToString([]byte(kid.String()))
	if *f.lastContext != wantCtx {
		t.Errorf("bound context = %q, want base64(kid) %q", *f.lastContext, wantCtx)
	}
	other := Kid{TenantID: "t_9f3k", OrgID: "o_7q2m", Purpose: PurposeAudit, Version: 2}
	if _, err := agent.UnwrapDEKForPurpose(wrapped, "acme", other); err == nil {
		t.Error("UnwrapDEKForPurpose(wrong kid) must fail")
	}
	got, err := agent.UnwrapDEKForPurpose(wrapped, "acme", kid)
	if err != nil {
		t.Fatalf("UnwrapDEKForPurpose(same kid) error = %v", err)
	}
	if string(got) != string(dek) {
		t.Error("UnwrapDEKForPurpose(same kid) did not round-trip the DEK")
	}
}

// nonStringSecretFake serves a KV secret with a non-string field to pin
// GetSecret's fail-closed coercion (§2.9 map[string]string contract).
type nonStringSecretFake struct {
	fakeLogical
}

func (f *nonStringSecretFake) Read(path string) (*api.Secret, error) {
	return &api.Secret{Data: map[string]interface{}{
		"data": map[string]interface{}{"port": 8080},
	}}, nil
}

func TestGetSecretStringMap(t *testing.T) {
	client := newTestClient(&fakeLogical{})
	data, err := client.GetSecret("secret/csprng/tenant/acme/config")
	if err != nil {
		t.Fatalf("GetSecret() error = %v", err)
	}
	if data["key"] != "value" {
		t.Errorf("GetSecret() = %v, want KV v2 data unwrapped to string map", data)
	}
}

func TestGetSecretRejectsNonString(t *testing.T) {
	client := &TransitClient{
		addr:       "https://test",
		token:      "test",
		sysMount:   func(path string, input *api.MountInput) error { return nil },
		sysUnmount: func(path string) error { return nil },
		logical:    &nonStringSecretFake{},
		timeout:    5 * time.Second,
	}
	if _, err := client.GetSecret("secret/csprng/tenant/acme/config"); err == nil {
		t.Error("GetSecret must fail closed on non-string fields (§2.9 map[string]string)")
	}
}

// TestNewBlindIndexServiceSendsToken pins the TKT-128 fix: the token from
// OPENBAO_TOKEN must be sent as X-Vault-Token on every request. The fake
// server asserts the header and serves the pii mount + key so the
// constructor completes.
func TestNewBlindIndexServiceSendsToken(t *testing.T) {
	const wantToken = "test-token-128"
	var sawToken bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vault-Token") != wantToken {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"errors":["permission denied"]}`))
			return
		}
		sawToken = true
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sys/mounts":
			_, _ = w.Write([]byte(`{"data":{"pii/":{"type":"transit"}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/pii/keys/pii-blind-index":
			_, _ = w.Write([]byte(`{"data":{"name":"pii-blind-index"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errors":["not found"]}`))
		}
	}))
	defer srv.Close()

	t.Setenv("OPENBAO_ADDR", srv.URL)
	t.Setenv("OPENBAO_TOKEN", wantToken)
	t.Setenv("OPENBAO_CACERT", "")

	svc, err := NewBlindIndexService()
	if err != nil {
		t.Fatalf("NewBlindIndexService() error = %v", err)
	}
	if svc == nil {
		t.Fatal("NewBlindIndexService() returned nil service")
	}
	if !sawToken {
		t.Error("NewBlindIndexService() sent no authenticated request (X-Vault-Token missing)")
	}
}

// TestNewBlindIndexServiceEmptyTokenFailClosed pins fail-closed behavior:
// empty or whitespace-only OPENBAO_TOKEN is an error naming the env var,
// never an unauthenticated client.
func TestNewBlindIndexServiceEmptyTokenFailClosed(t *testing.T) {
	for _, token := range []string{"", "   "} {
		t.Setenv("OPENBAO_ADDR", "http://127.0.0.1:1")
		t.Setenv("OPENBAO_TOKEN", token)
		t.Setenv("OPENBAO_CACERT", "")
		if _, err := NewBlindIndexService(); err == nil {
			t.Errorf("NewBlindIndexService() with OPENBAO_TOKEN=%q must fail closed", token)
		} else if !strings.Contains(err.Error(), "OPENBAO_TOKEN") {
			t.Errorf("NewBlindIndexService() error = %q, must name OPENBAO_TOKEN", err)
		}
	}
}
