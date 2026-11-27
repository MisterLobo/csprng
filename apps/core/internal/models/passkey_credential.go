package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// PasskeyCredential is tenant.passkey_credentials — one row per enrolled
// WebAuthn credential in a tenant schema (TKT-404c, accepted ADR-017a D1-D3).
//
// PRFSaltCapability is NON-BLOCKING, advisory metadata about an unlock
// capability: NULL means "not probed or unknown", true means "salt-capable",
// false means "non-PRF-salt". All three values enroll identically; the field
// never promotes, demotes or rejects a credential, never changes the
// tenant-scoped sub, and never re-wraps or re-encrypts stored data (R5).
// It is a nullable boolean with NO default: a default would fabricate a
// probe result for rows created before any probe ran. There is no enum,
// no probe-result byte column and no salt-material column (R2) — the only
// two byte columns are the WebAuthn credential id and the WebAuthn COSE
// public key, which is not result material.
//
// Tenancy is the schema: no row-level tenant discriminator column and no
// SQL FK to public.* (ADR-050 D4/D5/D6). The struct is registered in
// TenantModels() only.
type PasskeyCredential struct {
	bun.BaseModel `bun:"table:passkey_credentials"`

	ID                uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	Subject           string    `bun:"sub,notnull,type:text"`
	CredentialID      []byte    `bun:"credential_id,notnull,type:bytea"`
	PublicKey         []byte    `bun:"public_key,notnull,type:bytea"`
	PRFSaltCapability *bool     `bun:"prf_salt_capability,nullzero,type:boolean"`
	CreatedAt         time.Time `bun:"created_at,notnull,default:now()"`
}
