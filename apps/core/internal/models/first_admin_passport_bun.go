package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// FirstAdminPassport is tenant.first_admin_passports — the durable,
// tenant-scoped, walk-bound first-admin passport record minted at the
// first-admin accept ceremony (TKT-316o; ADR-004b's 2026-11-16
// amendments, binding).
//
// WHY (migration-policy §1): production needs a durable record of the
// ephemeral first-admin session so the walk survives restarts, resumes
// from the furthest saved step while validity holds, and dies at
// `/complete` — none of which is expressible with the in-memory
// 30-minute `AdminSessionStore` record (it dies to any restart and to
// the walk's multi-day horizon). The record is minted once per
// (tenant, invitee) — never beyond the first-admin accept — and is
// INCONSISTENT-BY-DESIGN with the 30-minute session record: the
// session is volatile, the passport is durable; the passport is the
// carrier of walk validity, the session is the carrier of the HTTP
// credential.
//
// Invariants (ADR-004b 2026-11-16 amendments; fail-closed everywhere):
//   - Tenant-schema tenancy: no tenant_id column (models_test.go:72);
//     the schema is the boundary (architecture.md:93; ADR-004:26). No
//     SQL FKs; every relation is logical (house pattern).
//   - No plaintext invite token ever rides this table. invite_token_hash
//     is the base64url-no-pad SHA-256 of the presented token — the same
//     hash shape the edge keys its invite store on (AdminAcceptDenial
//     .HashToken); the token itself is never stored, logged, or keyed.
//   - invitee_email is the invite's bound, normalized email (trimmed,
//     lowercased at accept) — tenant business data, never logged, never
//     rendered.
//   - expiry is authoritative AT READ: every consumer computes liveness
//     as (invalidated_at IS NULL AND expires_at > now()) at the moment
//     of the read; no cached validity is ever trusted.
//   - invalidated_at / invalidated_reason are set only by the D3
//     invalidation seam at `/complete` (reason 'completed') or by an
//     operator revocation (reason 'revoked'); expiry itself is never
//     materialized as a tombstone row.
//   - dedup (AC1c / succession AC5a-c): at most one LIVE passport per
//     (tenant schema, invitee_email) exists; guarantee at the seam via
//     a transaction advisory lock on (schema, email) — see the 000057
//     migration header for why a partial UNIQUE index was rejected.
//   - created_via is the closed set {'first_admin_accept'} (seams
//     enforce; no DDL CHECK — the 000050 posture).
//   - lifetime_seconds snapshots the mint-time TTL (the invite's own
//     expires_at − created_at span) so the sliding refresh can extend
//     expires_at by the SAME lifetime on every authentic render
//     (M-Refresh-Binding ruling 2026-11-18: EVERY authentic wizard
//     render refreshes the passport TTL; landing-only is not acceptable).
type FirstAdminPassport struct {
	bun.BaseModel `bun:"table:first_admin_passports"`

	ID        uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	// invite_token_hash is the minting invite's hash binding ("bound
	// invite id" of the ticket, in hash form — never the raw token).
	// UNIQUE: one bound minting invite per passport, ever.
	InviteTokenHash string     `bun:"invite_token_hash,notnull,unique,type:text"`
	InviteeEmail    string     `bun:"invitee_email,notnull,type:text"`
	Role            string     `bun:"role,notnull,type:text"`
	// tenant_slug names the owning tenant (and its tenant_{slug}
	// schema); logical, never a schema-derivation input that trusts
	// anything but the seam's validated slug shape.
	TenantSlug        string    `bun:"tenant_slug,notnull,type:text"`
	CreatedVia        string    `bun:"created_via,notnull,type:text"`
	LifetimeSeconds   int32     `bun:"lifetime_seconds,notnull,type:integer"`
	ExpiresAt         time.Time `bun:"expires_at,notnull"`
	RefreshedAt       time.Time `bun:"refreshed_at,notnull,default:now()"`
	LastAccessedAt    time.Time `bun:"last_accessed_at,notnull,default:now()"`
	InvalidatedAt     *time.Time `bun:"invalidated_at,nullzero"`
	InvalidatedReason *string   `bun:"invalidated_reason,nullzero,type:text"`
	CreatedAt         time.Time `bun:"created_at,notnull,default:now()"`
}

// FirstAdminPassportInvite is tenant.first_admin_passport_invites — the
// successor-invite binding for a live first-admin passport (ADR-004b
// resume-semantics amendment 2026-11-16; TKT-316o AC5a).
//
// One row per bound invite token hash: the minting invite's hash (bound
// at mint, mirrored from first_admin_passports.invite_token_hash) plus
// every successor invite hash bound at a dedup join (a successor accept
// for the same invitee joins the same passport — never a parallel
// session, never a position reset). A bound hash can never resolve to
// two passports: the hash is the lookup key the resume seam uses to
// answer "session in progress — resume" for an already-consumed invite.
//
// No plaintext token ever rides this table — hashes only. Rows are
// deleted with the passport at /complete (the D3 invalidation seam) and
// never outlive it.
type FirstAdminPassportInvite struct {
	bun.BaseModel `bun:"table:first_admin_passport_invites"`

	PassportID      uuid.UUID `bun:"passport_id,pk,notnull,type:uuid"`
	InviteTokenHash string    `bun:"invite_token_hash,pk,notnull,type:text"`
	CreatedAt       time.Time `bun:"created_at,notnull,default:now()"`
}

// WalkPosition is tenant.walk_positions — the per-passport furthest-step
// carrier (M-Walk-Position ruling 2026-11-18: a tenant-schema row
// carrying the walk position; the furthest-step clause of the resumed
// welcome is unblocked by that ruling).
//
// One row per passport (composite surrogate: passport_id IS the primary
// key — a passport has exactly one walk position). Written ONLY by the
// wizard-render refresh seam (the same write transaction that refreshes
// the passport TTL), and only ever FORWARD: furthest_step_index is a
// monotone max — an authentic render at an earlier step never regresses
// the marker. Read by the resume seam to route to the furthest saved
// step; destroyed with the passport at /complete.
//
// Closed marker shape (TKT-371's pinned walk order, user ruling
// 2026-11-16): step is one of the eighteen walk tokens below, in walk
// order welcome(1)…settings(16)…complete(17); the nineteenth walk entry
// (dashboard) is outside the onboarding family and is never a passport
// position. The DDL carries a CHECK for the closed set and for
// furthest_step_index >= 0 (the market_template CHECK posture; the seam
// enforces the same closed set — never DDL-only). DDL CHECKs are not
// mirrored into per-tenant runtime copies by EnsureTenantSchema (the
// 000149-mechanism CHECKs ride the migration only, exactly as the
// price_changes REVOKE is migration-only); the seam is the enforcing
// authority.
type WalkPosition struct {
	bun.BaseModel `bun:"table:walk_positions"`

	PassportID        uuid.UUID `bun:"passport_id,pk,notnull,type:uuid"`
	FurthestStepIndex int32     `bun:"furthest_step_index,notnull,type:integer"`
	Step              string    `bun:"step,notnull,type:text"`
	UpdatedAt         time.Time `bun:"updated_at,notnull,default:now()"`
}

// FirstAdminPassportWalkSteps is the closed walk-position vocabulary, in
// walk order (TKT-371 order ruling 2026-11-16; welcome before payment
// per the user's entry ruling). Index 1..17; index 0 is invalid. The
// resume seam maps a step token back to its /tenant-onboard/<step>
// route; the refresh seam rejects any step outside this set.
var FirstAdminPassportWalkSteps = []string{
	"welcome",         // 1
	"payment",         // 2
	"organization",    // 3
	"team",            // 4
	"billing",         // 5
	"fees",            // 6
	"market-catalog",  // 7
	"add-ons",         // 8
	"cart-preview",    // 9
	"identity",        // 10
	"branding",        // 11
	"certifications",  // 12
	"public-directory", // 13
	"integrations",    // 14
	"consent",         // 15
	"settings",        // 16
	"complete",        // 17
}

// FirstAdminPassportWalkStepIndex returns the 1-based walk index of a
// closed-set step token, or 0 when the token is outside the set (0 is
// never a valid furthest_step_index).
func FirstAdminPassportWalkStepIndex(step string) int32 {
	for i, s := range FirstAdminPassportWalkSteps {
		if s == step {
			return int32(i + 1)
		}
	}
	return 0
}
