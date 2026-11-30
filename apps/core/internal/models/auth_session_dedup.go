package models

import (
	"time"

	"github.com/uptrace/bun"
)

// AuthSessionDedup is tenant_template.auth_session_dedup — the durable
// dedup-key ledger behind the TKT-416b SessionRevocationStore (ADR-017b D4).
// One row per ruled key: `revoked:<sid>` or `refreshed:<jti>`. A key is an
// opaque identifier: no token, credential, subject, tenant id, IP, user
// agent or other account value is stored here. The tenant schema is the
// isolation boundary, so this table carries no row-level discriminator.
//
// auth_sessions holds the session rows themselves; the denylist/seen bits
// need their own keyed home because the ruled revocation event carries no
// `sub` and no minted auth_sessions row is written by this child. Keeping
// the two shapes separate also keeps the admission read bounded by one
// primary-key lookup on an opaque key.
type AuthSessionDedup struct {
	bun.BaseModel `bun:"table:auth_session_dedup"`

	Key        string    `bun:"key,pk,type:text"`
	RecordedAt time.Time `bun:"recorded_at,notnull,default:now()"`
}
