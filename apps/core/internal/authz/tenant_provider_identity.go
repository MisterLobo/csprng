package authz

// Live re-diagnosis follow-up to TKT-335 (2026-11-09): the wizard's
// provider grant does NOT live in the deterministic `ind_` scope — it
// lives in the derived default-slug tenant's OWN schema, under a
// SECOND tenant-local user id derived from (tenant, email_lookup) by
// the ADR-040 auto-release (providerjourney delegates its exported
// derivation to DeriveAutoReleaseUserID below). Live evidence:
// tenant_ggwp.memberships holds c.independent for the auto-release user id and c.consumer
// for the anchor-derived user id (DeriveTenantUserID), the login JWT
// minted roles [c.consumer], and GetProviderProfile denied 403 —
// because the mint leg resolved only the anchor derivation and, the
// mint having SUCCEEDED, TKT-335's ErrNoTenancy-gated ind_ retry
// never fired. This file is the narrow mint-hop companion: same
// channel, same email, second deterministic derivation, memberships
// read only.

import (
	"context"
	"crypto/sha256"

	"github.com/google/uuid"
)

// DeriveAutoReleaseUserID derives the tenant-local user id for an
// auto-released submission from (tenant, email_lookup). The tag is
// the server-side HMAC of the applicant's email (sealed at
// intake): deriving from it — never from plaintext — keeps one
// provider per (tenant, email) across duplicate submissions, which
// is what makes duplicate-key behavior idempotent with no double
// membership. The derivation is a convergence key only; the
// anchor ceremony at link click (ADR-040 D7 Step 3) remains the
// identity event.
//
// Single-sourced here so the login mint can reproduce the SAME
// derivation the release wrote (see
// TenantProviderIdentityForEmailInChannel); the providerjourney
// package keeps its exported name as a delegating wrapper.
func DeriveAutoReleaseUserID(tenantID, emailLookup string) uuid.UUID {
	sum := sha256.Sum256([]byte(tenantID + "\x00" + emailLookup))
	id, _ := uuid.FromBytes(sum[:16])
	return id
}

// TenantRolesByUserIDStore is the OPTIONAL memberships-only read the
// provider-identity fallback needs: ACTIVE roles for one tenant-local
// user id inside one channel, with NO ident-row requirement. The
// auto-released provider grant has no ident row (the release writes
// tenant users/memberships/providers only), so the ident-keyed reads
// (LookupIdentityByUserID) cannot see it — the grant is visible only
// through memberships. Same narrow-capability discipline as
// BlindIndexProvider: a repository without this capability makes the
// fallback report ok=false (today's behaviour), never a failure.
type TenantRolesByUserIDStore interface {
	TenantRolesByUserID(ctx context.Context, ch TenantChannel, userID uuid.UUID) ([]Role, error)
}

// TenantProviderIdentityForEmailInChannel resolves an email to the
// provider-side identity the ADR-040 auto-release wrote inside ONE
// channel (the live wizard population: tenant_ggwp.memberships holds
// c.independent under the (tenant, email_lookup)-derived user id,
// beside the ceremony's anchor-derived c.consumer identity). It
// returns ok=false — today's behaviour preserved — when:
//
//   - the sub is not email-shaped, or has no blind-index capability
//     (the email cannot become a tag);
//   - the repository lacks the TenantRolesByUserIDStore capability
//     (fail-closed skip, same discipline as BlindIndexProvider);
//   - the tag or anchor resolution fails (unknown email);
//   - the derived user id holds NO provider-side role (IsProviderSide)
//     in this channel — a consumer-only release must not change the
//     mint.
//
// The derivation inputs are server-side only: the blind tag comes
// from the email the assertion already authenticated, the channel
// from the server-derived context. A presented channel never reaches
// this helper (its only caller is the derived-channel mint hop).
func TenantProviderIdentityForEmailInChannel(ctx context.Context, ch TenantChannel, email string, indexer BlindIndexer, repo MembershipRepository) (TenantIdentity, bool) {
	if ch.IsZero() || repo == nil || indexer == nil || !EmailShapedSub(email) {
		return TenantIdentity{}, false
	}
	rolesStore, ok := repo.(TenantRolesByUserIDStore)
	if !ok || rolesStore == nil {
		return TenantIdentity{}, false
	}
	tag, err := indexer.BlindIndexEmailLookup(ctx, NormalizeEmail(email))
	if err != nil || tag == "" {
		return TenantIdentity{}, false
	}
	userID := DeriveAutoReleaseUserID(ch.TenantID.String(), tag)
	roles, err := rolesStore.TenantRolesByUserID(ctx, ch, userID)
	if err != nil || len(roles) == 0 {
		return TenantIdentity{}, false
	}
	providerSide := false
	for _, r := range roles {
		if r.IsProviderSide() {
			providerSide = true
			break
		}
	}
	if !providerSide {
		return TenantIdentity{}, false
	}
	return TenantIdentity{UserID: userID, TenantID: ch.TenantID, Roles: roles}, true
}
