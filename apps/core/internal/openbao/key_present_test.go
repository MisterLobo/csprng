package openbao

// TKT-316s — direct in-package pin for TransitClient.KeyPresent.
//
// The sweep's dry-run path (internal/backfill.ProbeMarketKEK) consumes
// KeyPresent through the backfill.MarketKEKClient seam; this file pins
// the probe itself at the TransitClient boundary with an in-package
// logicalClient fake (the seam at transit.go:20). It pins:
//
//   (a) bad slug / bad key / empty args refused BEFORE any dial
//   (b) Read error -> wrapped error carrying key+mount name, and no
//       key material (the probe reads Transit key *metadata* on the
//       <mount>/keys/<key> path — never an export endpoint — so no key
//       material exists on this path to leak; the pin asserts the
//       captured read path byte-exact and that the wrapped error hugs
//       only the key/mount names)
//   (c) nil secret (or nil data) response -> (false, nil)
//   (d) secret with data -> (true, nil)
//   (e) zero Write/Delete calls anywhere on any path
//   (f) byte-exact "<slug>/keys/<key>" path claimed in the read

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/openbao/openbao/api/v2"
)

// keyPresentFake is an in-package logicalClient double. It records
// every call, captures the byte-exact read path, and serves a canned
// secret (or error) for the read. Write/Delete are booby-trapped
// counters — any call increments them and the tests assert zero.
type keyPresentFake struct {
	calls       []string
	readPath    string
	readSecret  *api.Secret
	readErr     error
	readCalls   int
	writeCalls  int
	deleteCalls int
}

func (f *keyPresentFake) Write(path string, data map[string]interface{}) (*api.Secret, error) {
	f.writeCalls++
	f.calls = append(f.calls, "WRITE "+path)
	return &api.Secret{Data: map[string]interface{}{}}, nil
}

func (f *keyPresentFake) Read(path string) (*api.Secret, error) {
	f.readCalls++
	f.calls = append(f.calls, "READ "+path)
	f.readPath = path
	if f.readErr != nil {
		return nil, f.readErr
	}
	return f.readSecret, nil
}

func (f *keyPresentFake) Delete(path string) (*api.Secret, error) {
	f.deleteCalls++
	f.calls = append(f.calls, "DELETE "+path)
	return &api.Secret{}, nil
}

func newKeyPresentTestClient(f *keyPresentFake) *TransitClient {
	return &TransitClient{
		addr:    "https://test",
		token:   "test",
		logical: f,
	}
}

// assertNoDial fails the test if the fake saw any call at all.
func assertNoDial(t *testing.T, f *keyPresentFake) {
	t.Helper()
	if len(f.calls) != 0 || f.readCalls != 0 || f.writeCalls != 0 || f.deleteCalls != 0 {
		t.Errorf("expected zero Transit calls before refusal, got calls=%v (read=%d write=%d delete=%d)",
			f.calls, f.readCalls, f.writeCalls, f.deleteCalls)
	}
}

// assertZeroWrites fails the test if any Write/Delete happened.
func assertZeroWrites(t *testing.T, f *keyPresentFake) {
	t.Helper()
	if f.writeCalls != 0 || f.deleteCalls != 0 {
		t.Errorf("KeyPresent must never write or delete, got write=%d delete=%d (calls=%v)",
			f.writeCalls, f.deleteCalls, f.calls)
	}
}

func TestKeyPresentRefusesInvalidArgsBeforeDial(t *testing.T) {
	cases := []struct {
		name string
		slug string
		key  string
	}{
		{"empty slug", "", "acme-market"},
		{"empty key", "acme", ""},
		{"both empty", "", ""},
		{"uppercase slug", "ACME", "acme-market"},
		{"slug with space", "ac me", "acme-market"},
		{"slug with dotdot", "acme/../etc", "acme-market"},
		{"slug with leading slash", "/acme", "acme-market"},
		{"slug with trailing slash", "acme/", "acme-market"},
		{"slug with double slash", "acme//market", "acme-market"},
		{"slug with metacharacters", "acme?x=1", "acme-market"},
		{"uppercase key", "acme", "ACME-MARKET"},
		{"key with space", "acme", "acme market"},
		// The key must be a single segment: a slash in the key position
		// addresses a different Transit path than the caller bound.
		{"key with slash", "acme", "acme/market"},
		{"key with nested slashes", "acme", "tenant/acme/keys/acme-market"},
		{"key with dotdot", "acme", "../acme-market"},
		{"key with leading dash", "acme", "-market"},
		{"key with dot", "acme", "acme.market"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &keyPresentFake{}
			present, err := newKeyPresentTestClient(f).KeyPresent(tc.slug, tc.key)
			if err == nil {
				t.Errorf("KeyPresent(%q, %q) = nil error, want refusal", tc.slug, tc.key)
			}
			if present {
				t.Errorf("KeyPresent(%q, %q) = true on the refusal path, want false", tc.slug, tc.key)
			}
			assertNoDial(t, f)
		})
	}
}

func TestKeyPresentReadErrorWrapsKeyAndMount(t *testing.T) {
	f := &keyPresentFake{readErr: errTransitDown}
	present, err := newKeyPresentTestClient(f).KeyPresent("acme", "acme-market")
	if err == nil {
		t.Fatal("KeyPresent() = nil error on a Transit read failure, want wrapped error")
	}
	if present {
		t.Error("KeyPresent() = true on the error path, want false")
	}
	if !errors.Is(err, errTransitDown) {
		t.Errorf("KeyPresent() error %v does not wrap the Transit sentinel (errors.Is fails)", err)
	}
	if !strings.Contains(err.Error(), "acme-market") {
		t.Errorf("KeyPresent() error %q does not carry the key name", err)
	}
	if !strings.Contains(err.Error(), "acme") {
		t.Errorf("KeyPresent() error %q does not carry the mount name", err)
	}
	// No key material can ride this path: the probe reads Transit key
	// metadata (<mount>/keys/<key>), never an export endpoint, and the
	// fake serves no secret material on the error arm. Pin the
	// negative space belt-and-braces.
	for _, banned := range []string{"vault:v1:", "plaintext", "ciphertext", "keys/export"} {
		if strings.Contains(err.Error(), banned) {
			t.Errorf("KeyPresent() error %q carries %q — key material or an export path must never surface", err, banned)
		}
	}
	// The captured read must be the byte-exact metadata path.
	if f.readPath != "acme/keys/acme-market" {
		t.Errorf("captured read path = %q, want byte-exact %q", f.readPath, "acme/keys/acme-market")
	}
	assertZeroWrites(t, f)
}

var errTransitDown = errors.New("dial timeout")

func TestKeyPresentNilSecretReportsAbsent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		secret *api.Secret
	}{
		{"nil secret", nil},
		{"secret with nil data", &api.Secret{}},
		{"secret with explicit nil data map", &api.Secret{Data: nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &keyPresentFake{readSecret: tc.secret}
			present, err := newKeyPresentTestClient(f).KeyPresent("acme", "acme-market")
			if err != nil {
				t.Fatalf("KeyPresent() error = %v, want nil (absence is not an error)", err)
			}
			if present {
				t.Error("KeyPresent() = true on the nil-secret path, want false")
			}
			if f.readPath != "acme/keys/acme-market" {
				t.Errorf("captured read path = %q, want byte-exact %q", f.readPath, "acme/keys/acme-market")
			}
			assertZeroWrites(t, f)
		})
	}
}

func TestKeyPresentSecretWithDataReportsPresent(t *testing.T) {
	f := &keyPresentFake{readSecret: &api.Secret{Data: map[string]interface{}{
		"name":           "acme-market",
		"type":           "aes256-gcm96",
		"latest_version": float64(1),
	}}}
	present, err := newKeyPresentTestClient(f).KeyPresent("acme", "acme-market")
	if err != nil {
		t.Fatalf("KeyPresent() error = %v, want nil", err)
	}
	if !present {
		t.Error("KeyPresent() = false on the secret-with-data path, want true")
	}
	if f.readPath != "acme/keys/acme-market" {
		t.Errorf("captured read path = %q, want byte-exact %q", f.readPath, "acme/keys/acme-market")
	}
	assertZeroWrites(t, f)
}

// TestKeyPresentSlashJoinedMountIsAValidMount pins the asymmetry the
// pinned grammars deliberately carry: the MOUNT admits slash-joined
// segments (corpus-precedent mounts such as "tenant/<slug>") while the
// KEY does not. A slash-joined mount with a single-segment key must
// reach the dial and read "<mount>/keys/<key>" byte-exact.
func TestKeyPresentSlashJoinedMountIsAValidMount(t *testing.T) {
	f := &keyPresentFake{readSecret: &api.Secret{Data: map[string]interface{}{"name": "acme-market"}}}
	present, err := newKeyPresentTestClient(f).KeyPresent("tenant/acme", "acme-market")
	if err != nil {
		t.Fatalf("KeyPresent() error = %v, want nil for a corpus-precedent slash-joined mount", err)
	}
	if !present {
		t.Error("KeyPresent() = false, want true")
	}
	if f.readPath != "tenant/acme/keys/acme-market" {
		t.Errorf("captured read path = %q, want byte-exact %q", f.readPath, "tenant/acme/keys/acme-market")
	}
	assertZeroWrites(t, f)
}

// TestKeyPresentReadPathIsByteExact is the dedicated (f) pin: across
// every success arm the read claims exactly "<slug>/keys/<key>" — no
// /v1 prefix (the SDK's Logical.Read takes the path without it), no
// trailing slash, no re-joined segments.
func TestKeyPresentReadPathIsByteExact(t *testing.T) {
	for _, tc := range []struct {
		slug, key, wantPath string
	}{
		{"acme", "acme-market", "acme/keys/acme-market"},
		{"transit", "transit-booking", "transit/keys/transit-booking"},
		{"tenant/acme", "acme-identity", "tenant/acme/keys/acme-identity"},
	} {
		t.Run(fmt.Sprintf("%s keys %s", tc.slug, tc.key), func(t *testing.T) {
			f := &keyPresentFake{readSecret: &api.Secret{Data: map[string]interface{}{}}}
			_, err := newKeyPresentTestClient(f).KeyPresent(tc.slug, tc.key)
			if err != nil {
				t.Fatalf("KeyPresent() error = %v, want nil", err)
			}
			if f.readPath != tc.wantPath {
				t.Errorf("captured read path = %q, want byte-exact %q", f.readPath, tc.wantPath)
			}
			assertZeroWrites(t, f)
		})
	}
}
