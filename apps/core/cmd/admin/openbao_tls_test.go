package main

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// writeTestCAFile PEM-encodes the test server's certificate to a temp file,
// mimicking OPENBAO_CACERT pointing at the dev CA.
func writeTestCAFile(t *testing.T, srv *httptest.Server) string {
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

// TestAdminKeyListClientTLSWithCACert covers the admin secret-listing client
// construction path: with OPENBAO_CACERT trusting the server CA, the request
// succeeds.
func TestAdminKeyListClientTLSWithCACert(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	t.Setenv("OPENBAO_CACERT", writeTestCAFile(t, srv))
	req, err := newHTTPRequest("GET", srv.URL+"/v1/secret/metadata?list=true", nil)
	if err != nil {
		t.Fatalf("newHTTPRequest: %v", err)
	}
	resp, err := doHTTPRequest(req)
	if err != nil {
		t.Fatalf("doHTTPRequest with OPENBAO_CACERT should succeed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}

// TestAdminKeyListClientTLSWithoutCACertFails covers the TKT-072 failure mode
// on the admin path: without OPENBAO_CACERT the client uses system roots and
// the handshake against the test CA must abort.
func TestAdminKeyListClientTLSWithoutCACertFails(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	t.Setenv("OPENBAO_CACERT", "")
	req, err := newHTTPRequest("GET", srv.URL+"/v1/secret/metadata?list=true", nil)
	if err != nil {
		t.Fatalf("newHTTPRequest: %v", err)
	}
	if _, err := doHTTPRequest(req); err == nil {
		t.Fatal("expected TLS failure without OPENBAO_CACERT")
	}
}
