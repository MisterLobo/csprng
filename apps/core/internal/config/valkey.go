package config

import (
	"crypto/x509"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// Valkey credential/trust input names and the dev-only default.
//
// ValkeyDevDefaultPassword is the single owner of the dev-default
// credential previously string-literal-copied in provision
// (valkeyPassword), server (valkeyPassword), and cache
// (devDefaultPassword). It is acceptable only in dev (committed in
// manifests); production must set an explicit credential.
const (
	// ValkeyPasswordEnv is the explicit credential (wins, prod path).
	ValkeyPasswordEnv = "VALKEY_PASSWORD"
	// ValkeyURLEnv is the rediss:// URL fallback for addr + password.
	ValkeyURLEnv = "VALKEY_URL"
	// ValkeyTLSCAEnv names the PEM CA bundle file for Valkey TLS trust.
	ValkeyTLSCAEnv = "VALKEY_TLS_CA"
	// ValkeyDevDefaultPassword is the dev-only fallback credential.
	ValkeyDevDefaultPassword = "valkey-dev-password"
)

// ResolveValkeyPassword applies the Valkey credential precedence
// (TKT-169): explicit wins (prod), then the password embedded in
// VALKEY_URL (rediss://default:<pw>@host:port), then the dev-only
// default. It is pure: explicit and urlStr are the raw env values
// (whitespace tolerated, matching the probe call sites).
//
// URL extraction is deliberately lenient — a malformed URL, a URL
// with no userinfo, or a userinfo with no password simply yields no
// password and resolution falls through to the dev default. The
// strict-URL posture (reject non-rediss/invalid URLs) stays local to
// the cache consumer, which must fail fast at startup; probes fail
// later at AUTH instead. Both share this order and this default.
//
// Secrets never enter error text: this function returns only the
// credential (or the default) and never an error.
func ResolveValkeyPassword(explicit, urlStr string) string {
	if pw := strings.TrimSpace(explicit); pw != "" {
		return pw
	}
	if s := strings.TrimSpace(urlStr); s != "" {
		if u, err := url.Parse(s); err == nil && u.User != nil {
			if pw, ok := u.User.Password(); ok && pw != "" {
				return pw
			}
		}
	}
	return ValkeyDevDefaultPassword
}

// ValkeyPassword resolves the Valkey credential from the process
// environment with probe semantics: it always returns a credential
// (explicit → URL-embedded → dev default). A wrong credential in
// production fails later at AUTH, never here — the fail-fast
// absent-in-prod gate stays local to the cache consumer
// (see cache resolvePassword).
func ValkeyPassword() string {
	return ResolveValkeyPassword(os.Getenv(ValkeyPasswordEnv), os.Getenv(ValkeyURLEnv))
}

// LoadValkeyCAPoolFromPath loads the PEM CA bundle at caPath into a
// RootCAs pool with fail-closed semantics (openbao_tls.go
// precedent): empty/whitespace-only caPath → nil pool (system roots,
// the prod posture); a set-but-unreadable path or a file with no
// valid PEM certificates → an actionable error naming VALKEY_TLS_CA,
// never a silent fallback to system roots (which would mask the
// misconfiguration as a handshake abort).
//
// The returned pool is trust input only — never a *tls.Config. TLS
// ServerName/verification posture stays transport-local by design:
// probes dial raw with an empty ServerName (auto-filled from the
// dial address) while the pooled client requires an explicit name
// (ADR-015 D4: transports stay duplicated; this helper unifies
// resolution, not dials).
func LoadValkeyCAPoolFromPath(caPath string) (*x509.CertPool, error) {
	caPath = strings.TrimSpace(caPath)
	if caPath == "" {
		return nil, nil
	}
	pem, err := os.ReadFile(caPath)
	if err != nil {
		return nil, fmt.Errorf("%s: read %s: %w", ValkeyTLSCAEnv, caPath, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("%s: no valid certificates in %s", ValkeyTLSCAEnv, caPath)
	}
	return pool, nil
}

// LoadValkeyCACert resolves VALKEY_TLS_CA from the process
// environment and delegates to LoadValkeyCAPoolFromPath (fail-closed:
// unset → system roots; set-but-unreadable/invalid-PEM → error).
func LoadValkeyCACert() (*x509.CertPool, error) {
	return LoadValkeyCAPoolFromPath(os.Getenv(ValkeyTLSCAEnv))
}
