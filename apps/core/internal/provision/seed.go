// Seed completion rule (TKT-049 slice B, TKT-080 contract).
//
// The founder path ends here: after the workflow's infra activities
// succeed, the tenant creator's Org-Admin grant must land and — ONLY
// then — the creator's bootstrap registration-session credential must be
// revoked (NotifyOrgAdminSeeded), ending the bootstrap window at
// provisioning completion. The invited-user path never flows through
// this file; invite accept stays TKT-050's scope.
//
// Ordering is a security invariant, not a preference: revoking BEFORE
// the grant lands strands the creator with no credential at all (no
// membership to derive tenancy from, no bootstrap window left).
// CompleteSeed centralises the rule so every caller (workflow seed
// activity today, future grant implementations) inherits it.
package provision

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// SeedDeferredError marks a seed skip that must NOT fail provisioning.
// The grant is currently deferred (DefaultProvisioner.SeedOrgAdmin
// returns ErrSeedDeferred pending the TKT-048 tenants-identity
// reconciliation follow-through), or the request is unaddressable (no
// creator to grant to). Callers treat this as a recorded skip —
// provisioning still completes to active — never as an activity failure.
// Use errors.As to detect it; the Reason carries the underlying cause.
type SeedDeferredError struct {
	// Reason is the underlying cause (e.g. ErrSeedDeferred text, or a
	// validation failure). It is safe for structured logs; it carries
	// no credential material.
	Reason string
}

// Error implements error.
func (e *SeedDeferredError) Error() string {
	return "provision: org-admin seed deferred: " + e.Reason
}

// Seeder is the completion-time grant port. *DefaultProvisioner
// satisfies it (SeedOrgAdmin is currently the deferred stub;
// NotifyOrgAdminSeeded is the live TKT-080 revocation hook).
type Seeder interface {
	// SeedOrgAdmin grants the tenant creator Org-Admin on the new tenant.
	SeedOrgAdmin(ctx context.Context, req SeedRequest) error
	// NotifyOrgAdminSeeded revokes the creator's bootstrap window after
	// the grant lands. Must be called only after a successful grant.
	NotifyOrgAdminSeeded(ctx context.Context, req SeedRequest)
}

// ValidateSeedRequest checks that req is addressable without touching
// I/O: TenantID must be the canonical public.tenants.id UUID (never a
// subdomain — per the TKT-049 freeze, grants keyed by slug could attach
// to the wrong row), and UserID must be non-empty (there must be a
// creator to grant to).
func ValidateSeedRequest(req SeedRequest) error {
	if _, err := uuid.Parse(req.TenantID); err != nil {
		return fmt.Errorf("invalid tenant id: %w", err)
	}
	if strings.TrimSpace(req.UserID) == "" {
		return fmt.Errorf("user id cannot be empty")
	}
	return nil
}

// CompleteSeed performs the grant-then-revoke sequence for req:
//
//  1. Validate addressability (no I/O). Unaddressable requests become
//     *SeedDeferredError — failing infra provisioning because the
//     creator is unknown would orphan working infrastructure; the skip
//     is recorded on the workflow step for follow-up instead.
//  2. SeedOrgAdmin grant. A deferred grant (ErrSeedDeferred) becomes
//     *SeedDeferredError for the same reason; any other grant error is
//     returned unwrapped-adjacent (wrapped with the step prefix) so the
//     activity retry policy applies.
//  3. ONLY after a successful grant, NotifyOrgAdminSeeded ends the
//     creator's bootstrap window (TKT-080).
//
// Revocation never fires on the deferred or error paths.
func CompleteSeed(ctx context.Context, s Seeder, req SeedRequest) error {
	if err := ValidateSeedRequest(req); err != nil {
		return &SeedDeferredError{Reason: err.Error()}
	}
	if err := s.SeedOrgAdmin(ctx, req); err != nil {
		if errors.Is(err, ErrSeedDeferred) {
			return &SeedDeferredError{Reason: err.Error()}
		}
		return fmt.Errorf("seed org admin: %w", err)
	}
	s.NotifyOrgAdminSeeded(ctx, req)
	return nil
}
