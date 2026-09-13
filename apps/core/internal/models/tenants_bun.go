package models

import (
	"time"
	"github.com/uptrace/bun"
)

// TenantBun is the Bun-aware model for public.tenants (TKT-084 adapter).
// Mirrors frozen journey.Tenant fields; uses Bun tags for DB mapping.
type TenantBun struct {
	bun.BaseModel `bun:"table:tenants"`

	ID         string    `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	Subdomain  string    `bun:"subdomain,notnull"`
	Slug       string    `bun:"slug,notnull,unique"`
	Name       string    `bun:"name,notnull"`
	SchemaName string    `bun:"schema_name,notnull"`
	Status     string    `bun:"status,notnull,default:'wizard_in_progress'"`
	Plan       string    `bun:"plan,notnull,default:'starter'"`
	Industry   string    `bun:"industry,nullzero"`
	Timezone   string    `bun:"timezone,nullzero"`
	Currency   string    `bun:"currency,nullzero"`
	Website    string    `bun:"website,nullzero"`
	CreatedAt  time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt  time.Time `bun:"updated_at,notnull,default:now()"`
}
