package models

import (
	"time"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// TenantBun — Bun-aware model for public.tenants (includes profile columns from 000006).
type TenantBun struct {
	bun.BaseModel `bun:"table:tenants"`

	ID         uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	Subdomain  string     `bun:"subdomain,unique,notnull"`
	Slug       string     `bun:"slug,unique,notnull"`
	Name       string     `bun:"name,notnull"`
	SchemaName string     `bun:"schema_name,notnull"`
	Status     string     `bun:"status,notnull,default:'wizard_in_progress'"`
	Plan       string     `bun:"plan,notnull,default:'starter'"`
	Industry   string     `bun:"industry,nullzero"`
	Timezone   string     `bun:"timezone,nullzero"`
	Currency   string     `bun:"currency,nullzero"`
	Website    string     `bun:"website,nullzero"`
	CreatedAt  time.Time  `bun:"created_at,notnull,default:now()"`
	UpdatedAt  time.Time  `bun:"updated_at,notnull,default:now()"`
	DeletedAt  *time.Time `bun:"deleted_at,soft_delete,nullzero"`
}
