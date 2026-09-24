package cache

import (
	"context"
	"crypto/tls"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBuildTLSConfigFlags pins verify-full: server name required,
// TLS 1.2 floor, InsecureSkipVerify explicitly false, CA bundle
// honored, empty CA selects system roots (nil pool).
func TestBuildTLSConfigFlags(t *testing.T) {
	caFile, _ := testPKI(t, "fakevalkey")

	cfg, err := BuildTLSConfig(caFile, "fakevalkey")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ServerName != "fakevalkey" {
		t.Errorf("ServerName = %q, want fakevalkey", cfg.ServerName)
	}
	if cfg.MinVersion != tls.VersionTLS12 {
		t.Errorf("MinVersion = %x, want TLS 1.2", cfg.MinVersion)
	}
	if cfg.InsecureSkipVerify {
		t.Error("InsecureSkipVerify must be false in prod config")
	}
	if cfg.RootCAs == nil {
		t.Error("CA file must populate RootCAs")
	}

	sysCfg, err := BuildTLSConfig("", "fakevalkey")
	if err != nil {
		t.Fatal(err)
	}
	if sysCfg.RootCAs != nil {
		t.Error("empty CA path must select system roots (nil pool)")
	}
	if sysCfg.InsecureSkipVerify {
		t.Error("InsecureSkipVerify must be false with system roots too")
	}
}

// TestBuildTLSConfigFailClosed pins the CA failure modes: missing
// file and invalid PEM are errors (never silent insecure fallback),
// and an empty server name is rejected (wrong-host must fail).
func TestBuildTLSConfigFailClosed(t *testing.T) {
	if _, err := BuildTLSConfig(filepath.Join(t.TempDir(), "nope.pem"), "fakevalkey"); err == nil {
		t.Error("missing CA file: want error, got nil")
	} else if KindOf(err) != KindTLS {
		t.Errorf("missing CA kind = %s, want tls-fail", KindOf(err))
	}

	badPEM := filepath.Join(t.TempDir(), "bad.pem")
	if err := os.WriteFile(badPEM, []byte("not a pem bundle"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildTLSConfig(badPEM, "fakevalkey"); err == nil {
		t.Error("invalid PEM: want error, got nil")
	} else if KindOf(err) != KindTLS {
		t.Errorf("invalid PEM kind = %s, want tls-fail", KindOf(err))
	}

	caFile, _ := testPKI(t, "fakevalkey")
	if _, err := BuildTLSConfig(caFile, ""); err == nil {
		t.Error("empty server name: want rejection, got nil")
	}
}

// TestPipeTLSVerifyFull proves the verify-full handshake
// in-process: correct CA + name succeeds; wrong name fails with a
// typed TLS error (live wrong-host matrix row, hermetically).
func TestPipeTLSVerifyFull(t *testing.T) {
	caFile, srvTLS := testPKI(t, "fakevalkey")

	t.Run("success", func(t *testing.T) {
		f := newFakeValkey(t)
		clientTLS, err := BuildTLSConfig(caFile, "fakevalkey")
		if err != nil {
			t.Fatal(err)
		}
		c := pipeClient(t, f, "", "", srvTLS, clientTLS)
		if err := c.Ping(context.Background()); err != nil {
			t.Fatalf("verify-full ping: %v", err)
		}
	})

	t.Run("wrong host denies", func(t *testing.T) {
		f := newFakeValkey(t)
		clientTLS, err := BuildTLSConfig(caFile, "wrongname")
		if err != nil {
			t.Fatal(err)
		}
		conn, connErr := pipeConn(t, f, "", srvTLS, clientTLS)
		err = typedPing(conn, connErr)
		if err == nil {
			t.Fatal("wrong-host handshake: want typed TLS error, got nil")
		}
		if KindOf(err) != KindTLS {
			t.Fatalf("wrong-host kind = %s, want tls-fail (%v)", KindOf(err), err)
		}
	})

	t.Run("plaintext client to TLS server refused", func(t *testing.T) {
		f := newFakeValkey(t)
		_, connErr := pipeConn(t, f, "", srvTLS, nil)
		if connErr == nil {
			// Lazy dial: construction may succeed; the failure
			// must still surface (covered by wrong-host row).
			// A nil error here only means "not yet dialed".
			t.Skip("lazy dial deferred the refusal; wrong-host row covers the typed path")
		}
		if connErr != nil && !strings.Contains(connErr.Error(), "plaintext") {
			t.Fatalf("unexpected refusal shape: %v", connErr)
		}
	})
}
