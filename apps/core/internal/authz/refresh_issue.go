package authz

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// TKT-416f: the missing refresh-credential establishment leg of the
// remembered-session family (ADR-017b D1). This file adds a DISTINCT
// refresh credential issued through the one existing mint contract —
// no new RPC, no new wire message and no second mint entry point.
// Single-use `jti` enforcement and reuse-family
// revocation remain owned by TKT-416a (refresh_exchange.go); this file
// never consults or mutates the denylist, seen-jti tracker or family
// store.

// RefreshTokenAudience is the named purpose marker for a refresh
// credential. It carries NO lifetime: the Core access JWT keeps
// DefaultCoreAudience, so an access token presented at the refresh
// seam fails closed under a validator that pins this audience.
const RefreshTokenAudience = "csprng-refresh"

// ErrRefreshIssueConfig is the single generic denial for a refresh
// issuance config that cannot carry a lawful credential. It never
// names which field failed and never attaches a token or account value.
var ErrRefreshIssueConfig = errors.New("authz: refresh issue config denied")

// RefreshIssueConfig is the config seam for the refresh leg. It
// carries the ValidateConfig used by RefreshExchangeConfig.Validate
// (pinned to RefreshTokenAudience) and the refresh credential's own
// lifetime. RefreshTokenTTL is wired from config.Config.RefreshTokenTTL
// by the composition root: this package imports no config (config
// already imports authz) and writes no duration literal.
type RefreshIssueConfig struct {
	// Validate verifies a presented refresh credential at the exchange.
	// Its ExpectedAudience must be RefreshTokenAudience — see
	// RefreshExchangeValidate.
	Validate ValidateConfig

	// RefreshTokenTTL is the refresh credential's own expiry. A
	// non-positive value denies; it never falls back to an access
	// lifetime or to an inline literal (ADR-017c D4/D6).
	RefreshTokenTTL time.Duration
}

// RefreshExchangeValidate pins the refresh purpose onto the base
// validator settings (key material, issuer, clock). The base is copied,
// never mutated, so a caller's access validator stays valid for access
// checks. An access JWT presented under the returned config fails
// closed as an audience mismatch.
func RefreshExchangeValidate(base ValidateConfig) ValidateConfig {
	base.ExpectedAudience = RefreshTokenAudience
	return base
}

// refreshMintFor derives the one MintConfig the refresh leg uses from
// the caller's mint settings and the config seam. This is the single
// point where the refresh lifetime and purpose are consumed: no call
// site supplies a numeric lifetime and no client-supplied field is
// read. All other mint settings (issuer, kid, signing key, clock,
// rotation key) are inherited unchanged from the access mint.
func refreshMintFor(mint MintConfig, cfg RefreshIssueConfig, sid, jti, family string) MintConfig {
	return MintConfig{
		Issuer:              mint.Issuer,
		Audience:            RefreshTokenAudience,
		Kid:                 mint.Kid,
		Secret:              mint.Secret,
		Keys:                mint.Keys,
		TTL:                 cfg.RefreshTokenTTL,
		Now:                 mint.Now,
		Transit:             mint.Transit,
		SID:                 sid,
		JTI:                 jti,
		RefreshFamilyID:     family,
		VerificationKeyFunc: mint.VerificationKeyFunc,
	}
}

// IssueRefreshCredential mints a refresh credential distinct from the
// access JWT: same validated session id, a fresh opaque single-use
// `jti`, a rotation family seeded from that sid, and the pinned
// RefreshTokenAudience. It runs entirely through MintForAssertion —
// the one server-side mint contract — and never reads a `remember`
// flag or a client lifetime.
//
// When mint.SID is absent (establishment) the access leg is minted
// once through MintForAssertion to obtain the server-generated,
// validated sid; rotation callers pass the sid already validated by
// 416a and the family they intend to preserve. A supplied non-empty
// family is kept verbatim for rotation continuity; otherwise a family
// is derived from the sid. The minted credential is re-validated
// through cfg.Validate so a mispinned audience fails here rather than
// at refresh time.
func IssueRefreshCredential(ctx context.Context, assertion *Assertion, mint MintConfig, cfg RefreshIssueConfig, repo MembershipRepository) (string, error) {
	if assertion == nil || assertion.Subject == "" {
		return "", ErrRefreshIssueConfig
	}
	if cfg.Validate.ExpectedAudience != RefreshTokenAudience || cfg.RefreshTokenTTL <= 0 {
		return "", ErrRefreshIssueConfig
	}

	sid := mint.SID
	if !validSessionSID(sid) {
		// Establishment: the access leg is the sid authority. Minting it
		// here keeps the sid server-derived and validated — never copied
		// from the request or invented by the caller.
		_, accessClaims, err := MintForAssertion(ctx, assertion, mint, repo)
		if err != nil || accessClaims == nil || !validSessionSID(accessClaims.SessionID) {
			return "", ErrRefreshIssueConfig
		}
		sid = accessClaims.SessionID
	}

	family := mint.RefreshFamilyID
	if family == "" {
		family = TokenFingerprint(sid)
	}
	refreshMint := refreshMintFor(mint, cfg, sid, uuid.NewString(), family)
	raw, claims, err := MintForAssertion(ctx, assertion, refreshMint, repo)
	if err != nil || claims == nil {
		return "", ErrRefreshIssueConfig
	}
	if _, err := ValidateClaims(raw, cfg.Validate); err != nil {
		return "", ErrRefreshIssueConfig
	}
	return raw, nil
}
