package config

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// OpenBaoCACertEnv names the env var pointing at the PEM CA bundle used to
// trust the OpenBao server. It mirrors the VALKEY_TLS_CA precedent: a file
// path relative to the repo root (run apps from the repo root) or absolute.
const OpenBaoCACertEnv = "OPENBAO_CACERT"

// OpenBaoHTTPClient builds the HTTP client for OpenBao calls. When
// OPENBAO_CACERT is set and non-empty it loads the PEM file into a RootCAs
// pool (dev CA); when unset or empty it returns a client with the default
// transport (system roots, prod sane). A set-but-unreadable path, or a file
// with no valid PEM certificates, is an error — never silently fall back to
// system roots, which would mask the misconfiguration as a handshake abort.
func OpenBaoHTTPClient(timeout time.Duration) (*http.Client, error) {
	caPath := strings.TrimSpace(os.Getenv(OpenBaoCACertEnv))
	if caPath == "" {
		return &http.Client{Timeout: timeout}, nil
	}
	pem, err := os.ReadFile(caPath)
	if err != nil {
		return nil, fmt.Errorf("%s: read %s: %w", OpenBaoCACertEnv, caPath, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("%s: no valid certificates in %s", OpenBaoCACertEnv, caPath)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: pool}
	return &http.Client{Timeout: timeout, Transport: transport}, nil
}
