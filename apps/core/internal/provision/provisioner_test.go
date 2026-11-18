package provision

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Interface conformance is a compile-time guarantee for TKT-049 consumers.
var _ Provisioner = (*DefaultProvisioner)(nil)

func TestValidateSlug(t *testing.T) {
	tests := []struct {
		slug    string
		wantErr bool
	}{
		{"a", false},
		{"ab", false},
		{"abc", false},
		{"test-slug", false},
		{"tenant-123", false},
		{"my-tenant", false},
		{"a1-b2-c3", false},
		{"alphabetic", false},
		{"123456", false},
		{"abc123-def456", false},
		{"", true},
		{"-leading", true},
		{"trailing-", true},
		{"_underscore", true},
		{"dot.case", true},
		{"UPPERCASE", true},
		{"invalid slug", true},
		{"slug with spaces", true},
		{"special!char", true},
		{"unicode-slug-日本", true},
		{strings.Repeat("a", 65), true},
		{strings.Repeat("a", 64), false},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("slug=%q", tt.slug), func(t *testing.T) {
			err := ValidateSlug(tt.slug)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateSlug(%q) error = %v, wantErr %v", tt.slug, err, tt.wantErr)
			}
		})
	}
}

func TestTenantSpecValidate(t *testing.T) {
	if err := (TenantSpec{Slug: "acme-1"}).Validate(); err != nil {
		t.Errorf("valid spec rejected: %v", err)
	}
	if err := (TenantSpec{Slug: "-bad-"}).Validate(); err == nil {
		t.Error("invalid spec accepted")
	}
	if err := (TenantSpec{}).Validate(); err == nil {
		t.Error("empty spec accepted")
	}
}

func TestDerivedNames(t *testing.T) {
	if got := SchemaNameForSlug("acme"); got != "tenant_acme" {
		t.Errorf("SchemaNameForSlug = %q", got)
	}
	if got := ProvisionedKeyForSlug("acme"); got != "acme:provisioned" {
		t.Errorf("ProvisionedKeyForSlug = %q", got)
	}
	payload := string(ValkeySetPayload("acme"))
	if !strings.Contains(payload, "acme:provisioned") || !strings.Contains(payload, "SET") {
		t.Errorf("ValkeySetPayload missing key/op: %q", payload)
	}
	// Length prefix must match the key length for RESP framing.
	if want := fmt.Sprintf("$%d\r\nacme:provisioned\r\n", len("acme:provisioned")); !strings.Contains(payload, want) {
		t.Errorf("ValkeySetPayload bad length prefix: %q", payload)
	}
}

func TestNewDefaultProvisionerWiresSteps(t *testing.T) {
	p := NewDefaultProvisioner("db", "openbao", "valkey", "temporal")
	if p.temporal == nil || p.postgres == nil || p.openBao == nil || p.valkey == nil || p.tenants == nil {
		t.Fatal("expected all default steps to be wired")
	}
	if p.dbURL != "db" || p.openBaoAddr != "openbao" || p.valkeyAddr != "valkey" || p.temporalAddr != "temporal" {
		t.Errorf("addresses not stored: %+v", p)
	}
}

// withFakes replaces every infrastructure step with a stub.
func withFakes(p *DefaultProvisioner, fn func(ctx context.Context, slug string) error) *[]string {
	var calls []string
	wrap := func(name string) func(ctx context.Context, a, slug string) error {
		return func(_ context.Context, _, slug string) error {
			calls = append(calls, name)
			return fn(context.Background(), slug)
		}
	}
	_ = wrap
	p.temporal = func(ctx context.Context, _, slug string) error {
		calls = append(calls, "temporal")
		return fn(ctx, slug)
	}
	p.postgres = func(_ context.Context, _, _ string) error {
		calls = append(calls, "postgres")
		return nil
	}
	p.openBao = func(_, _ string) error {
		calls = append(calls, "openbao")
		return nil
	}
	p.valkey = func(_, _ string) error {
		calls = append(calls, "valkey")
		return nil
	}
	p.tenants = func(_ context.Context, _, _ string) error {
		calls = append(calls, "tenants")
		return nil
	}
	return &calls
}

func TestProvisionSuccessWithFakes(t *testing.T) {
	p := NewDefaultProvisioner("db", "openbao", "valkey", "temporal")
	calls := withFakes(p, func(_ context.Context, _ string) error { return nil })

	res, err := p.Provision(context.Background(), TenantSpec{Slug: "acme"})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if res.Slug != "acme" || res.Schema != "tenant_acme" ||
		res.TransitPath != "acme/transit/keys" || res.ValkeyPrefix != "acme:" {
		t.Errorf("unexpected result: %+v", res)
	}
	want := []string{"temporal", "postgres", "openbao", "valkey", "tenants"}
	if len(*calls) != len(want) {
		t.Fatalf("calls = %v, want %v", *calls, want)
	}
	for i := range want {
		if (*calls)[i] != want[i] {
			t.Fatalf("calls = %v, want %v", *calls, want)
		}
	}
}

func TestProvisionRejectsInvalidSlugWithoutTouchingInfra(t *testing.T) {
	p := NewDefaultProvisioner("db", "openbao", "valkey", "temporal")
	called := false
	p.temporal = func(_ context.Context, _, _ string) error { called = true; return nil }
	p.postgres = func(_ context.Context, _, _ string) error { called = true; return nil }
	p.openBao = func(_, _ string) error { called = true; return nil }
	p.valkey = func(_, _ string) error { called = true; return nil }
	p.tenants = func(_ context.Context, _, _ string) error { called = true; return nil }

	_, err := p.Provision(context.Background(), TenantSpec{Slug: "-bad-"})
	if err == nil {
		t.Fatal("expected validation error")
	}
	if !strings.Contains(err.Error(), "invalid slug") {
		t.Errorf("error should mention invalid slug: %v", err)
	}
	if called {
		t.Error("no infrastructure step may run for an invalid slug")
	}
}

func TestProvisionPropagatesStepErrors(t *testing.T) {
	steps := []struct {
		name    string
		failAt  string
		wantErr string
	}{
		{"temporal", "temporal", "temporal:"},
		{"postgres", "postgres", "postgres:"},
		{"openbao", "openbao", "openbao:"},
		{"valkey", "valkey", "valkey:"},
		{"tenants", "tenants", "tenants table:"},
	}

	for _, tt := range steps {
		t.Run(tt.name, func(t *testing.T) {
			p := NewDefaultProvisioner("db", "openbao", "valkey", "temporal")
			var calls []string
			boom := errors.New("boom")
			p.temporal = func(_ context.Context, _, _ string) error {
				calls = append(calls, "temporal")
				if tt.failAt == "temporal" {
					return boom
				}
				return nil
			}
			p.postgres = func(_ context.Context, _, _ string) error {
				calls = append(calls, "postgres")
				if tt.failAt == "postgres" {
					return boom
				}
				return nil
			}
			p.openBao = func(_, _ string) error {
				calls = append(calls, "openbao")
				if tt.failAt == "openbao" {
					return boom
				}
				return nil
			}
			p.valkey = func(_, _ string) error {
				calls = append(calls, "valkey")
				if tt.failAt == "valkey" {
					return boom
				}
				return nil
			}
			p.tenants = func(_ context.Context, _, _ string) error {
				calls = append(calls, "tenants")
				if tt.failAt == "tenants" {
					return boom
				}
				return nil
			}

			_, err := p.Provision(context.Background(), TenantSpec{Slug: "acme"})
			if err == nil {
				t.Fatal("expected step error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %v should carry step prefix %q", err, tt.wantErr)
			}
			// Later steps must not run after a failure.
			for i, c := range calls {
				if c == tt.failAt && i != len(calls)-1 {
					t.Errorf("steps ran after failure at %q: %v", tt.failAt, calls)
				}
			}
		})
	}
}

func TestProvisionHonoursCancelledContext(t *testing.T) {
	p := NewDefaultProvisioner("db", "openbao", "valkey", "temporal")
	calls := withFakes(p, func(ctx context.Context, _ string) error { return ctx.Err() })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := p.Provision(ctx, TenantSpec{Slug: "acme"})
	if err == nil {
		t.Fatal("expected context error")
	}
	if len(*calls) != 1 {
		t.Errorf("orchestration should stop at first failure, calls = %v", *calls)
	}
}

func TestSeedOrgAdminDeferred(t *testing.T) {
	p := NewDefaultProvisioner("db", "openbao", "valkey", "temporal")
	err := p.SeedOrgAdmin(context.Background(), SeedRequest{TenantID: "tid", UserID: "uid"})
	if !errors.Is(err, ErrSeedDeferred) {
		t.Errorf("SeedOrgAdmin = %v, want ErrSeedDeferred", err)
	}
}

// ---------------------------------------------------------------------------
// Temporal adapter tests removed: provisionTemporal now uses tctl
// (ADR-011) against the gRPC endpoint (:7233), not HTTP mocks.
// ---------------------------------------------------------------------------

func TestProvisionOpenBaoExists(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vault-Token") != "test-token" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := provisionOpenBaoTransit(srv.URL, "acme"); err != nil {
		t.Errorf("existing path should be idempotent: %v", err)
	}
}

func TestProvisionOpenBaoCreate(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	var mounts, keyPosts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/sys/mounts/") {
			mounts++
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		keyPosts++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := provisionOpenBaoTransit(srv.URL, "acme"); err != nil {
		t.Errorf("create flow: %v", err)
	}
	if mounts != 1 {
		t.Errorf("expected one mount-enable POST, got %d", mounts)
	}
	// TKT-124 (trued TKT-316w): one TRK create + one create per purpose (6 purposes).
	if keyPosts != 7 {
		t.Errorf("expected seven key create POSTs (TRK + 6 purpose keys), got %d", keyPosts)
	}
}

func TestProvisionOpenBaoMissingToken(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "")
	if err := provisionOpenBaoTransit("http://localhost:8200", "acme"); err == nil {
		t.Error("expected error without OPENBAO_TOKEN")
	}
}

func TestProvisionOpenBaoUnexpectedStatus(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	if err := provisionOpenBaoTransit(srv.URL, "acme"); err == nil {
		t.Error("expected error on 500")
	}
}

// ---------------------------------------------------------------------------
// TKT-072 mount-enable contract (httptest only, no live OpenBao)
// ---------------------------------------------------------------------------

func TestProvisionOpenBaoMountThenCreateOrder(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch {
		case strings.HasPrefix(r.URL.Path, "/v1/sys/mounts/"):
			if r.Method != http.MethodPost {
				t.Errorf("mount call should be POST, got %s", r.Method)
			}
			if r.Header.Get("X-Vault-Token") != "test-token" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet:
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	if err := provisionOpenBaoTransit(srv.URL, "acme"); err != nil {
		t.Fatalf("mount 204 + key GET 404 + key POST 200 should succeed: %v", err)
	}
	// TKT-089: the transit engine is mounted AT <slug>/, so key URLs are
	// /v1/<slug>/keys/<slug> — assert the exact paths (a nested /transit/
	// segment routes nowhere and 404s). TKT-124: the TRK check/create is
	// followed by one GET+POST per purpose key (identity, storage, audit,
	// booking, market, market-pub — openbao.AllPurposes order).
	want := []string{"POST /v1/sys/mounts/acme", "GET /v1/acme/keys/acme", "POST /v1/acme/keys/acme",
		"GET /v1/acme/keys/acme-identity", "POST /v1/acme/keys/acme-identity",
		"GET /v1/acme/keys/acme-storage", "POST /v1/acme/keys/acme-storage",
		"GET /v1/acme/keys/acme-audit", "POST /v1/acme/keys/acme-audit",
		"GET /v1/acme/keys/acme-booking", "POST /v1/acme/keys/acme-booking",
		"GET /v1/acme/keys/acme-market", "POST /v1/acme/keys/acme-market",
		"GET /v1/acme/keys/acme-market-pub", "POST /v1/acme/keys/acme-market-pub"}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	}
}

func TestProvisionOpenBaoKeyPresentSkipsCreate(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if strings.HasPrefix(r.URL.Path, "/v1/sys/mounts/") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// Key already exists: check GET 200 must short-circuit before create.
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := provisionOpenBaoTransit(srv.URL, "acme"); err != nil {
		t.Fatalf("mount 204 + key GET 200 should succeed: %v", err)
	}
	// TKT-124: the TRK check short-circuits its own create, but the
	// purpose-key checks still run (no keyless tenant on re-run).
	want := []string{"POST /v1/sys/mounts/acme", "GET /v1/acme/keys/acme",
		"GET /v1/acme/keys/acme-identity", "GET /v1/acme/keys/acme-storage",
		"GET /v1/acme/keys/acme-audit", "GET /v1/acme/keys/acme-booking", "GET /v1/acme/keys/acme-market", "GET /v1/acme/keys/acme-market-pub"}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v, want %v (no TRK create when the key exists, purpose checks still run)", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	}
}

func TestProvisionOpenBaoCreate404MentionsMount(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/sys/mounts/") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// Key absent on check, and the engine itself unroutable on create:
		// the error must point at the mount, not the generic create path.
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	err := provisionOpenBaoTransit(srv.URL, "acme")
	if err == nil {
		t.Fatal("expected actionable error on create 404")
	}
	for _, substr := range []string{`mount "acme" not found`, "sys/mounts/acme", "re-run setup"} {
		if !strings.Contains(err.Error(), substr) {
			t.Errorf("create 404 should mention the mount (%q), got: %v", substr, err)
		}
	}
}

func TestProvisionOpenBaoMountAlreadyInUseIsIdempotent(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	var keyGets int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/sys/mounts/") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errors":["path is already in use"]}`))
			return
		}
		keyGets++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := provisionOpenBaoTransit(srv.URL, "acme"); err != nil {
		t.Errorf("mount 400 already-in-use + key GET 200 should succeed: %v", err)
	}
	// TKT-124: TRK check + one check per purpose key (all 200 here).
	if keyGets != 7 {
		t.Errorf("expected key check to proceed after idempotent mount skip, key GETs = %d", keyGets)
	}
}

func TestProvisionOpenBaoMountTokenRejected(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "stale-token")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/sys/mounts/") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	err := provisionOpenBaoTransit(srv.URL, "acme")
	if err == nil {
		t.Fatal("expected token-stale error on mount 403")
	}
	if !strings.Contains(err.Error(), "openbao token rejected (403): wait for Tilt resource 'openbao-token' or re-run setup-local.sh to refresh OPENBAO_TOKEN") {
		t.Errorf("mount 403 should map to token-stale error, got: %v", err)
	}
}

func TestProvisionOpenBaoMountSealed(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/sys/mounts/") {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"errors":["Vault is sealed"]}`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	err := provisionOpenBaoTransit(srv.URL, "acme")
	if err == nil {
		t.Fatal("expected sealed error on mount 503")
	}
	if !strings.Contains(err.Error(), "openbao sealed") {
		t.Errorf("mount 503 sealed body should map to sealed error, got: %v", err)
	}
}

func TestProvisionOpenBaoMountUninitialized(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/sys/mounts/") {
			w.WriteHeader(http.StatusNotImplemented)
			_, _ = w.Write([]byte(`{"errors":["Vault is not initialized"]}`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	err := provisionOpenBaoTransit(srv.URL, "acme")
	if err == nil {
		t.Fatal("expected uninitialized error on mount 501")
	}
	if !strings.Contains(err.Error(), "openbao uninitialized") {
		t.Errorf("mount 501 not-initialized body should map to uninitialized error, got: %v", err)
	}
}

func TestProvisionOpenBaoMountBadRequestOtherIsError(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	var keyGets int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/sys/mounts/") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errors":["permission denied"]}`))
			return
		}
		keyGets++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	err := provisionOpenBaoTransit(srv.URL, "acme")
	if err == nil {
		t.Fatal("expected error on mount 400 with non-idempotent body (must not be swallowed)")
	}
	if !strings.Contains(err.Error(), "unexpected response") {
		t.Errorf("mount 400 with other body should surface classifyOpenBaoFailure error, got: %v", err)
	}
	if keyGets != 0 {
		t.Errorf("mount failure must short-circuit before key check, key GETs = %d", keyGets)
	}
}

func TestProvisionOpenBaoMountUnreachable(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	addr := srv.URL
	srv.Close() // no listener: mount POST fails with a transport error

	err := provisionOpenBaoTransit(addr, "acme")
	if err == nil {
		t.Fatal("expected unreachable error on transport failure")
	}
	if !strings.Contains(err.Error(), "openbao unreachable") {
		t.Errorf("transport error should map to unreachable error, got: %v", err)
	}
}

func TestProvisionOpenBaoMountMissingTokenPreserved(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "")
	err := provisionOpenBaoTransit("http://localhost:8200", "acme")
	if err == nil {
		t.Fatal("expected not-set error without OPENBAO_TOKEN")
	}
	if !strings.Contains(err.Error(), "OPENBAO_TOKEN environment variable not set") {
		t.Errorf("missing token behavior must be preserved, got: %v", err)
	}
}

// ---------------------------------------------------------------------------
// TKT-124 legacy purpose keys (httptest only, no live OpenBao)
// ---------------------------------------------------------------------------

// TestProvisionOpenBaoLegacyPurposeKeyBodiesAreDerived pins the create
// shape: purpose-key POSTs must carry the per-family creation spec from
// openbao.PerPurposeKeySpec (siblings: type aes256-gcm96 + derived=true;
// market-pub: type rsa-2048 + derived=false — mirroring
// TransitClient.EnsurePerPurposeKeys), while the TRK POST keeps the
// historic empty body.
func TestProvisionOpenBaoLegacyPurposeKeyBodiesAreDerived(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	bodies := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/sys/mounts/") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		bodies[r.URL.Path] = string(raw)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := provisionOpenBaoTransit(srv.URL, "acme"); err != nil {
		t.Fatalf("create flow: %v", err)
	}
	if got := bodies["/v1/acme/keys/acme"]; got != "" {
		t.Errorf("TRK create body = %q, want empty (historic shape)", got)
	}
	for _, purpose := range []string{"identity", "storage", "audit", "booking", "market"} {
		got := bodies["/v1/acme/keys/acme-"+purpose]
		if !strings.Contains(got, `"derived":true`) || !strings.Contains(got, "aes256-gcm96") {
			t.Errorf("purpose %q create body = %q, want type aes256-gcm96 + derived=true", purpose, got)
		}
	}
	if got := bodies["/v1/acme/keys/acme-market-pub"]; !strings.Contains(got, "rsa-2048") || !strings.Contains(got, `"derived":false`) {
		t.Errorf("purpose %q create body = %q, want type rsa-2048 + derived=false", "market-pub", got)
	} else if strings.Contains(got, "aes256-gcm96") {
		t.Errorf("purpose %q create body = %q, want no aes256-gcm96 on the RSA arm", "market-pub", got)
	}
}

// TestProvisionOpenBaoLegacyEnsuresPurposeKeysWhenTRKExists is the
// early-return regression test: a pre-existing TRK (GET 200) must NOT skip
// purpose-key creation — the tenant still gets all six purpose keys and
// no TRK create POST fires.
func TestProvisionOpenBaoLegacyEnsuresPurposeKeysWhenTRKExists(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	var trkPosts, purposePosts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/sys/mounts/") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodGet {
			if r.URL.Path == "/v1/acme/keys/acme" {
				w.WriteHeader(http.StatusOK) // TRK pre-exists
				return
			}
			w.WriteHeader(http.StatusNotFound) // purpose keys absent
			return
		}
		if r.URL.Path == "/v1/acme/keys/acme" {
			trkPosts++
		} else {
			purposePosts++
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := provisionOpenBaoTransit(srv.URL, "acme"); err != nil {
		t.Fatalf("TRK-exists flow: %v", err)
	}
	if trkPosts != 0 {
		t.Errorf("TRK create POSTs = %d, want 0 (key pre-exists)", trkPosts)
	}
	if purposePosts != 6 {
		t.Errorf("purpose create POSTs = %d, want 6 (no keyless tenant)", purposePosts)
	}
}

// TestProvisionOpenBaoLegacyPurposeCreateFailure verifies a purpose-key
// failure aborts onboarding with a purpose-scoped error (before the
// tenants-row step in Provision).
func TestProvisionOpenBaoLegacyPurposeCreateFailure(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/sys/mounts/") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if strings.HasSuffix(r.URL.Path, "acme-audit") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	err := provisionOpenBaoTransit(srv.URL, "acme")
	if err == nil {
		t.Fatal("expected error when a purpose-key create fails")
	}
	if !strings.Contains(err.Error(), `ensure purpose key "audit"`) {
		t.Errorf("error should scope to the failing purpose key, got: %v", err)
	}
}

// TestProvisionOpenBaoTransitRejectsInvalidSlug verifies the legacy entry
// point validates the slug BEFORE touching the network: with a dead
// address, an invalid slug must surface as a validation error (not a
// transport error) and emit zero requests.
func TestProvisionOpenBaoTransitRejectsInvalidSlug(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))
	addr := srv.URL
	srv.Close() // no listener: any network attempt errors

	for _, slug := range []string{"", "-leading", "trailing-", "UPPERCASE"} {
		if err := provisionOpenBaoTransit(addr, slug); err == nil {
			t.Errorf("slug %q: expected validation error, got nil", slug)
		} else if !strings.Contains(err.Error(), "invalid slug") {
			t.Errorf("slug %q: error should mention invalid slug, got: %v", slug, err)
		}
	}
	if hits != 0 {
		t.Errorf("invalid slugs must not reach the network, server hits = %d", hits)
	}
}

func TestProvisionPostgresConnectFailure(t *testing.T) {
	err := provisionPostgresSchema(context.Background(), "postgres://u:p@127.0.0.1:1/db?connect_timeout=1", "acme")
	if err == nil {
		t.Error("expected connect error for unreachable DB")
	} else if !strings.Contains(err.Error(), "connect") {
		t.Errorf("error should mention connect: %v", err)
	}
}

func TestUpdateTenantsConnectFailure(t *testing.T) {
	err := updateTenantsSubdomain(context.Background(), "postgres://u:p@127.0.0.1:1/db?connect_timeout=1", "acme")
	if err == nil {
		t.Error("expected connect error for unreachable DB")
	} else if !strings.Contains(err.Error(), "connect") {
		t.Errorf("error should mention connect: %v", err)
	}
}

// TestUpdateTenantsSubdomainRejectsInvalidSlug verifies the create-path
// upsert validates the slug BEFORE touching the database: an invalid
// slug must surface as a validation error, never as a connect/query
// error. The unreachable DSN proves no connection was attempted — a
// connect failure would mention "connect", not "invalid slug".
func TestUpdateTenantsSubdomainRejectsInvalidSlug(t *testing.T) {
	for _, slug := range []string{"", "-leading", "trailing-", "UPPERCASE", "has space"} {
		t.Run(fmt.Sprintf("slug=%q", slug), func(t *testing.T) {
			err := updateTenantsSubdomain(context.Background(), "postgres://u:p@127.0.0.1:1/db?connect_timeout=1", slug)
			if err == nil {
				t.Fatalf("expected validation error for slug %q", slug)
			}
			if !strings.Contains(err.Error(), "invalid slug") {
				t.Errorf("error should mention invalid slug, got: %v", err)
			}
		})
	}
}

// TestUpdateTenantByIDValidation verifies the update-path entry point
// enforces the TKT-052 reconciliation contract without a database:
// the tenant id must be a UUID (canonical identity), the subdomain
// must be non-empty, and the slug must pass the provision validator.
// None of these cases may attempt a connection.
func TestUpdateTenantByIDValidation(t *testing.T) {
	const dsn = "postgres://u:p@127.0.0.1:1/db?connect_timeout=1"
	const validID = "550e8400-e29b-41d4-a716-446655440000"

	tests := []struct {
		name       string
		tenantID   string
		subdomain  string
		slug       string
		wantSubstr string
	}{
		{"empty tenant id", "", "acme", "acme", "invalid tenant id"},
		{"non-UUID tenant id", "acme", "acme", "acme", "invalid tenant id"},
		{"subdomain used as id", "acme.csprng.app", "acme", "acme", "invalid tenant id"},
		{"empty subdomain", validID, "", "acme", "subdomain cannot be empty"},
		{"blank subdomain", validID, "   ", "acme", "subdomain cannot be empty"},
		{"empty slug", validID, "acme", "", "invalid slug"},
		{"bad slug", validID, "acme", "-bad-", "invalid slug"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := UpdateTenantByID(context.Background(), dsn, tt.tenantID, tt.subdomain, tt.slug)
			if err == nil {
				t.Fatal("expected validation error, got nil")
			}
			if !strings.Contains(err.Error(), tt.wantSubstr) {
				t.Errorf("error %q should contain %q", err, tt.wantSubstr)
			}
		})
	}
}

// TestUpdateTenantByIDConnectFailure verifies the update path reaches
// the database once validation passes: with a valid id/subdomain/slug
// triple and an unreachable DSN, the error must be a connect error.
func TestUpdateTenantByIDConnectFailure(t *testing.T) {
	err := UpdateTenantByID(context.Background(),
		"postgres://u:p@127.0.0.1:1/db?connect_timeout=1",
		"550e8400-e29b-41d4-a716-446655440000", "acme", "acme")
	if err == nil {
		t.Error("expected connect error for unreachable DB")
	} else if !strings.Contains(err.Error(), "connect") {
		t.Errorf("error should mention connect: %v", err)
	}
}

// ---------------------------------------------------------------------------
// TKT-072 OPENBAO_CACERT (httptest TLS only, no live OpenBao)
// ---------------------------------------------------------------------------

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

func TestProvisionOpenBaoTransitTLSWithCACert(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vault-Token") != "test-token" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	t.Setenv("OPENBAO_CACERT", writeTestCAFile(t, srv))
	if err := provisionOpenBaoTransit(srv.URL, "acme"); err != nil {
		t.Errorf("TLS server with OPENBAO_CACERT should succeed: %v", err)
	}
}

func TestProvisionOpenBaoTransitTLSWithoutCACertFails(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// Unset/empty keeps system roots, which do not trust the test CA:
	// the handshake must abort (the TKT-072 live failure mode).
	t.Setenv("OPENBAO_CACERT", "")
	err := provisionOpenBaoTransit(srv.URL, "acme")
	if err == nil {
		t.Fatal("expected TLS failure without OPENBAO_CACERT")
	}
	if !strings.Contains(err.Error(), "openbao unreachable") {
		t.Errorf("TLS handshake failure should surface as unreachable, got: %v", err)
	}
}

func TestProvisionOpenBaoTransitBadCACertIsError(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	t.Setenv("OPENBAO_CACERT", filepath.Join(t.TempDir(), "missing.crt"))
	if err := provisionOpenBaoTransit("https://localhost:8200", "acme"); err == nil {
		t.Error("expected error for unreadable OPENBAO_CACERT")
	}
}

// ---------------------------------------------------------------------------
// TKT-089 https scheme preservation (httptest TLS only, no live OpenBao)
// ---------------------------------------------------------------------------

// TestProvisionOpenBaoTransitHTTPSPreservedEndToEnd pins the TKT-089 fix:
// an https:// addr must reach the mount, key-check, and key-create URLs
// over TLS. Every request must arrive on a TLS connection (r.TLS != nil —
// a plaintext http:// addr against the TLS-only listener dies as EOF) and
// the full create path (mount 204, key GET 404, key POST 200) must succeed
// against the corrected /v1/<slug>/keys/<slug> paths (no /transit/ segment).
func TestProvisionOpenBaoTransitHTTPSPreservedEndToEnd(t *testing.T) {
	t.Setenv("OPENBAO_TOKEN", "test-token")
	var calls []string
	var plaintext int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.TLS == nil {
			plaintext++
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/v1/sys/mounts/"):
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet:
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	t.Setenv("OPENBAO_CACERT", writeTestCAFile(t, srv))
	if err := provisionOpenBaoTransit(srv.URL, "acme"); err != nil {
		t.Fatalf("https mount/check/create flow should succeed: %v", err)
	}
	if !strings.HasPrefix(srv.URL, "https://") {
		t.Fatalf("test server URL should carry the https scheme, got %q", srv.URL)
	}
	want := []string{"POST /v1/sys/mounts/acme", "GET /v1/acme/keys/acme", "POST /v1/acme/keys/acme",
		"GET /v1/acme/keys/acme-identity", "POST /v1/acme/keys/acme-identity",
		"GET /v1/acme/keys/acme-storage", "POST /v1/acme/keys/acme-storage",
		"GET /v1/acme/keys/acme-audit", "POST /v1/acme/keys/acme-audit",
		"GET /v1/acme/keys/acme-booking", "POST /v1/acme/keys/acme-booking",
		"GET /v1/acme/keys/acme-market", "POST /v1/acme/keys/acme-market",
		"GET /v1/acme/keys/acme-market-pub", "POST /v1/acme/keys/acme-market-pub"}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	}
	if plaintext != 0 {
		t.Errorf("all %d requests must arrive over TLS, %d arrived plaintext", len(calls), plaintext)
	}
}

// ---------------------------------------------------------------------------
// TKT-091 hermetic RESP-over-TLS tests (fake TLS server, no live DB)
// ---------------------------------------------------------------------------

func generateSelfSignedCert() (tls.Certificate, error) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return tls.Certificate{}, err
	}
	template := x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    time.Now(),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		DNSNames:     []string{"localhost"},
	}
	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &priv.PublicKey, priv)
	if err != nil {
		return tls.Certificate{}, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	keyPEM := pem.EncodeToMemory(
		&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)},
	)
	return tls.X509KeyPair(certPEM, keyPEM)
}

func startFakeValkeyServer(t *testing.T, handler func(net.Conn, []string)) string {
	t.Helper()
	cert, err := generateSelfSignedCert()
	if err != nil {
		t.Fatalf("generate test cert: %v", err)
	}
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
	})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { listener.Close() })

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return // listener closed
			}
			go func(c net.Conn) {
				defer c.Close()
				reader := bufio.NewReader(c)
				// Simple RESP array reader: read array header *N, then N bulk strings ($len\r\nvalue\r\n)
				for {
					line, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimSpace(line)
					if !strings.HasPrefix(line, "*") {
						// Not an array (should not happen for our commands), ignore
						continue
					}
				count := 0
				fmt.Sscanf(line, "*%d", &count)
				var elems []string
				for count > 0 {
						lenLine, err := reader.ReadString('\n')
						if err != nil {
							return
						}
						lenLine = strings.TrimSpace(lenLine)
						var bulkLen int
						fmt.Sscanf(lenLine, "$%d", &bulkLen)
						bulk := make([]byte, bulkLen)
						_, err = io.ReadFull(reader, bulk)
						if err != nil {
							return
						}
						_, _ = reader.ReadString('\n') // consume \r\n after bulk
						elems = append(elems, string(bulk))
						count--
					}
					handler(c, elems)
				}
			}(conn)
		}
	}()

	return listener.Addr().String()
}

func TestProvisionValkeyPrefixTLSSuccess(t *testing.T) {
	valkeyTLSInsecureSkipVerify = true
	defer func() { valkeyTLSInsecureSkipVerify = false }()

	var calls [][]string
	addr := startFakeValkeyServer(t, func(conn net.Conn, elems []string) {
		calls = append(calls, elems)
		switch elems[0] {
		case "AUTH":
			_, _ = conn.Write([]byte("+OK\r\n"))
		case "PING":
			_, _ = conn.Write([]byte("+PONG\r\n"))
		case "SET":
			_, _ = conn.Write([]byte("+OK\r\n"))
		default:
			_, _ = conn.Write([]byte("-ERR unknown command\r\n"))
		}
	})

	err := provisionValkeyPrefix(addr, "test-tenant")
	if err != nil {
		t.Fatalf("expected success, got: %v", err)
	}
	if len(calls) != 3 {
		t.Fatalf("expected 3 RESP commands (AUTH, PING, SET), got %d: %v", len(calls), calls)
	}
	if calls[0][0] != "AUTH" || len(calls[0]) < 3 {
		t.Errorf("first command must be AUTH with user+password, got %v", calls[0])
	}
	if calls[1][0] != "PING" {
		t.Errorf("second command must be PING, got %v", calls[1])
	}
	if calls[2][0] != "SET" {
		t.Errorf("third command must be SET, got %v", calls[2])
	}
}

func TestProvisionValkeyPrefixTLSErrorAuthRejected(t *testing.T) {
	valkeyTLSInsecureSkipVerify = true
	defer func() { valkeyTLSInsecureSkipVerify = false }()

	addr := startFakeValkeyServer(t, func(conn net.Conn, elems []string) {
		if elems[0] == "AUTH" {
			_, _ = conn.Write([]byte("-ERR invalid password\r\n"))
		} else {
			_, _ = conn.Write([]byte("-ERR unexpected\r\n"))
		}
	})

	err := provisionValkeyPrefix(addr, "test-tenant")
	if err == nil {
		t.Fatal("expected auth-rejected error")
	}
	if !strings.Contains(err.Error(), "auth rejected") {
		t.Errorf("error should mention auth rejected, got: %v", err)
	}
}

func TestProvisionValkeyPrefixTLSErrorPingUnexpected(t *testing.T) {
	valkeyTLSInsecureSkipVerify = true
	defer func() { valkeyTLSInsecureSkipVerify = false }()

	addr := startFakeValkeyServer(t, func(conn net.Conn, elems []string) {
		switch elems[0] {
		case "AUTH":
			_, _ = conn.Write([]byte("+OK\r\n"))
		case "PING":
			_, _ = conn.Write([]byte("-ERR ping failed\r\n"))
		case "SET":
			_, _ = conn.Write([]byte("+OK\r\n"))
		}
	})

	err := provisionValkeyPrefix(addr, "test-tenant")
	if err == nil {
		t.Fatal("expected ping-unexpected error")
	}
	if !strings.Contains(err.Error(), "ping unexpected") {
		t.Errorf("error should mention ping unexpected, got: %v", err)
	}
}
