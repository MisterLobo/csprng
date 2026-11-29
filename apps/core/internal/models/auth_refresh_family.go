package models

import (
	"time"

	"github.com/uptrace/bun"
)

// AuthRefreshFamily is tenant_template.auth_refresh_family — the durable
// rotation-state ledger behind authz.RefreshFamilyStore (ADR-017b D2/D4,
// TKT-416e R4/R5).
//
// One row per consumed refresh `jti`: the parsed jti maps to its rotation
// family and to the session id that issued it, with the credential's own
// expiry. It carries NO subject, NO account correlator, NO tenant_id and NO
// device hint (user agent / IP): auth_sessions remains the single durable
// home for (sub, session_id), and the tenant schema is the isolation
// boundary. There is no numeric lifetime column — expires_at comes from the
// validated credential and no duration literal is stored here.
//
// Membership is derived from committed rows: this table supplies the
// jti → family/sid bindings and auth_sessions supplies the live sids, so a
// fresh Core process after a restart reads the same family the previous
// process committed.
type AuthRefreshFamily struct {
	bun.BaseModel `bun:"table:auth_refresh_family"`

	JTI        string    `bun:"jti,pk,type:text"`
	FamilyID   string    `bun:"family_id,notnull,type:text"`
	SessionID  string    `bun:"session_id,notnull,type:text"`
	ExpiresAt  time.Time `bun:"expires_at,notnull"`
	RecordedAt time.Time `bun:"recorded_at,notnull,default:now()"`
}

// AuthRefreshFamilyIndexes is the tag-inexpressible half of the family
// lookup carrier: family-wide fan-out (Members) and expiry sweeps read by
// family id and by expiry. The family_id descriptor is also applied at
// runtime by tenantExtraIndexes() for schemas that already exist, exactly
// as the auth_sessions descriptors are.
var AuthRefreshFamilyIndexes = []TableIndex{
	{Table: "auth_refresh_family", Name: "auth_refresh_family_family_id_idx", Columns: "(family_id)"},
	{Table: "auth_refresh_family", Name: "auth_refresh_family_expires_at_idx", Columns: "(expires_at)"},
}
