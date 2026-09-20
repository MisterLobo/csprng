package openbao

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------------------
// TKT-138: Core-owned Transit assertion key (Signal fetches on demand)
// ---------------------------------------------------------------------------
//
// The Signal-assertion HMAC key is a platform singleton on the platform
// Transit mount the sidecar already enables everywhere (no new mount, no
// tenant-lifecycle coupling). Core ensures it at startup (create if
// missing) and reads the raw bytes back via the Transit export API so
// both runtimes key local HMAC from a single source of truth — no
// assertion secret travels via ENV.
//
//   - Mount: transit/ (already exists — sidecar enables it; the ensure
//     below is key-create-only and never touches sys mounts).
//   - Key: signal-assertion, type hmac, exportable (Signal needs raw
//     bytes for local HMAC), explicit key_size 32B (omitting it makes
//     the server reject create with 500 invalid-key-size — live
//     boot evidence, TKT-138 fix).
//   - Export read-back (latest version): transit/export/hmac-key/signal-assertion.
//
// Exportable HMAC key is the security-critical tradeoff (see ticket):
// containment is a dedicated key + single-path export policy + audit
// (TKT-126 linkage). No key material is ever logged here.

const (
	// SignalAssertionMount is the platform Transit mount holding the
	// assertion key. It already exists (sidecar-enabled).
	SignalAssertionMount = "transit"
	// SignalAssertionKeyName is the Transit key name for Signal assertions.
	SignalAssertionKeyName = "signal-assertion"
	// SignalAssertionKeySize is the HMAC key size in BYTES (not bits):
	// 32. It is sent as key_size on create — omitting it makes the
	// server validate a 0-byte size and reject with 500 "invalid key
	// size for HMAC key, must be between 32 and 512 bytes" (live boot
	// evidence, TKT-138 fix) — and it is enforced again on export
	// read-back. 32 matches Signal's 32-byte assertion-key gate and
	// sits at the low end of the server's [32,512]-byte valid range.
	SignalAssertionKeySize = 32
)

// signalAssertionKeyPath is the logical key-create path:
// transit/keys/signal-assertion.
func signalAssertionKeyPath() string {
	return SignalAssertionMount + "/keys/" + SignalAssertionKeyName
}

// signalAssertionExportPath is the logical export path (mount-relative
// export/hmac-key/signal-assertion): transit/export/hmac-key/signal-assertion.
// Read without a version suffix yields the latest version.
func signalAssertionExportPath() string {
	return SignalAssertionMount + "/export/hmac-key/" + SignalAssertionKeyName
}

// EnsureSignalAssertionKey creates the exportable HMAC assertion key at
// transit/keys/signal-assertion if missing. Idempotent: an
// AlreadyExists / "key already exists" response is success (same
// create-if-missing contract as GenerateTRK). Key-create-only: the
// transit mount already exists (sidecar), so no sys mount call happens
// here. On success the key exists in OpenBao Transit; no key material
// is returned — call ReadSignalAssertionKey for the bytes.
func (c *TransitClient) EnsureSignalAssertionKey() error {
	_, err := c.logical.Write(signalAssertionKeyPath(), map[string]interface{}{
		"type":       "hmac",
		"exportable": true,
		// key_size is REQUIRED (bytes, not bits): without it the
		// server rejects create with 500 invalid-key-size for HMAC
		// keys (live boot evidence, TKT-138 fix).
		"key_size": SignalAssertionKeySize,
	})
	if err != nil && !signalKeyExistsError(err) {
		return fmt.Errorf("ensure signal assertion key: %w", err)
	}
	return nil
}

// signalKeyExistsError reports whether err is a Transit "key already
// exists" error. It tolerates the existing keyExistsError spellings
// plus the spaceless AlreadyExists form.
func signalKeyExistsError(err error) bool {
	if keyExistsError(err) {
		return true
	}
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "alreadyexists")
}

// ReadSignalAssertionKey exports the assertion key's latest version via
// transit/export/hmac-key/signal-assertion and returns the raw bytes.
// Fail-closed: an empty response, a missing/non-map "keys" payload, no
// numeric version, non-string key material, undecodable base64, or a
// decoded size other than 32B are all errors — the caller must refuse
// to boot, never fall back.
func (c *TransitClient) ReadSignalAssertionKey() ([]byte, error) {
	secret, err := c.logical.Read(signalAssertionExportPath())
	if err != nil {
		return nil, fmt.Errorf("export signal assertion key: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return nil, fmt.Errorf("export signal assertion key: empty response")
	}
	raw, ok := secret.Data["keys"]
	if !ok {
		return nil, fmt.Errorf("export signal assertion key: no keys in response")
	}
	var versions map[string]interface{}
	switch m := raw.(type) {
	case map[string]interface{}:
		versions = m
	case map[string]string:
		versions = make(map[string]interface{}, len(m))
		for k, v := range m {
			versions[k] = v
		}
	default:
		return nil, fmt.Errorf("export signal assertion key: keys has unexpected shape %T", raw)
	}
	var (
		latest  int64 = -1
		latestB64     string
	)
	for name, val := range versions {
		n, perr := strconv.ParseInt(strings.TrimSpace(name), 10, 64)
		if perr != nil {
			continue
		}
		b64, ok := val.(string)
		if !ok {
			return nil, fmt.Errorf("export signal assertion key: version %q has non-string material", name)
		}
		if n > latest {
			latest = n
			latestB64 = b64
		}
	}
	if latest < 0 {
		return nil, fmt.Errorf("export signal assertion key: no key versions in response")
	}
	key, err := base64.StdEncoding.DecodeString(latestB64)
	if err != nil {
		return nil, fmt.Errorf("export signal assertion key: base64 decode: %w", err)
	}
	if len(key) != SignalAssertionKeySize {
		return nil, fmt.Errorf("export signal assertion key: decoded %d bytes, want %d", len(key), SignalAssertionKeySize)
	}
	return key, nil
}

// EnsureAndReadSignalAssertionKey is the boot-path single call: ensure
// the exportable HMAC key exists (create if missing), then read the
// latest version's raw bytes back. Any error fails closed — the caller
// (RunWithDeps) aborts boot loudly rather than serving the assertion
// exchange with a wrong or missing key.
func (c *TransitClient) EnsureAndReadSignalAssertionKey() ([]byte, error) {
	if err := c.EnsureSignalAssertionKey(); err != nil {
		return nil, err
	}
	return c.ReadSignalAssertionKey()
}
