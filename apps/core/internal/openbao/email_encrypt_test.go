package openbao

import (
	"testing"
)

func TestEmailEncryptConstants(t *testing.T) {
	if emailEncryptMount != "pii" {
		t.Errorf("mount = %q, want pii", emailEncryptMount)
	}
	if emailEncryptKeyName != "pii-email" {
		t.Errorf("key = %q, want pii-email", emailEncryptKeyName)
	}
	if emailEncryptKeyType != "aes256-gcm96" {
		t.Errorf("type = %q, want aes256-gcm96", emailEncryptKeyType)
	}
}

func TestEmailEncryptKeyPath(t *testing.T) {
	path := EmailEncryptKeyPath()
	if path != "pii/keys/pii-email" {
		t.Errorf("path = %q", path)
	}
}
