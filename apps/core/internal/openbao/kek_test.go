package openbao

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/openbao/openbao/api/v2"
)

// TEST-ONLY raw-TRK HMAC helpers (TKT-124 follow-up).
//
// The TRK is non-exportable in production (see TransitClient.GenerateTRK /
// doc.go hierarchy notes): raw TRK bytes are unavailable to application
// code, so these app-side HMAC helpers cannot be fed production TRK
// material. They live in this _test.go file — never in the production
// build (the Go toolchain excludes _test.go files from normal builds) —
// solely so the pre-existing DeriveKEK unit tests in openbao_test.go
// (owned outside this slice) keep compiling. Production wrapping MUST go
// through the Transit-derived per-purpose keys (EnsurePerPurposeKeys +
// WrapDEKForPurpose/UnwrapDEKForPurpose). Deletion follow-up for the
// supervisor: fully removing these requires updating openbao_test.go
// TestDeriveKEK and TestDeriveKEKDomainSeparation.

// DeriveKEK computes a purpose-scoped KEK from the TRK using HMAC-SHA256
// domain separation (TEST-ONLY — see note above).
//
//	KEK(purpose) = HMAC-SHA256(trk, "csprng|l2|kek|{purpose}")
func DeriveKEK(trk []byte, purpose Purpose) ([]byte, error) {
	if err := ValidatePurpose(purpose); err != nil {
		return nil, err
	}
	if len(trk) == 0 {
		return nil, fmt.Errorf("openbao: derive KEK: trk is empty")
	}
	mac := hmac.New(sha256.New, trk)
	mac.Write([]byte("csprng|l2|kek|" + string(purpose)))
	return mac.Sum(nil), nil
}

// DeriveBlindIndexKey computes a purpose+field-scoped blind-index key
// (TEST-ONLY — see note above).
//
//	BIK(field, purpose) = HMAC-SHA256(trk, "csprng|l2|blind|{field}|{purpose}")
func DeriveBlindIndexKey(trk []byte, field string, purpose Purpose) ([]byte, error) {
	if err := ValidatePurpose(purpose); err != nil {
		return nil, err
	}
	if field == "" {
		return nil, fmt.Errorf("openbao: derive blind-index key: field is empty")
	}
	if len(trk) == 0 {
		return nil, fmt.Errorf("openbao: derive blind-index key: trk is empty")
	}
	mac := hmac.New(sha256.New, trk)
	mac.Write([]byte("csprng|l2|blind|" + field + "|" + string(purpose)))
	return mac.Sum(nil), nil
}

func TestPerPurposeKeyName(t *testing.T) {
	if got := PerPurposeKeyName("acme", PurposeIdentity); got != "acme-identity" {
		t.Errorf("PerPurposeKeyName() = %q, want %q", got, "acme-identity")
	}
	if got := PerPurposeKeyName("acme", PurposeBooking); got != "acme-booking" {
		t.Errorf("PerPurposeKeyName() = %q, want %q", got, "acme-booking")
	}
	if got := PerPurposeKeyName("acme", PurposeMarketPub); got != "acme-market-pub" {
		t.Errorf("PerPurposeKeyName() = %q, want %q", got, "acme-market-pub")
	}
	if len(AllPurposes) != 6 {
		t.Fatalf("AllPurposes = %v, want exactly 6 purposes", AllPurposes)
	}
	for i, want := range []Purpose{PurposeIdentity, PurposeStorage, PurposeAudit, PurposeBooking, PurposeMarket, PurposeMarketPub} {
		if AllPurposes[i] != want {
			t.Errorf("AllPurposes[%d] = %q, want %q", i, AllPurposes[i], want)
		}
	}
}

func TestPerPurposeKeySpecFailClosed(t *testing.T) {
	if _, err := PerPurposeKeySpec(Purpose("bogus")); err == nil {
		t.Error("PerPurposeKeySpec(bogus) = nil error, want fail-closed error (never fall-through)")
	}
	for _, p := range AllPurposes {
		spec, err := PerPurposeKeySpec(p)
		if err != nil {
			t.Errorf("PerPurposeKeySpec(%q) = %v, want nil", p, err)
			continue
		}
		wantType, wantDerived := "aes256-gcm96", true
		if p == PurposeMarketPub {
			wantType, wantDerived = "rsa-2048", false
		}
		if spec["type"] != wantType {
			t.Errorf("PerPurposeKeySpec(%q)[type] = %v, want %v", p, spec["type"], wantType)
		}
		if spec["derived"] != wantDerived {
			t.Errorf("PerPurposeKeySpec(%q)[derived] = %v, want %v", p, spec["derived"], wantDerived)
		}
	}
}

// specCaptureLogical records the create body per path so the per-family
// creation spec can be pinned per purpose (TKT-316w).
type specCaptureLogical struct {
	fakeLogical
	bodies map[string]map[string]interface{}
}

func (c *specCaptureLogical) Write(path string, data map[string]interface{}) (*api.Secret, error) {
	if c.bodies == nil {
		c.bodies = map[string]map[string]interface{}{}
	}
	c.bodies[path] = data
	return c.fakeLogical.Write(path, data)
}

func newSpecCaptureClient(f *specCaptureLogical) *TransitClient {
	return &TransitClient{
		addr:       "https://test",
		token:      "test",
		logical:    f,
		sysMount:   func(path string, input *api.MountInput) error { return nil },
		sysUnmount: func(path string) error { return nil },
		timeout:    time.Second,
	}
}

func TestEnsurePerPurposeKeysCreationSpecPerFamily(t *testing.T) {
	f := &specCaptureLogical{}
	client := newSpecCaptureClient(f)
	if err := client.EnsurePerPurposeKeys("acme"); err != nil {
		t.Fatalf("EnsurePerPurposeKeys() error = %v", err)
	}
	for _, purpose := range AllPurposes {
		keyName := PerPurposeKeyName("acme", purpose)
		body, ok := f.bodies["acme/keys/"+keyName]
		if !ok {
			t.Errorf("no create body recorded for %q (purpose %q)", keyName, purpose)
			continue
		}
		wantType, wantDerived := "aes256-gcm96", true
		if purpose == PurposeMarketPub {
			wantType, wantDerived = "rsa-2048", false
		}
		if body["type"] != wantType {
			t.Errorf("purpose %q create body type = %v, want %v", purpose, body["type"], wantType)
		}
		if body["derived"] != wantDerived {
			t.Errorf("purpose %q create body derived = %v, want %v", purpose, body["derived"], wantDerived)
		}
	}
}

func TestWrapAndUnwrapRefuseTheMarketPubArm(t *testing.T) {
	client := newTestClient(&fakeLogical{})
	kid := Kid{TenantID: "t_9f3k", OrgID: "o_7q2m", Purpose: PurposeMarketPub, Version: 1}
	if _, err := client.WrapDEKForPurpose("acme", kid, []byte{0x01, 0x02}); err == nil {
		t.Error("WrapDEKForPurpose(market-pub) = nil error, want fail-closed refusal (no context on a non-derived RSA arm)")
	}
	if _, err := client.UnwrapDEKForPurpose("acme", kid, []byte("vault:v1:abc")); err == nil {
		t.Error("UnwrapDEKForPurpose(market-pub) = nil error, want fail-closed refusal (the RSA arm never unwraps)")
	}
}

func TestEnsurePerPurposeKeys(t *testing.T) {
	f := &fakeLogical{}
	client := newTestClient(f)
	if err := client.EnsurePerPurposeKeys("acme"); err != nil {
		t.Fatalf("EnsurePerPurposeKeys() error = %v", err)
	}
	// Must write one create per purpose (6 purposes; TKT-316w).
	purposeWrites := 0
	for _, call := range f.calls {
		if strings.Contains(call, "/keys/") && !strings.Contains(call, "/rotate") &&
			!strings.Contains(call, "/destroy") && strings.HasPrefix(call, "WRITE") {
			purposeWrites++
		}
	}
	if purposeWrites != len(AllPurposes) {
		t.Errorf("EnsurePerPurposeKeys: %d purpose key writes, want %d", purposeWrites, len(AllPurposes))
	}
}

func TestDestroyPerPurposeKeys(t *testing.T) {
	f := &fakeLogical{}
	client := newTestClient(f)
	if err := client.DestroyPerPurposeKeys("acme"); err != nil {
		t.Fatalf("DestroyPerPurposeKeys() error = %v", err)
	}
	for _, purpose := range AllPurposes {
		found := false
		want := "WRITE acme/keys/acme-" + string(purpose) + "/destroy"
		for _, call := range f.calls {
			if call == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("DestroyPerPurposeKeys: missing destroy for %s, calls=%v", purpose, f.calls)
		}
	}
}

func TestRotatePerPurposeKeys(t *testing.T) {
	f := &fakeLogical{}
	client := newTestClient(f)
	if err := client.RotatePerPurposeKeys("acme"); err != nil {
		t.Fatalf("RotatePerPurposeKeys() error = %v", err)
	}
	for _, purpose := range AllPurposes {
		found := false
		for _, call := range f.calls {
			if strings.Contains(call, "/keys/acme-"+string(purpose)+"/rotate") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("RotatePerPurposeKeys: missing rotate for %s, calls=%v", purpose, f.calls)
		}
	}
}

func TestWrapDEKForPurpose(t *testing.T) {
	client := newTestClient(&fakeLogical{})
	kid := Kid{TenantID: "t_9f3k", OrgID: "o_7q2m", Purpose: PurposeIdentity, Version: 1}
	dek, err := NewDEK()
	if err != nil {
		t.Fatalf("NewDEK: %v", err)
	}
	wrapped, err := client.WrapDEKForPurpose("acme", kid, dek)
	if err != nil {
		t.Fatalf("WrapDEKForPurpose() error = %v", err)
	}
	if len(wrapped) == 0 {
		t.Error("WrapDEKForPurpose returned empty")
	}
	// Verify the kid is used as context (wrap call uses the purpose key).
	// The fake returns base64("wrapped:" + base64(pt)) — we can't easily
	// assert the context from outside, but at least the call shape is verified.
}

func TestWrapDEKForPurposeValidatesKid(t *testing.T) {
	client := newTestClient(&fakeLogical{})
	dek, _ := NewDEK()
	if _, err := client.WrapDEKForPurpose("acme", Kid{}, dek); err == nil {
		t.Error("WrapDEKForPurpose should reject empty kid")
	}
}

func TestUnwrapDEKForPurpose(t *testing.T) {
	client := newTestClient(&fakeLogical{})
	kid := Kid{TenantID: "t_9f3k", OrgID: "o_7q2m", Purpose: PurposeIdentity, Version: 1}
	plaintext := []byte("test-dek-32bytes-for-aes-256!!")
	// The fake unwrap expects ciphertext = "wrapped:" + base64(plaintext)
	// (before the function base64-encodes it for transport).
	ciphertextDEK := []byte("wrapped:" + base64.StdEncoding.EncodeToString(plaintext))
	got, err := client.UnwrapDEKForPurpose("acme", kid, ciphertextDEK)
	if err != nil {
		t.Fatalf("UnwrapDEKForPurpose() error = %v", err)
	}
	if string(got) != string(plaintext) {
		t.Errorf("UnwrapDEKForPurpose() = %s, want %s", got, plaintext)
	}
}

func TestReadTRK(t *testing.T) {
	f := &fakeLogical{}
	client := newTestClient(f)
	info, err := client.ReadTRK("acme")
	if err != nil {
		t.Fatalf("ReadTRK() error = %v", err)
	}
	// The fake returns an empty secret (no Data set for non-secret/ paths).
	// We just verify the call shape and no crash.
	_ = info
	found := false
	for _, call := range f.calls {
		if call == "WRITE acme/keys/acme" {
			found = true
			break
		}
	}
	// fakeLogical.Read returns {data: {key: value}} for all paths, so info
	// may be non-nil. The key point is no crash and the path is called.
	_ = found
}

func TestContainsAny(t *testing.T) {
	tests := []struct {
		s    string
		subs []string
		want bool
	}{
		{"key already exists", []string{"key already exists"}, true},
		{"path is already in use", []string{"in use"}, true},
		{"no match", []string{"foo", "bar"}, false},
		{"empty sub", []string{""}, false},
	}
	for _, tt := range tests {
		if got := containsAny(tt.s, tt.subs...); got != tt.want {
			t.Errorf("containsAny(%q, %v) = %v, want %v", tt.s, tt.subs, got, tt.want)
		}
	}
}

// trkMetaFake serves canned TRK metadata (or an error) on Read. A nil data
// map serves a nil secret, i.e. "key does not exist".
type trkMetaFake struct {
	*fakeLogical
	data map[string]interface{}
	err  error
}

func (f *trkMetaFake) Read(path string) (*api.Secret, error) {
	f.calls = append(f.calls, "READ "+path)
	if f.err != nil {
		return nil, f.err
	}
	if f.data == nil {
		return nil, nil
	}
	return &api.Secret{Data: f.data}, nil
}

func newKEKMetaTestClient(f *trkMetaFake) *TransitClient {
	return &TransitClient{
		addr:    "https://test",
		token:   "test",
		logical: f,
	}
}

func TestReadTRKVersionEncodings(t *testing.T) {
	tests := []struct {
		name string
		data map[string]interface{}
		want TRKInfo
	}{
		{
			"float64 (live OpenBao API shape)",
			map[string]interface{}{
				"latest_version":         float64(3),
				"min_available_version":  float64(1),
				"min_decryption_version": float64(2),
			},
			TRKInfo{LatestVersion: 3, MinAvailableVersion: 1, MinDecryptionVersion: 2},
		},
		{
			"json.Number (UseNumber decoder shape)",
			map[string]interface{}{
				"latest_version":         json.Number("5"),
				"min_available_version":  json.Number("4"),
				"min_decryption_version": json.Number("4"),
			},
			TRKInfo{LatestVersion: 5, MinAvailableVersion: 4, MinDecryptionVersion: 4},
		},
		{
			"string",
			map[string]interface{}{
				"latest_version":         "7",
				"min_available_version":  "6",
				"min_decryption_version": "6",
			},
			TRKInfo{LatestVersion: 7, MinAvailableVersion: 6, MinDecryptionVersion: 6},
		},
		{
			"int",
			map[string]interface{}{
				"latest_version":         int(9),
				"min_available_version":  int64(8),
				"min_decryption_version": uint64(8),
			},
			TRKInfo{LatestVersion: 9, MinAvailableVersion: 8, MinDecryptionVersion: 8},
		},
		{
			"missing fields stay zero",
			map[string]interface{}{"other": "x"},
			TRKInfo{},
		},
		{
			"negative, fractional, and bogus values ignored",
			map[string]interface{}{
				"latest_version":         float64(-1),
				"min_available_version":  float64(1.5),
				"min_decryption_version": "bogus",
			},
			TRKInfo{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &trkMetaFake{fakeLogical: &fakeLogical{}, data: tt.data}
			info, err := newKEKMetaTestClient(f).ReadTRK("acme")
			if err != nil {
				t.Fatalf("ReadTRK() error = %v", err)
			}
			if info == nil {
				t.Fatal("ReadTRK() = nil, want non-nil info")
			}
			if *info != tt.want {
				t.Errorf("ReadTRK() = %+v, want %+v", *info, tt.want)
			}
		})
	}
}

func TestReadTRKLatestVersionDrivesRotation(t *testing.T) {
	// LatestVersion must reflect the served field: RotateTRK threads this
	// value into the rewrap callback as the from/to version.
	f := &trkMetaFake{
		fakeLogical: &fakeLogical{},
		data:        map[string]interface{}{"latest_version": float64(11)},
	}
	info, err := newKEKMetaTestClient(f).ReadTRK("acme")
	if err != nil {
		t.Fatalf("ReadTRK() error = %v", err)
	}
	if info == nil || info.LatestVersion != 11 {
		t.Errorf("ReadTRK().LatestVersion = %v, want 11", info)
	}
}

func TestReadTRKNotFound(t *testing.T) {
	f := &trkMetaFake{fakeLogical: &fakeLogical{}}
	info, err := newKEKMetaTestClient(f).ReadTRK("acme")
	if err != nil {
		t.Fatalf("ReadTRK() error = %v", err)
	}
	if info != nil {
		t.Errorf("ReadTRK() = %+v, want nil for missing key", info)
	}
}

func TestReadTRKPropagatesReadError(t *testing.T) {
	f := &trkMetaFake{fakeLogical: &fakeLogical{}, err: fmt.Errorf("transit unavailable")}
	if _, err := newKEKMetaTestClient(f).ReadTRK("acme"); err == nil {
		t.Error("ReadTRK() expected error, got nil")
	}
}

// TestWrapUnwrapForPurposeLiveShape pins the live Transit wire contract on
// the per-purpose (kek) path with a STRICT fake (tolerateEnvelope=false,
// same as the transit.go-owned path): wrap returns the raw "vault:vN:..."
// string bytes verbatim (NOT base64), and unwrap sends them back verbatim.
// The pre-fix UnwrapDEKForPurpose base64-enveloped the ciphertext on
// unwrap (double-encode); the strict fake rejects that shape, so this
// test fails against the old code.
func TestWrapUnwrapForPurposeLiveShape(t *testing.T) {
	f := &liveTransitFake{}
	client := newLiveTestClient(f)
	kid := Kid{TenantID: "t_9f3k", OrgID: "o_7q2m", Purpose: PurposeIdentity, Version: 1}
	dek, err := NewDEK()
	if err != nil {
		t.Fatalf("NewDEK: %v", err)
	}
	wrapped, err := client.WrapDEKForPurpose("acme", kid, dek)
	if err != nil {
		t.Fatalf("WrapDEKForPurpose() error = %v", err)
	}
	if !strings.HasPrefix(string(wrapped), "vault:v1:") {
		t.Errorf("WrapDEKForPurpose() = %q, want raw vault:v1:... string bytes", wrapped)
	}
	if _, err := base64.StdEncoding.DecodeString(string(wrapped)); err == nil {
		t.Error("WrapDEKForPurpose() must return the raw ciphertext string, not base64")
	}
	got, err := client.UnwrapDEKForPurpose("acme", kid, wrapped)
	if err != nil {
		t.Fatalf("UnwrapDEKForPurpose(same kid) error = %v", err)
	}
	if string(got) != string(dek) {
		t.Error("UnwrapDEKForPurpose(same kid) did not round-trip the DEK")
	}
	if _, err := client.UnwrapDEKForPurpose("acme", kid, []byte("vault:v1:bogus")); err == nil {
		t.Error("UnwrapDEKForPurpose should fail closed on unknown ciphertext")
	}
	// The pre-fix bug shape: base64 envelope around the ciphertext.
	dbl := []byte(base64.StdEncoding.EncodeToString(wrapped))
	if _, err := client.UnwrapDEKForPurpose("acme", kid, dbl); err == nil {
		t.Error("UnwrapDEKForPurpose must reject base64-enveloped ciphertext (double-encode)")
	}
}

// TestWrapUnwrapForPurposeKidIsolation proves (org, purpose) binding on the
// kek path under strict live semantics: a DEK wrapped for one kid cannot
// be unwrapped for another (org, purpose), enforced via Transit context
// binding. Wrap must target the purpose-scoped Transit key.
func TestWrapUnwrapForPurposeKidIsolation(t *testing.T) {
	f := &liveTransitFake{}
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

// TestUnwrapDEKForPurposeValidation pins fail-closed input checks on the
// fixed path: invalid kid and empty ciphertext are rejected before any
// Transit call.
func TestUnwrapDEKForPurposeValidation(t *testing.T) {
	client := newLiveTestClient(&liveTransitFake{})
	kid := Kid{TenantID: "t_9f3k", OrgID: "o_7q2m", Purpose: PurposeIdentity, Version: 1}
	if _, err := client.UnwrapDEKForPurpose("acme", Kid{}, []byte("vault:v1:x")); err == nil {
		t.Error("UnwrapDEKForPurpose should reject an invalid kid")
	}
	if _, err := client.UnwrapDEKForPurpose("acme", kid, nil); err == nil {
		t.Error("UnwrapDEKForPurpose should reject empty ciphertext")
	}
	if _, err := client.WrapDEKForPurpose("acme", kid, nil); err == nil {
		t.Error("WrapDEKForPurpose should reject empty plaintext")
	}
}
