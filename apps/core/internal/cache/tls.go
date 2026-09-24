package cache

import (
	"crypto/tls"
	"fmt"
	"strings"

	"github.com/csprng/core/internal/config"
)

// BuildTLSConfig returns the verify-full TLS config for the Valkey
// connection: hostname verification + CA bundle (VALKEY_TLS_CA file
// or system roots), TLS 1.2 floor, InsecureSkipVerify explicitly
// false. There is no insecure mode: test fakes terminate TLS with a
// test CA over net.Pipe (see fakeserver_test.go), never with
// verification disabled.
//
// caPath semantics are owned by config.LoadValkeyCAPoolFromPath
// (TKT-169, openbao_tls.go precedent), fail-closed: empty → nil pool
// (system roots for prod); set-but-unreadable or invalid-PEM → error,
// never a silent insecure fallback. The error text is identical to
// the pre-consolidation copy; it is wrapped here in the cache typed
// taxonomy (KindTLS), so the observable failure surface is unchanged.
//
// serverName must be the Valkey host (SNI + hostname verification).
// An empty serverName is rejected: without it the handshake cannot
// prove who it reached (wrong-host must fail, per the negative
// matrix). This is the deliberate ServerName divergence pinned by
// TKT-169: the shared helper returns trust input only (a
// *x509.CertPool, never a *tls.Config, so it cannot set ServerName),
// probes dial raw with an empty ServerName auto-filled from the dial
// address (ADR-015 D4), while the pooled client requires an explicit
// name here (verify-full).
func BuildTLSConfig(caPath, serverName string) (*tls.Config, error) {
	if strings.TrimSpace(serverName) == "" {
		return nil, &Error{Op: "DIAL", Kind: KindTLS, err: fmt.Errorf("valkey TLS server name is required (verify-full)")}
	}
	pool, err := config.LoadValkeyCAPoolFromPath(caPath)
	if err != nil {
		return nil, &Error{Op: "DIAL", Kind: KindTLS, err: err}
	}
	return &tls.Config{
		ServerName:         serverName,
		RootCAs:            pool,
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: false,
	}, nil
}
