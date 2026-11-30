// PolicyOverride is tenant.policy_overrides (TKT-103g): the persisted
// engine override for one (tenancy, vertical), keyed (tenant_id, vertical).
// The table lives in the tenant's own schema (isolated by construction);
// the engine stays pure — the caller persists, sweeps and audits.
package models

import (
	"time"

	"github.com/uptrace/bun"
)

// PolicyOverride is one persisted override for one vertical in this
// tenancy. The table lives in the tenant's own schema (isolated by
// construction); by the rbac-rls rule per-tenant tables carry NO tenant_id
// column — the tenancy is the schema itself. The composite key is thus
// (tenancy-implicit, vertical).
type PolicyOverride struct {
	bun.BaseModel `bun:"table:policy_overrides"`

	Vertical        string    `bun:"vertical,pk,notnull,type:text"`
	RequirementList string    `bun:"requirement_list,notnull,type:text"`
	Actor           string    `bun:"actor,notnull,type:text"`
	CreatedAt       time.Time `bun:"created_at,notnull,default:now()"`
}
