package openbao

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	openbaoapi "github.com/openbao/openbao/api/v2"
)

const (
	// blindIndexMount is the transit mount for PII blind index keys.
	// Created idempotently on startup by ensureBlindIndexMount (TKT-124).
	blindIndexMount = "pii"

	// blindIndexKeyName is the Transit key name for HMAC blind indexes.
	blindIndexKeyName = "pii-blind-index"
)

// BlindIndexService computes HMAC blind indexes via OpenBao Transit.
//
// The pepper material never leaves Transit — the server sends the email
// (or sub) to Transit and receives the HMAC-SHA256 tag. Application code
// holds zero key material (TKT-127 Decision log: "Pepper material never
// leaves Transit").
type BlindIndexService struct {
	client *openbaoapi.Client
}

// NewBlindIndexService returns a BlindIndexService bound to the OpenBao
// address from OPENBAO_ADDR. It uses the official OpenBao Go SDK (api.NewClient).
// OPENBAO_TOKEN must be set in the environment for auth.
// OPENBAO_CACERT, when set, is loaded as the CA bundle for TLS.
//
// On startup it idempotently ensures the pii Transit mount and HMAC key
// exist (same pattern as tenant TRK mounts in transit.go GenerateTRK).
func NewBlindIndexService() (*BlindIndexService, error) {
	addr := os.Getenv("OPENBAO_ADDR")
	if addr == "" {
		return nil, fmt.Errorf("openbao: OPENBAO_ADDR not set")
	}

	token := strings.TrimSpace(os.Getenv("OPENBAO_TOKEN"))
	if token == "" {
		return nil, fmt.Errorf("openbao: OPENBAO_TOKEN not set")
	}

	// Build HTTP client with optional CA cert.
	httpClient := &http.Client{Timeout: 5 * time.Second}
	if caPath := os.Getenv("OPENBAO_CACERT"); caPath != "" {
		pem, err := os.ReadFile(caPath)
		if err != nil {
			return nil, fmt.Errorf("openbao: read CA cert %s: %w", caPath, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("openbao: no valid certificates in %s", caPath)
		}
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.TLSClientConfig = &tls.Config{RootCAs: pool}
		httpClient.Transport = transport
	}

	client, err := openbaoapi.NewClient(&openbaoapi.Config{
		Address:    addr,
		HttpClient: httpClient,
		Timeout:    5 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("openbao: create BlindIndexService client: %w", err)
	}
	client.SetToken(token)

	if err := ensureBlindIndexMount(client); err != nil {
		return nil, err
	}

	return &BlindIndexService{client: client}, nil
}

// ensureBlindIndexMount idempotently creates the pii Transit mount and the
// pii-blind-index HMAC key if they do not already exist. This replaces the
// manual operator ceremony (TKT-124).
func ensureBlindIndexMount(client *openbaoapi.Client) error {
	// Check if mount exists by listing all mounts.
	mountInfo, err := client.Sys().ListMounts()
	if err != nil {
		return fmt.Errorf("openbao: list mounts: %w", err)
	}
	mountExists := false
	for path := range mountInfo {
		// Mount paths come back with trailing slash, e.g. "pii/".
		if strings.TrimSuffix(path, "/") == blindIndexMount {
			mountExists = true
			break
		}
	}
	if !mountExists {
		if err := client.Sys().Mount(blindIndexMount, &openbaoapi.MountInput{Type: "transit"}); err != nil {
			if !strings.Contains(err.Error(), "path is already in use") {
				return fmt.Errorf("openbao: enable %s transit mount: %w", blindIndexMount, err)
			}
		}
	}

	// Check if key exists by reading the key metadata.
	keyPath := fmt.Sprintf("%s/keys/%s", blindIndexMount, blindIndexKeyName)
	if _, err := client.Logical().Read(keyPath); err != nil {
		if !strings.Contains(err.Error(), "not found") && !strings.Contains(err.Error(), "404") {
			return fmt.Errorf("openbao: read %s key: %w", blindIndexKeyName, err)
		}
		// Key does not exist — create it.
		if _, err := client.Logical().Write(keyPath, map[string]interface{}{
			"type": "hmac",
		}); err != nil {
			if !strings.Contains(err.Error(), "key already exists") {
				return fmt.Errorf("openbao: create %s key: %w", blindIndexKeyName, err)
			}
		}
	}

	return nil
}

// computeHMAC sends value to OpenBao Transit for HMAC-SHA256 computation.
// The Transit endpoint is /v1/<mount>/hmac/<key_name> with base64 input.
func (s *BlindIndexService) computeHMAC(ctx context.Context, value string) (string, error) {
	if value == "" {
		return "", fmt.Errorf("openbao hmac: empty input value")
	}
	if s.client == nil {
		return "", fmt.Errorf("openbao hmac: client not initialized")
	}

	path := fmt.Sprintf("%s/hmac/%s", blindIndexMount, blindIndexKeyName)
	data := map[string]interface{}{
		"input":     base64.StdEncoding.EncodeToString([]byte(value)),
		"algorithm": "sha2-256",
	}

	secret, err := s.client.Logical().WriteWithContext(ctx, path, data)
	if err != nil {
		return "", fmt.Errorf("openbao hmac: transit write: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return "", fmt.Errorf("openbao hmac: empty response from transit")
	}

	hmac, ok := secret.Data["hmac"].(string)
	if !ok || hmac == "" {
		return "", fmt.Errorf("openbao hmac: no hmac in transit response")
	}
	return hmac, nil
}

// BlindIndexEmailLookup computes HMAC-SHA256(email) for the public.users
// and public.invitations email_lookup columns.
func (s *BlindIndexService) BlindIndexEmailLookup(ctx context.Context, email string) (string, error) {
	return s.computeHMAC(ctx, email)
}

// BlindIndexOpaqueSub computes the opaque_records.sub blind index.
// For tenant records (tenantID non-empty): HMAC-SHA256(email + ":" + tenantID).
// For B1 admin records (tenantID empty): HMAC-SHA256(email).
func (s *BlindIndexService) BlindIndexOpaqueSub(ctx context.Context, email, tenantID string) (string, error) {
	if email == "" {
		return "", fmt.Errorf("openbao hmac: empty email for opaque sub")
	}
	if tenantID != "" {
		return s.computeHMAC(ctx, email+":"+tenantID)
	}
	return s.computeHMAC(ctx, email)
}

// BlindIndexBootstrapSub computes HMAC-SHA256(sub) for the
// bootstrap_sessions.sub_lookup column.
func (s *BlindIndexService) BlindIndexBootstrapSub(ctx context.Context, sub string) (string, error) {
	return s.computeHMAC(ctx, sub)
}
