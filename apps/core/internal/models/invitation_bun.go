package models

import (
	"time"

	"github.com/uptrace/bun"
)

// InvitationBun is the Bun-aware model for public.invitations (TKT-084 adapter).
// Mirrors frozen journey.Invitation; uses Bun tags for DB mapping.
type InvitationBun struct {
	bun.BaseModel `bun:"table:invitations"`

	ID        string    `bun:"id,notnull"`
	TenantID  string    `bun:"tenant_id,notnull"`
	Email          string    `bun:"email,notnull"`
	EncryptedEmail []byte    `bun:"encrypted_email,nullzero"`
	EmailLookup    *string   `bun:"email_lookup,nullzero"`
	Role           string    `bun:"role,notnull"`
	Token     string    `bun:"token,notnull"`
	ExpiresAt time.Time `bun:"expires_at,notnull"`
	CreatedAt time.Time `bun:"created_at,notnull"`
}
