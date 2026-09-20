package openbao

import (
	"encoding/base64"
	"fmt"
	"strings"

	openbaoapi "github.com/openbao/openbao/api/v2"
)



const (
	emailEncryptMount   = "pii"
	emailEncryptKeyName = "pii-email"
	emailEncryptKeyType = "aes256-gcm96"
)

// EmailEncryptKeyPath returns the Transit key path for the email
// encryption key, separate from the HMAC blind-index key.
func EmailEncryptKeyPath() string {
	return fmt.Sprintf("%s/keys/%s", emailEncryptMount, emailEncryptKeyName)
}

// EnsureEmailEncryptKey creates (or verifies) the separate AES-GCM key
// `pii-email` under the `pii` mount. It pins the type to `aes256-gcm96`
// and fails closed on any drift. Never touches `pii-blind-index`.
func (c *TransitClient) EnsureEmailEncryptKey() error {
	if c.sysMount != nil {
		if err := c.sysMount(emailEncryptMount, &openbaoapi.MountInput{Type: "transit"}); err != nil &&
			!strings.Contains(err.Error(), "path is already in use") {
			return fmt.Errorf("openbao: enable %s transit mount: %w", emailEncryptMount, err)
		}
	}
	path := EmailEncryptKeyPath()
	_, err := c.logical.Write(path, map[string]interface{}{
		"type": emailEncryptKeyType,
	})
	if err != nil && !strings.Contains(err.Error(), "key already exists") {
		return fmt.Errorf("openbao: create %s key: %w", emailEncryptKeyName, err)
	}
	// Verify pinned type by reading key metadata.
	secret, readErr := c.logical.Read(path)
	if readErr != nil {
		return fmt.Errorf("openbao: verify %s key type: read failed: %w", emailEncryptKeyName, readErr)
	}
	if secret == nil || secret.Data == nil {
		return fmt.Errorf("openbao: verify %s key: empty metadata", emailEncryptKeyName)
	}
	keyType, ok := secret.Data["type"].(string)
	if !ok || keyType != emailEncryptKeyType {
		return fmt.Errorf("openbao: %s key type drift: expected %s got %v", emailEncryptKeyName, emailEncryptKeyType, secret.Data["type"])
	}
	return nil
}

// EncryptEmail encrypts plaintext email via the separate `pii-email`
// AES-GCM key. Returns ciphertext verbatim (`vault:vN:...`).
func (c *TransitClient) EncryptEmail(plaintext []byte) (string, error) {
	data := map[string]interface{}{
		"plaintext": base64.StdEncoding.EncodeToString(plaintext),
	}
	secret, err := c.logical.Write(fmt.Sprintf("%s/encrypt/%s", emailEncryptMount, emailEncryptKeyName), data)
	if err != nil {
		return "", fmt.Errorf("encrypt email: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return "", fmt.Errorf("encrypt email: empty response")
	}
	ct, ok := secret.Data["ciphertext"].(string)
	if !ok {
		return "", fmt.Errorf("encrypt email: no ciphertext in response")
	}
	return ct, nil
}

func (c *TransitClient) DecryptEmail(ciphertext string) ([]byte, error) {
	data := map[string]interface{}{
		"ciphertext": ciphertext,
	}
	secret, err := c.logical.Write(fmt.Sprintf("%s/decrypt/%s", emailEncryptMount, emailEncryptKeyName), data)
	if err != nil {
		return nil, fmt.Errorf("decrypt email: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return nil, fmt.Errorf("decrypt email: empty response")
	}
	pt, ok := secret.Data["plaintext"].(string)
	if !ok {
		return nil, fmt.Errorf("decrypt email: no plaintext in response")
	}
	decoded, err := base64.StdEncoding.DecodeString(pt)
	if err != nil {
		return nil, fmt.Errorf("decrypt email decode: %w", err)
	}
	return decoded, nil
}
