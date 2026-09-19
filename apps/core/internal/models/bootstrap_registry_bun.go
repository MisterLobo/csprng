package models

import (
	"time"
	"github.com/uptrace/bun"
)

type BootstrapRecordBun struct {
	bun.BaseModel `bun:"table:bootstrap_sessions"`
	JTI          string    `bun:"jti,pk,notnull"`
	Sub          string    `bun:"sub,notnull"`
	EncryptedSub []byte    `bun:"encrypted_sub,nullzero"`
	SubLookup    string    `bun:"sub_lookup,nullzero"`
	BoundTenant  string    `bun:"bound_tenant,nullzero"`
	Revoked      bool      `bun:"revoked,notnull,default:false"`
	Expiry       int64     `bun:"expiry,notnull"`
	CreatedAt    time.Time `bun:"created_at,notnull,default:now()"`
}
