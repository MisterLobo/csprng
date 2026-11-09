// ProviderEvidenceSubmission is tenant.provider_evidence_submissions
// (ADR-040 D3, TKT-331a): the pre-attach pending record SubmitEvidence
// creates so a submission is reviewable without being a membership row.
// Evidence values are validated against the tenancy-resolved requirement
// set and discarded — this record stores state and outcome only, never
// values. The table lives in the tenant's own schema (isolated by the
// schema itself, never RLS); tenancy is bound by the schema, so this
// struct declares no tenancy column, no subject column (the applicant
// is anonymous — no identity exists pre-attach), and no evidence column.
package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// ProviderEvidenceSubmission is one anonymous evidence submission. The
// only UNIQUE constraint is on submission_key: inside the tenant schema
// that is the (tenant, key) dedup the D6 idempotent-return rule needs —
// a same-key second submission resolves to the existing row, and a
// keyless submission always mints a new row. email_lookup deliberately
// carries no uniqueness: dedup stays submission_key, and a tag-unique
// row would name a first submission's existence on a same-email
// re-submission. status is pending_review | rejected only — release
// deletes the row, so no terminal "released" value can linger as a
// second grant record.
type ProviderEvidenceSubmission struct {
	bun.BaseModel `bun:"table:provider_evidence_submissions"`

	ID                uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	SubmissionKey     string    `bun:"submission_key,unique,notnull,type:text"`
	EmailLookup       *string   `bun:"email_lookup,nullzero,type:text"`
	EncryptedEmail    []byte    `bun:"encrypted_email,nullzero"`
	RequirementSetKey string    `bun:"requirement_set_key,notnull,type:text"`
	Status            string    `bun:"status,notnull,default:'pending_review',type:text"`
	RejectionReason   *string   `bun:"rejection_reason,nullzero,type:text"`
	CreatedAt         time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt         time.Time `bun:"updated_at,notnull,default:now()"`
}
