package openbao

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/openbao/openbao/api/v2"
)

// logicalClient is the testable seam for Transit operations. It wraps
// the subset of the openbao/api.Logical interface we use. Production
// uses logicalAPIImpl; tests inject a fake.
type logicalClient interface {
	Write(path string, data map[string]interface{}) (*api.Secret, error)
	Read(path string) (*api.Secret, error)
	Delete(path string) (*api.Secret, error)
}

// logicalAPIImpl adapts *api.Logical to logicalClient.
type logicalAPIImpl struct {
	logical *api.Logical
}

func (l *logicalAPIImpl) Write(path string, data map[string]interface{}) (*api.Secret, error) {
	return l.logical.Write(path, data)
}

func (l *logicalAPIImpl) Read(path string) (*api.Secret, error) {
	return l.logical.Read(path)
}

func (l *logicalAPIImpl) Delete(path string) (*api.Secret, error) {
	return l.logical.Delete(path)
}

// TransitClient is the official OpenBao SDK-based client for L2 key
// lifecycle operations (TKT-124). It wraps the openbao/api.Client and
// provides a purpose-scoped, audit-ready interface.
//
// Per module-subsystem.md §2.9, this is the sidecar communication path;
// each runtime talks to its local OpenBao agent over IPC/localhost.
type TransitClient struct {
	addr       string
	token      string
	logical    logicalClient
	sysMount   func(path string, input *api.MountInput) error
	sysUnmount func(path string) error
	timeout    time.Duration
}

// TransitClientConfig holds the fields needed to build a TransitClient.
type TransitClientConfig struct {
	// Addr is the OpenBao server address (e.g. https://localhost:8200).
	Addr string
	// Token is the Vault token for Transit auth (X-Vault-Token).
	Token string
	// CACertPath, when non-empty, loads a PEM CA bundle from this path.
	CACertPath string
	// Timeout bounds every Transit RPC. Default 10s if unset.
	Timeout time.Duration
}

// NewTransitClient builds a TransitClient from cfg. It fails closed on TLS
// misconfiguration: a set-but-unreadable CACertPath or invalid PEM is an
// error, never silent fallback (mirrors config.OpenBaoHTTPClient).
func NewTransitClient(cfg TransitClientConfig) (*TransitClient, error) {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	apiConfig := api.DefaultConfig()
	apiConfig.Address = cfg.Addr
	apiConfig.HttpClient = &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs: systemCertPool(),
			},
		},
	}

	if caPath := strings.TrimSpace(cfg.CACertPath); caPath != "" {
		pool, err := loadCerts(caPath)
		if err != nil {
			return nil, fmt.Errorf("openbao: TLS config: %w", err)
		}
		apiConfig.HttpClient.Transport = &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool},
		}
	}

	client, err := api.NewClient(apiConfig)
	if err != nil {
		return nil, fmt.Errorf("openbao: client: %w", err)
	}
	client.SetToken(cfg.Token)

	return &TransitClient{
		addr:     cfg.Addr,
		token:    cfg.Token,
		logical:  &logicalAPIImpl{client.Logical()},
		sysMount: client.Sys().Mount,
		sysUnmount: func(path string) error {
			return client.Sys().Unmount(path)
		},
		timeout: timeout,
	}, nil
}

// systemCertPool returns the system cert pool (best-effort; returns empty on error).

// Logical returns the logical client for Transit operations.
func (c *TransitClient) Logical() logicalClient {
	return c.logical
}
func systemCertPool() *x509.CertPool {
	pool, err := x509.SystemCertPool()
	if err != nil {
		return x509.NewCertPool()
	}
	return pool
}

// loadCerts reads a PEM CA bundle from path and returns a CertPool.
func loadCerts(path string) (*x509.CertPool, error) {
	pem, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("no valid certificates in %s", path)
	}
	return pool, nil
}

// TransitPath returns the mount prefix for a slug ("<slug>").
func (c *TransitClient) TransitPath(slug string) string {
	return TransitPath(slug)
}

// GenerateTRK creates a non-exportable Transit key for the tenant slug at
// /v1/<slug>/keys/<slug>. On success, the TRK exists in OpenBao Transit as
// a non-exportable key; no key material is returned. Idempotent: a 400 with
// "key already exists" is treated as success.
func (c *TransitClient) GenerateTRK(slug string) error {
	if c.sysMount != nil {
		if err := c.sysMount(slug, &api.MountInput{Type: "transit"}); err != nil &&
			!strings.Contains(err.Error(), "path is already in use") {
			return fmt.Errorf("mount enable: %w", err)
		}
	}
	_, err := c.logical.Write(fmt.Sprintf("%s/keys/%s", slug, slug), map[string]interface{}{
		"type": "aes256-gcm96",
	})
	if err != nil && !strings.Contains(err.Error(), "key already exists") {
		return fmt.Errorf("ensure key: %w", err)
	}
	return nil
}

// RotateTRK rotates the tenant's TRK via Transit's rotate endpoint
// POST /v1/<slug>/keys/<slug>/rotate.
func (c *TransitClient) RotateTRK(slug string) error {
	_, err := c.logical.Write(fmt.Sprintf("%s/keys/%s/rotate", slug, slug), nil)
	if err != nil {
		return fmt.Errorf("rotate trk: %w", err)
	}
	return nil
}

// DestroyTRK permanently deletes ALL versions of the tenant's TRK.
func (c *TransitClient) DestroyTRK(slug string) error {
	_, err := c.logical.Write(fmt.Sprintf("%s/keys/%s/destroy", slug, slug), nil)
	if err != nil {
		return fmt.Errorf("destroy trk: %w", err)
	}
	return nil
}

// DestroyMount removes the entire transit mount for the tenant slug.
func (c *TransitClient) DestroyMount(slug string) error {
	if c.sysUnmount != nil {
		if err := c.sysUnmount(slug); err != nil {
			return fmt.Errorf("destroy mount: %w", err)
		}
	}
	return nil
}

// WrapDEK wraps plaintextDEK with the tenant's TRK at /v1/<slug>/wrap/<slug>.
//
// Live Transit semantics: the plaintext parameter is base64-encoded;
// the response ciphertext is a raw "vault:vN:..." string which is
// returned VERBATIM as raw string bytes (NOT re-encoded). Callers must
// persist it opaquely and hand it back to UnwrapDEK unchanged.
func (c *TransitClient) WrapDEK(slug string, plaintextDEK []byte, context string) ([]byte, error) {
	if len(plaintextDEK) == 0 {
		return nil, fmt.Errorf("openbao: wrap DEK: plaintext DEK is empty")
	}
	data := map[string]interface{}{
		"plaintext": base64.StdEncoding.EncodeToString(plaintextDEK),
	}
	if context != "" {
		data["context"] = base64.StdEncoding.EncodeToString([]byte(context))
	}
	secret, err := c.logical.Write(fmt.Sprintf("%s/wrap/%s", slug, slug), data)
	if err != nil {
		return nil, fmt.Errorf("wrap DEK: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return nil, fmt.Errorf("wrap DEK: empty response")
	}
	ct, ok := secret.Data["ciphertext"].(string)
	if !ok {
		return nil, fmt.Errorf("wrap DEK: no ciphertext in response")
	}
	return []byte(ct), nil
}

// UnwrapDEK unwraps ciphertextDEK with the tenant's TRK at
// /v1/<slug>/unwrap/<slug>.
//
// Live Transit semantics: the ciphertext parameter is the raw
// "vault:vN:..." string returned by WrapDEK and MUST be sent verbatim —
// base64-encoding it first double-encodes (the vault: prefix is not
// base64) and live Transit rejects it. This mirrors Decrypt, which
// likewise sends ciphertext raw. The response plaintext IS base64 and
// is decoded here. Context (kid binding / AAD), when set, is
// base64-encoded per Transit's convention for derived keys.
func (c *TransitClient) UnwrapDEK(slug string, ciphertextDEK []byte, context string) ([]byte, error) {
	if len(ciphertextDEK) == 0 {
		return nil, fmt.Errorf("openbao: unwrap DEK: ciphertext is empty")
	}
	data := map[string]interface{}{
		"ciphertext": string(ciphertextDEK),
	}
	if context != "" {
		data["context"] = base64.StdEncoding.EncodeToString([]byte(context))
	}
	secret, err := c.logical.Write(fmt.Sprintf("%s/unwrap/%s", slug, slug), data)
	if err != nil {
		return nil, fmt.Errorf("unwrap DEK: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return nil, fmt.Errorf("unwrap DEK: empty response")
	}
	pt, ok := secret.Data["plaintext"].(string)
	if !ok {
		return nil, fmt.Errorf("unwrap DEK: no plaintext in response")
	}
	decoded, err := base64.StdEncoding.DecodeString(pt)
	if err != nil {
		return nil, fmt.Errorf("unwrap DEK decode: %w", err)
	}
	return decoded, nil
}

// HMAC computes HMAC-SHA256 of input using the tenant's Transit key at
// /v1/<slug>/hmac/<slug>.
func (c *TransitClient) HMAC(slug string, input []byte, algorithm string) (string, error) {
	if algorithm == "" {
		algorithm = "sha2-256"
	}
	data := map[string]interface{}{
		"input":     base64.StdEncoding.EncodeToString(input),
		"algorithm": algorithm,
	}
	secret, err := c.logical.Write(fmt.Sprintf("%s/hmac/%s", slug, slug), data)
	if err != nil {
		return "", fmt.Errorf("hmac: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return "", fmt.Errorf("hmac: empty response")
	}
	hmacVal, ok := secret.Data["hmac"].(string)
	if !ok {
		return "", fmt.Errorf("hmac: no hmac in response")
	}
	return hmacVal, nil
}

// VerifyHMAC verifies an HMAC value against an input using the tenant's
// Transit key at /v1/<slug>/verify/<slug>.
func (c *TransitClient) VerifyHMAC(slug string, input []byte, algorithm, hmac string) (bool, error) {
	if algorithm == "" {
		algorithm = "sha2-256"
	}
	data := map[string]interface{}{
		"input":     base64.StdEncoding.EncodeToString(input),
		"algorithm": algorithm,
		"hmac":      hmac,
	}
	secret, err := c.logical.Write(fmt.Sprintf("%s/verify/%s", slug, slug), data)
	if err != nil {
		return false, fmt.Errorf("verify hmac: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return false, fmt.Errorf("verify hmac: empty response")
	}
	valid, ok := secret.Data["valid"].(bool)
	if !ok {
		return false, fmt.Errorf("verify hmac: no valid in response")
	}
	return valid, nil
}

// Encrypt encrypts plaintext with the tenant's Transit key at
// /v1/<slug>/encrypt/<slug>. Optional context provides AAD. Returns
// base64-encoded ciphertext.
func (c *TransitClient) Encrypt(slug string, plaintext []byte, context string) (string, error) {
	data := map[string]interface{}{
		"plaintext": base64.StdEncoding.EncodeToString(plaintext),
	}
	if context != "" {
		data["context"] = base64.StdEncoding.EncodeToString([]byte(context))
	}
	secret, err := c.logical.Write(fmt.Sprintf("%s/encrypt/%s", slug, slug), data)
	if err != nil {
		return "", fmt.Errorf("encrypt: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return "", fmt.Errorf("encrypt: empty response")
	}
	ct, ok := secret.Data["ciphertext"].(string)
	if !ok {
		return "", fmt.Errorf("encrypt: no ciphertext in response")
	}
	return ct, nil
}

// Decrypt decrypts ciphertext with the tenant's Transit key at
// /v1/<slug>/decrypt/<slug>. Optional context must match the AAD used
// during encrypt.
func (c *TransitClient) Decrypt(slug string, ciphertext string, context string) ([]byte, error) {
	data := map[string]interface{}{
		"ciphertext": ciphertext,
	}
	if context != "" {
		data["context"] = base64.StdEncoding.EncodeToString([]byte(context))
	}
	secret, err := c.logical.Write(fmt.Sprintf("%s/decrypt/%s", slug, slug), data)
	if err != nil {
		return nil, fmt.Errorf("decrypt: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return nil, fmt.Errorf("decrypt: empty response")
	}
	pt, ok := secret.Data["plaintext"].(string)
	if !ok {
		return nil, fmt.Errorf("decrypt: no plaintext in response")
	}
	decoded, err := base64.StdEncoding.DecodeString(pt)
	if err != nil {
		return nil, fmt.Errorf("decrypt decode: %w", err)
	}
	return decoded, nil
}

// DecryptWithKey is the mount-and-key-distinct sibling of Decrypt. It
// composes `<mount>/decrypt/<keyName>` — the Transit path shape that
// binds the call to a key that is NOT the mount tail (Decrypt keeps the
// `<slug>/decrypt/<slug>` ergonomic for TRK calls). The market unwrap
// seam rides this: mount is the tenant TRK per-purpose ceiling
// (`<slug>`), and the key is the purpose KEK inside it
// (`<slug>-market`). Context is the AAD, bound byte-exact. Semantics are
// identical to Decrypt; only the key segment is named rather than
// inferred from the mount.
func (c *TransitClient) DecryptWithKey(mount, key, ciphertext string, context string) ([]byte, error) {
	m := strings.TrimSpace(mount)
	k := strings.TrimSpace(key)
	if m == "" || k == "" {
		return nil, fmt.Errorf("decrypt-with-key: mount and key are required")
	}
	data := map[string]interface{}{
		"ciphertext": ciphertext,
	}
	if context != "" {
		data["context"] = base64.StdEncoding.EncodeToString([]byte(context))
	}
	secret, err := c.logical.Write(fmt.Sprintf("%s/decrypt/%s", strings.Trim(m, "/"), strings.Trim(k, "/")), data)
	if err != nil {
		return nil, fmt.Errorf("decrypt: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return nil, fmt.Errorf("decrypt: empty response")
	}
	pt, ok := secret.Data["plaintext"].(string)
	if !ok {
		return nil, fmt.Errorf("decrypt: no plaintext in response")
	}
	decoded, err := base64.StdEncoding.DecodeString(pt)
	if err != nil {
		return nil, fmt.Errorf("decrypt decode: %w", err)
	}
	return decoded, nil
}

// NewDEK generates a fresh 256-bit DEK from crypto/rand. Per ADR-001,
// DEKs are generated outside Transit (app-side) and imported wrapped.
func NewDEK() ([]byte, error) {
	dek := make([]byte, 32)
	if _, err := rand.Read(dek); err != nil {
		return nil, fmt.Errorf("generate DEK: %w", err)
	}
	return dek, nil
}
