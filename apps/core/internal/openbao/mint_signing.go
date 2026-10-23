package openbao

import (
	"fmt"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------------------
// TKT-289a: platform-level Core JWT mint signing keys
// (transit/keys/core-jwt, transit/keys/core-jwt-bootstrap)
// ---------------------------------------------------------------------------
//
// Core mints its own JWT profile v1 (the Core credential and the bootstrap
// registration-session credential) with an ASYMMETRIC non-exportable key on
// the platform Transit mount (ADR-037), replacing the HS256 symmetric secret
// whose holders could mint arbitrary Core assertions.
//
//   - Mount: transit/ (already exists — sidecar enables it; no new mount).
//   - Key: core-jwt, type rsa-2048 (RS256), non-exportable.
//   - Key: core-jwt-bootstrap, type rsa-2048 (RS256), non-exportable.
//
// TWO KEYS, ONE PER CREDENTIAL CLASS — ADR-037's own decision: "Each
// credential type gets its own asymmetric keypair (distinct kid per type).
// Blast-radius isolation: a compromised bootstrap key does not compromise
// Core credential signing and vice versa." The Core credential
// (kid phase1-hs256) signs with core-jwt; the bootstrap credential
// (kid bootstrap-phase1-hs256) signs with core-jwt-bootstrap. The kid → key
// mapping itself lives with the mint path (authz.mintTransitKeyForKid) —
// this file owns the key NAME and its lifecycle, never the kid grammar.
//
// ALGORITHM (rsa-2048 / RS256): ADR-037 left {keytype} as candidates
// (ed25519 recommended, ecdsa-p256, rsa-2048, rsa-4096) pending a pin by the
// user. This build pins rsa-2048, the ADR's "maximum JWT library
// compatibility (RS256)" candidate, because the landed validators accept
// exactly {HS256, RS256} (authz.ValidateClaims' jwt.WithValidMethods,
// claims.go) and signal's verifier accepts RS256 — an ed25519 key would
// produce EdDSA tokens neither validator accepts. The pin is recorded in the
// ticket's decision log; the {service} half is the existing platform mount
// (SignalAssertionMount), ADR-037's recommended value.
//
// The private key never leaves OpenBao. The public key is read back at boot
// and cached in Valkey for verifier provisioning (no HTTP route).
//
// Key creation is key-create-only (the transit mount already exists), and
// idempotent: an "already exists" error is success (same create-if-missing
// contract as EnsureSignalAssertionKey).

const (
	// MintSigningKeyName is the Transit key name for the Core credential
	// (Core JWT profile v1) mint key.
	MintSigningKeyName = "core-jwt"
	// MintBootstrapSigningKeyName is the Transit key name for the
	// bootstrap registration-session credential mint key. Distinct key
	// material from MintSigningKeyName, per ADR-037's per-credential-type
	// keypair decision (blast-radius isolation).
	MintBootstrapSigningKeyName = "core-jwt-bootstrap"
)

// MintSigningKeyNames lists every platform mint key Core must have
// provisioned at boot (ensure + latest-version public-key read). Ordered
// Core credential first, then bootstrap; the boot wiring pairs each with its
// verifier-visible Valkey cache key.
var MintSigningKeyNames = []string{MintSigningKeyName, MintBootstrapSigningKeyName}

// mintSigningKeyPath returns the logical key path for keyName:
// transit/keys/<keyName>.
func mintSigningKeyPath(keyName string) string {
	return SignalAssertionMount + "/keys/" + keyName
}

// EnsureMintSigningKey creates the RSA-2048 (RS256) mint key keyName at
// transit/keys/<keyName> if missing. It is a non-exportable asymmetric key:
// signing happens inside Transit; the private half never leaves OpenBao.
//
// Key-create-only: the transit mount already exists (sidecar), so no sys
// mount call happens here. Idempotent: a "key already exists" error is
// treated as success (same create-if-missing contract as
// EnsureSignalAssertionKey). An empty key name is refused before the wire —
// a write to "transit/keys/" would create nothing and read back as a
// confusing miss.
func (c *TransitClient) EnsureMintSigningKey(keyName string) error {
	if strings.TrimSpace(keyName) == "" {
		return fmt.Errorf("ensure mint signing key: empty key name")
	}
	_, err := c.logical.Write(mintSigningKeyPath(keyName), map[string]interface{}{
		"type": "rsa-2048",
	})
	if err != nil && !signalKeyExistsError(err) {
		return fmt.Errorf("ensure mint signing key %s: %w", keyName, err)
	}
	return nil
}

// ReadMintPublicKey reads the Transit key metadata at
// transit/keys/<keyName> and returns the LATEST version's public key.
//
// The returned bytes are the SPKI PEM OpenBao marshals asymmetric keys
// to (x509.MarshalPKIXPublicKey, PEM type "PUBLIC KEY"), stored VERBATIM —
// no re-serialization — so every verifier parses the exact string Core
// cached at boot.
//
// Fail-closed: an empty response, a missing/non-map "keys" payload, a
// non-map version entry, a missing/empty public_key field, or no
// parseable version are all errors — the caller must never fall back
// to a stale or absent key, and must never degrade to another key.
func (c *TransitClient) ReadMintPublicKey(keyName string) ([]byte, error) {
	if strings.TrimSpace(keyName) == "" {
		return nil, fmt.Errorf("transit read key: empty key name")
	}
	keyPath := mintSigningKeyPath(keyName)
	resp, err := c.logical.Read(keyPath)
	if err != nil {
		return nil, fmt.Errorf("transit read key %s: %w", keyPath, err)
	}
	if resp == nil || resp.Data == nil {
		return nil, fmt.Errorf("transit read key %s: empty response", keyPath)
	}
	raw, ok := resp.Data["keys"]
	if !ok {
		return nil, fmt.Errorf("transit read key %s: no keys in response", keyPath)
	}
	versions, ok := raw.(map[string]interface{})
	if !ok || len(versions) == 0 {
		return nil, fmt.Errorf("transit read key %s: keys has unexpected shape %T", keyPath, raw)
	}
	// Pick the highest NUMERIC version (the string pick would order
	// "10" before "2" once double-digit versions exist).
	var (
		latest       int64 = -1
		latestPubKey string
	)
	for name, val := range versions {
		n, perr := strconv.ParseInt(strings.TrimSpace(name), 10, 64)
		if perr != nil {
			continue
		}
		entry, ok := val.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("transit read key %s: version %q has unexpected shape %T", keyPath, name, val)
		}
		pubKey, ok := entry["public_key"].(string)
		if !ok || strings.TrimSpace(pubKey) == "" {
			return nil, fmt.Errorf("transit read key %s: version %q has no public_key field", keyPath, name)
		}
		if n > latest {
			latest = n
			latestPubKey = pubKey
		}
	}
	if latest < 0 {
		return nil, fmt.Errorf("transit read key %s: no key versions in response", keyPath)
	}
	return []byte(latestPubKey), nil
}

// EnsureAndReadMintPublicKey is the boot-path single call for one mint key:
// ensure the key exists (create if missing), then read the latest version's
// SPKI public key back. Any error fails closed — the boot caller must
// refuse to sign with a key it could not confirm, never silently mint.
func (c *TransitClient) EnsureAndReadMintPublicKey(keyName string) ([]byte, error) {
	if err := c.EnsureMintSigningKey(keyName); err != nil {
		return nil, err
	}
	return c.ReadMintPublicKey(keyName)
}
