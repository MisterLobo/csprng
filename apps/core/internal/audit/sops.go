// Package audit provides an append-only, signed audit trail for csprng/core
// (TKT-126).
//
// # Responsibilities
//
//   - Seal/unseal Ed25519 private keys using SOPS with age encryption (L3)
//   - Used by operators to seal the audit signing key at platform init
//
// # Deprecation note
//
// The SOPS/age sealing path is the legacy approach. Production audit signing
// now uses OpenBao Transit directly (no key material leaves Transit). These
// helpers remain available for offline tooling and emergency key recovery.
package audit

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// SealConfig holds configuration for SOPS/age sealing.
type SealConfig struct {
	// AgeRecipient is the age public key (e.g. "age1...")
	// used to encrypt the sealed blob.
	AgeRecipient string
	// SOPSPath is the path to the sops binary. Defaults to "sops" if empty.
	SOPSPath string
	// AgeKeysFile is the path to the age keys file (e.g. ~/.config/age/keys.txt).
	// If empty, uses the default age keys location.
	AgeKeysFile string
}

// DefaultSealConfig returns a default SealConfig from environment variables.
func DefaultSealConfig() SealConfig {
	return SealConfig{
		AgeRecipient: os.Getenv("CSPRNG_SOPS_AGE_RECIPIENT"),
		SOPSPath:     os.Getenv("CSPRNG_SOPS_PATH"),
		AgeKeysFile:  os.Getenv("CSPRNG_AGE_KEYS_FILE"),
	}
}

// SealPrivateKey seals the given Ed25519 private key using SOPS with age encryption.
//
// The private key is first written to a YAML structure, then encrypted with SOPS.
// The output is a SOPS-encrypted YAML file that can only be decrypted by the
// configured age recipient.
//
// This implements the L3 sealing requirement from TKT-126:
// - Private key never appears in plaintext in storage
// - SOPS provides envelope encryption with age (L3)
// - Only authorized operators with age private keys can decrypt
func SealPrivateKey(privateKey []byte, cfg SealConfig) ([]byte, error) {
	if cfg.AgeRecipient == "" {
		return nil, fmt.Errorf("audit: SOPS age recipient not configured (set CSPRNG_SOPS_AGE_RECIPIENT)")
	}
	if len(privateKey) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("audit: invalid private key size: %d", len(privateKey))
	}

	sopsPath := cfg.SOPSPath
	if sopsPath == "" {
		sopsPath = "sops"
	}

	// Build the YAML structure for SOPS encryption
	// SOPS expects YAML/JSON input for encryption
	yamlInput := fmt.Sprintf(`audit_signing_key:
  private_key: %s
  algorithm: Ed25519
  created_at: %s
`, base64.StdEncoding.EncodeToString(privateKey), time.Now().UTC().Format(time.RFC3339))

	args := []string{
		"--encrypt",
		"--age", cfg.AgeRecipient,
		"--input-type", "yaml",
		"--output-type", "yaml",
		"-",
	}

	cmd := exec.Command(sopsPath, args...)
	cmd.Stdin = strings.NewReader(yamlInput)
	if cfg.AgeKeysFile != "" {
		cmd.Env = append(os.Environ(), "AGE_KEYS_FILE="+cfg.AgeKeysFile)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("audit: SOPS encrypt failed: %w (stderr: %s)", err, stderr.String())
	}

	return stdout.Bytes(), nil
}

// UnsealPrivateKey decrypts a SOPS/age-sealed private key blob.
//
// This is used at platform init to load the sealed key.
func UnsealPrivateKey(sealedBlob []byte, cfg SealConfig) ([]byte, error) {
	sopsPath := cfg.SOPSPath
	if sopsPath == "" {
		sopsPath = "sops"
	}

	args := []string{
		"--decrypt",
		"--input-type", "yaml",
		"--output-type", "yaml",
		"-",
	}

	cmd := exec.Command(sopsPath, args...)
	cmd.Stdin = bytes.NewReader(sealedBlob)
	if cfg.AgeKeysFile != "" {
		cmd.Env = append(os.Environ(), "AGE_KEYS_FILE="+cfg.AgeKeysFile)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("audit: SOPS decrypt failed: %w (stderr: %s)", err, stderr.String())
	}

	// Parse the YAML output to extract the private_key field
	// Simple parsing for our known structure
	output := stdout.String()
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "private_key:") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				encoded := strings.TrimSpace(parts[1])
				return base64.StdEncoding.DecodeString(encoded)
			}
		}
	}

	return nil, fmt.Errorf("audit: could not extract private_key from SOPS output")
}

// GenerateAgeKeypair generates a new age keypair for SOPS encryption.
// Returns the public key (recipient) and private key.
//
// This is a one-time setup operation. The age public key is stored as
// CSPRNG_SOPS_AGE_RECIPIENT; the private key is distributed to operators.
func GenerateAgeKeypair() (recipient string, privateKey string, err error) {
	// age-keygen writes to stdout in the format:
	// # created: 2024-01-01T00:00:00Z
	// # public key: age1...
	// AGE-SECRET-KEY-1...
	cmd := exec.Command("age-keygen")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", "", fmt.Errorf("audit: age-keygen failed: %w (stderr: %s)", err, stderr.String())
	}

	lines := strings.Split(stdout.String(), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# public key:") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				recipient = strings.TrimSpace(parts[1])
			}
		} else if strings.HasPrefix(line, "AGE-SECRET-KEY-") {
			privateKey = line
		}
	}

	if recipient == "" {
		return "", "", fmt.Errorf("audit: age-keygen did not produce a public key")
	}
	if privateKey == "" {
		return "", "", fmt.Errorf("audit: age-keygen did not produce a private key")
	}

	return recipient, privateKey, nil
}
