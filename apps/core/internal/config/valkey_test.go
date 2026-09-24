package config

// Contract tests for the shared Valkey credential/trust-input helper
// (TKT-169). This file pins the resolution semantics all three
// consumers share — provision.provisionValkeyPrefix, server.valkeyChecker,
// and cache.LoadConfigFromEnv/BuildTLSConfig — so the next rotation or
// trust-policy change is proven byte-identical at one implementation.
//
// What is (and is not) shared, by design:
//   - Shared: password precedence (explicit → URL-embedded →
//     dev-default) and CA fail-closed loading (unset → system roots;
//     set-but-unreadable/invalid-PEM → actionable error).
//   - NOT shared: transports stay raw/unpooled/unwrapped per ADR-015
//     D4 (TestProbePathsStayRawAndUnpooled), the cache strict-URL +
//     absent-in-prod gate (fail-fast at startup; probes fail later at
//     AUTH), and ServerName posture (probes: empty/auto-filled;
//     pooled client: explicit/verify-full — the helper returns a
//     *x509.CertPool, never a *tls.Config, so it cannot set one).

import (
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestResolveValkeyPasswordPrecedence pins the credential order
// (explicit VALKEY_PASSWORD → VALKEY_URL-embedded → dev default),
// including the whitespace tolerance and lenient-URL posture the
// probe call sites had: a malformed URL, a URL with no userinfo, or
// a userinfo with no password falls through to the dev default —
// the strict-URL rejection stays local to the cache consumer, which
// must fail fast at startup while probes fail later at AUTH.
func TestResolveValkeyPasswordPrecedence(t *testing.T) {
	cases := []struct {
		name     string
		explicit string
		urlStr   string
		want     string
	}{
		{name: "explicit wins over URL", explicit: "pw-explicit", urlStr: "rediss://default:pw-from-url@127.0.0.1:6380", want: "pw-explicit"},
		{name: "explicit whitespace trimmed", explicit: "  pw-explicit\n", urlStr: "rediss://default:pw-from-url@127.0.0.1:6380", want: "pw-explicit"},
		{name: "URL password fills the gap", explicit: "", urlStr: "rediss://default:pw-from-url@127.0.0.1:6380", want: "pw-from-url"},
		{name: "whitespace-only explicit falls through to URL", explicit: "  \n", urlStr: "rediss://default:pw-from-url@127.0.0.1:6380", want: "pw-from-url"},
		{name: "dev default when neither set", explicit: "", urlStr: "", want: ValkeyDevDefaultPassword},
		{name: "whitespace-only inputs fall through to default", explicit: "  ", urlStr: "  ", want: ValkeyDevDefaultPassword},
		{name: "malformed URL falls through to default", explicit: "", urlStr: "://bad url:::", want: ValkeyDevDefaultPassword},
		{name: "URL without userinfo falls through to default", explicit: "", urlStr: "rediss://127.0.0.1:6380", want: ValkeyDevDefaultPassword},
		{name: "userinfo without password falls through to default", explicit: "", urlStr: "rediss://default@127.0.0.1:6380", want: ValkeyDevDefaultPassword},
		{name: "empty userinfo password falls through to default", explicit: "", urlStr: "rediss://default:@127.0.0.1:6380", want: ValkeyDevDefaultPassword},
		{name: "explicit wins even when URL is malformed", explicit: "pw-explicit", urlStr: "://bad:::", want: "pw-explicit"},
		{name: "percent-encoded URL password is decoded", explicit: "", urlStr: "rediss://default:p%40ss%3Aw0rd@127.0.0.1:6380", want: "p@ss:w0rd"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ResolveValkeyPassword(tc.explicit, tc.urlStr); got != tc.want {
				t.Errorf("ResolveValkeyPassword(%q, %q) = %q, want %q", tc.explicit, tc.urlStr, got, tc.want)
			}
		})
	}
}

// TestValkeyPasswordReadsEnv pins the process-env wrapper with probe
// semantics: it always returns a credential (never an error — a wrong
// credential in production fails later at AUTH, never here).
func TestValkeyPasswordReadsEnv(t *testing.T) {
	t.Setenv(ValkeyPasswordEnv, "explicit-pw")
	t.Setenv(ValkeyURLEnv, "rediss://default:url-pw@127.0.0.1:6380")
	if got := ValkeyPassword(); got != "explicit-pw" {
		t.Errorf("ValkeyPassword() = %q, want explicit-pw", got)
	}

	t.Setenv(ValkeyPasswordEnv, "")
	if got := ValkeyPassword(); got != "url-pw" {
		t.Errorf("ValkeyPassword() = %q, want url-pw", got)
	}

	t.Setenv(ValkeyURLEnv, "")
	if got := ValkeyPassword(); got != ValkeyDevDefaultPassword {
		t.Errorf("ValkeyPassword() = %q, want dev default %q", got, ValkeyDevDefaultPassword)
	}
}

// writeTestCAFile PEM-encodes srv's certificate to a temp file and
// returns its path, mimicking VALKEY_TLS_CA pointing at the dev CA
// (openbao_tls_test.go precedent in this package).
func writeTestCAFile(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	cert := srv.Certificate()
	if cert == nil {
		t.Fatal("test TLS server has no certificate")
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	path := filepath.Join(t.TempDir(), "ca.crt")
	if err := os.WriteFile(path, pemBytes, 0o600); err != nil {
		t.Fatalf("write CA file: %v", err)
	}
	return path
}

// TestLoadValkeyCAPoolFromPath pins the fail-closed branches: unset /
// empty / whitespace-only → nil pool (system roots, the prod
// posture); set-but-unreadable or invalid-PEM → an actionable error
// naming VALKEY_TLS_CA, never a silent fallback to system roots.
func TestLoadValkeyCAPoolFromPath(t *testing.T) {
	t.Run("unset selects system roots", func(t *testing.T) {
		for _, caPath := range []string{"", "  ", "\n"} {
			pool, err := LoadValkeyCAPoolFromPath(caPath)
			if err != nil {
				t.Fatalf("LoadValkeyCAPoolFromPath(%q): %v", caPath, err)
			}
			if pool != nil {
				t.Errorf("LoadValkeyCAPoolFromPath(%q) = non-nil pool, want nil (system roots)", caPath)
			}
		}
	})

	t.Run("unreadable path is an actionable error", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "does-not-exist.crt")
		pool, err := LoadValkeyCAPoolFromPath(missing)
		if err == nil {
			t.Fatal("want error for unreadable CA path, got nil")
		}
		if pool != nil {
			t.Error("error path must return a nil pool")
		}
		if !strings.Contains(err.Error(), ValkeyTLSCAEnv) {
			t.Errorf("error must name %s, got %q", ValkeyTLSCAEnv, err)
		}
		if !strings.Contains(err.Error(), missing) {
			t.Errorf("error must name the path, got %q", err)
		}
	})

	t.Run("invalid PEM is an actionable error", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "bad-ca.crt")
		if err := os.WriteFile(path, []byte("not a PEM block\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		pool, err := LoadValkeyCAPoolFromPath(path)
		if err == nil {
			t.Fatal("want error for invalid PEM, got nil")
		}
		if pool != nil {
			t.Error("error path must return a nil pool")
		}
		if !strings.Contains(err.Error(), ValkeyTLSCAEnv) {
			t.Errorf("error must name %s, got %q", ValkeyTLSCAEnv, err)
		}
		if !strings.Contains(err.Error(), "no valid certificates") {
			t.Errorf("error must say no valid certificates, got %q", err)
		}
	})

	t.Run("valid PEM loads a pool", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
		defer srv.Close()
		pool, err := LoadValkeyCAPoolFromPath(writeTestCAFile(t, srv))
		if err != nil {
			t.Fatalf("LoadValkeyCAPoolFromPath(valid): %v", err)
		}
		if pool == nil {
			t.Fatal("valid PEM must yield a non-nil pool")
		}
	})
}

// TestLoadValkeyCACertReadsEnv pins the process-env wrapper: unset →
// system roots; set-but-bad → error (fail-closed, never fallback).
func TestLoadValkeyCACertReadsEnv(t *testing.T) {
	t.Setenv(ValkeyTLSCAEnv, "")
	pool, err := LoadValkeyCACert()
	if err != nil {
		t.Fatalf("LoadValkeyCACert(unset): %v", err)
	}
	if pool != nil {
		t.Error("unset VALKEY_TLS_CA must yield a nil pool (system roots)")
	}

	t.Setenv(ValkeyTLSCAEnv, "  ")
	pool, err = LoadValkeyCACert()
	if err != nil {
		t.Fatalf("LoadValkeyCACert(whitespace): %v", err)
	}
	if pool != nil {
		t.Error("whitespace VALKEY_TLS_CA must yield a nil pool (system roots)")
	}

	t.Setenv(ValkeyTLSCAEnv, filepath.Join(t.TempDir(), "does-not-exist.crt"))
	if _, err := LoadValkeyCACert(); err == nil {
		t.Error("set-but-unreadable VALKEY_TLS_CA must error, got nil")
	}
}

// TestLoadValkeyCAPoolReturnsTrustInputOnly pins the ServerName
// divergence resolution (TKT-169): the helper returns trust input
// only — a *x509.CertPool, never a *tls.Config — so it cannot set
// ServerName. Probes dial raw with an empty ServerName auto-filled
// from the dial address (ADR-015 D4); the pooled client requires an
// explicit name at its own transport layer (cache.BuildTLSConfig
// rejects empty). The compile-time assertion below is the pin: if
// this helper ever grew a tls.Config return, this test — and every
// probe — would fail to build.
func TestLoadValkeyCAPoolReturnsTrustInputOnly(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	pool, err := LoadValkeyCAPoolFromPath(writeTestCAFile(t, srv))
	if err != nil {
		t.Fatalf("LoadValkeyCAPoolFromPath(valid): %v", err)
	}
	var _ *x509.CertPool = pool
	if pool == nil {
		t.Fatal("valid PEM must yield a non-nil trust pool")
	}
}

// TestProbePathsStayRawAndUnpooled is the AC2 negative assertion:
// no probe path gains an internal/cache import (pooling/retry would
// couple readiness to pool state — flap → restart → herd), and both
// probes still dial raw TLS themselves. It greps the migrated call
// sites rather than the import graph so the constraint holds even
// for readers that never run go list.
func TestProbePathsStayRawAndUnpooled(t *testing.T) {
	// Tests run with CWD set to this package dir, so sibling
	// packages resolve via relative paths.
	probeFiles := map[string]string{
		"provision": "../provision/provisioner.go",
		"server":    "../server/health.go",
	}
	contents := make(map[string]string, len(probeFiles))
	for name, path := range probeFiles {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s probe %s: %v", name, path, err)
		}
		contents[name] = string(raw)
	}

	for name, src := range contents {
		if strings.Contains(src, "csprng/core/internal/cache") {
			t.Errorf("%s probe must not import internal/cache (ADR-015 D4); found a reference", name)
		}
	}

	// Both probes resolve inputs via the shared helper ...
	for name, src := range contents {
		if !strings.Contains(src, "config.ValkeyPassword()") {
			t.Errorf("%s probe must resolve the credential via config.ValkeyPassword()", name)
		}
		if !strings.Contains(src, "config.LoadValkeyCACert()") {
			t.Errorf("%s probe must resolve trust via config.LoadValkeyCACert()", name)
		}
	}

	// ... while each keeps its own raw, unpooled dial.
	if !strings.Contains(contents["provision"], "tls.Dial(") {
		t.Error("provision probe must keep its raw tls.Dial (ADR-015 D4)")
	}
	if !strings.Contains(contents["server"], "tls.DialWithDialer(") {
		t.Error("server probe must keep its raw tls.DialWithDialer (ADR-015 D4)")
	}
}

// TestValkeyHelperTimeouts documents the reliability posture by
// reference: the helper performs no I/O with a caller deadline
// except a single local file read (LoadValkeyCAPoolFromPath); dials
// keep their own timeouts at each transport (provision: blocking
// tls.Dial; server probe: 3s dialer + deadline; pooled client:
// VALKEY_DIAL_TIMEOUT, default 3s). No retry lives in this helper —
// idempotency and retry stay with the transports that own them.
func TestValkeyHelperTimeouts(t *testing.T) {
	start := time.Now()
	if _, err := LoadValkeyCAPoolFromPath(""); err != nil {
		t.Fatalf("LoadValkeyCAPoolFromPath(unset): %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("unset CA load took %s, want immediate (no I/O)", elapsed)
	}
}
