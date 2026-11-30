package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// PasskeyDeviceBundle is tenant.passkey_device_bundles — the per-device
// wrapped-rootKEK registry (TKT-404c R8/R9, user ruling 2026-11-26).
//
// One row per enrolled credential, never one row per person: enrolling a
// second device writes a NEW row holding a re-wrap of the SAME rootKEK bytes
// under that device's KEK (ADR-001 R2(v), ADR-026:245). UNIQUE
// (credential_id) stops a second enrollment of the same credential from
// overwriting a device's row. The identity-row wrap on tenant.users is
// never replaced or second-wrapped, no stored data is re-encrypted and the
// tenant-scoped sub is never forked.
//
// Every byte column here is either a wrapped blob or a non-secret wrap
// artifact. WrappedRootKEKNonce is a first-class 12-byte CSPRNG nonce with
// a fresh value per wrap (ADR-026 §6) — never an envelope copy. RootKEKWrapSalt
// is a 32-byte non-secret ceremony wrap salt, not unlock-test material.
// WrapKid is the opaque ADR-026 §6 label (tenant/{tid}/kek/{purpose}/v{n})
// recording which key arm sealed the blob; it is never a slug, a name or a
// sub. No cleartext key, no unlock-test bytes and no derivation parameters
// are stored in this table.
//
// Tenancy is the schema: no row-level tenant discriminator column and no
// SQL FK to public.* (ADR-050 D4/D5/D6). The struct is registered in
// TenantModels() only.
type PasskeyDeviceBundle struct {
	bun.BaseModel `bun:"table:passkey_device_bundles"`

	ID                  uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	Subject             string    `bun:"sub,notnull,type:text"`
	CredentialID        []byte    `bun:"credential_id,notnull,type:bytea,unique"`
	WrapKid             string    `bun:"wrap_kid,notnull,type:text"`
	WrappedRootKEK      []byte    `bun:"wrapped_rootkek,nullzero,type:bytea"`
	WrappedRootKEKNonce []byte    `bun:"wrapped_rootkek_nonce,nullzero,type:bytea"`
	RootKEKWrapSalt     []byte    `bun:"rootkek_wrap_salt,nullzero,type:bytea"`
	CreatedAt           time.Time `bun:"created_at,notnull,default:now()"`
}
