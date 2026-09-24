package cache

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"strings"
)

// BuildTLSConfig returns the verify-full TLS config for the Valkey
// connection: hostname verification + CA bundle (VALKEY_TLS_CA file
// or system roots), TLS 1.2 floor, InsecureSkipVerify explicitly
// false. There is no insecure mode: test fakes terminate TLS with a
// test CA over net.Pipe (see fakeserver_test.go), never with
// verification disabled.
//
// caPath semantics mirror provision.loadValkeyCACert /
// server.loadValkeyCACert (fail-closed): empty → nil pool (system
// roots for prod); set-but-unreadable or invalid-PEM → error, never
// a silent insecure fallback.
//
// serverName must be the Valkey host (SNI + hostname verification).
// An empty serverName is rejected: without it the handshake cannot
// prove who it reached (wrong-host must fail, per the negative
// matrix).
func BuildTLSConfig(caPath, serverName string) (*tls.Config, error) {
	if strings.TrimSpace(serverName) == "" {
		return nil, &Error{Op: "DIAL", Kind: KindTLS, err: fmt.Errorf("valkey TLS server name is required (verify-full)")}
	}
	var pool *x509.CertPool
	if strings.TrimSpace(caPath) != "" {
		pem, err := os.ReadFile(caPath)
		if err != nil {
			return nil, &Error{Op: "DIAL", Kind: KindTLS, err: fmt.Errorf("VALKEY_TLS_CA: read %s: %w", caPath, err)}
		}
		pool = x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, &Error{Op: "DIAL", Kind: KindTLS, err: fmt.Errorf("VALKEY_TLS_CA: no valid certificates in %s", caPath)}
		}
	}
	return &tls.Config{
		ServerName:         serverName,
		RootCAs:            pool,
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: false,
	}, nil
}
