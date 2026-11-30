// ProviderRedemptionToken is tenant.provider_redemption_tokens
// (ADR-040 D7 Part 3 Step 1, TKT-331e): the single-use redemption
// credential the approval-send mints and the redemption handler
// consumes. The table lives in the tenant's own schema (isolated by
// the schema itself, never RLS); tenancy is bound by the schema, so
// this struct declares no tenancy column. Only the token hash is
// stored — never plaintext — so a leaked token table cannot leak a
// redeemable bearer (the plaintext invitation precedent
// invitation_bun.go is the named anti-precedent; see ticket).
package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// ProviderRedemptionToken is one minted redemption credential.
// token_hash stores the SHA-256 hex of the raw token and is UNIQUE;
// the raw token (32B crypto/rand base64url, minted by TKT-331f) is
// never persisted. consumed_at is the single-use invalidator —
// redemption and approval-send rotation both set it to now() on the
// prior unconsumed rows, so there is exactly one invalidation
// mechanism. submission_key/email_lookup are copied onto the row at
// mint by TKT-331f; this struct only declares the columns. There is
// deliberately NO second requirement-set carrier column here: the
// pending record remains the sole carrier (ADR-040 round-15 pin).
type ProviderRedemptionToken struct {
	bun.BaseModel `bun:"table:provider_redemption_tokens"`

	ID            uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	SubmissionKey string     `bun:"submission_key,notnull,type:text"`
	EmailLookup   string     `bun:"email_lookup,notnull,type:text"`
	TokenHash     string     `bun:"token_hash,unique,notnull,type:text"`
	ExpiresAt     time.Time  `bun:"expires_at,notnull"`
	ConsumedAt    *time.Time `bun:"consumed_at,nullzero"`
	CreatedAt     time.Time  `bun:"created_at,notnull,default:now()"`
}
