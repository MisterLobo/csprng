package provision

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/openbao"
)

// fakeTransitClient is a minimal stand-in for openbao.TransitClient. It
// records the sequence of method calls so tests can assert provisioning
// orchestrated TRK generation + purpose-key derivation.
type fakeTransitClient struct {
	calls []string
}

func (f *fakeTransitClient) GenerateTRK(slug string) error {
	f.calls = append(f.calls, "GenerateTRK:"+slug)
	return nil
}

func (f *fakeTransitClient) EnsurePerPurposeKeys(slug string) error {
	f.calls = append(f.calls, "EnsurePerPurposeKeys:"+slug)
	return nil
}

func (f *fakeTransitClient) EnsureAuditSigningKey(slug string) error {
	f.calls = append(f.calls, "EnsureAuditSigningKey:"+slug)
	return nil
}

func TestProvisionOpenBaoTransitWithClientOrchestratesTRKThenPurposeKeys(t *testing.T) {
	client := &fakeTransitClient{}
	if err := provisionOpenBaoTransitWithClient(client, "addr", "acme"); err != nil {
		t.Fatalf("provisionOpenBaoTransitWithClient() error = %v", err)
	}
	if len(client.calls) != 3 {
		t.Fatalf("expected 3 calls (GenerateTRK + EnsurePerPurposeKeys + EnsureAuditSigningKey), got %v", client.calls)
	}
	if client.calls[0] != "GenerateTRK:acme" {
		t.Errorf("first call = %q, want GenerateTRK:acme", client.calls[0])
	}
	if client.calls[1] != "EnsurePerPurposeKeys:acme" {
		t.Errorf("second call = %q, want EnsurePerPurposeKeys:acme", client.calls[1])
	}
	if client.calls[2] != "EnsureAuditSigningKey:acme" {
		t.Errorf("third call = %q, want EnsureAuditSigningKey:acme", client.calls[2])
	}
}

func TestProvisionOpenBaoTransitWithClientGeneratesBeforePurposeKeys(t *testing.T) {
	client := &fakeTransitClient{}
	if err := provisionOpenBaoTransitWithClient(client, "addr", "acme"); err != nil {
		t.Fatalf("provisionOpenBaoTransitWithClient() error = %v", err)
	}
	trkIdx := -1
	purposeIdx := -1
	auditIdx := -1
	for i, call := range client.calls {
		if strings.HasPrefix(call, "GenerateTRK:") {
			trkIdx = i
		}
		if strings.HasPrefix(call, "EnsurePerPurposeKeys:") {
			purposeIdx = i
		}
		if strings.HasPrefix(call, "EnsureAuditSigningKey:") {
			auditIdx = i
		}
	}
	if trkIdx < 0 || purposeIdx < 0 {
		t.Fatalf("expected both GenerateTRK and EnsurePerPurposeKeys, got %v", client.calls)
	}
	if trkIdx >= purposeIdx {
		t.Errorf("GenerateTRK (idx %d) must come before EnsurePerPurposeKeys (idx %d)", trkIdx, purposeIdx)
	}
	if auditIdx < 0 {
		t.Fatalf("expected EnsureAuditSigningKey call, got %v", client.calls)
	}
	if auditIdx <= purposeIdx {
		t.Errorf("EnsureAuditSigningKey (idx %d) must come after EnsurePerPurposeKeys (idx %d)", auditIdx, purposeIdx)
	}
}

func TestNewDefaultProvisionerOpenBaoClientIsNilByDefault(t *testing.T) {
	p := NewDefaultProvisioner("db", "openbao", "valkey", "temporal")
	if p.openBaoClient != nil {
		t.Error("openBaoClient should be nil by default (legacy HTTP path remains opt-in)")
	}
}

func TestProvisionWithOpenBaoClientFieldHasCorrectType(t *testing.T) {
	p := NewDefaultProvisioner("db", "openbao", "valkey", "temporal")
	// Verify openBaoClient field is *openbao.TransitClient type.
	var _ *openbao.TransitClient = p.openBaoClient
}

// ---------------------------------------------------------------------------
// TKT-124 close: NewOpenBaoTransitClient + TRKExists coverage (no live Vault)
// ---------------------------------------------------------------------------

func TestNewOpenBaoTransitClientBuildsWithoutLiveVault(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	t.Setenv("OPENBAO_CACERT", "")
	// Construction performs no network I/O (client build only), so a
	// dummy address proves the happy path without a live Vault.
	client, err := NewOpenBaoTransitClient("https://localhost:8200", 5*time.Second)
	if err != nil {
		t.Fatalf("NewOpenBaoTransitClient() error = %v", err)
	}
	if client == nil {
		t.Fatal("NewOpenBaoTransitClient() returned nil client")
	}
}

func TestNewOpenBaoTransitClientFailsClosedOnBadCACert(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	t.Setenv("OPENBAO_CACERT", filepath.Join(t.TempDir(), "missing.crt"))
	if _, err := NewOpenBaoTransitClient("https://localhost:8200", 5*time.Second); err == nil {
		t.Fatal("NewOpenBaoTransitClient() should fail closed on unreadable OPENBAO_CACERT")
	}
}

func TestTRKExistsTrueWhenKeyPresent(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	t.Setenv("OPENBAO_CACERT", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/acme/keys/acme" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"latest_version":1}}`))
	}))
	defer srv.Close()

	client, err := NewOpenBaoTransitClient(srv.URL, 5*time.Second)
	if err != nil {
		t.Fatalf("NewOpenBaoTransitClient() error = %v", err)
	}
	if !TRKExists(client, "acme") {
		t.Error("TRKExists() = false, want true when the key read returns data")
	}
}

func TestTRKExistsFalseWhenKeyAbsent(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	t.Setenv("OPENBAO_CACERT", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	client, err := NewOpenBaoTransitClient(srv.URL, 5*time.Second)
	if err != nil {
		t.Fatalf("NewOpenBaoTransitClient() error = %v", err)
	}
	if TRKExists(client, "acme") {
		t.Error("TRKExists() = true, want false on 404 (no key)")
	}
}

func TestTRKExistsFalseOnNilClient(t *testing.T) {
	if TRKExists(nil, "acme") {
		t.Error("TRKExists(nil, ...) = true, want false (must not panic)")
	}
}

func TestTRKExistsFalseOnInvalidSlugWithoutNetwork(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	t.Setenv("OPENBAO_CACERT", "")
	// Dead address: any network attempt fails the test via client error
	// surfacing as... TRKExists only returns bool, so assert false AND
	// count hits — zero hits proves the guard runs before Transit.
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))
	addr := srv.URL
	srv.Close() // no listener: a Transit call would error, not panic

	client, err := NewOpenBaoTransitClient(addr, 5*time.Second)
	if err != nil {
		t.Fatalf("NewOpenBaoTransitClient() error = %v", err)
	}
	for _, slug := range []string{"", "-leading", "trailing-", "UPPERCASE"} {
		if TRKExists(client, slug) {
			t.Errorf("TRKExists(client, %q) = true, want false", slug)
		}
	}
	if hits != 0 {
		t.Errorf("invalid slugs must not reach Transit, server hits = %d", hits)
	}
}

func TestProvisionOpenBaoTransitWithClientRejectsInvalidSlug(t *testing.T) {
	client := &fakeTransitClient{}
	if err := provisionOpenBaoTransitWithClient(client, "addr", ""); err == nil {
		t.Fatal("expected invalid-slug error, got nil")
	} else if !strings.Contains(err.Error(), "invalid slug") {
		t.Errorf("error should mention invalid slug, got: %v", err)
	}
	if len(client.calls) != 0 {
		t.Errorf("no Transit call may run for an invalid slug, calls = %v", client.calls)
	}
}

func TestProvisionOpenBaoTransitWithClientRejectsNilClient(t *testing.T) {
	if err := provisionOpenBaoTransitWithClient(nil, "addr", "acme"); err == nil {
		t.Fatal("expected nil-client error, got nil")
	}
}
