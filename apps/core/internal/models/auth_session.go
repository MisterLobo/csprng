package models

import (
	"time"

	"github.com/uptrace/bun"
)

// AuthSession is tenant_template.auth_sessions — the durable, replicated
// revocation and refresh-family home for ADR-017b D4 (TKT-416b R1).
//
// One row per (sub, session_id): `sub` is tenant-local only, never a global
// subject (ADR-025), and the schema is the tenancy boundary. There is no
// row-level discriminator on this table — the tenant schema itself carries
// the isolation. The `sid` is the session identifier pinned by TKT-416a;
// this model consumes it as data and performs no claim validation.
//
// `user_agent` and `last_ip` are informational hints only: neither is an
// authorization input, a device fingerprint, or a stable hardware binding
// (ADR-017b D5/D6). `expires_at` is supplied by the validated credential;
// no lifetime value is stored as a literal here. Revocation state is a
// cache with a durable backing, never a second source of truth for identity.
type AuthSession struct {
	bun.BaseModel `bun:"table:auth_sessions"`

	SessionID       string     `bun:"session_id,pk,type:text"`
	Sub             string     `bun:"sub,pk,type:text"`
	RefreshFamilyID string     `bun:"refresh_family_id,notnull,type:text"`
	CreatedAt       time.Time  `bun:"created_at,notnull,default:now()"`
	LastSeenAt      time.Time  `bun:"last_seen_at,notnull,default:now()"`
	ExpiresAt       time.Time  `bun:"expires_at,notnull"`
	RevokedAt       *time.Time `bun:"revoked_at,nullzero"`
	RevokeReason    *string    `bun:"revoke_reason,nullzero,type:text"`
	UserAgent       *string    `bun:"user_agent,nullzero,type:text"`
	LastIP          *string    `bun:"last_ip,nullzero,type:text"`
}

// UniqueConstraints is the Go-first source of the UNIQUE (sub,
// refresh_family_id) carrier: one live session per rotation family for a
// tenant-local subject. Value receiver, as in the outbox precedents.
func (AuthSession) UniqueConstraints() [][]string {
	return [][]string{{"sub", "refresh_family_id"}}
}

// AuthSessionIndexes is the tag-inexpressible half of the same carrier for
// schemas that already exist: CREATE TABLE IF NOT EXISTS cannot add a
// constraint to an existing schema, so tenantExtraIndexes() applies these
// descriptors verbatim. The unique descriptor carries the same name the
// rendered table constraint uses; the other two are the kill-one/kill-all
// and reconciliation paths pinned by the continuity design.
var AuthSessionIndexes = []TableIndex{
	{
		Table:   "auth_sessions",
		Name:    "auth_sessions_sub_refresh_family_id_key",
		Columns: "(sub, refresh_family_id)",
		Unique:  true,
	},
	{Table: "auth_sessions", Name: "auth_sessions_sub_revoked_at_idx", Columns: "(sub, revoked_at)"},
	{Table: "auth_sessions", Name: "auth_sessions_expires_at_idx", Columns: "(expires_at)"},
}
