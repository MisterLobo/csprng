package config

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeServerCAFile PEM-encodes srv's certificate to a temp file and returns
// its path, mimicking OPENBAO_CACERT pointing at the dev CA.
func writeServerCAFile(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	cert := srv.Certificate()
	if cert == nil {
		t.Fatal("test TLS server has no certificate")
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	path := filepath.Join(t.TempDir(), "ca.crt")
	if err := os.WriteFile(path, pemBytes, 0644); err != nil {
		t.Fatalf("write CA file: %v", err)
	}
	return path
}

func TestOpenBaoHTTPClientDefaultsToSystemRootsWhenUnset(t *testing.T) {
	t.Setenv(OpenBaoCACertEnv, "")
	c, err := OpenBaoHTTPClient(5 * time.Second)
	if err != nil {
		t.Fatalf("OpenBaoHTTPClient: %v", err)
	}
	if c.Transport != nil {
		t.Error("expected default transport (nil) when OPENBAO_CACERT is unset")
	}
	if c.Timeout != 5*time.Second {
		t.Errorf("Timeout = %v, want 5s", c.Timeout)
	}
}

func TestOpenBaoHTTPClientMissingFileIsError(t *testing.T) {
	t.Setenv(OpenBaoCACertEnv, filepath.Join(t.TempDir(), "missing.crt"))
	if _, err := OpenBaoHTTPClient(5 * time.Second); err == nil {
		t.Error("expected error for missing OPENBAO_CACERT file")
	}
}

func TestOpenBaoHTTPClientInvalidPEMIsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ca.crt")
	if err := os.WriteFile(path, []byte("not a certificate"), 0644); err != nil {
		t.Fatalf("write bad CA file: %v", err)
	}
	t.Setenv(OpenBaoCACertEnv, path)
	if _, err := OpenBaoHTTPClient(5 * time.Second); err == nil {
		t.Error("expected error for OPENBAO_CACERT with no valid certificates")
	}
}

func TestOpenBaoHTTPClientTrustsConfiguredCA(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	t.Setenv(OpenBaoCACertEnv, writeServerCAFile(t, srv))
	c, err := OpenBaoHTTPClient(5 * time.Second)
	if err != nil {
		t.Fatalf("OpenBaoHTTPClient: %v", err)
	}
	tr, ok := c.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("Transport = %T, want *http.Transport", c.Transport)
	}
	if tr.TLSClientConfig == nil || tr.TLSClientConfig.RootCAs == nil {
		t.Fatal("expected RootCAs pool from OPENBAO_CACERT")
	}
	resp, err := c.Get(srv.URL)
	if err != nil {
		t.Fatalf("GET with configured CA: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}
