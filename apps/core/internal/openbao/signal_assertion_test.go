package openbao

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// TKT-138: Core-owned Transit assertion key — ensure idempotency +
// export read-back, all against the fakeLogical seam (no live OpenBao).

func TestEnsureSignalAssertionKeyFreshCreate(t *testing.T) {
	f := &fakeLogical{}
	client := newTestClient(f)
	if err := client.EnsureSignalAssertionKey(); err != nil {
		t.Fatalf("EnsureSignalAssertionKey() error = %v", err)
	}
	found := false
	for _, call := range f.calls {
		if call == "WRITE transit/keys/signal-assertion" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("EnsureSignalAssertionKey: missing create call, calls=%v", f.calls)
	}
	if f.signalKeyParams["type"] != "hmac" {
		t.Errorf("create type = %v, want hmac", f.signalKeyParams["type"])
	}
	if f.signalKeyParams["exportable"] != true {
		t.Errorf("create exportable = %v, want true", f.signalKeyParams["exportable"])
	}
	// Live-boot regression guard (TKT-138 fix): omitting key_size
	// makes the server reject create with 500 invalid-key-size for
	// HMAC keys. Pin the exact payload field, in bytes.
	if f.signalKeyParams["key_size"] != SignalAssertionKeySize {
		t.Errorf("create key_size = %v, want %d", f.signalKeyParams["key_size"], SignalAssertionKeySize)
	}
}

func TestEnsureSignalAssertionKeyAlreadyExists(t *testing.T) {
	f := &fakeLogical{signalKeyExists: true}
	client := newTestClient(f)
	if err := client.EnsureSignalAssertionKey(); err != nil {
		t.Errorf("EnsureSignalAssertionKey() on existing key = %v, want nil (no-op success)", err)
	}
}

func TestEnsureSignalAssertionKeyToleratesSpellings(t *testing.T) {
	for _, msg := range []string{
		"key already exists",
		"path is already in use: transit/keys/signal-assertion",
		"logic.AlreadyExists: key exists",
	} {
		// "path is already in use" is a mount-level spelling the
		// shared helper does not cover; the signal ensure only
		// needs the key-exists family — assert exactly that.
		f := &fakeLogical{signalWriteErr: errors.New(msg)}
		client := newTestClient(f)
		err := client.EnsureSignalAssertionKey()
		if strings.Contains(msg, "already in use") {
			if err == nil {
				t.Errorf("EnsureSignalAssertionKey(%q) = nil, want error (not a key-exists spelling)", msg)
			}
			continue
		}
		if err != nil {
			t.Errorf("EnsureSignalAssertionKey(%q) = %v, want nil", msg, err)
		}
	}
}

func TestEnsureSignalAssertionKeyPropagatesHardErrors(t *testing.T) {
	f := &fakeLogical{signalWriteErr: errors.New("permission denied")}
	client := newTestClient(f)
	if err := client.EnsureSignalAssertionKey(); err == nil {
		t.Error("EnsureSignalAssertionKey() on hard failure = nil, want error (fail-closed)")
	}
}

func TestReadSignalAssertionKeyGood(t *testing.T) {
	want := []byte("abcdef0123456789abcdef0123456789")
	if len(want) != 32 {
		t.Fatalf("test fixture len = %d, want 32", len(want))
	}
	f := &fakeLogical{signalExportKey: want}
	client := newTestClient(f)
	got, err := client.ReadSignalAssertionKey()
	if err != nil {
		t.Fatalf("ReadSignalAssertionKey() error = %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("ReadSignalAssertionKey() = %q, want %q", got, want)
	}
	found := false
	for _, call := range f.calls {
		if call == "READ transit/export/hmac-key/signal-assertion" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("ReadSignalAssertionKey: missing export read call, calls=%v", f.calls)
	}
}

func TestReadSignalAssertionKeyPicksLatestVersion(t *testing.T) {
	v1 := []byte("version-one-32bytes-key-00000001")
	v3 := []byte("version-three-32bytes-key-000003")
	f := &fakeLogical{signalExportVersions: map[string]interface{}{
		"1": base64.StdEncoding.EncodeToString(v1),
		"2": base64.StdEncoding.EncodeToString([]byte("version-two-32bytes-key-00000002")),
		"3": base64.StdEncoding.EncodeToString(v3),
	}}
	client := newTestClient(f)
	got, err := client.ReadSignalAssertionKey()
	if err != nil {
		t.Fatalf("ReadSignalAssertionKey() error = %v", err)
	}
	if string(got) != string(v3) {
		t.Errorf("ReadSignalAssertionKey() picked %q, want latest version %q", got, v3)
	}
}

func TestReadSignalAssertionKeyMalformed(t *testing.T) {
	cases := []struct {
		name      string
		malformed string
		exportErr error
	}{
		{"missing keys payload", "no-keys", nil},
		{"keys not a map", "not-a-map", nil},
		{"bad base64", "bad-base64", nil},
		{"non-string material", "non-string-material", nil},
		{"wrong decoded size", "wrong-size", nil},
		{"empty response", "empty-response", nil},
		{"read error", "", errors.New("connection refused")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeLogical{
				signalExportMalformed: tc.malformed,
				signalExportErr:       tc.exportErr,
			}
			client := newTestClient(f)
			if got, err := client.ReadSignalAssertionKey(); err == nil {
				t.Errorf("ReadSignalAssertionKey(%s) = %q, want error (fail-closed)", tc.name, got)
			}
		})
	}
}

func TestEnsureAndReadSignalAssertionKey(t *testing.T) {
	want := []byte("fedcba9876543210fedcba9876543210")
	if len(want) != 32 {
		t.Fatalf("test fixture len = %d, want 32", len(want))
	}
	f := &fakeLogical{signalExportKey: want}
	client := newTestClient(f)
	got, err := client.EnsureAndReadSignalAssertionKey()
	if err != nil {
		t.Fatalf("EnsureAndReadSignalAssertionKey() error = %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("EnsureAndReadSignalAssertionKey() = %q, want %q", got, want)
	}
}

func TestEnsureAndReadFailsClosedOnExportError(t *testing.T) {
	f := &fakeLogical{signalExportMalformed: "wrong-size"}
	client := newTestClient(f)
	if _, err := client.EnsureAndReadSignalAssertionKey(); err == nil {
		t.Error("EnsureAndReadSignalAssertionKey() on malformed export = nil, want error")
	}
}
