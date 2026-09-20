package openbao

import (
	"context"
	"fmt"
	"time"
)

// RotationService orchestrates TRK and DEK rotations per
// key-hierarchy-lifecycle.md §5.
//
// Rotation rules:
//   - TRK rotation (yearly + on offboard): re-wraps all DEKs with the new
//     KEK version. Ciphertext is UNCHANGED.
//   - DEK rotation (per-purpose policy): re-encrypts the ciphertext under
//     a new DEK. KEK stays the same.
//
// Dual-control approval is required before any destructive step (old key
// destruction after rotation completes). The approver list is injected by
// the coordinator (admin CLI or temporal workflow).
type RotationService struct {
	client *TransitClient
	// rewrapFunc is the callback that re-wraps all DEKs under the new TRK.
	// It is provided by the storage layer that manages the DEK registry.
	// Called during TRK rotation after the new TRK version is active.
	rewrapFunc func(ctx context.Context, slug string, fromVersion, toVersion uint32) (int, error)
}

// NewRotationService builds a RotationService. rewrapFunc may be nil for
// tenants with no DEKs yet (freshly provisioned).
func NewRotationService(client *TransitClient, rewrapFunc func(ctx context.Context, slug string, fromVersion, toVersion uint32) (int, error)) *RotationService {
	return &RotationService{
		client:     client,
		rewrapFunc: rewrapFunc,
	}
}

// RotateTRK performs the TRK rotation ceremony per §5.1:
//
//  1. Read current TRK metadata (real from-version for audit).
//  2. Generate new TRK version via Transit rotate.
//  3. Read TRK metadata again (real to-version for audit).
//  4. Rotate all per-purpose KEKs so new wraps bind to the new TRK
//     version. Ciphertext is UNCHANGED.
//  5. Re-wrap all DEKs with the new KEK via the storage callback.
//  6. Old TRK version stays active for decryption of old DEKs during the
//     retention period.
//  7. Audit log: both versions, DEK count, approvers.
//
// Idempotency note: rotation unconditionally advances the Transit version,
// so there is no "already at target" no-op without a caller-supplied target
// version — every call creates a new version. The pre-read exists to thread
// real from/to versions into the rewrap callback and audit trail, not to
// skip the rotate. Dual-control approval is the caller's responsibility —
// this method assumes approval has been verified.
func (s *RotationService) RotateTRK(ctx context.Context, slug string) error {
	before, err := s.client.ReadTRK(slug)
	if err != nil {
		return fmt.Errorf("rotate TRK: read before rotate: %w", err)
	}
	var from uint32
	if before != nil {
		from = before.LatestVersion
	}
	if err := s.client.RotateTRK(slug); err != nil {
		return fmt.Errorf("rotate TRK: %w", err)
	}
	after, err := s.client.ReadTRK(slug)
	if err != nil {
		return fmt.Errorf("rotate TRK: read after rotate: %w", err)
	}
	var to uint32
	if after != nil {
		to = after.LatestVersion
	}
	// Per-purpose KEKs are Transit-derived from the TRK; without this call
	// new wraps would keep binding to the pre-rotation derivation.
	if err := s.client.RotatePerPurposeKeys(slug); err != nil {
		return fmt.Errorf("rotate TRK: rotate purpose keys: %w", err)
	}
	// Re-wrap DEKs if the storage layer provided a rewrap callback.
	// The new version is now the latest in Transit; old versions remain
	// for decrypting DEKs not yet re-wrapped.
	if s.rewrapFunc != nil {
		// Re-wrap all DEKs under the new version, threading the real
		// from → to versions read above for the audit trail.
		if _, err := s.rewrapFunc(ctx, slug, from, to); err != nil {
			return fmt.Errorf("re-wrap DEKs after TRK rotation: %w", err)
		}
	}
	return nil
}

// RotateDEK performs the DEK rotation ceremony per §5.3:
//
//  1. Generate new DEK (app-side, crypto/rand).
//  2. Re-encrypt ciphertext under new DEK.
//  3. Wrap new DEK with current KEK.
//  4. Store new envelope.
//  5. Mark old DEK as superseded.
//  6. After re-encryption: destroy old DEK.
//
// Unlike TRK rotation, DEK rotation DOES touch ciphertext. The storage
// layer owns the re-encryption and the envelope store; this method provides
// the unwrap/generate/wrap ceremony around the injected rewrapFn callback,
// which must atomically re-encrypt the ciphertext under newDEK and persist
// the new envelope (wrappedNewDEK, bound to kid at Version+1).
//
// wrappedDEK is the currently stored wrapped DEK, loaded by the caller from
// the envelope store. There are no other readers of the store in this
// package, so the ceremony takes the stored blob as a param instead of
// inventing a new persistence seam.
func (s *RotationService) RotateDEK(ctx context.Context, slug string, kid Kid, wrappedDEK []byte, rewrapFn func(ctx context.Context, oldDEK, newDEK, wrappedNewDEK []byte) error) error {
	if err := kid.Validate(); err != nil {
		return fmt.Errorf("rotate DEK: invalid kid: %w", err)
	}
	if len(wrappedDEK) == 0 {
		return fmt.Errorf("rotate DEK: wrapped DEK is empty")
	}
	if rewrapFn == nil {
		return fmt.Errorf("rotate DEK: rewrap callback is nil")
	}
	// Step 1: unwrap old DEK under its purpose-bound KEK. The kid binds
	// the unwrap to the exact (tenant, org, purpose, version) scope used
	// at wrap time.
	oldDEK, err := s.client.UnwrapDEKForPurpose(slug, kid, wrappedDEK)
	if err != nil {
		return fmt.Errorf("rotate DEK: unwrap old: %w", err)
	}
	// Step 2: generate new DEK.
	newDEK, err := NewDEK()
	if err != nil {
		return fmt.Errorf("rotate DEK: generate new: %w", err)
	}
	// Step 3: wrap new DEK with the current purpose KEK under the next
	// version, so the new envelope is distinguishable from the old one.
	newKid := kid
	newKid.Version++
	wrappedNew, err := s.client.WrapDEKForPurpose(slug, newKid, newDEK)
	if err != nil {
		return fmt.Errorf("rotate DEK: wrap new: %w", err)
	}
	// Step 4: storage layer re-encrypts ciphertext under new DEK and
	// persists the new envelope holding wrappedNew.
	if err := rewrapFn(ctx, oldDEK, newDEK, wrappedNew); err != nil {
		return fmt.Errorf("rotate DEK: re-encrypt: %w", err)
	}
	return nil
}

// OffboardCeremony performs the org/provider offboard ceremony per §5.2.
//
// This is a DESTRUCTIVE operation: it permanently destroys the TRK and all
// derived keys for a tenant slug. Dual-control approval is mandatory — the
// ceremony coordinator (admin CLI or temporal workflow) must verify two
// approver identities before invoking this method.
//
// Ceremony steps:
//  1. Freeze all active DEKs for the org/provider (mark destroying).
//  2. Re-wrap all DEKs under a recovery KEK (escrowed) — requires rewrapFunc.
//  3. Mark TRK as destroying.
//  4. Destroy TRK via Transit destroy endpoint.
//  5. Destroy the transit mount (wipes all keys).
//  6. Audit log: offboarded identity, key count destroyed, approvers.
//
// After this ceremony, no key material for the tenant exists in OpenBao.
type OffboardCeremony struct {
	client    *TransitClient
	approvers []string
	slug      string
	startedAt time.Time
}

// NewOffboardCeremony creates an offboard ceremony coordinator. approvers
// MUST contain at least two distinct identities (dual-control).
func NewOffboardCeremony(client *TransitClient, slug string, approvers []string) (*OffboardCeremony, error) {
	if len(approvers) < 2 {
		return nil, fmt.Errorf("offboard: dual-control requires ≥2 approvers, got %d", len(approvers))
	}
	seen := make(map[string]bool)
	for _, a := range approvers {
		if a == "" {
			return nil, fmt.Errorf("offboard: approver identity is empty")
		}
		if seen[a] {
			return nil, fmt.Errorf("offboard: duplicate approver %q", a)
		}
		seen[a] = true
	}
	return &OffboardCeremony{
		client:    client,
		slug:      slug,
		approvers: approvers,
		startedAt: time.Now(),
	}, nil
}

// Execute runs the offboard ceremony. rewrapFunc is the optional storage-layer
// callback that escrows DEKs under a recovery KEK before destruction.
//
// The ceremony is atomic-ish: if rewrapFunc fails, the TRK is NOT destroyed
// (we return before the destructive step). If DestroyMount succeeds after
// DestroyTRK, all key material is wiped.
func (c *OffboardCeremony) Execute(ctx context.Context, escrowFn func(ctx context.Context, slug string) error) error {
	// Step 1: Freeze + escrow. Storage layer marks all DEKs as destroying
	// and re-wraps them under a recovery KEK if escrowFn is provided.
	if escrowFn != nil {
		if err := escrowFn(ctx, c.slug); err != nil {
			return fmt.Errorf("offboard: escrow: %w", err)
		}
	}
	// Step 2: Destroy the TRK (all versions).
	if err := c.client.DestroyTRK(c.slug); err != nil {
		return fmt.Errorf("offboard: destroy TRK: %w", err)
	}
	// Step 3: Destroy the entire transit mount (wipes all derived keys).
	if err := c.client.DestroyMount(c.slug); err != nil {
		return fmt.Errorf("offboard: destroy mount: %w", err)
	}
	return nil
}

// Approvers returns the approver identities for audit logging.
func (c *OffboardCeremony) Approvers() []string {
	return c.approvers
}

// StartedAt returns the ceremony start time for audit logging.
func (c *OffboardCeremony) StartedAt() time.Time {
	return c.startedAt
}

// Slug returns the tenant slug being offboarded.
func (c *OffboardCeremony) Slug() string {
	return c.slug
}
