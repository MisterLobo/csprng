package provision

import (
	"fmt"
	"strings"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/openbao"
)

// transitClient is the minimal interface needed for TRK provisioning.
// openbao.TransitClient satisfies it; tests use fakes.
type transitClient interface {
	GenerateTRK(slug string) error
	EnsurePerPurposeKeys(slug string) error
	EnsureAuditSigningKey(slug string) error
}

// compile-time assertion: *openbao.TransitClient implements transitClient.
var _ transitClient = (*openbao.TransitClient)(nil)

// provisionOpenBaoTransitWithClient creates the transit mount and TRK for a
// tenant slug using the official OpenBao SDK. It replaces the legacy
// provisionOpenBaoTransit once all consumers can provide a TransitClient.
//
// Steps:
//  1. Mount the per-slug transit engine at /v1/<slug> (idempotent).
//  2. Generate the non-exportable TRK (aes256-gcm96) at
//     /v1/<slug>/keys/<slug> (idempotent).
//  3. Ensure per-purpose KEK keys at /v1/<slug>/keys/<slug>-<purpose>.
//  4. Ensure the Ed25519 audit-signing key at
//     /v1/<slug>/keys/audit-signing (TKT-126, idempotent).
//
// Slug was already validated by the caller; token comes from OPENBAO_TOKEN.
// The ValidateSlug guard below is defense in depth for direct callers
// (RunStep/Provision both validate first): an empty slug must fail before
// any Transit call, never create a key under a malformed name.
func provisionOpenBaoTransitWithClient(client transitClient, addr, slug string) error {
	if client == nil {
		return fmt.Errorf("transit client is nil")
	}
	if err := ValidateSlug(slug); err != nil {
		return fmt.Errorf("invalid slug: %w", err)
	}
	// Step 1: Mount transit engine + generate TRK.
	// GenerateTRK mounts the transit engine if sysMount is non-nil.
	if err := client.GenerateTRK(slug); err != nil {
		return fmt.Errorf("generate TRK: %w", err)
	}

	// Step 2: Ensure per-purpose KEK keys exist for DEK wrap/unwrap.
	if err := client.EnsurePerPurposeKeys(slug); err != nil {
		return fmt.Errorf("ensure purpose keys: %w", err)
	}

	// Step 3 (TKT-126): Ensure the tenant-scoped Ed25519 audit-signing key
	// exists for the audit trail. Idempotent — key already exists is success.
	if err := client.EnsureAuditSigningKey(slug); err != nil {
		return fmt.Errorf("ensure audit signing key: %w", err)
	}

	return nil
}

// NewOpenBaoTransitClient builds a TransitClient from config and environment.
// Uses OPENBAO_TOKEN for auth and the configured timeout. CACertPath comes
// from OPENBAO_CACERT if set (fail-closed on missing/invalid PEM).
func NewOpenBaoTransitClient(addr string, timeout time.Duration) (*openbao.TransitClient, error) {
	caPath := strings.TrimSpace(config.GetEnv("OPENBAO_CACERT", ""))
	return openbao.NewTransitClient(openbao.TransitClientConfig{
		Addr:       addr,
		Token:      config.GetEnv("OPENBAO_TOKEN", ""),
		CACertPath: caPath,
		Timeout:    timeout,
	})
}

// ProvisionOpenBaoResult describes what provisionOpenBaoTransitWithClient ensured.
type ProvisionOpenBaoResult struct {
	Mounted       bool
	TRKCreated    bool
	PurposeKeysOK bool
}

// TRKExists reports whether a TRK already exists for the given slug. Useful
// for idempotency checks and "is provisioned?" probes. Nil clients and
// invalid (including empty) slugs report false without touching the network —
// an empty slug must never reach Transit.
func TRKExists(client *openbao.TransitClient, slug string) bool {
	if client == nil {
		return false
	}
	if err := ValidateSlug(slug); err != nil {
		return false
	}
	info, err := client.ReadTRK(slug)
	return err == nil && info != nil
}
