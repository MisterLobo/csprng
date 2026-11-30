package openbao

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/openbao/openbao/api/v2"
)

// mintKeyFake is the logical seam for the TKT-289a mint-key lifecycle: it
// records every Write (path + params) and serves the Transit key-metadata
// shape on Read ({"keys": {"<version>": {"public_key": "<SPKI PEM>"}}}), with
// per-path error and malformed-shape injection. It is deliberately separate
// from fakeLogical in openbao_test.go — that fake serves the wrap/unwrap and
// signal-assertion shapes, and a test that pins the mint-key contract should
// not depend on it.
type mintKeyFake struct {
	writes   []string
	params   map[string]map[string]interface{}
	versions map[string]map[string]interface{} // key name -> version -> entry
	writeErr map[string]error
	readErr  map[string]error
	// readNil makes Read answer (nil, nil) — the empty-response shape.
	readNil bool
	// dropKeys makes Read answer a secret with no "keys" field.
	dropKeys bool
	// keysRaw, when non-nil, is served as the "keys" payload verbatim
	// (malformed-shape tests).
	keysRaw interface{}
}

func (f *mintKeyFake) Write(path string, data map[string]interface{}) (*api.Secret, error) {
	f.writes = append(f.writes, path)
	if f.params == nil {
		f.params = map[string]map[string]interface{}{}
	}
	f.params[path] = data
	if err, ok := f.writeErr[path]; ok {
		return nil, err
	}
	return &api.Secret{Data: map[string]interface{}{}}, nil
}

func (f *mintKeyFake) Read(path string) (*api.Secret, error) {
	if err, ok := f.readErr[path]; ok {
		return nil, err
	}
	if f.readNil {
		return nil, nil
	}
	if f.dropKeys {
		return &api.Secret{Data: map[string]interface{}{"name": "core-jwt"}}, nil
	}
	if f.keysRaw != nil {
		return &api.Secret{Data: map[string]interface{}{"keys": f.keysRaw}}, nil
	}
	name := strings.TrimPrefix(path, SignalAssertionMount+"/keys/")
	versions, ok := f.versions[name]
	if !ok {
		return &api.Secret{Data: map[string]interface{}{}}, nil
	}
	return &api.Secret{Data: map[string]interface{}{"keys": versions}}, nil
}

func (f *mintKeyFake) Delete(path string) (*api.Secret, error) { return &api.Secret{}, nil }

func newMintKeyClient(f *mintKeyFake) *TransitClient {
	return &TransitClient{addr: "https://test", token: "test", logical: f, timeout: 5 * time.Second}
}

// pubKeyEntry is one version entry of the Transit key-metadata response.
func pubKeyEntry(pub string) map[string]interface{} {
	return map[string]interface{}{"public_key": pub, "creation_time": "2026-10-23T00:00:00Z"}
}

// TestEnsureMintSigningKeyCreatesEveryDeclaredKey pins the create contract for
// BOTH credential-class keys: the logical path is transit/keys/<key-name> and
// the key type is rsa-2048 (RS256 — the algorithm ADR-037's build child pins;
// see the file header). A key named in MintSigningKeyNames that is never
// created at boot is a credential class with no trust material, so this test
// iterates the declaration rather than naming one key.
func TestEnsureMintSigningKeyCreatesEveryDeclaredKey(t *testing.T) {
	if len(MintSigningKeyNames) == 0 {
		t.Fatal("MintSigningKeyNames is empty — no mint key would be provisioned at boot")
	}
	f := &mintKeyFake{}
	client := newMintKeyClient(f)
	for _, name := range MintSigningKeyNames {
		if err := client.EnsureMintSigningKey(name); err != nil {
			t.Fatalf("EnsureMintSigningKey(%q): %v", name, err)
		}
	}
	if len(f.writes) != len(MintSigningKeyNames) {
		t.Fatalf("writes = %v, want one per declared key %v", f.writes, MintSigningKeyNames)
	}
	for _, name := range MintSigningKeyNames {
		path := SignalAssertionMount + "/keys/" + name
		params, ok := f.params[path]
		if !ok {
			t.Errorf("no write to %s (writes: %v)", path, f.writes)
			continue
		}
		if params["type"] != "rsa-2048" {
			t.Errorf("%s created with type %v, want rsa-2048 (RS256)", path, params["type"])
		}
	}
}

// TestEnsureMintSigningKeyIdempotentAndRefusesEmptyName pins the create-if-
// missing contract (both server spellings of "already exists" are success) and
// the fail-closed refusal of an empty name, which would otherwise write to
// "transit/keys/" and read back as a confusing miss.
func TestEnsureMintSigningKeyIdempotentAndRefusesEmptyName(t *testing.T) {
	path := SignalAssertionMount + "/keys/" + MintSigningKeyName

	for _, msg := range []string{"key already exists", "path is already in use: AlreadyExists"} {
		f := &mintKeyFake{writeErr: map[string]error{path: fmt.Errorf("%s", msg)}}
		if err := newMintKeyClient(f).EnsureMintSigningKey(MintSigningKeyName); err != nil {
			t.Errorf("EnsureMintSigningKey on %q: %v, want nil (already-exists is success)", msg, err)
		}
	}

	f := &mintKeyFake{writeErr: map[string]error{path: fmt.Errorf("permission denied")}}
	if err := newMintKeyClient(f).EnsureMintSigningKey(MintSigningKeyName); err == nil {
		t.Error("EnsureMintSigningKey must propagate a hard create failure")
	}

	for _, name := range []string{"", "   "} {
		f := &mintKeyFake{}
		if err := newMintKeyClient(f).EnsureMintSigningKey(name); err == nil {
			t.Errorf("EnsureMintSigningKey(%q) = nil, want an error", name)
		}
		if len(f.writes) != 0 {
			t.Errorf("EnsureMintSigningKey(%q) wrote %v, want no wire call", name, f.writes)
		}
	}
}

// TestReadMintPublicKeySelectsLatestNumericVersion pins the version pick: the
// HIGHEST NUMERIC version, not the lexicographically last ("10" must beat "2"),
// and the returned bytes are the public_key string verbatim (SPKI PEM) — no
// re-encoding, because verifiers parse exactly what Core cached.
func TestReadMintPublicKeySelectsLatestNumericVersion(t *testing.T) {
	const latest = "-----BEGIN PUBLIC KEY-----\nMIIBIjANBgkq\n-----END PUBLIC KEY-----\n"
	f := &mintKeyFake{versions: map[string]map[string]interface{}{
		MintSigningKeyName: {
			"1":  pubKeyEntry("old-1"),
			"2":  pubKeyEntry("old-2"),
			"10": pubKeyEntry(latest),
		},
	}}
	got, err := newMintKeyClient(f).ReadMintPublicKey(MintSigningKeyName)
	if err != nil {
		t.Fatalf("ReadMintPublicKey: %v", err)
	}
	if string(got) != latest {
		t.Errorf("ReadMintPublicKey = %q, want the latest version's public key %q", got, latest)
	}
}

// TestReadMintPublicKeyFailsClosed pins every malformed metadata shape to an
// error: the caller must never fall back to a stale or absent key, and must
// never degrade to another key.
func TestReadMintPublicKeyFailsClosed(t *testing.T) {
	path := SignalAssertionMount + "/keys/" + MintSigningKeyName

	cases := []struct {
		name string
		fake *mintKeyFake
	}{
		{"transport error", &mintKeyFake{readErr: map[string]error{path: fmt.Errorf("connection refused")}}},
		{"empty response", &mintKeyFake{readNil: true}},
		{"no keys field", &mintKeyFake{dropKeys: true}},
		{"keys is not a map", &mintKeyFake{keysRaw: "not-a-map"}},
		{"keys is an empty map", &mintKeyFake{keysRaw: map[string]interface{}{}}},
		{"version not a map", &mintKeyFake{versions: map[string]map[string]interface{}{
			MintSigningKeyName: {"1": "not-a-map"},
		}}},
		{"missing public_key", &mintKeyFake{versions: map[string]map[string]interface{}{
			MintSigningKeyName: {"1": map[string]interface{}{"creation_time": "now"}},
		}}},
		{"empty public_key", &mintKeyFake{versions: map[string]map[string]interface{}{
			MintSigningKeyName: {"1": pubKeyEntry("   ")},
		}}},
		{"non-numeric version names only", &mintKeyFake{versions: map[string]map[string]interface{}{
			MintSigningKeyName: {"latest": pubKeyEntry("x")},
		}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := newMintKeyClient(tc.fake).ReadMintPublicKey(MintSigningKeyName)
			if err == nil {
				t.Fatalf("ReadMintPublicKey = %q, want an error", got)
			}
		})
	}

	// An empty key name is refused before the wire.
	empty := &mintKeyFake{}
	if _, err := newMintKeyClient(empty).ReadMintPublicKey(""); err == nil {
		t.Error("ReadMintPublicKey(\"\") must fail closed")
	}
}

// TestEnsureAndReadMintPublicKeyEnsuresThenReads pins the boot-path single call
// for the BOOTSTRAP key: create (idempotent) then read the latest version, with
// a create failure short-circuiting before any read.
func TestEnsureAndReadMintPublicKeyEnsuresThenReads(t *testing.T) {
	const pub = "-----BEGIN PUBLIC KEY-----\nbootstrap\n-----END PUBLIC KEY-----\n"
	f := &mintKeyFake{versions: map[string]map[string]interface{}{
		MintBootstrapSigningKeyName: {"1": pubKeyEntry(pub)},
	}}
	got, err := newMintKeyClient(f).EnsureAndReadMintPublicKey(MintBootstrapSigningKeyName)
	if err != nil {
		t.Fatalf("EnsureAndReadMintPublicKey(%q): %v", MintBootstrapSigningKeyName, err)
	}
	if string(got) != pub {
		t.Errorf("public key = %q, want %q", got, pub)
	}
	if want := SignalAssertionMount + "/keys/" + MintBootstrapSigningKeyName; len(f.writes) != 1 || f.writes[0] != want {
		t.Errorf("writes = %v, want [%s]", f.writes, want)
	}

	// A hard create failure is returned and no read-back happens.
	failPath := SignalAssertionMount + "/keys/" + MintBootstrapSigningKeyName
	f2 := &mintKeyFake{writeErr: map[string]error{failPath: fmt.Errorf("permission denied")}}
	if _, err := newMintKeyClient(f2).EnsureAndReadMintPublicKey(MintBootstrapSigningKeyName); err == nil {
		t.Error("EnsureAndReadMintPublicKey must fail closed when the key cannot be created")
	}
}

// TestMintSigningKeyNamesDistinct pins that the two credential classes get
// DISTINCT keys (ADR-037: "Each credential type gets its own asymmetric
// keypair ... a compromised bootstrap key does not compromise Core credential
// signing and vice versa"). One name for both classes would silently collapse
// that isolation.
func TestMintSigningKeyNamesDistinct(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range MintSigningKeyNames {
		if strings.TrimSpace(name) == "" {
			t.Error("MintSigningKeyNames contains an empty key name")
			continue
		}
		if seen[name] {
			t.Errorf("MintSigningKeyNames repeats %q — the two credential classes must not share a key", name)
		}
		seen[name] = true
	}
	if !seen[MintSigningKeyName] || !seen[MintBootstrapSigningKeyName] {
		t.Errorf("MintSigningKeyNames = %v, want both %q and %q", MintSigningKeyNames, MintSigningKeyName, MintBootstrapSigningKeyName)
	}
}
